package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	openhongguo "github.com/beilunyang/openhongguo/sdk"
	"github.com/beilunyang/openhongguo/sdk/model"
)

func TestHongguoSDKPlaybackMapsStreamsAndBackupURLs(t *testing.T) {
	playback := &model.Playback{
		DurationSeconds: 95,
		Streams: []model.Stream{
			{
				Definition: "720p", Codec: "h264", Width: 720, Height: 1280,
				URL:       "https://media.test/720.m3u8?token=720",
				BackupURL: "https://backup.test/720.m3u8?token=720",
				HLS:       true,
			},
			{
				Definition: "1080p", Codec: "h264", Width: 1080, Height: 1920,
				URL:       "https://media.test/1080.m3u8?token=1080",
				BackupURL: "https://backup.test/1080.m3u8?token=1080",
				HLS:       true,
			},
		},
	}
	got, err := hongguoSDKPlaybackToNativeMedia(playback)
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "https://media.test/1080.m3u8?token=1080" {
		t.Fatalf("selected stream = %q, want the highest-quality stream", got.URL)
	}
	if got.Quality != 1080 || got.Duration != 95*time.Second {
		t.Fatalf("selected quality/duration = %d/%s", got.Quality, got.Duration)
	}
	var urls []string
	for _, variant := range got.Variants {
		urls = append(urls, variant.URL)
	}
	want := []string{
		"https://media.test/1080.m3u8?token=1080",
		"https://backup.test/1080.m3u8?token=1080",
		"https://media.test/720.m3u8?token=720",
		"https://backup.test/720.m3u8?token=720",
	}
	if !reflect.DeepEqual(urls, want) {
		t.Fatalf("stream and backup order = %#v, want %#v", urls, want)
	}
	if got.Referer == "" {
		t.Fatal("SDK stream mapping must preserve a playback referer")
	}
}

func TestHongguoSDKPlaybackRejectsInvalidAndUnsupportedStreams(t *testing.T) {
	for _, tc := range []struct {
		name     string
		playback *model.Playback
		wantH266 bool
	}{
		{name: "nil"},
		{name: "empty", playback: &model.Playback{}},
		{name: "invalid address", playback: &model.Playback{Streams: []model.Stream{{Definition: "720p", Codec: "h264", URL: "javascript:alert(1)"}}}},
		{name: "H266 only", playback: &model.Playback{Streams: []model.Stream{{Definition: "1080p", Codec: "bytevc2", URL: "https://media.test/h266.mp4"}}}, wantH266: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := hongguoSDKPlaybackToNativeMedia(tc.playback)
			if err == nil {
				t.Fatal("invalid playback model unexpectedly accepted")
			}
			if errors.Is(err, errHongguoH266Only) != tc.wantH266 {
				t.Fatalf("H.266 classification = %v, want %v (err=%v)",
					errors.Is(err, errHongguoH266Only), tc.wantH266, err)
			}
		})
	}
}

func TestHongguoSDKRegistrationCooldownBlocksRepeatedGuestRegistration(t *testing.T) {
	session := &hongguoSDKClientSession{}
	if err := session.registrationCooldownError(); err != nil {
		t.Fatalf("new SDK session unexpectedly starts in cooldown: %v", err)
	}
	session.recordRegistrationStatus(444)
	err := session.registrationCooldownError()
	if !errors.Is(err, errHongguoSDKRegistrationCooling) {
		t.Fatalf("HTTP 444 did not enter registration cooldown: %v", err)
	}
	if !hongguoSDKPlaybackRegistrationRejected(err) {
		t.Fatal("cooldown error must suppress legacy App registration fallbacks")
	}
	session.recordRegistrationStatus(http.StatusOK)
	if err := session.registrationCooldownError(); err != nil {
		t.Fatalf("successful registration did not clear cooldown: %v", err)
	}
}

func TestHongguoSDKRegistrationCooldownClassifiesEdgeStatuses(t *testing.T) {
	for _, status := range []int{
		http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
		http.StatusTooManyRequests, 444,
	} {
		t.Run(fmt.Sprintf("HTTP-%d", status), func(t *testing.T) {
			session := &hongguoSDKClientSession{}
			session.recordRegistrationStatus(status)
			err := session.registrationCooldownError()
			if !errors.Is(err, errHongguoSDKRegistrationCooling) {
				t.Fatalf("HTTP %d did not enter SDK registration cooldown: %v", status, err)
			}
		})
	}
}

func TestHongguoSDKPlaybackRegistrationRejectedClassifiesEdgeAndPolicyResponses(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{name: "edge 444", err: &openhongguo.APIError{HTTPStatus: 444}, want: true},
		{name: "forbidden", err: &openhongguo.APIError{HTTPStatus: 403}, want: true},
		{name: "rate limited", err: &openhongguo.APIError{HTTPStatus: 429}, want: true},
		{name: "device rejected", err: openhongguo.ErrDeviceRejected, want: true},
		{name: "authentication", err: openhongguo.ErrAuthenticationRequired, want: true},
		{name: "verification required", err: openhongguo.ErrChallengeRequired, want: true},
		{name: "signature rejected", err: openhongguo.ErrSignatureRejected, want: true},
		{name: "anonymous playback response empty", err: openhongguo.ErrAnonymousLimited, want: true},
		{name: "server error", err: &openhongguo.APIError{HTTPStatus: 503}, want: false},
		{name: "timeout", err: errors.New("context deadline exceeded"), want: false},
		{name: "nil", err: nil, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := hongguoSDKPlaybackRegistrationRejected(tc.err); got != tc.want {
				t.Fatalf("registration rejection = %v, want %v", got, tc.want)
			}
		})
	}
}

type hongguoSDKTestRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip hongguoSDKTestRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestHongguoSDKPlaybackResetsUsedAnonymousDeviceOnce(t *testing.T) {
	var registrations int
	const registerHost = "log5-applog-lq.fqnovel.com"
	const apiHost = "api5-normal-sinfonlinea.fqnovel.com"
	playbackDeviceIDs := map[string]bool{}
	transport := hongguoSDKTestRoundTripper(func(request *http.Request) (*http.Response, error) {
		var body string
		switch {
		case request.URL.Host == registerHost && request.URL.Path == hongguoDeviceRegisterPath:
			registrations++
			body = fmt.Sprintf(
				`{"new_user":1,"device_id_str":"%d","install_id_str":"%d"}`,
				7100000000000000+registrations, 7200000000000000+registrations,
			)
		case request.URL.Host == apiHost && strings.HasPrefix(request.URL.Path, "/novel/player/"):
			deviceID := request.URL.Query().Get("device_id")
			if deviceID == "" {
				t.Fatalf("playback request missing device_id: %s", request.URL.Path)
			}
			playbackDeviceIDs[deviceID] = true
			body = ""
		default:
			t.Fatalf("unexpected Redfruit SDK request: %s %s", request.Method, request.URL.Host+request.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header: http.Header{
				"Content-Type": []string{"application/json"},
				"Set-Cookie":   []string{"ttreq=unit-test-ticket; Path=/"},
			},
			Body:    io.NopCloser(strings.NewReader(body)),
			Request: request,
		}, nil
	})
	downloader := &Downloader{
		cfg:    Config{dataDir: t.TempDir()},
		client: &http.Client{Transport: transport},
	}
	client, err := downloader.hongguoSDKClient()
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ResolvePlayback(context.Background(), "7690163276214176792", openhongguo.PlaybackOptions{})
	if !errors.Is(err, openhongguo.ErrAnonymousLimited) {
		t.Fatalf("ResolvePlayback error = %v, want anonymous empty response", err)
	}
	// Empty playback is upstream's used-device signal: exactly one
	// bounded fresh-device reset, then the empty result stands.
	if registrations != 2 {
		t.Fatalf("device registrations = %d, want initial plus one reset", registrations)
	}
	if len(playbackDeviceIDs) != 2 {
		t.Fatalf("unique playback device IDs = %d, want initial plus reset identity", len(playbackDeviceIDs))
	}
}

func TestHongguoSDKPlaybackSoftRejectCooldownPreventsRepeatedRegistration(t *testing.T) {
	session := &hongguoSDKClientSession{}
	session.recordPlaybackResult(openhongguo.ErrAnonymousLimited)
	err := session.playbackCooldownError()
	if !errors.Is(err, errHongguoSDKPlaybackCooling) {
		t.Fatalf("empty playback response did not enter cooldown: %v", err)
	}
	if !hongguoSDKPlaybackRegistrationRejected(err) {
		t.Fatal("playback cooldown must suppress legacy App registration fallbacks")
	}
	session.recordPlaybackResult(nil)
	if err := session.playbackCooldownError(); err != nil {
		t.Fatalf("successful playback did not clear cooldown: %v", err)
	}
}

func TestHongguoSDKPlaybackGateHonorsCancellationAndCooldown(t *testing.T) {
	session := &hongguoSDKClientSession{}
	release, err := session.acquirePlayback(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if unexpectedRelease, err := session.acquirePlayback(ctx); !errors.Is(err, context.Canceled) {
		if unexpectedRelease != nil {
			unexpectedRelease()
		}
		release()
		t.Fatalf("cancelled wait error = %v", err)
	}
	session.recordPlaybackResult(openhongguo.ErrAnonymousLimited)
	session.recordPlaybackResult(context.Canceled)
	release()
	nextRelease, err := session.acquirePlayback(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer nextRelease()
	if err := session.playbackCooldownError(); !errors.Is(err, errHongguoSDKPlaybackCooling) {
		t.Fatalf("queued playback must retain preceding rejection cooldown: %v", err)
	}
}

func TestHongguoSDKTransportPreservesRawCompressedResponse(t *testing.T) {
	var encoded bytes.Buffer
	writer := gzip.NewWriter(&encoded)
	if _, err := writer.Write([]byte("synthetic response")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		headers      map[string]string
		wantEncoding string
	}{
		{name: "no explicit encoding", wantEncoding: "identity"},
		{name: "explicit gzip", headers: map[string]string{"Accept-Encoding": "gzip"}, wantEncoding: "gzip"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("Accept-Encoding"); got != tc.wantEncoding {
					t.Errorf("Accept-Encoding = %q, want %q", got, tc.wantEncoding)
				}
				w.Header().Set("Content-Encoding", "gzip")
				_, _ = w.Write(encoded.Bytes())
			}))
			defer server.Close()
			transport := hongguoSDKTransport{client: server.Client()}
			response, err := transport.Do(context.Background(), &openhongguo.Request{
				Method: http.MethodGet, URL: server.URL, Headers: tc.headers,
			})
			if err != nil {
				t.Fatal(err)
			}
			if response.Headers["Content-Encoding"] != "gzip" || !bytes.Equal(response.Body, encoded.Bytes()) {
				t.Fatal("SDK transport must preserve the encoded response and its header")
			}
		})
	}
}

func TestHongguoPlaybackAccessStatus(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "available"},
		{fmt.Errorf("wrapped: %w", openhongguo.ErrAnonymousLimited), "anonymous_empty"},
		{errHongguoSDKPlaybackCooling, "playback_cooldown"},
		{errHongguoSDKRegistrationCooling, "registration_cooldown"},
		{openhongguo.ErrAuthenticationRequired, "authentication_required"},
		{openhongguo.ErrChallengeRequired, "verification_required"},
		{openhongguo.ErrDRMProtected, "protected_media"},
		{openhongguo.ErrSignatureRejected, "signature_rejected"},
		{openhongguo.ErrRateLimited, "rate_limited"},
		{&openhongguo.APIError{HTTPStatus: 403}, "access_rejected"},
		{fmt.Errorf("wrapped: %w", &openhongguo.APIError{HTTPStatus: 403}), "access_rejected"},
		{&openhongguo.APIError{HTTPStatus: 401}, "authentication_required"},
		{&openhongguo.APIError{HTTPStatus: 403, Code: "auth_required"}, "authentication_required"},
		{&openhongguo.APIError{HTTPStatus: 403, Code: "signature_rejected"}, "signature_rejected"},
		{&openhongguo.APIError{HTTPStatus: 403, Code: "rate_limited"}, "rate_limited"},
		{context.Canceled, "interrupted"},
		{errors.New("network failure"), "request_failed"},
		{openhongguo.ErrTransport, "transport_failed"},
	} {
		got, explanation := hongguoPlaybackAccessStatus(tc.err)
		if got != tc.want || explanation == "" {
			t.Fatalf("status = %q (%q), want %q", got, explanation, tc.want)
		}
	}
}

func TestHongguoSDKTransportFailureClassification(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.Canceled, "cancelled"},
		{context.DeadlineExceeded, "timeout"},
		{&net.DNSError{Err: "no such host", Name: "example.invalid"}, "dns"},
		{x509.UnknownAuthorityError{}, "tls_certificate"},
		{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection failed")}, "connection"},
		{io.ErrUnexpectedEOF, "connection_closed"},
		{errors.New("other"), "transport"},
	} {
		if got := hongguoSDKTransportFailureKind(fmt.Errorf("wrapped: %w", tc.err)); got != tc.want {
			t.Errorf("classification = %q, want %q", got, tc.want)
		}
	}
}

func TestHongguoSDKTransportReportsFailureWithoutURL(t *testing.T) {
	var host, stage, kind string
	client := &http.Client{Transport: hongguoSDKTestRoundTripper(func(r *http.Request) (*http.Response, error) {
		return nil, &net.DNSError{Err: "no such host", Name: r.URL.Hostname()}
	})}
	transport := hongguoSDKTransport{
		client: client,
		onTransportFailure: func(h, s, k string, elapsed time.Duration) {
			host, stage, kind = h, s, k
		},
	}
	_, err := transport.Do(context.Background(), &openhongguo.Request{
		URL: "https://example.invalid/test?private=synthetic",
	})
	if err == nil || host != "example.invalid" || stage != "request" || kind != "dns" {
		t.Fatalf("unexpected diagnostic host=%q stage=%q kind=%q err=%v", host, stage, kind, err)
	}
}

func TestHongguoSDKEpisodesPreserveIdentityOrderAndAvailability(t *testing.T) {
	const series = "7710822671759461438"
	const first = "7710822671759461439"
	const second = "7710822671759461440"
	rows := []model.Episode{
		{ID: second, SeriesID: series, Number: 2, Playable: false},
		{ID: first, SeriesID: series, Number: 1, Playable: true, Vertical: true},
	}
	chapters, err := hongguoSDKEpisodesToChapters(series, rows)
	if err != nil || len(chapters) != 2 {
		t.Fatalf("unexpected chapter list: %+v, %v", chapters, err)
	}
	if chapters[0].ID != providerChapterID(sourceHongguo, series, first) ||
		chapters[0].VideoURL != "hongguo-cenc://"+first ||
		chapters[0].VIP || chapters[0].Vertical == nil || !*chapters[0].Vertical {
		t.Fatalf("playable episode mapping: %+v", chapters[0])
	}
	if chapters[1].EpisodeString(0) != "2" || !chapters[1].VIP || chapters[1].VideoURL != "" {
		t.Fatalf("unavailable episode mapping: %+v", chapters[1])
	}
	for _, invalid := range [][]model.Episode{
		{{ID: first, SeriesID: "9999999999999999999", Number: 1, Playable: true}},
		{{ID: first, SeriesID: series, Number: 1}, {ID: second, SeriesID: series, Number: 1}},
		{{ID: first, SeriesID: series, Number: 1}, {ID: first, SeriesID: series, Number: 2}},
		{{ID: "0", SeriesID: series, Number: 1}},
	} {
		if _, err := hongguoSDKEpisodesToChapters(series, invalid); err == nil {
			t.Fatalf("invalid SDK list accepted: %+v", invalid)
		}
	}
}

func TestHongguoUnavailableSDKEpisodeDoesNotResolve(t *testing.T) {
	var downloader Downloader
	_, err := downloader.resolveHongguoMedia(context.Background(), Task{
		DramaID: "hongguo:7710822671759461438",
		Chapter: Chapter{
			ID:     "hongguo:7710822671759461438:7710822671759461439",
			Source: sourceHongguo,
			VIP:    true,
		},
	})
	if err == nil || !strings.Contains(err.Error(), "不可播放") {
		t.Fatalf("unavailable episode was not rejected: %v", err)
	}
}

func TestHongguoCooldownCascadesToRecoveryRoutes(t *testing.T) {
	requests := 0
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		requests++
		return sourceFixtureResponse(request, http.StatusNotFound, "unexpected request"), nil
	})
	d.hongguoSDKSession.recordPlaybackResult(openhongguo.ErrAnonymousLimited)
	// Short cooldowns are waited out by foreground playback; a long one
	// still cascades to recovery with the cooldown context preserved.
	d.hongguoSDKSession.playbackPausedUntil = time.Now().Add(30 * time.Second)
	task := Task{
		DramaID: "hongguo:7710822671759461438",
		Chapter: Chapter{VideoURL: "hongguo-cenc://7710822671759461439"},
	}
	for i := 0; i < 2; i++ {
		_, err := d.resolveHongguoMediaWithBackend(context.Background(), task, hongguoSDKPlaybackBackend{downloader: d})
		if err == nil || !strings.Contains(err.Error(), "冷卻") {
			t.Fatalf("expected cooldown context in joined error: %v", err)
		}
	}
	if requests == 0 {
		t.Fatal("cooldown never cascaded to recovery routes")
	}
	d.hongguoSDKSession.recordPlaybackResult(nil)
	d.hongguoSDKSession.recordRegistrationStatus(http.StatusForbidden)
	if _, err := d.resolveHongguoMediaWithBackend(context.Background(), task, hongguoSDKPlaybackBackend{downloader: d}); err == nil || !strings.Contains(err.Error(), "冷卻") {
		t.Fatalf("expected registration cooldown context: %v", err)
	}
}

func TestHongguoPlaybackOriginDistinguishesPreloadAndForeground(t *testing.T) {
	for _, action := range []string{"resolve", "preload", "prepareHandoff"} {
		ctx := context.WithValue(context.Background(), hongguoPlaybackOriginKey{}, action)
		if got := hongguoPlaybackRequestOrigin(ctx); got != action {
			t.Fatalf("origin = %q, want %q", got, action)
		}
	}
	ctx := context.WithValue(context.Background(), sourceTraceKey{}, &sourceResponseTrace{})
	if got := hongguoPlaybackRequestOrigin(ctx); got != "source_health_check" {
		t.Fatalf("health origin = %q", got)
	}
}

type hongguoFixturePlaybackBackend struct {
	resolveFunc func(context.Context, hongguoPlaybackRequest) (providerMedia, error)
}

func (b hongguoFixturePlaybackBackend) name() string { return "fixture" }

func (b hongguoFixturePlaybackBackend) resolve(ctx context.Context, request hongguoPlaybackRequest) (providerMedia, error) {
	return b.resolveFunc(ctx, request)
}

func TestHongguoIndependentPlaybackBackend(t *testing.T) {
	const series = "7710822671759461438"
	const video = "7710822671759461439"
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected network request: %s", request.URL.Host)
		return nil, errors.New("unexpected network request")
	})
	task := Task{
		DramaID: "hongguo:" + series,
		Chapter: Chapter{VideoURL: "hongguo-cenc://" + video},
	}
	calls := 0
	backend := hongguoFixturePlaybackBackend{resolveFunc: func(ctx context.Context, request hongguoPlaybackRequest) (providerMedia, error) {
		calls++
		if request.seriesID != series || request.videoID != video {
			t.Fatalf("incorrect episode identity: %+v", request)
		}
		return providerMedia{
			URL: "https://example.test/video.mp4", Quality: 1080,
			Variants: []providerMedia{{URL: "https://backup.example.test/video.mp4", Quality: 720}},
		}, nil
	}}
	media, err := d.resolveHongguoMediaWithBackend(context.Background(), task, backend)
	if err != nil || calls != 1 || media.Quality != 1080 || len(media.Variants) != 1 {
		t.Fatalf("backend media was not preserved: %+v calls=%d err=%v", media, calls, err)
	}
	task.Chapter = Chapter{VIP: true}
	if _, err := d.resolveHongguoMediaWithBackend(context.Background(), task, backend); err == nil || calls != 1 {
		t.Fatalf("unavailable chapter reached backend: calls=%d err=%v", calls, err)
	}
}

func TestHongguoBackendPolicyRejectionsDoNotUseLegacyRoutes(t *testing.T) {
	for _, backendErr := range []error{
		openhongguo.ErrAnonymousLimited, openhongguo.ErrAuthenticationRequired,
		openhongguo.ErrChallengeRequired, openhongguo.ErrSignatureRejected,
		openhongguo.ErrDRMProtected, openhongguo.ErrRateLimited,
		&openhongguo.APIError{HTTPStatus: 403},
		errHongguoSDKPlaybackCooling, errHongguoSDKRegistrationCooling,
	} {
		t.Run(backendErr.Error(), func(t *testing.T) {
			d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
				t.Fatalf("policy rejection reached legacy route: %s", request.URL.Host)
				return nil, errors.New("unexpected network request")
			})
			backend := hongguoFixturePlaybackBackend{resolveFunc: func(context.Context, hongguoPlaybackRequest) (providerMedia, error) {
				return providerMedia{}, backendErr
			}}
			_, err := d.resolveHongguoMediaWithBackend(context.Background(), Task{
				DramaID: "hongguo:7710822671759461438",
				Chapter: Chapter{VideoURL: "hongguo-cenc://7710822671759461439"},
			}, backend)
			if !errors.Is(err, backendErr) {
				t.Fatalf("lost backend rejection: %v", err)
			}
		})
	}
}

func TestHongguoIndependentBackendFailureDoesNotUseSDKRecovery(t *testing.T) {
	for _, backendErr := range []error{
		errors.New("provider unavailable"),
		openhongguo.ErrTransport,
		errHongguoH266Only,
	} {
		t.Run(backendErr.Error(), func(t *testing.T) {
			d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
				t.Fatalf("independent backend unexpectedly reached SDK recovery: %s", request.URL.Host)
				return nil, errors.New("unexpected request")
			})
			backend := hongguoFixturePlaybackBackend{resolveFunc: func(context.Context, hongguoPlaybackRequest) (providerMedia, error) {
				return providerMedia{}, backendErr
			}}
			_, err := d.resolveHongguoMediaWithBackend(context.Background(), Task{
				DramaID: "hongguo:7710822671759461438",
				Chapter: Chapter{VideoURL: "hongguo-cenc://7710822671759461439"},
			}, backend)
			if !errors.Is(err, backendErr) {
				t.Fatalf("lost independent backend failure: %v", err)
			}
		})
	}
}

func TestHongguoIndependentBackendRejectsEmptyMedia(t *testing.T) {
	backend := hongguoFixturePlaybackBackend{resolveFunc: func(context.Context, hongguoPlaybackRequest) (providerMedia, error) {
		return providerMedia{}, nil
	}}
	// Use the existing fixture so diagnostic recording is initialized.
	fixture := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		t.Fatalf("empty media unexpectedly reached network: %s", request.URL.Host)
		return nil, errors.New("unexpected request")
	})
	_, err := fixture.resolveHongguoMediaWithBackend(context.Background(), Task{
		DramaID: "hongguo:7710822671759461438",
		Chapter: Chapter{VideoURL: "hongguo-cenc://7710822671759461439"},
	}, backend)
	if err == nil || !strings.Contains(err.Error(), "未提供有效的影片網址") {
		t.Fatalf("empty media was not rejected: %v", err)
	}
}

func TestHongguoSDKDuplicateURLPreservesHighestQuality(t *testing.T) {
	const shared = "https://media.test/shared.mp4"
	playback := &model.Playback{Streams: []model.Stream{
		{Definition: "720p", Codec: "h264", Width: 720, Height: 1280, URL: shared},
		{Definition: "1080p", Codec: "h264", Width: 1080, Height: 1920, URL: shared, BackupURL: "https://backup.test/1080.mp4"},
	}}
	media, err := hongguoSDKPlaybackToNativeMedia(playback)
	if err != nil {
		t.Fatal(err)
	}
	if media.URL != shared || media.Quality != 1080 || len(media.Variants) != 2 || media.Variants[0].Quality != 1080 {
		t.Fatalf("duplicate stream mapping: quality=%d routes=%d", media.Quality, len(media.Variants))
	}
}

func TestHongguoSDKTransportAcceptsExplicitIdentityEncoding(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "identity")
		_, _ = w.Write([]byte(`{"data":{"example":true}}`))
	}))
	defer server.Close()
	transport := hongguoSDKTransport{client: server.Client()}
	response, err := transport.Do(context.Background(), &openhongguo.Request{
		Method: http.MethodGet, URL: server.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range response.Headers {
		if strings.EqualFold(key, "Content-Encoding") {
			t.Fatal("identity encoding must be normalized to absent")
		}
	}
	if string(response.Body) != `{"data":{"example":true}}` {
		t.Fatal("response body must remain unchanged")
	}
}

func TestHongguoSDKPlaybackResponseShape(t *testing.T) {
	for _, tc := range []struct {
		body, encoding, want string
	}{
		{"", "", "wire_empty"},
		{"  \n\t", "identity", "whitespace_only"},
		{"null", "", "json_null"},
		{"{}", "", "empty_json_object"},
		{`{"data":null}`, "", "empty_data"},
		{`{"data":[]}`, "", "empty_data"},
		{`{"data":{}}`, "identity", "empty_data"},
		{`{"data":{"example":true}}`, "", "data_present"},
		{`{"code":1}`, "", "data_not_present"},
		{"not json", "", "non_object_or_invalid_json"},
		{"compressed bytes", "gzip", "encoded_body"},
	} {
		if got := hongguoSDKPlaybackResponseShape([]byte(tc.body), tc.encoding); got != tc.want {
			t.Errorf("response shape=%q want=%q", got, tc.want)
		}
	}
}

func TestHongguoSDKProgressivePlaybackCooldown(t *testing.T) {
	session := &hongguoSDKClientSession{}
	for _, want := range []time.Duration{3 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second, 30 * time.Second} {
		before := time.Now()
		session.recordPlaybackResult(openhongguo.ErrAnonymousLimited)
		deadline := session.playbackPausedUntil
		if deadline.Before(before.Add(want)) || deadline.After(time.Now().Add(want)) {
			t.Fatalf("cooldown deadline=%v, want duration %v", deadline, want)
		}
		session.recordPlaybackResult(context.Canceled)
		if !session.playbackPausedUntil.Equal(deadline) {
			t.Fatal("unrelated error changed the playback cooldown")
		}
		// Simulate expiry without sleeping; retain the consecutive failure count.
		session.playbackPausedUntil = time.Now().Add(-time.Second)
		if err := session.playbackCooldownError(); err != nil {
			t.Fatal(err)
		}
	}
	session.recordPlaybackResult(nil)
	if session.playbackEmptyStreak != 0 || !session.playbackPausedUntil.IsZero() {
		t.Fatal("successful playback must reset the cooldown and streak")
	}
	before := time.Now()
	session.recordPlaybackResult(openhongguo.ErrAnonymousLimited)
	if session.playbackPausedUntil.Before(before.Add(3*time.Second)) || session.playbackPausedUntil.After(time.Now().Add(3*time.Second)) {
		t.Fatal("first empty response after success must use three seconds")
	}
}

func TestHongguoSDKRegistrationTransportHonorsDenial(t *testing.T) {
	session := &hongguoSDKClientSession{}
	calls := 0
	transport := hongguoSDKTransport{
		client: &http.Client{Transport: hongguoSDKTestRoundTripper(func(req *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 444, Body: io.NopCloser(strings.NewReader("denied")), Header: http.Header{}, Request: req}, nil
		})},
		onRegistrationStatus: session.recordRegistrationStatus,
		acquireRegistration:  session.acquireRegistration,
	}
	req := &openhongguo.Request{Method: http.MethodPost, URL: hongguoSDKRegisterOrigin + hongguoDeviceRegisterPath}
	resp, err := transport.Do(context.Background(), req)
	if err != nil || resp.StatusCode != 444 {
		t.Fatal("first denial not preserved", err)
	}
	if _, err := transport.Do(context.Background(), req); !errors.Is(err, errHongguoSDKRegistrationCooling) || calls != 1 {
		t.Fatal("second registration bypassed denial", calls, err)
	}
}

func TestHongguoSDKRegistrationGateCancellation(t *testing.T) {
	session := &hongguoSDKClientSession{}
	release, err := session.acquireRegistration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := session.acquireRegistration(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled registration acquired slot", err)
	}
}

// ResolvePlayback returns a CENC-protected model together with
// ErrDRMProtected; the mapping must derive the content key instead of the
// caller discarding the model as protected_media.
func TestHongguoSDKProtectedPlaybackMapsCENCKey(t *testing.T) {
	wantKey, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
	playback := &model.Playback{
		Protected:   true,
		KeyMaterial: fixtureHongguoSpadeA(wantKey),
		Streams: []model.Stream{{
			Definition: "1080p", Codec: "h264", Width: 1080, Height: 1920,
			URL: "https://media.test/full.mp4", BackupURL: "https://media.test/backup.mp4",
			Protected: true, Encryption: "cenc-aes-ctr",
		}},
	}
	media, err := hongguoSDKPlaybackToNativeMedia(playback)
	if err != nil {
		t.Fatal(err)
	}
	if len(media.Variants) != 2 {
		t.Fatalf("variants=%d, want primary plus backup", len(media.Variants))
	}
	for _, variant := range media.Variants {
		if !bytes.Equal(variant.CENCKey, wantKey) {
			t.Fatalf("variant CENC key=%x, want %x", variant.CENCKey, wantKey)
		}
	}
	// Unusable key material falls through to native CENC recovery instead
	// of stopping as protected_media.
	playback.KeyMaterial = "fixture-not-a-key"
	_, err = hongguoSDKPlaybackToNativeMedia(playback)
	if !errors.Is(err, errHongguoCENCKeyUnavailable) || errors.Is(err, openhongguo.ErrDRMProtected) {
		t.Fatalf("unusable SDK key material misclassified: %v", err)
	}
	if status, _ := hongguoPlaybackAccessStatus(err); hongguoPlaybackStopsFallback(status) {
		t.Fatalf("unusable SDK key material must not stop fallback: status=%s", status)
	}
}

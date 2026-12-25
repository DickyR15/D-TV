package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	openhongguo "github.com/beilunyang/openhongguo/sdk"
)

// Verify that the candidate's foreground backend selects a complete, compatible stream.
func TestHongguoTHLForegroundPlayback(t *testing.T) {
	const videoID = "7710822671759461439"
	requests := 0
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		requests++
		if request.Method != http.MethodPost || request.URL.Path != "/novel/player/multi_video_model/player/v1" {
			t.Fatalf("unexpected playback route: %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("playback body must be gzip, got %q", request.Header.Get("Content-Encoding"))
		}
		gunzip, err := gzip.NewReader(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err := json.NewDecoder(gunzip).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if mapString(payload, "dr_scene") != "player" {
			t.Fatalf("dr_scene missing: %v", payload["dr_scene"])
		}
		if mapString(nestedMap(payload, "biz_param"), "device_level") != "1" {
			t.Fatalf("device_level must stay 1 for bytevc1: %v", payload["biz_param"])
		}
		ids := anyList(nestedMap(payload, "mixed_video_id_map")["1004"])
		if len(ids) != 1 || ids[0] != videoID {
			t.Fatalf("wrong episode in playback body: %v", ids)
		}
		body := `{"code":0,"data":{"7710822671759461439":{"video_model":{"video_list":[{"main_url":"https://media.test/720.mp4","video_meta":{"codec_type":"h265","definition":"720p"}},{"main_url":"https://media.test/1080.mp4","url_list":["aHR0cHM6Ly9tZWRpYS50ZXN0L2JhY2t1cC5tcDQ="],"video_meta":{"codec_type":"h264","definition":"1080p"},"encrypt_info":{"encrypt":false}},{"main_url":"https://media.test/h266.mp4","video_meta":{"codec_type":"bytevc2","definition":"2160p"}},{"main_url":"https://media.test/preview.mp4","preview":true,"video_meta":{"codec_type":"h264","definition":"2160p"}}]}}}}`
		return sourceFixtureResponse(request, http.StatusOK, body), nil
	})
	client := d.hongguoClient()
	client.state.DeviceID, client.state.InstallID, client.state.Registered = "9001", "9002", true
	ctx := context.WithValue(context.Background(), hongguoPlaybackOriginKey{}, "resolve")
	backend := hongguoSDKPlaybackBackend{downloader: d}
	media, err := backend.resolve(ctx, hongguoPlaybackRequest{seriesID: "123456", videoID: videoID})
	if err != nil {
		t.Fatal(err)
	}
	if media.URL != "https://media.test/1080.mp4" || media.Quality != 1080 || len(media.Variants) != 3 || media.Variants[1].URL != "https://media.test/backup.mp4" || requests != 1 {
		t.Fatalf("unexpected playback selection: quality=%d variants=%d requests=%d", media.Quality, len(media.Variants), requests)
	}
}

func TestHongguoV108TabDoesNotRetryDeniedSession(t *testing.T) {
	calls := 0
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		calls++
		return sourceFixtureResponse(request, http.StatusForbidden, ""), nil
	})
	client := d.hongguoClient()
	client.state.DeviceID, client.state.InstallID, client.state.Registered = "9001", "9002", true
	ctx := context.WithValue(context.Background(), hongguoPlaybackOriginKey{}, "resolve")
	backend := hongguoSDKPlaybackBackend{downloader: d}
	_, err := backend.resolve(ctx, hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"})
	if !errors.Is(err, openhongguo.ErrAuthenticationRequired) || calls != 1 {
		t.Fatalf("expected denial and no retry, calls=%d err=%v", calls, err)
	}
}

func TestHongguoV108TabRejectsWrongEpisodeAndMissingCENCKey(t *testing.T) {
	req := hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"}
	model := map[string]any{"video_list": []any{map[string]any{
		"main_url":     "https://media.test/protected.mp4",
		"video_meta":   map[string]any{"codec_type": "h264", "definition": "1080p"},
		"encrypt_info": map[string]any{"encrypt": true},
	}}}
	entry := map[string]any{"video_model": model}
	// encrypt_info without spade_a is a CENC model missing its key material,
	// not unsupported DRM: it must fall through to the SDK/recovery routes.
	for id, expected := range map[string]error{"123458": errHongguoTHLMissingModel, "123457": errHongguoCENCKeyUnavailable} {
		response := map[string]any{"data": map[string]any{"video_model_data": map[string]any{id: entry}}}
		if _, err := hongguoTabMedia(req, response); !errors.Is(err, expected) {
			t.Fatalf("expected %v, got %v", expected, err)
		}
	}
}

func TestHongguoTHLCompressedResponseAndBackupList(t *testing.T) {
	req := hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"}
	body := []byte(`{"code":0,"data":{"123457":{"video_model":{"video_list":[{"backup_url_3":"https://media.test/third.mp4","backup_url_list":["https://media.test/backup.mp4"],"video_meta":{"codec_type":"h264","definition":"1080p"}}]}}}}`)
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{compressed.Bytes(), append([]byte{0xef, 0xbb, 0xbf}, body...)} {
		result, err := decodeHongguoTHLResponse(raw, "")
		if err != nil {
			t.Fatal(err)
		}
		media, err := hongguoTabMedia(req, result)
		if err != nil || media.Quality != 1080 || len(media.Variants) != 2 {
			t.Fatalf("backup-only model not resolved: quality=%d variants=%d err=%v", media.Quality, len(media.Variants), err)
		}
	}
}

func TestHongguoTHLEmptyBodyAndMissingModelAreDistinct(t *testing.T) {
	if _, err := decodeHongguoTHLResponse(nil, ""); !errors.Is(err, openhongguo.ErrAnonymousLimited) {
		t.Fatalf("expected empty HTTP body classification: %v", err)
	}
	req := hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"}
	result, err := decodeHongguoTHLResponse([]byte(`{"code":0,"data":{}}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hongguoTabMedia(req, result); !errors.Is(err, errHongguoTHLMissingModel) || errors.Is(err, openhongguo.ErrAnonymousLimited) {
		t.Fatalf("expected missing model, not empty HTTP body: %v", err)
	}
}

func TestHongguoTabExplicitFalseRepresentations(t *testing.T) {
	for _, flag := range []any{false, json.Number("0"), float64(0), "0", "false", "FALSE"} {
		for _, key := range []string{"encrypt", "preview", "is_preview", "drm"} {
			if field := hongguoTabUnsupportedField(map[string]any{key: flag}); field != "" {
				t.Fatalf("explicit false flag %s rejected", key)
			}
		}
		if hongguoTabProtected(map[string]any{"encrypt_info": map[string]any{"encrypt": flag}}) {
			t.Fatal("explicit false nested flag rejected")
		}
	}
	for _, value := range []map[string]any{
		{"preview": json.Number("1")}, {"drm": "true"}, {"license_url": "https://license.test"},
		{"encryption_method": "cenc-aes-cbc"},
		{"encrypt_info": map[string]any{"encrypt": false, "unknown": "fixture"}},
		{"encrypt_info": map[string]any{"encrypt": true, "license_url": "https://license.test"}},
	} {
		if !hongguoTabProtected(value) {
			t.Fatal("unsupported protection indication ignored")
		}
	}
	// The supported CENC envelope is not unsupported DRM.
	for _, value := range []map[string]any{
		{"encrypt": true}, {"spade_a": "fixture"}, {"key_seed": "fixture"},
		{"encryption_method": "cenc-aes-ctr"},
		{"encrypt_info": map[string]any{"encrypt": true, "encryption_method": "cenc-aes-ctr", "spade_a": "fixture"}},
	} {
		if hongguoTabProtected(value) {
			t.Fatal("supported CENC envelope rejected as DRM")
		}
	}
	req := hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"}
	result, err := decodeHongguoTHLResponse([]byte(`{"data":{"123457":{"video_model":{"encrypt":0,"video_list":[{"main_url":"https://media.test/full.mp4","preview":"false","video_meta":{"codec_type":"h264","definition":"1080p"}}]}}}}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if media, err := hongguoTabMedia(req, result); err != nil || media.Quality != 1080 {
		t.Fatalf("explicit clear model failed: %v", err)
	}
	result, err = decodeHongguoTHLResponse([]byte(`{"data":{"123457":{"video_model":{"video_list":[{"main_url":"https://media.test/protected.mp4","encrypt_info":{"encrypt":true},"video_meta":{"codec_type":"h264","definition":"1080p"}}]}}}}`), "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = hongguoTabMedia(req, result)
	if !errors.Is(err, errHongguoCENCKeyUnavailable) || errors.Is(err, openhongguo.ErrDRMProtected) || !hongguoTabFailureFallsThrough(err) {
		t.Fatalf("missing CENC key must fall through, got: %v", err)
	}
}

func TestHongguoTabEmptyFallsThroughAndRecoveryKeepsFullChain(t *testing.T) {
	for _, err := range []error{
		openhongguo.ErrAnonymousLimited, errHongguoTHLMissingModel,
		errHongguoTHLInvalidModel, errHongguoSDKPlaybackCooling,
	} {
		if !hongguoTabFailureFallsThrough(err) {
			t.Fatalf("tab failure must fall through to SDK: %v", err)
		}
		if hongguoRecoveryLimitedToWeb(err) {
			t.Fatalf("recovery must keep V5/multi routes for: %v", err)
		}
	}
	for _, err := range []error{
		openhongguo.ErrAuthenticationRequired, openhongguo.ErrRateLimited,
		openhongguo.ErrDRMProtected, openhongguo.ErrSignatureRejected,
		openhongguo.ErrChallengeRequired,
	} {
		if hongguoTabFailureFallsThrough(err) {
			t.Fatalf("policy rejection must not cascade: %v", err)
		}
	}
	if !hongguoRecoveryLimitedToWeb(openhongguo.ErrAuthenticationRequired) {
		t.Fatal("registration/auth rejection must limit recovery to web")
	}
}

// Hongguo's normal full-episode model is CENC: every placement of the
// supported envelope must reach the native selector and yield CENCKey.
func TestHongguoTabCENCShapesReachNativeSelector(t *testing.T) {
	wantKey, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
	spade := fixtureHongguoSpadeA(wantKey)
	req := hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"}
	variant := func(extra map[string]any) map[string]any {
		row := map[string]any{
			"main_url":   "https://media.test/full.mp4",
			"backup_url": "https://media.test/backup.mp4",
			"video_meta": map[string]any{"codec_type": "h264", "definition": "1080p"},
		}
		for key, value := range extra {
			row[key] = value
		}
		return row
	}
	for name, entry := range map[string]map[string]any{
		"variant spade_a": {"video_model": map[string]any{"video_list": []any{variant(map[string]any{"spade_a": spade})}}},
		"variant encrypt_info": {"video_model": map[string]any{"video_list": []any{variant(map[string]any{
			"encrypt_info": map[string]any{"encrypt": true, "encryption_method": "cenc-aes-ctr", "spade_a": spade}})}}},
		"model spade_a": {"video_model": map[string]any{"spade_a": spade, "video_list": []any{variant(nil)}}},
		"entry encrypt_info": {"encrypt_info": map[string]any{"encrypt": true, "spade_a": spade},
			"video_model": map[string]any{"video_list": []any{variant(nil)}}},
		"preview row skipped": {"video_model": map[string]any{"video_list": []any{
			variant(map[string]any{"preview": true, "main_url": "https://media.test/preview.mp4"}),
			variant(map[string]any{"spade_a": spade})}}},
	} {
		t.Run(name, func(t *testing.T) {
			result := map[string]any{"data": map[string]any{"123457": entry}}
			media, err := hongguoTabMedia(req, result)
			if err != nil {
				t.Fatal(err)
			}
			if media.URL != "https://media.test/full.mp4" || media.Quality != 1080 || len(media.Variants) != 2 {
				t.Fatalf("unexpected CENC selection: url=%q quality=%d variants=%d", media.URL, media.Quality, len(media.Variants))
			}
			for _, candidate := range media.Variants {
				if !bytes.Equal(candidate.CENCKey, wantKey) {
					t.Fatalf("variant missing CENC key: %x", candidate.CENCKey)
				}
			}
		})
	}
}

// key_seed-wrapped URLs plus CENC media in one model.
func TestHongguoTabKeySeedURLWithCENC(t *testing.T) {
	wantKey, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
	seed := []byte("D-TV red fruit fixture key seed")
	encryptedURL := fixtureHongguoEncryptedURL(t, "https://media.test/full.mp4", seed)
	req := hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"}
	result := map[string]any{"data": map[string]any{"123457": map[string]any{
		"video_model": map[string]any{
			"key_seed": base64.StdEncoding.EncodeToString(seed),
			"video_list": []any{map[string]any{
				"main_url":     encryptedURL,
				"encrypt_info": map[string]any{"encrypt": true, "encryption_method": "cenc-aes-ctr", "spade_a": fixtureHongguoSpadeA(wantKey)},
				"video_meta":   map[string]any{"codec_type": "h264", "definition": "1080p"},
			}},
		},
	}}}
	media, err := hongguoTabMedia(req, result)
	if err != nil {
		t.Fatal(err)
	}
	if media.URL != "https://media.test/full.mp4" || !bytes.Equal(media.CENCKey, wantKey) {
		t.Fatalf("key_seed/CENC model not resolved: url=%q key=%x", media.URL, media.CENCKey)
	}
}

// Unsupported protection stays a formal protected-media failure.
func TestHongguoTabUnsupportedProtectionStops(t *testing.T) {
	req := hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"}
	for name, row := range map[string]map[string]any{
		"preview only":   {"preview": true},
		"drm flag":       {"drm": true},
		"license url":    {"license_url": "https://license.test"},
		"unknown method": {"encrypt_info": map[string]any{"encrypt": true, "encryption_method": "cenc-aes-cbc", "spade_a": "fixture"}},
	} {
		t.Run(name, func(t *testing.T) {
			row["main_url"] = "https://media.test/full.mp4"
			row["video_meta"] = map[string]any{"codec_type": "h264", "definition": "1080p"}
			result := map[string]any{"data": map[string]any{"123457": map[string]any{
				"video_model": map[string]any{"video_list": []any{row}}}}}
			_, err := hongguoTabMedia(req, result)
			var blocked *hongguoTabProtectionError
			if !errors.Is(err, openhongguo.ErrDRMProtected) || !errors.As(err, &blocked) || hongguoTabFailureFallsThrough(err) {
				t.Fatalf("unsupported protection must stop formally: %v", err)
			}
		})
	}
}

// End to end at the backend boundary: a data_present playback endpoint
// returning the normal CENC model resolves with its key in one request,
// instead of protected_media stopping every fallback.
func TestHongguoTabBackendResolvesCENCModel(t *testing.T) {
	wantKey, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
	spade := fixtureHongguoSpadeA(wantKey)
	const videoID = "7710822671759461439"
	requests := 0
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		requests++
		body := `{"code":0,"data":{"` + videoID + `":{"video_model":{"video_duration":95,"video_list":[{"main_url":"https://media.test/full.mp4","backup_url":"https://media.test/backup.mp4","encrypt_info":{"encrypt":true,"encryption_method":"cenc-aes-ctr","spade_a":"` + spade + `"},"video_meta":{"codec_type":"h264","definition":"1080p"}}]}}}}`
		return sourceFixtureResponse(request, http.StatusOK, body), nil
	})
	client := d.hongguoClient()
	client.state.DeviceID, client.state.InstallID, client.state.Registered = "9001", "9002", true
	ctx := context.WithValue(context.Background(), hongguoPlaybackOriginKey{}, "resolve")
	backend := hongguoSDKPlaybackBackend{downloader: d}
	media, err := backend.resolve(ctx, hongguoPlaybackRequest{seriesID: "123456", videoID: videoID})
	if err != nil {
		t.Fatal(err)
	}
	if requests != 1 || media.URL != "https://media.test/full.mp4" || !bytes.Equal(media.CENCKey, wantKey) || len(media.Variants) != 2 {
		t.Fatalf("CENC backend resolve: requests=%d url=%q key=%x variants=%d", requests, media.URL, media.CENCKey, len(media.Variants))
	}
}

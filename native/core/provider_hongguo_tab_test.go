package core

import (
	"bytes"
	"compress/gzip"
	"context"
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

func TestHongguoV108TabRejectsWrongEpisodeAndProtection(t *testing.T) {
	req := hongguoPlaybackRequest{seriesID: "123456", videoID: "123457"}
	model := map[string]any{"video_list": []any{map[string]any{
		"main_url": "https://media.test/protected.mp4",
		"video_meta": map[string]any{"codec_type": "h264", "definition": "1080p"},
		"encrypt_info": map[string]any{"encrypt": true},
	}}}
	entry := map[string]any{"video_model": model}
	for id, expected := range map[string]error{"123458": errHongguoTHLMissingModel, "123457": openhongguo.ErrDRMProtected} {
		response := map[string]any{"data": map[string]any{"video_model_data": map[string]any{id: entry}}}
		if _, err := hongguoTabClearMedia(req, response); !errors.Is(err, expected) {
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
		media, err := hongguoTabClearMedia(req, result)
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
	if _, err := hongguoTabClearMedia(req, result); !errors.Is(err, errHongguoTHLMissingModel) || errors.Is(err, openhongguo.ErrAnonymousLimited) {
		t.Fatalf("expected missing model, not empty HTTP body: %v", err)
	}
}

func TestHongguoTabExplicitFalseRepresentations(t *testing.T) {
	for _,flag:=range []any{false,json.Number("0"),float64(0),"0","false","FALSE"} {
		for _,key:=range []string{"encrypt","preview","is_preview","drm"} {
			if field:=hongguoTabProtectionField(map[string]any{key:flag});field!=""{t.Fatalf("explicit false flag %s rejected",key)}
		}
		if hongguoTabProtected(map[string]any{"encrypt_info":map[string]any{"encrypt":flag}}){t.Fatal("explicit false nested flag rejected")}
	}
	for _,value:=range []map[string]any{
		{"encrypt":true},{"preview":json.Number("1")},{"drm":"true"},{"spade_a":"0"},{"key_seed":"false"},
		{"encrypt_info":map[string]any{"encrypt":false,"unknown":"fixture"}},
	}{
		if !hongguoTabProtected(value){t.Fatal("protection indication ignored")}
	}
	req:=hongguoPlaybackRequest{seriesID:"123456",videoID:"123457"}
	result,err:=decodeHongguoTHLResponse([]byte(`{"data":{"123457":{"video_model":{"encrypt":0,"video_list":[{"main_url":"https://media.test/full.mp4","preview":"false","video_meta":{"codec_type":"h264","definition":"1080p"}}]}}}}`),"")
	if err!=nil{t.Fatal(err)}
	if media,err:=hongguoTabClearMedia(req,result);err!=nil||media.Quality!=1080{t.Fatalf("explicit clear model failed: %v",err)}
	result,err=decodeHongguoTHLResponse([]byte(`{"data":{"123457":{"video_model":{"video_list":[{"main_url":"https://media.test/protected.mp4","encrypt_info":{"encrypt":true},"video_meta":{"codec_type":"h264","definition":"1080p"}}]}}}}`),"")
	if err!=nil{t.Fatal(err)}
	_,err=hongguoTabClearMedia(req,result)
	var blocked *hongguoTabProtectionError
	if !errors.Is(err,openhongguo.ErrDRMProtected)||!errors.As(err,&blocked)||blocked.stage!="stream"||blocked.field!="encrypt_info"{t.Fatalf("protection diagnosis missing: %v",err)}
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

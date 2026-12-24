package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHongguoPrivatePresetSelection(t *testing.T) {
	previous := hongguoPrivatePreset
	t.Cleanup(func() { hongguoPrivatePreset = previous })
	hongguoPrivatePreset = hongguoPrivatePresetData{}
	preset, _ := pureCorePresetByID(sourceHongguo)
	if preset.Version != hongguoPresetVersion || preset.SHA256 != hongguoPresetSHA256 {
		t.Fatal("public fallback changed")
	}
	fixture := "fixture-private-script"
	hongguoPrivatePreset = hongguoPrivatePresetData{Version: "1.1.0-dev.24", SHA256: sha256Hex([]byte(fixture)), Script: fixture}
	preset, _ = pureCorePresetByID(sourceHongguo)
	if preset.Version != "1.1.0-dev.24" {
		t.Fatal("private staged preset was not selected")
	}
	if raw, ok := verifiedBundledScript(preset); !ok || raw != fixture {
		t.Fatal("verified private fixture not selected")
	}
	hongguoPrivatePreset.Script += "tampered"
	preset, _ = pureCorePresetByID(sourceHongguo)
	if _, ok := verifiedBundledScript(preset); ok {
		t.Fatal("tampered private preset must fail closed")
	}
}

type privateDetailFixtureTransport func(*http.Request) (*http.Response, error)

func (fn privateDetailFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

// Run this test only in the private build that actually stages dev.24.
func TestStagedHongguoDetailEmptyResponseFixture(t *testing.T) {
	if hongguoPrivatePreset.Version == "" {
		t.Skip("private preset not staged in this public build")
	}
	if hongguoPrivatePreset.Version != "1.1.0-dev.24" {
		t.Fatal("unexpected staged version")
	}
	for _, tc := range []struct {
		name   string
		denied bool
	}{
		{name: "empty response then validated episode"},
		{name: "explicit HTTP 403 does not retry", denied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			useFakeBuiltinSigning(t)
			root := t.TempDir()
			importPureCorePresets(root)
			dir := pureCoreSourcesDir(root)
			saveGuestDeviceSession(dir, sourceHongguo, `{"iid":"12345678901","device_id":"12345678902","cdid":"12345678-1234-1234-1234-123456789012"}`)
			const seriesID = "1234567890123456789"
			const videoID = "1234567890123456790"
			detail := map[string]any{"series_id_str": seriesID, "series_title": "Synthetic fixture", "episode_cnt": 1,
				"video_list": []any{map[string]any{"vid": videoID, "vid_index": 1}}}
			calls := 0
			transport := privateDetailFixtureTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/novel/player/video_detail/v1/" && req.URL.Path != "/novel/player/multi_video_detail/v1/" {
					return nil, fmt.Errorf("unexpected fixture operation")
				}
				calls++
				status, body := http.StatusOK, ""
				if tc.denied {
					status = http.StatusForbidden
				} else if calls > 1 {
					entry := map[string]any{"video_data": detail}
					var data any = entry
					if req.URL.Path == "/novel/player/multi_video_detail/v1/" {
						data = map[string]any{seriesID: entry}
					}
					raw, _ := json.Marshal(map[string]any{"code": 0, "data": data})
					body = string(raw)
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})
			reply, err := invokePureCoreModuleWithTransport(ctx, root, sourceHongguo, "detail", []any{seriesID}, transport)
			if tc.denied {
				if err == nil || !strings.Contains(err.Error(), "HTTP_403") || calls != 1 {
					t.Fatalf("access rejection did not stop: %v; calls=%d", err, calls)
				}
				return
			}
			if err != nil || calls != 2 {
				t.Fatalf("dev.24 detail fixture failed: %v; calls=%d", err, calls)
			}
			rows, _ := reply["list"].([]any)
			if len(rows) != 1 {
				t.Fatal("fixture did not produce exactly one series")
			}
			row, _ := rows[0].(map[string]any)
			play, _ := row["vod_play_url"].(string)
			if row["vod_id"] != seriesID || !strings.Contains(play, videoID) {
				t.Fatal("fixture detail did not preserve the validated episode identity")
			}
		})
	}
}

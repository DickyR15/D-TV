package core

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// EMPTY_RESPONSE stage switching (Chen 2026-12-24): native detail must
// try the V5-signed stage first, fall to the legacy stage once on an
// empty body, and classify both stages in the formal error. It must
// never repeat the same stage or churn guest registrations.
func TestHongguoAppDetailStageSwitching(t *testing.T) {
	const seriesID = "7681903520873729048"
	detailBody := `{"code":0,"data":{"video_data":{"series_id_str":"` + seriesID +
		`","series_title":"合成短劇","episode_cnt":"2","video_list":[` +
		`{"vid":"7681903520873729049","vid_index":"1","series_id":"` + seriesID + `"},` +
		`{"vid":"7681903520873729050","vid_index":"2","series_id":"` + seriesID + `"}]}}}`

	type captured struct {
		medusa string
		body   string
	}
	run := func(t *testing.T, bodies []string) ([]captured, hongguoDetailEntry, error) {
		t.Helper()
		var requests []captured
		d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
			body, _ := io.ReadAll(request.Body)
			requests = append(requests, captured{
				medusa: request.Header.Get("X-Medusa"), body: string(body),
			})
			index := len(requests) - 1
			if index >= len(bodies) {
				index = len(bodies) - 1
			}
			return sourceFixtureResponse(request, http.StatusOK, bodies[index]), nil
		})
		entry, err := d.hongguoAppDetail(context.Background(), seriesID)
		return requests, entry, err
	}

	t.Run("v5 stage first with biz_param", func(t *testing.T) {
		requests, entry, err := run(t, []string{detailBody})
		if err != nil || len(entry.Chapters) != 2 {
			t.Fatalf("V5 detail failed: entry=%+v err=%v", entry, err)
		}
		if len(requests) != 1 || requests[0].medusa == "" {
			t.Fatalf("first stage must be one V5-signed request: %+v", requests)
		}
		if !strings.Contains(requests[0].body, `"biz_param"`) ||
			!strings.Contains(requests[0].body, `"series_id":"`+seriesID+`"`) {
			t.Fatalf("V5 detail body shape wrong: %s", requests[0].body)
		}
	})

	t.Run("empty v5 falls to legacy once", func(t *testing.T) {
		requests, entry, err := run(t, []string{"", detailBody})
		if err != nil || len(entry.Chapters) != 2 {
			t.Fatalf("legacy stage detail failed: entry=%+v err=%v", entry, err)
		}
		if len(requests) != 2 || requests[0].medusa == "" || requests[1].medusa != "" {
			t.Fatalf("stage order must be V5 then legacy: %+v", requests)
		}
	})

	t.Run("both empty classify stages", func(t *testing.T) {
		requests, _, err := run(t, []string{"", ""})
		if err == nil {
			t.Fatal("empty stages must fail formally")
		}
		if len(requests) != 2 {
			t.Fatalf("exactly two stage attempts expected, got %d", len(requests))
		}
		for _, marker := range []string{
			"EMPTY_RESPONSE", "stage=detail_v5", "stage=detail_legacy",
			"status=200", "body_bytes=0",
		} {
			if !strings.Contains(err.Error(), marker) {
				t.Fatalf("formal error missing %q: %v", marker, err)
			}
		}
	})
}

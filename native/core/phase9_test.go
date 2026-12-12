package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func phase9RankingRows(page int) []map[string]any {
	rows := make([]map[string]any, 0, 20)
	for i := 1; i <= 20; i++ {
		rank := (page-1)*20 + i
		id := fmt.Sprintf("7681903520873729%03d", rank)
		rows = append(rows, map[string]any{
			"id": id, "seriesId": id, "rank": rank,
			"title": fmt.Sprintf("劇%d", rank), "heatText": "1亿热度",
		})
	}
	return rows
}

// The official website board returns all five pages in the page-1
// reply, pages 2-5 fetched in parallel, merged by rank.
func TestHongguoRankingTop100ParallelMerge(t *testing.T) {
	board, _ := findRankingBoard("hongguo-ai")
	var calls atomic.Int32
	d := rankingTestDownloader(t, func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		page, err := strconv.Atoi(request.URL.Query().Get("page"))
		if err != nil {
			page = 1
		}
		time.Sleep(200 * time.Millisecond)
		return rankingHTTPResponse(request, 200,
			rankingFixtureWithTotalPages(board, page, phase9RankingRows(page), 5)), nil
	})
	start := time.Now()
	result, err := d.loadHongguoRankingTop100(context.Background(), board, false)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 100 || result.HasMore || result.Page != 5 {
		t.Fatalf("items=%d hasMore=%v page=%d, want 100/false/5", len(result.Items), result.HasMore, result.Page)
	}
	for i, item := range result.Items {
		if item.Rank != i+1 {
			t.Fatalf("item %d rank=%d, want %d", i, item.Rank, i+1)
		}
		if item.Drama.Source != sourceHongguo || item.Drama.ID != "hongguo:"+item.Drama.SourceID {
			t.Fatalf("ranked drama identity changed: %+v", item.Drama)
		}
	}
	// Sequential would take >=1s; page 1 + parallel 2-5 is ~400ms.
	if elapsed >= 800*time.Millisecond {
		t.Fatalf("top100 took %s, pages 2-5 were not parallel", elapsed)
	}
	// The native rankings.json cache now paints the board instantly.
	cached := d.cachedRankingTop100(board)
	if len(cached.Items) != 100 || cached.Items[99].Rank != 100 {
		t.Fatalf("cached top100 items=%d, want 100", len(cached.Items))
	}
	if calls.Load() != 5 {
		t.Fatalf("calls=%d, want exactly 5 pages", calls.Load())
	}
}

// A page failure without cache is a formal error, never a partial
// board presented as complete.
func TestHongguoRankingTop100PageFailureIsFormalError(t *testing.T) {
	board, _ := findRankingBoard("hongguo-hot")
	d := rankingTestDownloader(t, func(request *http.Request) (*http.Response, error) {
		page, err := strconv.Atoi(request.URL.Query().Get("page"))
		if err != nil {
			page = 1
		}
		if page == 3 {
			return rankingHTTPResponse(request, 503, "unavailable"), nil
		}
		return rankingHTTPResponse(request, 200,
			rankingFixtureWithTotalPages(board, page, phase9RankingRows(page), 5)), nil
	})
	if _, err := d.loadHongguoRankingTop100(context.Background(), board, false); err == nil {
		t.Fatal("page failure must surface as an error")
	}
}

func TestNativeCoverTransientErrorClassification(t *testing.T) {
	transient := []error{
		context.DeadlineExceeded,
		&nativeCoverHTTPStatusError{StatusCode: 429},
		&nativeCoverHTTPStatusError{StatusCode: 503},
	}
	for _, err := range transient {
		if !nativeCoverTransientError(err) {
			t.Fatalf("%v must be transient", err)
		}
	}
	permanent := []error{
		nil, context.Canceled, errors.New("invalid image"),
		&nativeCoverHTTPStatusError{StatusCode: 403},
		&nativeCoverHTTPStatusError{StatusCode: 404},
	}
	for _, err := range permanent {
		if nativeCoverTransientError(err) {
			t.Fatalf("%v must not be transient", err)
		}
	}
}

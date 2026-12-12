package jsworker

import (
	"context"
	"encoding/json"
	"testing"
)

// Category raw pages are ~6 rows. AggregateCategory returns chunks of
// at least 24 unique rows (phase 15: halved from 48 so each chunk
// fills faster), replaying earlier chunks in the same VM so
// chunk 2 continues where chunk 1 stopped without overlap.
func TestAggregateCategoryChunks(t *testing.T) {
	script := `
let expectedPage = 1;
module.exports = {
  category: async (tid, page, filter, extend) => {
    if (page !== expectedPage) return {page, hasMore:false, list:[]};
    expectedPage++;
    const list = [];
    const count = page === 1 ? 24 : 6;
    const base = page === 1 ? 0 : 24 + (page - 2) * 6;
    for (let i = 1; i <= count; i++) {
      list.push({vod_id: String(base + i)});
    }
    return {page, hasMore: page < 40, list};
  },
};`
	seen := map[string]bool{}
	for chunk := 1; chunk <= 2; chunk++ {
		raw, _ := json.Marshal(Request{
			Script: script, Method: "category",
			Args:              []any{"all", chunk, false, map[string]any{"initialBatch": 24}},
			AggregateCategory: true,
		})
		got, err := Evaluate(context.Background(), raw, false)
		if err != nil {
			t.Fatal(err)
		}
		var reply struct {
			Page    int  `json:"page"`
			HasMore bool `json:"hasMore"`
			List    []struct {
				ID string `json:"vod_id"`
			} `json:"list"`
		}
		if json.Unmarshal([]byte(got), &reply) != nil {
			t.Fatalf("chunk %d reply invalid: %s", chunk, got)
		}
		want := 24
		if chunk == 1 {
			want = 24 // initialBatch first screen, not aggregated
		}
		if reply.Page != chunk || !reply.HasMore || len(reply.List) < want {
			t.Fatalf("chunk %d page=%d hasMore=%v rows=%d, want >=%d rows",
				chunk, reply.Page, reply.HasMore, len(reply.List), want)
		}
		for _, row := range reply.List {
			if seen[row.ID] {
				t.Fatalf("chunk %d repeats row %s", chunk, row.ID)
			}
			seen[row.ID] = true
		}
	}
}

// Phase 15: each signed raw-page fetch consumes several
// getRandomValues calls; aggregate chunk 6 replay exhausted the
// default 64-call entropy quota and scrolling failed outright.
// Aggregate invokes get a scaled (still bounded) quota.
func TestAggregateCategoryRandomQuota(t *testing.T) {
	script := `
let expectedPage = 1;
module.exports = {
  category: async (tid, page, filter, extend) => {
    if (page !== expectedPage) return {page, hasMore:false, list:[]};
    expectedPage++;
    for (let i = 0; i < 8; i++) crypto.getRandomValues(new Uint8Array(16));
    const list = [];
    const count = page === 1 ? 24 : 6;
    const base = page === 1 ? 0 : 24 + (page - 2) * 6;
    for (let i = 1; i <= count; i++) list.push({vod_id: String(base + i)});
    return {page, hasMore: page < 60, list};
  },
};`
	for chunk := 1; chunk <= 8; chunk++ {
		raw, _ := json.Marshal(Request{
			Script: script, Method: "category",
			Args:              []any{"all", chunk, false, map[string]any{"initialBatch": 24}},
			AggregateCategory: true,
			ApprovedDomains:   []string{"example.com"},
		})
		got, err := Evaluate(context.Background(), raw, true)
		if err != nil {
			t.Fatalf("chunk %d: %v", chunk, err)
		}
		var reply struct {
			List []struct {
				ID string `json:"vod_id"`
			} `json:"list"`
		}
		if json.Unmarshal([]byte(got), &reply) != nil || len(reply.List) < 24 {
			t.Fatalf("chunk %d rows=%d reply=%s", chunk, len(reply.List), got)
		}
	}
}

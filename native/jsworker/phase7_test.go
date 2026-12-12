package jsworker

import (
	"context"
	"encoding/json"
	"testing"
)

// Paged module methods keep cursor state in JS memory (the Hongguo
// preset's paged() states Map). A disposable VM per invoke loses it, so
// page>=3 used to return an empty list. The host must replay earlier
// pages in the same VM to rebuild the cursor chain.
func TestPagedMethodReplaysEarlierPages(t *testing.T) {
	script := `
const cursors = new Map();
async function paged(page) {
  if (page === 1) {
    cursors.set(2, "c2");
    return {page:1, hasMore:true, list:[{vod_id:"1"}]};
  }
  const cursor = cursors.get(page);
  if (!cursor) return {page, hasMore:false, list:[]};
  cursors.set(page + 1, "c" + (page + 1));
  return {page, hasMore:true, list:[{vod_id:String(page)}]};
}
module.exports = {
  rankings: (board, page) => paged(page),
  category: (tid, page, filter, extend) => paged(page),
  recommendations: (genre, page) => paged(page),
};`
	for _, tc := range []struct {
		method string
		args   []any
	}{
		{"rankings", []any{"board", 4}},
		{"category", []any{"all", 3, map[string]any{}, map[string]any{}}},
		{"recommendations", []any{"all", 5}},
	} {
		raw, _ := json.Marshal(Request{Script: script, Method: tc.method, Args: tc.args})
		got, err := Evaluate(context.Background(), raw, false)
		if err != nil {
			t.Fatalf("%s: %v", tc.method, err)
		}
		var reply struct {
			Page int `json:"page"`
			List []struct {
				ID string `json:"vod_id"`
			} `json:"list"`
		}
		if json.Unmarshal([]byte(got), &reply) != nil || len(reply.List) != 1 {
			t.Fatalf("%s page replay failed: %s", tc.method, got)
		}
	}
}

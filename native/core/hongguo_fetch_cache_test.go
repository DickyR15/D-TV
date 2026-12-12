package core

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type countingTransport struct {
	calls  int
	status int
	cookie bool
}

func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.calls++
	header := http.Header{"Content-Type": {"application/json"}}
	if c.cookie {
		header.Set("Set-Cookie", "x=1")
	}
	status := c.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
		Request:    req,
	}, nil
}

func cacheTestRequest(t *testing.T, method, rawURL string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// Phase 15: replay fetches differ only by _rticket/ts and must hit the
// cache; semantic params, non-GET, non-bookapi and error/cookie
// responses must not.
func TestHongguoFetchCacheReplayHit(t *testing.T) {
	now := time.Now()
	cache := &hongguoFetchCache{entries: map[string]*hongguoFetchCacheEntry{}, now: func() time.Time { return now }}
	base := &countingTransport{}
	transport := &hongguoCachingTransport{base: base, cache: cache}
	const page = "https://reading.snssdk.com/reading/bookapi/bookmall/cell/change/v?offset=40&selected_items=all"
	for _, raw := range []string{
		page + "&_rticket=111&ts=111",
		page + "&_rticket=222&ts=222", // replay: volatile params only
	} {
		resp, err := transport.RoundTrip(cacheTestRequest(t, http.MethodGet, raw))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != `{"ok":true}` {
			t.Fatalf("body=%s", body)
		}
	}
	if base.calls != 1 {
		t.Fatalf("replay did not hit cache: calls=%d", base.calls)
	}
	// Different semantic params miss.
	if _, err := transport.RoundTrip(cacheTestRequest(t, http.MethodGet,
		"https://reading.snssdk.com/reading/bookapi/bookmall/cell/change/v?offset=80&selected_items=all&_rticket=333")); err != nil {
		t.Fatal(err)
	}
	if base.calls != 2 {
		t.Fatalf("semantic change must miss: calls=%d", base.calls)
	}
	// TTL expiry misses.
	now = now.Add(hongguoFetchCacheTTL + time.Second)
	if _, err := transport.RoundTrip(cacheTestRequest(t, http.MethodGet, page+"&_rticket=444")); err != nil {
		t.Fatal(err)
	}
	if base.calls != 3 {
		t.Fatalf("expired entry must miss: calls=%d", base.calls)
	}
	// Non-GET and non-bookapi never cache.
	for _, req := range []*http.Request{
		cacheTestRequest(t, http.MethodPost, page),
		cacheTestRequest(t, http.MethodGet, "https://reading.snssdk.com/reading/user/subscribe/list/v?offset=0"),
		cacheTestRequest(t, http.MethodGet, "https://example.com/reading/bookapi/x?offset=0"),
	} {
		if _, err := transport.RoundTrip(req); err != nil {
			t.Fatal(err)
		}
	}
	if base.calls != 6 {
		t.Fatalf("uncacheable requests must pass through: calls=%d", base.calls)
	}
}

func TestHongguoFetchCacheSkipsErrorAndCookie(t *testing.T) {
	for _, base := range []*countingTransport{
		{status: http.StatusInternalServerError},
		{cookie: true},
	} {
		cache := &hongguoFetchCache{entries: map[string]*hongguoFetchCacheEntry{}, now: time.Now}
		transport := &hongguoCachingTransport{base: base, cache: cache}
		const raw = "https://reading.snssdk.com/reading/bookapi/bookmall/tab/v?tab_type=8"
		for i := 0; i < 2; i++ {
			resp, err := transport.RoundTrip(cacheTestRequest(t, http.MethodGet, raw))
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		if base.calls != 2 {
			t.Fatalf("error/cookie response cached: calls=%d", base.calls)
		}
	}
}

func TestWrapHongguoFetchCacheMethods(t *testing.T) {
	base := &countingTransport{}
	for _, method := range []string{"category", "rankings", "recommendations"} {
		if _, ok := wrapHongguoFetchCache(base, method).(*hongguoCachingTransport); !ok {
			t.Fatalf("%s must be cached", method)
		}
	}
	for _, method := range []string{"play", "detail", "search", "accountRequest", "home"} {
		if wrapHongguoFetchCache(base, method) != http.RoundTripper(base) {
			t.Fatalf("%s must not be cached", method)
		}
	}
}

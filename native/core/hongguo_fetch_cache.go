package core

import (
	"bytes"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Category/rankings pagination keeps its cursor in JS memory, and each
// D-TV invoke is a disposable VM, so chunk N replays every earlier raw
// page fetch before fetching new rows. Measured 2026-12-12: each replay
// fetch costs ~1.4-1.7s, so chunk times grew 10.7s -> 16.7s -> 34.6s
// and chunk 4 failed upstream. The replay requests are semantically
// identical to the originals (only the _rticket/ts timestamps differ),
// so a short-lived in-memory cache of catalog GET responses turns the
// replay into cache hits and each chunk only pays for its new pages.
//
// Safety bounds: GET only, bookapi paths on snssdk.com only, HTTP 200
// only, no Set-Cookie responses, 5-minute TTL, bounded entries/bytes,
// process memory only (never disk). Signing headers are not part of
// the key and are never stored; cached bodies are catalog JSON the
// module itself requested.
const (
	hongguoFetchCacheTTL        = 5 * time.Minute
	hongguoFetchCacheMaxEntries = 512
	hongguoFetchCacheMaxBytes   = 64 << 20
	hongguoFetchCacheMaxBody    = 8 << 20
)

type hongguoFetchCacheEntry struct {
	status  int
	header  http.Header
	body    []byte
	expires time.Time
}

type hongguoFetchCache struct {
	mu      sync.Mutex
	entries map[string]*hongguoFetchCacheEntry
	order   []string
	bytes   int
	now     func() time.Time
}

var sharedHongguoFetchCache = &hongguoFetchCache{
	entries: map[string]*hongguoFetchCacheEntry{},
	now:     time.Now,
}

func hongguoFetchCacheKey(req *http.Request) (string, bool) {
	if req.Method != http.MethodGet || req.URL == nil {
		return "", false
	}
	host := strings.ToLower(req.URL.Hostname())
	if host != "snssdk.com" && !strings.HasSuffix(host, ".snssdk.com") {
		return "", false
	}
	if !strings.Contains(req.URL.Path, "/bookapi/") {
		return "", false
	}
	query := req.URL.Query()
	// Volatile per-request timestamps: the only difference between an
	// original page fetch and its replay in a later chunk invoke.
	query.Del("_rticket")
	query.Del("ts")
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(host)
	b.WriteString(req.URL.Path)
	for _, key := range keys {
		for _, value := range query[key] {
			b.WriteByte(0)
			b.WriteString(key)
			b.WriteByte('=')
			b.WriteString(value)
		}
	}
	return b.String(), true
}

func (c *hongguoFetchCache) get(key string) (*hongguoFetchCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	if c.now().After(entry.expires) {
		c.removeLocked(key)
		return nil, false
	}
	return entry, true
}

func (c *hongguoFetchCache) removeLocked(key string) {
	if entry, ok := c.entries[key]; ok {
		c.bytes -= len(entry.body)
		delete(c.entries, key)
	}
}

func (c *hongguoFetchCache) put(key string, entry *hongguoFetchCacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removeLocked(key)
	c.entries[key] = entry
	c.order = append(c.order, key)
	c.bytes += len(entry.body)
	for len(c.entries) > hongguoFetchCacheMaxEntries || c.bytes > hongguoFetchCacheMaxBytes {
		if len(c.order) == 0 {
			break
		}
		oldest := c.order[0]
		c.order = c.order[1:]
		c.removeLocked(oldest)
	}
}

type hongguoCachingTransport struct {
	base  http.RoundTripper
	cache *hongguoFetchCache
}

func (t *hongguoCachingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	key, cacheable := hongguoFetchCacheKey(req)
	if cacheable {
		if entry, ok := t.cache.get(key); ok {
			return &http.Response{
				Status:        http.StatusText(entry.status),
				StatusCode:    entry.status,
				Proto:         "HTTP/1.1",
				ProtoMajor:    1,
				ProtoMinor:    1,
				Header:        entry.header.Clone(),
				Body:          io.NopCloser(bytes.NewReader(entry.body)),
				ContentLength: int64(len(entry.body)),
				Request:       req,
			}, nil
		}
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil || !cacheable || resp.StatusCode != http.StatusOK ||
		len(resp.Header.Values("Set-Cookie")) > 0 {
		return resp, err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, hongguoFetchCacheMaxBody+1))
	resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	if len(body) <= hongguoFetchCacheMaxBody {
		t.cache.put(key, &hongguoFetchCacheEntry{
			status:  resp.StatusCode,
			header:  resp.Header.Clone(),
			body:    body,
			expires: t.cache.now().Add(hongguoFetchCacheTTL),
		})
	}
	return resp, nil
}

// wrapHongguoFetchCache applies the replay cache only to the paged
// catalog methods whose invokes replay earlier pages. Play/detail/
// search/account traffic is never cached.
func wrapHongguoFetchCache(transport http.RoundTripper, method string) http.RoundTripper {
	if transport == nil {
		return transport
	}
	switch method {
	case "category", "rankings", "recommendations":
		return &hongguoCachingTransport{base: transport, cache: sharedHongguoFetchCache}
	default:
		return transport
	}
}

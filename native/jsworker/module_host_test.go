package jsworker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type moduleTestTransport struct {
	pages map[string]moduleTestPage
}

type moduleTestPage struct {
	status   int
	body     string
	location string
}

func (t moduleTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	page, ok := t.pages[req.URL.String()]
	if !ok {
		page = moduleTestPage{status: 404, body: "not found"}
	}
	header := http.Header{}
	if page.location != "" {
		header.Set("Location", page.location)
	}
	return &http.Response{
		StatusCode: page.status,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(page.body)),
		Request:    req,
	}, nil
}

type moduleTestCache struct{ values map[string]string }

func (c *moduleTestCache) Get(key string) (string, bool) {
	value, ok := c.values[key]
	return value, ok
}

func (c *moduleTestCache) Set(key, value string, ttl time.Duration) {
	c.values[key] = value
}

const moduleTestScript = `
module.exports = {
  categories() { return [{id: "1", name: "電影"}]; },
  catalogPage(page, category) {
    const res = host.fetch({url: "https://www.example.com/list?page=" + page,
      headers: {Referer: "https://www.example.com/", "User-Agent": "Test"},
      timeoutMs: 5000, acceptStatus: [403]});
    return {items: [{id: host.dramaId("42"), source: host.source, sourceId: "42",
      title: "片名", cover: "https://img.example.com/c.jpg"}],
      hasMore: res.status === 200 && res.body.indexOf("next") >= 0};
  },
  detail(sourceId) {
    host.cacheSet("k", "v", 60000);
    const digest = host.hexEncode(host.sha256(host.utf8Encode("abc")));
    return {drama: {id: host.dramaId(sourceId), sourceId: sourceId, title: digest.slice(0, 8)},
      chapters: [{id: host.chapterId(sourceId, "1-2"), title: "1",
        pageUrl: "https://www.example.com/play/1-2.html"}],
      cached: host.cacheGet("k")};
  },
  resolveMedia(task) {
    const parsed = host.parseUrl(task.chapter.pageUrl);
    if (parsed.hostname !== "www.example.com") throw new Error("bad page");
    return host.prepareWebMedia({url: "https://cdn.example.net/v.m3u8",
      referer: "https://www.example.com/"}, "test");
  },
  search() { throw new Error("KKYS CF_CHALLENGE：站點要求人机验证"); }
};
`

func moduleTestRequest(method string, args []any) ModuleRequest {
	return ModuleRequest{
		Script: moduleTestScript, Source: "kkys", Method: method, Args: args,
		ApprovedDomains: []string{"example.com"},
		Transport: moduleTestTransport{pages: map[string]moduleTestPage{
			"https://www.example.com/list?page=1":      {status: 302, location: "https://www.example.com/list2?page=1&x=1"},
			"https://www.example.com/list2?page=1&x=1": {status: 200, body: "next"},
		}},
		Cache: &moduleTestCache{values: map[string]string{}},
	}
}

func TestEvaluateManifestModuleCatalogRedirect(t *testing.T) {
	raw, err := EvaluateManifestModule(context.Background(),
		moduleTestRequest("catalogPage", []any{1, "1", nil}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"kkys:42"`) || !strings.Contains(raw, `"hasMore":true`) {
		t.Fatalf("unexpected reply: %s", raw)
	}
}

func TestEvaluateManifestModuleDetailAndResolve(t *testing.T) {
	raw, err := EvaluateManifestModule(context.Background(),
		moduleTestRequest("detail", []any{"42"}))
	if err != nil {
		t.Fatal(err)
	}
	// sha256("abc") starts ba7816bf; chapter id and cache round-trip.
	if !strings.Contains(raw, "ba7816bf") || !strings.Contains(raw, `"kkys:42:1-2"`) ||
		!strings.Contains(raw, `"cached":"v"`) {
		t.Fatalf("unexpected reply: %s", raw)
	}
	raw, err = EvaluateManifestModule(context.Background(),
		moduleTestRequest("resolveMedia", []any{map[string]any{
			"dramaId": "kkys:42",
			"chapter": map[string]any{"id": "kkys:42:1-2", "pageUrl": "https://www.example.com/play/1-2.html"},
		}}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "cdn.example.net") {
		t.Fatalf("unexpected reply: %s", raw)
	}
}

func TestEvaluateManifestModuleChallengeCode(t *testing.T) {
	_, err := EvaluateManifestModule(context.Background(),
		moduleTestRequest("search", []any{1, "x", nil}))
	if err == nil || !strings.Contains(err.Error(), "CF_CHALLENGE") {
		t.Fatalf("expected CF_CHALLENGE, got %v", err)
	}
}

func TestEvaluateManifestModuleRejectsUnapprovedDomain(t *testing.T) {
	req := moduleTestRequest("catalogPage", []any{1, "1", nil})
	req.Script = `module.exports = {catalogPage() {
		return host.fetch({url: "https://evil.example.org/"});
	}};`
	if _, err := EvaluateManifestModule(context.Background(), req); err == nil {
		t.Fatal("expected domain rejection")
	}
}

func TestModuleErrorStripsJSStack(t *testing.T) {
	cases := map[string]string{
		"Error: KKYS 没有分类  at catalogPage (<eval>:299:11(10))":                                                              "KKYS 没有分类",
		"TypeError: 公開網路請求失敗或不符合宿主限制（DTV_FETCH_TIMEOUT） at duanjuapp/native/jsworker.EvaluateManifestModule.func4 (native)": "公開網路請求失敗或不符合宿主限制（DTV_FETCH_TIMEOUT）",
		"Error: 一般錯誤": "一般錯誤",
	}
	for input, want := range cases {
		if got := moduleError(errors.New(input)).Error(); got != want {
			t.Fatalf("moduleError(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestManifestHostDecodeShims(t *testing.T) {
	script := `
module.exports = {
  categories() {
    const b64 = host.utf8Decode(host.base64Decode("aHR0cHM6Ly9jZG4uZXhhbXBsZS5jb20vaS5tM3U4"));
    const hex = host.utf8Decode(host.hexDecode("68747470733a2f2f63646e2e6578616d706c652e636f6d2f692e6d337538"));
    const media = host.finishMedia({url: b64, referer: "https://www.example.com/"});
    return [{id: media.url === hex ? "ok" : "mismatch", name: media.referer}];
  }
};`
	raw, err := EvaluateManifestModule(context.Background(), ModuleRequest{
		Script: script, Source: "xykk", Method: "categories",
		ApprovedDomains: []string{"example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"ok"`) {
		t.Fatalf("decode shims failed: %s", raw)
	}
}

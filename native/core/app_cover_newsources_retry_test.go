package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Poster hotlink-policy retries cover the new restricted /
// verification sources and never the verified Jable/supjav paths.
func TestNativeCoverRetrySourceScope(t *testing.T) {
	for _, source := range []string{
		sourceXMOREX, sourceAV123, source7MMTV, sourceRou, sourceSex8zy,
		sourceGetAV, source5lxtv, sourceJavrate, sourceHuaduys, sourceXO,
	} {
		if !nativeCoverRetrySource(source) {
			t.Fatalf("nativeCoverRetrySource(%q) = false, want true", source)
		}
	}
	for _, source := range []string{sourceJable, sourceSupJav, "hongguo", ""} {
		if nativeCoverRetrySource(source) {
			t.Fatalf("nativeCoverRetrySource(%q) = true, want false", source)
		}
	}
}

// The attempt matrix keeps the harvested address + detail Referer
// first, then policy variants (root/no Referer, https upgrade,
// desktop UA), all gated behind a policy answer.
func TestNativeCoverAttemptsMatrix(t *testing.T) {
	d := &Downloader{}
	drama := nativeDrama{
		ID: "xmorex:0123456789abcdef0123", Source: sourceXMOREX,
		SourceID: "0123456789abcdef0123",
	}
	address := "http://img.example/a.jpg"
	referer := nativeCoverRefererForDrama(d, drama, address)
	attempts := nativeCoverAttemptsForDrama(address, d, drama, referer)
	if len(attempts) < 6 {
		t.Fatalf("attempts = %d, want the policy matrix", len(attempts))
	}
	first := attempts[0]
	if first.address != address || first.referer != referer ||
		first.rootRefererRetry || first.userAgent != "" {
		t.Fatalf("first attempt changed: %+v", first)
	}
	seen := map[string]bool{}
	for _, attempt := range attempts[1:] {
		if !attempt.rootRefererRetry {
			t.Fatalf("retry not policy-gated: %+v", attempt)
		}
		seen[attempt.address+"|"+attempt.referer+"|"+attempt.userAgent] = true
	}
	for _, want := range []string{
		address + "|https://tw.xmorex.com/|",
		address + "||",
		"https://img.example/a.jpg|" + referer + "|",
		address + "|" + referer + "|" + adultUserAgent,
		address + "||" + adultUserAgent,
	} {
		if !seen[want] {
			t.Fatalf("matrix missing %q (have %v)", want, seen)
		}
	}
}

// A poster host that refuses the detail-page Referer (403) but
// serves the homepage Referer must still yield a poster: the
// single-attempt path blanked every XMOREX/GetAV/huaduys poster
// under exactly this policy (Chen 2026-12-21).
func TestXMOREXPosterRetryAfterDetailReferer403(t *testing.T) {
	plain := hardeningCoverPNG(t)
	var referers []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		referers = append(referers, r.Header.Get("Referer"))
		if strings.Contains(r.Header.Get("Referer"), "/video/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write(plain)
	}))
	defer upstream.Close()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drama := nativeDrama{
		ID: "xmorex:0123456789abcdef0123", Source: sourceXMOREX,
		SourceID: "0123456789abcdef0123", Title: "x",
		Cover: upstream.URL + "/a.jpg",
	}
	path, err := engine.covers.loadAddress(context.Background(), drama, false)
	if err != nil || path == "" {
		t.Fatalf("loadAddress path=%q err=%v referers=%v", path, err, referers)
	}
	if len(referers) < 2 || !strings.Contains(referers[0], "/video/") {
		t.Fatalf("expected detail-referer attempt then retry, got %v", referers)
	}
}

// A 200 challenge/notice page is a policy answer too: the retry
// matrix must run instead of caching the failure as a bad image.
func TestGetAVPosterRetryAfterChallengePage(t *testing.T) {
	plain := hardeningCoverPNG(t)
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Referer") != "" {
			_, _ = w.Write([]byte("<html>hotlink notice</html>"))
			return
		}
		_, _ = w.Write(plain)
	}))
	defer upstream.Close()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drama := nativeDrama{
		ID: "getav:zh-TW/videos/snos-525", Source: sourceGetAV,
		SourceID: "zh-TW/videos/snos-525", Title: "x",
		Cover: upstream.URL + "/a.jpg",
	}
	path, err := engine.covers.loadAddress(context.Background(), drama, false)
	if err != nil || path == "" {
		t.Fatalf("loadAddress path=%q err=%v calls=%d", path, err, calls)
	}
	if calls < 2 {
		t.Fatalf("expected a no-referer retry, calls=%d", calls)
	}
}

// XMOREX cards: trailing-slash/query detail links parse, script-
// embedded posters are harvested, and extra poster addresses ride
// along as candidates instead of being discarded.
func TestParseXMOREXCardCoverCandidates(t *testing.T) {
	body := []byte(`<html><body>
<div><a href="/video/0123456789abcdef0123/"><img data-src="https://img.example/lazy.jpg" src="https://img.example/thumb.jpg"></a><a href="/video/0123456789abcdef0123/">Title One</a></div>
<div><a href="/video/abcdef0123456789abcd?from=home"><img src="/static/loading.gif"></a><a href="/video/abcdef0123456789abcd">Title Two</a><script>var c={"cover":"https:\/\/img.example\/script.jpg"};</script></div>
</body></html>`)
	items := parseNewSourceCards(sourceXMOREX, string(body))
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2: %+v", len(items), items)
	}
	if items[0].Cover != "https://img.example/lazy.jpg" {
		t.Fatalf("card[0] cover = %q", items[0].Cover)
	}
	foundThumb := false
	for _, candidate := range items[0].CoverCandidates {
		if candidate == "https://img.example/thumb.jpg" {
			foundThumb = true
		}
	}
	if !foundThumb {
		t.Fatalf("card[0] candidates = %v, want thumb.jpg kept", items[0].CoverCandidates)
	}
	if items[1].Cover != "https://img.example/script.jpg" {
		t.Fatalf("card[1] cover = %q, want script-embedded poster", items[1].Cover)
	}
}

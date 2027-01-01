package core

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Poster hotlink-policy retries cover the new restricted /
// verification sources and never the verified Jable path.
func TestNativeCoverRetrySourceScope(t *testing.T) {
	for _, source := range []string{
		sourceXMOREX, sourceAV123, source7MMTV, sourceRou, sourceSex8zy,
		sourceGetAV, source5lxtv, sourceJavrate, sourceHuaduys, sourceXO,
	} {
		if !nativeCoverRetrySource(source) {
			t.Fatalf("nativeCoverRetrySource(%q) = false, want true", source)
		}
	}
	for _, source := range []string{sourceJable, "hongguo", ""} {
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

// huaduys posters share one slow external host: the race head
// must carry the wsrv edge variant second, not four same-host
// Referer/UA variants saturating it (Chen log 2027-01-01:
// aa.3010.top deadline-exceeded, posters trickling).
func TestHuaduysCoverAttemptsRaceWsrVariant(t *testing.T) {
	d := &Downloader{}
	drama := nativeDrama{
		ID: "huaduys:25792", Source: sourceHuaduys, SourceID: "25792",
	}
	address := "https://aa.3010.top/upload/vod/20260602-1/abc.jpg"
	referer := nativeCoverRefererForDrama(d, drama, address)
	attempts := nativeCoverAttemptsForDrama(address, d, drama, referer)
	if len(attempts) < 4 {
		t.Fatalf("attempts = %d, want race head", len(attempts))
	}
	if attempts[0].address != address {
		t.Fatalf("first attempt = %q, want origin", attempts[0].address)
	}
	if !strings.HasPrefix(attempts[1].address, "https://wsrv.nl/") {
		t.Fatalf("second attempt = %q, want wsrv edge variant", attempts[1].address)
	}
	// Other retry sources keep the plain matrix (no wsrv).
	other := nativeDrama{ID: "javrate:1", Source: sourceJavrate, SourceID: "1"}
	for _, attempt := range nativeCoverAttemptsForDrama(address, d, other, referer) {
		if strings.HasPrefix(attempt.address, "https://wsrv.nl/") {
			t.Fatalf("javrate matrix gained wsrv variant: %q", attempt.address)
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

// XMOREX cards: trailing-slash/query detail links parse and
// extra inside-anchor poster addresses ride along as candidates.
// A script-embedded poster OUTSIDE the anchor is no longer
// harvested (#2985 strict provenance: chunk harvest stole the
// next card's artwork; unprovable artwork stays empty for
// detail repair, 寧缺勿錯圖）.
func TestParseXMOREXCardCoverCandidates(t *testing.T) {
	body := []byte(`<html><body>
<div><a href="/video/0123456789abcdef0123/"><img data-src="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg" src="https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg"></a><a href="/video/0123456789abcdef0123/">Title One</a></div>
<div><a href="/video/abcdef0123456789abcd?from=home"><img src="/static/loading.gif"></a><a href="/video/abcdef0123456789abcd">Title Two</a><script>var c={"cover":"https:\/\/img.example\/script.jpg"};</script></div>
</body></html>`)
	items := parseNewSourceCards(sourceXMOREX, string(body))
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2: %+v", len(items), items)
	}
	if items[0].Cover != "https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg" {
		t.Fatalf("card[0] cover = %q", items[0].Cover)
	}
	foundThumb := false
	for _, candidate := range items[0].CoverCandidates {
		if candidate == "https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg" {
			foundThumb = true
		}
	}
	if !foundThumb {
		t.Fatalf("card[0] candidates = %v, want /101/ kept", items[0].CoverCandidates)
	}
	if cover, _ := items[1].Cover.(string); cover != "" {
		t.Fatalf("card[1] cover = %q, want empty (script outside anchor is unprovable)", cover)
	}
	if items[1].Title != "Title Two" {
		t.Fatalf("card[1] title = %q, want Title Two", items[1].Title)
	}
}

// Device breakpoint (Chen 2026-12-21): the persisted failure
// cooldown from a previous build skips the first attempt with a
// generic error, and the old policy-only gate then skipped the
// whole retry matrix — every XMOREX/GetAV/huaduys poster blank
// even though a variant would have been served.
func TestCoverMatrixRunsAfterCooldownSkip(t *testing.T) {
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
	// Simulate the previous build's recorded failure for the
	// exact primary address+detail Referer.
	detailReferer := nativeCoverRefererForDrama(engine.downloader, drama, drama.Cover)
	engine.covers.noteCoverFailure(drama.Cover, detailReferer,
		&nativeCoverHTTPStatusError{StatusCode: http.StatusForbidden})
	path, err := engine.covers.loadAddress(context.Background(), drama, false)
	if err != nil || path == "" {
		t.Fatalf("loadAddress path=%q err=%v referers=%v", path, err, referers)
	}
	if len(referers) == 0 || strings.Contains(referers[0], "/video/") {
		t.Fatalf("expected a matrix variant after cooldown skip, got %v", referers)
	}
}

// A poster host that resets/EOFs the disliked Referer instead of
// answering 403 must still see the matrix variants.
func TestCoverMatrixRunsAfterConnectionReset(t *testing.T) {
	plain := hardeningCoverPNG(t)
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.Contains(r.Header.Get("Referer"), "/video/") {
			if hijacker, ok := w.(http.Hijacker); ok {
				conn, _, hijackErr := hijacker.Hijack()
				if hijackErr == nil {
					_ = conn.Close()
					return
				}
			}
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
		t.Fatalf("loadAddress path=%q err=%v calls=%d", path, err, calls)
	}
	if calls < 2 {
		t.Fatalf("expected a retry variant after reset, calls=%d", calls)
	}
}

// A tiny valid-image anti-hotlink placeholder is not success:
// the matrix must continue, and a cached placeholder from an
// older build must fail cache validation.
func TestCoverTinyPlaceholderRejectedAndEvicted(t *testing.T) {
	var tiny bytes.Buffer
	if err := png.Encode(&tiny, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	plain := hardeningCoverPNG(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Referer"), "/video/") {
			_, _ = w.Write(tiny.Bytes())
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
		t.Fatalf("loadAddress path=%q err=%v", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) != len(plain) {
		t.Fatalf("cached %d bytes, want the real poster %d (err=%v)", len(data), len(plain), err)
	}
	tinyPath := filepath.Join(t.TempDir(), "tiny.img")
	if err := os.WriteFile(tinyPath, tiny.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if nativeCoverCacheImageValid(sourceXMOREX, "provider", tinyPath) {
		t.Fatal("cached tiny placeholder must fail validation for retry sources")
	}
	if nativeCoverCacheImageValid(sourceGetAV, "provider", tinyPath) {
		t.Fatal("cached tiny placeholder must fail validation for GetAV")
	}
}

type coverCaptureTransport struct {
	plain   []byte
	cookie  string
	agent   string
	referer string
}

func (transport *coverCaptureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	transport.cookie = request.Header.Get("Cookie")
	transport.agent = request.Header.Get("User-Agent")
	transport.referer = request.Header.Get("Referer")
	return &http.Response{
		StatusCode:    http.StatusOK,
		Header:        make(http.Header),
		Body:          io.NopCloser(bytes.NewReader(transport.plain)),
		ContentLength: int64(len(transport.plain)),
		Request:       request,
	}, nil
}

// GetAV/huaduys posters on the site's own domain sit behind the
// same verification wall as the catalog: the cover download must
// carry the user-passed session (cookie + exact WebView UA) for
// allowlisted hosts. Other sources/hosts get neither.
func TestCoverDownloadCarriesVerificationSession(t *testing.T) {
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.saveVerificationSession(
		sourceGetAV, "cf_clearance=test-value", "WebViewTestUA/1.0",
	); err != nil {
		t.Fatal(err)
	}
	capture := &coverCaptureTransport{plain: hardeningCoverPNG(t)}
	engine.downloader.client = &http.Client{Transport: capture}
	drama := nativeDrama{
		ID: "getav:zh-TW/videos/snos-525", Source: sourceGetAV,
		SourceID: "zh-TW/videos/snos-525", Title: "x",
		Cover: "https://getav.net/poster.jpg",
	}
	if _, err := engine.covers.loadAddress(context.Background(), drama, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(capture.cookie, "cf_clearance=") ||
		capture.agent != "WebViewTestUA/1.0" {
		t.Fatalf("session not applied: cookie=%q ua=%q", capture.cookie, capture.agent)
	}
	// A non-verification source never receives the cookie.
	capture.cookie, capture.agent = "", ""
	xmorex := nativeDrama{
		ID: "xmorex:0123456789abcdef0123", Source: sourceXMOREX,
		SourceID: "0123456789abcdef0123", Title: "x",
		Cover: "https://img.example/poster.jpg",
	}
	if _, err := engine.covers.loadAddress(context.Background(), xmorex, false); err != nil {
		t.Fatal(err)
	}
	if capture.cookie != "" {
		t.Fatalf("cookie leaked to XMOREX cover: %q", capture.cookie)
	}
}

// One card walking its retry variants must not cool the whole
// poster host for every other card: node failure is noted once
// per fetch, and variants run even while the node cools
// (XMOREX/GetAV blank grid, Chen 2026-12-21).
func TestCoverMatrixDoesNotCoolNodePerVariant(t *testing.T) {
	plain := hardeningCoverPNG(t)
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		// Refuse the mobile UA with a host-wide-looking 503;
		// serve the desktop UA the catalog was fetched with.
		if !strings.Contains(r.UserAgent(), "Chrome/") {
			w.WriteHeader(http.StatusServiceUnavailable)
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
		t.Fatalf("loadAddress path=%q err=%v calls=%d", path, err, calls)
	}
	if calls < 3 {
		t.Fatalf("expected variants to reach the desktop UA, calls=%d", calls)
	}
}

// Retry-source poster requests are browser-shaped: language and
// client hints beside the desktop UA, Sec-Fetch-Site classified
// against the Referer.
func TestCoverRetryBrowserHeaders(t *testing.T) {
	plain := hardeningCoverPNG(t)
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = w.Write(plain)
	}))
	defer upstream.Close()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.covers.download(
		context.Background(), upstream.URL+"/a.jpg",
		"https://tw.xmorex.com/video/0123456789abcdef0123",
		sourceXMOREX, adultUserAgent, "",
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Get("Accept-Language") == "" ||
		got.Get("Sec-Ch-Ua") == "" ||
		got.Get("Sec-Fetch-Site") != "cross-site" {
		t.Fatalf("browser headers missing: %v", got)
	}
}

package core

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

// Explicit CI smoke test: no script or response body is printed or published.
func TestHongguoLiveUpdateEndpoint(t *testing.T) {
	candidate := verifiedLiveHongguoTestRelease(t)
	testManifestMetadataNativeBridge(t, candidate.script)
	// The deployed script's advertised validCategory export must agree with
	// its five categories. This is a metadata-only check, not media access.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := offlineManifestCategoriesWithExports(ctx, candidate.script, true)
	if err != nil || result.Compatibility == nil {
		t.Fatal("formal module category agreement failed")
	}
	found := false
	for _, name := range result.Compatibility.ExportsPresent {
		if name == "validCategory" {
			found = true
		}
	}
	if !found {
		t.Fatal("formal module category validator missing")
	}
	// Exercise the deployed script's public ranking text helper on inert HTML.
	// No network host is installed and no production media is requested.
	runtime, err := newManifestV1Runtime(ctx)
	if err != nil {
		t.Fatal("formal module HTML runtime unavailable")
	}
	defer runtime.close()
	if err := runtime.load(candidate.script); err != nil {
		t.Fatal("formal module HTML initialization failed")
	}
	value, err := runtime.vm.RunString(`htmlText(htmlTree('<h2>公開 <span>排行榜</span></h2><!-- ignored --><script>ignored()</script>'))`)
	if err != nil || value.String() != "公開 排行榜" {
		t.Fatal("formal module public ranking HTML text contract failed")
	}
	testFormalModuleRankingHTML(t, candidate.script)
	t.Logf("formal module verified version=%s metadata_snapshot=passed category_agreement=passed ranking_html_text=passed ranking_html_page=passed", candidate.release.Version)
}

// Only independently signed bytes from the configured endpoint are used.
// The media fixture remains local and does not request production videos.
func TestHongguoLiveSignedModuleMediaHandoff(t *testing.T) {
	if os.Getenv("DTV_MPV_1080P_FIXTURE") == "" {
		t.Skip("generated media fixture not configured")
	}
	candidate := verifiedLiveHongguoTestRelease(t)
	t.Logf("testing formal signed module version=%s on local generated media", candidate.release.Version)
	testManifestMediaThreeEpisodeHandoff(t, candidate)
	testHongguoPublicHTMLNativeHandoff(t, candidate.script, os.Getenv("DTV_MPV_1080P_FIXTURE"))
	t.Log("DTV_FORMAL_SIGNED_MODULE_SYNTHETIC_HANDOFF: three episodes passed; not production media")
}

func verifiedLiveHongguoTestRelease(t *testing.T) hongguoManifestVerifiedRelease {
	t.Helper()
	address := os.Getenv("DTV_HONGGUO_MODULE_UPDATE_URL")
	if address == "" || os.Getenv("DTV_CHECK_LIVE_MODULE") != "1" {
		t.Skip("live endpoint check not enabled")
	}
	key, err := hex.DecodeString(os.Getenv("DTV_HONGGUO_MODULE_UPDATE_KEY_HEX"))
	if err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatal("invalid configured public key")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		t.Fatal("invalid configured endpoint")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "D-TV-Module-Update/1")
	client := &http.Client{Timeout: 12*time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal("module endpoint connection failed")
	}
	defer res.Body.Close()
	t.Logf("module endpoint HTTP %d", res.StatusCode)
	if res.StatusCode != 200 {
		t.Fatal("formal module endpoint did not return HTTP 200")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, hongguoManifestUpdateLimit+1))
	if err != nil {
		t.Fatal("formal module body could not be read")
	}
	candidate, err := decodeHongguoManifestCloud(body, ed25519.PublicKey(key))
	if err != nil {
		t.Fatal("formal module signature or package invalid")
	}
	if _, err := offlineManifestCategoriesWithExports(ctx, candidate.script, true); err != nil {
		t.Fatal("formal module offline contract invalid")
	}
	return candidate
}

// Exercise the complete public ranking export, not just the HTML helper.
// A synthetic last page contains no loader data or JSON-LD, forcing HTML
// fallback. Both native and module parsers must agree on identity and ranks.
func testFormalModuleRankingHTML(t *testing.T, script string) {
	t.Helper()
	board, ok := findRankingBoard("hongguo-hot")
	if !ok {
		t.Fatal("ranking board missing")
	}
	const body = `<!doctype html><html><head><link rel="canonical" href="https://hongguoduanju.com/rank/hot-drama"></head><body>
<nav aria-label="榜单分页"><a href="/rank/hot-drama" aria-current="page">1</a></nav>
<ol aria-label="排行榜">
<article aria-labelledby="rank-title-7681903520873729048"><a href="/detail?series_id=7681903520873729048"><h2 id="rank-title-7681903520873729048">甲 &amp; 乙</h2></a><a aria-label="查看第1部短劇" href="/detail?series_id=7681903520873729048"><span>1</span></a><p>測試簡介</p></article>
<article aria-labelledby="rank-title-7681903520873729049"><a href="/detail?series_id=7681903520873729049"><h2 id="rank-title-7681903520873729049">另一部</h2></a><a aria-label="查看第2部短劇" href="/detail?series_id=7681903520873729049"><span>2</span></a></article>
</ol></body></html>`
	native, err := parseHongguoRanking(body, board, 1)
	if err != nil || len(native.Items) != 2 || native.HasMore || native.TotalPages != 1 {
		t.Fatal("native HTML-only ranking fixture failed", err)
	}
	js, err := manifestRankingFromPublicBody(context.Background(), script, board, 1, body)
	if err != nil || len(js.Items) != 2 || js.HasMore || js.TotalPages != 1 {
		t.Fatal("formal JS HTML-only ranking export failed", err)
	}
	if js.Items[0].Drama.SourceID != "7681903520873729048" ||
		js.Items[1].Drama.SourceID != "7681903520873729049" ||
		js.Items[0].Drama.Title != "甲 & 乙" || js.Items[0].Drama.Desc != "測試簡介" {
		t.Fatal("formal JS lost exact ranking metadata")
	}
	if _, err := manifestRankingReconcile(native, js); err != nil {
		t.Fatal("formal JS and native ranking results differ", err)
	}
}

// Verify the deployed harmless probe through the same HTTPS client and
// Goja execution path used at startup. Separately check the new review
// route's HTTP status without consuming or executing its response body.
func TestHongguoLiveStartupTransport(t *testing.T) {
	address := os.Getenv("DTV_HONGGUO_MODULE_UPDATE_URL")
	if address == "" || os.Getenv("DTV_CHECK_LIVE_MODULE") != "1" {
		t.Skip("live endpoint check not enabled")
	}
	key, err := hex.DecodeString(os.Getenv("DTV_HONGGUO_MODULE_UPDATE_KEY_HEX"))
	if err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatal("invalid configured public key")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 8*time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	if err := runHongguoCloudProbe(ctx, client, ed25519.PublicKey(key), address); err != nil {
		t.Fatal("live signed diagnostic probe failed")
	}
	t.Log("startup probe HTTPS=ok signature=ok digest=ok JS=ok activated=false")
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/v1/modules/hongguo/latest.json" {
		t.Fatal("invalid configured module endpoint")
	}
	u.Path = "/v1/modules/hongguo-review/latest.json"
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		t.Fatal("invalid review endpoint request")
	}
	res, err := client.Do(req)
	if err != nil {
		t.Log("review route transport=unavailable; original source not verified")
		return
	}
	defer res.Body.Close()
	t.Logf("review route HTTP=%d; response not read or executed; original source not verified", res.StatusCode)
}

// A removed deployment must not serve the retired package again.
func TestHongguoRetiredEndpoint(t *testing.T) {
 address := os.Getenv("DTV_HONGGUO_MODULE_UPDATE_URL")
 if address == "" || os.Getenv("DTV_CHECK_LIVE_MODULE") != "1" { t.Skip("live endpoint check not enabled") }
 client := &http.Client{Timeout: 8*time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
 res,err := client.Get(address)
 if err != nil { t.Fatal("retired endpoint transport failed") }
 defer res.Body.Close()
 if res.StatusCode != http.StatusNotFound && res.StatusCode != http.StatusGone { t.Fatalf("retired endpoint HTTP %d",res.StatusCode) }
}

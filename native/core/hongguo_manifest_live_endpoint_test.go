package core

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"io"
	"net/http"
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
	t.Logf("formal module verified version=%s metadata_snapshot=passed category_agreement=passed ranking_html_text=passed", candidate.release.Version)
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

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
	t.Logf("formal module verified version=%s", candidate.release.Version)
}

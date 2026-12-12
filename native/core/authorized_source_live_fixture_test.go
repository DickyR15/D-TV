package core

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"duanjuapp/native/jsworker"
)

// Explicit opt-in only. This public synthetic fixture is signed by an
// independent test key. Never use it as the normal application's trust root.
func TestAuthorizedSourceLiveSyntheticFixture(t *testing.T) {
	if os.Getenv("DTV_LIVE_FIXTURE_TEST") != "1" {
		t.Skip("set DTV_LIVE_FIXTURE_TEST=1 to test the deployed synthetic HTTPS feed")
	}
	const base = "https://dtv-fixture-feed.dickyr15.workers.dev/fixture-v1"
	raw, err := hex.DecodeString("82e390734087ea72b0e5cb6a638c9a77d84fede4ed2a2b3216631153d31aa440")
	if err != nil || len(raw) != ed25519.PublicKeySize {
		t.Fatal("invalid fixture key")
	}
	key := ed25519.PublicKey(raw)
	if string(key) == string(privateReleaseKey()) {
		t.Fatal("fixture uses production trust anchor")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 8*time.Second}
	root := t.TempDir()
	for _, want := range []string{"updated", "up_to_date"} {
		status, err := updateAuthorizedSourceFeed(ctx, client, base, root, key)
		if err != nil || status != want {
			t.Fatalf("live synthetic feed: got %q, %v; want %q", status, err, want)
		}
	}
	f, err := os.Open(filepath.Join(privateReleaseDirectory(root), "24.json"))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(io.LimitReader(f, privateReleaseLimit+1))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := decodePrivateSourceRelease(body, key)
	if err != nil || rel.Version != "fixture.https.1" {
		t.Fatalf("fixture verification failed: %v", err)
	}
	if _, err := decodePrivateSourceRelease(body, privateReleaseKey()); err == nil {
		t.Fatal("production verifier accepted a synthetic test signature")
	}
	var pkg privateSourceEnvelope
	if err := json.Unmarshal(body, &pkg); err != nil {
		t.Fatal(err)
	}
	request, err := json.Marshal(jsworker.Request{Script: pkg.Script, Method: "home"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := jsworker.Evaluate(ctx, request, false)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Class []struct {
			ID string `json:"type_id"`
		} `json:"class"`
	}
	if err := json.Unmarshal([]byte(result), &response); err != nil ||
		len(response.Class) != 1 || response.Class[0].ID != "fixture" {
		t.Fatal("unexpected offline fixture categories")
	}
}

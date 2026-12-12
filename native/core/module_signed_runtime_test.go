package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVerifiedModuleFixtureGojaInvocation(t *testing.T) {
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{"id":"fixture","api":1,"runtime":"js"}`)
	script := []byte(`module.exports={categories:function(force){return [{id:force?"fresh":"cached",name:"測試"}]}}`)
	payload := append(append(append([]byte(nil), manifest...), '\n'), script...)
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload)))
	dir := t.TempDir()
	for name, body := range map[string][]byte{"manifest.json": manifest, "main.js": script, "manifest.sig": sig} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, verified, err := readSignedModuleFiles(dir, key, 512<<10)
	if err != nil {
		t.Fatal(err)
	}
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := r.load(string(verified)); err != nil {
		t.Fatal(err)
	}
	value, err := r.callExport("categories", []byte("[true]"))
	if err != nil {
		t.Fatal(err)
	}
	if value.String() != `[{"id":"fresh","name":"測試"}]` {
		t.Fatalf("unexpected fixture result: %s", value.String())
	}
}

func TestSignedModuleFixtureRuntimeDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	r, err := newManifestV1Runtime(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := r.load("module.exports.categories = function() { for (;;) {} }"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.callExport("categories", []byte("[false]")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline, got %v", err)
	}
}

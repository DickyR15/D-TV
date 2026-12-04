package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOriginalHongguoCatPawReviewDownload(t *testing.T) {
	path := os.Getenv("DTV_HONGGUO_CATPAW_REVIEW_FILE")
	if path == "" {
		t.Skip("owner source file not configured")
	}
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("owner source unavailable")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	release := hongguoCatPawSourceRelease{Schema:1, ID:sourceHongguo, Kind:"catpaw-source-review", Version:"1.1.0-dev.23", ScriptSHA256:hongguoCatPawReviewDigest}
	raw, _ := json.Marshal(release)
	pkg := hongguoCatPawSourceEnvelope{Release:string(raw), Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw)), Script:string(script)}
	body, _ := json.Marshal(pkg)
	status := http.StatusOK
	client := &http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
		if req.URL.Path != "/v1/modules/hongguo-review/latest.json" || req.Method != http.MethodGet {
			t.Fatal("wrong review request")
		}
		return &http.Response{StatusCode:status, Body:io.NopCloser(strings.NewReader(string(body))), Header:http.Header{}},nil
	})}
	root := t.TempDir()
	active := hongguoManifestSignedCachePath(root)
	if err := os.MkdirAll(filepath.Dir(active),0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(active,[]byte("existing active cache"),0600); err != nil {
		t.Fatal(err)
	}
	run := func() error {return downloadHongguoCatPawReview(context.Background(),client,pub,"https://modules.example.test/v1/modules/hongguo/latest.json",root)}
	if err := run(); err != nil {
		t.Fatal("review download failed",err)
	}
	check := func(){
		t.Helper()
		got, err := os.ReadFile(hongguoCatPawReviewPath(root))
		if err != nil || string(got) != string(script) {
			t.Fatal("original source bytes not preserved")
		}
		old, err := os.ReadFile(active)
		if err != nil || string(old)!="existing active cache" {
			t.Fatal("active cache modified")
		}
	}
	check()
	pkg.Script += "\n"
	body,_=json.Marshal(pkg)
	if err:=run(); err==nil {
		t.Fatal("tampered review source accepted")
	}
	check()
	status=http.StatusNotFound
	if err:=run(); err==nil {
		t.Fatal("missing endpoint accepted")
	}
	check()
	if err := reviewCachedHongguoCatPaw(context.Background(), root); err != nil {
		t.Fatal("verified source unavailable offline", err)
	}
	ctx := withCatPawPublicCatalogScript(context.Background(), root)
	if ctx.Value(manifestRankingScriptKey{}) != nil {
		t.Fatal("review cache entered active module registry")
	}
	row := catPawSnapshotFixture()
	for _, route := range []string{"real-drama?page=1", "comic-drama?page=2", "ai-drama?page=1"} {
		got, err := reconcileDownloadedCatPawCatalog(ctx, route, []Drama{row})
		if err != nil || len(got) != 1 || got[0].SourceID != row.SourceID {
			t.Fatal("download-to-offline-public-catalog contract failed", err)
		}
	}
	if err := os.WriteFile(hongguoCatPawReviewPath(root), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := reviewCachedHongguoCatPaw(context.Background(), root); err == nil {
		t.Fatal("tampered local cache accepted")
	}
	if ctx := withCatPawPublicCatalogScript(context.Background(), root); ctx.Value(catPawPublicCatalogScriptKey{}) != nil {
		t.Fatal("tampered source entered metadata context")
	}
}

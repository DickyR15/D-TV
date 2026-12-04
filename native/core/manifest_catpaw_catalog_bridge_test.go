package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCatPawCatalogBridgeRejectsUnverifiedSource(t *testing.T) {
	root := t.TempDir()
	path := hongguoCatPawReviewPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("module.exports={}"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := withCatPawPublicCatalogScript(context.Background(), root)
	if ctx.Value(catPawPublicCatalogScriptKey{}) != nil {
		t.Fatal("unverified file accepted")
	}
	if _, err := reconcileDownloadedCatPawCatalog(ctx, "real-drama?page=1", []Drama{catPawSnapshotFixture()}); err == nil {
		t.Fatal("unverified source reconciled")
	}
}

func TestOriginalHongguoCatPawCatalogBridge(t *testing.T) {
	source := os.Getenv("DTV_HONGGUO_CATPAW_REVIEW_FILE")
	if source == "" {
		t.Skip("owner source file not configured")
	}
	body, err := os.ReadFile(source)
	if err != nil {
		t.Fatal("cannot read owner source")
	}
	root := t.TempDir()
	path := hongguoCatPawReviewPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	engine := &nativeEngine{directory:root}
	ready := engine.hongguoManifestCloud.beginReviewRefresh()
	pending := engine.catPawPublicCatalogContext(context.Background())
	if pending.Value(catPawPublicCatalogPendingKey{}) == nil {
		t.Fatal("first-start review download not coordinated")
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	close(ready)
	if got, err := awaitCatPawPublicCatalogScript(pending); err != nil || got != string(body) {
		t.Fatal("first catalogue cannot see completed source download", err)
	}
	ctx := engine.catPawPublicCatalogContext(context.Background())
	if ctx.Value(catPawPublicCatalogScriptKey{}) == nil {
		t.Fatal("verified source unavailable")
	}
	if ctx.Value(manifestRankingScriptKey{}) != nil {
		t.Fatal("review source entered active module context")
	}
	row := catPawSnapshotFixture()
	for _, route := range []string{"real-drama?page=1", "comic-drama?page=2", "ai-drama?page=1"} {
		got, err := reconcileDownloadedCatPawCatalog(ctx, route, []Drama{row})
		if err != nil || len(got) != 1 || got[0].SourceID != row.SourceID || got[0].Desc != row.Desc {
			t.Fatal("public catalogue source bridge failed", err)
		}
	}
	for _, route := range []string{"subscribe", "real-drama?other=1", "real-drama?page=0", "real-drama?page=1&page=2", "https://example.invalid/real-drama"} {
		if _, err := reconcileDownloadedCatPawCatalog(ctx, route, []Drama{row}); err == nil {
			t.Fatal("invalid route accepted")
		}
	}
}

func TestCatPawCatalogBridgeStartupCancellation(t *testing.T) {
	engine := &nativeEngine{directory: t.TempDir()}
	base := context.Background()
	if ctx := engine.catPawPublicCatalogContext(base); ctx.Value(catPawPublicCatalogPendingKey{}) != nil {
		t.Fatal("unconfigured review introduced wait")
	}
	ready := engine.hongguoManifestCloud.beginReviewRefresh()
	ctx, cancel := context.WithCancel(engine.catPawPublicCatalogContext(base))
	cancel()
	if _, err := awaitCatPawPublicCatalogScript(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("startup wait did not preserve cancellation", err)
	}
	close(ready)
	if _, err := awaitCatPawPublicCatalogScript(engine.catPawPublicCatalogContext(base)); err == nil {
		t.Fatal("missing cache accepted after refresh")
	}
	if ctx := engine.catPawPublicCatalogContext(base); ctx.Value(manifestRankingScriptKey{}) != nil {
		t.Fatal("catalogue refresh affected playback registry")
	}
}

package core

import (
	"context"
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
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := withCatPawPublicCatalogScript(context.Background(), root)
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

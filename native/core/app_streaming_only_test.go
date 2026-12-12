package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamingOnlyDoesNotCreateDownloadDirectory(t *testing.T) {
	previous := buildStreamingOnly
	buildStreamingOnly = "true"
	defer func() { buildStreamingOnly = previous }()
	root := t.TempDir()
	engine, err := newNativeEngine(root)
	if err != nil { t.Fatal(err) }
	if _, err := engine.downloads.enqueueContext(context.Background(), downloadTestInput(1)); err == nil {
		t.Fatal("streaming build accepted download")
	}
	engine.downloads.close()
	if _, err := os.Stat(filepath.Join(root, "downloads")); !os.IsNotExist(err) {
		t.Fatalf("streaming build created download directory: %v", err)
	}
}

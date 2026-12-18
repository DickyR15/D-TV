package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeDeleteAllDataWipesDataDirectory(t *testing.T) {
	directory := t.TempDir()
	engine, err := newNativeEngine(directory)
	if err != nil {
		t.Fatal(err)
	}
	// Representative entries sharing the support root: provider caches,
	// imported presets with a guest session, the Flutter store, logs, and
	// resource settings.
	files := []string{
		"catalogs.json",
		"rankings.json",
		"sources.json",
		"resource-settings.json",
		"lan-identity.json",
		filepath.Join("pure_core", "sources", "hongguo.js"),
		filepath.Join("pure_core", "sources", ".session", "guest.json"),
		filepath.Join("D TV", "store", "users.json"),
		filepath.Join("logs", "app.log"),
		filepath.Join("covers-v1", "fixture.img"),
		"playback-diary.log",
	}
	for _, name := range files {
		path := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	if err := engine.deleteAllData(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("data directory not empty after delete: %v", entries)
	}
	if !engine.dataDeleted.Load() {
		t.Fatal("engine must be marked deleted after a wipe")
	}
	// A retry after a successful wipe is a no-op success.
	if err := engine.deleteAllData(); err != nil {
		t.Fatal("delete retry should succeed", err)
	}
}

func TestNativeDeleteAllDataRefusesWhileSourceTaskIsRunning(t *testing.T) {
	directory := t.TempDir()
	engine, err := newNativeEngine(directory)
	if err != nil {
		t.Fatal(err)
	}
	cacheFile := filepath.Join(directory, "catalogs.json")
	if err := os.WriteFile(cacheFile, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	engine.mu.Lock()
	engine.sourceTasks = map[string]*nativeSourceTask{sourceHongguo: &nativeSourceTask{}}
	engine.mu.Unlock()

	if err := engine.deleteAllData(); err == nil {
		t.Fatal("delete should wait for a running source task")
	}
	if _, err := os.Stat(cacheFile); err != nil {
		t.Fatal("data must remain untouched when delete is rejected")
	}
	if engine.dataDeleted.Load() {
		t.Fatal("a rejected delete must not mark the engine deleted")
	}
}

func TestNativeDispatchFailsClosedAfterDeleteAllData(t *testing.T) {
	directory := t.TempDir()
	engine, err := newNativeEngine(directory)
	if err != nil {
		t.Fatal(err)
	}
	nativeState.Lock()
	previous := nativeState.engine
	nativeState.engine = engine
	nativeState.Unlock()
	defer func() {
		nativeState.Lock()
		nativeState.engine = previous
		nativeState.Unlock()
	}()
	engine.downloader.compatibilityStartupVerified.Store(true)

	if err := engine.deleteAllData(); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeDispatch(nativeInput{Action: "resourceSettings"}); err == nil {
		t.Fatal("dispatch must fail closed after deleteAllData")
	}
	if _, err := nativeDispatch(nativeInput{Action: "deleteAllData"}); err != nil {
		t.Fatal("delete retry through dispatch should succeed", err)
	}
}

package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// deleteAllData removes every entry inside the application data directory:
// provider caches, imported pure_core presets and guest sessions, device
// registration, resource settings, LAN identity, logs, and the Flutter
// LocalStore files that share the same root. Bundled assets live in the
// application package, not here, so the next launch behaves like a fresh
// install and re-imports the bundled presets.
//
// The caller (Dart) quiesces its own writers and clears SharedPreferences
// first, then exits the process right after this succeeds. The engine is
// marked deleted before any file is removed so a concurrent dispatch cannot
// recreate data behind the wipe; a failed wipe may be retried.
func (engine *nativeEngine) deleteAllData() error {
	if engine == nil || engine.downloader == nil || engine.covers == nil {
		return errors.New("本機核心尚未就緒，無法刪除全部資料")
	}
	if engine.directory == "" {
		return errors.New("本機資料目錄尚未就緒，無法刪除全部資料")
	}

	// Same quiesce gates as clearSourceCache: refuse while catalogue reads,
	// source tasks, rankings, covers, or Hongguo loads are in flight rather
	// than deleting files out from under them.
	engine.readMu.Lock()
	defer engine.readMu.Unlock()
	if engine.readCount > 0 {
		return errors.New("目前仍有片源讀取作業，請稍後再刪除全部資料")
	}

	engine.mu.Lock()
	defer engine.mu.Unlock()
	if len(engine.sourceTasks) > 0 {
		return errors.New("片源更新作業進行中，請等候完成後再刪除全部資料")
	}

	rankings := &engine.downloader.rankings
	rankings.mu.Lock()
	defer rankings.mu.Unlock()
	if len(rankings.pending) > 0 {
		return errors.New("排行榜仍在載入，請稍後再刪除全部資料")
	}

	covers := engine.covers
	if !covers.mu.TryLock() {
		return errors.New("海報仍在載入，請稍後再刪除全部資料")
	}
	defer covers.mu.Unlock()
	if len(covers.pending) > 0 {
		return errors.New("海報仍在載入，請稍後再刪除全部資料")
	}

	client := engine.downloader.hongguoClient()
	if !client.catalogMu.TryLock() {
		return errors.New("紅果目錄仍在更新，請稍後再刪除全部資料")
	}
	defer client.catalogMu.Unlock()
	if !client.mu.TryLock() {
		return errors.New("紅果資料仍在載入，請稍後再刪除全部資料")
	}
	defer client.mu.Unlock()
	if len(client.pending) > 0 || len(client.searchPending) > 0 || len(client.suggestPending) > 0 {
		return errors.New("紅果資料仍在載入，請稍後再刪除全部資料")
	}

	// Block every later dispatch (except a delete retry and release/cancel
	// style actions) before touching the disk, so nothing writes fresh data
	// back while the process is on its way out.
	engine.dataDeleted.Store(true)

	entries, err := os.ReadDir(engine.directory)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("無法讀取本機資料目錄：%w", err)
	}
	failures := 0
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(engine.directory, entry.Name())); err != nil {
			failures++
		}
	}
	if failures > 0 {
		return fmt.Errorf("有 %d 個本機資料項目無法刪除，請關閉其他占用程式後再試一次", failures)
	}
	return nil
}

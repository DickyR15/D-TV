package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func hardeningCoverPNG(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewNRGBA(image.Rect(0, 0, 40, 60))); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// Concurrent requests for the same alternative (fallback) poster must
// share one download instead of each occupying a slot and re-fetching.
func TestCoverAlternativeAddressDeduplicatesInFlight(t *testing.T) {
	plain := hardeningCoverPNG(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write(plain)
	}))
	defer upstream.Close()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drama := nativeDrama{ID: "huangguoai:7", Source: sourceHuangguoAI, Title: "x"}
	address := upstream.URL + "/fallback.jpg"
	const workers = 8
	paths := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			paths[i], errs[i] = engine.covers.loadAlternativeAddress(
				context.Background(), drama, address, "", "external", false,
			)
		}(i)
	}
	wg.Wait()
	for i := range workers {
		if errs[i] != nil || paths[i] == "" || paths[i] != paths[0] {
			t.Fatalf("worker %d path=%q err=%v", i, paths[i], errs[i])
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("alternative poster fetched %d times, want 1 shared download", calls.Load())
	}
}

// An expired alternative poster waits for its (shared) refresh and
// is returned stale-if-error on a temporary failure; a confirmed
// 404 still evicts it (covered by the existing external tests).
func TestCoverAlternativeStaleIfErrorAfterRefresh(t *testing.T) {
	plain := hardeningCoverPNG(t)
	var calls atomic.Int32
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = w.Write(plain)
			return
		}
		<-release
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer upstream.Close()
	defer unblock()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drama := nativeDrama{ID: "huangguoai:8", Source: sourceHuangguoAI, Title: "x"}
	address := upstream.URL + "/fallback.jpg"
	path, err := engine.covers.loadAlternativeAddress(
		context.Background(), drama, address, "", "external", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	// Expire the cached entry in place.
	engine.covers.mu.Lock()
	for key, entry := range engine.covers.entries {
		entry.updatedAt = time.Now().Add(-nativeCoverTTL - time.Hour)
		engine.covers.entries[key] = entry
	}
	engine.covers.mu.Unlock()

	type result struct {
		path string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		got, err := engine.covers.loadAlternativeAddress(
			context.Background(), drama, address, "", "external", false,
		)
		done <- result{got, err}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() != 2 {
		t.Fatalf("refresh calls=%d, want 2", calls.Load())
	}
	unblock()
	select {
	case got := <-done:
		if got.err != nil || got.path != path {
			t.Fatalf("stale alternative = %q, %v; want %q", got.path, got.err, path)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stale alternative refresh did not finish")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("temporary refresh failure removed the stale alternative", err)
	}
}

// Verified repair addresses and the failure cooldown survive a
// process restart, so repaired posters do not re-run the repair
// chain before their cached fallback can be found.
func TestCoverRepairsPersistAcrossRestart(t *testing.T) {
	directory := t.TempDir()
	engine, err := newNativeEngine(directory)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	engine.covers.mu.Lock()
	engine.covers.repairs["duoduo:42"] = &nativeCoverRepair{
		done:            make(chan struct{}),
		providerAddress: "https://img.example.test/provider.jpg",
		address:         "https://img.example.test/external.jpg",
		retryAt:         now.Add(5 * time.Minute),
	}
	engine.covers.repairs["duoduo:43"] = &nativeCoverRepair{
		done:    make(chan struct{}),
		err:     errors.New("boom"),
		retryAt: now.Add(5 * time.Minute),
	}
	engine.covers.repairs["duoduo:44"] = &nativeCoverRepair{
		done:    make(chan struct{}),
		err:     errors.New("expired failure"),
		retryAt: now.Add(-time.Minute),
	}
	engine.covers.persistCoverRepairsLocked()
	engine.covers.mu.Unlock()

	restarted, err := newNativeEngine(directory)
	if err != nil {
		t.Fatal(err)
	}
	provider, external := restarted.covers.cachedRepair("duoduo:42")
	if provider != "https://img.example.test/provider.jpg" ||
		external != "https://img.example.test/external.jpg" {
		t.Fatalf("restored repair = %q, %q", provider, external)
	}
	// The failure cooldown is honoured without any network work.
	if _, _, err := restarted.covers.repair(
		context.Background(),
		nativeDrama{ID: "duoduo:43", Source: sourceDuoduo},
		false, true,
	); err == nil {
		t.Fatal("persisted repair failure cooldown was not honoured")
	}
	// An expired bare failure is dropped, not resurrected.
	if _, found := restarted.covers.repairs["duoduo:44"]; found {
		t.Fatal("expired repair failure survived restart")
	}
}

// Duoduo provider hits validate the on-disk image once per process;
// later hits rely on the size check. A fresh process re-validates
// and still evicts a placeholder that appeared on disk.
func TestCoverValidatedHitMemoizedPerProcess(t *testing.T) {
	plain := hardeningCoverPNG(t)
	directory := t.TempDir()
	engine, err := newNativeEngine(directory)
	if err != nil {
		t.Fatal(err)
	}
	drama := nativeDrama{
		ID: "duoduo:99", Source: sourceDuoduo,
		Cover: "https://img.example.test/poster.jpg",
	}
	referer := nativeCoverRefererForDrama(engine.downloader, drama, drama.Cover)
	digest := sha256.Sum256([]byte(sourceDuoduo + "\x00" + drama.Cover + "\x00" + referer))
	key := hex.EncodeToString(digest[:])
	if err := os.MkdirAll(engine.covers.directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepathJoinCover(engine.covers.directory, key+".img")
	if err := os.WriteFile(path, plain, 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	engine.covers.mu.Lock()
	engine.covers.entries[key] = nativeCoverEntry{
		size: int64(len(plain)), updatedAt: now, usedAt: now,
	}
	engine.covers.size += int64(len(plain))
	engine.covers.mu.Unlock()

	if _, ok := engine.covers.cachedPrimaryCoverPath(drama); !ok {
		t.Fatal("seeded duoduo poster was not a cache hit")
	}
	// Corrupt the file in place with same-size garbage: the memoized
	// hit must not re-read it, but a restarted cache must evict it.
	garbage := bytes.Repeat([]byte{0x7f}, len(plain))
	if err := os.WriteFile(path, garbage, 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := engine.covers.cachedPrimaryCoverPath(drama); !ok {
		t.Fatal("memoized hit re-validated the file within the same process")
	}
	restarted := newNativeCoverCache(directory, engine.downloader)
	if _, ok := restarted.cachedPrimaryCoverPath(drama); ok {
		t.Fatal("restarted cache accepted a corrupted poster without validation")
	}
}

// Background stale refreshes are capped so they cannot occupy every
// download slot ahead of foreground misses.
func TestCoverBackgroundRefreshYieldsDownloadSlots(t *testing.T) {
	plain := hardeningCoverPNG(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write(plain)
	}))
	defer upstream.Close()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drama := nativeDrama{ID: "huangguoai:9", Source: sourceHuangguoAI, Cover: upstream.URL + "/p.jpg"}
	path, err := engine.covers.loadAddress(context.Background(), drama, false)
	if err != nil {
		t.Fatal(err)
	}
	engine.covers.mu.Lock()
	for key, entry := range engine.covers.entries {
		entry.updatedAt = time.Now().Add(-nativeCoverTTL - time.Hour)
		engine.covers.entries[key] = entry
	}
	engine.covers.mu.Unlock()
	// Occupy both background-refresh slots.
	engine.covers.refreshSlots <- struct{}{}
	engine.covers.refreshSlots <- struct{}{}

	got, err := engine.covers.loadAddress(context.Background(), drama, false)
	if err != nil || got != path {
		t.Fatalf("stale primary = %q, %v; want %q", got, err, path)
	}
	time.Sleep(150 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("background refresh fetched while refresh slots were full, calls=%d", calls.Load())
	}
	<-engine.covers.refreshSlots
	<-engine.covers.refreshSlots
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() != 2 {
		t.Fatalf("background refresh did not run after a slot freed, calls=%d", calls.Load())
	}
}

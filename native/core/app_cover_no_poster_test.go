package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A confirmed absent poster (site placeholder / 404 / 410 /
// invalid / no primary) whose repair chain completed without a
// transient failure earns the long no-poster cooldown; a
// transient primary or a timed-out/blocked catalogue keeps the
// short window so a later load can still find the poster.
func TestCoverNoPosterCooldownDecision(t *testing.T) {
	placeholder := nativeCoverRepairVerdict{
		primaryErr:  fmt.Errorf("%w：努努影院海報為站方佔位圖", errNativeCoverInvalidImage),
		cover:       "https://img.example.test/placeholder.jpg",
		placeholder: true,
	}
	miss := errors.New("片源詳情沒有可用的備用海報\n找不到片名與類型完全相符的外部海報")
	if cooldown, noPoster := nativeCoverRepairCooldown(placeholder, miss); !noPoster ||
		cooldown != nativeCoverNoPosterCooldown {
		t.Fatalf("placeholder+miss = %v, %v; want long no-poster cooldown", cooldown, noPoster)
	}
	if nativeCoverNoPosterCooldown < 12*time.Hour ||
		nativeCoverNoPosterCooldown > 24*time.Hour {
		t.Fatalf("no-poster cooldown %v outside 12-24h", nativeCoverNoPosterCooldown)
	}

	for name, verdict := range map[string]nativeCoverRepairVerdict{
		"404":        {primaryErr: &nativeCoverHTTPStatusError{StatusCode: 404}},
		"410":        {primaryErr: &nativeCoverHTTPStatusError{StatusCode: 410}},
		"no primary": {primaryErr: errors.New("片源尚未提供原始海報網址")},
		"invalid":    {primaryErr: errors.New("海報網址無效")},
	} {
		if _, noPoster := nativeCoverRepairCooldown(verdict, miss); !noPoster {
			t.Fatalf("%s primary + repair miss must be a no-poster verdict", name)
		}
	}

	// Transient primaries never become verdicts, even when the
	// external search misses.
	for name, verdict := range map[string]nativeCoverRepairVerdict{
		"503":      {primaryErr: &nativeCoverHTTPStatusError{StatusCode: 503}},
		"403":      {primaryErr: &nativeCoverHTTPStatusError{StatusCode: 403}},
		"cooldown": {primaryErr: errors.New("海報網址暫時冷卻，略過重複請求")},
		"none":     {},
	} {
		if cooldown, noPoster := nativeCoverRepairCooldown(verdict, miss); noPoster ||
			cooldown != nativeCoverRepairTransientCooldown {
			t.Fatalf("%s primary = %v, %v; want short cooldown", name, cooldown, noPoster)
		}
	}

	// A chain that timed out or was blocked leaves the verdict
	// unconfirmed.
	for name, repairErr := range map[string]error{
		"deadline":   context.DeadlineExceeded,
		"blocked":    errors.New("外部海報搜尋回應 HTTP 403"),
		"rate limit": errors.New("外部海報搜尋回應 HTTP 429"),
		"cooldown":   errors.New("海報節點暫時冷卻，略過重複請求"),
		"uninit":     errors.New("外部海報搜尋用戶端尚未初始化"),
	} {
		if cooldown, noPoster := nativeCoverRepairCooldown(placeholder, repairErr); noPoster ||
			cooldown != nativeCoverRepairTransientCooldown {
			t.Fatalf("placeholder+%s = %v, %v; want short cooldown", name, cooldown, noPoster)
		}
	}

	// Success never becomes a verdict.
	if _, noPoster := nativeCoverRepairCooldown(placeholder, nil); noPoster {
		t.Fatal("successful repair must not be a no-poster verdict")
	}
}

// Only a proven placeholder primary shortens the repair budget.
func TestCoverRepairBudgetPlaceholder(t *testing.T) {
	if got := nativeCoverRepairBudget(true); got != 8*time.Second {
		t.Fatalf("placeholder budget = %v, want 8s", got)
	}
	if got := nativeCoverRepairBudget(false); got != 22*time.Second {
		t.Fatalf("default budget = %v, want 22s", got)
	}
}

// The verdict persists across restarts bound to its exact
// primary address, and a non-force load answers with the fast
// sentinel instead of re-running the repair chain. A changed
// cover URL and strict sources are never suppressed.
func TestCoverNoPosterVerdictPersistsAndAnswersFast(t *testing.T) {
	directory := t.TempDir()
	cover := "https://img.example.test/gone.jpg"
	cache := newNativeCoverCache(directory, nil)
	cache.mu.Lock()
	cache.repairs["nunuyy:gone-1"] = &nativeCoverRepair{
		done:     make(chan struct{}),
		err:      errNativeCoverNoPoster,
		retryAt:  time.Now().Add(nativeCoverNoPosterCooldown),
		noPoster: true,
		cover:    cover,
	}
	cache.persistCoverRepairsLocked()
	cache.mu.Unlock()

	restarted := newNativeCoverCache(directory, nil)
	if !restarted.noPosterCoverActive("nunuyy:gone-1", cover) {
		t.Fatal("persisted no-poster verdict not restored")
	}
	if restarted.noPosterCoverActive(
		"nunuyy:gone-1", "https://img.example.test/new.jpg",
	) {
		t.Fatal("verdict must not suppress a changed cover URL")
	}
	if restarted.noPosterCoverActive("shise:gone-1", cover) {
		t.Fatal("strict sources must never take a saved verdict")
	}

	// Non-force load: fast sentinel, no network/repair chain
	// (the cache has no downloader at all).
	drama := nativeDrama{
		ID: "nunuyy:gone-1", Source: sourceNunuyy,
		Title: "無海報作品", Cover: cover,
	}
	started := time.Now()
	if _, err := restarted.load(context.Background(), drama, false); err == nil ||
		!strings.Contains(err.Error(), "暫無可用海報") {
		t.Fatalf("load err = %v, want no-poster sentinel", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("sentinel load took %v, want fast", elapsed)
	}

	// An expired verdict no longer answers.
	restarted.mu.Lock()
	restarted.repairs["nunuyy:gone-1"].retryAt = time.Now().Add(-time.Minute)
	restarted.mu.Unlock()
	if restarted.noPosterCoverActive("nunuyy:gone-1", cover) {
		t.Fatal("expired verdict must not answer")
	}
}

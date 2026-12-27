package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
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

// Chen 2026-12-27: 努努影院《戀愛方程式》《諸神之戰3》
// 《讓我來告訴你》have no official poster (806B placeholder,
// year 2030 unreleased) — skip the official image entirely
// and present the title poster directly on load, cold start
// included. The registry is source + exact normalized title:
// the cover URLs are ordinary per-work numeric paths, so no
// URL pattern can identify them before a fetch.
func TestKnownNoPosterWorkRegistry(t *testing.T) {
	for _, drama := range []nativeDrama{
		{ID: "nunuyy:dianying-1", Source: sourceNunuyy, Title: "戀愛方程式"},
		{ID: "nunuyy:dianying-2", Source: sourceNunuyy, Title: "恋爱方程式"},
		{ID: "nunuyy:dianying-3", Source: sourceNunuyy, Title: "諸神之戰3"},
		{ID: "nunuyy:dianying-4", Source: sourceNunuyy, Title: "诸神之战3"},
		{ID: "nunuyy:dianying-5", Source: sourceNunuyy, Title: "諸神之戰 ３"},
		{ID: "nunuyy:dianying-6", Source: sourceNunuyy, Title: "讓我來告訴你"},
		{ID: "nunuyy:dianying-7", Source: sourceNunuyy, Title: "让我来告诉你..."},
		// Source recovered from the id when the row omits it,
		// and the site-side original title still identifies
		// the work after a title correction.
		{ID: "nunuyy:dianying-8", Title: "諸神之戰3"},
		{ID: "nunuyy:dianying-9", Source: sourceNunuyy,
			Title: "Clash of the Titans 3", OriginalTitle: "诸神之战3"},
	} {
		if !nativeKnownNoPosterWork(drama) {
			t.Fatalf("%+v must be a known no-poster work", drama)
		}
	}
	for _, drama := range []nativeDrama{
		// Same title on another source may carry a real
		// poster (楓林網《諸神之戰3》does, of the first film).
		{ID: "maple:1", Source: sourceMaple, Title: "諸神之戰3"},
		{ID: "kkys:1", Source: sourceKKYS, Title: "讓我來告訴你"},
		// Sequels/spinoffs and other nunuyy works fetch
		// normally; exact title only.
		{ID: "nunuyy:dianying-10", Source: sourceNunuyy, Title: "戀愛方程式外傳"},
		{ID: "nunuyy:dianying-11", Source: sourceNunuyy, Title: "諸神之戰2"},
		{ID: "nunuyy:dianying-12", Source: sourceNunuyy, Title: "凡人修仙傳"},
		{ID: "nunuyy:dianying-13", Source: sourceNunuyy, Title: ""},
	} {
		if nativeKnownNoPosterWork(drama) {
			t.Fatalf("%+v must not be a known no-poster work", drama)
		}
	}
}

// A known no-poster work answers load() with the sentinel
// before any network or repair work — cold start, force
// load, and rows carrying candidates/fallbacks included.
func TestKnownNoPosterLoadAnswersWithoutFetch(t *testing.T) {
	var calls atomic.Int32
	downloader := &Downloader{client: &http.Client{
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, fmt.Errorf("known no-poster load must not fetch %s", request.URL)
		}),
	}}
	cache := newNativeCoverCache(t.TempDir(), downloader)
	drama := nativeDrama{
		ID: "nunuyy:dianying-20308571", Source: sourceNunuyy,
		Title: "诸神之战3", Category: "電影", OnlineDate: "2030",
		Cover:           "https://www.nnyy.in/nnimg2/20308571.jpg",
		CoverCandidates: []string{"https://www.nnyy.in/nnimg/20308571.jpg"},
		FallbackCover:   "https://img.example.test/stale-fallback.jpg",
	}
	for _, force := range []bool{false, true} {
		started := time.Now()
		if _, err := cache.load(context.Background(), drama, force); !errors.Is(err, errNativeCoverNoPoster) {
			t.Fatalf("load(force=%v) err = %v, want no-poster sentinel", force, err)
		}
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			t.Fatalf("load(force=%v) took %v, want immediate", force, elapsed)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("known no-poster load made %d network calls, want 0", calls.Load())
	}
}

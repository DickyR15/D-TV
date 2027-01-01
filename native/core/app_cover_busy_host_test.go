package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Busy poster host, all sources (Chen 2026-12-30): kkys first
// showed slow + title-only posters; every source without its own
// retry matrix had the same single-attempt + 90s node-cooldown
// shape. Budgets and the busy cooldown are now uniform.
func TestCoverBusyHostBudgetsAllSources(t *testing.T) {
	for _, source := range []string{
		sourceKKYS, sourceFourKVM, sourceXYKK, sourceNunuyy,
		sourceMissAV, sourcePPP, sourceMadou, sourceChaoliu,
		sourceHuangguoAI, sourceHuangguoVideo, sourceYeguo,
		sourceHuangju, sourceJinguo, sourceHanxiaoquan, sourceIkanBot,
	} {
		if got := nativeCoverAttemptTimeout(source, "https://img.example.invalid/a.jpg"); got != 3500*time.Millisecond {
			t.Fatalf("%s attempt timeout = %v, want 6s", source, got)
		}
		if got := nativeCoverFetchTimeout(source); got != 15*time.Second {
			t.Fatalf("%s fetch timeout = %v, want 15s", source, got)
		}
	}
	if nativeCoverBusyCooldown != 20*time.Second {
		t.Fatalf("busy cooldown = %v, want 20s", nativeCoverBusyCooldown)
	}
	// Deliberate cooldowns stay long.
	if got := nativeCoverNodeCooldown(&nativeCoverHTTPStatusError{StatusCode: 429}); got != 2*time.Minute {
		t.Fatalf("429 node cooldown = %v, want 2m", got)
	}
	if got := nativeCoverFailureCooldown(&nativeCoverHTTPStatusError{StatusCode: 404}); got != 30*time.Minute {
		t.Fatalf("404 failure cooldown = %v, want 30m", got)
	}
}

func TestCoverFallbackAttemptsScope(t *testing.T) {
	address := "https://img.example.invalid/a.jpg"
	referer := "https://site.example.invalid/"
	for _, source := range []string{
		sourceKKYS, sourceMissAV, sourcePPP, sourceHongguo,
		sourceHanxiaoquan, sourceHuangguoAI, "",
	} {
		attempts := nativeCoverFallbackAttempts(source, address, referer)
		if len(attempts) != 2 || attempts[0].referer != "" ||
			attempts[1].userAgent != adultUserAgent ||
			!attempts[0].rootRefererRetry || !attempts[1].rootRefererRetry {
			t.Fatalf("%s fallback attempts = %+v", source, attempts)
		}
	}
	// Own-matrix sources and verified Jable are untouched.
	for _, source := range []string{
		sourceDuoduo, sourceJable, sourceXMOREX, sourceGetAV, sourcePPNix,
	} {
		if attempts := nativeCoverFallbackAttempts(source, address, referer); attempts != nil {
			t.Fatalf("%s fallback attempts = %+v, want nil", source, attempts)
		}
	}
}

// A non-matrix source whose poster host is busy for the site
// Referer shape (503) but serves the no-Referer shape must still
// get its poster in the same load, even while the host node is
// already cooling from earlier cards.
func TestMissAVPosterBusyHostVariantRecovers(t *testing.T) {
	plain := hardeningCoverPNG(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(plain)
	}))
	defer upstream.Close()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cover := upstream.URL + "/a.jpg"
	// Host already cooling: the primary attempt is skipped, the
	// variants must still run.
	for i := 0; i < 3; i++ {
		engine.covers.noteCoverNodeFailure(cover,
			&nativeCoverHTTPStatusError{StatusCode: 503})
	}
	if !engine.covers.coverNodeOnCooldown(cover) {
		t.Fatal("node not cooling after streak")
	}
	drama := nativeDrama{
		ID: "missav:test1", Source: sourceMissAV, Title: "x", Cover: cover,
	}
	path, err := engine.covers.loadAddress(context.Background(), drama, false)
	if err != nil || path == "" {
		t.Fatalf("loadAddress path=%q err=%v", path, err)
	}
}

// Multi-domain poster failover: known CDN shards serve the same
// path, so a busy shard fails over to its siblings in the same
// load; unknown hosts are never guessed.
func TestCoverShardDomainFailover(t *testing.T) {
	got := nativeCoverShardAddresses("https://img9.doubanio.com/view/photo/x.jpg")
	want := []string{
		"https://img1.doubanio.com/view/photo/x.jpg",
		"https://img3.doubanio.com/view/photo/x.jpg",
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("doubanio shards = %v, want %v", got, want)
	}
	if got := nativeCoverShardAddresses("https://vres.example.invalid/a.jpg"); got != nil {
		t.Fatalf("unknown host shards = %v, want nil", got)
	}
	// Retry-matrix sources get shard variants only.
	attempts := nativeCoverFallbackAttempts(sourcePPNix,
		"https://i0.hdslb.com/bfs/x.jpg", "https://www.bilibili.com/")
	if len(attempts) != 2 || attempts[0].address != "https://i1.hdslb.com/bfs/x.jpg" {
		t.Fatalf("retry-source shard attempts = %+v", attempts)
	}
}

// kkys cover host moved (Chen 2026-12-30): the site's own
// resourceDomainChecker lists vres.crw279.com; the old
// vres.jzxjlj.com resets every connection and site domains
// 403 the same path, so old-host covers heal to the new host.
func TestKKYSCoverMirrorAddresses(t *testing.T) {
	got := nativeCoverShardAddresses("https://vres.jzxjlj.com/vod1/vod/cover/x.jpg")
	want := []string{"https://vres.crw279.com/vod1/vod/cover/x.jpg"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("kkys mirrors = %v, want %v", got, want)
	}
	if !strings.Contains(kkysPresetScript, "vres.crw279.com") {
		t.Fatal("kkys preset cover host not updated")
	}
}

// Raced busy-host attempts: a hanging primary must not hold the
// card through its full attempt timeout before the variant runs.
func TestCoverAttemptsRacedHangingPrimary(t *testing.T) {
	plain := hardeningCoverPNG(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "" {
			time.Sleep(3 * time.Second)
		}
		_, _ = w.Write(plain)
	}))
	defer upstream.Close()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cover := upstream.URL + "/a.jpg"
	drama := nativeDrama{
		ID: "kkys:test1", Source: sourceKKYS, Title: "x", Cover: cover,
	}
	started := time.Now()
	path, err := engine.covers.loadAddress(context.Background(), drama, false)
	if err != nil || path == "" {
		t.Fatalf("loadAddress path=%q err=%v", path, err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("raced load took %v, want < 2s (serial walk was 3.5s+)", elapsed)
	}
}

// MissAV/douban posters can 200-challenge or 404/418 on every
// shard while existing; wsrv edge is the last fallback variant.
func TestCoverProxyFallbackMissAVDouban(t *testing.T) {
	for _, address := range []string{
		"https://d.surrit.com/abc/cover-n.jpg",
		"https://img1.doubanio.com/view/photo/x.jpg",
	} {
		attempts := nativeCoverFallbackAttempts(sourceMissAV, address, "https://missav.live/")
		last := attempts[len(attempts)-1]
		if !strings.HasPrefix(last.address, "https://wsrv.nl/") {
			t.Fatalf("%s last attempt = %q, want wsrv proxy", address, last.address)
		}
		// A 404 origin is exactly when the edge copy must run:
		// busyVariant attempts are skipped after a permanent
		// miss, which silently dropped this variant (Chen log
		// 2027-01-01: 12 MissAV cover_failed HTTP 404).
		if last.busyVariant {
			t.Fatalf("%s wsrv attempt is busyVariant, 404 would skip it", address)
		}
	}
	attempts := nativeCoverFallbackAttempts(sourceMissAV,
		"https://img.example.invalid/a.jpg", "https://missav.live/")
	for _, attempt := range attempts {
		if strings.HasPrefix(attempt.address, "https://wsrv.nl/") {
			t.Fatalf("unknown host got proxy variant: %+v", attempts)
		}
	}
}

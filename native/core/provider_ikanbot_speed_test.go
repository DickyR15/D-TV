package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 愛看 speed (Chen 51969048544): catalog/load-more paints
// without waiting for episode-count proofs; counts prove in
// the background and heal cached reads. Simulated production
// path: 36-card listing (instant) + detail proofs at 200ms
// each (detail page + lines API, 100ms apiece). Before: the
// catalog response waited out the 1.2s foreground budget.
// After: it returns with the listing, tail proves all 36.
func TestIkanbotCatalogPaintsBeforeCountBackfill(t *testing.T) {
	const cards = 36
	baseID := 519690485400
	for i := 0; i < cards; i++ {
		id := fmt.Sprint(baseID + i)
		catalogCountCache.Delete(catalogCountKey(sourceIkanBot, id))
		catalogCountNegative.Delete(catalogCountKey(sourceIkanBot, id))
	}
	var detailCalls atomic.Int32
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.HasPrefix(request.URL.Path, "/hot/"):
			var builder strings.Builder
			for i := 0; i < cards; i++ {
				fmt.Fprintf(&builder,
					`<div class="module-item"><a href="/play/%d" title="速度劇%d"><img src="https://img.example.test/%d.webp" alt="速度劇%d"><span>速度劇%d</span></a></div>`,
					baseID+i, i, i, i, i)
			}
			builder.WriteString(`<a href="/hot/index-tv-热门-p-2.html">2</a>`)
			body = builder.String()
		case strings.HasPrefix(request.URL.Path, "/play/"):
			detailCalls.Add(1)
			time.Sleep(100 * time.Millisecond)
			id := strings.TrimPrefix(request.URL.Path, "/play/")
			body = fmt.Sprintf(`<h1 id="video_title">速度劇</h1>`+
				`<input id="current_id" value="%s">`+
				`<input id="e_token" value="%s">`+
				`<input id="mtype" value="2">`,
				id, strings.Repeat("abcdefghij", 8))
		case request.URL.Path == "/api/getResN":
			time.Sleep(100 * time.Millisecond)
			var episodes []string
			for episode := 1; episode <= 24; episode++ {
				episodes = append(episodes, fmt.Sprintf(
					"第%d集$https://cdn.example.test/%d.m3u8", episode, episode))
			}
			body = fmt.Sprintf(
				`{"state":1,"data":{"list":[{"resData":"[{\"flag\":\"1080P\",\"url\":\"%s\"}]"}]}}`,
				strings.Join(episodes, "#"))
		default:
			return &http.Response{StatusCode: http.StatusNotFound,
				Body:   io.NopCloser(strings.NewReader("not found")),
				Header: make(http.Header), Request: request}, nil
		}
		return &http.Response{StatusCode: http.StatusOK,
			Body:   io.NopCloser(strings.NewReader(body)),
			Header: make(http.Header), Request: request}, nil
	})
	downloader := &Downloader{client: &http.Client{Transport: transport},
		cfg: defaultConfig(), limiter: newRequestLimiter(3, 0)}
	start := time.Now()
	items, hasMore, err := downloader.fetchIkanbotCatalogPage(
		context.Background(), 1, "tv-热门", "")
	paint := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != cards || !hasMore {
		t.Fatalf("catalog items=%d hasMore=%v, want %d/true", len(items), hasMore, cards)
	}
	t.Logf("catalog paint (listing only, proofs in background): %v", paint)
	if paint > 600*time.Millisecond {
		t.Fatalf("catalog blocked %v on count backfill, want listing-first", paint)
	}
	// Background tail proves every count exactly (24), nothing
	// fabricated, then a cached re-read applies them instantly.
	deadline := time.Now().Add(10 * time.Second)
	for {
		proven := 0
		for i := 0; i < cards; i++ {
			if cachedCatalogEpisodeCount(sourceIkanBot, fmt.Sprint(baseID+i)) == 24 {
				proven++
			}
		}
		if proven == cards {
			t.Logf("background tail proved %d/%d counts in %v (detail calls %d)",
				proven, cards, time.Since(start), detailCalls.Load())
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background tail proved %d/%d counts", proven, cards)
		}
		time.Sleep(20 * time.Millisecond)
	}
	fresh := []Drama{{Source: sourceIkanBot, SourceID: fmt.Sprint(baseID),
		CategoryName: "電視劇"}}
	enrichCatalogEpisodeCounts(context.Background(), sourceIkanBot, fresh,
		downloader.ikanbotDetailEpisodeCount)
	if nunuyyDramaEpisodeCount(fresh[0]) != 24 {
		t.Fatalf("proven count not applied on re-read: %+v", fresh[0])
	}
}

// Category switch back: a cached 愛看 listing inside its TTL
// is fresh even while counts are still unknown, so the switch
// paints from cache with no network re-read. Other backfill
// sources keep the not-fresh heal round-trip.
func TestIkanbotCachedCatalogFreshDespiteUnknownCounts(t *testing.T) {
	engine := &nativeEngine{
		directory: t.TempDir(),
		catalogs: map[string][]nativeDrama{
			"ikanbot|tv-热门": {{
				ID:     providerDramaID(sourceIkanBot, "519690485500"),
				Source: sourceIkanBot, SourceID: "519690485500",
				Title: "快取劇", Category: "電視劇",
			}},
			"ppnix|tv": {{
				ID:     providerDramaID(sourcePPNix, "tv/519690485500"),
				Source: sourcePPNix, SourceID: "tv/519690485500",
				Title: "對照劇", Category: "電視劇",
			}},
		},
		catalogStates: map[string]nativeCatalogState{
			"ikanbot|tv-热门": {UpdatedAt: time.Now(), Page: 2, HasMore: true,
				CountsIncomplete: true},
			"ppnix|tv": {UpdatedAt: time.Now(), Page: 1, HasMore: true,
				CountsIncomplete: true},
		},
	}
	catalogCountCache.Delete(catalogCountKey(sourceIkanBot, "519690485500"))
	cached := engine.nativeCached("ikanbot|tv-热门")
	if !cached.Fresh || cached.Page != 2 || len(cached.Items) != 1 {
		t.Fatalf("ikanbot cached = fresh %v page %d items %d, want fresh/2/1",
			cached.Fresh, cached.Page, len(cached.Items))
	}
	if preview := engine.nativeCachedPreview("ikanbot|tv-热门"); !preview.Fresh {
		t.Fatal("ikanbot cached preview not fresh despite TTL listing")
	}
	if other := engine.nativeCached("ppnix|tv"); other.Fresh {
		t.Fatal("ppnix cached became fresh with unknown counts; heal round-trip lost")
	}
}

// Load-more serves the already-merged cached page (prefetched
// or loaded earlier this TTL) with no network fetch: the
// engine has no downloader, so any fetch would fail/panic.
func TestIkanbotLoadMoreServesCachedPage(t *testing.T) {
	items := make([]nativeDrama, 0, 72)
	for i := 0; i < 72; i++ {
		id := fmt.Sprint(519690485600 + i)
		items = append(items, nativeDrama{
			ID:     providerDramaID(sourceIkanBot, id),
			Source: sourceIkanBot, SourceID: id,
			Title: fmt.Sprintf("載入劇%d", i), Category: "電視劇", Episodes: 12,
		})
	}
	engine := &nativeEngine{
		directory: t.TempDir(),
		catalogs:  map[string][]nativeDrama{"ikanbot|tv-热门": items},
		catalogStates: map[string]nativeCatalogState{
			"ikanbot|tv-热门": {UpdatedAt: time.Now(), Page: 2, HasMore: true},
		},
	}
	start := time.Now()
	result, err := engine.nativeCatalog(context.Background(), nativeInput{
		Source: sourceIkanBot, Category: "tv-热门", Page: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Page != 2 || len(result.Items) != 72 || !result.HasMore {
		t.Fatalf("load-more = page %d items %d hasMore %v, want 2/72/true",
			result.Page, len(result.Items), result.HasMore)
	}
	t.Logf("load-more cached serve: %v", time.Since(start))
}

// A foreground 愛看 request cancels the advisory prefetch so a
// category switch never queues behind it on the catalog lock.
func TestIkanbotForegroundCancelsPrefetch(t *testing.T) {
	engine := &nativeEngine{}
	cancelled := false
	engine.ikanbotPrefetchKey = "tv-热门|2"
	engine.ikanbotPrefetchCancel = func() { cancelled = true }
	engine.cancelIkanbotPrefetch()
	if !cancelled || engine.ikanbotPrefetchCancel != nil ||
		engine.ikanbotPrefetchKey != "" {
		t.Fatalf("prefetch not cancelled/cleared: cancelled=%v key=%q",
			cancelled, engine.ikanbotPrefetchKey)
	}
	// No downloader / invalid page: scheduling is a no-op.
	engine.scheduleIkanbotPrefetch("tv-热门", 2)
	engine.scheduleIkanbotPrefetch("tv-热门", 1)
	if engine.ikanbotPrefetchCancel != nil {
		t.Fatal("prefetch scheduled without a downloader")
	}
}

// Limiter priority classes (Chen 51981526393 round): with the
// production limiter (3 concurrent, 250ms pacing) a 24-card
// page's backfill tail (48 requests, 500ms per detail proof)
// must not queue the next foreground listing or starve the
// next-page prefetch. Before: backfill counted toward the
// shared active total, so the category-switch listing waited
// out the tail (4-8s) and the prefetch (needing active == 0)
// died on its context, making every load-more pay the network.
func TestIkanbotLimiterPriorityDuringBackfillTail(t *testing.T) {
	const cards = 24
	const episodes = 18
	baseID := 519815263900
	for _, offset := range []int{0, 1000, 2000, 3000} {
		for i := 0; i < cards; i++ {
			id := fmt.Sprint(baseID + offset + i)
			catalogCountCache.Delete(catalogCountKey(sourceIkanBot, id))
			catalogCountNegative.Delete(catalogCountKey(sourceIkanBot, id))
		}
	}
	var listingMu sync.Mutex
	listingCounts := map[string]int{}
	var detailInFlight, detailMax atomic.Int32
	detailDelay := func() {
		current := detailInFlight.Add(1)
		for {
			peak := detailMax.Load()
			if current <= peak || detailMax.CompareAndSwap(peak, current) {
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
		detailInFlight.Add(-1)
	}
	cardsHTML := func(offset int, nextPage string) string {
		var builder strings.Builder
		for i := 0; i < cards; i++ {
			fmt.Fprintf(&builder,
				`<div class="module-item"><a href="/play/%d" title="優先劇%d"><img src="https://img.example.test/%d.webp" alt="優先劇%d"><span>優先劇%d</span></a></div>`,
				baseID+offset+i, offset+i, offset+i, offset+i, offset+i)
		}
		if nextPage != "" {
			fmt.Fprintf(&builder, `<a href="%s">next</a>`, nextPage)
		}
		return builder.String()
	}
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body := ""
		switch request.URL.Path {
		case "/hot/index-tv-热门.html":
			body = cardsHTML(0, "/hot/index-tv-热门-p-2.html")
		case "/hot/index-tv-热门-p-2.html":
			body = cardsHTML(1000, "/hot/index-tv-热门-p-3.html")
		case "/hot/index-tv-韩剧.html":
			body = cardsHTML(2000, "/hot/index-tv-韩剧-p-2.html")
		case "/hot/index-tv-韩剧-p-2.html":
			body = cardsHTML(3000, "")
		case "/api/getResN":
			detailDelay()
			var lines []string
			for episode := 1; episode <= episodes; episode++ {
				lines = append(lines, fmt.Sprintf(
					"第%d集$https://cdn.example.test/%d.m3u8", episode, episode))
			}
			body = fmt.Sprintf(
				`{"state":1,"data":{"list":[{"resData":"[{\"flag\":\"1080P\",\"url\":\"%s\"}]"}]}}`,
				strings.Join(lines, "#"))
		default:
			if !strings.HasPrefix(request.URL.Path, "/play/") {
				return &http.Response{StatusCode: http.StatusNotFound,
					Body:   io.NopCloser(strings.NewReader("not found")),
					Header: make(http.Header), Request: request}, nil
			}
			detailDelay()
			id := strings.TrimPrefix(request.URL.Path, "/play/")
			body = fmt.Sprintf(`<h1 id="video_title">優先劇</h1>`+
				`<input id="current_id" value="%s">`+
				`<input id="e_token" value="%s">`+
				`<input id="mtype" value="2">`,
				id, strings.Repeat("abcdefghij", 8))
		}
		if strings.HasPrefix(request.URL.Path, "/hot/") {
			listingMu.Lock()
			listingCounts[request.URL.Path]++
			listingMu.Unlock()
		}
		return &http.Response{StatusCode: http.StatusOK,
			Body:   io.NopCloser(strings.NewReader(body)),
			Header: make(http.Header), Request: request}, nil
	})
	limiter := newRequestLimiter(3, 250*time.Millisecond)
	downloader := &Downloader{client: &http.Client{Transport: transport},
		cfg: defaultConfig(), limiter: limiter}
	engine := &nativeEngine{
		directory:     t.TempDir(),
		downloader:    downloader,
		catalogs:      map[string][]nativeDrama{},
		catalogStates: map[string]nativeCatalogState{},
	}
	defer engine.cancelIkanbotPrefetch()
	proven := func(offset int) int {
		count := 0
		for i := 0; i < cards; i++ {
			if cachedCatalogEpisodeCount(sourceIkanBot,
				fmt.Sprint(baseID+offset+i)) == episodes {
				count++
			}
		}
		return count
	}
	listingCount := func(path string) int {
		listingMu.Lock()
		defer listingMu.Unlock()
		return listingCounts[path]
	}

	start := time.Now()
	page1, err := engine.nativeCatalog(context.Background(), nativeInput{
		Source: sourceIkanBot, Category: "tv-热门", Page: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Items) != cards || !page1.HasMore {
		t.Fatalf("page1 items=%d hasMore=%v, want %d/true",
			len(page1.Items), page1.HasMore, cards)
	}
	t.Logf("page1 paint: %v", time.Since(start))

	// The page-2 prefetch scheduled by the page-1 read lands
	// while the page-1 tail is still proving counts.
	prefetchDeadline := time.Now().Add(5 * time.Second)
	for engine.nativeCached("ikanbot|tv-热门").Page < 2 {
		if time.Now().After(prefetchDeadline) {
			t.Fatalf("prefetch did not land during tail (proven %d/%d, listings %v)",
				proven(0), cards, listingCounts)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("prefetch landed at %v with %d/%d page1 counts proven",
		time.Since(start), proven(0), cards)
	if proven(0) >= cards {
		t.Fatal("prefetch only landed after the whole tail finished")
	}
	if got := listingCount("/hot/index-tv-热门-p-2.html"); got != 1 {
		t.Fatalf("page2 listing requests = %d, want exactly the 1 prefetch", got)
	}

	// Load-more serves the prefetched page from cache: zero
	// additional listing requests.
	loadMore, err := engine.nativeCatalog(context.Background(), nativeInput{
		Source: sourceIkanBot, Category: "tv-热门", Page: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if loadMore.Page != 2 || len(loadMore.Items) != 2*cards {
		t.Fatalf("load-more page=%d items=%d, want 2/%d",
			loadMore.Page, len(loadMore.Items), 2*cards)
	}
	if got := listingCount("/hot/index-tv-热门-p-2.html"); got != 1 {
		t.Fatalf("load-more made listing requests: page2 total %d, want 1", got)
	}

	// Category switch while the tail is still in flight: the
	// listing must not queue behind backfill.
	limiter.mu.Lock()
	tailActive := limiter.backfillActive
	limiter.mu.Unlock()
	if tailActive == 0 {
		t.Fatal("backfill tail already drained; switch timing proves nothing")
	}
	switchStart := time.Now()
	switched, err := engine.nativeCatalog(context.Background(), nativeInput{
		Source: sourceIkanBot, Category: "tv-韩剧", Page: 1,
	})
	switchElapsed := time.Since(switchStart)
	if err != nil {
		t.Fatal(err)
	}
	if len(switched.Items) != cards {
		t.Fatalf("switched category items=%d, want %d", len(switched.Items), cards)
	}
	t.Logf("category switch listing during tail (%d backfill active): %v",
		tailActive, switchElapsed)
	if switchElapsed > 600*time.Millisecond {
		t.Fatalf("category switch queued %v behind backfill tail, want <600ms",
			switchElapsed)
	}

	// Backfill stays parallel, not serialized by the limiter:
	// serial proofs would take 24*500ms = 12s.
	tailDeadline := time.Now().Add(10 * time.Second)
	for proven(0) < cards {
		if time.Now().After(tailDeadline) {
			t.Fatalf("tail proved %d/%d counts", proven(0), cards)
		}
		time.Sleep(20 * time.Millisecond)
	}
	tailElapsed := time.Since(start)
	t.Logf("page1 tail proved %d/%d in %v (serial 12s), max detail concurrency %d",
		proven(0), cards, tailElapsed, detailMax.Load())
	if tailElapsed > 6*time.Second {
		t.Fatalf("tail took %v, want under half the 12s serial time", tailElapsed)
	}
	if detailMax.Load() <= 3 {
		t.Fatalf("detail concurrency peaked at %d, backfill serialized by limiter",
			detailMax.Load())
	}

	// Drain every tail before the temp directory goes away.
	engine.cancelIkanbotPrefetch()
	drainDeadline := time.Now().Add(10 * time.Second)
	for {
		limiter.mu.Lock()
		active := limiter.backfillActive + limiter.prefetchActive
		limiter.mu.Unlock()
		if active == 0 && detailInFlight.Load() == 0 {
			break
		}
		if time.Now().After(drainDeadline) {
			t.Fatalf("tails did not drain: limiter active %d", active)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Limiter classes directly: foreground acquires despite a full
// backfill tail; new backfill starts yield to a waiting
// foreground request and to an in-flight catalog prefetch,
// then proceed once they clear.
func TestRequestLimiterBackfillPriorityClasses(t *testing.T) {
	limiter := newRequestLimiter(3, 250*time.Millisecond)
	countCtx := context.WithValue(context.Background(),
		catalogCountFetchKey{}, true)
	prefetchCtx := context.WithValue(context.Background(),
		backgroundCatalogKey{}, true)
	prefetchCtx = context.WithValue(prefetchCtx, catalogPrefetchKey{}, true)
	acquire := func(ctx context.Context, url string) func() {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		release, err := limiter.acquire(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	acquireAsync := func(ctx context.Context, url string) chan func() {
		acquired := make(chan func(), 1)
		go func() {
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return
			}
			if release, err := limiter.acquire(ctx, request); err == nil {
				acquired <- release
			}
		}()
		return acquired
	}
	assertBlocked := func(name string, acquired chan func()) {
		t.Helper()
		select {
		case release := <-acquired:
			release()
			t.Fatalf("%s acquired while it should yield", name)
		case <-time.After(200 * time.Millisecond):
		}
	}
	assertAcquires := func(name string, acquired chan func()) func() {
		t.Helper()
		select {
		case release := <-acquired:
			return release
		case <-time.After(2 * time.Second):
			t.Fatalf("%s did not acquire after priority cleared", name)
			return nil
		}
	}

	// A full 12-wide backfill tail does not count toward the
	// foreground cap.
	var tail []func()
	for i := 0; i < 12; i++ {
		tail = append(tail, acquire(countCtx,
			fmt.Sprintf("https://admin-api.aikanbot.com/play/5198152639%02d", i)))
	}
	foreground := acquireAsync(context.Background(),
		"https://admin-api.aikanbot.com/hot/index-tv-韩剧.html")
	releaseForeground := assertAcquires("foreground listing behind tail", foreground)
	releaseForeground()
	for _, release := range tail {
		release()
	}

	// New backfill starts yield while a prefetch is in flight.
	releasePrefetch := acquire(prefetchCtx,
		"https://admin-api.aikanbot.com/hot/index-tv-热门-p-2.html")
	held := acquireAsync(countCtx,
		"https://admin-api.aikanbot.com/play/519815263920")
	assertBlocked("backfill during prefetch", held)
	releasePrefetch()
	assertAcquires("backfill after prefetch", held)()

	// New backfill starts yield while a foreground request
	// waits for the cap, then proceed once it acquires.
	var holders []func()
	for i := 0; i < 3; i++ {
		holders = append(holders, acquire(context.Background(),
			fmt.Sprintf("https://fg%d.example.test/list", i)))
	}
	waiting := acquireAsync(context.Background(),
		"https://fg3.example.test/list")
	deadline := time.Now().Add(2 * time.Second)
	for {
		limiter.mu.Lock()
		waiters := limiter.foregroundWaiting
		limiter.mu.Unlock()
		if waiters == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fourth foreground request never queued")
		}
		time.Sleep(5 * time.Millisecond)
	}
	held = acquireAsync(countCtx,
		"https://admin-api.aikanbot.com/play/519815263921")
	assertBlocked("backfill during foreground wait", held)
	holders[0]()
	assertAcquires("queued foreground", waiting)()
	assertAcquires("backfill after foreground acquired", held)()
	for _, release := range holders[1:] {
		release()
	}
}

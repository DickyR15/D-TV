package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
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

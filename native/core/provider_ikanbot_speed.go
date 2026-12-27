package core

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// 愛看機器人 catalog speed (Chen device 51969048544,
// 2026-12-27: 載入更多/切分類再優化). The listing itself is one
// HTML page; what made it feel slow was everything queued
// behind it: the episode-count backfill held the catalog
// response for its foreground budget, a cached category whose
// counts were still incomplete was not-fresh so switching back
// re-fetched the listing over the network, and load-more
// always waited for its page fetch. Now: counts backfill
// fully in the background (catalogCountBudgetFor), the cached
// listing is fresh on TTL alone and paints instantly on a
// category switch (catalogCountsBlockFresh), a cached read
// re-kicks the count heal, and the next page prefetches in
// the background so load-more usually serves from cache.
// The limiter classes backfill separately from foreground
// (network_limiter.go): a 24-card page's 48-request tail no
// longer queues the next category listing or starves the
// prefetch behind it. Counts are still only ever proven by
// a detail fetch — unknown stays unknown, never fabricated.

// kickIkanbotCountBackfill restarts episode-count proving for
// a cached 愛看 catalog with still-unknown cards. Needed
// after an app restart (persisted rows, empty count cache)
// and whenever a previous tail died: the fresh cached listing
// no longer triggers a network re-read that would backfill.
// Non-blocking (zero foreground budget); in-flight dedup and
// the negative cache bound repeat kicks.
func (engine *nativeEngine) kickIkanbotCountBackfill(cacheKey string, items []nativeDrama) {
	base, _, _ := strings.Cut(cacheKey, "|")
	if canonicalProviderSource(base) != sourceIkanBot ||
		engine.downloader == nil || len(items) == 0 {
		return
	}
	dramas := make([]Drama, 0, len(items))
	for _, item := range items {
		if item.Episodes > 0 || item.SourceID == "" {
			continue
		}
		dramas = append(dramas, Drama{
			ID: item.ID, Source: sourceIkanBot, SourceID: item.SourceID,
			CategoryName: item.Category, Badge: item.Badge,
		})
		if len(dramas) >= catalogCountMaxPerPage {
			break
		}
	}
	if len(dramas) == 0 {
		return
	}
	enrichCatalogEpisodeCounts(context.Background(), sourceIkanBot,
		dramas, engine.downloader.ikanbotDetailEpisodeCount)
}

// ikanbotPrefetchKey marks a background next-page prefetch so
// it neither cancels itself as a foreground request nor
// chains into prefetching the page after next.
type ikanbotPrefetchKey struct{}

func isIkanbotPrefetch(ctx context.Context) bool {
	prefetch, _ := ctx.Value(ikanbotPrefetchKey{}).(bool)
	return prefetch
}

// scheduleIkanbotPrefetch fetches the next catalog page in the
// background (single attempt, bounded) and saves it into the
// catalog cache, so the user's load-more serves from cache
// instead of waiting on the network. In the request limiter
// it is a catalogPrefetchKey request: it acquires ahead of
// the episode-count backfill tail (only a waiting foreground
// request blocks it) and new backfill starts yield while it
// runs — as ordinary background work it starved behind the
// tail until its 20s context died and load-more always paid
// the network fetch. One prefetch at a time; a different page/category
// replaces it, and any foreground 愛看 catalog/search request
// cancels it so it never delays a category switch behind the
// per-source catalog lock.
func (engine *nativeEngine) scheduleIkanbotPrefetch(category string, nextPage int) {
	if nextPage < 2 || engine.downloader == nil {
		return
	}
	key := fmt.Sprintf("%s|%d", category, nextPage)
	engine.ikanbotPrefetchMu.Lock()
	if engine.ikanbotPrefetchKey == key && engine.ikanbotPrefetchCancel != nil {
		engine.ikanbotPrefetchMu.Unlock()
		return
	}
	if engine.ikanbotPrefetchCancel != nil {
		engine.ikanbotPrefetchCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	ctx = context.WithValue(ctx, ikanbotPrefetchKey{}, true)
	ctx = context.WithValue(ctx, backgroundCatalogKey{}, true)
	ctx = context.WithValue(ctx, catalogPrefetchKey{}, true)
	// One attempt, short per-request budget: a stalled
	// prefetch must not hold the catalog lock; load-more
	// simply falls back to its own foreground fetch.
	ctx = context.WithValue(ctx, providerTextAttemptsKey{}, 1)
	ctx = context.WithValue(ctx, providerTextTimeoutKey{}, 8*time.Second)
	engine.ikanbotPrefetchKey = key
	engine.ikanbotPrefetchCancel = cancel
	engine.ikanbotPrefetchMu.Unlock()
	go func() {
		defer func() {
			cancel()
			engine.ikanbotPrefetchMu.Lock()
			if engine.ikanbotPrefetchKey == key {
				engine.ikanbotPrefetchKey = ""
				engine.ikanbotPrefetchCancel = nil
			}
			engine.ikanbotPrefetchMu.Unlock()
		}()
		_, _ = engine.nativeCatalog(ctx, nativeInput{
			Source: sourceIkanBot, Category: category, Page: nextPage,
		})
	}()
}

// cancelIkanbotPrefetch yields the catalog lock / host to a
// foreground 愛看 request (category switch, load-more,
// search): the prefetch is advisory, the user is not.
func (engine *nativeEngine) cancelIkanbotPrefetch() {
	engine.ikanbotPrefetchMu.Lock()
	if engine.ikanbotPrefetchCancel != nil {
		engine.ikanbotPrefetchCancel()
		engine.ikanbotPrefetchCancel = nil
		engine.ikanbotPrefetchKey = ""
	}
	engine.ikanbotPrefetchMu.Unlock()
}

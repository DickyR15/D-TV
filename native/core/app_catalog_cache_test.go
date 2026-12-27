package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A page-1 refresh inherits deep pagination only when the
// fresh pager agrees with the stored state. On disagreement
// the stored state no longer describes the listing (the
// 韓小圈韓國動漫 poisoned state: a dedupe-collapsed page 2
// persisted Page=2/HasMore=false, and every refresh then
// overwrote the fresh HasMore=true, so page 2 was never
// requested again) — the fresh pager wins and pagination
// restarts from page 1. Hongguo keeps its prior semantics.
func TestSaveCatalogCachePageOnePaginationHeal(t *testing.T) {
	tests := []struct {
		name        string
		source      string
		storedPage  int
		storedMore  bool
		freshMore   bool
		wantPage    int
		wantHasMore bool
	}{
		{name: "poisoned terminal state heals to fresh pager",
			source: "hanxiaoquan|4", storedPage: 2, storedMore: false,
			freshMore: true, wantPage: 1, wantHasMore: true},
		{name: "agreeing deep state with more pages is inherited",
			source: "hanxiaoquan|4", storedPage: 5, storedMore: true,
			freshMore: true, wantPage: 5, wantHasMore: true},
		{name: "agreeing terminal deep state is inherited",
			source: "hanxiaoquan|4", storedPage: 2, storedMore: false,
			freshMore: false, wantPage: 2, wantHasMore: false},
		// Generic providers keep the stored deep state when the
		// fresh pager proves none; 韓小圈 is the exception (its
		// rendered pager is authoritative, see
		// TestSaveCatalogCacheHanxiaoquanFreshTerminalEndsLoopState).
		{name: "stored more-pages state kept when fresh pager proves none",
			source: "duoduo|1", storedPage: 5, storedMore: true,
			freshMore: false, wantPage: 5, wantHasMore: true},
		{name: "hongguo pagination semantics unchanged",
			source: sourceHongguo, storedPage: 2, storedMore: false,
			freshMore: true, wantPage: 2, wantHasMore: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			base, _, _ := strings.Cut(test.source, "|")
			row := nativeDrama{
				ID: base + ":1", Source: base, SourceID: "1",
				Title: "作品", Category: "動漫",
			}
			engine := &nativeEngine{
				directory: t.TempDir(),
				catalogs: map[string][]nativeDrama{
					test.source: {row},
				},
				catalogStates: map[string]nativeCatalogState{
					test.source: {
						UpdatedAt: time.Now().Add(-time.Hour),
						Page:      test.storedPage,
						HasMore:   test.storedMore,
					},
				},
			}
			result := nativeCatalogResult{
				Items:   []nativeDrama{row},
				Page:    1,
				HasMore: test.freshMore,
			}
			if err := engine.saveCatalogCache(test.source, &result); err != nil {
				t.Fatal(err)
			}
			if result.Page != test.wantPage || result.HasMore != test.wantHasMore {
				t.Fatalf("page-1 save = Page %d HasMore %v, want Page %d HasMore %v",
					result.Page, result.HasMore, test.wantPage, test.wantHasMore)
			}
			state := engine.catalogStates[test.source]
			if state.Page != test.wantPage || state.HasMore != test.wantHasMore {
				t.Fatalf("persisted state = Page %d HasMore %v, want Page %d HasMore %v",
					state.Page, state.HasMore, test.wantPage, test.wantHasMore)
			}
		})
	}
}

// Device path for the 韓小圈韓國動漫 load-more failure (Chen
// 51969048544/+1686, still failing on +1687/+1688): the
// persisted catalogs.json carries the pre-fix poisoned state
// hanxiaoquan|4 Page=2/HasMore=false, written recently
// enough to still be inside the catalog TTL, and the stored
// catalog holds one work beyond the fresh page 1 (a rotated-
// off / dedupe-dropped card the accumulating splice keeps).
// That extra row blocked the +1688 heal, and the fresh TTL
// suppressed the page-1 fetch that would run it, so first
// open in the new build must revalidate anyway: heal to
// Page=1/HasMore=true (a visible pager proves /hxq/4-2.html
// exists), and load-more must then append page 2's four
// distinct weak-metadata works. The cards share one generic
// poster identity, so the batch-identity guard is exercised
// on the same path: 29/4 distinct works must not collapse
// on it. Once page 2 lands, the terminal state is verified:
// a later page-1 refresh inherits it instead of resurrecting
// a load-more button with nothing new behind it.
func TestHanxiaoquanPoisonedCatalogStateHealsOnRestart(t *testing.T) {
	const genericPoster = "https://img.example.com/upload/vod/generic-anime.jpg"
	title := func(index int) string {
		// Distinct titles with no season/sequel markers.
		return "弱卡" + string(rune(0x4e00+index))
	}
	page1IDs := make([]string, 0, 29)
	for index := 0; index < 29; index++ {
		page1IDs = append(page1IDs, fmt.Sprintf("9873%02d", index+1))
	}
	page2IDs := []string{"987401", "987402", "987403", "987404"}
	for _, id := range append(append([]string{}, page1IDs...), page2IDs...) {
		defer hanxiaoquanDetailFingerprints.Delete(id)
	}

	staleRows := make([]nativeDrama, 0, len(page1IDs)+1)
	for index, id := range page1IDs {
		staleRows = append(staleRows, nativeDrama{
			ID:     providerDramaID(sourceHanxiaoquan, id),
			Source: sourceHanxiaoquan, SourceID: id,
			Title: title(index), Cover: genericPoster,
			Category: "動漫", Episodes: 1,
		})
	}
	// One accumulated work beyond the fresh page 1: the shape
	// that blocked the +1688 heal on Chen's device.
	staleRows = append(staleRows, nativeDrama{
		ID:     providerDramaID(sourceHanxiaoquan, "987299"),
		Source: sourceHanxiaoquan, SourceID: "987299",
		Title: title(100), Cover: genericPoster,
		Category: "動漫", Episodes: 1,
	})
	directory := t.TempDir()
	disk := nativeCatalogDisk{
		Version: 3, Epoch: nativeCatalogCacheEpoch,
		Catalogs: map[string][]nativeDrama{
			"hanxiaoquan|4": staleRows,
		},
		States: map[string]nativeCatalogState{
			"hanxiaoquan|4": {
				// Inside the catalog TTL: first open in the
				// new build must not serve this as fresh.
				UpdatedAt: time.Now(),
				Page:      2,
				HasMore:   false,
			},
		},
	}
	body, err := json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(directory, "catalogs.json"), body, 0o600,
	); err != nil {
		t.Fatal(err)
	}

	card := func(id string, index int) string {
		return fmt.Sprintf(
			`<a href="/hanxiaoquan/%s.html" title="%s" class="module-item-pic">`+
				`<img data-src="%s"></a>`+
				`<div class="module-item-text">2026-12-20</div>`,
			id, title(index), genericPoster)
	}
	var page1 strings.Builder
	for index, id := range page1IDs {
		page1.WriteString(card(id, index))
	}
	// Rendered pager of a genuinely two-page category: visible
	// 下一页/尾页 anchors (韓國動漫 itself is single-page with a
	// hidden 下一页; see TestHanxiaoquanSinglePageCategoryHasNoMore).
	page1.WriteString(
		`<a href="/hxq/4.html" class="page-number page-previous" title="首页">首页</a>` +
			`<span class="page-number page-current display">1</span>` +
			`<a href="/hxq/4-2.html" class="page-number page-next" title="下一页">下一页</a>` +
			`<a href="/hxq/4-2.html" class="page-number page-next" title="尾页">尾页</a>`)
	var page2 strings.Builder
	for index, id := range page2IDs {
		page2.WriteString(card(id, len(page1IDs)+index))
	}
	page2.WriteString(
		`<a href="/hxq/4.html" class="page-number page-previous" title="首页">首页</a>` +
			`<span class="page-number page-current display">2</span>` +
			`<a href="/hxq/4-3.html" class="page-number page-next" style="display:none;" title="下一页">下一页</a>` +
			`<a href="/hxq/4-2.html" class="page-number page-next" title="尾页">尾页</a>`)

	// Restart the engine from the poisoned disk state.
	engine, err := newNativeEngine(directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.downloads.close)
	engine.downloader.client.Transport = sourceFixtureTransport(
		func(request *http.Request) (*http.Response, error) {
			switch request.URL.Path {
			case "/hxq/4.html":
				return sourceFixtureResponse(
					request, http.StatusOK, page1.String()), nil
			case "/hxq/4-2.html":
				return sourceFixtureResponse(
					request, http.StatusOK, page2.String()), nil
			default:
				id := strings.TrimSuffix(strings.TrimPrefix(
					request.URL.Path, "/hanxiaoquan/"), ".html")
				detail := `<h1 class="page-title">動漫</h1>` +
					`<span class="video-info-itemtitle">剧情</span>` +
					`<div class="video-info-item">暂无简介</div>` +
					`<span class="video-info-itemtitle">导演</span>` +
					`<div class="video-info-item">未知</div>` +
					`<span class="video-info-itemtitle">主演</span>` +
					`<div class="video-info-item">未知</div>` +
					`<div id="playlist1"><a title="第01集" href="/play/` +
					id + `-1-1.html">1</a></div>`
				return sourceFixtureResponse(
					request, http.StatusOK, detail), nil
			}
		})
	engine.downloader.limiter = newRequestLimiter(3, 0)
	engine.downloader.cfg.Retries = 1

	distinctIDs := func(items []nativeDrama) map[string]bool {
		ids := map[string]bool{}
		for _, item := range items {
			ids[item.SourceID] = true
		}
		return ids
	}
	persistedState := func() nativeCatalogState {
		engine.mu.Lock()
		defer engine.mu.Unlock()
		return engine.catalogStates["hanxiaoquan|4"]
	}

	// The poisoned cache must not read as fresh inside its
	// TTL, or the UI returns it without ever fetching page 1.
	if cached := engine.nativeCached("hanxiaoquan|4"); cached.Fresh {
		t.Fatal("poisoned terminal cache read as fresh inside TTL")
	}
	// First open, no force refresh: the category-switch path.
	first, err := engine.nativeCatalog(context.Background(), nativeInput{
		Source: sourceHanxiaoquan, Category: "4", Page: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Page != 1 || !first.HasMore {
		t.Fatalf("healed page 1 = Page %d HasMore %v, want Page 1 HasMore true",
			first.Page, first.HasMore)
	}
	// 29 fresh page-1 works plus the one accumulated extra.
	if len(first.Items) != 30 || len(distinctIDs(first.Items)) != 30 {
		t.Fatalf("healed page 1 = %d items / %d distinct, want 30/30",
			len(first.Items), len(distinctIDs(first.Items)))
	}
	if state := persistedState(); state.Page != 1 || !state.HasMore {
		t.Fatalf("persisted state after heal = Page %d HasMore %v, want 1/true",
			state.Page, state.HasMore)
	}

	second, err := engine.nativeCatalog(context.Background(), nativeInput{
		Source: sourceHanxiaoquan, Category: "4", Page: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Page != 2 || second.HasMore {
		t.Fatalf("page 2 = Page %d HasMore %v, want Page 2 HasMore false",
			second.Page, second.HasMore)
	}
	// Load-more returns the four new works; the merged catalog
	// (what the UI accumulates and the cache persists) holds
	// all 34 distinct works (29 page-1 + 1 extra + 4 page-2).
	newIDs := distinctIDs(second.Items)
	if len(second.Items) != 4 || len(newIDs) != 4 {
		t.Fatalf("page 2 = %d items / %d distinct, want 4 new distinct",
			len(second.Items), len(newIDs))
	}
	for _, id := range page2IDs {
		if !newIDs[id] {
			t.Fatalf("page-2 work %s missing from load-more result", id)
		}
	}
	for _, id := range page1IDs {
		if newIDs[id] {
			t.Fatalf("page-1 work %s re-listed as new on page 2", id)
		}
	}
	cached := engine.nativeCached("hanxiaoquan|4")
	merged := distinctIDs(cached.Items)
	if len(cached.Items) != 34 || len(merged) != 34 ||
		cached.Page != 2 || cached.HasMore || !cached.Fresh {
		t.Fatalf("merged catalog = %d items / %d distinct Page %d HasMore %v Fresh %v, want 34/34 Page 2 HasMore false Fresh true",
			len(cached.Items), len(merged), cached.Page, cached.HasMore,
			cached.Fresh)
	}
	for _, id := range page2IDs {
		if !merged[id] {
			t.Fatalf("page-2 work %s missing from merged catalog", id)
		}
	}
	if state := persistedState(); state.Page != 2 || state.HasMore ||
		!state.PagerVerified {
		t.Fatalf("persisted state after page 2 = Page %d HasMore %v verified %v, want 2/false/true",
			state.Page, state.HasMore, state.PagerVerified)
	}
	// A later page-1 refresh inherits the verified terminal
	// state: no load-more button resurrects with nothing new
	// behind it, and no works are lost.
	again, err := engine.nativeCatalog(context.Background(), nativeInput{
		Source: sourceHanxiaoquan, Category: "4", Page: 1, Force: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Page != 2 || again.HasMore ||
		len(distinctIDs(again.Items)) != 34 {
		t.Fatalf("verified refresh = Page %d HasMore %v %d distinct, want 2/false/34",
			again.Page, again.HasMore, len(distinctIDs(again.Items)))
	}
}

// A terminal pager a current build proved (PagerVerified)
// is inherited on page-1 refresh even though the fresh pager
// reports HasMore=true: the exhausted catalog must not
// resurrect a load-more button with nothing new behind it.
// An unverified deep terminal pager whose beyond-page-1 rows
// account for its depth is likewise inherited, while one
// whose rows cannot account for its depth (collapsed pages
// never landed) heals back to page 1.
func TestSaveCatalogCacheExhaustedCatalogNotHealed(t *testing.T) {
	row := func(id string) nativeDrama {
		return nativeDrama{ID: "hanxiaoquan:" + id, Source: "hanxiaoquan",
			SourceID: id, Title: "作品" + id, Category: "動漫"}
	}
	tests := []struct {
		name     string
		stored   []nativeDrama
		state    nativeCatalogState
		wantPage int
		wantMore bool
	}{
		{name: "verified terminal page 2 with extras inherited",
			stored: []nativeDrama{row("1"), row("2"), row("3")},
			state: nativeCatalogState{Page: 2, HasMore: false,
				PagerVerified: true},
			wantPage: 2, wantMore: false},
		{name: "unverified deep terminal with accounting rows inherited",
			stored:   []nativeDrama{row("1"), row("2"), row("3"), row("4")},
			state:    nativeCatalogState{Page: 3, HasMore: false},
			wantPage: 3, wantMore: false},
		{name: "unverified deep terminal without accounting rows heals",
			stored:   []nativeDrama{row("1"), row("2"), row("3")},
			state:    nativeCatalogState{Page: 5, HasMore: false},
			wantPage: 1, wantMore: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.state.UpdatedAt = time.Now().Add(-time.Hour)
			engine := &nativeEngine{
				directory: t.TempDir(),
				catalogs: map[string][]nativeDrama{
					"hanxiaoquan|4": test.stored,
				},
				catalogStates: map[string]nativeCatalogState{
					"hanxiaoquan|4": test.state,
				},
			}
			result := nativeCatalogResult{
				Items: []nativeDrama{row("1"), row("2")},
				Page:  1, HasMore: true,
			}
			if err := engine.saveCatalogCache(
				"hanxiaoquan|4", &result); err != nil {
				t.Fatal(err)
			}
			if result.Page != test.wantPage ||
				result.HasMore != test.wantMore {
				t.Fatalf("page-1 save = Page %d HasMore %v, want %d/%v",
					result.Page, result.HasMore,
					test.wantPage, test.wantMore)
			}
		})
	}
}

// Chen iOS +1689: pressing 載入更多 against 韓國動漫's hidden
// 下一页 anchor persisted a deep HasMore=true loop state.
// 韓小圈's rendered pager is authoritative, so a fresh page 1
// reporting no next page (single-page category) must end
// pagination instead of inheriting the loop state and
// resurrecting the button forever.
func TestSaveCatalogCacheHanxiaoquanFreshTerminalEndsLoopState(t *testing.T) {
	row := func(id string) nativeDrama {
		return nativeDrama{ID: "hanxiaoquan:" + id, Source: "hanxiaoquan",
			SourceID: id, Title: "作品" + id, Category: "動漫"}
	}
	engine := &nativeEngine{
		directory: t.TempDir(),
		catalogs: map[string][]nativeDrama{
			"hanxiaoquan|4": {row("1"), row("2"), row("3")},
		},
		catalogStates: map[string]nativeCatalogState{
			"hanxiaoquan|4": {Page: 4, HasMore: true,
				UpdatedAt: time.Now().Add(-time.Hour)},
		},
	}
	result := nativeCatalogResult{
		Items: []nativeDrama{row("1"), row("2")},
		Page:  1, HasMore: false,
	}
	if err := engine.saveCatalogCache("hanxiaoquan|4", &result); err != nil {
		t.Fatal(err)
	}
	if result.HasMore {
		t.Fatal("fresh single-page pager inherited HasMore=true loop state")
	}
	state := engine.catalogStates["hanxiaoquan|4"]
	if state.HasMore || !state.PagerVerified {
		t.Fatalf("persisted state = HasMore %v verified %v, want false/true",
			state.HasMore, state.PagerVerified)
	}
}

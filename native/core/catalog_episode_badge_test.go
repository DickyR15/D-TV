package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveCatalogEpisodeBadge(t *testing.T) {
	cases := []struct {
		name                            string
		source, category, remark, badge string
		episodes                        int
		wantEpisodes                    int
		wantBadge                       string
	}{
		{"kkys remark total", sourceKKYS, "連續劇", "全24集", "", 0, 24, ""},
		{"xykk remark latest", sourceXYKK, "電視劇", "更新至第06集", "", 0, 6, ""},
		{"maple bare latest", sourceMaple, "電視劇", "第36集", "", 0, 36, ""},
		{"huangguo-video bare label not total", sourceHuangguoVideo, "series", "第36集", "", 0, 0, ""},
		{"date remark not count", sourceGimyAI, "綜藝", "更新至20261115期", "", 0, 0, ""},
		{"feature film remark", sourceKKYS, "電影", "正片", "", 0, 1, ""},
		{"movie category", sourceDuoduo, "電影", "HD中字", "", 0, 1, ""},
		{"jinguo VIP badge dropped", sourceJinguo, "短劇", "全80集", "VIP", 80, 80, ""},
		{"yeguo status suffix kept", sourceYeguo, "短劇", "", "完結", 60, 60, "共60集 · 完結"},
		{"fourkvm 4k suffix kept", sourceFourKVM, "電視劇", "", "4k", 206, 206, "共206集 · 4k"},
		{"gimyai status count kept", sourceGimyAI, "電視劇", "", "更新至25集", 25, 25, "更新至25集"},
		{"dsd duration dropped with count", sourceDSD, "影片", "", "02:06:38", 1, 1, ""},
		{"unknown status badge", sourceMaple, "電視劇", "已完結", "", 0, 0, "已完結"},
		{"unknown stays unknown", sourceHanxiaoquan, "電視劇", "2026-12-01", "", 0, 0, ""},
		{"kkys count leads status trails", sourceKKYS, "連續劇", "第47集已完结", "", 0, 47, ""},
		{"old cache badge count heals", sourceMaple, "電視劇", "", "更新至25集", 0, 25, "更新至25集"},
		{"old cache badge total heals", sourceXYKK, "電視劇", "", "35集全", 0, 35, "35集全"},
		{"hot movie category one work", sourceIkanBot, "熱門電影", "", "", 0, 1, ""},
		{"duoduo finished remark unknown", sourceDuoduo, "剧集", "已完结", "", 0, 0, "已完结"},
		{"variety date remark unknown", sourceMaple, "綜藝", "更新至20261226期", "", 0, 0, ""},
		{"adult untouched", sourceGetAV, "", "12:34", "12:34", 1, 1, "12:34"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotEpisodes, gotBadge := resolveCatalogEpisodeBadge(
				tc.source, tc.category, tc.remark, tc.badge, tc.episodes)
			if gotEpisodes != tc.wantEpisodes || gotBadge != tc.wantBadge {
				t.Fatalf("got (%d,%q) want (%d,%q)",
					gotEpisodes, gotBadge, tc.wantEpisodes, tc.wantBadge)
			}
		})
	}
}

func TestEnrichCatalogEpisodeCounts(t *testing.T) {
	items := []Drama{
		{SourceID: "a"},
		{SourceID: "b", TotalEpisode: 3},
		{SourceID: "c"},
	}
	enrichCatalogEpisodeCounts(context.Background(), "testbadge", items,
		func(_ context.Context, sourceID string) (int, error) {
			if sourceID == "c" {
				return 0, errors.New("detail unavailable")
			}
			return 12, nil
		})
	if nunuyyDramaEpisodeCount(items[0]) != 12 {
		t.Fatalf("a not enriched: %+v", items[0])
	}
	if nunuyyDramaEpisodeCount(items[1]) != 3 {
		t.Fatalf("b overwritten: %+v", items[1])
	}
	if nunuyyDramaEpisodeCount(items[2]) != 0 {
		t.Fatalf("c fabricated: %+v", items[2])
	}
}

// Cards that already prove their count （正片/電影/remark count)
// must never spend a detail fetch: the budget belongs to the
// unknowns, and a version-labelled detail list must not
// overwrite a proven 1.
func TestEnrichSkipsKnownCounts(t *testing.T) {
	items := []Drama{
		{Source: sourceKKYS, SourceID: "movie-remark", CategoryName: "連續劇", Remark: "正片"},
		{Source: sourceKKYS, SourceID: "movie-category", CategoryName: "電影", Remark: "已完结"},
		{Source: sourceKKYS, SourceID: "remark-count", CategoryName: "連續劇", Remark: "全24集"},
		{Source: sourceKKYS, SourceID: "unknown", CategoryName: "連續劇", Remark: "已完结"},
		{Source: sourceKKYS, SourceID: "unknown-fails", CategoryName: "連續劇", Remark: "更新至HD"},
	}
	var calls atomic.Int32
	enrichCatalogEpisodeCounts(context.Background(), sourceKKYS, items,
		func(_ context.Context, sourceID string) (int, error) {
			calls.Add(1)
			if sourceID == "unknown-fails" {
				return 0, errors.New("detail unavailable")
			}
			return 18, nil
		})
	if calls.Load() != 2 {
		t.Fatalf("detail calls = %d, want 2 (unknowns only)", calls.Load())
	}
	if nunuyyDramaEpisodeCount(items[3]) != 18 {
		t.Fatalf("unknown not enriched: %+v", items[3])
	}
	if nunuyyDramaEpisodeCount(items[4]) != 0 {
		t.Fatalf("failed detail fabricated a count: %+v", items[4])
	}
	for _, item := range items[:3] {
		if nunuyyDramaEpisodeCount(item) != 0 {
			t.Fatalf("known card overwritten by backfill: %+v", item)
		}
	}
}

func TestDetailChapterEpisodeCountVersions(t *testing.T) {
	versions := []Chapter{{Title: "hd"}, {Title: "other"}}
	if got := detailChapterEpisodeCount(Drama{TotalEpisode: 2}, versions); got != 1 {
		t.Fatalf("hd/other versions = %d, want 1", got)
	}
	quality := []Chapter{{Title: "HD"}, {Title: "1080P"}, {Title: "國語版"}}
	if got := detailChapterEpisodeCount(Drama{}, quality); got != 1 {
		t.Fatalf("quality/version labels = %d, want 1", got)
	}
	languages := []Chapter{{Title: "國語"}, {Title: "粵語"}}
	if got := detailChapterEpisodeCount(Drama{}, languages); got != 2 {
		t.Fatalf("language episodes = %d, want 2", got)
	}
	series := []Chapter{{Title: "1"}, {Title: "2"}, {Title: "3"}}
	if got := detailChapterEpisodeCount(Drama{TotalEpisode: 30}, series); got != 30 {
		t.Fatalf("stated total = %d, want 30", got)
	}
	if got := detailChapterEpisodeCount(Drama{}, series); got != 3 {
		t.Fatalf("chapter count = %d, want 3", got)
	}
}

// A count proven by an opened detail (or an earlier backfill
// round) heals frozen catalog rows without a refetch.
func TestApplyCatalogCountCacheHealsRows(t *testing.T) {
	rememberCatalogEpisodeCount(sourceHanxiaoquan, "heal-1", 16)
	items := []nativeDrama{
		{Source: sourceHanxiaoquan, SourceID: "heal-1", Category: "韓劇"},
		{Source: sourceMaple, SourceID: "heal-2", Category: "電視劇", Badge: "更新至25集"},
		{Source: sourceDuoduo, SourceID: "heal-3", Category: "剧集", Badge: "已完结"},
	}
	applyCatalogCountCache(items)
	if items[0].Episodes != 16 || !items[0].EpisodesVerified {
		t.Fatalf("proven count did not heal row: %+v", items[0])
	}
	if items[1].Episodes != 25 {
		t.Fatalf("badge count did not heal row: %+v", items[1])
	}
	if items[2].Episodes != 0 {
		t.Fatalf("unknown row fabricated: %+v", items[2])
	}
	migrated := migrateNativeDrama(nativeDrama{
		ID:     providerDramaID(sourceHanxiaoquan, "heal-1"),
		Source: sourceHanxiaoquan, SourceID: "heal-1", Category: "韓劇",
	})
	if migrated.Episodes != 16 {
		t.Fatalf("migrated row did not heal: %+v", migrated)
	}
}

// Backfill detail documents get per-document limiter gates: two
// same-source count fetches proceed together instead of
// serializing behind the per-source gate (global cap intact).
func TestCatalogCountFetchGateParallel(t *testing.T) {
	limiter := newRequestLimiter(3, 0)
	ctx := context.WithValue(context.Background(), catalogCountFetchKey{}, true)
	first := httptest.NewRequest(http.MethodGet,
		"https://www.jennyhow.com/hanxiaoquan/1.html", nil).WithContext(ctx)
	releaseFirst, err := limiter.acquire(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFirst()
	second := httptest.NewRequest(http.MethodGet,
		"https://www.jennyhow.com/hanxiaoquan/2.html", nil).WithContext(ctx)
	acquired := make(chan func(), 1)
	go func() {
		release, err := limiter.acquire(ctx, second)
		if err == nil {
			acquired <- release
		}
	}()
	select {
	case release := <-acquired:
		release()
	case <-time.After(2 * time.Second):
		t.Fatal("second count fetch serialized behind the first")
	}
}

// 韓小圈 cards state only an update date; the catalog read
// itself must backfill the count from detail.
func TestHanxiaoquanCatalogBackfillsEpisodeCount(t *testing.T) {
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/hxq/1.html":
			return sourceFixtureResponse(request, http.StatusOK,
				`<a href="/hanxiaoquan/987001.html" title="測試韓劇" class="module-item-pic"><img data-src="/p.jpg"></a>`+
					`<div class="module-item-text">2026-12-26</div>`), nil
		case "/hanxiaoquan/987001.html":
			return sourceFixtureResponse(request, http.StatusOK,
				`<h1 class="page-title">測試韓劇</h1><div id="playlist1">`+
					`<a title="第01集" href="/play/987001-1-1.html">1</a>`+
					`<a title="第02集" href="/play/987001-1-2.html">2</a>`+
					`<a title="第03集" href="/play/987001-1-3.html">3</a></div>`), nil
		default:
			t.Fatalf("unexpected Hanxiaoquan endpoint: %s", request.URL.String())
			return nil, nil
		}
	})
	items, _, err := d.fetchHanxiaoquanCatalogPage(context.Background(), 1, "1", "")
	if err != nil || len(items) != 1 {
		t.Fatalf("catalog = %+v err=%v", items, err)
	}
	if nunuyyDramaEpisodeCount(items[0]) != 3 {
		t.Fatalf("card count not backfilled: %+v", items[0])
	}
}

// 多多 已完結 rows carry no vod_total and only private-decoder
// lines on the detail row; the aggregate lines prove the count.
func TestDuoduoCatalogBackfillsEpisodeCount(t *testing.T) {
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api.php/web/index/home":
			return sourceFixtureResponse(request, http.StatusOK,
				`{"code":200,"data":{"categories":[]}}`), nil
		case "/api.php/web/filter/vod":
			return sourceFixtureResponse(request, http.StatusOK,
				`{"code":200,"data":[{"vod_id":987002,"vod_name":"測試劇集","type_name":"剧集","vod_remarks":"已完结"}]}`), nil
		case "/api.php/web/vod/get_detail":
			return sourceFixtureResponse(request, http.StatusOK,
				`{"code":200,"data":[{"vod_id":987002,"vod_name":"測試劇集","type_name":"剧集","vod_remarks":"已完结","vod_play_from":"qsvip","vod_play_url":"第1集$https://player.example.test/1"}],"vodplayer":[{"from":"qsvip","decode_status":1,"show":"私有","sort":1}]}`), nil
		case "/api.php/web/internal/search_aggregate":
			return sourceFixtureResponse(request, http.StatusOK,
				`{"code":200,"data":[{"site_key":"direct","site_name":"直連","decode_status":0,"sort":1,"vod_play_url":"第1集$https://media.example.test/1.m3u8#第2集$https://media.example.test/2.m3u8"}]}`), nil
		default:
			t.Fatalf("unexpected Duoduo endpoint: %s", request.URL.String())
			return nil, nil
		}
	})
	items, _, err := d.fetchDuoduoCatalogFiltered(context.Background(), 1, "2", "", nil, "hits")
	if err != nil || len(items) != 1 {
		t.Fatalf("catalog = %+v err=%v", items, err)
	}
	if nunuyyDramaEpisodeCount(items[0]) != 2 {
		t.Fatalf("card count not backfilled: %+v", items[0])
	}
}

// ppnix TV cards carry an empty note; 電影 cards are proven 1
// and must not be fetched.
func TestPPNixCatalogBackfillsEpisodeCount(t *testing.T) {
	var detailCalls atomic.Int32
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/tw/":
			return sourceFixtureResponse(request, http.StatusOK,
				`<a href="/tw/movie/987003.html" title="測試電影"><img src="/a.jpg" alt="測試電影"></a>`+
					`<a href="/tw/tv/987004.html" title="測試劇集"><img src="/b.jpg" alt="測試劇集"></a>`), nil
		case "/tw/tv/987004.html":
			detailCalls.Add(1)
			return sourceFixtureResponse(request, http.StatusOK,
				`<meta property="og:title" content="測試劇集">`+
					`<script>classid=2;classurl='/tv/';infoid=987004;sub='|tw|';m3u8=['1','2']</script>`), nil
		default:
			t.Fatalf("unexpected ppnix endpoint: %s", request.URL.String())
			return nil, nil
		}
	})
	items, _, err := d.fetchGeneralNewCatalog(context.Background(), sourcePPNix, 1, "", "")
	if err != nil || len(items) != 2 {
		t.Fatalf("catalog = %+v err=%v", items, err)
	}
	if detailCalls.Load() != 1 {
		t.Fatalf("detail calls = %d, want 1 (TV only)", detailCalls.Load())
	}
	if nunuyyDramaEpisodeCount(items[1]) != 2 {
		t.Fatalf("TV card count not backfilled: %+v", items[1])
	}
}

func TestNativeNormalizeRemarkBadge(t *testing.T) {
	drama := nativeNormalize(Drama{
		ID: providerDramaID(sourceKKYS, "1"), Source: sourceKKYS,
		SourceID: "1", Title: "範例", Remark: "更新至12集",
		CategoryName: "連續劇",
	})
	if drama.Episodes != 12 || drama.Badge != "" {
		t.Fatalf("got episodes=%d badge=%q", drama.Episodes, drama.Badge)
	}
}

// Chen device 51960192617: 愛看切分類被 enrich 的 8s budget
// 擋滿。The catalog read must return after the short foreground
// budget with the listing, while the slow detail finishes in
// the background into the count cache (and the persist hook),
// so the next read heals the card without another fetch.
func TestEnrichForegroundBudgetBackgroundTail(t *testing.T) {
	previousBudget := catalogCountForegroundBudget
	catalogCountForegroundBudget = 50 * time.Millisecond
	defer func() { catalogCountForegroundBudget = previousBudget }()
	catalogCountCache.Delete(catalogCountKey(sourceIkanBot, "slow-51960192617"))
	catalogCountNegative.Delete(catalogCountKey(sourceIkanBot, "slow-51960192617"))
	persisted := make(chan string, 1)
	setCatalogCountPersistHook(func(source string) { persisted <- source })
	defer setCatalogCountPersistHook(nil)

	var calls atomic.Int32
	detail := func(_ context.Context, sourceID string) (int, error) {
		calls.Add(1)
		time.Sleep(300 * time.Millisecond)
		return 24, nil
	}
	items := []Drama{{Source: sourceIkanBot, SourceID: "slow-51960192617",
		CategoryName: "電視劇"}}
	start := time.Now()
	enrichCatalogEpisodeCounts(context.Background(), sourceIkanBot, items, detail)
	if elapsed := time.Since(start); elapsed > 250*time.Millisecond {
		t.Fatalf("catalog read blocked %v on backfill, want foreground budget", elapsed)
	}
	if nunuyyDramaEpisodeCount(items[0]) != 0 {
		t.Fatalf("slow count landed inside budget unexpectedly: %+v", items[0])
	}
	select {
	case source := <-persisted:
		if source != sourceIkanBot {
			t.Fatalf("persist hook source = %q", source)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("background tail never persisted proven counts")
	}
	if count := cachedCatalogEpisodeCount(sourceIkanBot, "slow-51960192617"); count != 24 {
		t.Fatalf("background count not cached: %d", count)
	}
	// Switch away and back: the fresh catalog applies the proven
	// count instantly, with no second detail fetch.
	fresh := []Drama{{Source: sourceIkanBot, SourceID: "slow-51960192617",
		CategoryName: "電視劇"}}
	enrichCatalogEpisodeCounts(context.Background(), sourceIkanBot, fresh, detail)
	if nunuyyDramaEpisodeCount(fresh[0]) != 24 {
		t.Fatalf("proven count not applied on re-read: %+v", fresh[0])
	}
	if calls.Load() != 1 {
		t.Fatalf("detail calls = %d, want 1", calls.Load())
	}
}

// A failing detail is attempted once, then negative-cached:
// not-fresh re-reads must not refetch it every switch, and the
// count stays unknown rather than fabricated.
func TestEnrichNegativeCacheSkipsRefetch(t *testing.T) {
	catalogCountCache.Delete(catalogCountKey(sourcePPNix, "tv/fail-51960192617"))
	catalogCountNegative.Delete(catalogCountKey(sourcePPNix, "tv/fail-51960192617"))
	var calls atomic.Int32
	detail := func(_ context.Context, sourceID string) (int, error) {
		calls.Add(1)
		return 0, errors.New("detail unavailable")
	}
	for round := 0; round < 2; round++ {
		items := []Drama{{Source: sourcePPNix, SourceID: "tv/fail-51960192617",
			CategoryName: "電視劇"}}
		enrichCatalogEpisodeCounts(context.Background(), sourcePPNix, items, detail)
		if nunuyyDramaEpisodeCount(items[0]) != 0 {
			t.Fatalf("failed detail fabricated a count: %+v", items[0])
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("detail calls = %d, want 1 (negative cache)", calls.Load())
	}
	// A detail the user opens still proves the count at once
	// and clears the negative entry.
	rememberCatalogEpisodeCount(sourcePPNix, "tv/fail-51960192617", 8)
	if catalogCountAttemptFailed(sourcePPNix, "tv/fail-51960192617") {
		t.Fatal("proven count left a negative entry behind")
	}
}

// Chen ppnix device 51960192617: 集數進詳情才顯示、切源回來又
// 消失. A catalog saved with unknown counts is partial and
// must not be fresh (session/cache reuse froze episodes=0);
// once a count is proven, the cached read heals the card and
// is fresh again, and the persist hook writes it into the
// stored rows.
func TestSaveCatalogCacheIncompleteCountsNotFresh(t *testing.T) {
	catalogCountCache.Delete(catalogCountKey(sourcePPNix, "tv/51960192617"))
	engine := &nativeEngine{
		directory:     t.TempDir(),
		catalogs:      map[string][]nativeDrama{},
		catalogStates: map[string]nativeCatalogState{},
	}
	result := nativeCatalogResult{Page: 1, Items: []nativeDrama{{
		ID:     providerDramaID(sourcePPNix, "tv/51960192617"),
		Source: sourcePPNix, SourceID: "tv/51960192617",
		Title: "測試劇集", Category: "電視劇",
	}}}
	if err := engine.saveCatalogCache(sourcePPNix, &result); err != nil {
		t.Fatal(err)
	}
	if result.Fresh {
		t.Fatal("partial catalog (unknown count) saved as fresh")
	}
	if !engine.catalogStates[sourcePPNix].CountsIncomplete {
		t.Fatal("partial catalog state not marked counts-incomplete")
	}
	if cached := engine.nativeCached(sourcePPNix); cached.Fresh ||
		len(cached.Items) != 1 || cached.Items[0].Episodes != 0 {
		t.Fatalf("cached partial catalog = %+v", cached)
	}
	// The user opens the detail: the proven count heals the
	// cached card on switch-back and the catalog is fresh.
	rememberCatalogEpisodeCount(sourcePPNix, "tv/51960192617", 30)
	cached := engine.nativeCached(sourcePPNix)
	if len(cached.Items) != 1 || cached.Items[0].Episodes != 30 {
		t.Fatalf("proven count did not heal cached card: %+v", cached.Items)
	}
	if !cached.Fresh {
		t.Fatal("fully proven catalog should be fresh again")
	}
	// Background-tail persistence writes the count into the
	// stored rows and clears the partial flag.
	engine.persistProvenCatalogCounts(sourcePPNix)
	if got := engine.catalogs[sourcePPNix][0].Episodes; got != 30 {
		t.Fatalf("stored row episodes = %d, want 30", got)
	}
	if engine.catalogStates[sourcePPNix].CountsIncomplete {
		t.Fatal("counts-incomplete flag not cleared after persist")
	}
	// A non-backfill source keeps its TTL freshness even with
	// an unknown count (no backfill is coming for it).
	other := nativeCatalogResult{Page: 1, Items: []nativeDrama{{
		ID:     providerDramaID(sourceGimyAI, "51960192617"),
		Source: sourceGimyAI, SourceID: "51960192617",
		Title: "測試劇集", Category: "電視劇",
	}}}
	if err := engine.saveCatalogCache(sourceGimyAI, &other); err != nil {
		t.Fatal(err)
	}
	if !other.Fresh {
		t.Fatal("non-backfill catalog lost freshness over unknown count")
	}
}

// Native-catalog chain (Chen ppnix device 51969048544): catalog
// card with unknown count -> opened detail proves N ->
// saveDetailMetadata writes N into the stored catalog rows ->
// returning to the catalog and a later page-1 refresh whose
// fresh row again states no count must both keep N (the merge
// must never resurrect episodes=0 over a proven count). The
// single-source ppnix grid is the WebView catalog, healed
// Dart-side; this locks the native/全部站源 half of the chain.
func TestPPNixDetailProvenCountSurvivesCatalogRefresh(t *testing.T) {
	catalogCountCache.Delete(catalogCountKey(sourcePPNix, "tv/51969048544"))
	catalogCountNegative.Delete(catalogCountKey(sourcePPNix, "tv/51969048544"))
	engine := &nativeEngine{
		directory:     t.TempDir(),
		catalogs:      map[string][]nativeDrama{},
		catalogStates: map[string]nativeCatalogState{},
	}
	card := nativeDrama{
		ID:     providerDramaID(sourcePPNix, "tv/51969048544"),
		Source: sourcePPNix, SourceID: "tv/51969048544",
		Title: "測試劇集", Category: "電視劇",
	}
	first := nativeCatalogResult{Page: 1, Items: []nativeDrama{card}}
	if err := engine.saveCatalogCache(sourcePPNix, &first); err != nil {
		t.Fatal(err)
	}
	if got := engine.nativeCached(sourcePPNix).Items[0].Episodes; got != 0 {
		t.Fatalf("unknown catalog count = %d, want 0", got)
	}
	// The opened detail proves 30 episodes under the same
	// native identity (tv/<id>).
	detail := card
	detail.Episodes = 30
	detail.EpisodesVerified = true
	rememberDetailEpisodeCount(sourcePPNix, "tv/51969048544",
		Drama{TotalEpisode: 30}, make([]Chapter, 30))
	if err := engine.saveDetailMetadata(detail); err != nil {
		t.Fatal(err)
	}
	if got := engine.nativeCached(sourcePPNix).Items[0].Episodes; got != 30 {
		t.Fatalf("return-to-catalog episodes = %d, want 30", got)
	}
	// Switch away and back with a page-1 refresh whose fresh
	// site row again states no count: the proven count stays.
	refresh := nativeCatalogResult{Page: 1, Items: []nativeDrama{card}}
	if err := engine.saveCatalogCache(sourcePPNix, &refresh); err != nil {
		t.Fatal(err)
	}
	if got := refresh.Items[0].Episodes; got != 30 {
		t.Fatalf("refreshed catalog episodes = %d, want 30", got)
	}
	if got := engine.nativeCached(sourcePPNix).Items[0].Episodes; got != 30 {
		t.Fatalf("cached catalog episodes after refresh = %d, want 30", got)
	}
}

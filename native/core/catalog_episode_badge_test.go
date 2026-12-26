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

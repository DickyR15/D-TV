package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Restricted short-drama audit fixtures (2026-12-24): 野果 /
// 黃果 AI / 黃果影片 / 劇果 / 黃豆.

func TestYeguoCoinBadgeAndActors(t *testing.T) {
	drama, err := yeguoDramaFromMap(map[string]any{
		"video_id": "42", "title": "合成野果", "episode_count": 12,
		"content_access_type": "coin", "cover_badge": "completed",
		"actor_list": []any{
			map[string]any{"name": "演員甲"},
			"演員乙",
			"12345",
			map[string]any{"unknown": "x"},
		},
	}, "https://example.test")
	if err != nil {
		t.Fatal(err)
	}
	if drama.VIP == nil || !*drama.VIP {
		t.Fatalf("coin access must carry the paid VIP marker: %#v", drama.VIP)
	}
	if drama.Badge != "完結" || drama.ReleaseStatus != "finished" {
		t.Fatalf("completed cover_badge = %q/%q", drama.Badge, drama.ReleaseStatus)
	}
	found := false
	for _, tag := range drama.Tags {
		if tag == "主演：演員甲/演員乙" {
			found = true
		}
	}
	if !found {
		t.Fatalf("actor_list cast tag missing: %v", drama.Tags)
	}
	fresh, err := yeguoDramaFromMap(map[string]any{
		"video_id": "43", "title": "新劇", "cover_badge": "new",
		"content_access_type": "free",
	}, "https://example.test")
	if err != nil || fresh.Badge != "新劇" || fresh.VIP != nil && *fresh.VIP {
		t.Fatalf("new badge/free access = %#v err=%v", fresh, err)
	}
}

func yeguoFixtureDownloader(t *testing.T, handler http.HandlerFunc) *Downloader {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	d := &Downloader{client: server.Client(), limiter: newRequestLimiter(3, 0), providerHosts: map[string]string{}}
	d.yeguoOnce.Do(func() {})
	d.yeguo = &yeguoAPIClient{
		downloader: d,
		site:       yeguoBaseURL,
		access:     &yeguoAccess{base: server.URL, site: yeguoBaseURL, identifier: "fixture", loadedAt: time.Now()},
	}
	return d
}

func TestYeguoFilterGroupsSkipInvalidOptions(t *testing.T) {
	d := yeguoFixtureDownloader(t, func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(response, `{"status":"1","data":{"video_filter":{
			"theme":{"list":[
				{"value":"0","name":"全部"},
				{"value":"1","name":"都市"},
				{"value":"bad","name":"壞值"},
				{"value":"1","name":"重複"},
				{"value":"2","name":""},
				{"value":"3","name":"甜寵"}
			]},
			"time":{"list":[{"value":"5","name":"現代"}]}
		}}}`)
	})
	groups, err := d.fetchYeguoFilterGroups(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].ID != "theme" || len(groups[0].Options) != 3 {
		t.Fatalf("invalid options must skip, not kill the panel: %#v", groups)
	}
	if groups[1].Name != "時間" {
		t.Fatalf("time fallback group name = %q, want 時間", groups[1].Name)
	}
}

func TestYeguoCatalogComboParamsAndDetailEpisodes(t *testing.T) {
	var exploreForm, detailForm string
	d := yeguoFixtureDownloader(t, func(response http.ResponseWriter, request *http.Request) {
		_ = request.ParseForm()
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/api/theater/exploreList":
			exploreForm = request.PostForm.Encode()
			_, _ = io.WriteString(response, `{"status":"1","data":{"list":[
				{"video_id":"42","title":"合成野果","episode_count":2,"content_access_type":"coin"}
			],"page":1,"limit":20,"total":1}}`)
		case "/api/playlet/detail":
			detailForm = request.PostForm.Encode()
			_, _ = io.WriteString(response, `{"status":"1","data":{
				"video_id":"42","title":"合成野果","episode_count":2,
				"episodes":[
					{"id":"1002","sort":2,"title":"第二集"},
					{"id":"1001","sort":1,"title":"第一集"},
					{"id":"1003","sort":3,"is_adv":1,"title":"廣告"}
				]}}`)
		default:
			response.WriteHeader(http.StatusNotFound)
		}
	})
	items, more, err := d.fetchYeguoCatalogPageFiltered(context.Background(), 1, "", "",
		map[string]string{"theme": "1", "time": "5", "bogus": "9"})
	if err != nil || len(items) != 1 || more {
		t.Fatal("catalog combo failed", err, items, more)
	}
	if !strings.Contains(exploreForm, "theme=1") || !strings.Contains(exploreForm, "time=5") ||
		strings.Contains(exploreForm, "bogus") {
		t.Fatalf("combo params not sent as selected: %s", exploreForm)
	}
	drama, chapters, err := d.fetchYeguoDetail(context.Background(), "42")
	if err != nil || drama.SourceID != "42" || len(chapters) != 2 {
		t.Fatal("detail episodes failed", err, drama, chapters)
	}
	if chapters[0].Title != "第一集" || chapters[1].Title != "第二集" {
		t.Fatalf("episodes not sorted/ad-filtered: %#v", chapters)
	}
	if !strings.Contains(detailForm, "video_id=42") {
		t.Fatalf("detail params: %s", detailForm)
	}
}

func TestHuangguoAIMapCreatedAtHotOriginal(t *testing.T) {
	drama, ok := dramaFromAIMap(map[string]any{
		"id": 12, "title": "合成黃果", "episode_count": 21,
		"created_at": "2026-08-07 19:16:47", "hot": 69520179,
		"is_original": 1, "tags": []any{"都市"},
	}, "https://huangguoai.com/", "AI 短剧")
	if !ok {
		t.Fatal("row rejected")
	}
	if drama.OnlineDate != "2026-08-07" || drama.Heat != "69520179" {
		t.Fatalf("created_at/hot mapping = %q/%q", drama.OnlineDate, drama.Heat)
	}
	if len(drama.Tags) == 0 || drama.Tags[0] != "黃果原創" {
		t.Fatalf("original tag missing: %v", drama.Tags)
	}
}

func TestHuangguoAICatalogSortAndOriginalParams(t *testing.T) {
	var queries []string
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		target := huangguoDirectTarget(t, request)
		queries = append(queries, target.Path+"?"+target.RawQuery)
		return sourceFixtureResponse(request, 200, huangguoEdgeReply(map[string]any{
			"items": []any{map[string]any{"id": 71, "title": "原創劇", "episode_count": 4, "is_original": 1}},
		})), nil
	})
	items, _, err := d.fetchHuangguoAICatalogPageFiltered(context.Background(), 1,
		huangguoAIOriginalCategory, map[string]string{"sort": "new"})
	if err != nil || len(items) == 0 {
		t.Fatal("original catalog failed", err, items)
	}
	if len(queries) != 2 {
		t.Fatalf("original must query both categories: %v", queries)
	}
	for _, query := range queries {
		if !strings.Contains(query, "sort=new") || !strings.Contains(query, "is_original=1") {
			t.Fatalf("sort/original params missing: %s", query)
		}
	}
	if items[0].CategoryName != "黃果原創" {
		t.Fatalf("original category name = %q", items[0].CategoryName)
	}
}

func TestHuangguoAIPreviewOnlyStreamFailsFormally(t *testing.T) {
	d := newHuangguoEdgePlaybackTestDownloader(t, map[string]any{
		"data": map[string]any{
			"streams": map[string]any{
				"main":    "",
				"preview": "https://media.example.test/123/preview/index.m3u8",
				"hevc":    "",
			},
		},
	})
	address, err := d.fetchHuangguoAIPlayURL(context.Background(), "123", 2)
	if err == nil || address != "" || !strings.Contains(err.Error(), "僅提供試看") {
		t.Fatalf("preview-only must fail formally: address=%q err=%v", address, err)
	}
	// Full hevc beats preview.
	d = newHuangguoEdgePlaybackTestDownloader(t, map[string]any{
		"data": map[string]any{
			"streams": map[string]any{
				"main":    "",
				"preview": "https://media.example.test/123/preview/index.m3u8",
				"hevc":    "https://media.example.test/123/hevc/index.m3u8",
			},
		},
	})
	address, err = d.fetchHuangguoAIPlayURL(context.Background(), "123", 2)
	if err != nil || !strings.Contains(address, "/hevc/") {
		t.Fatalf("hevc full stream must win over preview: %q %v", address, err)
	}
}

func TestHuangguoVideoCardEpisodesTagsVIP(t *testing.T) {
	body := `<article class="video-card">
		<a href="/series/abc123/" title="合成劇集"><img src="/covers/abc.jpg"></a>
		<span class="bg-black/55">更新至 12 集</span>
		<span class="vip-badge">VIP</span>
		<a href="/tag/dushi/">都市</a><span class="hg-tag">甜寵</span>
	</article>
	<article class="video-card">
		<a href="/video/xyz9/" title="單集">第3集</a>
	</article>`
	items := parseHuangguoVideoCards(body, "https://huangguo.video/videos")
	if len(items) != 2 {
		t.Fatalf("cards = %d", len(items))
	}
	if items[0].EpisodeCount != 12 || items[0].VIP == nil || !*items[0].VIP {
		t.Fatalf("card episodes/VIP = %#v", items[0])
	}
	joined := strings.Join(items[0].Tags, ",")
	if !strings.Contains(joined, "都市") || !strings.Contains(joined, "甜寵") {
		t.Fatalf("card tags = %v", items[0].Tags)
	}
	if items[1].EpisodeCount != nil && items[1].EpisodeCount != 0 && items[1].EpisodeCount != "" {
		t.Fatalf("bare 第N集 must not become a total: %#v", items[1].EpisodeCount)
	}
	episodes := parseHuangguoVideoEpisodes(
		`<article class="video-card"><a href="/video/ep1/">第1集</a></article>
		 <article class="video-card"><a href="/video/ep2/">第2集 VIP</a></article>`,
		"https://huangguo.video/series/abc123")
	if len(episodes) != 2 || episodes[0].VIP || !episodes[1].VIP {
		t.Fatalf("chapter VIP flags = %#v", episodes)
	}
}

func TestHuangguoCanonicalOGImageBinding(t *testing.T) {
	body := `<html><head>
		<link rel="canonical" href="https://huangguo.video/series/abc123">
		<meta property="og:title" content="合成劇集">
		<meta property="og:image" content="/covers/abc.jpg">
	</head><body></body></html>`
	patch, err := parseHuangguoSortDetail(body, "https://huangguo.video/series/abc123",
		Drama{ID: "huangguo-video:series/abc123", Source: sourceHuangguoVideo, SourceID: "series/abc123", Title: "短剧"})
	if err != nil || patch.Cover != "https://huangguo.video/covers/abc.jpg" || patch.Title != "合成劇集" {
		t.Fatalf("canonical og binding failed: %#v err=%v", patch, err)
	}
	// Canonical naming another work binds nothing.
	other := strings.Replace(body, "series/abc123", "series/other9", 1)
	if _, err := parseHuangguoSortDetail(other, "https://huangguo.video/series/abc123",
		Drama{ID: "huangguo-video:series/abc123", Source: sourceHuangguoVideo, SourceID: "series/abc123", Title: "短剧"}); err == nil {
		t.Fatal("foreign canonical must not bind og:image")
	}
	// 黃果 AI detail/video same-id redirect identity.
	aiBody := `<script type="application/ld+json">{"@type":"VideoObject","name":"合成AI劇","url":"https://huangguoai.com/video/905/","image":"/covers/905.jpg"}</script>`
	patch, err = parseHuangguoSortDetail(aiBody, "https://huangguoai.com/detail/905/",
		Drama{ID: "huangguoai:905", Source: sourceHuangguoAI, SourceID: "905"})
	if err != nil || patch.Cover != "https://huangguoai.com/covers/905.jpg" {
		t.Fatalf("detail/video same-id identity failed: %#v err=%v", patch, err)
	}
}

func TestHuangguoVideoFilterHarvest(t *testing.T) {
	body := `<a href="/videos?sort=hot">熱門</a>
		<a href="/videos?sort=new">最新</a>
		<a href="/videos?tag=dushi">都市</a>
		<a href="/videos?category=3">分類</a>
		<a href="/videos?page=2">下一頁</a>
		<a href="https://evil.example/videos?sort=hot">外站</a>
		<a href="/videos?sort=hot">熱門重複</a>`
	groups := parseHuangguoVideoFilterGroups(body)
	if len(groups) != 2 || groups[0].ID != "sort" || len(groups[0].Options) != 3 ||
		groups[1].ID != "tag" || len(groups[1].Options) != 2 {
		t.Fatalf("harvested groups = %#v", groups)
	}
	if !validRestrictedFilters(sourceHuangguoVideo, map[string]string{"sort": "hot", "tag": "dushi"}) ||
		validRestrictedFilters(sourceHuangguoVideo, map[string]string{"page": "2"}) ||
		validRestrictedFilters(sourceHuangguoVideo, map[string]string{"sort": "../x"}) {
		t.Fatal("huangguo-video filter validation wrong")
	}
}

func TestHuangjuCategoryOptions442Shape(t *testing.T) {
	rows := make([]any, 0, 442)
	rows = append(rows,
		map[string]any{"slug": "adult", "name": "成人", "dramaCount": 3210},
		map[string]any{"slug": "urban", "name": "都市", "dramaCount": 5000},
		map[string]any{"slug": "adult2", "name": "成人", "dramaCount": 9000}, // dup name
		map[string]any{"slug": "urban", "name": "都市二", "dramaCount": 9000}, // dup slug
		map[string]any{"slug": "empty", "name": "空分類", "dramaCount": 0},
		map[string]any{"slug": "bad slug!", "name": "壞", "dramaCount": 10},
	)
	for i := len(rows); i < 442; i++ {
		rows = append(rows, map[string]any{
			"slug": fmt.Sprintf("cat-%d", i), "name": fmt.Sprintf("分類%d", i),
			"dramaCount": 0,
		})
	}
	options := huangjuCategoryOptions(rows)
	if len(options) != 2 || options[0].ID != "urban" || options[1].ID != "adult" {
		t.Fatalf("442-shape options = %#v", options)
	}
}

func TestHuangjuDramaCoverHUrlDuration(t *testing.T) {
	drama, err := huangjuDramaFromMap(map[string]any{
		"id": 1259, "slug": "yanyu", "title": "合成劇果", "totalEpisodes": 30,
		"coverHUrl":   "https://video.huangju.net/posters/yanyu/h.jpg",
		"coverUrl":    "https://video.huangju.net/posters/yanyu/drama-1259.jpg",
		"durationSec": 3720, "publishedAt": "2026-09-08T13:15:13.408Z",
	}, "https://huangju.net", "")
	if err != nil {
		t.Fatal(err)
	}
	cover, _ := drama.Cover.(string)
	if !strings.Contains(cover, "/h.jpg") && !strings.Contains(fmt.Sprint(drama.CoverCandidates), "/h.jpg") {
		t.Fatalf("coverHUrl not a poster candidate: cover=%v candidates=%v", drama.Cover, drama.CoverCandidates)
	}
	if drama.Duration != 3720 || nativeNormalize(drama).DurationSec != 3720 {
		t.Fatalf("durationSec = %v", drama.Duration)
	}
}

func TestHuangjuCatalogCategorySortRoute(t *testing.T) {
	var query string
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/auth/guest":
			return sourceFixtureResponse(request, 200, `{"data":{"token":"fixture"}}`), nil
		case "/dramas":
			query = request.URL.RawQuery
			return sourceFixtureResponse(request, 200, `{"data":{"items":[
				{"id":1,"slug":"a","title":"合成","totalEpisodes":2}
			],"page":1,"pageSize":20,"total":1}}`), nil
		}
		return nil, errors.New("unexpected " + request.URL.Path)
	})
	d.cfg.HuangjuAPIURL = "https://api.huangju.net"
	items, _, err := d.fetchHuangjuCatalogPageFiltered(context.Background(), 1, "", "",
		map[string]string{"category": "urban", "sort": "new"})
	if err != nil || len(items) != 1 {
		t.Fatal("category+sort catalog failed", err, items)
	}
	if !strings.Contains(query, "category=urban") || !strings.Contains(query, "sort=new") {
		t.Fatalf("category+sort route params: %s", query)
	}
	if !validRestrictedFilters(sourceHuangju, map[string]string{"category": "urban", "sort": "new"}) ||
		validRestrictedFilters(sourceHuangju, map[string]string{"category": "@new"}) {
		t.Fatal("huangju filter validation wrong")
	}
}

func TestHuangjuChipsOnlyAll(t *testing.T) {
	engine := sourceFixtureEngine(t, func(request *http.Request) (*http.Response, error) {
		return nil, errors.New("categories must not be fetched for chips")
	})
	categories, err := engine.nativeCategories(context.Background(), sourceHuangju, false)
	if err != nil || len(categories) != 1 || categories[0].Name != "全部" {
		t.Fatalf("huangju chips = %#v err=%v", categories, err)
	}
}

func TestHuangdouMoneyCoinPointsPaid(t *testing.T) {
	if flag := huangdouVIPFlag(map[string]any{"pay_type": "money"}); flag == nil || !*flag {
		t.Fatal("pay_type=money must mark paid")
	}
	detail := map[string]any{"pay_type": "money", "free_episodes": "2"}
	if huangdouEpisodeVIP(detail, nil, 2) || !huangdouEpisodeVIP(detail, nil, 3) {
		t.Fatal("money free-episode boundary wrong")
	}
	if !huangdouEpisodeVIP(map[string]any{}, map[string]any{"type": "coin"}, 1) ||
		!huangdouEpisodeVIP(map[string]any{}, map[string]any{"points": 30}, 1) ||
		huangdouEpisodeVIP(map[string]any{}, map[string]any{"type": "free", "points": 30}, 1) {
		t.Fatal("episode coin/points markers wrong")
	}
}

func TestHuangdouPlayLinesVariants(t *testing.T) {
	lines := huangdouPlayLines(map[string]any{
		"lines": []any{
			"https://cdn.example.test/a/index.m3u8",
			map[string]any{"name": "備援", "url": "https://cdn.example.test/b/index.m3u8"},
			"https://cdn.example.test/a/index.m3u8",
			"https://cdn.example.test/preview.m3u8",
			"not-a-url",
		},
	}, "https://ferncider.cc")
	if len(lines) != 2 {
		t.Fatalf("play lines = %v", lines)
	}
}

func TestHuangdouCatalogVIPLeaks(t *testing.T) {
	// Live sample 2026-12-24: catalog rows have no episode
	// list. A paid corner badge on a pay_type=free row and a
	// multi-episode row with no pay_type both hid paid
	// episodes beyond episode 1 and leaked past hideVip.
	for _, item := range []map[string]any{
		{"pay_type": "free", "corner": "金币", "episode_count": "14"},
		{"pay_type": "free", "corner": "会员", "episode_count": "3"},
		{"episode_count": "15"},
		{"pay_type": "", "episode_count": "5", "corner": "新剧"},
	} {
		if flag := huangdouVIPFlag(item); flag == nil || !*flag {
			t.Fatalf("paid catalog row not flagged: %v", item)
		}
	}
	// Confirmed-free and genuinely unknown rows stay so.
	if flag := huangdouVIPFlag(map[string]any{"pay_type": "free", "corner": "新剧", "episode_count": "7"}); flag == nil || *flag {
		t.Fatal("free row must stay free")
	}
	if flag := huangdouVIPFlag(map[string]any{"episode_count": "1"}); flag != nil {
		t.Fatal("single-episode no-pay_type row stays unknown")
	}
	if flag := huangdouVIPFlag(map[string]any{"pay_type": "vip", "episode_count": "19"}); flag == nil || !*flag {
		t.Fatal("vip row must stay paid")
	}
}

package core

import (
	"context"
	"strings"
	"testing"
)

// Fixture tests for the 2026-12-20 general batch. Shapes come from
// the probe notes and the live-site evidence of 2026-12-20 (SA
// Nuxt payload, 好片嚴選 hp-card markup, 劇場TV /v/ + /p/ routes);
// live catalog/playback stays pending Chen's device verification.

func TestGeneralNewCategories(t *testing.T) {
	// Chen 2026-12-20 screenshots: main categories only as chips,
	// subcategories live in 排序與篩選.
	want := map[string][]string{
		sourcePPNix:     {"電影", "電視劇"},
		sourceSA:        {"電影", "電視劇", "綜藝", "動漫", "紀錄片", "短劇", "音樂"},
		sourceHaopian:   {"電影", "劇集", "綜藝", "動漫", "短劇", "紀錄片", "熱播榜"},
		sourceJuchangTV: {"電影", "電視劇", "綜藝", "動漫", "紀錄片"},
	}
	for source, names := range want {
		categories := generalNewCategories(source)
		if len(categories) != len(names) {
			t.Fatalf("%s categories = %v", source, categories)
		}
		for index, name := range names {
			if categories[index].Name != name {
				t.Fatalf("%s category %d = %q, want %q", source, index, categories[index].Name, name)
			}
			if !validGeneralNewCategory(source, categories[index].ID) {
				t.Fatalf("%s category id %q invalid", source, categories[index].ID)
			}
		}
		if validGeneralNewCategory(source, "福利視頻") || validGeneralNewCategory(source, "bogus") ||
			validGeneralNewCategory(source, "熱門電影") || validGeneralNewCategory(source, "首頁") {
			t.Fatalf("%s accepted a non-menu category", source)
		}
		if !nativePrimarySource(source) || !isHuangguoProviderSource(source) ||
			!genericSeriesSeasonSource(source) || !tmdbCastEligibleSource(source) {
			t.Fatalf("%s not registered as a primary general source", source)
		}
	}
	engine := &nativeEngine{}
	categories, err := engine.nativeCategories(context.Background(), sourcePPNix, false)
	if err != nil || len(categories) != 3 || categories[0].Name != "全部" {
		t.Fatalf("ppnix categories = %v err=%v", categories, err)
	}
	// Legacy stored category ids normalize to the semantic ids.
	legacy := []struct{ source, in, out string }{
		{sourceSA, "series", "tv"},
		{sourceHaopian, "1", "movie"}, {sourceHaopian, "5", "documentary"},
		{sourceHaopian, "6", "short"},
		{sourceJuchangTV, "1", "movie"}, {sourceJuchangTV, "20", "documentary"},
	}
	for _, tc := range legacy {
		if got := generalNewNormalizeCategory(tc.source, tc.in); got != tc.out {
			t.Fatalf("normalize %s %q = %q, want %q", tc.source, tc.in, got, tc.out)
		}
		if !validGeneralNewCategory(tc.source, tc.in) {
			t.Fatalf("legacy %s %q must stay valid", tc.source, tc.in)
		}
	}
}

func TestDDMFDeletedRetired(t *testing.T) {
	// 蛋蛋魔法 deleted outright 2026-12-20 (Chen): no entry,
	// provider, search aggregation or authorization; old records
	// keep retired identity with a formal notice.
	if isGeneralNewSource(sourceDDMF) || nativePrimarySource(sourceDDMF) ||
		genericSeriesSeasonSource(sourceDDMF) || tmdbCastEligibleSource(sourceDDMF) {
		t.Fatal("ddmf must not be an active source")
	}
	if !retiredCatalogSource(sourceDDMF) {
		t.Fatal("ddmf must be retired for old records")
	}
	engine := &nativeEngine{}
	if _, err := engine.nativeCategories(context.Background(), sourceDDMF, false); err == nil ||
		!strings.Contains(err.Error(), "蛋蛋魔法") {
		t.Fatalf("ddmf categories err = %v", err)
	}
	if got := canonicalProviderSource("ddmf.net"); got != sourceDDMF {
		t.Fatalf("ddmf identity lost: %q", got)
	}
}

func TestGeneralNewCanonicalAliases(t *testing.T) {
	aliases := map[string]string{
		"www.ppnix.com": sourcePPNix, "lsjys11.com": sourceSA,
		"www.haopianwang.com": sourceHaopian, "juchangtv.cc": sourceJuchangTV,
	}
	for alias, want := range aliases {
		if got := canonicalProviderSource(alias); got != want {
			t.Fatalf("canonical %q = %q, want %q", alias, got, want)
		}
		if got := providerSourceForURL("https://" + alias + "/x"); got != want {
			t.Fatalf("host %q = %q, want %q", alias, got, want)
		}
	}
	if nativePrimarySource(sourceJisu) || !retiredCatalogSource(sourceJisu) {
		t.Fatal("jisuzhuiju must stay retired")
	}
}

func TestParsePPNixCards(t *testing.T) {
	body := `<a href="/tw/movie/abc123.html" title="範例電影"><img data-src="https://img.example/a.jpg" alt="範例電影"></a>
<a href="https://www.ppnix.com/tw/tv/xyz-9.html"><img src="/covers/b.jpg" alt="範例劇集"></a>
<a href="/tw/movie/"><img alt="電影"></a>`
	items := parseGeneralNewCards(sourcePPNix, body, "")
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].ID != "ppnix:movie/abc123" || items[0].Title != "範例電影" ||
		items[0].CategoryName != "電影" || items[0].Cover != "https://img.example/a.jpg" {
		t.Fatalf("movie card = %+v", items[0])
	}
	if items[1].ID != "ppnix:tv/xyz-9" || items[1].CategoryName != "電視劇" {
		t.Fatalf("tv card = %+v", items[1])
	}
	urls := generalNewCatalogURLs(sourcePPNix, 2, "movie", "", nil)
	if !strings.Contains(urls[0], "/tw/movie/") || !strings.Contains(urls[0], "2") {
		t.Fatalf("ppnix catalog urls = %v", urls)
	}
	search := generalNewCatalogURLs(sourcePPNix, 1, "", "範例", nil)
	if len(search) < 3 || !strings.Contains(search[0], "/tw/search?q=") {
		t.Fatalf("ppnix search urls = %v", search)
	}
}

// saPayloadFixture mirrors the live __NUXT_DATA__ devalue shape:
// flat array, objects reference values by index, one ad row and
// one search-highlight title among the works.
const saPayloadFixture = `<html><body><script id="__NUXT_DATA__" type="application/json">` +
	`[["ShallowReactive",1],{"data":2,"state":3,"once":4,"_errors":5,"serverRendered":6,"path":7},` +
	`{"/search/movie-POST-{\"cat_id\":13}":8},{} ,[],{},{},"/movie/list",` +
	`{"data":9,"total":10},[11,12,13],100,` +
	`{"id":14,"name":15,"img":16,"type":17,"slug":18,"category":19,"duration":20},` +
	`{"id":21,"name":22,"img":23,"type":24,"slug":25,"category":26,"duration":27},` +
	`{"id":28,"name":29,"img":30,"type":31,"slug":32},` +
	`"aaaa1111","範例<em>電影</em>","https://img.example/sa1.jpg","video","fanli-dianying","電影","HD",` +
	`"bbbb2222","範例劇集","https://img.example/sa2.jpg","video","fanli-ju","連續劇","更新至第10集",` +
	`"cccc3333","廣告","https://img.example/ad.jpg","ad","ad-slug"]</script></body></html>`

func TestParseSAPayloadCards(t *testing.T) {
	items := parseGeneralNewCards(sourceSA, saPayloadFixture, "movie")
	if len(items) != 2 {
		t.Fatalf("SA payload items = %+v (ad row must drop)", items)
	}
	if items[0].ID != "sa:fanli-dianying-aaaa1111" || items[0].Title != "範例電影" ||
		items[0].Cover != "https://img.example/sa1.jpg" || items[0].CategoryName != "電影" {
		t.Fatalf("sa movie card = %+v", items[0])
	}
	if items[1].Title != "範例劇集" || items[1].TotalEpisode != 10 {
		t.Fatalf("sa series card = %+v", items[1])
	}
	// Evidenced SSR shapes; page widens page_size for slicing.
	catalog := generalNewCatalogURLs(sourceSA, 2, "tv", "", nil)
	if !strings.Contains(catalog[0], "/movie/list?cat_id=12") ||
		!strings.Contains(catalog[0], "page_size=96") {
		t.Fatalf("sa catalog urls = %v", catalog)
	}
	search := generalNewCatalogURLs(sourceSA, 1, "", "範例", nil)
	if !strings.Contains(search[0], "/search?keywords=") {
		t.Fatalf("sa search urls = %v", search)
	}
	filtered := generalNewCatalogURLs(sourceSA, 1, "movie", "",
		map[string]string{"tag_id": "23", "area": "中国大陆", "order": "score"})
	if !strings.Contains(filtered[0], "tag_id=23") ||
		!strings.Contains(filtered[0], "order=score") {
		t.Fatalf("sa filtered urls = %v", filtered)
	}
}

func TestSAGarbageCardNotCatalogSuccess(t *testing.T) {
	// Chen's SA screenshot: only 播放 and a slug-hash card, no
	// posters. Both are garbage and must not survive.
	body := `<a href="/movie/detail/jiajincha-fc15b595df3238d3">播放</a>
<a href="/movie/detail/jiajincha-fc15b595df3238d3"><span>jiajincha-fc15b595df3238d3</span></a>
<div class="card"><a href="/movie/detail/fanli-ju-a1b2c3d4"><span>共10集</span></a></div>`
	if items := parseGeneralNewCards(sourceSA, body, "tv"); len(items) != 0 {
		t.Fatalf("garbage SA cards survived: %+v", items)
	}
}

func TestParseHaopianCards(t *testing.T) {
	// Homepage hero: 影片詳情/豆瓣 anchors share the detail id with
	// the real hp-card (Chen: titles became 影片詳情）. The card's
	// own title must win.
	body := `<div class="hp-hero"><a href="/tw/voddetail/31866.html">影片詳情</a>
<a href="/tw/voddetail/31866.html">豆瓣 8.4</a></div>
<a class="hp-card-poster" href="/tw/voddetail/31866.html" title="好片範例劇">
<img src="https://img.example/h31866.jpg" alt="好片範例劇封面圖"></a>
<div class="hp-card-title">好片範例劇</div>`
	items := parseGeneralNewCards(sourceHaopian, body, "tv")
	if len(items) != 1 || items[0].SourceID != "31866" ||
		items[0].Title != "好片範例劇" || items[0].Cover != "https://img.example/h31866.jpg" ||
		items[0].CategoryName != "劇集" {
		t.Fatalf("haopian cards = %+v", items)
	}
	if got := generalNewDetailURLs(sourceHaopian, "31866")[0]; got !=
		"https://haopianwang.com/tw/voddetail/31866.html" {
		t.Fatalf("haopian detail urls = %v", generalNewDetailURLs(sourceHaopian, "31866"))
	}
	// Site menu ids: 短劇=5 before 紀錄片=6; rank is its own page.
	if got := generalNewCatalogURLs(sourceHaopian, 2, "short", "", nil)[0]; got !=
		"https://haopianwang.com/vodshow/5/page/2.html" {
		t.Fatalf("haopian short urls = %v", generalNewCatalogURLs(sourceHaopian, 2, "short", "", nil))
	}
	if got := generalNewCatalogURLs(sourceHaopian, 1, "rank", "", nil)[0]; got !=
		"https://haopianwang.com/tw/label/rank.html" {
		t.Fatalf("haopian rank urls = %v", generalNewCatalogURLs(sourceHaopian, 1, "rank", "", nil))
	}
	filtered := generalNewCatalogURLs(sourceHaopian, 1, "movie", "",
		map[string]string{"type": "7", "area": "大陆", "year": "2026", "by": "time"})
	if !strings.Contains(filtered[0], "/vodshow/7/area/") ||
		!strings.Contains(filtered[0], "/year/2026/by/time") {
		t.Fatalf("haopian filtered urls = %v", filtered)
	}
	search := generalNewCatalogURLs(sourceHaopian, 1, "", "範例", nil)
	if !strings.Contains(search[0], "/vodsearch.html?wd=") {
		t.Fatalf("haopian search urls = %v", search)
	}
	// Detail title cleanup: 《奧德賽/奧德賽2026》(2026)HD… - 好片嚴選.
	detail := `<html><head><title>《奧德賽/奧德賽2026》(2026)HD高清線上看_豆瓣8.6分 - 好片嚴選</title>
<meta property="og:image" content="https://img.example/h1.jpg"></head><body>
<span>電影</span><a href="/vodplay/31866-1-1.html">正片</a></body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceHaopian, "31866", detail,
		"https://haopianwang.com/tw/voddetail/31866.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "奧德賽" || len(chapters) != 1 {
		t.Fatalf("haopian detail = %+v chapters=%+v", drama, chapters)
	}
}

func TestParseJuchangCardsAndDetail(t *testing.T) {
	body := `<a href="/v/143670-fanliju.html" title="劇場範例劇">
<span class="ewave-img-wrapper" data-original="https://img.example/j1.jpg"></span></a>
<h3 class="vod-item-title"><a href="/v/143670-fanliju.html" title="劇場範例劇">劇場範例劇</a></h3>
<a href="/t/2/">電視劇</a>`
	items := parseGeneralNewCards(sourceJuchangTV, body, "tv")
	if len(items) != 1 || items[0].ID != "juchangtv:143670" ||
		items[0].Title != "劇場範例劇" || items[0].Cover != "https://img.example/j1.jpg" ||
		items[0].CategoryName != "電視劇" {
		t.Fatalf("juchang cards = %+v", items)
	}
	if !validGeneralNewID(sourceJuchangTV, "143670") ||
		validGeneralNewID(sourceJuchangTV, "movie") {
		t.Fatal("juchang id validation wrong")
	}
	if got := generalNewDetailURL(sourceJuchangTV, "143670"); got !=
		"https://www.juchangtv.cc/v/143670-v.html" {
		t.Fatalf("juchang detail url = %q", got)
	}
	if got := generalNewCatalogURLs(sourceJuchangTV, 2, "documentary", "", nil)[0]; got !=
		"https://www.juchangtv.cc/t/20/?page=2" {
		t.Fatalf("juchang catalog urls = %v", generalNewCatalogURLs(sourceJuchangTV, 2, "documentary", "", nil))
	}
	filtered := generalNewCatalogURLs(sourceJuchangTV, 1, "movie", "",
		map[string]string{"class": "动作", "by": "hits"})
	if !strings.Contains(filtered[0], "/t/1/s/?") ||
		!strings.Contains(filtered[0], "by=hits") {
		t.Fatalf("juchang filtered urls = %v", filtered)
	}
	// Detail: 观看《…》 title cleanup, /p/ episode routes grouped
	// by line with data-label line names.
	detail := `<html><head><title>观看《蚊子杯：最后一役》2026年美国电影免费资源 - 剧场tv</title>
<meta property="og:image" content="https://img.example/j1.jpg"></head><body>
<span>電影</span>
<button data-label="高清线路1">高清线路1</button>
<button data-label="高清线路2">高清线路2</button>
<a href="/p/143670-1-1.html">第1集</a><a href="/p/143670-1-2.html">第2集</a>
<a href="/p/143670-2-1.html">第1集</a><a href="/p/143670-2-2.html">第2集</a>
<a href="/p/999999-1-1.html">別的作品</a>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceJuchangTV, "143670",
		detail, "https://www.juchangtv.cc/v/143670-fanliju.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "蚊子杯：最后一役" || len(chapters) != 2 {
		t.Fatalf("juchang detail = %+v chapters=%+v", drama, chapters)
	}
	if chapters[0].PlayLine != "高清线路1" || len(chapters[0].PlaybackVariants) != 1 ||
		!strings.Contains(chapters[0].PlaybackVariants[0], "/p/143670-2-1.html") {
		t.Fatalf("juchang chapter line/variants = %+v", chapters[0])
	}
}

func TestGeneralNewFilterGroups(t *testing.T) {
	// Subcategories belong to 排序與篩選 (Chen 2026-12-20).
	sa := generalNewFilterGroups(sourceSA, "movie")
	if len(sa) == 0 || sa[0].ID != "tag_id" {
		t.Fatalf("sa filter groups = %+v", sa)
	}
	if groups := generalNewFilterGroups(sourceSA, "music"); len(groups) == 0 {
		t.Fatal("sa music must still offer area/year/order")
	}
	if groups := generalNewFilterGroups(sourceHaopian, "rank"); len(groups) != 0 {
		t.Fatalf("haopian rank groups = %+v", groups)
	}
	if !validGeneralNewFilters(sourceHaopian, map[string]string{"type": "7"}) ||
		validGeneralNewFilters(sourceHaopian, map[string]string{"type": "999"}) ||
		validGeneralNewFilters(sourceJuchangTV, map[string]string{"class": "不存在"}) {
		t.Fatal("filter validation wrong")
	}
	if groups := generalNewFilterGroups(sourcePPNix, "movie"); len(groups) != 0 {
		t.Fatalf("ppnix native groups = %+v (WebView panel instead)", groups)
	}
}

func TestGeneralNewDetailChaptersMacCMSLines(t *testing.T) {
	body := `<html><head><meta property="og:title" content="範例劇集 - 好片嚴選">
<meta property="og:image" content="https://img.example/d.jpg">
<meta name="description" content="簡介文字"></head><body>
<span>劇集</span>
<a href="/vodplay/105-1-1.html">第1集</a><a href="/vodplay/105-1-2.html">第2集</a>
<a href="/vodplay/105-2-1.html">第1集</a><a href="/vodplay/105-2-2.html">第2集</a>
<a href="/vodplay/999-1-1.html">別的作品</a>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceHaopian, "105", body,
		"https://haopianwang.com/tw/voddetail/105.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "範例劇集" || drama.Cover != "https://img.example/d.jpg" {
		t.Fatalf("drama = %+v", drama)
	}
	if len(chapters) != 2 {
		t.Fatalf("chapters = %+v", chapters)
	}
	if chapters[0].PlayLine != "線路1" || len(chapters[0].PlaybackVariants) != 1 ||
		!strings.Contains(chapters[0].PlaybackVariants[0], "vodplay/105-2-1") {
		t.Fatalf("chapter line/variants = %+v", chapters[0])
	}
}

func TestGeneralNewDetailSingleChapterFallback(t *testing.T) {
	body := `<meta property="og:title" content="範例電影"><p>電影</p>`
	_, chapters, err := parseGeneralNewDetail(sourcePPNix, "movie/abc123", body,
		"https://www.ppnix.com/tw/movie/abc123.html")
	if err != nil || len(chapters) != 1 || chapters[0].Title != "正片" {
		t.Fatalf("chapters = %+v err=%v", chapters, err)
	}
}

func TestGeneralNewMediaCandidates(t *testing.T) {
	body := `<script>var player_aaaa={"url":"https:\/\/cdn.example\/vod\/index.m3u8?token=1","from":"x"}</script>`
	candidates := generalNewMediaCandidates(body, "https://haopianwang.com/vodplay/105-1-1.html")
	if len(candidates) == 0 || candidates[0] != "https://cdn.example/vod/index.m3u8?token=1" {
		t.Fatalf("maccms candidates = %v", candidates)
	}
	body = `<video src="/info/m3u8/abc123/xyz.m3u8"></video>`
	candidates = generalNewMediaCandidates(body, "https://www.ppnix.com/tw/movie/abc123.html")
	if len(candidates) == 0 || candidates[0] != "https://www.ppnix.com/info/m3u8/abc123/xyz.m3u8" {
		t.Fatalf("ppnix candidates = %v", candidates)
	}
	// Encoded MacCMS player URLs (percent and base64) resolve.
	encoded := `<script>var player_aaaa={"url":"https%3A%2F%2Fcdn.example%2Fjn%2Findex.m3u8","encrypt":1}</script>`
	if got := generalNewMediaCandidates(encoded, "https://haopianwang.com/vodplay/105-1-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/index.m3u8" {
		t.Fatalf("percent-encoded player url = %v", got)
	}
	encoded = `<script>var player_aaaa={"url":"aHR0cHM6Ly9jZG4uZXhhbXBsZS9qbi9tb3ZpZS5tcDQ=","encrypt":2}</script>`
	if got := generalNewMediaCandidates(encoded, "https://haopianwang.com/vodplay/105-1-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/movie.mp4" {
		t.Fatalf("base64 player url = %v", got)
	}
	if candidates := generalNewMediaCandidates(`<p>沒有串流</p>`, "https://www.juchangtv.cc/p/1-1-1.html"); len(candidates) != 0 {
		t.Fatalf("empty candidates = %v", candidates)
	}
}

func TestGeneralNewSearchFilter(t *testing.T) {
	items := []Drama{{Title: "範例劇集"}, {Title: "完全無關"}}
	matched := generalNewFilterSearchItems(items, "範例")
	if len(matched) != 1 || matched[0].Title != "範例劇集" {
		t.Fatalf("matched = %+v", matched)
	}
}

func TestGeneralNewDetailShellFailsFormally(t *testing.T) {
	if _, _, err := parseGeneralNewDetail(sourceSA, "fanli-ju-a1b2c3d4",
		`<html><head><title>SA影視</title></head><body><div id="app"></div></body></html>`,
		"https://www.lsjys11.com/movie/detail/fanli-ju-a1b2c3d4"); err == nil {
		t.Fatal("SA shell detail must fail formally")
	}
}

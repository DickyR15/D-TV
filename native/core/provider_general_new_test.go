package core

import (
	"context"
	"strings"
	"testing"
)

// Fixture tests for the 2026-12-20 general batch. Shapes come from
// the probe notes and the live-site evidence of 2026-12-20 (SA
// Nuxt payload, 劇場TV /v/ + /p/ routes);
// live catalog/playback stays pending Chen's device verification.

func TestGeneralNewCategories(t *testing.T) {
	// Chen 2026-12-20 screenshots: main categories only as chips,
	// subcategories live in 排序與篩選.
	want := map[string][]string{
		sourcePPNix:     {"電影", "電視劇"},
		sourceSA:        {"電影", "電視劇", "綜藝", "動漫", "紀錄片", "短劇", "音樂"},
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

func TestHaopianDeletedRetired(t *testing.T) {
	// 好片嚴選 deleted outright 2026-12-21 (Chen): no entry,
	// provider, search aggregation, authorization, TMDB cast or
	// season lookup; old records keep retired identity with a
	// formal notice, mirroring 蛋蛋魔法.
	if isGeneralNewSource(sourceHaopian) || nativePrimarySource(sourceHaopian) ||
		genericSeriesSeasonSource(sourceHaopian) || tmdbCastEligibleSource(sourceHaopian) {
		t.Fatal("haopian must not be an active source")
	}
	if !retiredCatalogSource(sourceHaopian) {
		t.Fatal("haopian must be retired for old records")
	}
	engine := &nativeEngine{}
	if _, err := engine.nativeCategories(context.Background(), sourceHaopian, false); err == nil ||
		!strings.Contains(err.Error(), "好片嚴選") {
		t.Fatalf("haopian categories err = %v", err)
	}
	if got := canonicalProviderSource("www.haopianwang.com"); got != sourceHaopian {
		t.Fatalf("haopian identity lost: %q", got)
	}
	if urls := generalNewCatalogURLs(sourceHaopian, 1, "movie", "", nil); len(urls) != 0 {
		t.Fatalf("haopian catalog urls must be gone: %v", urls)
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
	if groups := generalNewFilterGroups(sourceHaopian, "movie"); len(groups) != 0 {
		t.Fatalf("haopian filter groups must be gone: %+v", groups)
	}
	if validGeneralNewFilters(sourceHaopian, map[string]string{"type": "7"}) ||
		validGeneralNewFilters(sourceJuchangTV, map[string]string{"class": "不存在"}) {
		t.Fatal("filter validation wrong")
	}
	if groups := generalNewFilterGroups(sourcePPNix, "movie"); len(groups) != 0 {
		t.Fatalf("ppnix native groups = %+v (WebView panel instead)", groups)
	}
}

func TestGeneralNewDetailChaptersMacCMSLines(t *testing.T) {
	body := `<html><head><meta property="og:title" content="範例劇集 - 劇場TV">
<meta property="og:image" content="https://img.example/d.jpg">
<meta name="description" content="簡介文字"></head><body>
<span>劇集</span>
<a href="/vodplay/105-1-1.html">第1集</a><a href="/vodplay/105-1-2.html">第2集</a>
<a href="/vodplay/105-2-1.html">第1集</a><a href="/vodplay/105-2-2.html">第2集</a>
<a href="/vodplay/999-1-1.html">別的作品</a>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceJuchangTV, "105", body,
		"https://www.juchangtv.cc/v/105-fanli.html")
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
	candidates := generalNewMediaCandidates(body, "https://www.juchangtv.cc/p/105-1-1.html")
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
	if got := generalNewMediaCandidates(encoded, "https://www.juchangtv.cc/p/105-1-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/index.m3u8" {
		t.Fatalf("percent-encoded player url = %v", got)
	}
	encoded = `<script>var player_aaaa={"url":"aHR0cHM6Ly9jZG4uZXhhbXBsZS9qbi9tb3ZpZS5tcDQ=","encrypt":2}</script>`
	if got := generalNewMediaCandidates(encoded, "https://www.juchangtv.cc/p/105-1-1.html"); len(got) == 0 ||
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

func TestGeneralNewHasNextPage(t *testing.T) {
	// 劇場TV 紀錄片 page 1: 17 works but a 下一頁 ?page=2 link
	// (live 2026-12-21) — pagination must continue.
	doc := `<ul class="ewave-page"><li class="active"><span>1</span></li>` +
		`<li><a href="/t/20/?page=2"><span>下一页</span></a></li></ul>`
	if !generalNewHasNextPage(doc, 1, 17) {
		t.Fatal("documentary page 1 with next link must have more")
	}
	// Sparse later page still linking onward.
	if !generalNewHasNextPage(`<a href="/t/1/?page=4">下一页</a>`, 3, 12) {
		t.Fatal("sparse page with next link must have more")
	}
	// Last page: pagination block, no next link, however full.
	last := `<ul class="ewave-page"><li><a href="/t/20/?page=2">上一页</a></li>` +
		`<li class="active"><span>3</span></li></ul>`
	if generalNewHasNextPage(last, 3, 24) {
		t.Fatal("last page must not claim more")
	}
	// ppnix dash pagination shape.
	if !generalNewHasNextPage(`<a href="/tw/movie/---2-.html">2</a>`, 1, 30) {
		t.Fatal("ppnix next page shape missed")
	}
	// No pagination markup at all: count fallback only.
	if generalNewHasNextPage(`<p>目錄</p>`, 1, 5) ||
		!generalNewHasNextPage(`<p>目錄</p>`, 1, 24) {
		t.Fatal("count fallback wrong")
	}
}

func TestSADecodableCover(t *testing.T) {
	// SA posters are .bnc (undecodable transformed bytes, live
	// 2026-12-21): no cover, but the card itself survives.
	if got := saDecodableCover("https://cdn.example/poster-small.bnc"); got != "" {
		t.Fatalf("bnc cover = %q, want empty", got)
	}
	if got := saDecodableCover("https://img.example/sa1.jpg"); got != "https://img.example/sa1.jpg" {
		t.Fatalf("jpg cover = %q", got)
	}
	body := strings.Replace(saPayloadFixture,
		"https://img.example/sa1.jpg", "https://cdn.example/p-small.bnc", 1)
	items := parseGeneralNewCards(sourceSA, body, "movie")
	if len(items) != 2 || items[0].Cover != "" || items[0].Title != "範例電影" {
		t.Fatalf("bnc card must survive coverless: %+v", items)
	}
	// Generic anchor fallback must not leak .bnc covers either.
	anchor := `<a href="/movie/detail/fanli-a1b2"><img src="https://cdn.example/p-small.bnc" alt="範例電影"></a>`
	items = parseGeneralNewCards(sourceSA, anchor, "movie")
	if len(items) != 1 || items[0].Cover != "" {
		t.Fatalf("generic bnc card = %+v", items)
	}
}

package core

import (
	"context"
	"strings"
	"testing"
)

// Fixture tests for the 2026-12-20 general batch. Shapes come from
// the probe notes; live catalog/playback stays pending Chen's
// device verification.

func TestGeneralNewCategories(t *testing.T) {
	want := map[string][]string{
		sourcePPNix:     {"電影", "電視劇"},
		sourceSA:        {"電影", "連續劇", "綜藝", "動漫", "紀錄片"},
		sourceDDMF:      {"電影", "電視劇", "綜藝", "動漫"},
		sourceHaopian:   {"電影", "電視劇", "綜藝", "動漫", "紀錄片", "短劇"},
		sourceJuchangTV: {"電影", "劇集", "動漫", "綜藝"},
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
		if validGeneralNewCategory(source, "福利視頻") || validGeneralNewCategory(source, "bogus") {
			t.Fatalf("%s accepted a non-menu category", source)
		}
		if !nativePrimarySource(source) || !isHuangguoProviderSource(source) ||
			!genericSeriesSeasonSource(source) || !tmdbCastEligibleSource(source) {
			t.Fatalf("%s not registered as a primary general source", source)
		}
	}
	// ddmf menu has no 全部 aggregate (adult sections must not mix).
	engine := &nativeEngine{}
	categories, err := engine.nativeCategories(context.Background(), sourceDDMF, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 4 || categories[0].ID != "1" {
		t.Fatalf("ddmf categories = %v, want four without 全部", categories)
	}
	categories, err = engine.nativeCategories(context.Background(), sourcePPNix, false)
	if err != nil || len(categories) != 3 || categories[0].Name != "全部" {
		t.Fatalf("ppnix categories = %v err=%v", categories, err)
	}
}

func TestGeneralNewCanonicalAliases(t *testing.T) {
	aliases := map[string]string{
		"www.ppnix.com": sourcePPNix, "lsjys11.com": sourceSA,
		"ddmf.net": sourceDDMF, "www.haopianwang.com": sourceHaopian,
		"juchangtv.cc": sourceJuchangTV,
	}
	for alias, want := range aliases {
		if got := canonicalProviderSource(alias); got != want {
			t.Fatalf("canonical %q = %q, want %q", alias, got, want)
		}
		if got := providerSourceForURL("https://" + alias + "/x"); got != want {
			t.Fatalf("host %q = %q, want %q", alias, got, want)
		}
	}
	// 極速追劇 stays retired, not re-registered as a general source.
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
	urls := generalNewCatalogURLs(sourcePPNix, 2, "movie", "")
	if !strings.Contains(urls[0], "/tw/movie/") || !strings.Contains(urls[0], "2") {
		t.Fatalf("ppnix catalog urls = %v", urls)
	}
	search := generalNewCatalogURLs(sourcePPNix, 1, "", "範例")
	if len(search) < 3 || !strings.Contains(search[0], "/tw/search?q=") {
		t.Fatalf("ppnix search urls = %v", search)
	}
}

func TestParseSACardsAndJSON(t *testing.T) {
	body := `<a href="/movie/detail/fanli-ju-a1b2c3" title="範例連續劇"><img data-src="https://img.example/sa.jpg" alt="範例連續劇"></a>
<script>window.__DATA__={"list":[{"detail":"/movie/detail/json-movie-d4e5","title":"JSON電影","cover":"https:\/\/img.example\/j.jpg","type":"電影"}]}</script>`
	items := parseGeneralNewCards(sourceSA, body, "")
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].ID != "sa:fanli-ju-a1b2c3" || items[0].Title != "範例連續劇" {
		t.Fatalf("sa card = %+v", items[0])
	}
	if items[1].ID != "sa:json-movie-d4e5" || items[1].Title != "JSON電影" ||
		items[1].Cover != "https://img.example/j.jpg" {
		t.Fatalf("sa json card = %+v", items[1])
	}
	search := generalNewCatalogURLs(sourceSA, 3, "", "範例")
	if !strings.Contains(search[0], "/search?keywords=") ||
		!strings.Contains(search[0], "page_size=24") || !strings.Contains(search[0], "page=3") {
		t.Fatalf("sa search urls = %v", search)
	}
	catalog := generalNewCatalogURLs(sourceSA, 1, "series", "")
	if len(catalog) < 3 || !strings.Contains(catalog[0], "type=series") {
		t.Fatalf("sa catalog urls = %v", catalog)
	}
}

func TestParseDDMFAdultFilter(t *testing.T) {
	body := `<a href="/voddetail/101.html" title="範例電影"><img src="https://img.example/1.jpg" alt="範例電影"><span>電影</span></a>
<a href="/voddetail/102.html" title="福利精選"><img src="https://img.example/2.jpg" alt="福利精選"><span>福利視頻</span></a>
<a href="/voddetail/103.html" title="直播秀場"><img src="https://img.example/3.jpg" alt="直播秀場"><span>直播</span></a>
<a href="/voddetail/104.html" title="無分類作品"><img src="https://img.example/4.jpg" alt="無分類作品"></a>
<a href="/voddetail/105.html" title="範例動漫"><img src="https://img.example/5.jpg" alt="範例動漫"><span>動漫 更新至第12集</span></a>`
	// Search/all shape: unclassifiable and adult cards drop.
	items := parseGeneralNewCards(sourceDDMF, body, "")
	if len(items) != 2 || items[0].SourceID != "101" || items[1].SourceID != "105" {
		t.Fatalf("ddmf filtered items = %+v", items)
	}
	if items[1].CategoryName != "動漫" {
		t.Fatalf("ddmf anime card = %+v", items[1])
	}
	// Category page: requested category applies, adult still drops.
	items = parseGeneralNewCards(sourceDDMF, body, "1")
	for _, item := range items {
		if item.SourceID == "102" || item.SourceID == "103" {
			t.Fatalf("adult card leaked into category page: %+v", item)
		}
		if item.CategoryName != "電影" {
			t.Fatalf("category card = %+v", item)
		}
	}
	// Empty category loads 電影， never an all-sections aggregate.
	urls := generalNewCatalogURLs(sourceDDMF, 1, "", "")
	if !strings.Contains(urls[0], "/vodshow/1") {
		t.Fatalf("ddmf all urls = %v", urls)
	}
	search := generalNewCatalogURLs(sourceDDMF, 1, "", "範例")
	if !strings.Contains(search[0], "/vodsearch/") {
		t.Fatalf("ddmf search urls = %v", search)
	}
}

func TestParseHaopianAndJuchangCards(t *testing.T) {
	haopian := `<div class="stui-vodlist"><a class="stui-vodlist__thumb" href="/voddetail/201.html" title="好片範例" data-original="https://img.example/h.jpg"><span class="pic-text">更新至第8集</span></a></div>`
	items := parseGeneralNewCards(sourceHaopian, haopian, "2")
	if len(items) != 1 || items[0].ID != "haopian:201" || items[0].Title != "好片範例" ||
		items[0].Cover != "https://img.example/h.jpg" || items[0].CategoryName != "電視劇" {
		t.Fatalf("haopian card = %+v", items)
	}
	juchang := `<a href="/vod/301" title="劇場範例"><img data-src="https://img.example/jc.jpg" alt="劇場範例"></a>
<a href="/vodshow/movie--------1---.html">電影</a>`
	items = parseGeneralNewCards(sourceJuchangTV, juchang, "movie")
	if len(items) != 1 || items[0].ID != "juchangtv:301" || items[0].CategoryName != "電影" {
		t.Fatalf("juchang card = %+v", items)
	}
	if got := generalNewDetailURL(sourceJuchangTV, "301"); got != "https://www.juchangtv.cc/vod/301" {
		t.Fatalf("juchang detail = %q", got)
	}
	search := generalNewCatalogURLs(sourceJuchangTV, 1, "", "範例")
	if !strings.Contains(search[0], "/search?wd=") {
		t.Fatalf("juchang search urls = %v", search)
	}
}

func TestGeneralNewDetailChaptersMacCMSLines(t *testing.T) {
	body := `<html><head><meta property="og:title" content="範例劇集 - 蛋蛋魔法">
<meta property="og:image" content="https://img.example/d.jpg">
<meta name="description" content="簡介文字"></head><body>
<span>電視劇</span>
<a href="/vodplay/105-1-1.html">第1集</a><a href="/vodplay/105-1-2.html">第2集</a>
<a href="/vodplay/105-2-1.html">第1集</a><a href="/vodplay/105-2-2.html">第2集</a>
<a href="/vodplay/999-1-1.html">別的作品</a>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceDDMF, "105", body, "https://ddmf.net/voddetail/105.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "範例劇集" || drama.CategoryName != "電視劇" || drama.Cover != "https://img.example/d.jpg" {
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
	// MacCMS player JS with escaped slashes.
	body := `<script>var player_aaaa={"url":"https:\/\/cdn.example\/vod\/index.m3u8?token=1","from":"x"}</script>`
	candidates := generalNewMediaCandidates(body, "https://ddmf.net/vodplay/105-1-1.html")
	if len(candidates) == 0 || candidates[0] != "https://cdn.example/vod/index.m3u8?token=1" {
		t.Fatalf("maccms candidates = %v", candidates)
	}
	// ppnix /info/m3u8 shape, relative.
	body = `<video src="/info/m3u8/abc123/xyz.m3u8"></video>`
	candidates = generalNewMediaCandidates(body, "https://www.ppnix.com/tw/movie/abc123.html")
	if len(candidates) == 0 || candidates[0] != "https://www.ppnix.com/info/m3u8/abc123/xyz.m3u8" {
		t.Fatalf("ppnix candidates = %v", candidates)
	}
	// SA mp4 fallback and percent-encoded player URL.
	body = `<script>var u="https%3A%2F%2Fcdn.example%2Fmovie.mp4";</script>`
	candidates = generalNewMediaCandidates(body, "https://www.lsjys11.com/movie/detail/x-1")
	if len(candidates) == 0 || candidates[0] != "https://cdn.example/movie.mp4" {
		t.Fatalf("sa candidates = %v", candidates)
	}
	// No stream: formal empty result, resolve errors by name.
	if candidates := generalNewMediaCandidates(`<p>沒有串流</p>`, "https://www.juchangtv.cc/vod/1"); len(candidates) != 0 {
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

// --- 2026-12-20 #2960 device regressions ---

func TestSAGarbageCardNotCatalogSuccess(t *testing.T) {
	// SPA shell: one slug-hash card, no title/poster, 共10集 remark
	// bleeding in. It must not count as a successful catalog.
	body := `<div class="card"><a href="/movie/detail/fanli-ju-a1b2c3d4"><span>共10集</span></a></div>`
	if items := parseGeneralNewCards(sourceSA, body, "series"); len(items) != 0 {
		t.Fatalf("garbage SA card survived: %+v", items)
	}
	// The same id with a real title/poster later in the payload
	// repairs the card (garbage attempt must not mark it seen).
	body += `<script>{"detail":"/movie/detail/fanli-ju-a1b2c3d4","vod_name":"範例連續劇","vod_pic":"https://img.example/sa1.jpg","vod_remarks":"更新至第10集","type_name":"連續劇"}</script>`
	items := parseGeneralNewCards(sourceSA, body, "")
	if len(items) != 1 || items[0].Title != "範例連續劇" ||
		items[0].Cover != "https://img.example/sa1.jpg" ||
		items[0].TotalEpisode != 10 || items[0].CategoryName != "連續劇" {
		t.Fatalf("repaired SA card = %+v", items)
	}
}

func TestSAJSONFieldsAndChunkBoundaries(t *testing.T) {
	// Dense Nuxt-style payload: fields before and after the detail
	// path, assorted title/poster key names. Titles, posters and
	// episode counts must stay with their own card.
	body := `<script>[{"vod_name":"甲劇","pic":"https://img.example/a.jpg","detail":"/movie/detail/jia-ju-aaaa1111","vod_remarks":"更新至第3集"},` +
		`{"name":"乙劇","img":"https://img.example/b.jpg","detail":"/movie/detail/yi-ju-bbbb2222","vod_remarks":"更新至第10集"},` +
		`{"title":"丙電影","poster":"https://img.example/c.jpg","slug":"bing-dianying-cccc3333"}]</script>`
	items := parseGeneralNewCards(sourceSA, body, "")
	if len(items) != 3 {
		t.Fatalf("SA JSON items = %+v", items)
	}
	byID := map[string]Drama{}
	for _, item := range items {
		byID[item.SourceID] = item
	}
	if a := byID["jia-ju-aaaa1111"]; a.Title != "甲劇" ||
		a.Cover != "https://img.example/a.jpg" || a.TotalEpisode != 3 {
		t.Fatalf("card A crossed boundaries: %+v", a)
	}
	if b := byID["yi-ju-bbbb2222"]; b.Title != "乙劇" ||
		b.Cover != "https://img.example/b.jpg" || b.TotalEpisode != 10 {
		t.Fatalf("card B crossed boundaries: %+v", b)
	}
	// Slug object without a detail path (router-built link).
	if c := byID["bing-dianying-cccc3333"]; c.Title != "丙電影" ||
		c.Cover != "https://img.example/c.jpg" {
		t.Fatalf("slug-object card = %+v", c)
	}
}

func TestDDMFDetailPosterAndPlayNode(t *testing.T) {
	body := `<html><head><meta property="og:title" content="範例劇集 - 蛋蛋魔法">
<meta content="//img.example/ddmf-poster.jpg" property="og:image"></head><body>
<span>電視劇</span>
<div class="playlist"><h3>江南云线路</h3><ul>
<li><a href="/vodplay/105-1-1.html">第1集</a></li>
<li data-url="/vodplay/105-1-2.html">第2集</li>
</ul></div></body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceDDMF, "105", body,
		"https://ddmf.net/voddetail/105.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Cover != "https://img.example/ddmf-poster.jpg" {
		t.Fatalf("og:image poster = %+v", drama)
	}
	if len(chapters) != 2 || chapters[0].PlayLine != "江南云线路" ||
		!strings.Contains(chapters[1].PageURL, "vodplay/105-1-2") {
		t.Fatalf("江南云线路 chapters = %+v", chapters)
	}
	// Encoded MacCMS player URLs (percent and base64) resolve.
	encoded := `<script>var player_aaaa={"url":"https%3A%2F%2Fcdn.example%2Fjn%2Findex.m3u8","encrypt":1}</script>`
	if got := generalNewMediaCandidates(encoded, "https://ddmf.net/vodplay/105-1-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/index.m3u8" {
		t.Fatalf("percent-encoded player url = %v", got)
	}
	// base64 of https://cdn.example/jn/movie.mp4
	encoded = `<script>var player_aaaa={"url":"aHR0cHM6Ly9jZG4uZXhhbXBsZS9qbi9tb3ZpZS5tcDQ=","encrypt":2}</script>`
	if got := generalNewMediaCandidates(encoded, "https://ddmf.net/vodplay/105-1-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/movie.mp4" {
		t.Fatalf("base64 player url = %v", got)
	}
}

func TestHaopianTwPrefixAndNumericTitle(t *testing.T) {
	// Thumb anchor carries no title; the title anchor's inner text
	// is the real title. It must not fall back to numeric id 31866.
	body := `<div class="stui-vodlist__box">
<a class="stui-vodlist__thumb" href="/tw/voddetail/31866.html" data-original="https://img.example/h31866.jpg"><span class="pic-text">更新至第8集</span></a>
<div class="stui-vodlist__detail"><h4 class="title"><a href="/tw/voddetail/31866.html">好片範例劇</a></h4></div></div>
<div><a href="/tw/voddetail/31867.html"><span class="pic-text">全12集</span></a></div>`
	items := parseGeneralNewCards(sourceHaopian, body, "2")
	if len(items) != 1 || items[0].SourceID != "31866" ||
		items[0].Title != "好片範例劇" || items[0].Cover != "https://img.example/h31866.jpg" {
		t.Fatalf("haopian cards = %+v", items)
	}
	// /tw/ variants lead detail/catalog/search shapes.
	if got := generalNewDetailURLs(sourceHaopian, "31866")[0]; got !=
		"https://haopianwang.com/tw/voddetail/31866.html" {
		t.Fatalf("haopian detail urls = %v", generalNewDetailURLs(sourceHaopian, "31866"))
	}
	if got := generalNewCatalogURLs(sourceHaopian, 1, "2", "")[0]; !strings.Contains(got, "/tw/vodshow/2") {
		t.Fatalf("haopian catalog urls = %v", generalNewCatalogURLs(sourceHaopian, 1, "2", ""))
	}
	if got := generalNewCatalogURLs(sourceHaopian, 1, "", "範例")[0]; !strings.Contains(got, "/tw/vodsearch/") {
		t.Fatalf("haopian search urls = %v", generalNewCatalogURLs(sourceHaopian, 1, "", "範例"))
	}
	// Detail with /tw/ vodplay links and JSON title/poster.
	detail := `<html><head><meta property="og:image" content="https://img.example/h31866.jpg"></head>
<body><script>{"vod_name":"好片範例劇","vod_pic":"https://img.example/h31866.jpg"}</script>
<span>電視劇</span>
<a href="/tw/vodplay/31866-1-1.html">第1集</a><a href="/tw/vodplay/31866-1-2.html">第2集</a>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceHaopian, "31866", detail,
		"https://haopianwang.com/tw/voddetail/31866.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "好片範例劇" || drama.Cover != "https://img.example/h31866.jpg" ||
		len(chapters) != 2 || !strings.Contains(chapters[0].PageURL, "/tw/vodplay/31866-1-1") {
		t.Fatalf("haopian detail = %+v chapters=%+v", drama, chapters)
	}
}

func TestJuchangAlphanumericID(t *testing.T) {
	body := `<a href="/vod/v0571c6b00sdpwoj" title="劇場範例劇"><img data-src="https://img.example/j1.jpg" alt="劇場範例劇"></a>
<a href="/vod/143670" title="劇場範例電影"><img data-src="https://img.example/j2.jpg" alt="劇場範例電影"></a>
<a href="/vod/movie">電影</a>`
	items := parseGeneralNewCards(sourceJuchangTV, body, "")
	if len(items) != 2 || items[0].SourceID != "v0571c6b00sdpwoj" ||
		items[1].SourceID != "143670" {
		t.Fatalf("juchang cards = %+v", items)
	}
	if !validGeneralNewID(sourceJuchangTV, "v0571c6b00sdpwoj") ||
		validGeneralNewID(sourceJuchangTV, "movie") {
		t.Fatal("juchang id validation wrong")
	}
	if got := generalNewDetailURL(sourceJuchangTV, "v0571c6b00sdpwoj"); got !=
		"https://www.juchangtv.cc/vod/v0571c6b00sdpwoj" {
		t.Fatalf("juchang detail url = %q", got)
	}
	detail := `<meta property="og:title" content="劇場範例劇">
<meta property="og:image" content="https://img.example/j1.jpg"><span>劇集</span>
<a href="/vodplay/v0571c6b00sdpwoj-1-1.html">第1集</a>
<a href="/vodplay/v0571c6b00sdpwoj-1-2.html">第2集</a>`
	drama, chapters, err := parseGeneralNewDetail(sourceJuchangTV,
		"v0571c6b00sdpwoj", detail, "https://www.juchangtv.cc/vod/v0571c6b00sdpwoj")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "劇場範例劇" || len(chapters) != 2 {
		t.Fatalf("juchang detail = %+v chapters=%+v", drama, chapters)
	}
}

func TestGeneralNewDetailShellFailsFormally(t *testing.T) {
	// SPA shell / soft-404: no title, no play list, no stream.
	if _, _, err := parseGeneralNewDetail(sourceSA, "fanli-ju-a1b2c3d4",
		`<html><head><title>SA影視</title></head><body><div id="app"></div></body></html>`,
		"https://www.lsjys11.com/movie/detail/fanli-ju-a1b2c3d4"); err == nil {
		t.Fatal("SA shell detail must fail formally")
	}
}

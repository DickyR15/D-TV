package core

import (
	"context"
	"strings"
	"testing"
)

// Fixture tests for 123Kubo 酷播 (2026-12-21, Chen request).
// Shapes come from search-indexed site pages (crawled 2026-10):
// /movie, /series?area=kr&lang=ko&year=2022, /movie?genre=scifi,
// /search?wd=…, /play/{cuid}/14, legacy /show/{type}/area/…/
// lang/…/year/…/by/…/page/….html, /vod/{id}.html,
// /play/{id}-{line}-{ep}.html. The build VM is
// Cloudflare-challenged by the site, so live catalog/playback
// stays pending Chen's device verification.

func TestKuboCategoriesNavOrder(t *testing.T) {
	// Chen's 2026-12-21 device paths in order: /browse （全部 host
	// chip) /short /movie /ai /series /variety /anime /doc
	// /browse?g=other. The guessed 電視劇 chip is gone (/series is
	// 劇集）; 首頁/排行/留言 are not categories, 動畫 never shows.
	want := []string{"短劇", "電影", "AI劇集", "劇集", "綜藝", "動漫", "紀錄片", "其他"}
	categories := generalNewCategories(sourceKubo)
	if len(categories) != len(want) {
		t.Fatalf("kubo categories = %v", categories)
	}
	for index, name := range want {
		if categories[index].Name != name {
			t.Fatalf("kubo category %d = %q, want %q",
				index, categories[index].Name, name)
		}
		if !validGeneralNewCategory(sourceKubo, categories[index].ID) {
			t.Fatalf("kubo category id %q invalid", categories[index].ID)
		}
	}
	for _, bogus := range []string{"首頁", "排行", "留言", "電視劇", "陸劇", "動畫", "bogus"} {
		if validGeneralNewCategory(sourceKubo, bogus) {
			t.Fatalf("kubo accepted non-menu category %q", bogus)
		}
	}
	if !nativePrimarySource(sourceKubo) ||
		!isHuangguoProviderSource(sourceKubo) ||
		!genericSeriesSeasonSource(sourceKubo) ||
		!tmdbCastEligibleSource(sourceKubo) ||
		!isGeneralNewSource(sourceKubo) {
		t.Fatal("123kubo not registered as a primary general source")
	}
	if generalNewName(sourceKubo) != "123Kubo" {
		t.Fatalf("kubo name = %q", generalNewName(sourceKubo))
	}
	engine := &nativeEngine{}
	all, err := engine.nativeCategories(context.Background(), sourceKubo, false)
	if err != nil || len(all) != 9 || all[0].Name != "全部" ||
		all[1].Name != "短劇" || all[8].Name != "其他" {
		t.Fatalf("kubo native categories = %v err=%v", all, err)
	}
	for alias, wantSource := range map[string]string{
		"123kubo": sourceKubo, "123kubo.net": sourceKubo,
		"www.123kubo.net": sourceKubo,
	} {
		if got := canonicalProviderSource(alias); got != wantSource {
			t.Fatalf("canonical %q = %q, want %q", alias, got, wantSource)
		}
		if strings.Contains(alias, ".") {
			if got := providerSourceForURL("https://" + alias + "/x"); got != wantSource {
				t.Fatalf("host %q = %q, want %q", alias, got, wantSource)
			}
		}
	}
	if !validGeneralNewID(sourceKubo, "cmucxzwve00yppihrsjszd7zl") ||
		!validGeneralNewID(sourceKubo, "165460") ||
		validGeneralNewID(sourceKubo, "movie/1") ||
		validGeneralNewID(sourceKubo, "") {
		t.Fatal("kubo id validation wrong")
	}
	if got := generalNewDetailURL(sourceKubo, "cmucxzwve00yppihrsjszd7zl"); got !=
		"https://123kubo.net/play/cmucxzwve00yppihrsjszd7zl/1" {
		t.Fatalf("kubo detail url = %q", got)
	}
	if got := generalNewDetailURL(sourceKubo, "165460"); got !=
		"https://123kubo.net/vod/165460.html" {
		t.Fatalf("kubo legacy detail url = %q", got)
	}
}

func TestKuboFilterGroups(t *testing.T) {
	// Site filter order 類型/地區/語言/年份/排序 only where filter
	// shapes are evidenced; 短劇/AI劇集/紀錄片/其他/全部 offer no
	// guessed parameters.
	for _, category := range []string{"movie", "series", "variety", "anime"} {
		groups := generalNewFilterGroups(sourceKubo, category)
		wantNames := []string{"類型", "地區", "語言", "年份", "排序"}
		if len(groups) != len(wantNames) {
			t.Fatalf("kubo %q filter groups = %v", category, groups)
		}
		for index, name := range wantNames {
			if groups[index].Name != name {
				t.Fatalf("kubo %q group %d = %q, want %q",
					category, index, groups[index].Name, name)
			}
		}
	}
	for _, category := range []string{"", "short", "ai", "doc", "other"} {
		if groups := generalNewFilterGroups(sourceKubo, category); len(groups) != 0 {
			t.Fatalf("kubo %q guessed filter groups = %v", category, groups)
		}
	}
	movieTypes := kuboFilterGroups("movie")[0].Options
	var movieTypeNames []string
	for _, option := range movieTypes[1:] {
		movieTypeNames = append(movieTypeNames, option.Name)
	}
	if strings.Join(movieTypeNames, "/") != "動作片/愛情片/科幻片/恐怖片/劇情片" {
		t.Fatalf("kubo movie types = %v", movieTypeNames)
	}
	if !validGeneralNewFilters(sourceKubo, map[string]string{
		"type": "scifi", "area": "大陸", "lang": "國語",
		"year": "2024", "by": "hits",
	}) {
		t.Fatal("kubo evidenced filters rejected")
	}
	for _, bogus := range []map[string]string{
		{"type": "7"}, // 喜劇片 id unevidenced: never offered
		{"type": "comedy"},
		{"area": "火星"},
		{"lang": "法語"},
		{"by": "random"},
		{"year": "1800"},
	} {
		if validGeneralNewFilters(sourceKubo, bogus) {
			t.Fatalf("kubo accepted bogus filters %v", bogus)
		}
	}
}

func TestKuboCatalogURLs(t *testing.T) {
	cases := []struct {
		page     int
		category string
		query    string
		filters  map[string]string
		want     []string
	}{
		{1, "", "", nil, []string{"https://123kubo.net/browse"}},
		{1, "movie", "", nil, []string{
			"https://123kubo.net/movie",
			"https://123kubo.net/show/1.html",
		}},
		{1, "series", "", map[string]string{"area": "韓國"}, []string{
			"https://123kubo.net/series?area=kr",
			"https://123kubo.net/show/2/area/%E9%9F%93%E5%9C%8B.html",
		}},
		// Unmapped area: current route omitted, legacy carries it.
		{1, "series", "", map[string]string{"area": "臺灣"}, []string{
			"https://123kubo.net/show/2/area/%E8%87%BA%E7%81%A3.html",
		}},
		// 類型 id: legacy only.
		{2, "series", "", map[string]string{"type": "21", "lang": "國語"}, []string{
			"https://123kubo.net/show/21/lang/%E5%9C%8B%E8%AA%9E/page/2.html",
		}},
		// 科幻 genre slug: current only.
		{1, "movie", "", map[string]string{"type": "scifi", "year": "2020"}, []string{
			"https://123kubo.net/movie?genre=scifi&year=2020",
		}},
		// 綜藝/動漫: Chen's current path first, legacy fallback.
		{1, "variety", "", nil, []string{
			"https://123kubo.net/variety",
			"https://123kubo.net/show/3.html",
		}},
		{1, "short", "", nil, []string{"https://123kubo.net/short"}},
		{2, "ai", "", nil, []string{"https://123kubo.net/ai?page=2"}},
		{1, "doc", "", nil, []string{"https://123kubo.net/doc"}},
		{3, "other", "", nil, []string{
			"https://123kubo.net/browse?g=other&page=3",
		}},
		// Stored filters on a no-filter-shape chip are ignored.
		{1, "short", "", map[string]string{"area": "韓國", "by": "hits"},
			[]string{"https://123kubo.net/short"}},
		{3, "anime", "", map[string]string{"by": "hits", "year": "2021"}, []string{
			"https://123kubo.net/show/4/year/2021/by/hits/page/3.html",
		}},
		{1, "", "遮天", nil, []string{
			"https://123kubo.net/search?wd=%E9%81%AE%E5%A4%A9",
		}},
		// A stored type from another chip is ignored.
		{1, "variety", "", map[string]string{"type": "6"}, []string{
			"https://123kubo.net/variety",
			"https://123kubo.net/show/3.html",
		}},
	}
	for _, tc := range cases {
		got := kuboCatalogURLs(tc.page, tc.category, tc.query, tc.filters)
		if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Fatalf("kubo urls page=%d cat=%q q=%q filters=%v\n got %v\nwant %v",
				tc.page, tc.category, tc.query, tc.filters, got, tc.want)
		}
	}
}

func TestKuboParseCards(t *testing.T) {
	body := `<html><body>
<nav><a href="/movie">電影</a><a href="/series">劇集</a>
<a href="/show/6.html">動作片</a><a href="/">首頁</a></nav>
<div class="card"><a href="/play/cmucxzwve00yppihrsjszd7zl/1">
<img src="https://img.example.com/a.jpg" alt="一斬蒼穹">
<span class="remark">更新至14集</span></a><h3>一斬蒼穹</h3></div>
<div class="card"><a href="/vod/165460.html">
<img data-src="https://img.example.com/b.jpg" alt="忍者神龜第二季"></a>
<h3>忍者神龜第二季</h3></div>
<div class="card"><a href="/play/282823-1-5.html">
<img src="https://img.example.com/c.jpg"></a><h3>動態漫畫復婚之戰</h3></div>
<footer><a href="/show/2/area/%E8%87%BA%E7%81%A3.html">台灣</a></footer>
<script>var x={"title":"遮天","cover":"https://img.example.com/d.jpg",
"url":"/play/cmucydbvs09bhpis9fl1872cb/1","remark":"更新至104集"};</script>
</body></html>`
	items := parseKuboCards(body, "")
	if len(items) != 4 {
		t.Fatalf("kubo cards = %d: %+v", len(items), items)
	}
	byTitle := map[string]Drama{}
	for _, item := range items {
		byTitle[item.Title] = item
		if item.Source != sourceKubo || item.ChannelName != "123Kubo" {
			t.Fatalf("kubo card identity = %+v", item)
		}
		if item.Cover == "" {
			t.Fatalf("kubo card %q has no poster", item.Title)
		}
	}
	if item := byTitle["一斬蒼穹"]; item.SourceID != "cmucxzwve00yppihrsjszd7zl" ||
		item.TotalEpisode != 14 {
		t.Fatalf("kubo cuid card = %+v", item)
	}
	if item := byTitle["遮天"]; item.SourceID != "cmucydbvs09bhpis9fl1872cb" {
		t.Fatalf("kubo json card = %+v", item)
	}
	// Requested category sticks to every card.
	for _, item := range parseKuboCards(body, "anime") {
		if item.CategoryName != "動漫" {
			t.Fatalf("kubo anime card category = %q", item.CategoryName)
		}
	}
	if !kuboHasNextPage(`<a href="/show/2/page/2.html">2</a>`, 1) ||
		!kuboHasNextPage(`<a href="/series?page=3">下一頁</a>`, 2) ||
		kuboHasNextPage(`<div>共 9 部</div>`, 1) {
		t.Fatal("kubo has-next-page wrong")
	}
}

func TestKuboDetailChapters(t *testing.T) {
	// Current play page: 選集 loaded by JS, declared total only.
	body := `<html><head><title>一斬蒼穹線上看・第 14 集｜123Kubo 酷播</title>
<meta property="og:image" content="https://img.example.com/a.jpg"></head>
<body><div>EP 14 / 14</div><div>光速資源・線路1</div>
<h2>一斬蒼穹 → 影片介紹</h2><p>更新至14集 · 2026 · 中國大陸 · 國產動漫</p>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceKubo,
		"cmucxzwve00yppihrsjszd7zl", body,
		"https://123kubo.net/play/cmucxzwve00yppihrsjszd7zl/1")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "一斬蒼穹" || drama.CategoryName != "動漫" ||
		drama.Cover != "https://img.example.com/a.jpg" {
		t.Fatalf("kubo detail = %+v", drama)
	}
	if len(chapters) != 14 ||
		chapters[13].PageURL != "https://123kubo.net/play/cmucxzwve00yppihrsjszd7zl/14" {
		t.Fatalf("kubo synthesized chapters = %d %+v", len(chapters), chapters)
	}

	// Legacy detail: two lines are variants, not extra episodes.
	legacy := `<html><head><title>忍者神龜第二季 - 99酷播</title></head><body>
<a href="/play/165460-1-1.html">第01集</a>
<a href="/play/165460-1-2.html">第02集</a>
<a href="/play/165460-2-1.html">第01集</a>
<a href="/play/165460-2-2.html">第02集</a>
<a href="/play/999999-1-1.html">第01集</a>
</body></html>`
	_, chapters, err = parseGeneralNewDetail(sourceKubo, "165460", legacy,
		"https://123kubo.net/vod/165460.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] != "https://123kubo.net/play/165460-2-1.html" {
		t.Fatalf("kubo legacy chapters = %+v", chapters)
	}

	// Movie: single 正片.
	_, chapters, err = parseGeneralNewDetail(sourceKubo,
		"cmucydc3i09dbpis9digvm54p",
		`<html><head><title>某電影線上看｜123Kubo 酷播</title></head><body>正片</body></html>`,
		"https://123kubo.net/play/cmucydc3i09dbpis9digvm54p/1")
	if err != nil || len(chapters) != 1 || chapters[0].Title != "正片" {
		t.Fatalf("kubo movie chapters = %+v err=%v", chapters, err)
	}
}

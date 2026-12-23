package core

import (
	"strings"
	"testing"
)

// shise fixture shapes follow the same-template evidence in
// provider_shise.go (nav /videos/<segment> listings, cards
// anchoring /video/id-<hex>.html around a .img poster element,
// VideoPlayer src: streams). The build network cannot reach
// tw.shise.me, so these are fixture tests only; Chen's device
// verification is still owed.

func TestShiseIdentityRegistration(t *testing.T) {
	if !isNewRestrictedSource(sourceShise) ||
		!isHuangguoProviderSource(sourceShise) ||
		!nativeAdultPosterSource(sourceShise) ||
		!nativeRemoteListingSource(sourceShise) {
		t.Fatal("shise not registered as restricted provider source")
	}
	if retiredCatalogSource(sourceShise) {
		t.Fatal("shise must not be retired")
	}
	for _, host := range []string{"shise", "shise.me", "tw.shise.me"} {
		if got := canonicalProviderSource(host); got != sourceShise {
			t.Fatalf("canonicalProviderSource(%q) = %q", host, got)
		}
	}
	if newSourceName(sourceShise) != "shise" {
		t.Fatal("shise display name changed")
	}
	// Jable stays untouched by the shise registration.
	if nativeAdultPosterSource(sourceJable) {
		t.Fatal("jable must stay out of the adult poster rule")
	}
}

func resetShiseMenuCache(t *testing.T) {
	t.Helper()
	shiseSubMu.Lock()
	shiseMenuCache = shiseMenu{}
	shiseMenuCached = false
	shiseSubMu.Unlock()
	t.Cleanup(func() {
		shiseSubMu.Lock()
		shiseMenuCache = shiseMenu{}
		shiseMenuCached = false
		shiseSubMu.Unlock()
	})
}

// Chen iOS 2026-12-23: exactly 中文AV/日本AV/模特私拍/業餘拍攝/
// 情色電影/其他影片 chip in that order, AI視頻 is not offered
// (chip or subcategories), and each main's subcategories go to
// 排序與篩選 in site order.
func TestShiseNavCategoriesChenOrder(t *testing.T) {
	resetShiseMenuCache(t)
	// Site order deliberately scrambled, simplified labels and
	// work counts included; AI section first with its own
	// subcategories, which must vanish entirely.
	body := `<header><nav>
		<a href="/">首頁</a>
		<a href="/videos.html">全部影片</a>
		<a href="/videos/ai-main.html">AI视频 (36)</a>
		<a href="/videos/ai-sub1.html">AI子分類甲</a>
		<a href="/videos/jp-main.html">日本AV (1182)</a>
		<a href="/videos/jp-sub1.html">有碼</a>
		<a href="/videos/jp-sub2.html">無碼 (55)</a>
		<a href="/videos/cn-main.html">中文AV</a>
		<a href="/videos/cn-sub1.html">麻豆傳媒</a>
		<a href="/videos/cn-sub2.html">國產自拍</a>
		<a href="/videos/model-main.html">模特私拍</a>
		<a href="/videos/model-sub1.html">私拍甲</a>
		<a href="/videos/amateur-main.html">业余拍摄</a>
		<a href="/videos/amateur-sub1.html">偷拍</a>
		<a href="/videos/movie-main.html">情色电影</a>
		<a href="/videos/other-main.html">其他视频</a>
		<a href="/videos/other-sub1.html">其他甲</a>
		<a href="/photos.html">情色套圖</a>
		<a href="https://example.com/videos/evil.html">外部</a>
		<a href="/videos/keyword-test.html">搜尋</a>
		<a href="/videos/2.html">2</a>
		<a href="/videos/jp-main.html">日本AV</a>
	</nav></header>
	<div class="videos"><a href="/videos/footer-only.html">頁尾分類</a></div>`
	categories, foundRoot := parseShiseNavCategories(body)
	if !foundRoot {
		t.Fatal("videos root not detected")
	}
	want := []nativeCategory{
		{ID: "cn-main", Name: "中文AV"},
		{ID: "jp-main", Name: "日本AV"},
		{ID: "model-main", Name: "模特私拍"},
		{ID: "amateur-main", Name: "業餘拍攝"},
		{ID: "movie-main", Name: "情色電影"},
		{ID: "other-main", Name: "其他影片"},
	}
	if len(categories) != len(want) {
		t.Fatalf("categories = %+v", categories)
	}
	for index := range want {
		if categories[index] != want[index] {
			t.Fatalf("category %d = %+v, want %+v", index, categories[index], want[index])
		}
	}
	harvestShiseSubcategories(body, "")
	// 全部 offers every main's group in Chen's order, options in
	// site order; 情色電影 has no subcategories, so no group.
	groups := newSourceFilterGroups(sourceShise, "")
	wantGroups := []struct {
		id, name string
		options  []string
	}{
		{"sub-0", "中文AV子分類", []string{"全部", "麻豆傳媒", "國產自拍"}},
		{"sub-1", "日本AV子分類", []string{"全部", "有碼", "無碼"}},
		{"sub-2", "模特私拍子分類", []string{"全部", "私拍甲"}},
		{"sub-3", "業餘拍攝子分類", []string{"全部", "偷拍"}},
		{"sub-5", "其他影片子分類", []string{"全部", "其他甲"}},
	}
	if len(groups) != len(wantGroups) {
		t.Fatalf("groups = %+v", groups)
	}
	for index, wantGroup := range wantGroups {
		group := groups[index]
		if group.ID != wantGroup.id || group.Name != wantGroup.name ||
			len(group.Options) != len(wantGroup.options) {
			t.Fatalf("group %d = %+v", index, group)
		}
		for optionIndex, name := range wantGroup.options {
			if group.Options[optionIndex].Name != name {
				t.Fatalf("group %d option %d = %+v", index, optionIndex, group.Options[optionIndex])
			}
		}
	}
	// A main chip offers only its own group; a subcategory
	// category offers its parent group.
	if groups := newSourceFilterGroups(sourceShise, "jp-main"); len(groups) != 1 ||
		groups[0].ID != "sub-1" {
		t.Fatalf("jp groups = %+v", groups)
	}
	if groups := newSourceFilterGroups(sourceShise, "cn-sub2"); len(groups) != 1 ||
		groups[0].ID != "sub-0" {
		t.Fatalf("cn-sub groups = %+v", groups)
	}
	// AI picks never validate or load, even stored from an old
	// build; a real subcategory pick does.
	if validNewSourceFilters(sourceShise, map[string]string{"sub-1": "ai-main"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub": "ai-sub1"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub-6": "jp-sub1"}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub-1": "jp-sub1"}) {
		t.Fatal("shise filter validation wrong after harvest")
	}
	if got := shiseSubcategorySelection(map[string]string{"sub-1": "jp-sub2"}); got != "jp-sub2" {
		t.Fatalf("selection = %q", got)
	}
	if got := shiseSubcategorySelection(map[string]string{"sub": "ai-sub1"}); got != "" {
		t.Fatalf("AI selection = %q", got)
	}
	// Sidebar menu outside nav/header (header carries only the
	// root link) still parses via the whole-document fallback.
	categories, foundRoot = parseShiseNavCategories(
		`<header><a href="/videos.html">影片</a></header>` +
			`<aside><a href="/videos/cn-main.html">中文AV</a>` +
			`<a href="/videos/cn-sub1.html">麻豆傳媒</a></aside>`)
	if !foundRoot || len(categories) != 1 || categories[0].ID != "cn-main" {
		t.Fatalf("sidebar categories = %+v root=%v", categories, foundRoot)
	}
	// Root-only nav is the legitimate 全部-only catalog; a
	// verification-wall body yields nothing (formal failure).
	categories, foundRoot = parseShiseNavCategories(
		`<nav><a href="/videos.html">全部影片</a></nav>`)
	if !foundRoot || len(categories) != 0 {
		t.Fatalf("root-only categories = %+v root=%v", categories, foundRoot)
	}
	categories, foundRoot = parseShiseNavCategories(
		`<html><title>Just a moment...</title></html>`)
	if len(categories) != 0 || foundRoot {
		t.Fatalf("wall body parsed categories %+v", categories)
	}
}

func TestShiseSanitizeCachedMenu(t *testing.T) {
	// A persisted menu from the chip-everything build: AI and
	// subcategory chips drop, mains reorder to Chen's order
	// with canonical names, segments preserved.
	cached := []nativeCategory{
		{Name: "全部"},
		{ID: "ai-main", Name: "AI視頻"},
		{ID: "jp-sub1", Name: "有碼"},
		{ID: "jp-main", Name: "日本AV"},
		{ID: "cn-main", Name: "中文AV"},
		{ID: "other-main", Name: "其他视频"},
		{ID: "amateur-main", Name: "业余拍摄"},
	}
	sanitized := sanitizeShiseCategories(cached)
	want := []nativeCategory{
		{Name: "全部"},
		{ID: "cn-main", Name: "中文AV"},
		{ID: "jp-main", Name: "日本AV"},
		{ID: "amateur-main", Name: "業餘拍攝"},
		{ID: "other-main", Name: "其他影片"},
	}
	if len(sanitized) != len(want) {
		t.Fatalf("sanitized = %+v", sanitized)
	}
	for index := range want {
		if sanitized[index] != want[index] {
			t.Fatalf("sanitized %d = %+v, want %+v", index, sanitized[index], want[index])
		}
	}
}

func TestShiseCatalogURLsAndValidation(t *testing.T) {
	cases := map[string]string{
		shiseCatalogURL("", 1, ""):                          "https://tw.shise.me/videos/1.html",
		shiseCatalogURL("", 3, ""):                          "https://tw.shise.me/videos/3.html",
		shiseCatalogURL("series-aa11", 1, ""):               "https://tw.shise.me/videos/series-aa11.html",
		shiseCatalogURL("series-aa11", 2, ""):               "https://tw.shise.me/videos/series-aa11/2.html",
		shiseCatalogURL("", 1, "測試"):                        "https://tw.shise.me/videos/keyword-%E6%B8%AC%E8%A9%A6.html",
		shiseCatalogURL("", 2, "abc"):                       "https://tw.shise.me/videos/keyword-abc/2.html",
		newSourceDetailURL(sourceShise, "0123456789abcdef"): "https://tw.shise.me/video/id-0123456789abcdef.html",
	}
	for got, want := range cases {
		if got != want {
			t.Fatalf("url = %q, want %q", got, want)
		}
	}
	if !validNewSourceID(sourceShise, "0123456789abcdef") ||
		validNewSourceID(sourceShise, "../etc") ||
		validNewSourceID(sourceShise, "xyz") {
		t.Fatal("shise id validation wrong")
	}
	if !validNativeCategory(sourceShise, "") ||
		!validNativeCategory(sourceShise, "series-aa11") ||
		validNativeCategory(sourceShise, "keyword-abc") ||
		validNativeCategory(sourceShise, "2") ||
		validNativeCategory(sourceShise, "../x") {
		t.Fatal("shise category validation wrong")
	}
	resetShiseMenuCache(t)
	if !validNewSourceFilters(sourceShise, map[string]string{"sub": "tag-abc"}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub-0": "tag-abc"}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub-5": "tag-abc"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub-6": "tag-abc"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub": "../x"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sort": "hot"}) {
		t.Fatal("shise filter validation wrong")
	}
}

func TestShiseCardsPosterBinding(t *testing.T) {
	body := `<div class="videos">
	<div class="item"><a href="/video/id-aaaaaaaaaaaaaaaa.html" title="作品甲">
		<div class="img" style="background-image:url(https://img.example/a.jpg)"></div>
	</a><div class="tags"><div>12:34</div></div></div>
	<div class="item"><a href="/video/id-bbbbbbbbbbbbbbbb.html" title="作品乙">
		<div class="img" style="background-image:url(https://img.example/b.jpg)"></div>
	</a></div>
	<div class="item exoclick"><a href="https://ads.example/click">廣告</a></div>
	<div class="item"><a href="/video/id-cccccccccccccccc.html">作品丙 03:21</a></div>
	</div><div class="pager"><a class="next" href="/videos/2.html">下一頁</a></div>`
	items := parseNewSourceCards(sourceShise, body)
	if len(items) != 3 {
		t.Fatalf("items = %d (%+v)", len(items), items)
	}
	if items[0].Title != "作品甲" || items[0].Cover != "https://img.example/a.jpg" ||
		items[0].Remark != "12:34" || items[0].SourceID != "aaaaaaaaaaaaaaaa" {
		t.Fatalf("card 0 = %+v", items[0])
	}
	if items[1].Title != "作品乙" || items[1].Cover != "https://img.example/b.jpg" {
		t.Fatalf("card 1 = %+v", items[1])
	}
	// No poster inside its own anchor: stays empty (detail
	// repair), never the neighbour's artwork.
	if items[2].Cover != "" || items[2].Title != "作品丙" {
		t.Fatalf("card 2 = %+v", items[2])
	}
	if !shiseHasMore(body, len(items)) {
		t.Fatal("a.next pager must report more")
	}
	if shiseHasMore(`<div class="pager"><span>1</span></div>`, 3) {
		t.Fatal("pager without next must end paging")
	}
}

func TestShiseSubcategoryHarvest(t *testing.T) {
	resetShiseMenuCache(t)
	// No main parsed at all: the legacy prefixed harvest fills
	// the generic group (keyword search never becomes an option).
	harvestShiseSubcategories(
		`<a href="/videos/tag-xyz.html">子分類甲</a>`+
			`<a href="/videos/keyword-abc.html">搜尋</a>`, "")
	groups := shiseFilterGroups("")
	if len(groups) != 1 || groups[0].ID != "sub" ||
		len(groups[0].Options) != 2 ||
		groups[0].Options[1].ID != "tag-xyz" ||
		groups[0].Options[1].Name != "子分類甲" {
		t.Fatalf("groups = %+v", groups)
	}
	if got := newSourceFilterGroups(sourceShise, ""); len(got) != 1 {
		t.Fatalf("filter groups = %+v", got)
	}
	// Navigation without subcategories: prefixed links on the
	// browsed main's own page fill that main's group in order,
	// and a later fuller navigation replaces them.
	resetShiseMenuCache(t)
	harvestShiseSubcategories(
		`<nav><a href="/videos/cn-main.html">中文AV</a></nav>`+
			`<a href="/videos/tag-aaa.html">子分類乙</a>`+
			`<a href="/videos/series-bbb.html">子分類丙</a>`, "cn-main")
	groups = shiseFilterGroups("cn-main")
	if len(groups) != 1 || groups[0].ID != "sub-0" ||
		len(groups[0].Options) != 3 ||
		groups[0].Options[1].ID != "tag-aaa" ||
		groups[0].Options[2].ID != "series-bbb" {
		t.Fatalf("fallback groups = %+v", groups)
	}
	harvestShiseSubcategories(
		`<nav><a href="/videos/cn-main.html">中文AV</a>`+
			`<a href="/videos/cn-sub1.html">麻豆傳媒</a>`+
			`<a href="/videos/cn-sub2.html">國產自拍</a>`+
			`<a href="/videos/cn-sub3.html">自拍流出</a></nav>`, "")
	groups = shiseFilterGroups("cn-main")
	if len(groups) != 1 || len(groups[0].Options) != 4 ||
		groups[0].Options[1].ID != "cn-sub1" {
		t.Fatalf("navigation groups = %+v", groups)
	}
}

func TestShiseStreamsHighestQualityNoPreview(t *testing.T) {
	body := `<html><head><meta property="og:image" content="https://img.example/cover.jpg"></head>
	<body><h1>作品甲</h1>
	<script>var player = new VideoPlayer({sources:[
		{src:'https://cdn.example/v/480.m3u8'},
		{src:'https:\/\/cdn.example\/v\/720.m3u8'},
		{src:'https://cdn.example/v/preview/1080.m3u8'},
		{src:'https://cdn.example/ads/720.m3u8'}
	]});</script>
	<script>var other = {src:'https://cdn.example/related/1080.m3u8'};</script>
	</body></html>`
	streams := parseShiseStreams(body, "https://tw.shise.me/video/id-aaaaaaaaaaaaaaaa.html")
	if len(streams) != 2 ||
		streams[0].url != "https://cdn.example/v/720.m3u8" ||
		streams[0].quality != 720 ||
		streams[1].quality != 480 {
		t.Fatalf("streams = %+v", streams)
	}
	// No player sources: formal empty, never a substitute.
	if got := parseShiseStreams(`<html><body>付費牆</body></html>`,
		"https://tw.shise.me/video/id-aaaaaaaaaaaaaaaa.html"); len(got) != 0 {
		t.Fatalf("streams = %+v", got)
	}
	if !strings.Contains(newSourceEmptyCatalogError(sourceShise,
		"<html>Just a moment</html>").Error(), "驗證") {
		t.Fatal("verification wall must fail formally with cause")
	}
}

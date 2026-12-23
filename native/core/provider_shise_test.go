package core

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	// Chen 2026-12-23: only 全部/日本AV/國產 chip. Removed
	// mains （業餘拍攝/情色電影/其他影片） and AI視頻 vanish with
	// their subcategories; 模特私拍 is a 國產 subcategory now.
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
		<a href="/videos/cn-sub3.html">糖心vlog</a>
		<a href="/videos/model-main.html">模特私拍</a>
		<a href="/videos/model-sub2.html">PANS视频</a>
		<a href="/videos/amateur-main.html">业余拍摄</a>
		<a href="/videos/amateur-sub2.html">探花现场</a>
		<a href="/videos/movie-main.html">情色电影</a>
		<a href="/videos/movie-sub1.html">华语电影</a>
		<a href="/videos/other-main.html">其他视频</a>
		<a href="/videos/other-sub1.html">其他甲</a>
		<a href="/photos.html">情色套圖</a>
		<a href="https://example.com/videos/evil.html">外部</a>
		<a href="/videos/keyword-test.html">搜尋</a>
		<a href="/videos/2.html">2</a>
	</nav></header>`
	categories, foundRoot := parseShiseNavCategories(body)
	if !foundRoot {
		t.Fatal("videos root not detected")
	}
	want := []nativeCategory{
		{ID: "jp-main", Name: "日本AV"},
		{ID: "cn-main", Name: "國產"},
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
	groups := newSourceFilterGroups(sourceShise, "")
	wantCounts := []int{2, 30}
	if len(groups) != len(wantCounts) {
		t.Fatalf("groups = %+v", groups)
	}
	for index, group := range groups {
		if group.ID != "sub-"+string(rune('0'+index)) ||
			group.Name != shiseMainCategories[index]+"子分類" ||
			len(group.Options) != wantCounts[index]+1 ||
			group.Options[0].ID != "" || group.Options[0].Name != "全部" {
			t.Fatalf("group %d = %+v", index, group)
		}
		for optionIndex, name := range shiseSeedSubcategories[index] {
			option := group.Options[optionIndex+1]
			if option.Name != name || option.ID != shiseSeedOptionID(name) {
				t.Fatalf("group %d option %d = %+v, want seed %q",
					index, optionIndex, option, name)
			}
		}
	}
	if groups := newSourceFilterGroups(sourceShise, "jp-main"); len(groups) != 1 ||
		groups[0].ID != "sub-0" {
		t.Fatalf("jp groups = %+v", groups)
	}
	if groups := newSourceFilterGroups(sourceShise, "cn-sub1"); len(groups) != 1 ||
		groups[0].ID != "sub-1" {
		t.Fatalf("cn-sub groups = %+v", groups)
	}
	if !validNewSourceFilters(sourceShise,
		map[string]string{"sub-1": shiseSeedOptionID("麻豆傳媒")}) ||
		validNewSourceFilters(sourceShise,
			map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub-0": "ai-main"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub-6": "jp-sub1"}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub": "ai-sub1"}) {
		t.Fatal("shise filter validation wrong after harvest")
	}
	for _, tc := range []struct{ group, name, want string }{
		{"sub-1", "麻豆傳媒", "cn-sub1"},
		{"sub-1", "糖心 Vlog", "cn-sub3"},
		{"sub-0", "有碼", "jp-sub1"},
		{"sub-0", "無碼", "jp-sub2"},
		{"sub-1", "PANS", "model-sub2"},
		{"sub-1", "模特私拍", "model-main"},
	} {
		filters := map[string]string{tc.group: shiseSeedOptionID(tc.name)}
		if got := shiseSubcategorySelection(filters); got != tc.want {
			t.Fatalf("selection %v = %q, want %q", filters, got, tc.want)
		}
	}
	// Removed-section entries never resolve a seed （探花 only
	// appears under excluded 業餘拍攝 here).
	if segment, unresolved, mainIndex := shiseSubcategoryPick(
		map[string]string{"sub-1": shiseSeedOptionID("探花")}); segment != "" ||
		unresolved != "探花" || mainIndex != 1 {
		t.Fatalf("unresolved pick = %q %q %d", segment, unresolved, mainIndex)
	}
	if got := shiseSubcategorySelection(map[string]string{"sub": "ai-sub1"}); got != "" {
		t.Fatalf("legacy generic selection = %q", got)
	}
	cnPick := map[string]string{"sub-1": shiseSeedOptionID("麻豆傳媒")}
	if segment, _, _ := shiseSubcategoryPickFor("cn-main", cnPick); segment != "cn-sub1" {
		t.Fatalf("cn-main pick = %q", segment)
	}
	if segment, unresolved, _ := shiseSubcategoryPickFor("jp-main", cnPick); segment != "" ||
		unresolved != "" {
		t.Fatalf("jp-main hijacked by cn pick: %q %q", segment, unresolved)
	}
	categories, foundRoot = parseShiseNavCategories(
		`<header><a href="/videos.html">影片</a></header>` +
			`<aside><a href="/videos/cn-main.html">中文AV</a>` +
			`<a href="/videos/cn-sub1.html">麻豆傳媒</a></aside>`)
	if !foundRoot || len(categories) != 1 || categories[0].Name != "國產" {
		t.Fatalf("sidebar categories = %+v root=%v", categories, foundRoot)
	}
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
	cached := []nativeCategory{
		{Name: "全部"},
		{ID: "ai-main", Name: "AI視頻"},
		{ID: "jp-sub1", Name: "有碼"},
		{ID: "jp-main", Name: "日本AV"},
		{ID: "cn-main", Name: "中文AV"},
		{ID: "other-main", Name: "其他视频"},
		{ID: "amateur-main", Name: "业余拍摄"},
		{ID: "model-main", Name: "模特私拍"},
	}
	sanitized := sanitizeShiseCategories(cached)
	// Chen's real paths (2026-12-23) are authoritative: stale
	// cached segments never repoint them, removed mains drop.
	want := []nativeCategory{
		{Name: "全部"},
		{ID: "cat-jav", Name: "日本AV"},
		{ID: "cat-cn", Name: "國產"},
	}
	if !shiseCategoriesComplete(sanitized) {
		t.Fatal("menu with Chen's paths must be complete")
	}
	if len(sanitized) != len(want) {
		t.Fatalf("sanitized = %+v", sanitized)
	}
	for index := range want {
		if sanitized[index] != want[index] {
			t.Fatalf("sanitized %d = %+v, want %+v", index, sanitized[index], want[index])
		}
	}
	for index, path := range map[int]string{
		0: "https://tw.shise.me/videos/cat-jav.html",
		1: "https://tw.shise.me/videos/cat-cn.html",
	} {
		if got := shiseCatalogURL(shiseMainSegments[index], 1, ""); got != path {
			t.Fatalf("main %d url = %q, want %q", index, got, path)
		}
	}
	if got := shiseCatalogURL("", 1, ""); got != "https://tw.shise.me/videos.html" {
		t.Fatalf("全部 url = %q", got)
	}
}

func TestShiseCatalogURLsAndValidation(t *testing.T) {
	cases := map[string]string{
		shiseCatalogURL("", 1, ""):                          "https://tw.shise.me/videos.html",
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
	if !validNewSourceFilters(sourceShise,
		map[string]string{"sub-1": shiseSeedOptionID("麻豆傳媒")}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub-1": "tag-abc"}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub": "tag-abc"}) ||
		validNewSourceFilters(sourceShise,
			map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub-6": "tag-abc"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub": "../x"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sort": "hot"}) {
		t.Fatal("shise filter validation wrong")
	}
	// Seed panel exists before any harvest (provisional paths).
	if groups := shiseFilterGroups(""); len(groups) != 2 {
		t.Fatalf("seed groups before harvest = %+v", groups)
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
	// Chen's seed list is complete and ordered; AI視頻 nowhere.
	wantCounts := []int{2, 30}
	for index, seeds := range shiseSeedSubcategories {
		if len(seeds) != wantCounts[index] {
			t.Fatalf("seed group %d = %d options", index, len(seeds))
		}
		for _, name := range seeds {
			if strings.Contains(name, "AI") {
				t.Fatalf("AI seed offered: %q", name)
			}
		}
	}
	if shiseSeedSubcategories[0][0] != "無碼" ||
		shiseSeedSubcategories[1][0] != "麻豆傳媒" ||
		shiseSeedSubcategories[1][29] != "91茄子" {
		t.Fatal("seed order changed")
	}
	// No navigation yet: a prefixed tag link with a seed name
	// supplies that seed's path through the generic harvest,
	// while keyword search never becomes path evidence.
	harvestShiseSubcategories(
		`<a href="/videos/tag-aaa.html">麻豆傳媒</a>`+
			`<a href="/videos/keyword-abc.html">91茄子</a>`, "")
	if got := shiseSubcategorySelection(
		map[string]string{"sub-1": shiseSeedOptionID("麻豆傳媒")}); got != "tag-aaa" {
		t.Fatalf("tag-harvested selection = %q", got)
	}
	if _, unresolved, _ := shiseSubcategoryPick(
		map[string]string{"sub-1": shiseSeedOptionID("91茄子")}); unresolved != "91茄子" {
		t.Fatal("keyword link must not resolve a seed")
	}
	// The navigation's same-name entry wins over the earlier
	// tag fallback (own-main exact match first).
	harvestShiseSubcategories(
		`<nav><a href="/videos/cn-main.html">中文AV</a>`+
			`<a href="/videos/cn-sub1.html">麻豆傳媒</a></nav>`, "")
	if got := shiseSubcategorySelection(
		map[string]string{"sub-1": shiseSeedOptionID("麻豆傳媒")}); got != "cn-sub1" {
		t.Fatalf("nav selection = %q", got)
	}
	// A same-name entry inside the excluded AI section never
	// resolves a seed.
	resetShiseMenuCache(t)
	harvestShiseSubcategories(
		`<nav><a href="/videos/ai-main.html">AI视频</a>`+
			`<a href="/videos/ai-sub1.html">麻豆傳媒</a>`+
			`<a href="/videos/cn-main.html">中文AV</a></nav>`, "")
	if _, unresolved, _ := shiseSubcategoryPick(
		map[string]string{"sub-1": shiseSeedOptionID("麻豆傳媒")}); unresolved != "麻豆傳媒" {
		t.Fatal("AI-section entry must not resolve a seed")
	}
	// Looser alt matching （愛神 for 愛神傳媒） is accepted only
	// when exactly one harvested segment carries it.
	resetShiseMenuCache(t)
	harvestShiseSubcategories(
		`<nav><a href="/videos/cn-main.html">中文AV</a>`+
			`<a href="/videos/cn-a.html">愛神</a>`+
			`<a href="/videos/cn-b.html">愛神視頻</a></nav>`, "")
	if _, unresolved, _ := shiseSubcategoryPick(
		map[string]string{"sub-1": shiseSeedOptionID("愛神傳媒")}); unresolved != "愛神傳媒" {
		t.Fatal("ambiguous alt match must stay unresolved")
	}
	resetShiseMenuCache(t)
	harvestShiseSubcategories(
		`<nav><a href="/videos/cn-main.html">中文AV</a>`+
			`<a href="/videos/cn-a.html">愛神</a></nav>`, "")
	if got := shiseSubcategorySelection(
		map[string]string{"sub-1": shiseSeedOptionID("愛神傳媒")}); got != "cn-a" {
		t.Fatalf("unique alt selection = %q", got)
	}
}

// A seed pick really changes the catalog: the load re-reads
// the navigation, resolves the same-name segment and fetches
// that listing; a seed with no harvested path fails formally
// naming it instead of loading the parent catalog.
func TestShiseSeedPickLoadsSubcategoryCatalog(t *testing.T) {
	resetShiseMenuCache(t)
	var paths []string
	upstream := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch r.URL.Path {
			case "/":
				_, _ = w.Write([]byte(`<header><nav>` +
					`<a href="/videos.html">全部影片</a>` +
					`<a href="/videos/cn-main.html">中文AV</a>` +
					`<a href="/videos/cn-sub1.html">麻豆傳媒</a>` +
					`</nav></header>`))
			case "/videos/cn-sub1.html":
				_, _ = w.Write([]byte(`<div class="videos">` +
					`<div class="item"><a href="/video/id-aaaaaaaaaaaaaaaa.html" title="麻豆作品">` +
					`<div class="img" style="background-image:url(https://img.example/a.jpg)"></div>` +
					`</a></div></div>`))
			default:
				_, _ = w.Write([]byte(`<html><body>empty</body></html>`))
			}
		}))
	defer upstream.Close()
	originalBase := shiseBaseURL
	shiseBaseURL = upstream.URL
	t.Cleanup(func() { shiseBaseURL = originalBase })
	cfg := defaultConfig()
	cfg.Retries = 1
	downloader := &Downloader{client: upstream.Client(), cfg: cfg,
		providerHosts: map[string]string{}, proxyRouter: &proxyRouter{},
		limiter: newRequestLimiter(3, 0)}
	items, _, err := downloader.fetchNewSourceCatalogFiltered(
		context.Background(), sourceShise, 1, "", "",
		map[string]string{"sub-1": shiseSeedOptionID("麻豆傳媒")})
	if err != nil || len(items) != 1 || items[0].Title != "麻豆作品" {
		t.Fatalf("seed catalog items=%+v err=%v paths=%v", items, err, paths)
	}
	found := false
	for _, path := range paths {
		if path == "/videos/cn-sub1.html" {
			found = true
		}
	}
	if !found {
		t.Fatalf("subcategory listing never fetched: %v", paths)
	}
	// Unharvested seed: formal error naming it, no parent load.
	paths = nil
	_, _, err = downloader.fetchNewSourceCatalogFiltered(
		context.Background(), sourceShise, 1, "cn-main", "",
		map[string]string{"sub-1": shiseSeedOptionID("91茄子")})
	if err == nil || !strings.Contains(err.Error(), "91茄子") {
		t.Fatalf("unresolved seed err = %v paths=%v", err, paths)
	}
	// Harvest reads (home/root/parent listing) are expected;
	// the formal error above proves none was served as the
	// catalog result for the unresolved seed.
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

// Chen's device showed only 全部+日本AV under the old spec;
// chips now always display 日本AV/國產 with Chen's real paths,
// and a cached partial/old menu never freezes or resurrects
// removed mains.
func TestShisePartialNavHarvestAndCache(t *testing.T) {
	resetShiseMenuCache(t)
	headerOnly := `<header><nav><a href="/videos.html">全部影片</a>` +
		`<a href="/videos/jp-main.html">日本AV</a></nav></header>`
	menu := parseShiseMenu(headerOnly)
	chips := menu.chipCategories()
	if len(chips) != 2 || chips[0].ID != "cat-jav" ||
		chips[1].ID != "cat-cn" {
		t.Fatalf("real-path chips = %+v", chips)
	}
	if groups := shiseFilterGroups("cat-cn"); len(groups) != 1 ||
		groups[0].ID != "sub-1" || len(groups[0].Options) != 31 {
		t.Fatalf("cat-cn groups = %+v", groups)
	}
	if groups := shiseFilterGroups("cat-jav"); len(groups) != 1 ||
		groups[0].ID != "sub-0" || len(groups[0].Options) != 3 {
		t.Fatalf("cat-jav groups = %+v", groups)
	}
	if !validNativeCategory(sourceShise, shiseSeedMainID(0)) ||
		validNativeCategory(sourceShise, "seed-main:9") ||
		validNativeCategory(sourceShise, "seed-main:x") {
		t.Fatal("seed main category validation wrong")
	}
	resetShiseMenuCache(t)
	var paths []string
	upstream := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch r.URL.Path {
			case "/":
				_, _ = w.Write([]byte(headerOnly))
			default:
				_, _ = w.Write([]byte(`<html><body>empty</body></html>`))
			}
		}))
	defer upstream.Close()
	originalBase := shiseBaseURL
	shiseBaseURL = upstream.URL
	t.Cleanup(func() { shiseBaseURL = originalBase })
	cfg := defaultConfig()
	cfg.Retries = 1
	downloader := &Downloader{client: upstream.Client(), cfg: cfg,
		providerHosts: map[string]string{}, proxyRouter: &proxyRouter{},
		limiter: newRequestLimiter(3, 0)}
	fetched, err := downloader.fetchShiseCategories(context.Background())
	if err != nil || len(fetched) != 2 || fetched[0].ID != "cat-jav" ||
		fetched[1].ID != "cat-cn" || !shiseCategoriesComplete(fetched) {
		t.Fatalf("fetched = %+v err=%v paths=%v", fetched, err, paths)
	}
	// Cached old menu sanitizes to 全部+日本AV+國產.
	resetShiseMenuCache(t)
	engine := &nativeEngine{
		directory:  t.TempDir(),
		downloader: downloader,
		categoryOptions: map[string][]nativeCategory{
			sourceShise: {{Name: "全部"}, {ID: "jp-main", Name: "日本AV"},
				{ID: "series-60192e83c9e05", Name: "其他影片"}},
		},
	}
	all, err := engine.nativeCategories(context.Background(), sourceShise, false)
	if err != nil || len(all) != 3 || all[0].Name != "全部" ||
		all[1].ID != "cat-jav" || all[2].ID != "cat-cn" {
		t.Fatalf("categories after old cache = %+v err=%v", all, err)
	}
	paths = nil
	all, err = engine.nativeCategories(context.Background(), sourceShise, false)
	if err != nil || len(all) != 3 || len(paths) != 0 {
		t.Fatalf("cached complete categories = %+v err=%v paths=%v", all, err, paths)
	}
	// Seed main ids resolve to Chen's real paths, no harvest.
	resetShiseMenuCache(t)
	for index, want := range map[int]string{0: "cat-jav", 1: "cat-cn"} {
		segment, err := downloader.resolveShiseMainCategory(
			context.Background(), shiseSeedMainID(index))
		if err != nil || segment != want {
			t.Fatalf("seed main %d resolve = %q err=%v", index, segment, err)
		}
	}
}

// Chen 2026-12-23: 素人洩露 could not open its catalog under
// the harvested name; the real site path xs-208 is fixed and
// a stored old-name pick follows the rename.
func TestShiseSurenXieluFixedSegment(t *testing.T) {
	resetShiseMenuCache(t)
	if got := resolveShiseSeedSegment(1, "素人洩露"); got != "xs-208" {
		t.Fatalf("素人洩露 segment = %q, want xs-208", got)
	}
	if name, ok := shiseSeedName(1, shiseSeedOptionID("素人泄密")); !ok ||
		name != "素人洩露" {
		t.Fatalf("old-name pick = %q ok=%v", name, ok)
	}
}

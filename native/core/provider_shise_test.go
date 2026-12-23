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
		<a href="/videos/cn-sub3.html">糖心vlog</a>
		<a href="/videos/model-main.html">模特私拍</a>
		<a href="/videos/model-sub1.html">私拍甲</a>
		<a href="/videos/model-sub2.html">PANS视频</a>
		<a href="/videos/amateur-main.html">业余拍摄</a>
		<a href="/videos/amateur-sub1.html">偷拍</a>
		<a href="/videos/amateur-sub2.html">探花现场</a>
		<a href="/videos/movie-main.html">情色电影</a>
		<a href="/videos/movie-sub1.html">华语电影</a>
		<a href="/videos/movie-sub2.html">日韩电影</a>
		<a href="/videos/movie-sub3.html">欧美电影</a>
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
	// 全部 offers Chen's five seed groups in his order (其他影片
	// has none), options exactly his list — harvested extras
	// （國產自拍/私拍甲/偷拍/其他甲） and the AI section never
	// become options.
	groups := newSourceFilterGroups(sourceShise, "")
	wantCounts := []int{33, 3, 10, 2, 3}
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
	// A main chip offers only its own group; 其他影片 offers
	// none; a harvested subcategory category offers its seed
	// parent group.
	if groups := newSourceFilterGroups(sourceShise, "jp-main"); len(groups) != 1 ||
		groups[0].ID != "sub-1" {
		t.Fatalf("jp groups = %+v", groups)
	}
	if groups := newSourceFilterGroups(sourceShise, "other-main"); len(groups) != 0 {
		t.Fatalf("other groups = %+v", groups)
	}
	if groups := newSourceFilterGroups(sourceShise, "cn-sub1"); len(groups) != 1 ||
		groups[0].ID != "sub-0" {
		t.Fatalf("cn-sub groups = %+v", groups)
	}
	// Seed picks validate only in their own group; AI segment
	// picks never validate; a legacy generic pick is accepted
	// but ignored so it cannot filter invisibly.
	if !validNewSourceFilters(sourceShise,
		map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")}) ||
		validNewSourceFilters(sourceShise,
			map[string]string{"sub-1": shiseSeedOptionID("麻豆傳媒")}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub-1": "ai-main"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub-6": "jp-sub1"}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub": "ai-sub1"}) {
		t.Fatal("shise filter validation wrong after harvest")
	}
	// Seed picks resolve to the harvested same-name segment:
	// exact （麻豆傳媒）, case/space-folded （糖心 Vlog), simplified
	// site labels (PANS视频/探花现场/华语电影） and the site's
	// shorter Japanese labels （有碼/無碼 for 有碼 AV/無碼 AV).
	for _, tc := range []struct{ group, name, want string }{
		{"sub-0", "麻豆傳媒", "cn-sub1"},
		{"sub-0", "糖心 Vlog", "cn-sub3"},
		{"sub-1", "有碼 AV", "jp-sub1"},
		{"sub-1", "無碼 AV", "jp-sub2"},
		{"sub-2", "PANS 視頻", "model-sub2"},
		{"sub-3", "探花現場", "amateur-sub2"},
		{"sub-4", "華語電影", "movie-sub1"},
		{"sub-4", "歐美電影", "movie-sub3"},
	} {
		filters := map[string]string{tc.group: shiseSeedOptionID(tc.name)}
		if got := shiseSubcategorySelection(filters); got != tc.want {
			t.Fatalf("selection %v = %q, want %q", filters, got, tc.want)
		}
	}
	// An unharvested seed stays unresolved (provisional), never
	// a guessed segment or the parent catalog.
	if segment, unresolved, mainIndex := shiseSubcategoryPick(
		map[string]string{"sub-0": shiseSeedOptionID("思春社")}); segment != "" ||
		unresolved != "思春社" || mainIndex != 0 {
		t.Fatalf("unresolved pick = %q %q %d", segment, unresolved, mainIndex)
	}
	if got := shiseSubcategorySelection(map[string]string{"sub": "ai-sub1"}); got != "" {
		t.Fatalf("legacy generic selection = %q", got)
	}
	// Category-aware: a 中文AV seed pick applies under 全部 and
	// 中文AV, never hijacks 日本AV or 其他影片 catalogs.
	cnPick := map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")}
	if segment, _, _ := shiseSubcategoryPickFor("cn-main", cnPick); segment != "cn-sub1" {
		t.Fatalf("cn-main pick = %q", segment)
	}
	for _, category := range []string{"jp-main", "other-main"} {
		if segment, unresolved, _ := shiseSubcategoryPickFor(category, cnPick); segment != "" ||
			unresolved != "" {
			t.Fatalf("%s hijacked by cn pick: %q %q", category, segment, unresolved)
		}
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
	// Chen's five real paths (2026-12-23) are authoritative:
	// stale cached segments never repoint them and mains the
	// persisted menu never recorded （模特私拍/情色電影） carry
	// them too, never a provisional seed id. 日本AV keeps
	// its recorded harvested segment.
	want := []nativeCategory{
		{Name: "全部"},
		{ID: "cat-cn", Name: "中文AV"},
		{ID: "jp-main", Name: "日本AV"},
		{ID: "series-6030196781d85", Name: "模特私拍"},
		{ID: "series-617d3e7acdcc8", Name: "業餘拍攝"},
		{ID: "series-61c4d9b653b6d", Name: "情色電影"},
		{ID: "series-60192e83c9e05", Name: "其他影片"},
	}
	if !shiseCategoriesComplete(sanitized) {
		t.Fatal("menu with Chen's paths + harvested 日本AV must be complete")
	}
	// The frozen partial menu from Chen's device （全部+日本AV
	// only) sanitizes to the same six real-path chips.
	partial := sanitizeShiseCategories([]nativeCategory{
		{Name: "全部"}, {ID: "jp-main", Name: "日本AV"},
	})
	if len(partial) != 7 || partial[1].ID != "cat-cn" ||
		partial[2].ID != "jp-main" ||
		partial[6].ID != "series-60192e83c9e05" {
		t.Fatalf("partial sanitized = %+v", partial)
	}
	// Without a recorded 日本AV segment only 日本AV stays
	// provisional; the five fixed mains are already real.
	noJP := sanitizeShiseCategories([]nativeCategory{{Name: "全部"}})
	if noJP[1].ID != "cat-cn" || noJP[2].ID != shiseSeedMainID(1) ||
		shiseCategoriesComplete(noJP) {
		t.Fatalf("no-JP sanitized = %+v", noJP)
	}
	// Tapping a fixed main reads exactly Chen's path.
	for index, path := range map[int]string{
		0: "https://tw.shise.me/videos/cat-cn.html",
		2: "https://tw.shise.me/videos/series-6030196781d85.html",
		3: "https://tw.shise.me/videos/series-617d3e7acdcc8.html",
		4: "https://tw.shise.me/videos/series-61c4d9b653b6d.html",
		5: "https://tw.shise.me/videos/series-60192e83c9e05.html",
	} {
		if got := shiseCatalogURL(shiseMainSegments[index], 1, ""); got != path {
			t.Fatalf("main %d url = %q, want %q", index, got, path)
		}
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
	if !validNewSourceFilters(sourceShise,
		map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub-0": "tag-abc"}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub": "tag-abc"}) ||
		!validNewSourceFilters(sourceShise, map[string]string{"sub-5": "tag-abc"}) ||
		validNewSourceFilters(sourceShise,
			map[string]string{"sub-5": shiseSeedOptionID("麻豆傳媒")}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub-6": "tag-abc"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sub": "../x"}) ||
		validNewSourceFilters(sourceShise, map[string]string{"sort": "hot"}) {
		t.Fatal("shise filter validation wrong")
	}
	// Seed panel exists before any harvest (provisional paths),
	// and 其他影片 never gets a group.
	if groups := shiseFilterGroups(""); len(groups) != 5 {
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
	wantCounts := []int{33, 3, 10, 2, 3, 0}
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
	if shiseSeedSubcategories[0][0] != "麻豆傳媒" ||
		shiseSeedSubcategories[0][32] != "思春社" ||
		shiseSeedSubcategories[4][2] != "歐美電影" {
		t.Fatal("seed order changed")
	}
	// No navigation yet: a prefixed tag link with a seed name
	// supplies that seed's path through the generic harvest,
	// while keyword search never becomes path evidence.
	harvestShiseSubcategories(
		`<a href="/videos/tag-aaa.html">麻豆傳媒</a>`+
			`<a href="/videos/keyword-abc.html">思春社</a>`, "")
	if got := shiseSubcategorySelection(
		map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")}); got != "tag-aaa" {
		t.Fatalf("tag-harvested selection = %q", got)
	}
	if _, unresolved, _ := shiseSubcategoryPick(
		map[string]string{"sub-0": shiseSeedOptionID("思春社")}); unresolved != "思春社" {
		t.Fatal("keyword link must not resolve a seed")
	}
	// The navigation's same-name entry wins over the earlier
	// tag fallback (own-main exact match first).
	harvestShiseSubcategories(
		`<nav><a href="/videos/cn-main.html">中文AV</a>`+
			`<a href="/videos/cn-sub1.html">麻豆傳媒</a></nav>`, "")
	if got := shiseSubcategorySelection(
		map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")}); got != "cn-sub1" {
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
		map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")}); unresolved != "麻豆傳媒" {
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
		map[string]string{"sub-0": shiseSeedOptionID("愛神傳媒")}); unresolved != "愛神傳媒" {
		t.Fatal("ambiguous alt match must stay unresolved")
	}
	resetShiseMenuCache(t)
	harvestShiseSubcategories(
		`<nav><a href="/videos/cn-main.html">中文AV</a>`+
			`<a href="/videos/cn-a.html">愛神</a></nav>`, "")
	if got := shiseSubcategorySelection(
		map[string]string{"sub-0": shiseSeedOptionID("愛神傳媒")}); got != "cn-a" {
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
		map[string]string{"sub-0": shiseSeedOptionID("麻豆傳媒")})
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
		map[string]string{"sub-0": shiseSeedOptionID("思春社")})
	if err == nil || !strings.Contains(err.Error(), "思春社") {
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

// Chen's device showed only 全部+日本AV: the header menu
// carried one main and the rest lived outside nav/header,
// and the partial menu was then served from cache forever.
// The parse merges nav with the whole document, the fetch
// re-reads root/main listings while mains are missing, six
// chips always display (seed id while a segment is
// unharvested), and a cached partial menu never freezes.
func TestShisePartialNavHarvestAndCache(t *testing.T) {
	resetShiseMenuCache(t)
	headerOnly := `<header><nav><a href="/videos.html">全部影片</a>` +
		`<a href="/videos/jp-main.html">日本AV</a></nav></header>`
	sidebar := `<aside>` +
		`<a href="/videos/cn-main.html">中文AV</a>` +
		`<a href="/videos/cn-sub1.html">麻豆傳媒</a>` +
		`<a href="/videos/model-main.html">模特私拍</a>` +
		`<a href="/videos/amateur-main.html">業餘拍攝</a>` +
		`<a href="/videos/movie-main.html">情色電影</a>` +
		`<a href="/videos/other-main.html">其他影片</a></aside>`
	// Sidebar on the same page: nav+document merge finds all six.
	categories, _ := parseShiseNavCategories(headerOnly + sidebar)
	if len(categories) != 6 || categories[0].ID != "cn-main" ||
		categories[1].ID != "jp-main" || categories[5].ID != "other-main" {
		t.Fatalf("merged categories = %+v", categories)
	}
	// Header-only page alone: one harvested main （日本AV）,
	// chip row displays all six — Chen's five real paths
	// plus the harvested 日本AV, no seed id anywhere.
	menu := parseShiseMenu(headerOnly)
	chips := menu.chipCategories()
	if len(chips) != 6 || chips[1].ID != "jp-main" ||
		chips[0].ID != "cat-cn" ||
		chips[5].ID != "series-60192e83c9e05" {
		t.Fatalf("real-path chips = %+v", chips)
	}
	// A fixed main segment offers only its own panel group;
	// 其他影片 offers none.
	if groups := shiseFilterGroups("cat-cn"); len(groups) != 1 ||
		groups[0].ID != "sub-0" || len(groups[0].Options) != 34 {
		t.Fatalf("cat-cn groups = %+v", groups)
	}
	if groups := shiseFilterGroups("series-60192e83c9e05"); len(groups) != 0 {
		t.Fatalf("other-main groups = %+v", groups)
	}
	if !validNativeCategory(sourceShise, shiseSeedMainID(0)) ||
		validNativeCategory(sourceShise, "seed-main:9") ||
		validNativeCategory(sourceShise, "seed-main:x") {
		t.Fatal("seed main category validation wrong")
	}
	// Seed main offers only its own panel group; 其他影片 none.
	if groups := shiseFilterGroups(shiseSeedMainID(0)); len(groups) != 1 ||
		groups[0].ID != "sub-0" || len(groups[0].Options) != 34 {
		t.Fatalf("seed main groups = %+v", groups)
	}
	if groups := shiseFilterGroups(shiseSeedMainID(5)); len(groups) != 0 {
		t.Fatalf("seed other groups = %+v", groups)
	}

	// Fetch: homepage header-only already completes the six
	// (Chen's five real paths + harvested 日本AV).
	resetShiseMenuCache(t)
	var paths []string
	upstream := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch r.URL.Path {
			case "/":
				_, _ = w.Write([]byte(headerOnly))
			case "/videos/1.html":
				_, _ = w.Write([]byte(headerOnly + sidebar))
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
	if err != nil || len(fetched) != 6 || fetched[0].ID != "cat-cn" ||
		fetched[1].ID != "jp-main" || !shiseCategoriesComplete(fetched) {
		t.Fatalf("fetched = %+v err=%v paths=%v", fetched, err, paths)
	}

	// Cached partial menu （全部+日本AV） sanitizes to all six
	// real-path chips instead of freezing at two.
	resetShiseMenuCache(t)
	engine := &nativeEngine{
		directory:  t.TempDir(),
		downloader: downloader,
		categoryOptions: map[string][]nativeCategory{
			sourceShise: {{Name: "全部"}, {ID: "jp-main", Name: "日本AV"}},
		},
	}
	all, err := engine.nativeCategories(context.Background(), sourceShise, false)
	if err != nil || len(all) != 7 || all[0].Name != "全部" ||
		all[1].ID != "cat-cn" || all[2].ID != "jp-main" ||
		all[6].ID != "series-60192e83c9e05" {
		t.Fatalf("categories after partial cache = %+v err=%v", all, err)
	}
	// Complete menu is then served from cache with no fetch.
	paths = nil
	all, err = engine.nativeCategories(context.Background(), sourceShise, false)
	if err != nil || len(all) != 7 || len(paths) != 0 {
		t.Fatalf("cached complete categories = %+v err=%v paths=%v", all, err, paths)
	}

	// A fixed main's seed id resolves to Chen's real path
	// with no harvest at all; 日本AV's seed id resolves
	// through the harvest, and an unharvestable 日本AV fails
	// formally naming it.
	resetShiseMenuCache(t)
	segment, err := downloader.resolveShiseMainCategory(
		context.Background(), shiseSeedMainID(2))
	if err != nil || segment != "series-6030196781d85" {
		t.Fatalf("fixed main resolve = %q err=%v", segment, err)
	}
	resetShiseMenuCache(t)
	segment, err = downloader.resolveShiseMainCategory(
		context.Background(), shiseSeedMainID(1))
	if err != nil || segment != "jp-main" {
		t.Fatalf("seed 日本AV resolve = %q err=%v", segment, err)
	}
	resetShiseMenuCache(t)
	shiseBaseURL = "http://127.0.0.1:1"
	if _, err := downloader.resolveShiseMainCategory(
		context.Background(), shiseSeedMainID(1)); err == nil ||
		!strings.Contains(err.Error(), "日本AV") {
		t.Fatalf("unharvestable seed 日本AV err = %v", err)
	}
}

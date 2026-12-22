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

func TestShiseNavCategoriesSiteOrder(t *testing.T) {
	body := `<header><nav>
		<a href="/">首頁</a>
		<a href="/videos.html">成人影片</a>
		<a href="/videos/series-69f3977abc9f7.html">AI短劇</a>
		<a href="/photos.html">情色套圖</a>
		<a href="/fictions.html">成人小說</a>
		<a href="/videos/tag-abc.html">標籤甲</a>
		<a href="https://example.com/videos/evil.html">外部</a>
		<a href="/videos/keyword-test.html">搜尋</a>
		<a href="/videos/2.html">2</a>
		<a href="/videos/series-69f3977abc9f7.html">重複</a>
	</nav></header>
	<div class="videos"><a href="/videos/footer-only.html">頁尾分類</a></div>`
	categories, foundRoot := parseShiseNavCategories(body)
	if !foundRoot {
		t.Fatal("videos root not detected")
	}
	if len(categories) != 2 ||
		categories[0].ID != "series-69f3977abc9f7" ||
		categories[0].Name != "AI短劇" ||
		categories[1].ID != "tag-abc" || categories[1].Name != "標籤甲" {
		t.Fatalf("categories = %+v", categories)
	}
	// No nav region: whole-document fallback, same rules.
	categories, foundRoot = parseShiseNavCategories(
		`<a href="/videos.html">影片</a><a href="/videos/series-aa11.html">系列</a>`)
	if !foundRoot || len(categories) != 1 || categories[0].ID != "series-aa11" {
		t.Fatalf("fallback categories = %+v root=%v", categories, foundRoot)
	}
	// Verification-wall body yields nothing (formal failure path).
	categories, foundRoot = parseShiseNavCategories(
		`<html><title>Just a moment...</title></html>`)
	if len(categories) != 0 || foundRoot {
		t.Fatalf("wall body parsed categories %+v", categories)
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
	if !validNewSourceFilters(sourceShise, map[string]string{"sub": "tag-abc"}) ||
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
	shiseSubMu.Lock()
	shiseMainSegs = map[string]bool{"series-main1": true}
	shiseSubCache = nil
	shiseSubMu.Unlock()
	harvestShiseSubcategories(
		`<a href="/videos/series-main1.html">主分類</a>` +
			`<a href="/videos/tag-xyz.html">子分類甲</a>` +
			`<a href="/videos/keyword-abc.html">搜尋</a>`)
	groups := shiseFilterGroups()
	if len(groups) != 1 || groups[0].ID != "sub" ||
		len(groups[0].Options) != 2 ||
		groups[0].Options[1].ID != "tag-xyz" ||
		groups[0].Options[1].Name != "子分類甲" {
		t.Fatalf("groups = %+v", groups)
	}
	if got := newSourceFilterGroups(sourceShise, ""); len(got) != 1 {
		t.Fatalf("filter groups = %+v", got)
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

package core

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func adultCategoryURLMust(source, category string) string {
	address, err := adultCategoryURL(source, category)
	if err != nil {
		return ""
	}
	return address
}

func TestAdultProviderRegistrationAndCategories(t *testing.T) {
	for _, input := range []string{"missav.ws", "www.missav.ai"} {
		if got := canonicalProviderSource(input); got != sourceMissAV {
			t.Fatalf("canonicalProviderSource(%q) = %q", input, got)
		}
		if !isHuangguoProviderSource(sourceMissAV) {
			t.Fatal("MissAV is not registered")
		}
		if got := providerSourceForURL("https://" + input + "/"); got != sourceMissAV {
			t.Fatalf("providerSourceForURL(%q) = %q", input, got)
		}
	}
	if got := providerSourceForURL("https://missav.live/"); got != sourceMissAV {
		t.Fatalf("current MissAV domain = %q", got)
	}
	if got := canonicalProviderSource("supjav"); got != sourceSupJav {
		t.Fatalf("canonicalProviderSource(%q) = %q, want SupJav identity retained for legacy records", "supjav", got)
	}
	if got := providerSourceForURL("https://supjav.blog/"); got != sourceSupJav {
		t.Fatalf("providerSourceForURL(%q) = %q, want SupJav", "https://supjav.blog/", got)
	}
	if got := providerSourceForURL("https://supjav.com/"); got != sourceSupJav {
		t.Fatalf("legacy SupJav bookmark host = %q, want %q", got, sourceSupJav)
	}
	if got := providerSourceForURL("https://lk1.supremejav.com/"); got != sourceSupJav {
		t.Fatalf("legacy SupJav media host = %q, want %q", got, sourceSupJav)
	}
	if got := (&Downloader{cfg: defaultConfig()}).providerBaseURL(sourceSupJav); got != supjavBaseURL {
		t.Fatalf("SupJav default site changed to a legacy host: %q", got)
	}
	if !validNativeCategory(sourceMissAV, "") || !validAdultProviderCategory(sourceMissAV, "") ||
		validAdultProviderCategory(sourceMissAV, "../bad") {
		t.Fatal("MissAV category validation changed")
	}
	if len(adultProviderCategories(sourceMissAV)) == 0 {
		t.Fatal("MissAV categories are missing")
	}
}

func TestAdultMissAVDynamicGenreParser(t *testing.T) {
	body := `<nav>
		<a href="/cn/genres/chinese-subtitle">中文字幕類</a>
		<a href="/dm298/cn/genres/uncensored-leak">無碼流出</a>
		<a href="/cn/genres/chinese-subtitle">中文字幕</a>
		<a href="/cn/videos/not-a-genre">不應收錄</a>
		<a href="https://evil.example/cn/genres/fake">外站分類</a>
	</nav>`
	got := adultParseMissAVCategories(body, missAVBaseURL)
	if len(got) != 2 {
		t.Fatalf("MissAV genres = %#v, want two trusted categories", got)
	}
	byID := map[string]string{}
	for _, category := range got {
		byID[category.ID] = category.Name
	}
	if byID["chinese-subtitle"] != "中文字幕" || byID["uncensored-leak"] != "無碼流出" {
		t.Fatalf("MissAV dynamic genres = %#v", byID)
	}
}

func TestAdultProviderDramaIDsAndDetailURLs(t *testing.T) {
	missav := providerDramaID(sourceMissAV, "sone-543")
	source, sourceID, ok := splitProviderDramaID(missav)
	if !ok || source != sourceMissAV || sourceID != "sone-543" {
		t.Fatalf("split MISS AV ID = %q/%q/%v", source, sourceID, ok)
	}
	if got := adultDetailURL(sourceMissAV, "sone-543"); got != "https://missav.live/cn/sone-543" {
		t.Fatalf("MISS AV detail URL = %q", got)
	}
	if got := adultCategoryURLMust(sourceMissAV, "vr"); got != "https://missav.live/cn/genres/vr" {
		t.Fatalf("MISS AV genre URL = %q", got)
	}
	if adultDetailURL(sourceMissAV, "today-hot") != "" {
		t.Fatal("adult detail URL builder accepted a category")
	}
}

func TestAdultCardParsingAndLazyCoverFallback(t *testing.T) {
	missav := "<div class=\"thumbnail group\"><a href=\"/cn/sone-543\"><img data-src=\"/covers/sample.webp\" alt=\"SAMPLE-543\"></a><div class=\"my-2\">SAMPLE-543</div></div>"
	items := adultParseCards(missav, missAVBaseURL, sourceMissAV)
	if len(items) != 1 {
		t.Fatalf("MISS AV cards = %d, want 1", len(items))
	}
	if items[0].ID != providerDramaID(sourceMissAV, "sone-543") ||
		items[0].Title != "SAMPLE-543" ||
		items[0].Cover != "https://missav.live/covers/sample.webp" {
		t.Fatalf("unexpected MISS AV card: %#v", items[0])
	}
}

func TestAdultMissAVPosterSelectionSkipsFlagsAndSiteLogos(t *testing.T) {
	base := adultProviderBaseURL(sourceMissAV)
	body := `<div class="thumbnail">
		<img class="country-flag" src="/images/flags/china-flag.png" alt="China flag" width="32" height="20">
		<img class="site-logo" src="/images/d-tv-logo.webp" alt="site logo" width="120" height="32">
		<a href="/cn/sone-543" title="SAMPLE-543">
			<img class="poster" data-src="/covers/sample.webp" alt="video poster" width="225" height="338">
		</a>
	</div>`
	items := adultParseCards(body, base, sourceMissAV)
	if len(items) != 1 {
		t.Fatalf("MissAV cards = %d, want 1", len(items))
	}
	want := strings.TrimRight(base, "/") + "/covers/sample.webp"
	if items[0].Cover != want {
		t.Fatalf("MissAV selected a flag/logo instead of the poster: got %q want %q", items[0].Cover, want)
	}
}

func TestAdultImageCandidatesPreferPortraitPosterOverWideArtwork(t *testing.T) {
	base := adultProviderBaseURL(sourceMissAV)
	body := `<div>
		<img class="backdrop" src="/images/wide-art.webp" width="640" height="360">
		<img class="poster" data-src="/images/real-poster.webp" width="225" height="338">
	</div>`
	covers := adultImageCandidates(body, base, sourceMissAV)
	want := strings.TrimRight(base, "/") + "/images/real-poster.webp"
	if len(covers) != 1 || covers[0] != want {
		t.Fatalf("poster ranking = %v, want only the valid portrait poster %q", covers, want)
	}
}

func TestAdultMissAVDetailPathParserRejectsNonVideoRoutes(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{path: "/cn/sone-543", want: "sone-543"},
		{path: "/dm298/cn/sone-543", want: "sone-543"},
		{path: "/cn/genres/uncensored-leak"},
		{path: "/dm298/cn/genres/uncensored-leak"},
		{path: "/cn/search/sample"},
		{path: "/cn/sone-543/extra"},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			got, _ := adultSourceIDFromHref(test.path, missAVBaseURL, sourceMissAV)
			if got != test.want {
				t.Fatalf("adultSourceIDFromHref(%q) = %q, want %q", test.path, got, test.want)
			}
		})
	}
}

func TestAdultMissAVCardParserFallsBackWhenCardClassesChange(t *testing.T) {
	body := `<section class="catalog-grid">
		<article class="video-tile">
			<a href="/dm298/cn/sone-543">
				<img src="/covers/placeholder.jpg" data-original="/covers/real-poster.webp" alt="SAMPLE-543">
			</a>
		</article>
		<a href="/cn/genres/uncensored-leak">分類導覽</a>
	</section>`
	items := adultParseCards(body, missAVBaseURL, sourceMissAV)
	if len(items) != 1 {
		t.Fatalf("MissAV flexible card parser returned %d items, want one: %#v", len(items), items)
	}
	if items[0].SourceID != "sone-543" || items[0].Title != "SAMPLE-543" {
		t.Fatalf("unexpected flexible MissAV card: %#v", items[0])
	}
	if items[0].Cover != "https://missav.live/covers/real-poster.webp" {
		t.Fatalf("lazy poster candidate = %q, want original artwork URL", items[0].Cover)
	}
}

func TestAdultMissAVCardParserAcceptsBackgroundAndLazyImageAttributes(t *testing.T) {
	body := `<article class="item">
		<a href="/cn/abc-123"><span class="poster" data-bg="/covers/background.jpg"></span></a>
		<h3>ABC-123 title</h3>
	</article>
	<article class="item">
		<a href="/cn/def-456"><img src="/covers/blank.gif" data-lazy-src="/covers/lazy.jpg" alt="DEF-456"></a>
	</article>`
	items := adultParseCards(body, missAVBaseURL, sourceMissAV)
	if len(items) != 2 {
		t.Fatalf("MissAV image-attribute parser returned %d items, want two: %#v", len(items), items)
	}
	if items[0].Cover != "https://missav.live/covers/background.jpg" {
		t.Fatalf("background poster = %q", items[0].Cover)
	}
	if items[1].Cover != "https://missav.live/covers/lazy.jpg" {
		t.Fatalf("lazy poster = %q", items[1].Cover)
	}
}

func TestAdultMissAVPaginationFallsBackToFullPageCardCount(t *testing.T) {
	if !adultCatalogHasMorePages("<html></html>", 1, 20) {
		t.Fatal("a full MissAV catalogue page should keep pagination available when links are missing")
	}
	if adultCatalogHasMorePages("<html></html>", 1, 19) {
		t.Fatal("a short final MissAV page without a paginator should close")
	}
}

func TestAdultMissAVPaginationUsesPublishedPageLinks(t *testing.T) {
	tests := []struct {
		name string
		body string
		page int
		want bool
	}{
		{
			name: "next page remains available with fewer than twenty cards",
			body: `<nav><a href="/cn/new?page=1">1</a><a href="/cn/new?page=2">2</a></nav>`,
			page: 1,
			want: true,
		},
		{
			name: "search pagination recognizes a later page",
			body: `<nav><a href="/cn/search/test?page=3">3</a></nav>`,
			page: 2,
			want: true,
		},
		{
			name: "last advertised page closes pagination",
			body: `<nav><a href="/cn/new?page=1">1</a><a href="/cn/new?page=2">2</a></nav>`,
			page: 2,
			want: false,
		},
		{
			name: "genre links without a page number do not extend pagination",
			body: `<nav><a href="/cn/genres/uncensored">分類</a><a href="/cn/new">最新</a></nav>`,
			page: 1,
			want: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := adultHasMorePages(test.body, test.page); got != test.want {
				t.Fatalf("adultHasMorePages(page=%d) = %v, want %v", test.page, got, test.want)
			}
		})
	}
}

func TestAdultMissAVCardParserKeepsMoreThanOneHundredEntries(t *testing.T) {
	var body strings.Builder
	for index := 0; index < 125; index++ {
		slug := fmt.Sprintf("sample-%03d", index)
		fmt.Fprintf(&body,
			`<div class="thumbnail group"><a href="/cn/%s"><img data-src="/covers/%s.webp" alt="%s"></a><div class="my-2">%s</div></div>`,
			slug, slug, slug, slug,
		)
	}
	items := adultParseCards(body.String(), missAVBaseURL, sourceMissAV)
	if len(items) != 125 {
		t.Fatalf("MISS AV parser returned %d cards, want all 125", len(items))
	}
	if items[124].SourceID != "sample-124" {
		t.Fatalf("last parsed card = %q, want sample-124", items[124].SourceID)
	}
}

func TestAdultPackerBase62AlphabetBound(t *testing.T) {
	if got := adultEncodeBase(61, 62); got != "Z" {
		t.Fatalf("base-62 digit 61 = %q, want Z", got)
	}
	packedWithUnsupportedRadix := "eval(function(p,a,c,k,e,d){return p;}('0',64,1,'x'.split('|'))"
	if got := adultUnpackPacker(packedWithUnsupportedRadix); got != "" {
		t.Fatalf("base-64 Packer payload should be rejected, got %q", got)
	}
}

func TestAdultPlaybackURLsResolveRelativeToTheActualPlayerPage(t *testing.T) {
	got := adultFindM3U8(
		"<script>var player={source:'/media/master.m3u8?token=abc'};</script>",
		"https://missav.live/cn/simw-014",
	)
	if got != "https://missav.live/media/master.m3u8?token=abc" {
		t.Fatalf("relative player URL = %q", got)
	}
	if got := adultFindM3U8("<script>source='https://cdn.example/master.m3u8'</script>"); got != "https://cdn.example/master.m3u8" {
		t.Fatalf("absolute player URL without a page base = %q", got)
	}
}

func TestAdultMissAVPrefersCurrentSurritPlaylist(t *testing.T) {
	body := `<script>const playlist = "https://surrit.com/01234567-89ab-cdef-0123-456789abcdef/playlist.m3u8?token=fixture";</script>`
	got := adultFindMissAVMedia(body, "https://missav.live/cn/sample-123")
	want := "https://surrit.com/01234567-89ab-cdef-0123-456789abcdef/playlist.m3u8?token=fixture"
	if got != want {
		t.Fatalf("MissAV Surrit media URL = %q, want %q", got, want)
	}
}

func TestAdultProviderRejectsUntrustedURLsAndParsesPlaybackHints(t *testing.T) {
	if adultSafeURL(missAVBaseURL, "javascript:alert(1)", sourceMissAV) != "" {
		t.Fatal("MISS AV accepted a script URL")
	}
	if got := adultFindM3U8("<script>source=\"https://cdn.example.test/master.m3u8?token=abc\"</script>"); got != "https://cdn.example.test/master.m3u8?token=abc" {
		t.Fatalf("M3U8 extraction = %q", got)
	}
}

func TestGetHuangguoChaptersDispatchesAdultProvider(t *testing.T) {
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		if request.URL.Hostname() != "madou.club" || request.URL.Path != "/sample-video" {
			return nil, fmt.Errorf("unexpected madou request: %s", request.URL)
		}
		body := "<html><head><meta property=\"og:title\" content=\"madou 診斷測試作品\"></head><body></body></html>"
		return sourceFixtureResponse(request, http.StatusOK, body), nil
	})
	title, chapters, err := d.GetHuangguoChapters(context.Background(), sourceMadou, "sample-video")
	if err != nil {
		t.Fatalf("GetHuangguoChapters(madou) failed: %v", err)
	}
	if title != "madou 診斷測試作品" || len(chapters) != 1 ||
		chapters[0].Source != sourceMadou || chapters[0].Title != "正片" {
		t.Fatalf("madou health-check detail = %q, %#v", title, chapters)
	}
}

// #2993: 本月熱門/中文字幕/無碼流出 showed no cards. Main
// sections route bare (/cn/<slug>); an empty shell or error on
// the primary shape retries /cn/genres/<slug> once.
func TestAdultMissAVMainSectionRouteFallback(t *testing.T) {
	for _, category := range []string{"monthly-hot", "chinese-subtitle", "uncensored-leak"} {
		var paths []string
		d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
			paths = append(paths, request.URL.Path)
			if strings.Contains(request.URL.Path, "/genres/") {
				return sourceFixtureResponse(request, 200, `<div class="thumbnail group"><a href="/cn/sone-543"><img data-src="/covers/sample.webp" alt="SAMPLE-543"></a><div class="my-2">SAMPLE-543</div></div>`), nil
			}
			// Primary bare route: empty shell, no cards.
			return sourceFixtureResponse(request, 200, `<html><body>shell</body></html>`), nil
		})
		items, _, err := d.fetchAdultCatalog(context.Background(), sourceMissAV, 1, category, "")
		if err != nil || len(items) != 1 {
			t.Fatalf("%s fallback = %#v, %v (paths %v)", category, items, err, paths)
		}
		if len(paths) != 2 || paths[0] != "/cn/"+category || paths[1] != "/cn/genres/"+category {
			t.Fatalf("%s paths = %v, want bare then genres", category, paths)
		}
	}
	// Primary route serving cards must not pay the retry.
	var paths []string
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		paths = append(paths, request.URL.Path)
		return sourceFixtureResponse(request, 200, `<div class="thumbnail group"><a href="/cn/sone-543"><img data-src="/covers/sample.webp" alt="SAMPLE-543"></a><div class="my-2">SAMPLE-543</div></div>`), nil
	})
	items, _, err := d.fetchAdultCatalog(context.Background(), sourceMissAV, 1, "monthly-hot", "")
	if err != nil || len(items) != 1 || len(paths) != 1 {
		t.Fatalf("monthly-hot primary = %#v, %v (paths %v)", items, err, paths)
	}
}

// Ranking-style rows carry small wide thumbs that cover scoring
// rejects; candidate discovery must still find the cards.
func TestAdultMissAVCardParserKeepsSmallThumbRows(t *testing.T) {
	body := `<div class="rank-row"><a href="/cn/sone-543"><img src="/covers/small.jpg" width="160" height="90" alt="SAMPLE-543"></a><span>SAMPLE-543</span></div>` +
		`<a href="/cn/chinese-subtitle"><img src="/images/flag.png" width="24" height="16">中文字幕</a>` +
		`<a href="/cn/uncensored-leak"><img src="/images/flag.png" width="24" height="16">無碼流出</a>`
	items := adultParseCards(body, missAVBaseURL, sourceMissAV)
	if len(items) != 1 || items[0].SourceID != "sone-543" {
		t.Fatalf("small-thumb rows = %#v, want only sone-543", items)
	}
}

// Chen device report: a MissAV card surfaced the language-switcher
// label 「簡體中文」 as its title. Language labels must never win
// any title slot — my-2 node, anchor title, heading, image alt or
// anchor text — and the real title behind them must be recovered.
func TestAdultMissAVTitleRejectsLanguageLabels(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "flag alt before poster alt, no title node",
			body: `<div class="thumbnail group"><a href="/cn/sample-123"><img src="/images/flag.png" alt="簡體中文" width="24" height="16"><img data-src="/covers/sample.webp" alt="SAMPLE-123 真標題"></a></div>`,
			want: "SAMPLE-123 真標題",
		},
		{
			name: "empty my-2 keeps anchor title",
			body: `<div class="thumbnail group"><a href="/cn/sample-123" title="SAMPLE-123 真標題"><img data-src="/covers/sample.webp" alt="簡體中文"></a><div class="my-2"></div></div>`,
			want: "SAMPLE-123 真標題",
		},
		{
			name: "language my-2 falls to title anchor text",
			body: `<div class="thumbnail group"><a href="/cn/sample-123"><img data-src="/covers/sample.webp" alt="English"></a><div class="my-2">繁體中文</div><a href="/cn/sample-123">SAMPLE-123 真標題</a></div>`,
			want: "SAMPLE-123 真標題",
		},
		{
			name: "badge glued to anchor text is stripped",
			body: `<div class="thumbnail group"><a href="/cn/sample-123"><img data-src="/covers/sample.webp" alt="简体中文">簡體中文 SAMPLE-123 真標題</a></div>`,
			want: "SAMPLE-123 真標題",
		},
		{
			name: "only language labels fall back to slug",
			body: `<div class="thumbnail group"><a href="/cn/sample-123" title="English"><img data-src="/covers/sample.webp" alt="日本語"></a><div class="my-2">한국어</div></div>`,
			want: "sample-123",
		},
		{
			name: "real title starting with English keeps its word",
			body: `<div class="thumbnail group"><a href="/cn/sample-123"><img data-src="/covers/sample.webp" alt="English Teacher SAMPLE-123"></a></div>`,
			want: "English Teacher SAMPLE-123",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			items := adultParseCards(test.body, missAVBaseURL, sourceMissAV)
			if len(items) != 1 {
				t.Fatalf("cards = %d, want 1: %#v", len(items), items)
			}
			if items[0].Title != test.want {
				t.Fatalf("title = %q, want %q", items[0].Title, test.want)
			}
		})
	}
	for _, label := range []string{"簡體中文", "繁體中文", "简体中文", "【English】", "中文", "日本語"} {
		if got := adultTitleCandidate(label); got != "" {
			t.Fatalf("adultTitleCandidate(%q) = %q, want rejected", label, got)
		}
	}
}

// Chen 2026-12-23: MissAV header 升級 VIP promo link parsed as
// a fake work card and opened a detail page over the site
// promo text. The promo slug/label must never card, never
// build a detail URL, and a cached row must drop on load,
// while real works (including titles merely containing VIP)
// stay.
func TestAdultMissAVUpgradeVIPPromoNeverCards(t *testing.T) {
	body := `<div class="thumbnail group"><a href="/cn/vip"><img data-src="/covers/vip.webp" alt="升級 VIP"></a><div class="my-2">升級 VIP</div></div>
	<div class="thumbnail group"><a href="/cn/upgrade-vip"><img data-src="/covers/vip2.webp" alt="升级VIP"></a><div class="my-2">升级VIP</div></div>
	<div class="thumbnail group"><a href="/cn/member-page"><img data-src="/covers/vip3.webp" alt="升級 VIP"></a><div class="my-2">升級 VIP</div></div>
	<div class="thumbnail group"><a href="/cn/sone-543"><img data-src="/covers/sample.webp" alt="SAMPLE-543"></a><div class="my-2">SAMPLE-543 VIP 特別版</div></div>`
	items := adultParseCards(body, missAVBaseURL, sourceMissAV)
	if len(items) != 1 || items[0].SourceID != "sone-543" {
		t.Fatalf("MissAV cards = %#v, want only the real work", items)
	}
	for _, slug := range []string{"vip", "upgrade", "upgrade-vip", "premium", "membership"} {
		if got, _ := adultSourceIDFromHref("/cn/"+slug, missAVBaseURL, sourceMissAV); got != "" {
			t.Fatalf("promo slug %q parsed as work %q", slug, got)
		}
		if adultDetailURL(sourceMissAV, slug) != "" {
			t.Fatalf("promo slug %q built a detail URL", slug)
		}
	}
	for _, title := range []string{"升級 VIP", "升级VIP", "Upgrade VIP", "VIP 升級"} {
		if !adultMissAVNonWorkTitle(title) {
			t.Fatalf("promo title %q not rejected", title)
		}
	}
	if adultMissAVNonWorkTitle("SAMPLE-543 VIP 特別版") {
		t.Fatal("real title containing VIP rejected")
	}
	engine := &nativeEngine{catalogs: map[string][]nativeDrama{
		"missav": {
			{Source: sourceMissAV, SourceID: "vip", Title: "升級 VIP"},
			{Source: sourceMissAV, SourceID: "member-page", Title: "升級 VIP"},
			{Source: sourceMissAV, SourceID: "sone-543", Title: "SAMPLE-543"},
		},
		"missav|new": {
			{Source: sourceMissAV, SourceID: "upgrade-vip", Title: "升级VIP"},
		},
	}}
	engine.dropMissAVNonWorkRows()
	if len(engine.catalogs["missav"]) != 1 ||
		engine.catalogs["missav"][0].SourceID != "sone-543" ||
		len(engine.catalogs["missav|new"]) != 0 {
		t.Fatalf("cached promo rows survived: %#v", engine.catalogs)
	}
}

// Chen 2026-12-23: MissAV account menu 我的影片收藏 link
// carded as a fake work, same shape as 升級 VIP. The account
// slug/label must never card, never build a detail URL, and a
// cached row must drop on load, while real works (including a
// title merely containing 我的影片收藏） and other sources'
// rows stay.
func TestAdultMissAVMyCollectionNeverCards(t *testing.T) {
	body := `<div class="thumbnail group"><a href="/cn/favorites"><img data-src="/covers/fav.webp" alt="我的影片收藏"></a><div class="my-2">我的影片收藏</div></div>
	<div class="thumbnail group"><a href="/cn/my-collection"><img data-src="/covers/fav2.webp" alt="我的视频收藏"></a><div class="my-2">我的视频收藏</div></div>
	<div class="thumbnail group"><a href="/cn/member-page"><img data-src="/covers/fav3.webp" alt="我的影片收藏"></a><div class="my-2">我的影片收藏</div></div>
	<div class="thumbnail group"><a href="/cn/sone-543"><img data-src="/covers/sample.webp" alt="SAMPLE-543"></a><div class="my-2">SAMPLE-543 我的影片收藏特別版</div></div>`
	items := adultParseCards(body, missAVBaseURL, sourceMissAV)
	if len(items) != 1 || items[0].SourceID != "sone-543" {
		t.Fatalf("MissAV cards = %#v, want only the real work", items)
	}
	for _, slug := range []string{
		"favorites", "my-favorites", "my_collection",
		"collection", "bookmarks", "saved-videos",
	} {
		if got, _ := adultSourceIDFromHref("/cn/"+slug, missAVBaseURL, sourceMissAV); got != "" {
			t.Fatalf("account slug %q parsed as work %q", slug, got)
		}
		if adultDetailURL(sourceMissAV, slug) != "" {
			t.Fatalf("account slug %q built a detail URL", slug)
		}
	}
	for _, title := range []string{
		"我的影片收藏", "我的视频收藏", "影片收藏",
		"【我的影片收藏】", "My Favorites", "My Video Collection",
	} {
		if !adultMissAVNonWorkTitle(title) {
			t.Fatalf("account title %q not rejected", title)
		}
	}
	for _, title := range []string{
		"SAMPLE-543 我的影片收藏特別版", "我的影片收藏室的秘密",
	} {
		if adultMissAVNonWorkTitle(title) {
			t.Fatalf("real title %q rejected", title)
		}
	}
	engine := &nativeEngine{catalogs: map[string][]nativeDrama{
		"missav": {
			{Source: sourceMissAV, SourceID: "favorites", Title: "我的影片收藏"},
			{Source: sourceMissAV, SourceID: "member-page", Title: "我的影片收藏"},
			{Source: sourceMissAV, SourceID: "sone-543", Title: "SAMPLE-543 我的影片收藏特別版"},
		},
		"missav|release": {
			{Source: sourceMissAV, SourceID: "my-collection", Title: "我的视频收藏"},
		},
		"ppp": {
			{Source: "ppp", SourceID: "abc-123", Title: "我的影片收藏"},
		},
	}}
	engine.dropMissAVNonWorkRows()
	if len(engine.catalogs["missav"]) != 1 ||
		engine.catalogs["missav"][0].SourceID != "sone-543" ||
		len(engine.catalogs["missav|release"]) != 0 ||
		len(engine.catalogs["ppp"]) != 1 {
		t.Fatalf("cached account rows survived: %#v", engine.catalogs)
	}
}

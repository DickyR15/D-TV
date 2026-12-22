package core

import (
	"net/http"
	"fmt"
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestExtraAdultImportedModuleCards(t *testing.T) {
	tests := []struct {
		name, source, base, html, wantID, wantTitle string
	}{
		{
			name: "SupJav", source: sourceSupJav, base: supjavBaseURL,
			html: `<div class="box-item"><a href="/video/sample-123"><img src="https://img.supjav.blog/sample.jpg" alt="SupJav 海報"><img data-original="https://img.supjav.blog/backup.jpg" alt="備用海報"><div class="detail">SupJav 測試作品</div></a></div>`,
			wantID: "video/sample-123", wantTitle: "SupJav 測試作品",
		},
		{
			name: "PPP", source: sourcePPP, base: pppBaseURL,
			html: `<div class="item card-video"><a href="https://ppp.porn/v/abc123/"><img data-src="https://cdnlab.live/abc.jpg" alt="PPP 測試作品"><img data-original="https://cdnlab.live/abc-backup.jpg"><figcaption class="card-video__duration">6:57</figcaption></a></div>`,
			wantID: "abc123", wantTitle: "PPP 測試作品",
		},
		{
			name: "Madou", source: sourceMadou, base: madouBaseURL,
			html: `<article class="excerpt"><a class="thumbnail" href="https://madou.club/sample-123.html"><img data-src="https://madou.club/poster.jpg"><img data-original="https://madou.club/poster-backup.jpg"></a><h2>麻豆測試作品</h2></article>`,
			wantID: "sample-123.html", wantTitle: "麻豆測試作品",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			segments := extraAdultSegments(test.html, test.source)
			if len(segments) != 1 { t.Fatalf("expected one card segment, got %d", len(segments)) }
			item, ok := extraAdultParseCard(test.source, segments[0], test.base)
			if !ok { t.Fatal("card parser rejected valid module fixture") }
			if item.SourceID != test.wantID { t.Fatalf("source ID = %q, want %q", item.SourceID, test.wantID) }
			if item.Title != test.wantTitle { t.Fatalf("title = %q, want %q", item.Title, test.wantTitle) }
			if item.Cover == "" { t.Fatal("poster URL was not parsed") }
			if len(item.CoverCandidates) == 0 {
				t.Fatalf("backup poster candidates were not retained: %#v", item)
			}
		})
	}
}

func TestExtraAdultDetailPostersRetainMultipleFallbacks(t *testing.T) {
	body := `<meta content="/meta/poster.webp" property="og:image">
		<video data-poster="/video/poster.jpg"></video>
		<div class="poster"><img src="/loading.gif" data-original="/images/original.webp" data-src="/images/lazy.jpg"></div>`
	got := extraAdultDetailCoverCandidates(body, "https://supjav.blog", sourceSupJav)
	want := []string{
		"https://supjav.blog/meta/poster.webp",
		"https://supjav.blog/video/poster.jpg",
		"https://supjav.blog/images/original.webp",
		"https://supjav.blog/images/lazy.jpg",
	}
	if len(got) < len(want) {
		t.Fatalf("detail poster candidates = %#v, want at least %#v", got, want)
	}
	for _, address := range want {
		if !containsString(got, address) {
			t.Fatalf("detail poster candidate %q was not retained: %#v", address, got)
		}
	}
}

func TestExtraAdultSupJavBlogIsPrimaryHost(t *testing.T) {
	if got := extraAdultBaseURL(sourceSupJav); got != "https://supjav.blog" { t.Fatalf("SupJav base URL = %q", got) }
	if got := providerSourceForURL("https://supjav.blog/video/sample-123"); got != sourceSupJav { t.Fatalf("SupJav host mapped to %q", got) }
	if got := extraAdultDetailURL(sourceSupJav, "video/sample-123"); got != "https://supjav.blog/video/sample-123" { t.Fatalf("SupJav detail URL = %q", got) }
}

func TestExtraAdultPlaybackMarkupPatterns(t *testing.T) {
	body := `<iframe src="https://upload18.com/embed/123"></iframe><script>setVideoHLS("https://cdn.supjav.blog/video/index.m3u8?token=x")</script>`
	if got := extraAdultFrame("https://supjav.blog/video/example", body); got != "https://upload18.com/embed/123" { t.Fatalf("iframe URL = %q", got) }
	if got := extraAdultHLS(body, "https://supjav.blog/video/example"); !strings.Contains(got, "/index.m3u8?token=x") { t.Fatalf("HLS URL = %q", got) }
}

func TestExtraAdultCategoryAndSearchPaths(t *testing.T) {
	// 舊存 SupJav 分類降級為最新，不回分類無效。
	got, err := extraAdultCategoryPath(sourceSupJav, 1, "uncensored")
	if err != nil || got != "/0?page=1" { t.Fatalf("SupJav legacy category path = %q, err=%v", got, err) }
	got, paged, err := extraAdultSearchPath(sourcePPP, 2, "taiwan")
	if err != nil || !paged || got != "/search/?q=taiwan&page=2" { t.Fatalf("PPP search path = %q, paged=%v, err=%v", got, paged, err) }
}

func TestExtraAdultAdvancedCatalogPaginationDetectsProviderNextPages(t *testing.T) {
	tests := []struct {
		name, source, base, body string
	}{
		{"SupJav query page", sourceSupJav, supjavBaseURL,
			`<div class="pagination"><a href="/uncensored?page=2">2</a></div>`},
		{"PPP category page", sourcePPP, pppBaseURL,
			`<a href="/new/2/">下一頁</a>`},
		{"Madou category page", sourceMadou, madouBaseURL,
			`<a class="page-numbers" href="/category/麻豆传媒/page/2">2</a>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if !extraAdultHasNextPage(test.body, test.base, 1, test.source) {
				t.Fatal("provider next page was not detected")
			}
			if extraAdultHasNextPage(test.body, test.base, 2, test.source) {
				t.Fatal("page-two link was incorrectly treated as a page-three link")
			}
		})
	}
	if extraAdultHasNextPage(
		`<a href="https://evil.example/new/2/">下一頁</a>`,
		pppBaseURL, 1, sourcePPP,
	) {
		t.Fatal("external pagination host was accepted")
	}
}

func TestExtraAdultAdvancedSearchPathsIncludePageNumber(t *testing.T) {
	tests := []struct {
		source string
		want string
	}{
		{sourceSupJav, "/search?keyword=sample&page=2"},
		{sourcePPP, "/search/?q=sample&page=2"},
		{sourceMadou, "/page/2/?s=sample"},
	}
	for _, test := range tests {
		got, paged, err := extraAdultSearchPath(test.source, 2, "sample")
		if err != nil || !paged || got != test.want {
			t.Fatalf("search path for %s = %q, paged=%v, err=%v; want %q",
				test.source, got, paged, err, test.want)
		}
	}
}

func TestExtraAdultMadouUsesCurrentCategorySlugs(t *testing.T) {
	if !extraAdultValidCategory(sourceMadou, "大象传媒") ||
		!extraAdultValidCategory(sourceMadou, "猫爪影像") ||
		!extraAdultValidCategory(sourceMadou, "hongkongdoll") ||
		!extraAdultValidCategory(sourceMadou, "psychoporntw") ||
		!extraAdultValidCategory(sourceMadou, "sa国际传媒") ||
		!extraAdultValidCategory(sourceMadou, "kiss糖果屋") {
		t.Fatal("current Madou categories are missing")
	}

	tests := []struct {
		page     int
		category string
		want     string
	}{
		{page: 1, category: "0", want: "/"},
		{page: 2, category: "0", want: "/page/2/"},
		{page: 1, category: "大象传媒", want: "/category/%E5%A4%A7%E8%B1%A1%E4%BC%A0%E5%AA%92"},
		{page: 2, category: "大象传媒", want: "/category/%E5%A4%A7%E8%B1%A1%E4%BC%A0%E5%AA%92/page/2"},
		{page: 1, category: "hongkongdoll", want: "/category/hongkongdoll"},
	}
	for _, test := range tests {
		got, err := extraAdultCategoryPath(sourceMadou, test.page, test.category)
		if err != nil || got != test.want {
			t.Fatalf("Madou category path (%d, %q) = %q, err=%v; want %q",
				test.page, test.category, got, err, test.want)
		}
	}
}

func TestExtraAdultMadouCategoryListHasOnlyOneAllOption(t *testing.T) {
	for _, category := range extraAdultCategoriesFor(sourceMadou) {
		if category.Name == "全部" {
			t.Fatalf("Madou provider list should not duplicate the shared 全部 option: %#v", category)
		}
	}
	if !extraAdultValidCategory(sourceMadou, "0") {
		t.Fatal("legacy Madou category ID 0 should remain accepted for saved preferences")
	}
}

func TestExtraAdultMadouAcceptsUnicodeDetailSlugsSafely(t *testing.T) {
	const slug = "大象传媒-中文作品"
	raw := "/%E5%A4%A7%E8%B1%A1%E4%BC%A0%E5%AA%92-%E4%B8%AD%E6%96%87%E4%BD%9C%E5%93%81.html"
	id := extraAdultNormalizeID(sourceMadou, raw)
	if id != slug+".html" || !extraAdultValidID(sourceMadou, id) {
		t.Fatalf("Madou normalized detail ID = %q", id)
	}
	if got := extraAdultDetailURL(sourceMadou, id); got != madouBaseURL+"/"+url.PathEscape(id) {
		t.Fatalf("Madou Unicode detail URL = %q", got)
	}
	if got := extraAdultNormalizeID(sourceMadou, "https://evil.example/"+raw); got != "" {
		t.Fatalf("Madou accepted an external detail host: %q", got)
	}
}

func TestExtraAdultMadouParsesUnicodeDetailCard(t *testing.T) {
	html := `<article class="excerpt">
		<a href="/%E5%A4%A7%E8%B1%A1%E4%BC%A0%E5%AA%92-%E4%B8%AD%E6%96%87%E4%BD%9C%E5%93%81.html" class="thumbnail">
			<img data-src="/wp-content/uploads/poster.webp" alt="大象传媒中文作品">
		</a>
		<h2>大象传媒中文作品</h2>
	</article>`
	segments := extraAdultSegments(html, sourceMadou)
	if len(segments) != 1 {
		t.Fatalf("Madou article segments = %d, want 1", len(segments))
	}
	item, ok := extraAdultParseCard(sourceMadou, segments[0], madouBaseURL)
	if !ok || item.SourceID != "大象传媒-中文作品.html" ||
		item.Title != "大象传媒中文作品" ||
		item.Cover != madouBaseURL+"/wp-content/uploads/poster.webp" {
		t.Fatalf("Madou Unicode card = %#v, ok=%v", item, ok)
	}
}

func TestAdultPackerUnpacksDAndRDecoderForms(t *testing.T) {
	for _, decoder := range []string{"d", "r"} {
		t.Run(decoder, func(t *testing.T) {
			script := "eval(function(p,a,c,k,e," + decoder + "){return p;}('https://media.example.test/playlist.m3u8',36,0,''.split('|'),0,{}))"
			if got := adultUnpackPacker(script); got != "https://media.example.test/playlist.m3u8" {
				t.Fatalf("Packer %s decoder output = %q", decoder, got)
			}
		})
	}
}

func TestExtraAdultPPPExtractsVarStreamAndKeepsSignedQuery(t *testing.T) {
	body := `<script>var stream = 'https://cdn.ppp.porn/stream/opaque/index.m3u8?token=abc%2F123&expires=456';</script>`
	got := extraAdultPPPStreamURL(body, pppBaseURL+"/v/example/")
	want := "https://cdn.ppp.porn/stream/opaque/index.m3u8?token=abc%2F123&expires=456"
	if got != want {
		t.Fatalf("PPP stream URL = %q, want %q", got, want)
	}
}

func TestExtraAdultMadouAcceptsUnquotedIframeSource(t *testing.T) {
	body := `<iframe id="video" src=https://dash.madou.club/share/68ff2021d2f708714780a8c1></iframe>`
	got := extraAdultFrame(madouBaseURL+"/sample.html", body)
	want := "https://dash.madou.club/share/68ff2021d2f708714780a8c1"
	if got != want {
		t.Fatalf("Madou unquoted iframe URL = %q, want %q", got, want)
	}
}


func TestExtraAdultSourceNamesUseRequestedLabels(t *testing.T) {
	if got := extraAdultSourceName(sourcePPP); got != "ppp" {
		t.Fatalf("PPP source display name = %q", got)
	}
	if got := extraAdultSourceName(sourceMadou); got != "madou" {
		t.Fatalf("Madou source display name = %q", got)
	}
}


func TestExtraAdultPPPSkipsBlurredPreviewMediaAndKeepsFullStream(t *testing.T) {
	body := `<script>
		var preview = 'https://cdn.ppp.porn/video/preview/teaser.mp4?token=blurred';
		var stream = 'https://cdn.ppp.porn/video/stream/full/index.m3u8?token=real';
	</script>`
	got := extraAdultPPPStreamURLs(body, pppBaseURL+"/v/example/")
	if len(got) != 1 || got[0] != "https://cdn.ppp.porn/video/stream/full/index.m3u8?token=real" {
		t.Fatalf("PPP preview was not excluded or full stream was lost: %#v", got)
	}
}
func TestExtraAdultPPPLowResolutionPreviewIsLastResort(t *testing.T) {
	for _, address := range []string{
		"https://cdn.ppp.porn/video/180p/clip.mp4",
		"https://cdn.ppp.porn/video/clip-240p.mp4",
		"https://cdn.ppp.porn/video/clip.mp4?quality=180",
		"https://cdn.ppp.porn/video/index.m3u8?resolution=180p",
	} {
		if !extraAdultPPPLowResolutionMediaURL(address) {
			t.Errorf("low-resolution stream was not detected: %s", address)
		}
	}
	for _, address := range []string{
		"https://cdn.ppp.porn/video/360p/episode.mp4",
		"https://cdn.ppp.porn/video/episode.mp4?quality=720",
		"https://cdn.ppp.porn/video/index.m3u8?token=180p-is-part-of-token",
	} {
		if extraAdultPPPLowResolutionMediaURL(address) {
			t.Errorf("normal stream was incorrectly marked low resolution: %s", address)
		}
	}
}

func TestExtraAdultPPPPrefersFullStreamEvenWhen180pCandidateAppearsFirst(t *testing.T) {
	routes := []extraAdultPPPStreamRoute{
		{address: "https://cdn.ppp.porn/video/180p/teaser.mp4", lowResolution: true},
		{address: "https://cdn.ppp.porn/video/full/index.m3u8"},
		{address: "https://cdn.ppp.porn/video/720p/episode.mp4"},
	}
	extraAdultPPPPreferFullStreams(routes)
	if routes[0].address != "https://cdn.ppp.porn/video/full/index.m3u8" ||
		routes[1].address != "https://cdn.ppp.porn/video/720p/episode.mp4" ||
		routes[2].address != "https://cdn.ppp.porn/video/180p/teaser.mp4" {
		t.Fatalf("PPP did not put full streams ahead of the low-resolution fallback: %+v", routes)
	}
	fallbackOnly := []extraAdultPPPStreamRoute{
		{address: "https://cdn.ppp.porn/video/180p/teaser.mp4", lowResolution: true},
	}
	extraAdultPPPPreferFullStreams(fallbackOnly)
	if len(fallbackOnly) != 1 {
		t.Fatalf("low-resolution fallback should be retained when it is the only route: %+v", fallbackOnly)
	}
}

func TestExtraAdultPPPDetectsPreviewMarkersWithoutRejectingNormalMedia(t *testing.T) {
	for _, address := range []string{
		"https://cdn.ppp.porn/video/preview/clip.mp4",
		"https://cdn.ppp.porn/trailers/clip.mp4",
		"https://cdn.ppp.porn/video/clip.mp4?is_preview=1",
	} {
		if !extraAdultPPPIsPreviewMediaURL(address) {
			t.Errorf("preview media was not identified: %s", address)
		}
	}
	for _, address := range []string{
		"https://cdn.ppp.porn/video/episode-01.mp4",
		"https://cdn.ppp.porn/video/index.m3u8?token=preview-proof-but-not-a-preview-flag",
	} {
		if extraAdultPPPIsPreviewMediaURL(address) {
			t.Errorf("normal media was incorrectly identified as preview: %s", address)
		}
	}
}

func TestExtraAdultPPPFullStreamWinsOverPreviewURLs(t *testing.T) {
	body := `<script>
		var preview = "https://preview.example.test/clip/preview.m3u8?token=p";
		var video = "https://hokcap.ppp.porn/stream/token/1760000000/1/12345/12345.m3u8?auth=full%2Ftoken";
	</script>
	<video src="https://preview.example.test/trailer.mp4"></video>`
	got := extraAdultPPPStreamURLs(body, pppBaseURL+"/v/sample/")
	want := "https://hokcap.ppp.porn/stream/token/1760000000/1/12345/12345.m3u8?auth=full%2Ftoken"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("PPP must keep only the full /stream/ HLS route: %v", got)
	}
}

func TestExtraAdultPPPIgnoresPreviewOnlyMedia(t *testing.T) {
	body := `<video src="https://preview.example.test/trailer.mp4"></video>
	<script>var m3u8 = "https://preview.example.test/clip/preview.m3u8";</script>`
	if got := extraAdultPPPStreamURLs(body, pppBaseURL+"/v/sample/"); len(got) != 0 {
		t.Fatalf("PPP preview media must not be treated as a full movie: %v", got)
	}
}

// SupJav 分類只保留最新（全部由 nativeCategories 前置，Chen
// 2026-12-20）；舊存分類仍有效並降級為最新，ppp/madou
// 分類不受影響。
func TestExtraAdultSupJavCategoriesOnlyLatest(t *testing.T) {
	categories := extraAdultCategoriesFor(sourceSupJav)
	if len(categories) != 1 || categories[0].ID != "0" || categories[0].Name != "最新" {
		t.Fatalf("SupJav categories = %+v, want only 最新", categories)
	}
	for _, legacy := range []string{"uncensored", "uncensored-leaked", "censored", "chinese", "amateur"} {
		if !extraAdultValidCategory(sourceSupJav, legacy) {
			t.Fatalf("legacy SupJav category %q must stay valid", legacy)
		}
		path, err := extraAdultCategoryPath(sourceSupJav, 3, legacy)
		if err != nil || path != "/0?page=3" {
			t.Fatalf("legacy SupJav category %q path = %q, %v; want /0?page=3", legacy, path, err)
		}
	}
	if extraAdultValidCategory(sourceSupJav, "roleplay") {
		t.Fatal("unknown SupJav category accepted")
	}
	if len(extraAdultCategoriesFor(sourcePPP)) < 2 ||
		len(extraAdultCategoriesFor(sourceMadou)) < 2 {
		t.Fatal("ppp/madou categories must be untouched")
	}
}

func TestSupjavCanonicalIDShapes(t *testing.T) {
	for input, want := range map[string]string{
		"video/sample-123":           "video/sample-123",
		"video/sample-123/":          "video/sample-123",
		"zh/video/sample-123":        "video/sample-123",
		"en/video/sample-123/":       "video/sample-123",
		"ja/video/sample-123":        "video/sample-123",
		"/zh/video/sample-123":       "video/sample-123",
		"479962.html":                "479962.html",
		"zh/479962.html":             "479962.html",
		"en/479962.html/":            "479962.html",
		"video.php?slug=sample-123":  "video.php?slug=sample-123",
		"popular":                    "",
		"popular/day":                "",
		"zh/popular":                 "",
		"category/chinese-subtitles": "",
		"video/":                     "",
		"":                           "",
	} {
		if got := supjavCanonicalID(input); got != want {
			t.Fatalf("supjavCanonicalID(%q) = %q, want %q", input, got, want)
		}
		if valid := extraAdultValidID(sourceSupJav, input); valid != (want != "") {
			t.Fatalf("extraAdultValidID(supjav, %q) = %v, want %v", input, valid, want != "")
		}
	}
	for raw, want := range map[string]string{
		"https://supjav.com/zh/video/sample-123":        "video/sample-123",
		"https://supjav.com/en/479962.html":             "479962.html",
		"https://supjav.blog/video.php?slug=sample-123": "video.php?slug=sample-123",
	} {
		if got := extraAdultNormalizeID(sourceSupJav, raw); got != want {
			t.Fatalf("extraAdultNormalizeID(supjav, %q) = %q, want %q", raw, got, want)
		}
	}
	if got := extraAdultDetailURL(sourceSupJav, "zh/479962.html"); got != "https://supjav.com/zh/479962.html" {
		t.Fatalf("supjav .html detail URL = %q", got)
	}
	if got := extraAdultDetailURL(sourceSupJav, "en/video/sample-123/"); got != "https://supjav.blog/video/sample-123" {
		t.Fatalf("supjav video detail URL = %q", got)
	}
}

func TestSupjavDetailAndResolveRecoverStaleEpisodeIdentity(t *testing.T) {
	const mediaURL = "https://cdn.example.test/supjav/479962.m3u8"
	detailRequests := 0
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		switch {
		case request.URL.Host == "supjav.com" && request.URL.Path == "/zh/479962.html":
			detailRequests++
			return sourceFixtureResponse(request, http.StatusOK,
				`<html><head><meta property="og:title" content="SupJav 測試作品"></head>`+
					`<body><script>var url = "`+mediaURL+`";</script></body></html>`), nil
		case request.URL.String() == mediaURL:
			return sourceFixtureResponse(request, http.StatusOK,
				"#EXTM3U\n#EXTINF:6,\nsegment.ts\n#EXT-X-ENDLIST\n"), nil
		default:
			return nil, fmt.Errorf("unexpected SupJav request: %s", request.URL)
		}
	})
	drama, chapters, err := d.fetchExtraAdultDetail(context.Background(), sourceSupJav, "zh/479962.html")
	if err != nil {
		t.Fatalf("fetchExtraAdultDetail legacy identity failed: %v", err)
	}
	if drama.SourceID != "479962.html" || len(chapters) != 1 ||
		!supjavChaptersBound("zh/479962.html", chapters) {
		t.Fatalf("detail identity not canonical/bound: %#v %#v", drama, chapters)
	}
	stale := Chapter{
		ID:       providerChapterID(sourceSupJav, "zh/old-shape", "https://supjav.com/zh/old.html"),
		Source:   sourceSupJav,
		Title:    "正片",
		PageURL:  "https://supjav.com/zh/old.html",
		Referer:  "https://supjav.com/zh/old.html",
		VideoURL: "adult-page://https://supjav.com/zh/old.html",
	}
	before := detailRequests
	media, err := d.resolveExtraAdultMedia(context.Background(), Task{
		DramaID: providerDramaID(sourceSupJav, "zh/479962.html"),
		Chapter: stale,
		Index:   1,
	})
	if err != nil {
		t.Fatalf("resolveExtraAdultMedia stale chapter failed: %v", err)
	}
	if media.URL != mediaURL {
		t.Fatalf("recovered media = %q, want %q", media.URL, mediaURL)
	}
	if detailRequests-before > 2 {
		t.Fatalf("stale recovery re-parsed detail %d times, want bounded", detailRequests-before)
	}
	if _, err := d.resolveExtraAdultMedia(context.Background(), Task{
		DramaID: providerDramaID(sourceSupJav, "popular/day"),
		Chapter: stale,
		Index:   1,
	}); err == nil || !strings.Contains(err.Error(), "分集資訊無效") {
		t.Fatalf("junk supjav identity error = %v", err)
	}
}

// Chen device reports: ppp 熱門排行 first failed to load (the
// provisional /popular/ route does not exist; the listing is
// /pp1/hot/), then 載入更多 showed no new videos. Harvested
// 2026-12-22: the listing's paginator links are the path shape
// /pp1/hot/<page>/ and ?page=2 answers with page 1's exact
// items, so the old ?page=N primary re-fetched page 1 and
// dedup dropped every row. Path shape only, no query retry.
func TestExtraAdultPPPPopularPathPagination(t *testing.T) {
	for page, want := range map[int]string{
		1: "/pp1/hot/", 2: "/pp1/hot/2/", 1338: "/pp1/hot/1338/",
	} {
		if got, err := extraAdultCategoryPath(sourcePPP, page, "popular"); err != nil || got != want {
			t.Fatalf("ppp popular page %d = %q, %v, want %q", page, got, err, want)
		}
		paths, err := extraAdultCategoryPaths(sourcePPP, page, "popular")
		if err != nil || len(paths) != 1 || paths[0] != want {
			t.Fatalf("ppp popular page %d paths = %v, %v, want single %q", page, paths, err, want)
		}
	}
	if !extraAdultHasNextPage(`<a href="/pp1/hot/2/">2</a><a href="/pp1/hot/1338/">1338</a>`, pppBaseURL, 1, sourcePPP) {
		t.Fatal("ppp hot path-page next link not detected")
	}
	// Last page links only to earlier pages: 到底 even though
	// the page is full.
	if more, evidenced := extraAdultNextPageEvidence(
		`<a href="/pp1/hot/">1</a><a href="/pp1/hot/1337/">1337</a>`,
		pppBaseURL, 1338, sourcePPP); more || !evidenced {
		t.Fatalf("ppp hot last page = more %v evidenced %v", more, evidenced)
	}

	card := func(id string) string {
		return `<div class="item card-video"><a href="https://ppp.porn/v/` + id + `/"><img data-src="https://cdnlab.live/` + id + `.jpg" alt="PPP ` + id + `"></a></div>`
	}
	// Page 2 loads page 2's own rows (never ?page=2 = page 1),
	// and its paginator keeps load-more alive.
	var requested []string
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		requested = append(requested, request.URL.RequestURI())
		switch request.URL.Path {
		case "/pp1/hot/":
			return sourceFixtureResponse(request, 200, card("page1aaa")+`<a href="/pp1/hot/2/">2</a>`), nil
		case "/pp1/hot/2/":
			return sourceFixtureResponse(request, 200, card("page2bbb")+`<a href="/pp1/hot/3/">3</a>`), nil
		}
		return sourceFixtureResponse(request, 404, `not found`), nil
	})
	first, more, err := d.fetchExtraAdultCatalog(context.Background(), sourcePPP, 1, "popular", "")
	if err != nil || len(first) != 1 || !more {
		t.Fatalf("ppp popular page 1 = %#v, more=%v, %v", first, more, err)
	}
	second, more, err := d.fetchExtraAdultCatalog(context.Background(), sourcePPP, 2, "popular", "")
	if err != nil || len(second) != 1 || !more || second[0].ID == first[0].ID {
		t.Fatalf("ppp popular page 2 = %#v, more=%v, %v (requested %v)", second, more, err, requested)
	}
	if len(requested) != 2 || requested[0] != "/pp1/hot/" || requested[1] != "/pp1/hot/2/" {
		t.Fatalf("ppp popular requested = %v, want path pages only", requested)
	}
	// A full last page (12 cards, paginator without a later
	// page) is 到底： no extra load-more round.
	full := ""
	for index := 0; index < 12; index++ {
		full += card("last" + string(rune('a'+index)) + "00")
	}
	d = sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		return sourceFixtureResponse(request, 200, full+`<a href="/pp1/hot/1337/">1337</a>`), nil
	})
	items, more, err := d.fetchExtraAdultCatalog(context.Background(), sourcePPP, 1338, "popular", "")
	if err != nil || len(items) != 12 || more {
		t.Fatalf("ppp popular last page = %d items, more=%v, %v", len(items), more, err)
	}
	// An empty page ends the listing formally, not a failure.
	d = sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		return sourceFixtureResponse(request, 200, `<html><body>shell</body></html>`), nil
	})
	items, more, err = d.fetchExtraAdultCatalog(context.Background(), sourcePPP, 1, "popular", "")
	if err != nil || len(items) != 0 || more {
		t.Fatalf("ppp popular empty = %#v, more=%v, %v", items, more, err)
	}
}

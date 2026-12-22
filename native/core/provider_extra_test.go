package core

import (
	"net/http"
	"io"
	"fmt"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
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
		{
			name: "91Porna", source: source91Porna, base: ninetyOneBaseURL,
			html: `<div class="video-item"><a href="/comic/index/avdetail?video_key=key_123"><img data-src="https://91porna.com/poster.jpg" alt="91 測試作品"><img data-original="https://91porna.com/poster-backup.jpg"></a><span>12:34</span></div>`,
			wantID: "key_123", wantTitle: "91 測試作品",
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
		{"91Porna query page", source91Porna, ninetyOneBaseURL,
			`<a rel="next" href="/comic/index/video?category=play&amp;page=2">下一頁</a>`},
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
		{source91Porna, "/comic/index/search?keyword=sample&page=2"},
	}
	for _, test := range tests {
		got, paged, err := extraAdultSearchPath(test.source, 2, "sample")
		if err != nil || !paged || got != test.want {
			t.Fatalf("search path for %s = %q, paged=%v, err=%v; want %q",
				test.source, got, paged, err, test.want)
		}
	}
}

func TestExtraAdult91PornaUsesCurrentPublicRoutes(t *testing.T) {
	if !extraAdultValidCategory(source91Porna, "play") ||
		!extraAdultValidCategory(source91Porna, "month_hot") {
		t.Fatal("91Porna current playing or previous-month category is not registered")
	}
	got, err := extraAdultCategoryPath(source91Porna, 1, "")
	if err != nil || got != "/comic/index/video?category=play" {
		t.Fatalf("91Porna default category path = %q, err=%v", got, err)
	}
	got, err = extraAdultCategoryPath(source91Porna, 2, "")
	if err != nil || got != "/comic/index/video?category=play&page=2" {
		t.Fatalf("91Porna second-page category path = %q, err=%v", got, err)
	}
	if got := extraAdultDetailURL(source91Porna, "key_123"); got != "https://91porna.com/comic/index/detail?video_key=key_123" {
		t.Fatalf("91Porna detail URL = %q", got)
	}
	html := `<div class="video-item"><a href="/comic/index/detail?video_key=key_123"><img data-src="/poster.jpg" alt="91 current detail route"></a><span>12:34</span></div>`
	segments := extraAdultSegments(html, source91Porna)
	if len(segments) != 1 {
		t.Fatalf("91Porna current card segments = %d, want 1", len(segments))
	}
	item, ok := extraAdultParseCard(source91Porna, segments[0], ninetyOneBaseURL)
	if !ok || item.SourceID != "key_123" || item.Cover != "https://91porna.com/poster.jpg" {
		t.Fatalf("91Porna current card parse = %#v, ok=%v", item, ok)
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

func TestExtraAdult91PornaDetectsMobileQROnlyDetailPages(t *testing.T) {
	body := `<section>
		<div>手機看</div>
		<p>使用 手機瀏覽器 掃碼觀看</p>
	</section>`
	if !extraAdultMobileScanRequired(body) {
		t.Fatal("91Porna mobile QR-only page was not detected")
	}
	if extraAdultMobileScanRequired(`<p>使用手機瀏覽器瀏覽分類</p>`) {
		t.Fatal("ordinary mobile-browser text was incorrectly classified as QR-only")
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

func TestExtraAdult91PornaExtractsCurrentEmbedPlaybackParameters(t *testing.T) {
	body := `<script>
		var player = "embed_play.js?img=poster%2Fabc123";
		var src = encodeURIComponent("https://91porna.com/comic/index/embed?id=169397");
	</script>`
	img, encodedURL := extraAdult91PornaPlayParams(body)
	if img != "poster/abc123" {
		t.Fatalf("91Porna embed image parameter = %q", img)
	}
	if encodedURL != "https://91porna.com/comic/index/embed?id=169397" {
		t.Fatalf("91Porna encoded URL parameter = %q", encodedURL)
	}
}

func TestExtraAdult91PornaExtractsEscapedEmbedPlayArguments(t *testing.T) {
	body := `<script>
  var player = "embed_play.js?img=poster%2Ffolder%3D1";
  var src = encodeURIComponent(\"https:\/\/91porna.com\/comic\/index\/embed?id=169397\");
</script>`
	img, encodedURL := extraAdult91PornaPlayParams(body)
	if img != "poster/folder=1" {
		t.Fatalf("91Porna img query value changed: %q", img)
	}
	if encodedURL != "https://91porna.com/comic/index/embed?id=169397" {
		t.Fatalf("91Porna escaped embed URL = %q", encodedURL)
	}
}
func TestExtraAdult91PornaExtractsEmbedScriptSrcQueryParameters(t *testing.T) {
	body := `<script src="/index/embed_play.js?img=poster%2Ffolder%3D1&amp;u=https%3A%2F%2F91porna.com%2Fcomic%2Findex%2Fembed%3Fid%3D169397&amp;t=123"></script>`
	img, encodedURL := extraAdult91PornaPlayParams(body)
	if img != "poster/folder=1" {
		t.Fatalf("91Porna script src img parameter = %q", img)
	}
	if encodedURL != "https://91porna.com/comic/index/embed?id=169397" {
		t.Fatalf("91Porna script src u parameter = %q", encodedURL)
	}
}

func TestExtraAdult91PornaExtractsDirectUVariable(t *testing.T) {
	body := `<script>var img='cover%2F123'; var u='https://91porna.com/comic/index/embed?id=169397';</script>`
	img, encodedURL := extraAdult91PornaPlayParams(body)
	if img != "cover%2F123" || encodedURL != "https://91porna.com/comic/index/embed?id=169397" {
		t.Fatalf("91Porna direct parameters = %q, %q", img, encodedURL)
	}
}


func TestExtraAdult91PornaPreservesFullEmbedPlayScriptURL(t *testing.T) {
	const page = "https://91porna.com/comic/index/embed?id=169397"
	body := `<html><script src="/comic/index/embed_play.js?img=poster%2Ffolder%3D1&amp;u=https%3A%2F%2F91porna.com%2Fcomic%2Findex%2Fembed%3Fid%3D169397&amp;t=1723456&amp;key=signed-token&amp;v=2"></script></html>`
	got, err := extraAdult91PornaPlayScriptURL(body, page)
	if err != nil {
		t.Fatalf("script URL extraction failed: %v", err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/comic/index/embed_play.js" {
		t.Fatalf("script path = %q; expected the exact embed page script path", parsed.Path)
	}
	query := parsed.Query()
	if query.Get("img") != "poster/folder=1" {
		t.Fatalf("img argument = %q", query.Get("img"))
	}
	if query.Get("u") != page {
		t.Fatalf("u argument = %q; want %q", query.Get("u"), page)
	}
	if query.Get("t") != "1723456" || query.Get("key") != "signed-token" || query.Get("v") != "2" {
		t.Fatalf("original embed_play.js arguments were not preserved: %s", parsed.RawQuery)
	}
}

func TestExtraAdult91PornaBuildsScriptURLFromLegacyVariables(t *testing.T) {
	body := `<script>var player = "embed_play.js?img=poster%2F123"; var u = "https://91porna.com/comic/index/embed?id=169397";</script>`
	got, err := extraAdult91PornaPlayScriptURL(body, "https://91porna.com/comic/index/embed?id=169397")
	if err != nil {
		t.Fatalf("legacy script URL fallback failed: %v", err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/comic/index/embed_play.js" || parsed.Query().Get("img") != "poster/123" ||
		parsed.Query().Get("u") != "https://91porna.com/comic/index/embed?id=169397" ||
		parsed.Query().Get("t") == "" {
		t.Fatalf("legacy script URL arguments are incomplete: %s", got)
	}
}

func TestExtraAdult91PornaPrefersCurrentVideoKeyEmbedRoute(t *testing.T) {
	const page = "https://91porna.com/comic/index/detail?video_key=key_123"
	candidates := extraAdult91PornaEmbedCandidates("key_123", page, "")
	if len(candidates) < 2 {
		t.Fatalf("91Porna embed candidates = %#v", candidates)
	}
	if candidates[0] != "https://91porna.com/comic/index/embed?video_key=key_123" ||
		candidates[1] != "https://91porna.com/comic/index/embed?id=key_123" {
		t.Fatalf("current video_key and legacy id fallbacks are not ordered correctly: %#v", candidates)
	}
}

func TestExtraAdult91PornaImageFallbackUsesPosterAndOpenGraph(t *testing.T) {
	const page = "https://91porna.com/comic/index/embed?video_key=key_123"
	poster := `<video poster="/uploads/player-cover.jpg"></video>`
	if got := extraAdult91PornaImageFallback(poster, page); got != "uploads/player-cover.jpg" {
		t.Fatalf("poster image fallback = %q", got)
	}
	og := `<meta property="og:image" content="https://91porna.com/uploads/og-cover.jpg">`
	if got := extraAdult91PornaImageFallback(og, page); got != "uploads/og-cover.jpg" {
		t.Fatalf("Open Graph image fallback = %q", got)
	}
}

func TestExtraAdult91PornaAcceptsSrcVariableAndFillsMissingEmbedU(t *testing.T) {
	const page = "https://91porna.com/comic/index/embed?id=169397"
	body := `<script>var player = "embed_play.js?img=poster%2Fabc123"; var src = "https%3A%2F%2F91porna.com%2Fcomic%2Findex%2Fembed%3Fid%3D169397";</script>`
	img, encodedURL := extraAdult91PornaPlayParams(body)
	base, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	if img != "poster/abc123" || normalize91PornaEmbedURL(encodedURL, base) != page {
		t.Fatalf("91Porna src variable parameters = %q, %q", img, encodedURL)
	}
	body = `<script src="/comic/index/embed_play.js?img=poster%2Fabc123"></script>`
	got, err := extraAdult91PornaPlayScriptURL(body, page)
	if err != nil {
		t.Fatalf("script URL should use the current embed page as u fallback: %v", err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("img") != "poster/abc123" || parsed.Query().Get("u") != page {
		t.Fatalf("completed 91Porna embed arguments = %s", parsed.RawQuery)
	}
}

func TestExtraAdult91PornaExtractsHLSAndMP4FromEmbedPlayerScript(t *testing.T) {
	hls := `document.write('<video src="https://media.example.test/playlist.m3u8?auth=one%2Ftwo"></video>');`
	if got := extraAdult91PornaMediaURL(hls, ninetyOneBaseURL+"/comic/index/embed?id=169397"); got != "https://media.example.test/playlist.m3u8?auth=one%2Ftwo" {
		t.Fatalf("91Porna HLS URL = %q", got)
	}
	mp4 := `document.write('<video src="https://media.example.test/movie.mp4?token=abc"></video>');`
	if got := extraAdult91PornaMediaURL(mp4, ninetyOneBaseURL+"/comic/index/embed?id=169397"); got != "https://media.example.test/movie.mp4?token=abc" {
		t.Fatalf("91Porna MP4 URL = %q", got)
	}
}

func TestExtraAdult91PornaDecryptsEncodedMediaURL(t *testing.T) {
	const media = "https://media.example.test/playlist.m3u8?auth=encrypted"
	plain := []byte(media)
	padding := aes.BlockSize - len(plain)%aes.BlockSize
	for i := 0; i < padding; i++ {
		plain = append(plain, byte(padding))
	}
	block, err := aes.NewCipher([]byte("f5d965df75336270"))
	if err != nil {
		t.Fatal(err)
	}
	ciphertext := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, []byte("97b60394abc2fbe1")).CryptBlocks(ciphertext, plain)

	for name, encoded := range map[string]string{
		"base64": base64.StdEncoding.EncodeToString(ciphertext),
		"hex":    hex.EncodeToString(ciphertext),
	} {
		t.Run(name, func(t *testing.T) {
			body := "<script>var payload = '" + encoded + "';</script>"
			got := extraAdult91PornaMediaURL(body, ninetyOneBaseURL+"/comic/index/embed?id=169397")
			if got != media {
				t.Fatalf("decrypted 91Porna media URL = %q, want %q", got, media)
			}
		})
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

func TestExtraAdult91PornaUsesOfficialDisplayName(t *testing.T) {
	if got := extraAdultSourceName(source91Porna); got != "91porna" {
		t.Fatalf("91Porna display name = %q", got)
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

func TestExtraAdult91PornaParsesCurrentAbsoluteDetailLinks(t *testing.T) {
	tests := []struct {
		name string
		href string
		want string
	}{
		{
			name: "absolute current detail link",
			href: "https://91porna.com/comic/index/detail?video_key=455755",
			want: "455755",
		},
		{
			name: "absolute legacy avdetail link",
			href: "https://91porna.com/comic/index/avdetail?video_key=key_123",
			want: "key_123",
		},
		{
			name: "protocol relative current detail link",
			href: "//91porna.com/comic/index/detail?video_key=455755",
			want: "455755",
		},
		{
			name: "www current detail link",
			href: "https://www.91porna.com/comic/index/detail?video_key=455755",
			want: "455755",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			html := `<div class="video-item"><a href="` + test.href + `"><img data-src="/poster.jpg" alt="91 test"></a><span>12:34</span></div>`
			blocks := extraAdultSegments(html, source91Porna)
			if len(blocks) != 1 {
				t.Fatalf("card block count = %d, want 1", len(blocks))
			}
			item, ok := extraAdultParseCard(source91Porna, blocks[0], ninetyOneBaseURL)
			if !ok || item.SourceID != test.want {
				t.Fatalf("absolute detail link parsed as %#v, ok=%t; want ID %q", item, ok, test.want)
			}
		})
	}
}

func TestExtraAdult91PornaRejectsForeignAndNonDetailLinks(t *testing.T) {
	for _, href := range []string{
		"https://evil.example/comic/index/detail?video_key=455755",
		"https://91porna.com/comic/index/video?category=play",
		"http://91porna.com/comic/index/detail?video_key=455755",
		"https://91porna.com/comic/index/detail?video_key=bad%2Fid",
	} {
		if _, ok := extraAdult91PornaDetailLink(href, ninetyOneBaseURL); ok {
			t.Fatalf("untrusted or invalid 91Porna link was accepted: %s", href)
		}
	}
}

func TestExtraAdult91PornaValidatesActualDetailResponse(t *testing.T) {
	const detailURL = "https://91porna.com/comic/index/detail?video_key=455755"
	valid := `<!doctype html><html><head><title>91 video detail</title><meta property="og:title" content="Example"></head><body><h1>Example</h1><div data-video="19330"></div></body></html>`
	if err := extraAdult91PornaDetailPageError("455755", valid, detailURL); err != nil {
		t.Fatalf("valid current 91Porna detail page rejected: %v", err)
	}
	tests := []struct {
		name string
		body string
		page string
	}{
		{
			name: "cloudflare challenge",
			body: `<!doctype html><html><head><title>Just a moment</title></head><body>Checking your browser</body></html>`,
			page: detailURL,
		},
		{
			name: "wrong video key after redirect",
			body: valid,
			page: "https://91porna.com/comic/index/detail?video_key=other",
		},
		{
			name: "redirected to catalogue",
			body: valid,
			page: "https://91porna.com/comic/index/video?category=play",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := extraAdult91PornaDetailPageError("455755", test.body, test.page); err == nil {
				t.Fatal("invalid detail response was accepted")
			}
		})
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

func TestExtraAdult91PornaExtractsOfficialMediaIDAndStreamPriority(t *testing.T) {
	if got := extraAdult91PornaMediaID(`<div data-video="123456789"></div>`); got != "123456789" {
		t.Fatalf("91Porna media ID = %q", got)
	}
	if got := extraAdult91PornaMediaID(`<div data-video="not-numeric"></div>`); got != "" {
		t.Fatalf("invalid 91Porna media ID accepted: %q", got)
	}
	payload := map[string]any{
		"data": map[string]any{"streams": map[string]any{
			"main": "https://media.example.test/full.m3u8?auth=a%2Fb",
			"hevc": "https://media.example.test/hevc.m3u8",
			"preview": "https://media.example.test/preview.m3u8",
		}},
	}
	got := extraAdult91PornaPlaybackURLs(payload, ninetyOneBaseURL+"/comic/index/avdetail?video_key=key_123")
	want := []string{
		"https://media.example.test/full.m3u8?auth=a%2Fb",
		"https://media.example.test/hevc.m3u8",
		"https://media.example.test/preview.m3u8",
	}
	if len(got) != len(want) {
		t.Fatalf("91Porna playback variants = %v", got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("91Porna stream order = %v, want %v", got, want)
		}
	}
}

func TestExtraAdult91PornaPlaybackAPIUsesOfficialEndpointAndHeaders(t *testing.T) {
	const page = "https://91porna.com/comic/index/detail?video_key=key_123"
	responseBody := `{"data":{"streams":{"main":"https://media.example.test/full.m3u8?auth=ok","hevc":"https://media.example.test/hevc.m3u8","preview":"https://media.example.test/preview.m3u8"}}}`
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.String() != "https://91porna.com/api/videos/987654/playback" {
			return nil, fmt.Errorf("unexpected 91Porna API request: %s %s", request.Method, request.URL)
		}
		if request.Header.Get("Referer") != page || request.Header.Get("User-Agent") != ninetyOneMobileUserAgent ||
			request.Header.Get("Content-Type") != "application/json" ||
			request.Header.Get("Accept") != "application/json, text/plain, */*" {
			return nil, fmt.Errorf("91Porna API headers mismatch: %+v", request.Header)
		}
		body, err := io.ReadAll(request.Body)
		if err != nil || string(body) != "{}" {
			return nil, fmt.Errorf("91Porna API body = %q, err=%v", body, err)
		}
		return sourceFixtureResponse(request, http.StatusOK, responseBody), nil
	})
	media, err := d.fetchExtraAdult91PornaPlayback(context.Background(), "987654", page)
	if err != nil {
		t.Fatal(err)
	}
	if media.URL != "https://media.example.test/full.m3u8?auth=ok" || len(media.Variants) != 2 ||
		media.Variants[0].URL != "https://media.example.test/hevc.m3u8" ||
		media.Variants[1].URL != "https://media.example.test/preview.m3u8" {
		t.Fatalf("91Porna resolved media = %+v", media)
	}
}

// SupJav 分類只保留最新（全部由 nativeCategories 前置，Chen
// 2026-12-20）；舊存分類仍有效並降級為最新，ppp/madou/91porna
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
		len(extraAdultCategoriesFor(sourceMadou)) < 2 ||
		len(extraAdultCategoriesFor(source91Porna)) < 2 {
		t.Fatal("ppp/madou/91porna categories must be untouched")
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

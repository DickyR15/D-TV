package core

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestNewRestrictedSourceIdentityAndCategories(t *testing.T) {
	for _, source := range []string{sourceAV123, source7MMTV, sourceRou} {
		if !isNewRestrictedSource(source) || !isHuangguoProviderSource(source) {
			t.Fatalf("%s not registered as provider source", source)
		}
		if len(newSourceCategories(source)) == 0 {
			t.Fatalf("%s has no categories", source)
		}
	}
	// hsck123 deleted outright (Chen 2026-12-20) and hsck deleted
	// outright (Chen 2026-12-21): no provider, no categories, no
	// mirror fallback, no search/catalog entry; retired identity
	// only, so old records fail formally as 已停止提供.
	for _, source := range []string{sourceHSck123, sourceHSck} {
		if isNewRestrictedSource(source) || len(newSourceCategories(source)) != 0 ||
			!retiredCatalogSource(source) || validNewSourceID(source, "987") ||
			len(parseNewSourceCards(source, `<a href="/index.php/vod/detail/id/987.html" title="x">x</a>`)) != 0 {
			t.Fatalf("%s must be retired identity only", source)
		}
		if err := retiredSourceError(source); !strings.Contains(err.Error(), "已停止提供") {
			t.Fatalf("%s retired error = %v", source, err)
		}
		engine := &nativeEngine{}
		if _, err := engine.nativeCategories(t.Context(), source, false); err == nil ||
			!strings.Contains(err.Error(), "已停止提供") {
			t.Fatalf("%s categories err = %v", source, err)
		}
	}
	if got := canonicalProviderSource("hsck123.26img.com"); got != sourceHSck123 {
		t.Fatalf("hsck123 legacy host canonical = %q", got)
	}
	// 無碼破解 (reducing-mosaic) is a real category since
	// 2026-12-21: its detail pages carry the SP line (verified
	// live), and its ids parse like every other section.
	if !validNewSourceCategory(source7MMTV, "reducing-mosaic") ||
		!validNewSourceID(source7MMTV, "reducing-mosaic_content/113211/DSOD-166") {
		t.Fatal("7MMTV reducing-mosaic category/id rejected")
	}
	if !validNewSourceID(source7MMTV, "chinese_content/64128/IPZZ-178") {
		t.Fatal("7MMTV detail id rejected")
	}
	if validNewSourceID(source7MMTV, "../etc/passwd") {
		t.Fatal("7MMTV traversal id accepted")
	}
}

func TestParseNewSourceCards(t *testing.T) {
	av := `<div class="card"><div class="card__poster"><a class="card__cover" href="/tw/v/abc-123"><img class="card__img" src="https://icdn.example/cover.jpg"><span class="card__dur">1:23:45</span></a></div><div class="card__body"><h3 class="card__title"><a href="/tw/v/abc-123">ABC-123 測試</a></h3></div></div>`
	items := parseNewSourceCards(sourceAV123, av)
	if len(items) != 1 || items[0].SourceID != "abc-123" || items[0].Remark != "1:23:45" {
		t.Fatalf("123av cards = %+v", items)
	}
	if !strings.Contains(items[0].Title, "ABC-123") {
		t.Fatalf("123av title = %q", items[0].Title)
	}

	seven := `<div class='video'><figure><a target="_top" href="https://7mmtv.sx/zh/chinese_content/64128/IPZZ-178.html"><img class='lazyload' data-src='https://img.example/IPZZ-178.jpg' alt='IPZZ-178 測試作品'></a></figure></div>`
	items = parseNewSourceCards(source7MMTV, seven)
	if len(items) != 1 || items[0].SourceID != "chinese_content/64128/IPZZ-178" {
		t.Fatalf("7mmtv cards = %+v", items)
	}
}

func TestDecode7MMTVPlayID(t *testing.T) {
	const (
		key   = "0123456789abcdef"
		iv    = "fedcba9876543210"
		base  = 22
		xor   = 19
		plain = "AbC_123-xyz"
	)
	padded := []byte(plain)
	pad := aes.BlockSize - len(padded)%aes.BlockSize
	for i := 0; i < pad; i++ {
		padded = append(padded, byte(pad))
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(iv)).CryptBlocks(ciphertext, padded)
	encoded := base64.StdEncoding.EncodeToString(ciphertext)
	var tokens []string
	for _, r := range encoded {
		tokens = append(tokens, strconv.FormatInt(int64(r)^xor, base))
	}
	body := "<script>hcdeedg252=22;hadeedg252=19;" +
		"var argdeqweqweqwe = '" + key + "';" +
		"var hdddedg252 = '" + iv + "';" +
		"mvarr['42_1']=[['a_iframe_id_1','" + strings.Join(tokens, "w") +
		"','<iframe></iframe>','//7mmtv.sx/assets/js/play/play.php?id=','','></iframe>']];</script>"
	got, _, err := decode7MMTVPlayID(body)
	if err != nil {
		t.Fatal(err)
	}
	want := "https://7mmtv.sx/assets/js/play/play.php?id=" + plain
	if got != want {
		t.Fatalf("play URL = %q, want %q", got, want)
	}
}

func TestAV123EpisodesPattern(t *testing.T) {
	body := `<div x-data="player(JSON.parse('[{\"number\":1,\"name\":\"1\",\"url\":\"https://embed.example/e/CODE123?poster=x\"}]'),{})"></div>`
	m := av123EpisodesPattern.FindStringSubmatch(body)
	if len(m) < 2 || !strings.Contains(m[1], "CODE123") {
		t.Fatalf("episodes match = %v", m)
	}
}

func TestParseRouCardsAndUnpack(t *testing.T) {
	body := `<a href="/v/cmxu6rzr0001rmuoo12o7s08h" class="group block"><div class="relative"><img src="https://v.example/cover.jpg" alt="rou 測試作品" loading="lazy"/></div></a>`
	items := parseNewSourceCards(sourceRou, body)
	if len(items) != 1 || items[0].Title != "rou 測試作品" {
		t.Fatalf("rou cards = %+v", items)
	}
	// Build a minimal PNG with a roUd chunk: flag byte + zlib payload.
	var payload bytes.Buffer
	payload.WriteByte(1)
	zw := zlib.NewWriter(&payload)
	_, _ = zw.Write([]byte("#EXTM3U\n"))
	_ = zw.Close()
	var png bytes.Buffer
	png.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	writeChunk := func(kind string, data []byte) {
		var header [4]byte
		binary.BigEndian.PutUint32(header[:], uint32(len(data)))
		png.Write(header[:])
		png.WriteString(kind)
		png.Write(data)
		png.Write([]byte{0, 0, 0, 0})
	}
	writeChunk("IHDR", make([]byte, 13))
	writeChunk("roUd", payload.Bytes())
	writeChunk("IEND", nil)
	out, ok := unpackPNGWrapped(png.Bytes())
	if !ok || string(out) != "#EXTM3U\n" {
		t.Fatalf("unpack = %q ok=%v", out, ok)
	}
	if _, ok := unpackPNGWrapped([]byte("not png")); ok {
		t.Fatal("non-PNG accepted")
	}
}

// rou playback resolves straight from the playlist endpoint: no
// SPA detail fetch in between, and one transient 503 is retried
// (Chen 2026-12-21: catalog normal, playback failed before any
// stream session existed).
func TestResolveRouMediaSkipsDetailAndRetries(t *testing.T) {
	wrap := func(playlist string) []byte {
		var payload bytes.Buffer
		payload.WriteByte(1)
		zw := zlib.NewWriter(&payload)
		_, _ = zw.Write([]byte(playlist))
		_ = zw.Close()
		var png bytes.Buffer
		png.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
		writeChunk := func(kind string, data []byte) {
			var header [4]byte
			binary.BigEndian.PutUint32(header[:], uint32(len(data)))
			png.Write(header[:])
			png.WriteString(kind)
			png.Write(data)
			png.Write([]byte{0, 0, 0, 0})
		}
		writeChunk("IHDR", make([]byte, 13))
		writeChunk("roUd", payload.Bytes())
		writeChunk("IEND", nil)
		return png.Bytes()
	}
	playlist := "#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:8.0,\nhttps://cdn.example/hls/x/C-000.png\n#EXT-X-ENDLIST\n"
	var paths []string
	attempts := 0
	downloader := &Downloader{client: &http.Client{Transport: nativeStreamRoundTripperFunc(
		func(request *http.Request) (*http.Response, error) {
			paths = append(paths, request.URL.Path)
			attempts++
			status := http.StatusOK
			body := wrap(playlist)
			if attempts == 1 {
				status = http.StatusServiceUnavailable
				body = []byte("busy")
			}
			return &http.Response{
				StatusCode: status,
				Header:     http.Header{"Content-Type": {"image/png"}},
				Body:       io.NopCloser(bytes.NewReader(body)),
				Request:    request,
			}, nil
		})}}
	media, err := downloader.resolveNewSourceMedia(context.Background(),
		Task{DramaID: "rou:cmxu6rzr0001rmuoo12o7s08h"})
	if err != nil {
		t.Fatalf("resolve rou: %v", err)
	}
	if media.Playlist != playlist || media.Duration <= 0 {
		t.Fatalf("media playlist/duration = %q %v", media.Playlist, media.Duration)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want one retry", attempts)
	}
	for _, path := range paths {
		if !strings.HasPrefix(path, "/api/hls/") {
			t.Fatalf("unexpected fetch %q: detail page must not be fetched", path)
		}
	}
	// A playlist with no segments fails formally, never plays empty.
	downloader.client = &http.Client{Transport: nativeStreamRoundTripperFunc(
		func(request *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"image/png"}},
				Body:       io.NopCloser(bytes.NewReader(wrap("#EXTM3U\n#EXT-X-ENDLIST\n"))),
				Request:    request,
			}, nil
		})}
	if _, err := downloader.resolveRouMedia(context.Background(),
		"cmxu6rzr0001rmuoo12o7s08h"); err == nil {
		t.Fatal("segment-less playlist accepted")
	}
}

func TestNewSourceBatch20261220IdentityAndCategories(t *testing.T) {
	for _, source := range []string{sourceXMOREX, sourceSex8zy} {
		if !isNewRestrictedSource(source) || !isHuangguoProviderSource(source) {
			t.Fatalf("%s not registered as native restricted source", source)
		}
		if len(newSourceCategories(source)) == 0 {
			t.Fatalf("%s has no categories", source)
		}
		for _, category := range newSourceCategories(source) {
			if !validNewSourceCategory(source, category.ID) {
				t.Fatalf("%s category %q rejected", source, category.ID)
			}
		}
		if validNewSourceCategory(source, "no-such-category") {
			t.Fatalf("%s accepted unknown category", source)
		}
	}
	// Human-verification batch: identity registered, not native.
	for _, source := range []string{sourceGetAV, source5lxtv, sourceJavrate, sourceHuaduys, sourceXO} {
		if isNewRestrictedSource(source) || !isHuangguoProviderSource(source) {
			t.Fatalf("%s verification-source identity wrong", source)
		}
		if _, ok := verificationSiteFor(source); !ok {
			t.Fatalf("%s missing verification session site", source)
		}
	}
	if got := canonicalProviderSource("tw.xmorex.com"); got != sourceXMOREX {
		t.Fatalf("xmorex canonical = %q", got)
	}
	if got := canonicalProviderSource("www.sex8zy.com"); got != sourceSex8zy {
		t.Fatalf("sex8zy mirror canonical = %q", got)
	}
	// hsck/hsck123 hosts resolve to the retired identities for
	// old records only; neither is an entry any more.
	if got := canonicalProviderSource("www.hsck.la"); got != sourceHSck {
		t.Fatalf("hsck canonical = %q", got)
	}
	if got := canonicalProviderSource("hsck123.25img.com"); got != sourceHSck123 {
		t.Fatalf("hsck123 canonical = %q", got)
	}
	if validNewSourceID(sourceXMOREX, "../etc/passwd") || validNewSourceID(sourceSex8zy, "1;drop") {
		t.Fatal("traversal/injection id accepted")
	}
}

func TestParseXMOREXCardsAndStream(t *testing.T) {
	body := `<div class="video"><a href="/video/0123456789abcdef0123" title="XMOREX 測試作品"><img src="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg" alt="XMOREX 測試作品"></a></div>` +
		`<div class="video"><a href="https://tw.xmorex.com/video/aaaaaaaaaaaaaaaaaaaa"><img data-src="https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg" alt="第二部"></a><h3>第二部標題</h3></div>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 2 {
		t.Fatalf("xmorex cards = %+v", items)
	}
	if items[0].SourceID != "0123456789abcdef0123" || items[0].Title != "XMOREX 測試作品" ||
		items[0].Cover != "https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg" {
		t.Fatalf("xmorex card0 = %+v", items[0])
	}
	if items[1].Cover != "https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg" {
		t.Fatalf("xmorex card1 cover = %q", items[1].Cover)
	}
	want := "https://tw.xmorex.com/media/videos/v_0123456789abcdef0123.m3u8"
	if got := xmorexStreamURL("0123456789abcdef0123"); got != want {
		t.Fatalf("xmorex stream = %q, want %q", got, want)
	}
	if got := newSourceDetailURL(sourceXMOREX, "0123456789abcdef0123"); got != "https://tw.xmorex.com/video/0123456789abcdef0123" {
		t.Fatalf("xmorex detail = %q", got)
	}
}

func TestParseMacCMSCardsAndStream(t *testing.T) {
	sex8zy := `<li><a class="stui-vodlist__thumb lazyload" href="/index.php/voddetail/12345.html" title="sex8zy 測試" data-original="https://img.example/s.jpg"><span class="pic-text text-right">HD</span></a><h4 class="title"><a href="/index.php/voddetail/12345.html">sex8zy 測試</a></h4></li>` +
		`<li><a class="stui-vodlist__thumb" href="/index.php/voddetail/678.html" title="無海報作品"></a></li>`
	items := parseNewSourceCards(sourceSex8zy, sex8zy)
	if len(items) != 2 || items[0].SourceID != "12345" || items[0].Title != "sex8zy 測試" ||
		items[0].Cover != "https://img.example/s.jpg" || items[0].Remark != "HD" {
		t.Fatalf("sex8zy cards = %+v", items)
	}
	// No list poster: cover stays empty for detail cover repair.
	if items[1].Cover != "" {
		t.Fatalf("sex8zy posterless cover = %q", items[1].Cover)
	}
	// Player variable with escaped slashes.
	play := `<script>var player_aaaa={"flag":"play","url":"https:\/\/cdn.example.com\/vod\/abc\/index.m3u8","url_next":""}</script>`
	if got := macCMSStreamURL(play, "https://sex8zy1.com/index.php/vodplay/12345-1-1.html"); got != "https://cdn.example.com/vod/abc/index.m3u8" {
		t.Fatalf("macCMS stream = %q", got)
	}
	// Percent-encoded stream address.
	encoded := `<script>var player_data={"url":"https%3A%2F%2Fcdn.example.com%2Fvod%2Fdef%2Findex.m3u8"}</script>`
	if got := macCMSStreamURL(encoded, "https://sex8zy1.com/index.php/vodplay/12345-1-1.html"); got != "https://cdn.example.com/vod/def/index.m3u8" {
		t.Fatalf("macCMS encoded stream = %q", got)
	}
	if got := macCMSPlayURL(sourceSex8zy, "12345"); got != "https://sex8zy1.com/index.php/vodplay/12345-1-1.html" {
		t.Fatalf("sex8zy play URL = %q", got)
	}
}

// Chen 2026-12-23 sex8zy: catalog poster normal, detail poster
// gone; description carried a site-promo/domain tail. Detail
// cover binds only by this work's id thumb (or og/video
// poster), never a related rail thumb; promo tails strip
// without harming a real intro.
func TestSex8zyDetailCoverAndDescription(t *testing.T) {
	body := `<a class="stui-vodlist__thumb" href="/index.php/vodplay/12345-1-1.html" data-original="https://img.example/own.jpg"></a>` +
		`<a class="stui-vodlist__thumb" href="/index.php/voddetail/999.html" data-original="https://img.example/rail.jpg"></a>` +
		`<a href="/index.php/voddetail/12345.html"><img data-original="https://img.example/own2.jpg" src="/static/lazy.png"></a>`
	covers := sex8zyDetailCoverCandidates(body, "https://sex8zy1.com/index.php/voddetail/12345.html", "12345")
	if len(covers) != 2 || covers[0] != "https://img.example/own.jpg" ||
		covers[1] != "https://img.example/own2.jpg" {
		t.Fatalf("sex8zy detail covers = %v", covers)
	}
	for _, tc := range []struct{ in, want string }{
		{"日韓無碼 測試標題_杏吧資源站-永久域名:www.sex8zy.com", "日韓無碼 測試標題"},
		{"真正的作品簡介，內容完整。-最新域名：example.com", "真正的作品簡介，內容完整。"},
		{"真正的作品簡介提到官網限定內容，繼續介紹劇情。", "真正的作品簡介提到官網限定內容，繼續介紹劇情。"},
		{"作品簡介 www.example.com", "作品簡介"},
		{"純簡介沒有宣傳", "純簡介沒有宣傳"},
	} {
		if got := cleanNewSourceDescription(tc.in); got != tc.want {
			t.Fatalf("cleanNewSourceDescription(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	// Posterless detail answer keeps the same-id catalog poster
	// for sex8zy; other strict sources keep clearing.
	previous := nativeDrama{ID: "sex8zy:12345", Source: sourceSex8zy, Cover: "https://img.example/own.jpg"}
	fresh := nativeDrama{ID: "sex8zy:12345", Source: sourceSex8zy}
	if got := mergeNativeDrama(previous, fresh); got.Cover != previous.Cover {
		t.Fatalf("sex8zy merge cover = %q", got.Cover)
	}
	// 123AV promo boilerplate (Chen 2026-12-23) drops whole;
	// a real intro sentence beside it survives.
	if got := cleanNewSourceDescription("在 123AV 高畫質線上觀看 JAV 與日本 AV，數千部影片每日更新，無需註冊即可免費觀看。立即開始線上播放。"); got != "" {
		t.Fatalf("123av promo desc = %q", got)
	}
	if got := cleanNewSourceDescription("麻豆社-真正的作品簡介。"); got != "真正的作品簡介。" {
		t.Fatalf("madou prefix desc = %q", got)
	}
	if got := cleanNewSourceDescription("ABC-123 有碼 120分鐘。《視色》免費線上觀看。"); got != "ABC-123 有碼 120分鐘。" {
		t.Fatalf("shise promo tail = %q", got)
	}
	if got := cleanNewSourceDescription("無限免費高畫質影片線上播放。"); got != "" {
		t.Fatalf("rou promo desc = %q", got)
	}
	if got := cleanNewSourceDescription("精心挑選亞洲素人AV，每日更新，免費看到飽。"); got != "" {
		t.Fatalf("ppp promo desc = %q", got)
	}
	if got := cleanNewSourceDescription("真正的作品簡介，介紹劇情。無需註冊即可免費觀看，每日更新。"); got != "真正的作品簡介，介紹劇情。" {
		t.Fatalf("mixed desc = %q", got)
	}
	previous = nativeDrama{ID: "xmorex:abc", Source: sourceXMOREX, Cover: "https://img.example/own.jpg"}
	fresh = nativeDrama{ID: "xmorex:abc", Source: sourceXMOREX}
	if got := mergeNativeDrama(previous, fresh); got.Cover != "" {
		t.Fatalf("xmorex merge cover = %q, want cleared", got.Cover)
	}
}

// SP play pages list quality sources lowest-first with the site
// player defaulting to 720; the resolver must pick 720, not the
// first .m3u8 on the page (Chen 2026-12-20: 480P vs website 720P).
func TestParse7MMTVQualitySourcesPicksHighest(t *testing.T) {
	body := `<script>const videoSources = [
		{src: 'https://cdn.example/480.m3u8',type: 'application/x-mpegURL', size: 480},{src: 'https://cdn.example/720.m3u8',type: 'application/x-mpegURL', size: 720},
	  ];
	quality: { default: 720, options: sources.map(source => source.size) }</script>`
	sources := parse7MMTVQualitySources(body, "https://7mmtv.sx/assets/js/play/play.php?id=x")
	if len(sources) != 2 || sources[0].quality != 720 || sources[0].url != "https://cdn.example/720.m3u8" ||
		sources[1].quality != 480 {
		t.Fatalf("quality sources = %+v, want 720 first then 480 fallback", sources)
	}
	// SW embed shape without videoSources: generic scan, quality 0.
	sources = parse7MMTVQualitySources(
		`<script>source='https://cdn.example/master.m3u8'</script>`, "https://embed.example/e/x")
	if len(sources) != 1 || sources[0].quality != 0 {
		t.Fatalf("embed fallback sources = %+v", sources)
	}
}

// A master playlist must be locked to its highest variant:
// RESOLUTION height decides, BANDWIDTH breaks ties and decides
// when RESOLUTION is absent; low/preview variants are dropped.
func TestLock7MMTVHighestVariant(t *testing.T) {
	master := "#EXTM3U\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=854x480\n480/index.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=2500000,RESOLUTION=1280x720\n720/index.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=400000,RESOLUTION=640x360\n360/index.m3u8\n"
	locked := lock7MMTVHighestVariant(providerMedia{URL: "https://cdn.example/master.m3u8", Playlist: master})
	if locked.Quality != 720 || !strings.Contains(locked.Playlist, "720/index.m3u8") ||
		strings.Contains(locked.Playlist, "480/index.m3u8") || strings.Contains(locked.Playlist, "360/index.m3u8") {
		t.Fatalf("locked master = quality %d playlist %q", locked.Quality, locked.Playlist)
	}
	bandwidthOnly := "#EXTM3U\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=2500000\n720/index.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=800000\n480/index.m3u8\n"
	locked = lock7MMTVHighestVariant(providerMedia{URL: "https://cdn.example/master.m3u8", Playlist: bandwidthOnly})
	if !strings.Contains(locked.Playlist, "720/index.m3u8") || strings.Contains(locked.Playlist, "480/index.m3u8") {
		t.Fatalf("bandwidth-only master locked to %q", locked.Playlist)
	}
	media := "#EXTM3U\n#EXTINF:5,\nseg1.ts\n"
	if got := lock7MMTVHighestVariant(providerMedia{Playlist: media}); got.Playlist != media {
		t.Fatalf("media playlist changed: %q", got.Playlist)
	}
}

// Every restricted source's chip row: 全部 first, no source-name
// chip, no duplicate names, and no chip for the category 全部
// already loads （全部/最新同目錄）.
func TestRestrictedCategoryChipsNoDuplicates(t *testing.T) {
	engine := &nativeEngine{}
	for _, source := range []string{
		sourceAV123, source7MMTV, sourceRou,
		sourceXMOREX, sourceSex8zy,
	} {
		categories, err := engine.nativeCategories(t.Context(), source, false)
		if err != nil {
			t.Fatalf("%s categories: %v", source, err)
		}
		// XMOREX has no 全部 chip: 最近更新 (id recent) is the
		// first chip (Chen 2026-12-21).
		firstChip, firstID := "全部", ""
		if source == sourceXMOREX {
			firstChip, firstID = "最近更新", "recent"
		}
		if len(categories) < 2 || categories[0].Name != firstChip || categories[0].ID != firstID {
			t.Fatalf("%s chips = %+v, want %s first", source, categories, firstChip)
		}
		seen := map[string]bool{}
		for _, category := range categories {
			if seen[category.Name] {
				t.Fatalf("%s duplicate chip %q in %+v", source, category.Name, categories)
			}
			seen[category.Name] = true
			if strings.EqualFold(category.Name, newSourceName(source)) {
				t.Fatalf("%s source-name chip %q", source, category.Name)
			}
			if category.ID != "" && category.ID == newSourceDefaultCategory(source) {
				t.Fatalf("%s chip %q duplicates the 全部 catalog", source, category.Name)
			}
		}
		if key := nativeCatalogKey(source, newSourceDefaultCategory(source)); key != nativeCatalogKey(source, "") {
			t.Fatalf("%s default catalog key %q != 全部 key", source, key)
		}
	}
}

// 123AV posters: lazy data-src beats a logo src, and a logo-only
// card keeps an empty cover instead of caching the logo.
func TestParseAV123CardCoverSkipsLogo(t *testing.T) {
	body := `<div class="card"><a class="card__cover" href="/tw/v/abc-123"><img class="card__img" src="https://123av.com/assets/123av/logo-square.png" data-src="https://icdn.example/real.jpg"><span class="card__dur">1:00:00</span></a><div class="card__body"><h3 class="card__title"><a href="/tw/v/abc-123">ABC-123</a></h3></div></div>` +
		`<div class="card"><a class="card__cover" href="/tw/v/def-456"><img class="card__img" src="https://123av.com/assets/123av/logo-square.png"><span class="card__dur">1:00:00</span></a><div class="card__body"><h3 class="card__title"><a href="/tw/v/def-456">DEF-456</a></h3></div></div>`
	items := parseNewSourceCards(sourceAV123, body)
	if len(items) != 2 {
		t.Fatalf("123av cards = %+v", items)
	}
	if items[0].Cover != "https://icdn.example/real.jpg" {
		t.Fatalf("123av cover = %q, want data-src poster", items[0].Cover)
	}
	if items[1].Cover != "" {
		t.Fatalf("123av logo-only cover = %q, want empty", items[1].Cover)
	}
	if !providerCoverLooksLikePlaceholder("https://123av.com/assets/123av/logo-square.png") {
		t.Fatal("123AV logo not recognized as placeholder")
	}
	if providerCoverLooksLikePlaceholder("https://icdn.example/catalogo.jpg") {
		t.Fatal("legit catalogo poster misread as logo placeholder")
	}
}

// 123AV chips match the official navigation (names/order), 全部 is
// /tw/all （全部作品）, and every category maps to its verified
// listing URL shape.
func TestAV123OfficialCategories(t *testing.T) {
	// Chen 2026-12-20/21: no 趨勢/今天/本週/本月/新發布/站名 chip,
	// 最近加入 (not 最近添加), 業餘/無碼 big categories present.
	want := []nativeCategory{
		{ID: "hot", Name: "熱門"},
		{ID: "recent", Name: "最近加入"},
		{ID: "amateur", Name: "業餘"},
		{ID: "censored", Name: "有碼"},
		{ID: "uncensored", Name: "無碼"},
		{ID: "uncensored-leaked", Name: "無碼洩露"},
	}
	got := newSourceCategories(sourceAV123)
	if len(got) != len(want) {
		t.Fatalf("123av categories = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("123av category[%d] = %+v, want %+v", i, got[i], want[i])
		}
		if !validNewSourceCategory(sourceAV123, want[i].ID) {
			t.Fatalf("123av category %q rejected", want[i].ID)
		}
	}
	urls := map[string]string{
		"": "https://123av.com/tw/all",
		// 新發布 deleted 2026-12-21: old selection lands on 全部.
		"new":    "https://123av.com/tw/all",
		"新發布":    "https://123av.com/tw/all",
		"hot":    "https://123av.com/tw/hot",
		"recent": "https://123av.com/tw/recent",
		// Retired 趨勢 windows normalize to 全部, never their
		// old sort listings.
		"today":             "https://123av.com/tw/all",
		"week":              "https://123av.com/tw/all",
		"month":             "https://123av.com/tw/all",
		"趨勢":                "https://123av.com/tw/all",
		"最近添加":              "https://123av.com/tw/recent",
		"censored":          "https://123av.com/tw/censored",
		"uncensored":        "https://123av.com/tw/uncensored",
		"uncensored-leaked": "https://123av.com/tw/uncensored-leaked",
	}
	for category, wantURL := range urls {
		if got := av123CatalogURL(category); got != wantURL {
			t.Fatalf("av123CatalogURL(%q) = %q, want %q", category, got, wantURL)
		}
	}
	// 全部/熱門/最近加入 are distinct catalogs.
	seenURLs := map[string]bool{}
	for _, category := range []string{"", "hot", "recent"} {
		u := av123CatalogURL(category)
		if seenURLs[u] {
			t.Fatalf("123av category %q duplicates another catalog %q", category, u)
		}
		seenURLs[u] = true
	}
	for _, legacy := range []string{"today", "week", "month", "趨勢", "123AV", "new", "新發布"} {
		if normalizeAV123Category(legacy) != "" || nativeCatalogKey(sourceAV123, legacy) != sourceAV123 {
			t.Fatalf("legacy 123av selection %q must normalize to 全部", legacy)
		}
	}
	if nativeCatalogKey(sourceAV123, "最近添加") != sourceAV123+"|recent" {
		t.Fatal("old 最近添加 cache key must normalize to recent")
	}
	if newSourceDefaultCategory(sourceAV123) != "" {
		t.Fatal("123AV 全部 (/tw/all) must stay its own catalog")
	}
}

func TestAV123UnderscoreIDAccepted(t *testing.T) {
	if !validNewSourceID(sourceAV123, "1pondo-121926_001") {
		t.Fatal("123AV underscore id rejected")
	}
	if validNewSourceID(sourceAV123, "../etc") {
		t.Fatal("123AV traversal id accepted")
	}
}

// 業餘/無碼 merged catalog: subcategory pages interleave, duplicate
// titles across subcategories collapse, and paging continues while
// any subcategory returns a full page (complete union).
func TestAV123MergedCatalogDedupAndPaging(t *testing.T) {
	mk := func(prefix string, n int) []Drama {
		var items []Drama
		for i := 0; i < n; i++ {
			id := prefix + "-" + strconv.Itoa(i)
			items = append(items, Drama{ID: "123av:" + id, SourceID: id, Cover: "https://icdn.example/" + id + ".jpg"})
		}
		return items
	}
	siro := mk("siro", 12)
	luxu := append([]Drama{siro[0]}, mk("luxu", 3)...) // cross-sub duplicate
	items, more := mergeAV123CatalogPages([][]Drama{siro, luxu, nil})
	if !more {
		t.Fatal("full subcategory page must report more")
	}
	if len(items) != 15 {
		t.Fatalf("merged items = %d, want 15 deduped", len(items))
	}
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.SourceID] || item.Cover == "" {
			t.Fatalf("duplicate or posterless merged item %+v", item)
		}
		seen[item.SourceID] = true
	}
	// siro-0, (luxu duplicate skipped), siro-1, luxu-0, …
	if items[0].SourceID != "siro-0" || items[2].SourceID != "luxu-0" {
		t.Fatalf("merged page not interleaved: %s, %s", items[0].SourceID, items[1].SourceID)
	}
	// Last pages: no full page -> no more, union still complete.
	items, more = mergeAV123CatalogPages([][]Drama{mk("ara", 2), mk("s-cute", 1)})
	if more || len(items) != 3 {
		t.Fatalf("tail merge = %d items more=%v", len(items), more)
	}
	// Known fallback subcategory lists cover Chen's examples.
	if len(av123AmateurSubcategories) != 8 || len(av123UncensoredSubcategories) != 8 {
		t.Fatal("subcategory fallback lists must hold 8+8 entries")
	}
}

// Nav discovery: subcategory anchors resolve to their listing
// paths; detail/external/other anchors are ignored.
func TestAV123NavSubcategoryParsing(t *testing.T) {
	body := `<nav>
	<a href="/tw/tags/siro">SIRO</a><a href="/tw/tags/gana">200GANA</a>
	<a href="https://123av.com/tw/tags/s-cute">S-CUTE</a>
	<a href="/tw/tags/fc2">FC2</a><a href="/tw/tags/tokyohot">Tokyo Hot</a>
	<a href="/tw/v/siro-123">SIRO</a>
	<a href="https://evil.example/tw/tags/luxu">LUXU</a>
	<a href="/tw/actresses">女演員</a></nav>`
	found := parseAV123NavSubcategories(body)
	if len(found["amateur"]) != 3 || len(found["uncensored"]) != 2 {
		t.Fatalf("nav subcategories = %+v", found)
	}
	for _, paths := range found {
		for _, path := range paths {
			if strings.Contains(path, "/v/") || strings.Contains(path, "evil") {
				t.Fatalf("unsafe nav path %q", path)
			}
		}
	}
}

// Underscore-id cards （無碼 1pondo/pacopacomama) must parse with
// posters; dropping them made 無碼 look incomplete.
func TestAV123UnderscoreCardParses(t *testing.T) {
	body := `<div class="card"><a class="card__cover" href="/tw/v/1pondo-121926_001"><img data-src="https://icdn.example/p.jpg"><span class="card__dur">1:00:00</span></a><div class="card__body"><h3 class="card__title"><a href="/tw/v/1pondo-121926_001">1pondo 121926_001</a></h3></div></div>`
	items := parseNewSourceCards(sourceAV123, body)
	if len(items) != 1 || items[0].SourceID != "1pondo-121926_001" || items[0].Cover == "" {
		t.Fatalf("underscore card = %+v", items)
	}
}

// rou relaunched as a SPA (2026-12-20): catalog/category/search
// pages carry videos only in the embedded SSR stream. Both object
// shapes must parse with title, poster and duration remark.
func TestParseRouEmbeddedCards(t *testing.T) {
	list := `videos:$R[17]=[$R[18]={id:"cmxu6rzr0001rmuoo12o7s08h",vid:null,name:"測試作品 \"引號\"",tags:$R[19]=["自拍流出"],duration:1112.2,createdAt:"2026-12-19T08:59:56.220Z",viewCount:14433,likeCount:36,seriesId:null,episode:null,sources:$R[20]=[$R[21]={resolution:720}],coverImageUrl:"https://v.example/m/abc/rs:fit:640:0:0:0/cover.jpg"},$R[22]={id:"cmxu6mgrg001omuoo7jutt1ff",vid:null,name:"第二部",tags:$R[23]=["國產AV"],duration:65,coverImageUrl:"https://v.example/m/def/cover.jpg"}]`
	items := parseNewSourceCards(sourceRou, list)
	if len(items) != 2 || items[0].SourceID != "cmxu6rzr0001rmuoo12o7s08h" ||
		items[0].Title != `測試作品 "引號"` || items[0].Remark != "18:32" ||
		items[0].Cover != "https://v.example/m/abc/rs:fit:640:0:0:0/cover.jpg" ||
		items[1].Cover != "https://v.example/m/def/cover.jpg" {
		t.Fatalf("rou embedded list cards = %+v", items)
	}
	search := `videos:$R[17]=[$R[18]={createdAt:"2021-02-15T07:50:10Z",duration:3359.232,groupId:"ckslpznso16354w8ap8c7ulo6",id:"ckslpznso16354w8ap8c7ulo6",isEpisode:!1,likeCount:158,name:"麻豆測試",nameZh:"麻豆测试",sources:$R[19]=[$R[20]={resolution:720}],tags:$R[22]=["國產AV","麻豆傳媒"],viewCount:477777,coverImageUrl:"https://v.example/m/ghi/cover.jpg"}]`
	items = parseNewSourceCards(sourceRou, search)
	if len(items) != 1 || items[0].Title != "麻豆測試" || items[0].Remark != "55:59" ||
		items[0].Cover != "https://v.example/m/ghi/cover.jpg" {
		t.Fatalf("rou embedded search cards = %+v", items)
	}
	// SPA shell without embedded videos parses empty; the catalog
	// fetch turns that into a formal error, never a cached empty.
	if items := parseNewSourceCards(sourceRou, `<html><script src="/assets/index.js"></script></html>`); len(items) != 0 {
		t.Fatalf("rou shell cards = %+v", items)
	}
}

func TestNewSourceEmptyCatalogErrorCauses(t *testing.T) {
	if err := newSourceEmptyCatalogError(sourceRou, "<title>Just a moment...</title>cloudflare _cf_chl_opt"); !strings.Contains(err.Error(), "瀏覽器驗證") {
		t.Fatalf("verification error = %v", err)
	}
	if err := newSourceEmptyCatalogError(sourceRou, strings.Repeat("<div>shell</div>", 400)); !strings.Contains(err.Error(), "格式可能已變更") {
		t.Fatalf("format error = %v", err)
	}
	if err := newSourceEmptyCatalogError(sourceRou, ""); !strings.Contains(err.Error(), "沒有回傳目錄內容") {
		t.Fatalf("empty-body error = %v", err)
	}
}

// sex8zy zones are MacCMS parent types 1/69/56/79/90 (2-5 are
// empty) and its 全部 catalog aggregates instead of aliasing
// the first zone. (hsck, formerly types 1..5 here, was deleted
// outright 2026-12-21; see the retired-identity assertions.)
func TestSex8zyOfficialCategories(t *testing.T) {
	wantSex := []nativeCategory{
		{ID: "1", Name: "視頻一區"}, {ID: "69", Name: "視頻二區"},
		{ID: "56", Name: "視頻三區"}, {ID: "79", Name: "視頻四區"},
		{ID: "90", Name: "視頻五區"},
	}
	gotSex := newSourceCategories(sourceSex8zy)
	if len(gotSex) != len(wantSex) {
		t.Fatalf("sex8zy categories = %+v", gotSex)
	}
	for i, want := range wantSex {
		if gotSex[i] != want {
			t.Fatalf("sex8zy category %d = %+v, want %+v", i, gotSex[i], want)
		}
	}
	// 全部 is an aggregate: no default-category alias, so 一區
	// keeps its own chip beside 全部.
	if newSourceDefaultCategory(sourceSex8zy) != "" {
		t.Fatalf("sex8zy 全部 must aggregate, not alias %q", newSourceDefaultCategory(sourceSex8zy))
	}
	// Legacy sex8zy zone ids normalize to real ids and share
	// their cache entry.
	for legacy, want := range map[string]string{"2": "69", "3": "56", "4": "79", "5": "90", "視頻一區": "1"} {
		if !validNewSourceCategory(sourceSex8zy, legacy) ||
			normalizeSex8zyCategory(legacy) != want ||
			nativeCatalogKey(sourceSex8zy, legacy) != sourceSex8zy+"|"+want {
			t.Fatalf("sex8zy legacy %q must normalize to %q", legacy, want)
		}
	}
	engine := &nativeEngine{}
	chips, err := engine.nativeCategories(t.Context(), sourceSex8zy, false)
	if err != nil || len(chips) != 6 || chips[0].Name != "全部" || chips[1].Name != "視頻一區" {
		t.Fatalf("sex8zy chips = %+v err=%v", chips, err)
	}
}

// XMOREX top level is only 最近更新/無碼/素人 (Chen 2026-12-21):
// no 全部， no 日本AV, no 無碼流出 chip; retired selections
// normalize to their current catalog.
func TestXMOREXOfficialCategories(t *testing.T) {
	engine := &nativeEngine{}
	chips, err := engine.nativeCategories(t.Context(), sourceXMOREX, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []nativeCategory{
		{ID: "recent", Name: "最近更新"},
		{ID: "uncensored", Name: "無碼"},
		{ID: "amateur", Name: "素人"},
	}
	if len(chips) != len(want) {
		t.Fatalf("xmorex chips = %+v", chips)
	}
	for i := range want {
		if chips[i] != want[i] {
			t.Fatalf("xmorex chip %d = %+v, want %+v", i, chips[i], want[i])
		}
	}
	for _, legacy := range []string{"japanese", "日本AV", "全部", ""} {
		if !validNewSourceCategory(sourceXMOREX, legacy) ||
			normalizeXMOREXCategory(legacy) != "recent" ||
			nativeCatalogKey(sourceXMOREX, legacy) != sourceXMOREX+"|recent" {
			t.Fatalf("xmorex legacy %q must normalize to 最近更新", legacy)
		}
	}
	// Deleted 無碼流出 top chip and subcategory names normalize to
	// their parent; they survive only in 排序與篩選.
	for legacy, want := range map[string]string{
		"uncensored-leak": "uncensored", "無碼流出": "uncensored",
		"FC2": "uncensored", "一本道": "uncensored",
		"SIRO": "amateur", "PRESTIGE PREMIUM": "amateur",
	} {
		if normalizeXMOREXCategory(legacy) != want ||
			nativeCatalogKey(sourceXMOREX, legacy) != sourceXMOREX+"|"+want {
			t.Fatalf("xmorex legacy %q must normalize to %q", legacy, want)
		}
	}
	if !validNewSourceCategory(sourceXMOREX, "amateur") {
		t.Fatal("xmorex 素人 category rejected")
	}
}

// Chen 2026-12-23 5lxtv H動漫共3集 detail only 1 episode:
// the detail page's own episode selector (#aio-chips / EPS)
// binds chapters when one is this work's slug.
func TestParse5lxtvEpisodeChapters(t *testing.T) {
	body := `<div id="aio-chips"><a href="/videos/work-2" data-i="0" title="第2集">02</a>` +
		`<a href="/videos/work-3" data-i="1" title="第3集">03</a></div>` +
		`<a href="/videos/other-1" title="第1集">rail</a>` +
		`<script>var EPS=[{"n":2,"s":"work-2","h":"/videos/work-2"},{"n":3,"s":"work-3","h":"/videos/work-3"}], CUR=0</script>`
	chapters := parse5lxtvEpisodeChapters(body, "https://5lxtv.com/videos/work-2", "work-2")
	if len(chapters) != 2 || chapters[0].Title != "第2集" ||
		chapters[1].PageURL != "https://5lxtv.com/videos/work-3" {
		t.Fatalf("5lxtv chapters = %+v", chapters)
	}
	// Another work's selector never binds.
	if got := parse5lxtvEpisodeChapters(body, "https://5lxtv.com/videos/nope-9", "nope-9"); got != nil {
		t.Fatalf("unbound 5lxtv chapters = %+v", got)
	}
	if !validNewSourceID(source5lxtv, "work-2") ||
		newSourceDetailURL(source5lxtv, "work-2") != "https://5lxtv.com/videos/work-2" {
		t.Fatal("5lxtv detail identity")
	}
}

// Chen 2026-12-24: 5lxtv detail still 1 episode when the EPS
// shape drifted. Field order/quotes/case and uppercase slugs
// parse; an EPS segment that is short or unbound still unions
// with the chips; chips accept title-before-href and 第N話/回.
func TestParse5lxtvEpisodeChaptersShapes(t *testing.T) {
	// Reordered fields, single quotes, uppercase keys/slug,
	// quoted number, no CUR tail.
	body := `<script>var EPS = [ {'H':'/videos/Work-1','N':'1'}, {s:"Work-2", n:2}, {"h":"https://5lxtv.com/videos/Work-3","n":3} ];</script>`
	chapters := parse5lxtvEpisodeChapters(body, "https://5lxtv.com/videos/Work-1", "Work-1")
	if len(chapters) != 3 || chapters[2].PageURL != "https://5lxtv.com/videos/Work-3" {
		t.Fatalf("EPS shape chapters = %+v", chapters)
	}
	// EPS segment unbound (episodes 2-3 only): chips union
	// brings in this work's episode 1; title before href,
	// 第N話/回 titles, single-quoted container id.
	body = `<div id='aio-chips'><a title="第1話" href="/videos/work-1">01</a>` +
		`<a title='第2回' href='/videos/work-2'>02</a></div>` +
		`<script>var EPS=[{"n":2,"h":"/videos/work-2"},{"n":3,"h":"/videos/work-3"}], CUR=1</script>`
	chapters = parse5lxtvEpisodeChapters(body, "https://5lxtv.com/videos/work-1", "work-1")
	if len(chapters) != 3 || chapters[0].PageURL != "https://5lxtv.com/videos/work-1" {
		t.Fatalf("EPS+chips union chapters = %+v", chapters)
	}
	// EPS short (<2): chips alone still bind.
	body = `<div id="aio-chips"><a href="/videos/work-1" title="第1集">01</a>` +
		`<a href="/videos/work-2" title="第2集">02</a></div>` +
		`<script>var EPS=[{"n":1,"h":"/videos/work-1"}], CUR=0</script>`
	chapters = parse5lxtvEpisodeChapters(body, "https://5lxtv.com/videos/work-1", "work-1")
	if len(chapters) != 2 {
		t.Fatalf("short EPS chapters = %+v", chapters)
	}
	// Uppercase/longer slug identity is valid.
	longSlug := "Work-" + strings.Repeat("Ab1-", 30) + "Z9"
	if !validNewSourceID(source5lxtv, longSlug) {
		t.Fatalf("long uppercase slug rejected: %s", longSlug)
	}
}

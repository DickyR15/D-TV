package core

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"strconv"
	"strings"
	"testing"
)

func TestNewRestrictedSourceIdentityAndCategories(t *testing.T) {
	for _, source := range []string{sourceHSck123, sourceAV123, source7MMTV, sourceRou} {
		if !isNewRestrictedSource(source) || !isHuangguoProviderSource(source) {
			t.Fatalf("%s not registered as provider source", source)
		}
		if len(newSourceCategories(source)) == 0 {
			t.Fatalf("%s has no categories", source)
		}
	}
	if got := canonicalProviderSource("hsck123.26img.com"); got != sourceHSck123 {
		t.Fatalf("hsck mirror canonical = %q", got)
	}
	if validNewSourceCategory(source7MMTV, "reducing-mosaic") {
		t.Fatal("unverified 7MMTV reducing-mosaic category must stay out")
	}
	if !validNewSourceID(source7MMTV, "chinese_content/64128/IPZZ-178") {
		t.Fatal("7MMTV detail id rejected")
	}
	if validNewSourceID(source7MMTV, "../etc/passwd") {
		t.Fatal("7MMTV traversal id accepted")
	}
}

func TestParseNewSourceCards(t *testing.T) {
	hsck := `<div class="stui-vodlist__box"><a class="stui-vodlist__thumb lazyload" href="/view/?id=abcd1234" title="測試作品" data-original="https://img.example/cover.jpg"></a></div>`
	items := parseNewSourceCards(sourceHSck123, hsck)
	if len(items) != 1 || items[0].SourceID != "abcd1234" || items[0].Title != "測試作品" {
		t.Fatalf("hsck cards = %+v", items)
	}

	av := `<div class="card"><div class="card__poster"><a class="card__cover" href="/tw/v/abc-123"><img class="card__img" src="https://icdn.example/cover.jpg"><span class="card__dur">1:23:45</span></a></div><div class="card__body"><h3 class="card__title"><a href="/tw/v/abc-123">ABC-123 測試</a></h3></div></div>`
	items = parseNewSourceCards(sourceAV123, av)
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

func TestNewSourceBatch20261220IdentityAndCategories(t *testing.T) {
	for _, source := range []string{sourceXMOREX, sourceSex8zy, sourceHSck} {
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
	// hsck and hsck123 coexist as different sources.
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
	body := `<div class="video"><a href="/video/0123456789abcdef0123" title="XMOREX 測試作品"><img src="https://img.xmorex.com/cover/abc.jpg" alt="XMOREX 測試作品"></a></div>` +
		`<div class="video"><a href="https://tw.xmorex.com/video/aaaaaaaaaaaaaaaaaaaa"><img data-src="https://img.xmorex.com/cover/def.jpg" alt="第二部"></a><h3>第二部標題</h3></div>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 2 {
		t.Fatalf("xmorex cards = %+v", items)
	}
	if items[0].SourceID != "0123456789abcdef0123" || items[0].Title != "XMOREX 測試作品" ||
		items[0].Cover != "https://img.xmorex.com/cover/abc.jpg" {
		t.Fatalf("xmorex card0 = %+v", items[0])
	}
	if items[1].Cover != "https://img.xmorex.com/cover/def.jpg" {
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
	hsck := `<div class="module-item"><a href="/index.php/vod/detail/id/987.html" title="hsck 測試"><img data-src="/upload/vod/cover.jpg" alt="hsck 測試"></a></div>`
	items = parseNewSourceCards(sourceHSck, hsck)
	if len(items) != 1 || items[0].SourceID != "987" || items[0].Cover != "https://www.hsck.la/upload/vod/cover.jpg" {
		t.Fatalf("hsck cards = %+v", items)
	}
	// Player variable with escaped slashes.
	play := `<script>var player_aaaa={"flag":"play","url":"https:\/\/cdn.example.com\/vod\/abc\/index.m3u8","url_next":""}</script>`
	if got := macCMSStreamURL(play, "https://sex8zy1.com/index.php/vodplay/12345-1-1.html"); got != "https://cdn.example.com/vod/abc/index.m3u8" {
		t.Fatalf("macCMS stream = %q", got)
	}
	// Percent-encoded stream address.
	encoded := `<script>var player_data={"url":"https%3A%2F%2Fcdn.example.com%2Fvod%2Fdef%2Findex.m3u8"}</script>`
	if got := macCMSStreamURL(encoded, "https://www.hsck.la/index.php/vod/play/id/987/sid/1/nid/1.html"); got != "https://cdn.example.com/vod/def/index.m3u8" {
		t.Fatalf("macCMS encoded stream = %q", got)
	}
	if got := macCMSPlayURL(sourceSex8zy, "12345"); got != "https://sex8zy1.com/index.php/vodplay/12345-1-1.html" {
		t.Fatalf("sex8zy play URL = %q", got)
	}
	if got := macCMSPlayURL(sourceHSck, "987"); got != "https://www.hsck.la/index.php/vod/play/id/987/sid/1/nid/1.html" {
		t.Fatalf("hsck play URL = %q", got)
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
		sourceHSck123, sourceAV123, source7MMTV, sourceRou,
		sourceXMOREX, sourceSex8zy, sourceHSck,
	} {
		categories, err := engine.nativeCategories(t.Context(), source, false)
		if err != nil {
			t.Fatalf("%s categories: %v", source, err)
		}
		if len(categories) < 2 || categories[0].Name != "全部" || categories[0].ID != "" {
			t.Fatalf("%s chips = %+v, want 全部 first", source, categories)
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
// /tw/all （全部作品） distinct from 新發布， and every category maps
// to its verified listing URL shape.
func TestAV123OfficialCategories(t *testing.T) {
	want := []nativeCategory{
		{ID: "new", Name: "新發布"},
		{ID: "hot", Name: "熱門"},
		{ID: "recent", Name: "最近添加"},
		{ID: "today", Name: "今天"},
		{ID: "week", Name: "本週"},
		{ID: "month", Name: "本月"},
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
		"":                  "https://123av.com/tw/all",
		"new":               "https://123av.com/tw/new",
		"hot":               "https://123av.com/tw/hot",
		"recent":            "https://123av.com/tw/recent",
		"today":             "https://123av.com/tw/all?sort=today",
		"week":              "https://123av.com/tw/all?sort=week",
		"month":             "https://123av.com/tw/all?sort=month",
		"censored":          "https://123av.com/tw/censored",
		"uncensored":        "https://123av.com/tw/uncensored",
		"uncensored-leaked": "https://123av.com/tw/uncensored-leaked",
	}
	for category, wantURL := range urls {
		if got := av123CatalogURL(category); got != wantURL {
			t.Fatalf("av123CatalogURL(%q) = %q, want %q", category, got, wantURL)
		}
	}
	if newSourceDefaultCategory(sourceAV123) != "" {
		t.Fatal("123AV 全部 (/tw/all) must stay distinct from 新發布")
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

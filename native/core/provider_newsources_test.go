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

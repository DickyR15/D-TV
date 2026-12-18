package core

import (
	"bytes"
	"context"
	"crypto/aes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	htmlnet "golang.org/x/net/html"
)

// Phase 11: Huangdou ECB cover decryption is source-scoped and
// probe-first; other sources and unaligned bodies are untouched.
func TestPhase11HuangdouECBCoverDecrypt(t *testing.T) {
	plain := posterTestJPEGSize(t, 120, 180)
	padded := append([]byte(nil), plain...)
	for len(padded)%aes.BlockSize != 0 {
		padded = append(padded, 0)
	}
	key, err := hex.DecodeString(huangdouCoverECBKeyHex)
	if err != nil || len(key) != 16 {
		t.Fatalf("declared ECB key is not 32 hex chars: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	encrypted := make([]byte, len(padded))
	for offset := 0; offset < len(padded); offset += aes.BlockSize {
		block.Encrypt(encrypted[offset:], padded[offset:])
	}
	decoded := nativeDecodeCover(encrypted, sourceHuangdou)
	if !nativeIsCoverImage(decoded) ||
		!bytes.Equal(decoded, bytes.TrimRight(plain, "\x00")) {
		t.Fatal("huangdou ECB cover was not decrypted to the synthetic JPEG")
	}
	if nativeIsCoverImage(nativeDecodeCover(encrypted, sourceDuoduo)) {
		t.Fatal("ECB decryption leaked into another source")
	}
	if nativeIsCoverImage(nativeDecodeCover(encrypted)) {
		t.Fatal("ECB decryption ran without a source scope")
	}
	unaligned := append(append([]byte(nil), encrypted...), 0x01)
	if nativeIsCoverImage(nativeDecodeCover(unaligned, sourceHuangdou)) {
		t.Fatal("unaligned huangdou body was ECB decrypted")
	}
}

// Phase 11: ikanbot candidates drop SVG/logo chrome and prefer the
// img3 Douban CDN host while keeping img9 as a candidate.
func TestPhase11IkanbotCoverCandidatesFilterAndRewrite(t *testing.T) {
	body := `<div class="cover">` +
		`<img src="https://cdn.example.test/assets/site-logo.png">` +
		`<img src="https://cdn.example.test/icons/play.svg">` +
		`<img data-src="https://img9.doubanio.com/view/photo/s_ratio_poster/public/p1.jpg">` +
		`</div>`
	doc, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var node *htmlnet.Node
	for _, candidate := range providerHTMLNodes(doc, func(n *htmlnet.Node) bool {
		return n.Type == htmlnet.ElementNode && providerHTMLClass(n, "cover")
	}) {
		node = candidate
		break
	}
	got := ikanbotImageCandidates(node, "https://admin-api.aikanbot.com/play/123")
	want := []string{
		"https://img3.doubanio.com/view/photo/s_ratio_poster/public/p1.jpg",
		"https://img9.doubanio.com/view/photo/s_ratio_poster/public/p1.jpg",
	}
	if len(got) != len(want) {
		t.Fatalf("candidates = %#v, want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("candidate %d = %q, want %q", index, got[index], want[index])
		}
	}
}

// Phase 11: cover-only ikanbot detail must not request playback lines
// and must succeed without a playback token.
func TestPhase11IkanbotCoverDetailSkipsLines(t *testing.T) {
	page := `<html><head>` +
		`<meta property="og:image" content="https://img9.doubanio.com/view/photo/s_ratio_poster/public/p2.jpg">` +
		`</head><body><h1 id="video_title">測試影集</h1>` +
		`<img src="/static/logo.png"><img src="/static/icon.svg">` +
		`<h3 class="meta">2024</h3><h3 class="meta">劇情/懸疑</h3>` +
		`<input id="mtype" value="2"></body></html>`
	var paths []string
	client := &http.Client{Transport: posterLookupRoundTripper(func(request *http.Request) (*http.Response, error) {
		paths = append(paths, request.URL.Path)
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        http.Header{"Content-Type": []string{"text/html"}},
			Body:          io.NopCloser(strings.NewReader(page)),
			ContentLength: int64(len(page)),
			Request:       request,
		}, nil
	})}
	downloader := &Downloader{client: client, cfg: defaultConfig(), limiter: newRequestLimiter(2, 0), providerHosts: map[string]string{}}
	drama, err := downloader.fetchIkanbotCoverDetail(context.Background(), "12345")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Cover != "https://img3.doubanio.com/view/photo/s_ratio_poster/public/p2.jpg" {
		t.Fatalf("cover = %q, want img3 rewrite", drama.Cover)
	}
	if len(drama.CoverCandidates) != 1 ||
		!strings.Contains(drama.CoverCandidates[0], "img9.doubanio.com") {
		t.Fatalf("cover candidates = %#v, want img9 fallback only", drama.CoverCandidates)
	}
	if drama.OnlineDate != "2024" || drama.CategoryName != "電視劇" {
		t.Fatalf("metadata = year %q category %q", drama.OnlineDate, drama.CategoryName)
	}
	for _, path := range paths {
		if strings.Contains(path, "getResN") {
			t.Fatalf("cover-only detail requested playback lines: %v", paths)
		}
	}
}

// Phase 11: an http Duoduo poster tries its https variant (with the
// edge proxy in the pair slot) before the plain-http origin.
func TestPhase11DuoduoHTTPSVariantBeforeHTTPOrigin(t *testing.T) {
	attempts := duoduoPosterAttempts(
		"http://img.example.test/poster.jpg", "https://source.example.test/play/1",
	)
	if len(attempts) < 3 {
		t.Fatalf("attempts = %#v", attempts)
	}
	if attempts[0].address != "https://img.example.test/poster.jpg" {
		t.Fatalf("first attempt = %q, want https variant", attempts[0].address)
	}
	if !strings.HasPrefix(attempts[1].address, "https://wsrv.nl/") {
		t.Fatalf("second attempt = %q, want wsrv pair slot", attempts[1].address)
	}
	foundHTTP := false
	for _, attempt := range attempts[2:] {
		if attempt.address == "http://img.example.test/poster.jpg" {
			foundHTTP = true
		}
	}
	if !foundHTTP {
		t.Fatalf("http origin missing from attempts: %#v", attempts)
	}
}

// Phase 11: the root-Referer retry group is marked and only an
// auth (401/403) answer unlocks it.
func TestPhase11DuoduoRootRefererGroupMarked(t *testing.T) {
	downloader := &Downloader{
		providerHosts: map[string]string{sourceDuoduo: "https://mirror.example.test"},
	}
	drama := nativeDrama{ID: "duoduo:54635", Source: sourceDuoduo, Title: "測試"}
	attempts := duoduoPosterAttemptsForDrama(
		"https://img.example.test/poster.jpg", downloader, drama,
	)
	rootMarked := 0
	for _, attempt := range attempts {
		if attempt.rootRefererRetry {
			rootMarked++
			if attempt.referer == "https://mirror.example.test/play/54635" {
				t.Fatalf("primary attempt marked as root retry: %#v", attempt)
			}
		}
	}
	if rootMarked == 0 {
		t.Fatalf("no root-referer retry attempts marked: %#v", attempts)
	}
	if !nativeCoverAuthError(&nativeCoverHTTPStatusError{StatusCode: 403}) ||
		!nativeCoverAuthError(fmt.Errorf("wrap: %w", &nativeCoverHTTPStatusError{StatusCode: 401})) {
		t.Fatal("401/403 not classified as auth errors")
	}
	for _, err := range []error{
		&nativeCoverHTTPStatusError{StatusCode: 404},
		context.DeadlineExceeded,
		io.EOF,
		errors.New("boom"),
	} {
		if nativeCoverAuthError(err) {
			t.Fatalf("%v must not unlock root-referer retries", err)
		}
	}
}

// Phase 11: EOF/TLS node failures cool after two, others after three,
// and wsrv.nl never accumulates a node cooldown.
func TestPhase11CoverNodeCooldownThresholds(t *testing.T) {
	newCache := func() *nativeCoverCache {
		return &nativeCoverCache{}
	}
	eofCache := newCache()
	eofAddress := "https://edge.example.test/poster.jpg"
	eofCache.noteCoverNodeFailure(eofAddress, fmt.Errorf("read: %w", io.ErrUnexpectedEOF))
	if eofCache.coverNodeOnCooldown(eofAddress) {
		t.Fatal("node cooled after a single EOF")
	}
	eofCache.noteCoverNodeFailure(eofAddress, io.EOF)
	if !eofCache.coverNodeOnCooldown(eofAddress) {
		t.Fatal("node did not cool after two EOF failures")
	}

	tlsCache := newCache()
	tlsErr := errors.New("tls: first record does not look like a TLS handshake")
	tlsCache.noteCoverNodeFailure(eofAddress, tlsErr)
	tlsCache.noteCoverNodeFailure(eofAddress, tlsErr)
	if !tlsCache.coverNodeOnCooldown(eofAddress) {
		t.Fatal("node did not cool after two TLS failures")
	}

	serverCache := newCache()
	for i := 0; i < 2; i++ {
		serverCache.noteCoverNodeFailure(eofAddress, &nativeCoverHTTPStatusError{StatusCode: 503})
	}
	if serverCache.coverNodeOnCooldown(eofAddress) {
		t.Fatal("503 node cooled before three failures")
	}
	serverCache.noteCoverNodeFailure(eofAddress, &nativeCoverHTTPStatusError{StatusCode: 503})
	if !serverCache.coverNodeOnCooldown(eofAddress) {
		t.Fatal("503 node did not cool after three failures")
	}

	proxyCache := newCache()
	proxy := "https://wsrv.nl/?url=img.example.test/poster.jpg"
	for i := 0; i < 5; i++ {
		proxyCache.noteCoverNodeFailure(proxy, io.EOF)
		proxyCache.noteCoverNodeFailure(proxy, &nativeCoverHTTPStatusError{StatusCode: 503})
	}
	if proxyCache.coverNodeOnCooldown(proxy) {
		t.Fatal("wsrv.nl accumulated a node cooldown")
	}
}

// Phase 11: dirty Duoduo vod_year values are dropped at the row level.
func TestPhase11DuoduoYearCleaning(t *testing.T) {
	for value, want := range map[string]string{
		"2024": "2024", " 1999 ": "1999", "1900": "1900",
		"0": "", "999": "", "1899": "", "未知": "", "20245": "", "": "",
	} {
		if got := duoduoCleanYear(value); got != want {
			t.Errorf("duoduoCleanYear(%q) = %q, want %q", value, got, want)
		}
	}
	drama := duoduoDramaFromRow(map[string]any{
		"vod_id": "123", "vod_name": "測試", "vod_year": "0",
		"vod_pic": "https://img.example.test/poster.jpg",
	})
	if drama.OnlineDate != "" {
		t.Fatalf("dirty vod_year kept as OnlineDate %q", drama.OnlineDate)
	}
}

// Phase 11: dirty external years yield no year; clean dates still parse.
func TestPhase11BangumiPosterYearDirtyValues(t *testing.T) {
	for value, want := range map[string]string{
		"2024": "2024", "2024-05-01": "2024", "1998年": "1998",
		"0": "", "9999": "", "12025": "", "20255": "", "未知": "",
	} {
		if got := bangumiPosterYear(value); got != want {
			t.Errorf("bangumiPosterYear(%q) = %q, want %q", value, got, want)
		}
	}
}

// Phase 11: a unique exact Bangumi hit survives a dirty/mismatched
// source year; multiple hits still require year disambiguation.
func TestPhase11BangumiUniqueHitSurvivesYearMismatch(t *testing.T) {
	respond := func(rows string) *Downloader {
		client := &http.Client{Transport: posterLookupRoundTripper(
			func(request *http.Request) (*http.Response, error) {
				return posterLookupJSONResponse(request, rows), nil
			})}
		return &Downloader{client: client, cfg: defaultConfig()}
	}
	drama := nativeDrama{
		ID: "duoduo:999", Source: sourceDuoduo, Title: "唯一命中測試",
		Category: "電影", OnlineDate: "1999",
	}
	unique := `{"data":[{"id":111,"type":6,"name_cn":"唯一命中測試",` +
		`"date":"2024-01-01","images":{"large":"https://lain.bgm.tv/pic/cover/unique.jpg"}}]}`
	address, err := respond(unique).bangumiPosterAddress(context.Background(), drama)
	if err != nil || address != "https://lain.bgm.tv/pic/cover/unique.jpg" {
		t.Fatalf("unique hit = %q, %v", address, err)
	}
	ambiguous := `{"data":[` +
		`{"id":111,"type":6,"name_cn":"唯一命中測試","date":"2024-01-01","images":{"large":"https://lain.bgm.tv/pic/cover/a.jpg"}},` +
		`{"id":222,"type":6,"name_cn":"唯一命中測試","date":"2023-01-01","images":{"large":"https://lain.bgm.tv/pic/cover/b.jpg"}}]}`
	if _, err := respond(ambiguous).bangumiPosterAddress(context.Background(), drama); err == nil {
		t.Fatal("ambiguous year-mismatched hits were accepted")
	}
}

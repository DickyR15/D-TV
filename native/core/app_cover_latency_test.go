package core

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNativeCoverLoadReusesCachedExternalFallbackAfterCacheRecreationBeforeAnyNetwork(t *testing.T) {
	fixture, err := os.ReadFile("../../test/fixtures/cover.jpg")
	if err != nil {
		t.Fatal(err)
	}

	const primaryURL = "https://broken-source.example.test/poster.jpg"
	const fallbackURL = "https://img9.doubanio.com/view/photo/s_ratio_poster/public/cached.jpg"
	var fallbackRequests, metadataRequests, originRequests, proxyRequests, officialRequests int
	client := &http.Client{Transport: posterLookupRoundTripper(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Hostname() {
		case "broken-source.example.test":
			originRequests++
			return posterLookupJSONResponse(request, "not found"), nil
		case "images.weserv.nl", "wsrv.nl":
			proxyRequests++
			return posterLookupJSONResponse(request, "not found"), nil
		case "img9.doubanio.com":
			fallbackRequests++
			return &http.Response{
				StatusCode:    http.StatusOK,
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(bytes.NewReader(fixture)),
				ContentLength: int64(len(fixture)),
				Request:       request,
			}, nil
		case "fujicreative.co.jp":
			officialRequests++
			return posterLookupJSONResponse(request, "unexpected official poster request"), nil
		default:
			metadataRequests++
			return posterLookupJSONResponse(request, "unexpected metadata request"), nil
		}
	})}
	downloader := &Downloader{
		client:        client,
		cfg:           defaultConfig(),
		providerHosts: map[string]string{sourceDuoduo: "https://323433ssdfd.top"},
	}
	directory := t.TempDir()
	drama := nativeDrama{
		ID: "duoduo:1192", Source: sourceDuoduo, Title: "奉子成婚",
		Category: "劇集", Cover: primaryURL, FallbackCover: fallbackURL,
	}

	// Seed a verified external fallback as if an earlier app process had
	// downloaded it. Recreate the cache object before calling load(), which is
	// the real entry point used by poster rendering.
	firstCache := newNativeCoverCache(directory, downloader)
	referer := nativeCoverFallbackReferer(downloader, drama, fallbackURL)
	cachedPath, err := firstCache.loadAlternativeAddress(
		context.Background(), drama, fallbackURL, referer, "external", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	fallbackRequests = 0
	originRequests = 0
	proxyRequests = 0
	metadataRequests = 0
	officialRequests = 0

	restartedCache := newNativeCoverCache(directory, downloader)
	gotPath, err := restartedCache.load(context.Background(), drama, false)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != cachedPath {
		t.Fatalf("poster path = %q, want cached fallback %q", gotPath, cachedPath)
	}
	if fallbackRequests != 0 {
		t.Fatalf("cached fallback triggered %d redundant fallback requests", fallbackRequests)
	}
	if originRequests != 0 || proxyRequests != 0 {
		t.Fatalf("cached fallback waited for origin/proxy network attempts: origin=%d proxy=%d", originRequests, proxyRequests)
	}
	if metadataRequests != 0 || officialRequests != 0 {
		t.Fatalf("cached fallback triggered metadata/curated-poster requests: metadata=%d official=%d", metadataRequests, officialRequests)
	}
}

func TestDuoduoYongshengReusesCachedVerifiedFallbackBeforeOfficialOrOriginNetwork(t *testing.T) {
	fixture, err := os.ReadFile("../../test/fixtures/cover.jpg")
	if err != nil {
		t.Fatal(err)
	}

	const primaryURL = "https://broken-source.example.test/yongsheng-hotlink.png"
	const fallbackURL = "https://img9.doubanio.com/view/photo/s_ratio_poster/public/yongsheng-cached.jpg"
	var fallbackRequests, originRequests, proxyRequests, officialRequests, metadataRequests int
	client := &http.Client{Transport: posterLookupRoundTripper(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Hostname() {
		case "broken-source.example.test":
			originRequests++
			return posterLookupJSONResponse(request, "anti-hotlink placeholder"), nil
		case "wsrv.nl", "images.weserv.nl":
			proxyRequests++
			return posterLookupJSONResponse(request, "unexpected proxy request"), nil
		case "img9.doubanio.com":
			fallbackRequests++
			return &http.Response{
				StatusCode:    http.StatusOK,
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(bytes.NewReader(fixture)),
				ContentLength: int64(len(fixture)),
				Request:       request,
			}, nil
		case "i0.hdslb.com":
			officialRequests++
			return posterLookupJSONResponse(request, "unexpected official request"), nil
		default:
			metadataRequests++
			return posterLookupJSONResponse(request, "unexpected metadata request"), nil
		}
	})}
	downloader := &Downloader{
		client:        client,
		cfg:           defaultConfig(),
		providerHosts: map[string]string{sourceDuoduo: "https://323433ssdfd.top"},
	}
	directory := t.TempDir()
	drama := nativeDrama{
		ID: "duoduo:99999", Source: sourceDuoduo, Title: "永生",
		Category: "動漫", OnlineDate: "2022-01-29",
		Cover: primaryURL, FallbackCover: fallbackURL,
	}

	// Simulate an external fallback already verified and persisted by a prior
	// app process. A new cache instance must reuse it before fetching the
	// curated Bilibili override or the known anti-hotlink provider image.
	firstCache := newNativeCoverCache(directory, downloader)
	referer := nativeCoverFallbackReferer(downloader, drama, fallbackURL)
	cachedPath, err := firstCache.loadAlternativeAddress(
		context.Background(), drama, fallbackURL, referer, "external", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	fallbackRequests = 0
	originRequests = 0
	proxyRequests = 0
	officialRequests = 0
	metadataRequests = 0

	restartedCache := newNativeCoverCache(directory, downloader)
	gotPath, err := restartedCache.load(context.Background(), drama, false)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != cachedPath {
		t.Fatalf("poster path = %q, want persisted fallback %q", gotPath, cachedPath)
	}
	if fallbackRequests+originRequests+proxyRequests+officialRequests+metadataRequests != 0 {
		t.Fatalf(
			"cached 永生 fallback caused network requests: fallback=%d origin=%d proxy=%d official=%d metadata=%d",
			fallbackRequests, originRequests, proxyRequests, officialRequests, metadataRequests,
		)
	}
}

func TestDuoduoCoverFailoverUsesBoundedBudgets(t *testing.T) {
	if got := nativeCoverFetchTimeout(sourceDuoduo); got != 12*time.Second {
		t.Fatalf("Duoduo initial fetch budget = %s, want 12s", got)
	}
	if got := nativeCoverAlternativeTimeout(sourceDuoduo, "provider"); got != 12*time.Second {
		t.Fatalf("Duoduo provider fallback budget = %s, want 12s", got)
	}
	if got := nativeCoverFetchTimeout(sourceHongguo); got != 25*time.Second {
		t.Fatalf("other provider initial fetch budget = %s, want 25s", got)
	}
	if got := nativeCoverAlternativeTimeout(sourceDuoduo, "external"); got != 0 {
		t.Fatalf("external poster budget = %s, want unchanged", got)
	}
}

func TestDuoduoPosterProxyUsesResizedJPEGOnGlobalEdgeCache(t *testing.T) {
	const origin = "https://img.example.test/poster.jpg?token=a&size=original"
	proxyAddress := duoduoPosterProxyURL(origin)
	parsed, err := url.Parse(proxyAddress)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "wsrv.nl" {
		t.Fatalf("poster proxy host = %q, want wsrv.nl", parsed.Host)
	}
	query := parsed.Query()
	if query.Get("url") != "img.example.test/poster.jpg?token=a&size=original" {
		t.Fatalf("original poster URL was not preserved: %q", query.Get("url"))
	}
	if query.Get("w") != "440" || query.Get("h") != "660" ||
		query.Get("fit") != "inside" || query.Get("output") != "jpg" ||
		query.Get("q") != "80" {
		t.Fatalf("unexpected poster resize parameters: %v", query)
	}
}

func TestDuoduoPosterProxyRunsImmediatelyAfterDirectOrigin(t *testing.T) {
	const origin = "https://img.example.test/poster.jpg"
	attempts := duoduoPosterAttempts(origin, "https://source.example.test/play/1")
	if len(attempts) < 2 {
		t.Fatalf("poster attempts = %#v, want direct + resized proxy", attempts)
	}
	if attempts[0].address != origin {
		t.Fatalf("first poster attempt = %q, want original %q", attempts[0].address, origin)
	}
	proxy, err := url.Parse(attempts[1].address)
	if err != nil || proxy.Host != "wsrv.nl" {
		t.Fatalf("second poster attempt = %q, want wsrv.nl resize proxy", attempts[1].address)
	}
	if attempts[1].referer != "https://wsrv.nl/" {
		t.Fatalf("proxy Referer = %q, want https://wsrv.nl/", attempts[1].referer)
	}
}

func TestDuoduoPosterAttemptsReserveTimeForResizedProxy(t *testing.T) {
	if got := nativeCoverAttemptTimeout(sourceDuoduo, "https://img.example.test/poster.jpg"); got != 2500*time.Millisecond {
		t.Fatalf("origin attempt timeout = %s, want 2.5s", got)
	}
	if got := nativeCoverAttemptTimeout(sourceDuoduo, "https://wsrv.nl/?url=example.test/poster.jpg"); got != 6*time.Second {
		t.Fatalf("resized proxy timeout = %s, want 6s", got)
	}
	if got := nativeCoverAttemptTimeout(sourceHongguo, "https://img.example.test/poster.jpg"); got != 3*time.Second {
		t.Fatalf("hongguo attempt timeout = %s, want fail-fast 3s", got)
	}
	if got := nativeCoverAttemptTimeout(sourceDuoduo, "https://img9.doubanio.com/poster.jpg", "external"); got != 4*time.Second {
		t.Fatalf("Duoduo external fallback timeout = %s, want 4s", got)
	}
}

func TestNativeCoverExternalFallbackCacheSurvivesCacheRecreation(t *testing.T) {
	fixture, err := os.ReadFile("../../test/fixtures/cover.jpg")
	if err != nil {
		t.Fatal(err)
	}

	const fallbackURL = "https://img9.doubanio.com/view/photo/s_ratio_poster/public/persisted.jpg"
	const referer = "https://movie.douban.com/"
	var requests int
	client := &http.Client{Transport: posterLookupRoundTripper(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
			Body:          io.NopCloser(bytes.NewReader(fixture)),
			ContentLength: int64(len(fixture)),
			Request:       request,
		}, nil
	})}
	downloader := &Downloader{client: client, cfg: defaultConfig()}
	directory := t.TempDir()
	drama := nativeDrama{
		ID: "duoduo:101901", Source: sourceDuoduo, Title: "持久快取測試",
		Category: "電影", Cover: "https://broken-source.example.test/poster.jpg",
		FallbackCover: fallbackURL,
	}

	firstCache := newNativeCoverCache(directory, downloader)
	firstPath, err := firstCache.loadAlternativeAddress(
		context.Background(), drama, fallbackURL, referer, "external", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("initial fallback requests = %d, want 1", requests)
	}

	// Simulate a new app process: a fresh cache instance must discover the
	// already verified .img file from disk and avoid another network request.
	restartedCache := newNativeCoverCache(directory, downloader)
	restartedPath, err := restartedCache.loadAlternativeAddress(
		context.Background(), drama, fallbackURL, referer, "external", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if restartedPath != firstPath {
		t.Fatalf("restarted cache path = %q, want persisted path %q", restartedPath, firstPath)
	}
	if requests != 1 {
		t.Fatalf("restarted cache performed %d total requests, want the original single request", requests)
	}
}

func TestDuoduoPosterAttemptDiagnosticsAreUsefulAndRedacted(t *testing.T) {
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cache := newNativeCoverCache(t.TempDir(), engine.downloader)
	drama := nativeDrama{ID: "duoduo:101901", Source: sourceDuoduo, Title: "診斷測試"}

	cache.recordDuoduoPosterAttempt(
		drama,
		duoduoPosterAttempt{
			address: "https://img.example.test/poster.jpg?token=origin-secret",
			referer: "https://source.example.test/play/101901?session=private",
		},
		1, time.Now().Add(-150*time.Millisecond), nil, context.DeadlineExceeded,
	)
	cache.recordDuoduoPosterAttempt(
		drama,
		duoduoPosterAttempt{
			address: "https://wsrv.nl/?url=img.example.test%2Fposter.jpg%3Ftoken%3Dproxy-secret",
			referer: "https://wsrv.nl/",
		},
		2, time.Now().Add(-75*time.Millisecond), []byte("webp-poster"), nil,
	)

	data, err := os.ReadFile(engine.downloader.diagnostics.path)
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	for _, secret := range []string{"origin-secret", "proxy-secret", "session=private"} {
		if strings.Contains(log, secret) {
			t.Fatalf("poster diagnostics leaked signed URL or Referer data %q: %s", secret, log)
		}
	}
	for _, marker := range []string{
		"\"event\":\"cover.attempt\"",
		"\"host\":\"img.example.test\"",
		"\"host\":\"wsrv.nl\"",
		"strategy=origin",
		"strategy=cloudflare_edge",
		"elapsed_ms=",
		"result=deadline",
		"result=success",
	} {
		if !strings.Contains(log, marker) {
			t.Errorf("poster diagnostics missing %q: %s", marker, log)
		}
	}
}

func TestYongshengOfficialPosterRequiresExactAnimeYearAndTitle(t *testing.T) {
	const want = "https://i0.hdslb.com/bfs/bangumi/image/1c697e41f5e2524b2610ec895cead5c25f494e87.png"
	accepted := nativeDrama{
		ID: "duoduo:12345", Source: sourceDuoduo, SourceID: "12345",
		Title: "永生", Category: "動畫", OnlineDate: "2022",
	}
	if got, ok := nativePreferredOfficialPosterAddress(accepted); !ok || got != want {
		t.Fatalf("preferred Yongsheng poster = %q, matched=%v; want %q", got, ok, want)
	}

	rejected := []nativeDrama{
		{ID: "duoduo:12345", Source: sourceDuoduo, Title: "永生", Category: "動畫", OnlineDate: "2023"},
		{ID: "duoduo:12345", Source: sourceDuoduo, Title: "永生", Category: "電影", OnlineDate: "2022"},
		{ID: "duoduo:12345", Source: sourceDuoduo, Title: "永生之十年之約", Category: "動畫", OnlineDate: "2023"},
		{ID: "duoduo:12345", Source: sourceDuoduo, Title: "永生", Category: "動畫"},
	}
	for _, drama := range rejected {
		if got, ok := nativePreferredOfficialPosterAddress(drama); ok {
			t.Errorf("unrelated Yongsheng record unexpectedly matched poster %q: %+v", got, drama)
		}
	}
}

func TestDuoduoPosterRefererUsesBilibiliOriginButKeepsDuoduoDetailForDouban(t *testing.T) {
	downloader := &Downloader{
		cfg:           defaultConfig(),
		providerHosts: map[string]string{sourceDuoduo: "https://323433ssdfd.top"},
	}
	drama := nativeDrama{ID: "duoduo:12345", Source: sourceDuoduo, SourceID: "12345"}
	cases := []struct {
		address string
		want    string
	}{
		{"https://i0.hdslb.com/bfs/bangumi/image/poster.png", "https://www.bilibili.com/"},
		{"https://img9.doubanio.com/view/photo/s_ratio_poster/public/poster.jpg", "https://323433ssdfd.top/play/12345"},
	}
	for _, test := range cases {
		if got := nativeCoverRefererForDrama(downloader, drama, test.address); got != test.want {
			t.Errorf("Referer for %s = %q, want %q", test.address, got, test.want)
		}
	}
}

func TestPreferredYongshengPosterOverridesPreviouslyCachedHotlinkPlaceholder(t *testing.T) {
	fixture, err := os.ReadFile("../../test/fixtures/cover.jpg")
	if err != nil {
		t.Fatal(err)
	}
	const primaryURL = "https://images.example.test/hotlink-placeholder.jpg"
	const officialURL = "https://i0.hdslb.com/bfs/bangumi/image/1c697e41f5e2524b2610ec895cead5c25f494e87.png"
	var primaryRequests, officialRequests int
	var officialReferer string
	client := &http.Client{Transport: posterLookupRoundTripper(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Hostname() {
		case "images.example.test":
			primaryRequests++
		case "i0.hdslb.com":
			officialRequests++
			officialReferer = request.Header.Get("Referer")
		default:
			return nil, errors.New("unexpected poster host: " + request.URL.Hostname())
		}
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
			Body:          io.NopCloser(bytes.NewReader(fixture)),
			ContentLength: int64(len(fixture)),
			Request:       request,
		}, nil
	})}
	downloader := &Downloader{
		client: client, cfg: defaultConfig(),
		providerHosts: map[string]string{sourceDuoduo: "https://323433ssdfd.top"},
	}
	cache := newNativeCoverCache(t.TempDir(), downloader)
	drama := nativeDrama{
		ID: "duoduo:12345", Source: sourceDuoduo, SourceID: "12345",
		Title: "永生", Category: "動畫", OnlineDate: "2022", Cover: primaryURL,
	}
	placeholderPath, err := cache.loadAddress(context.Background(), drama, false)
	if err != nil {
		t.Fatal(err)
	}
	if primaryRequests != 1 {
		t.Fatalf("primary image requests = %d, want 1", primaryRequests)
	}
	officialPath, err := cache.load(context.Background(), drama, false)
	if err != nil {
		t.Fatal(err)
	}
	if officialPath == placeholderPath {
		t.Fatal("cached primary hotlink placeholder was returned instead of official Yongsheng poster")
	}
	if officialRequests != 1 || officialReferer != "https://www.bilibili.com/" {
		t.Fatalf("official poster requests=%d Referer=%q, want one request from Bilibili", officialRequests, officialReferer)
	}
}

func TestAllRepairedDuoduoPostersReuseExternalFallbackBeforeSourceCache(t *testing.T) {
	fixture, err := os.ReadFile("../../test/fixtures/cover.jpg")
	if err != nil {
		t.Fatal(err)
	}
	const primaryURL = "https://source.example.test/poster.jpg"
	const fallbackURL = "https://img9.doubanio.com/view/photo/s_ratio_poster/public/repaired.jpg"
	var primaryRequests, fallbackRequests int
	client := &http.Client{Transport: posterLookupRoundTripper(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Hostname() {
		case "source.example.test":
			primaryRequests++
		case "img9.doubanio.com":
			fallbackRequests++
		default:
			return posterLookupJSONResponse(request, "unexpected request"), nil
		}
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
			Body:          io.NopCloser(bytes.NewReader(fixture)),
			ContentLength: int64(len(fixture)),
			Request:       request,
		}, nil
	})}
	downloader := &Downloader{
		client: client, cfg: defaultConfig(),
		providerHosts: map[string]string{sourceDuoduo: "https://323433ssdfd.top"},
	}
	directory := t.TempDir()
	drama := nativeDrama{
		ID: "duoduo:987654", Source: sourceDuoduo,
		Title: "一般已修復作品", Category: "劇集",
		Cover: primaryURL, FallbackCover: fallbackURL,
	}

	// First launch: both the source poster and the strictly verified external
	// fallback have already been downloaded and persisted.
	firstCache := newNativeCoverCache(directory, downloader)
	primaryPath, err := firstCache.loadAddress(context.Background(), drama, false)
	if err != nil {
		t.Fatal(err)
	}
	fallbackPath, err := firstCache.loadAlternativeAddress(
		context.Background(), drama, fallbackURL,
		nativeCoverFallbackReferer(downloader, drama, fallbackURL), "external", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if primaryPath == fallbackPath {
		t.Fatal("source and external poster caches unexpectedly share a path")
	}
	primaryRequests, fallbackRequests = 0, 0

	// A new app process must render the repaired external poster immediately,
	// without first trusting the possibly hotlink-blocked source image cache.
	restartedCache := newNativeCoverCache(directory, downloader)
	gotPath, err := restartedCache.load(context.Background(), drama, false)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != fallbackPath {
		t.Fatalf("poster path = %q, want repaired fallback %q", gotPath, fallbackPath)
	}
	if primaryRequests != 0 || fallbackRequests != 0 {
		t.Fatalf("cached repaired poster made network requests: source=%d fallback=%d", primaryRequests, fallbackRequests)
	}
}

func TestDuoduoPosterPairEdgeProxyNeverNodeCooled(t *testing.T) {
	fixture, err := os.ReadFile("../../test/fixtures/cover.jpg")
	if err != nil {
		t.Fatal(err)
	}
	const originURL = "https://img.example.test/poster.jpg"
	proxyURL := duoduoPosterProxyURL(originURL)
	var originRequests, edgeRequests int
	client := &http.Client{Transport: posterLookupRoundTripper(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Hostname() {
		case "img.example.test":
			originRequests++
			return &http.Response{
				StatusCode:    http.StatusOK,
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(bytes.NewReader(fixture)),
				ContentLength: int64(len(fixture)),
				Request:       request,
			}, nil
		case "wsrv.nl":
			edgeRequests++
			return posterLookupJSONResponse(request, "unexpected edge request"), nil
		default:
			t.Fatalf("unexpected poster node: %s", request.URL.Hostname())
			return nil, errors.New("unexpected poster node")
		}
	})}
	downloader := &Downloader{client: client, cfg: defaultConfig()}
	cache := newNativeCoverCache(t.TempDir(), downloader)
	for i := 0; i < 3; i++ {
		cache.noteCoverNodeFailure(proxyURL, &nativeCoverHTTPStatusError{StatusCode: http.StatusServiceUnavailable})
	}

	data, nextIndex, err := cache.downloadDuoduoPosterPair(
		context.Background(),
		nativeDrama{ID: "duoduo:123", Source: sourceDuoduo, Title: "節點冷卻測試"},
		[]duoduoPosterAttempt{
			{address: originURL, referer: "https://source.example.test/play/123"},
			{address: proxyURL, referer: "https://wsrv.nl/"},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if nextIndex != 2 {
		t.Fatalf("next fallback index = %d, want 2", nextIndex)
	}
	// Phase 11: wsrv.nl never accumulates a node cooldown (it is the
	// shared proxy for every origin), so the edge is still attempted
	// after repeated failures and the origin remains the fallback.
	if edgeRequests != 1 || originRequests != 1 {
		t.Fatalf("requests = edge:%d origin:%d, want edge:1 origin:1", edgeRequests, originRequests)
	}
	if string(data) == "" {
		t.Fatal("origin fallback returned an empty poster")
	}
	if cache.coverNodeOnCooldown(proxyURL) {
		t.Fatal("wsrv.nl accumulated a node cooldown")
	}
}

func TestDuoduoProviderPosterValidationRejectsTinyAntiHotlinkPlaceholder(t *testing.T) {
	if err := nativeValidateDuoduoProviderPoster(posterTestJPEG(t)); err == nil {
		t.Fatal("tiny but syntactically valid image should be rejected as a placeholder")
	}
	if err := nativeValidateDuoduoProviderPoster(posterTestJPEGSize(t, 120, 180)); err != nil {
		t.Fatalf("normal poster dimensions should pass: %v", err)
	}
}

func TestDuoduoCachedProviderPlaceholderIsEvicted(t *testing.T) {
	downloader := &Downloader{client: &http.Client{}, cfg: defaultConfig()}
	cache := newNativeCoverCache(t.TempDir(), downloader)
	if err := os.MkdirAll(cache.directory, 0700); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	path := filepathJoinCover(cache.directory, key+".img")
	placeholder := posterTestJPEG(t)
	if err := os.WriteFile(path, placeholder, 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cache.entries[key] = nativeCoverEntry{
		size: int64(len(placeholder)), updatedAt: now, usedAt: now,
	}
	cache.size = int64(len(placeholder))

	if _, ok := cache.cachedCoverPath(key, sourceDuoduo, "provider"); ok {
		t.Fatal("cached anti-hotlink placeholder should not be returned")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("invalid cached placeholder was not removed: %v", err)
	}
	if cache.size != 0 {
		t.Fatalf("cache size after placeholder eviction = %d, want 0", cache.size)
	}
}

func TestDuoduoProviderPosterTinyPlaceholderFallsBackToOrigin(t *testing.T) {
	const originURL = "https://img.example.test/poster.jpg"
	edgeURL := duoduoPosterProxyURL(originURL)
	placeholder := posterTestJPEG(t)
	poster := posterTestJPEGSize(t, 120, 180)
	var edgeCalls, originCalls int
	client := &http.Client{Transport: posterLookupRoundTripper(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Host {
		case "wsrv.nl":
			edgeCalls++
			return &http.Response{
				StatusCode:    http.StatusOK,
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(bytes.NewReader(placeholder)),
				ContentLength: int64(len(placeholder)),
				Request:       request,
			}, nil
		case "img.example.test":
			originCalls++
			return &http.Response{
				StatusCode:    http.StatusOK,
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(bytes.NewReader(poster)),
				ContentLength: int64(len(poster)),
				Request:       request,
			}, nil
		default:
			return posterLookupJSONResponse(request, "unexpected poster request"), nil
		}
	})}
	downloader := &Downloader{
		client:        client,
		cfg:           defaultConfig(),
		providerHosts: map[string]string{sourceDuoduo: "https://323433ssdfd.top"},
	}
	cache := newNativeCoverCache(t.TempDir(), downloader)
	path, err := cache.load(context.Background(), nativeDrama{
		ID: "duoduo:10998", Source: sourceDuoduo, SourceID: "10998",
		Title: "佔位海報備援測試", Cover: originURL,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, poster) {
		t.Fatal("Duoduo cached the tiny edge placeholder instead of the original poster")
	}
	if edgeCalls != 1 || originCalls != 1 {
		t.Fatalf("Duoduo poster attempts edge=%d origin=%d; want one each (edge URL %s)", edgeCalls, originCalls, edgeURL)
	}
}

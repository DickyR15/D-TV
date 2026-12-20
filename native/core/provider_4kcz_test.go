package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Fixtures follow the third-party TVBox rule's documented markup; the
// live site is WAF-blocked from this environment, so these pin the
// rule-shaped parsing only, not the real pages.

const czCardFixture = `<html><body>
<nav><ul><li><a href="/zuixindianying">最新电影</a></li>
<li><a href="/movie_bt/movie_bt_series/dyy">电影</a></li></ul></nav>
<ul class="list">
<li><a href="/movie_bt/movie_bt_series/abc123.html" title="範例電影">
<img data-original="https://img.example.com/poster1.jpg" src="/static/loading.gif" alt="範例電影">
<span class="jidi">HD中字</span></a></li>
<li><a href="https://www.4kcz.com/movie_bt/movie_bt_series/def456.html">
<img data-original="//img.example.com/poster2.jpg" alt="範例劇集">
<span class="furk">更新至第12集</span></a></li>
<li><a href="/zuixindianying/page/2"><img data-original="https://img.example.com/x.jpg" alt="分頁"></a></li>
<li><a href="https://example.com/movie/evil.html"><img data-original="https://img.example.com/y.jpg" alt="站外"></a></li>
<li><a href="/movie_bt/movie_bt_series/abc123.html"><img data-original="https://img.example.com/dup.jpg" alt="重複"></a></li>
</ul>
<div class="page"><a href="/zuixindianying/page/1">1</a><a href="/zuixindianying/page/9">9</a></div>
</body></html>`

const czDetailFixture = `<html><head>
<meta property="og:title" content="範例劇集 - 厂长资源">
<meta property="og:image" content="https://img.example.com/detail.jpg">
</head><body>
<h1>範例劇集</h1>
<div class="info">
<p>年份：2025</p><p>地区：大陆</p><p>类型：剧情/爱情</p>
<p>上映：2025-01-02</p><p>导演：某導演</p><p>主演：甲、乙</p>
</div>
<div class="yp_context">這是簡介內容。</div>
<div class="ypxingq">厂长专线</div>
<div class="paly_list_btn">
<a href="/play/abc-1-1.html">第1集</a>
<a href="/play/abc-1-2.html">第2集</a>
<a href="/play/abc-1-3.html">第3集</a>
</div>
<div class="ypxingq">备用线路</div>
<div class="paly_list_btn">
<a href="/play/abc-2-1.html">第1集</a>
<a href="/play/abc-2-2.html">第2集</a>
</div>
</body></html>`

func TestCZCategoriesAndValidation(t *testing.T) {
	categories := czCategories()
	// 最新電影 is not listed: 全部 ("") already defaults to
	// /zuixindianying, so the chip duplicated the 全部 catalog
	// (Chen, 2026-12-20).
	if len(categories) != 11 {
		t.Fatalf("czCategories() = %d entries, want 11", len(categories))
	}
	if categories[0].ID != "movie_bt/movie_bt_series/dyy" || categories[0].Name != "電影" {
		t.Fatalf("first category = %+v", categories[0])
	}
	for _, category := range categories {
		if category.ID == "zuixindianying" || category.Name == "最新電影" {
			t.Fatalf("duplicate 最新電影 chip still listed: %+v", category)
		}
	}
	// A saved zuixindianying selection stays valid and loads the
	// same catalog as 全部.
	if !validCZCategory("zuixindianying") {
		t.Fatal("legacy zuixindianying selection must stay valid")
	}
	legacyURL, err := czCatalogURL(1, "zuixindianying", "")
	if err != nil || legacyURL != "https://www.4kcz.com/zuixindianying" {
		t.Fatalf("legacy category URL = %q, %v", legacyURL, err)
	}
	foundAnime := false
	for _, category := range categories {
		if !validCZCategory(category.ID) {
			t.Fatalf("validCZCategory(%q) = false", category.ID)
		}
		if strings.HasSuffix(category.ID, "/dohua") && category.Name == "動漫" {
			foundAnime = true
		}
	}
	if !foundAnime {
		t.Fatal("动画 category must be shown as 動漫")
	}
	if !validCZCategory("") || validCZCategory("../etc") || validCZCategory("movie") {
		t.Fatal("validCZCategory boundary changed")
	}
}

func TestCZCatalogURL(t *testing.T) {
	cases := []struct {
		page     int
		category string
		query    string
		want     string
	}{
		// Page 1 is the canonical /{category} form the site redirects
		// /page/1 to; deeper pages keep /page/{n}.
		{1, "", "", "https://www.4kcz.com/zuixindianying"},
		{2, "", "", "https://www.4kcz.com/zuixindianying/page/2"},
		{1, "movie_bt/movie_bt_series/hj", "", "https://www.4kcz.com/movie_bt/movie_bt_series/hj"},
		{3, "movie_bt/movie_bt_series/hj", "", "https://www.4kcz.com/movie_bt/movie_bt_series/hj/page/3"},
		{2, "", "範例 劇", "https://www.4kcz.com/daoyongjiek0shibushiyoubing?f=_all&p=2&q=%E7%AF%84%E4%BE%8B+%E5%8A%87"},
	}
	for _, tc := range cases {
		got, err := czCatalogURL(tc.page, tc.category, tc.query)
		if err != nil || got != tc.want {
			t.Fatalf("czCatalogURL(%d, %q, %q) = %q, %v; want %q", tc.page, tc.category, tc.query, got, err, tc.want)
		}
	}
	if _, err := czCatalogURL(0, "", ""); err == nil {
		t.Fatal("page 0 must fail")
	}
	if _, err := czCatalogURL(1, "../../admin", ""); err == nil {
		t.Fatal("unknown category must fail")
	}
}

func TestCZValidID(t *testing.T) {
	valid := []string{"abc123.html", "movie_bt/movie_bt_series/abc123.html", "play/abc-1-2.html"}
	for _, id := range valid {
		if !validCZID(id) {
			t.Fatalf("validCZID(%q) = false", id)
		}
	}
	invalid := []string{"", "../secret", "a/../b", "https://www.4kcz.com/movie/x.html",
		"/movie/x.html", "movie/x.html?y=1", "movie/x.html#frag", `movie\x.html`,
		"movie//x.html", "movie/x y.html", "movie/x.html/"}
	for _, id := range invalid {
		if validCZID(id) {
			t.Fatalf("validCZID(%q) = true", id)
		}
		if czDetailURL(id) != "" {
			t.Fatalf("czDetailURL(%q) must be empty", id)
		}
	}
	if got := czDetailURL("movie_bt/movie_bt_series/abc123.html"); got != "https://www.4kcz.com/movie_bt/movie_bt_series/abc123.html" {
		t.Fatalf("czDetailURL = %q", got)
	}
}

func TestCZParseCards(t *testing.T) {
	items := czParseCards(czCardFixture, czBaseURL)
	if len(items) != 2 {
		t.Fatalf("czParseCards = %d items, want 2: %+v", len(items), items)
	}
	first := items[0]
	if first.ID != "4kcz:movie_bt/movie_bt_series/abc123.html" || first.Source != sourceCZ ||
		first.Title != "範例電影" || first.Cover != "https://img.example.com/poster1.jpg" ||
		first.Remark != "HD中字" || first.ChannelName != "廠長資源" || first.CategoryName != "" {
		t.Fatalf("first card = %+v", first)
	}
	second := items[1]
	if second.Title != "範例劇集" || second.Remark != "更新至第12集" ||
		second.Cover != "https://img.example.com/poster2.jpg" {
		t.Fatalf("second card = %+v", second)
	}
	if !czHasMorePages(czCardFixture, 1, len(items)) || czHasMorePages(czCardFixture, 9, len(items)) {
		t.Fatal("czHasMorePages must follow /page/N links")
	}
}

func TestCZParseDetailMultiLine(t *testing.T) {
	id := "movie_bt/movie_bt_series/def456.html"
	drama, chapters, err := czParseDetail(czDetailFixture, id, czDetailURL(id))
	if err != nil {
		t.Fatalf("czParseDetail: %v", err)
	}
	if drama.Title != "範例劇集" || drama.Cover != "https://img.example.com/detail.jpg" ||
		drama.Intro != "這是簡介內容。" || drama.ChannelName != "廠長資源" ||
		drama.OnlineDate != "2025-01-02" {
		t.Fatalf("drama = %+v", drama)
	}
	for _, want := range []string{"2025", "大陆", "剧情", "爱情"} {
		found := false
		for _, tag := range drama.Tags {
			if tag == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("tags %v missing %q", drama.Tags, want)
		}
	}
	if len(chapters) != 3 {
		t.Fatalf("chapters = %d, want 3 (longest line)", len(chapters))
	}
	if drama.TotalEpisode != 3 || !drama.EpisodesVerified {
		t.Fatalf("episode count = %v verified=%v", drama.TotalEpisode, drama.EpisodesVerified)
	}
	first := chapters[0]
	if first.ID != providerChapterID(sourceCZ, id, "1") || first.Title != "第1集" ||
		first.PageURL != "https://www.4kcz.com/play/abc-1-1.html" ||
		first.VideoURL != "adult-page://https://www.4kcz.com/play/abc-1-1.html" ||
		first.PlayLine != "厂长专线" || first.EpisodeString(0) != "1" {
		t.Fatalf("first chapter = %+v", first)
	}
	if len(first.PlaybackVariants) != 1 || first.PlaybackVariants[0] != "https://www.4kcz.com/play/abc-2-1.html" {
		t.Fatalf("first chapter variants = %v, want other line's episode 1 page", first.PlaybackVariants)
	}
	if len(chapters[2].PlaybackVariants) != 0 {
		t.Fatalf("third chapter variants = %v, want none", chapters[2].PlaybackVariants)
	}
}

func TestCZParseDetailNoPlayList(t *testing.T) {
	body := `<html><head><meta property="og:title" content="單片電影"></head><body>
	<img data-original="https://img.example.com/movie.jpg" alt="單片電影">
	<div class="yp_context">電影簡介</div></body></html>`
	id := "movie_bt/movie_bt_series/single.html"
	drama, chapters, err := czParseDetail(body, id, czDetailURL(id))
	if err != nil {
		t.Fatalf("czParseDetail: %v", err)
	}
	if drama.Cover != "https://img.example.com/movie.jpg" || len(chapters) != 1 ||
		chapters[0].Title != "正片" || chapters[0].PageURL != czDetailURL(id) {
		t.Fatalf("drama=%+v chapters=%+v", drama, chapters)
	}
	if _, _, err := czParseDetail(body, "../evil", czBaseURL); err == nil {
		t.Fatal("invalid ID must fail")
	}
}

func TestCZBlockedError(t *testing.T) {
	if !czBlocked("", errors.New("www.4kcz.com HTTP 403")) {
		t.Fatal("HTTP 403 must be treated as WAF block")
	}
	if !czBlocked("<html>SafeLine WAF</html>", nil) {
		t.Fatal("SafeLine body must be treated as WAF block")
	}
	if czBlocked("<html>ok</html>", errors.New("www.4kcz.com HTTP 500")) {
		t.Fatal("HTTP 500 is not a WAF block")
	}
	friendly := czFriendlyError("目錄讀取", "", errors.New("www.4kcz.com HTTP 403"))
	if !strings.Contains(friendly.Error(), "網站防護拒絕") {
		t.Fatalf("friendly error = %v", friendly)
	}
	// Chen's raw Windows error must never reach the UI: no URL, no
	// English url.Error text.
	raw := errors.New(`Get "https://www.4kcz.com:443/zuixindianying": 片源重新導向次數過多`)
	loop := czFriendlyError("目錄讀取", "", raw)
	if !strings.Contains(loop.Error(), "重新導向迴圈") ||
		strings.Contains(loop.Error(), "http") || strings.Contains(loop.Error(), "Get") {
		t.Fatalf("redirect-loop friendly error = %v", loop)
	}
	other := czFriendlyError("目錄讀取", "", errors.New(`Get "https://www.4kcz.com/x": dial tcp: lookup failed`))
	if strings.Contains(other.Error(), "http") || strings.Contains(other.Error(), "dial") {
		t.Fatalf("generic friendly error leaks raw text: %v", other)
	}
}

// A server that redirects to itself forever (the SafeLine challenge
// without a cookie jar) must fail fast with the friendly loop error,
// not spin through the shared client's 10 redirects times retries.
func TestCZFetchRedirectLoop(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, r.URL.Path, http.StatusFound)
	}))
	defer server.Close()
	inner, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	downloader := &Downloader{}
	_, err = downloader.czFetchWithJar(context.Background(), server.URL+"/zuixindianying", "", &czCookieJar{inner: inner})
	if !errors.Is(err, errCZRedirectLoop) {
		t.Fatalf("czFetchWithJar error = %v, want errCZRedirectLoop", err)
	}
	// Mobile attempt loops out at 3 requests, then the desktop-agent
	// attempt gets the same bounded chance: at most 6 in total.
	if got := requests.Load(); got > 6 {
		t.Fatalf("loop made %d requests, want at most 6 (3 per agent)", got)
	}
	friendly := czFriendlyError("目錄讀取", "", err)
	if !strings.Contains(friendly.Error(), "重新導向迴圈") || strings.Contains(friendly.Error(), server.URL) {
		t.Fatalf("friendly error = %v", friendly)
	}
}

// The SafeLine pattern: first hit redirects to the same URL with
// Set-Cookie; presenting that cookie gets the page. The cookie must
// also survive into the next, separate czFetch call (catalog -> detail).
func TestCZFetchCookieChallengeAndPersistence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("cz_waf_test")
		if err != nil || cookie.Value != "passed" {
			http.SetCookie(w, &http.Cookie{Name: "cz_waf_test", Value: "passed", Path: "/"})
			http.Redirect(w, r, r.URL.Path, http.StatusFound)
			return
		}
		w.Write([]byte("<html>ok " + r.URL.Path + "</html>"))
	}))
	defer server.Close()
	inner, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	jar := &czCookieJar{inner: inner}
	downloader := &Downloader{}
	body, err := downloader.czFetchWithJar(context.Background(), server.URL+"/zuixindianying", "", jar)
	if err != nil || !strings.Contains(body, "ok /zuixindianying") {
		t.Fatalf("challenge fetch = %q, %v", body, err)
	}
	// Second request: no redirect dance, the stored cookie is sent.
	body, err = downloader.czFetchWithJar(context.Background(), server.URL+"/movie_bt/movie_bt_series/abc123.html", "", jar)
	if err != nil || !strings.Contains(body, "ok /movie_bt/movie_bt_series/abc123.html") {
		t.Fatalf("second fetch = %q, %v", body, err)
	}
	if czAltHostAddress("https://www.4kcz.com/zuixindianying") != "https://4kcz.com/zuixindianying" ||
		czAltHostAddress("https://4kcz.com/zuixindianying") != "https://www.czzy.site/zuixindianying" ||
		czAltHostAddress(server.URL+"/x") != "" {
		t.Fatal("czAltHostAddress boundary changed")
	}
}

func TestCZMediaCandidatesAndEmbeds(t *testing.T) {
	body := `<html><body>
	<script>var player = {"url":"https:\/\/cdn.example.com\/v\/index.m3u8?token=abc","file":"https://cdn.example.com/v/movie.mp4"};</script>
	<video src="https://cdn.example.com/v/movie.mp4"></video>
	<iframe src="/player/embed.html?id=1"></iframe>
	</body></html>`
	page := "https://www.4kcz.com/play/abc-1-1.html"
	candidates := czMediaCandidates(body, page)
	if len(candidates) != 2 || candidates[0] != "https://cdn.example.com/v/index.m3u8?token=abc" ||
		candidates[1] != "https://cdn.example.com/v/movie.mp4" {
		t.Fatalf("candidates = %v, want m3u8 first then mp4, deduplicated", candidates)
	}
	embeds := czEmbedURLs(body, page)
	if len(embeds) != 1 || embeds[0] != "https://www.4kcz.com/player/embed.html?id=1" {
		t.Fatalf("embeds = %v", embeds)
	}
	relative := czMediaCandidates(`<script>source: "/hls/live.m3u8"</script>`, page)
	if len(relative) != 1 || relative[0] != "https://www.4kcz.com/hls/live.m3u8" {
		t.Fatalf("relative candidates = %v", relative)
	}
}

// Chen 2026-12-20: some categories/seasons silently did not load.
// The fixtures below pin the fallback chain (address forms, host/UA
// switch, empty/irrelevant pages) and the generic card parsing; the
// live site remains WAF-blocked from this environment, so none of
// this proves the real pages — that stays Chen's device check.

func czTestJar(t *testing.T) *czCookieJar {
	t.Helper()
	inner, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &czCookieJar{inner: inner}
}

func TestCZCatalogAddressesFallbackForms(t *testing.T) {
	deep, err := czCatalogAddressesFrom(czBaseURL, 1, "movie_bt/movie_bt_series/hj", "")
	if err != nil {
		t.Fatal(err)
	}
	wantDeep := []string{
		"https://www.4kcz.com/movie_bt/movie_bt_series/hj",
		"https://www.4kcz.com/movie_bt/movie_bt_series/hj/page/1",
		"https://www.4kcz.com/movie_bt/movie_bt_series/hj/",
		"https://www.4kcz.com/movie_bt/movie_bt_series/hj/page/1/",
	}
	if strings.Join(deep, " ") != strings.Join(wantDeep, " ") {
		t.Fatalf("deep category forms = %v, want %v", deep, wantDeep)
	}
	search, err := czCatalogAddressesFrom(czBaseURL, 1, "", "現在就出發")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(search[0], "daoyongjiek0shibushiyoubing") ||
		!strings.Contains(search[0], "f=_all") || !strings.Contains(search[0], "p=1") {
		t.Fatalf("primary search address = %q, want rule endpoint first", search[0])
	}
	joined := strings.Join(search, "\n")
	// Simplified query variant （现在就出发， URL-escaped) must be tried
	// before the parameter variants.
	if !strings.Contains(joined, "q=%E7%8E%B0%E5%9C%A8%E5%B0%B1%E5%87%BA%E5%8F%91") {
		t.Fatalf("search forms missing simplified query variant: %v", search)
	}
	attempts := czCatalogAttempts(deep)
	// Address forms (mobile) -> alt host -> desktop UA -> alt+desktop.
	if attempts[0].address != wantDeep[0] || attempts[0].userAgent != czUserAgent ||
		attempts[1].address != wantDeep[1] {
		t.Fatalf("first attempts = %+v, want canonical then /page/1 mobile", attempts[:2])
	}
	sawAlt, sawDesktop := false, false
	backupIndex, lastTwinIndex := -1, -1
	for index, attempt := range attempts {
		if strings.HasPrefix(attempt.address, "https://4kcz.com/") {
			sawAlt = true
			lastTwinIndex = index
		}
		if attempt.userAgent == adultUserAgent {
			sawDesktop = true
		}
		if strings.HasPrefix(attempt.address, "https://www.czzy.site/") && backupIndex < 0 {
			backupIndex = index
		}
	}
	if !sawAlt || !sawDesktop {
		t.Fatalf("attempts missing alt-host or desktop-UA switch: %+v", attempts)
	}
	// The backup host must be reachable from www.4kcz.com (the twin
	// swap alone never got there) and only after the twin stage.
	if backupIndex < 0 || backupIndex < lastTwinIndex {
		t.Fatalf("backup-host attempt index = %d, last twin = %d; want backup after twin: %+v",
			backupIndex, lastTwinIndex, attempts)
	}
	if czBackupHostAddress("https://www.4kcz.com/zuixindianying") != "https://www.czzy.site/zuixindianying" ||
		czBackupHostAddress("https://4kcz.com/zuixindianying") != "https://www.czzy.site/zuixindianying" ||
		czBackupHostAddress("https://www.czzy.site/zuixindianying") != "" ||
		czBackupHostAddress("https://example.com/zuixindianying") != "" {
		t.Fatal("czBackupHostAddress boundary changed")
	}
}

const czGenericCardFixture = `<html><body>
<nav><a href="/movie_bt/movie_bt_series/side.html"><img data-original="https://img.example.com/nav.jpg" alt="導覽推薦"></a></nav>
<main>
<div class="vod-card">
  <a class="poster" href="/movie_bt/movie_bt_series/div1.html"><img data-lazy="https://img.example.com/div1.jpg" src="/static/loading.gif" alt=""></a>
  <h3><a href="/movie_bt/movie_bt_series/div1.html">分區卡片劇</a></h3>
  <span class="update-note">更新至第8集</span>
</div>
<article class="item">
  <a href="/movie_bt/movie_bt_series/art1.html"><img srcset="https://img.example.com/art1.jpg 1x, https://img.example.com/art1@2x.jpg 2x" alt="文章卡片電影"></a>
  <div class="card-remark">HD中字</div>
</article>
<div class="vod-card">
  <a href="/play/div1-1-1.html"><img data-original="https://img.example.com/play.jpg" alt="播放頁不是卡片"></a>
</div>
<aside><ul><li><a href="/movie_bt/movie_bt_series/text1.html">側欄文字連結</a></li></ul></aside>
</main></body></html>`

func TestCZParseCardsGenericMarkup(t *testing.T) {
	items := czParseCards(czGenericCardFixture, czBaseURL)
	if len(items) != 2 {
		t.Fatalf("generic cards = %d, want 2 (div+article, no nav/play/sidebar): %+v", len(items), items)
	}
	if items[0].Title != "分區卡片劇" || items[0].Cover != "https://img.example.com/div1.jpg" ||
		items[0].Remark != "更新至第8集" {
		t.Fatalf("div card = %+v, want heading title + data-lazy cover + update remark", items[0])
	}
	if items[1].Title != "文章卡片電影" || items[1].Cover != "https://img.example.com/art1.jpg" ||
		items[1].Remark != "HD中字" {
		t.Fatalf("article card = %+v, want alt title + srcset cover", items[1])
	}
}

func TestCZParseCardsTextOnlySearchList(t *testing.T) {
	body := `<html><body><ul class="search-list">
	<li><a href="/movie_bt/movie_bt_series/t1.html">文字搜尋劇 第一季</a></li>
	<li><a href="/movie_bt/movie_bt_series/t2.html">文字搜尋劇 第二季</a></li>
	<li><a href="/zuixindianying">最新电影</a></li>
	</ul></body></html>`
	items := czParseCards(body, czBaseURL)
	if len(items) != 2 || items[0].Title != "文字搜尋劇 第一季" || items[1].Title != "文字搜尋劇 第二季" {
		t.Fatalf("text-only search cards = %+v, want 2 title anchors", items)
	}
}

func TestCZCatalogDeepCategoryPage1Fallback(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/movie_bt/movie_bt_series/hj/page/1" {
			w.Write([]byte(czGenericCardFixture))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/hj", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 {
		t.Fatalf("deep category fallback = %d items, %v; want cards from /page/1", len(items), err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) < 2 || paths[0] != "/movie_bt/movie_bt_series/hj" ||
		paths[1] != "/movie_bt/movie_bt_series/hj/page/1" {
		t.Fatalf("request order = %v, want canonical 404 then /page/1", paths)
	}
}

func TestCZCatalogEmptyCardsDesktopUAFallback(t *testing.T) {
	var sawDesktop atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == adultUserAgent {
			sawDesktop.Store(true)
			w.Write([]byte(czGenericCardFixture))
			return
		}
		// Mobile layout answers 200 with no parseable cards: the old
		// code returned this as a silent empty category.
		w.Write([]byte(`<html><body><div class="app-tip">請使用APP觀看</div></body></html>`))
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/mj", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 || !sawDesktop.Load() {
		t.Fatalf("empty-cards UA fallback = %d items, %v, desktop=%v", len(items), err, sawDesktop.Load())
	}
}

func TestCZCatalogSearchSimplifiedAndRelevanceFallback(t *testing.T) {
	irrelevant := `<html><body><div class="vod-card">
	<a href="/movie_bt/movie_bt_series/other.html"><img data-original="https://img.example.com/o.jpg" alt="完全無關的電影"></a>
	</div></body></html>`
	relevant := `<html><body><div class="vod-card">
	<a href="/movie_bt/movie_bt_series/s4.html"><img data-original="https://img.example.com/s4.jpg" alt="现在就出发 第四季"></a>
	<span class="jidi">更新至第10集</span></div></body></html>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "现在就出发" {
			w.Write([]byte(relevant))
			return
		}
		// Traditional query: endpoint answers with a generic listing
		// that parses to cards but matches nothing.
		w.Write([]byte(irrelevant))
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "", "現在就出發", server.URL, czTestJar(t))
	if err != nil || len(items) != 1 || items[0].Title != "现在就出发 第四季" {
		t.Fatalf("search fallback = %+v, %v; want simplified-query relevant card", items, err)
	}
}

func TestCZCatalogAllEmptyCategoryErrorsSearchEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><body><p>暫無內容</p></body></html>`))
	}))
	defer server.Close()
	downloader := &Downloader{}
	if _, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "fanju", "", server.URL, czTestJar(t)); err == nil ||
		!strings.Contains(err.Error(), "沒有可辨識的作品") {
		t.Fatalf("all-empty category error = %v, want visible layout error", err)
	}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "", "不存在的劇名xyz", server.URL, czTestJar(t))
	if err != nil || len(items) != 0 {
		t.Fatalf("all-empty search = %d items, %v; want legitimate empty, no error", len(items), err)
	}
}

func TestCZFetch404DesktopUAFallback(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("User-Agent") != adultUserAgent {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`<html>desktop ok</html>`))
	}))
	defer server.Close()
	downloader := &Downloader{}
	body, err := downloader.czFetchWithJar(context.Background(), server.URL+"/movie_bt/movie_bt_series/x.html", "", czTestJar(t))
	if err != nil || !strings.Contains(body, "desktop ok") || requests.Load() != 2 {
		t.Fatalf("404 UA fallback = %q, %v, requests=%d; want mobile 404 then desktop 200", body, err, requests.Load())
	}
}

const czSearchSeasonFixture = `<html><body><main>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s1.html"><img data-original="https://img.example.com/s1.jpg" alt="现在就出发"></a><span class="jidi">全12集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s2.html"><img data-original="https://img.example.com/s2.jpg" alt="现在就出发 第二季"></a><span class="jidi">全12集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s3.html"><img data-original="https://img.example.com/s3.jpg" alt="现在就出发 第三季"></a><span class="jidi">全12集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s4.html"><img data-original="https://img.example.com/s4.jpg" alt="现在就出发 第四季"></a><span class="jidi">更新至第10集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s4x.html"><img data-original="https://img.example.com/s4x.jpg" alt="现在就出发 第四季加更版"></a><span class="jidi">更新至第3集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/other.html"><img data-original="https://img.example.com/ot.jpg" alt="现在就告白 第四季"></a><span class="jidi">全8集</span></div>
</main></body></html>`

// The season selector is only as good as the search cards feeding
// it: simplified site titles from generic div cards must assemble
// into seasons for a traditional-titled current drama.
func TestCZSearchFixtureBuildsSeasons(t *testing.T) {
	rows := czParseCards(czSearchSeasonFixture, czBaseURL)
	if len(rows) != 6 {
		t.Fatalf("search fixture cards = %d, want 6: %+v", len(rows), rows)
	}
	current := nativeDrama{
		ID: "4kcz:movie_bt/movie_bt_series/s4.html", Source: sourceCZ,
		SourceID: "movie_bt/movie_bt_series/s4.html", Title: "現在就出發 第四季",
	}
	seasons, err := fetchGenericSeriesSeasonsWith(
		context.Background(), current,
		func(_ context.Context, page int, _ string) ([]Drama, bool, error) {
			if page > 1 {
				return nil, false, nil
			}
			return rows, false, nil
		},
		func(_ context.Context, _ Drama) (int, error) { return 12, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 4 {
		t.Fatalf("seasons = %d, want 4 (no 加更版/告白）: %+v", len(seasons), seasons)
	}
	for index, season := range seasons {
		if season.Number != index+1 || season.Label == "" {
			t.Fatalf("season %d = number %d label %q", index, season.Number, season.Label)
		}
	}
	if seasons[3].Drama.ID != current.ID {
		t.Fatalf("season 4 ID = %q, want current drama %q", seasons[3].Drama.ID, current.ID)
	}
}

// Playback variants are tried sequentially: a dead primary playlist
// must fall through to the alternate line's playlist, in order.
func TestCZResolveMediaVariantSequentialFallback(t *testing.T) {
	var mu sync.Mutex
	var playlistOrder []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/play/main-1-1.html":
			w.Write([]byte(`<html><script>var p={"url":"` + server.URL + `/dead/index.m3u8"};</script></html>`))
		case "/play/alt-2-1.html":
			w.Write([]byte(`<html><script>var p={"url":"` + server.URL + `/good/index.m3u8"};</script></html>`))
		case "/dead/index.m3u8":
			mu.Lock()
			playlistOrder = append(playlistOrder, "dead")
			mu.Unlock()
			http.NotFound(w, r)
		case "/good/seg1.ts":
			w.Write([]byte("segment"))
		case "/good/index.m3u8":
			mu.Lock()
			playlistOrder = append(playlistOrder, "good")
			mu.Unlock()
			w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:10,\nseg1.ts\n#EXT-X-ENDLIST\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	task := Task{Chapter: Chapter{
		Source:           sourceCZ,
		PageURL:          server.URL + "/play/main-1-1.html",
		PlaybackVariants: []string{server.URL + "/play/alt-2-1.html"},
	}}
	downloader := &Downloader{client: &http.Client{}}
	media, err := downloader.resolveCZMediaFrom(context.Background(), task, server.URL, czTestJar(t))
	if err != nil {
		t.Fatalf("resolveCZMediaFrom: %v", err)
	}
	if media.URL != server.URL+"/good/index.m3u8" || media.Playlist == "" {
		t.Fatalf("media = %q playlist=%q, want alternate line promoted", media.URL, media.Playlist)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(playlistOrder) != 2 || playlistOrder[0] != "dead" || playlistOrder[1] != "good" {
		t.Fatalf("playlist attempt order = %v, want [dead good]", playlistOrder)
	}
}

// An actor-name search legitimately matches no title: after a few
// irrelevant listings (plus the bounded search-form discovery
// stage, which finds no form here) the first result is returned
// instead of walking the whole fallback matrix.
func TestCZCatalogIrrelevantSearchStopsEarly(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Write([]byte(`<html><body><div class="vod-card">
		<a href="/movie_bt/movie_bt_series/actor.html"><img data-original="https://img.example.com/a.jpg" alt="某演員主演的電影"></a>
		</div></body></html>`))
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "", "某演員", server.URL, czTestJar(t))
	if err != nil || len(items) != 1 {
		t.Fatalf("irrelevant search = %+v, %v; want first listing kept", items, err)
	}
	if got := requests.Load(); got > 5 {
		t.Fatalf("irrelevant search made %d requests, want at most 5 (3 listings + 2 discovery pages)", got)
	}
}

func TestCZCategorySlashAndDetailCleanup(t *testing.T) {
	if !validNativeCategory(sourceCZ, "movie_bt/movie_bt_series/meiguodianying") {
		t.Fatal("deep category id rejected")
	}
	if validNativeCategory(sourceDDYS, "a/b") {
		t.Fatal("slash category accepted for other source")
	}
	body := `<html><head><meta property="og:title" content="範例電影">
	<meta property="og:image" content="https://img.example.com/p.jpg"></head><body>
	<h1>範例電影</h1><div class="yp_context">簡介內容</div>
	<p>年份：2026 类型：喜劇 已被惡意劫持跳轉，請將本機DNS設為223.5.5.5 廠長資源備用地址：www.czzy.site</p>
	<div class="paly_list_btn"><a href="/play/1.html">1-1080P</a>
	<a href="/play/2.html">2-1080P</a><a href="/play/3.html">3-1080P</a></div>
	</body></html>`
	drama, chapters, err := czParseDetail(body, "movie_bt/sample.html", czBaseURL+"/movie_bt/sample.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].Title != "正片" || len(chapters[0].PlaybackVariants) != 2 {
		t.Fatalf("chapters = %+v", chapters)
	}
	if drama.CategoryName == czSourceName {
		t.Fatalf("category name is site name: %+v", drama)
	}
	for _, tag := range drama.Tags {
		if strings.Contains(tag, "劫持") || strings.Contains(tag, "czzy") {
			t.Fatalf("announcement leaked into tags: %q", tag)
		}
	}
}

// Chen's device detail (2026-12-20) showed the whole announcement as
// a tag box above the synopsis: it filled the 地区 field, which the
// earlier cleanup never touched. Every field must be cleaned, and a
// synopsis sharing its field with the announcement must survive.
func TestCZDetailAnnouncementInRegionAndIntro(t *testing.T) {
	announcement := "已被惡意劫持跳轉，為保證正常存取本站，請將本機DNS設為223.5.5.5與119.29.29.29 " +
		"關於本站-公告 分類篩選 美劇 日劇 韓劇 求片須知 廠長資源備用地址：www.czzy.site " +
		"歡迎大家分享給身邊朋友！為確保正常觀看，請使用谷歌瀏覽器。" +
		"Telegram 官方群：點此加入（需魔法）"
	body := `<html><head><meta property="og:title" content="超級倒霉日"></head><body>
	<h1>超級倒霉日</h1>
	<div class="yp_context">` + announcement + `超級倒霉日，英文名為Bad Day，是2026年上映的美國喜劇電影。</div>
	<p>年份：2026 地区：` + announcement + ` 类型：喜劇 上映：2026-12-11</p>
	<div class="paly_list_btn"><a href="/play/1.html">1-1080P</a></div>
	</body></html>`
	drama, chapters, err := czParseDetail(body, "movie_bt/sample.html", czBaseURL+"/movie_bt/sample.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 {
		t.Fatalf("chapters = %+v", chapters)
	}
	for _, field := range []string{drama.Desc, drama.Intro, drama.TypeName, drama.CategoryName, drama.OnlineDate} {
		if czHasAnnouncement(field) {
			t.Fatalf("announcement leaked into field: %q", field)
		}
	}
	for _, tag := range drama.Tags {
		if czHasAnnouncement(tag) || len([]rune(tag)) > 24 {
			t.Fatalf("announcement leaked into tags: %q", tag)
		}
	}
	if !strings.Contains(drama.Desc, "Bad Day") || !strings.Contains(drama.Desc, "美國喜劇電影") {
		t.Fatalf("synopsis lost in cleanup: %q", drama.Desc)
	}
}

// First usable line starts playback: when the primary line's playlist
// answers, alternate-line play pages must not be fetched at all
// (Chen, 2026-12-20: 正在準備播放 waited on every line).
func TestCZResolveMediaFirstLineSkipsAlternatePages(t *testing.T) {
	var altPageRequests atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/play/main-1-1.html":
			w.Write([]byte(`<html><script>var p={"url":"` + server.URL + `/good/index.m3u8"};</script></html>`))
		case "/play/alt-2-1.html":
			altPageRequests.Add(1)
			w.Write([]byte(`<html><script>var p={"url":"` + server.URL + `/alt/index.m3u8"};</script></html>`))
		case "/good/seg1.ts", "/alt/seg1.ts":
			w.Write([]byte("segment"))
		case "/good/index.m3u8", "/alt/index.m3u8":
			w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:10,\nseg1.ts\n#EXT-X-ENDLIST\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	task := Task{Chapter: Chapter{
		Source:           sourceCZ,
		PageURL:          server.URL + "/play/main-1-1.html",
		PlaybackVariants: []string{server.URL + "/play/alt-2-1.html"},
	}}
	downloader := &Downloader{client: &http.Client{}}
	media, err := downloader.resolveCZMediaFrom(context.Background(), task, server.URL, czTestJar(t))
	if err != nil {
		t.Fatalf("resolveCZMediaFrom: %v", err)
	}
	if media.URL != server.URL+"/good/index.m3u8" {
		t.Fatalf("media = %q, want primary line", media.URL)
	}
	if got := altPageRequests.Load(); got != 0 {
		t.Fatalf("alternate play page fetched %d times, want 0", got)
	}
}

// Category layouts do not all put the poster in the first <img>'s
// data-original: overlay/spinner images come first, some cards use a
// background-image or <picture><source>, some carry the poster in a
// data-* attribute on the anchor. Every variant must yield a cover.
func TestCZParseCardsPosterVariants(t *testing.T) {
	body := `<html><body>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/bg1.html">
<span class="thumb" style="background-image:url('https://img.example.com/bg1.jpg')"></span>
<span class="title">背景圖電影</span></a><span class="jidi">HD</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/pic1.html">
<picture><source data-srcset="https://img.example.com/pic1.jpg 1x"><img src="/static/loading.gif" alt="圖片標籤劇"></picture>
</a><span class="jidi">全12集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/ov1.html">
<img src="/static/play-icon.png" alt=""><img data-echo="https://img.example.com/ov1.jpg" alt="覆蓋圖示劇">
</a><span class="jidi">更新至第3集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/da1.html" data-thumb="https://img.example.com/da1.jpg">
<span class="title">錨點屬性電影</span></a><span class="jidi">HD</span></div>
</body></html>`
	items := czParseCards(body, czBaseURL)
	want := map[string]string{
		"背景圖電影":  "https://img.example.com/bg1.jpg",
		"圖片標籤劇":  "https://img.example.com/pic1.jpg",
		"覆蓋圖示劇":  "https://img.example.com/ov1.jpg",
		"錨點屬性電影": "https://img.example.com/da1.jpg",
	}
	if len(items) != len(want) {
		t.Fatalf("poster variant cards = %d, want %d: %+v", len(items), len(want), items)
	}
	for _, item := range items {
		cover, _ := item.Cover.(string)
		if want[item.Title] != cover {
			t.Fatalf("card %q cover = %q, want %q", item.Title, cover, want[item.Title])
		}
	}
}

// A mobile text-row layout parses to cards with no poster URLs; the
// catalog matrix must keep trying (desktop layout) instead of
// returning a posterless category on the first parseable attempt.
func TestCZCatalogPosterlessLayoutFallsThrough(t *testing.T) {
	textOnly := `<html><body>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/t1.html"><span class="title">文字卡電影一</span></a><span class="jidi">HD</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/t2.html"><span class="title">文字卡電影二</span></a><span class="jidi">HD</span></div>
</body></html>`
	var sawDesktop atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == adultUserAgent {
			sawDesktop.Store(true)
			w.Write([]byte(czGenericCardFixture))
			return
		}
		w.Write([]byte(textOnly))
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/dyy", "", server.URL, czTestJar(t))
	if err != nil || len(items) == 0 || !sawDesktop.Load() {
		t.Fatalf("posterless fallthrough = %d items, %v, desktop=%v", len(items), err, sawDesktop.Load())
	}
	if czCoverCount(items)*2 < len(items) {
		t.Fatalf("posterless fallthrough covers = %d/%d, want poster layout", czCoverCount(items), len(items))
	}
}

// Poster downloads for this source must carry the title's detail page
// as Referer (where the site itself shows the poster), not only the
// homepage, or hotlink protection can reject category posters.
func TestCZCoverRefererIsDetailPage(t *testing.T) {
	drama := nativeDrama{
		ID:       "4kcz:movie_bt/movie_bt_series/abc123.html",
		Source:   sourceCZ,
		SourceID: "movie_bt/movie_bt_series/abc123.html",
		Title:    "範例電影",
	}
	got := nativeCoverRefererForDrama(&Downloader{}, drama, "https://img.example.com/p.jpg")
	want := "https://www.4kcz.com/movie_bt/movie_bt_series/abc123.html"
	if got != want {
		t.Fatalf("cz cover referer = %q, want detail page %q", got, want)
	}
}

// A category that loads on the first attempt must still cost exactly
// one request: the twin/desktop/backup/discovery stages are failure
// paths only.
func TestCZCatalogNormalPathSingleRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Write([]byte(czGenericCardFixture))
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/hj", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 {
		t.Fatalf("normal catalog = %d items, %v", len(items), err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("normal catalog made %d requests, want 1", got)
	}
}

// Homepage navigation discovery: simplified labels match traditional
// category names, 動漫 finds 动画 via alias, and off-site / query /
// detail links are never accepted as a category path.
func TestCZDiscoverCategoryPathNavFixture(t *testing.T) {
	home := `<html><body><header><nav><ul>
	<li><a href="/">首页</a></li>
	<li><a href="/zuixindianying">最新电影</a></li>
	<li><a href="/dianshiju-new">电视剧</a></li>
	<li><a href="https://www.czzy.site/dongman">动画</a></li>
	<li><a href="https://evil.example/hanju">韩剧</a></li>
	<li><a href="/hanju?from=nav">韩剧</a></li>
	<li><a href="/movie_bt/movie_bt_series/abc.html">日剧</a></li>
	<li><a href="/meiju-list">美剧 128</a></li>
	</ul></nav></header></body></html>`
	cases := map[string]string{
		"movie_bt/movie_bt_series/dianshiju": "/dianshiju-new",
		"movie_bt/movie_bt_series/dohua":     "/dongman",
		"movie_bt/movie_bt_series/mj":        "/meiju-list",
		"":                                   "/zuixindianying",
		// Only off-site/query links carry the 韓劇 label: rejected.
		"movie_bt/movie_bt_series/hj": "",
		// Only a detail-page link carries the 日劇 label: rejected.
		"movie_bt/movie_bt_series/rj": "",
		"fanju":                       "",
	}
	for category, want := range cases {
		if got := czDiscoverCategoryPath(home, czBaseURL, category); got != want {
			t.Fatalf("czDiscoverCategoryPath(%q) = %q, want %q", category, got, want)
		}
	}
	if got := czSafeDiscoveredPath("//evil.example/x", czBaseURL); got != "" {
		t.Fatalf("protocol-relative off-site path accepted: %q", got)
	}
	if got := czSafeDiscoveredPath("/a/../b", czBaseURL); got != "" {
		t.Fatalf("dot-segment path accepted: %q", got)
	}
	if got := czSafeDiscoveredPath("/"+strings.Repeat("a", 300), czBaseURL); got != "" {
		t.Fatalf("overlong path accepted: %q", got)
	}
}

// The rule's slug 404s on every form/host/agent, but the homepage
// navigation points at the category's real path: discovery loads it.
func TestCZCatalogCategoryDiscoveryFallback(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Write([]byte(`<html><body><nav>
			<a href="/zuixindianying">最新电影</a>
			<a href="/hanju-list">韩剧</a>
			</nav></body></html>`))
		case "/hanju-list":
			w.Write([]byte(czGenericCardFixture))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/hj", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 {
		t.Fatalf("category discovery = %d items, %v; want cards from discovered /hanju-list", len(items), err)
	}
	mu.Lock()
	defer mu.Unlock()
	foundHome, foundDiscovered := false, false
	for _, path := range paths {
		if path == "/" {
			foundHome = true
		}
		if path == "/hanju-list" {
			foundDiscovered = true
		}
	}
	if !foundHome || !foundDiscovered {
		t.Fatalf("request paths = %v, want homepage then discovered path", paths)
	}
}

// Search-form discovery: GET form with a keyword input and hidden
// fields is parsed; POST and off-site forms are rejected.
func TestCZDiscoverSearchFormFixture(t *testing.T) {
	home := `<html><body>
	<form method="post" action="/post-search"><input type="text" name="wd"></form>
	<form action="https://evil.example/search"><input type="text" name="q"></form>
	<form action="/sousuo" method="get">
	<input type="hidden" name="f" value="all">
	<input type="text" name="wd" placeholder="搜索影片">
	<input type="submit" value="搜索">
	</form></body></html>`
	form, ok := czDiscoverSearchForm(home, czBaseURL)
	if !ok || form.actionPath != "/sousuo" || form.field != "wd" || form.extra.Get("f") != "all" {
		t.Fatalf("discovered form = %+v, %v; want /sousuo wd f=all", form, ok)
	}
	addresses := czSearchFormAddresses(czBaseURL, form, 1, "現在就出發")
	if len(addresses) != 2 ||
		!strings.Contains(addresses[0], "wd=%E7%8F%BE%E5%9C%A8") ||
		!strings.Contains(addresses[1], "wd=%E7%8E%B0%E5%9C%A8") ||
		!strings.Contains(addresses[0], "f=all") {
		t.Fatalf("search form addresses = %v, want traditional then simplified keyword", addresses)
	}
	if _, ok := czDiscoverSearchForm(
		`<form method="post" action="/s"><input name="q"></form>`, czBaseURL); ok {
		t.Fatal("POST search form must be rejected")
	}
	if _, ok := czDiscoverSearchForm(
		`<form action="/login"><input name="username"><input type="password" name="password"></form>`,
		czBaseURL); ok {
		t.Fatal("login form must not be taken as search form")
	}
}

// The rule's search endpoint 404s in every variant, but the site's
// own search form answers: season search recovers through it.
func TestCZCatalogSearchFormDiscoveryFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Write([]byte(`<html><body>
			<form action="/sousuo" method="get">
			<input type="hidden" name="f" value="all">
			<input type="text" name="wd" placeholder="搜索">
			</form></body></html>`))
		case "/sousuo":
			if r.URL.Query().Get("wd") == "现在就出发" && r.URL.Query().Get("f") == "all" {
				w.Write([]byte(czSearchSeasonFixture))
				return
			}
			w.Write([]byte(`<html><body><p>暫無內容</p></body></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "", "現在就出發", server.URL, czTestJar(t))
	if err != nil || len(items) != 6 {
		t.Fatalf("search form discovery = %d items, %v; want season fixture cards", len(items), err)
	}
}

// A playlist that answers while its first segment is HTTP 502 is a
// dead route (Chen, 2026-12-20): resolve must probe the segment,
// mark the host dead and promote the alternate line instead of
// handing the player a route that fails on open.
func TestCZResolveMediaSegment502SwitchesLine(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/play/main-1-1.html":
			w.Write([]byte(`<html><script>var p={"url":"` + server.URL + `/dead/index.m3u8"};</script></html>`))
		case "/play/alt-2-1.html":
			w.Write([]byte(`<html><script>var p={"url":"` + server.URL + `/good/index.m3u8"};</script></html>`))
		case "/dead/index.m3u8", "/good/index.m3u8":
			w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:10,\nseg1.ts\n#EXT-X-ENDLIST\n"))
		case "/dead/seg1.ts":
			w.WriteHeader(http.StatusBadGateway)
		case "/good/seg1.ts":
			w.Write([]byte("segment"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	task := Task{Chapter: Chapter{
		Source:           sourceCZ,
		PageURL:          server.URL + "/play/main-1-1.html",
		PlaybackVariants: []string{server.URL + "/play/alt-2-1.html"},
	}}
	downloader := &Downloader{client: &http.Client{}}
	media, err := downloader.resolveCZMediaFrom(context.Background(), task, server.URL, czTestJar(t))
	if err != nil {
		t.Fatalf("resolveCZMediaFrom: %v", err)
	}
	if media.URL != server.URL+"/good/index.m3u8" {
		t.Fatalf("media = %q, want alternate line after segment 502", media.URL)
	}
}

// Detail 类型 genres must not become the category: 喜劇 is a tag only,
// 動畫連載 folds to the 動漫 menu name (no duplicate chip).
func TestCZDetailKindCategoryNormalization(t *testing.T) {
	if got := czKindCategoryName("喜劇"); got != "" {
		t.Fatalf("czKindCategoryName(喜劇) = %q, want empty", got)
	}
	if got := czKindCategoryName("動畫連載"); got != "動漫" {
		t.Fatalf("czKindCategoryName(動畫連載) = %q, want 動漫", got)
	}
	if got := czKindCategoryName("剧情/爱情"); got != "" {
		t.Fatalf("czKindCategoryName(剧情/爱情) = %q, want empty", got)
	}
	body := `<html><head><meta property="og:title" content="範例動畫"></head><body>
<h1>範例動畫</h1><p>年份：2026 类型：動畫連載/喜劇</p>
<div class="paly_list_btn"><a href="/play/1.html">第1集</a></div>
</body></html>`
	drama, _, err := czParseDetail(body, "movie_bt/sample.html", czBaseURL+"/movie_bt/sample.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.CategoryName != "動漫" {
		t.Fatalf("CategoryName = %q, want 動漫", drama.CategoryName)
	}
	for _, tag := range drama.Tags {
		if tag == "動畫連載" {
			t.Fatalf("動畫連載 tag not folded: %v", drama.Tags)
		}
	}
}

// A category page that loaded once is served from the in-memory
// success cache when a later walk is refused by the WAF, instead of
// surfacing the refusal over a catalog the user already saw.
func TestCZCatalogSuccessCacheFallbackOnWAF(t *testing.T) {
	var blocked atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if blocked.Load() {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("SafeLine WAF"))
			return
		}
		w.Write([]byte(czCardFixture))
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/dyy", "", server.URL, czTestJar(t))
	if err != nil || len(items) == 0 {
		t.Fatalf("first catalog = %d items, %v", len(items), err)
	}
	blocked.Store(true)
	cached, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/dyy", "", server.URL, czTestJar(t))
	if err != nil || len(cached) != len(items) {
		t.Fatalf("WAF fallback = %d items, %v; want cached %d", len(cached), err, len(items))
	}
}

// Regression (Chen, Windows #2948, 2026-12-20): only 全部/豆瓣Top250
// catalogs loaded; every deep category failed. When both proven
// address forms 404, discovery from the homepage navigation must
// run immediately — not after the full host/agent matrix burst —
// and the discovered path is cached for the next load.
func TestCZCatalogEarlyDiscoveryAndCache(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Write([]byte(`<html><body><nav>
				<a href="/zuixindianying">最新电影</a>
				<a href="/hanguoju">韩剧</a>
				</nav></body></html>`))
		case "/hanguoju":
			w.Write([]byte(czGenericCardFixture))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/hj", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 {
		t.Fatalf("early discovery = %d items, %v", len(items), err)
	}
	mu.Lock()
	first := append([]string(nil), paths...)
	paths = nil
	mu.Unlock()
	want := []string{
		"/movie_bt/movie_bt_series/hj",
		"/movie_bt/movie_bt_series/hj/page/1",
		"/",
		"/hanguoju",
	}
	if strings.Join(first, " ") != strings.Join(want, " ") {
		t.Fatalf("request order = %v, want %v (no matrix burst before discovery)", first, want)
	}
	// Second load is served by the success cache (SWR, Chen
	// 2026-12-20 category speed): zero requests, discovered path
	// remembered for when the cache expires.
	items, _, err = downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/hj", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 {
		t.Fatalf("cached discovery = %d items, %v", len(items), err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 0 {
		t.Fatalf("cached load requests = %v, want none (SWR cache)", paths)
	}
}

// A WAF refusal on every combination stops after a bounded number
// of attempts instead of walking the whole matrix.
func TestCZCatalogBlockedStopsEarly(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`<html>safeline</html>`))
	}))
	defer server.Close()
	downloader := &Downloader{}
	_, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/mj", "", server.URL, czTestJar(t))
	if err == nil {
		t.Fatal("blocked catalog must error")
	}
	if got := requests.Load(); got > 4 {
		t.Fatalf("blocked catalog made %d requests, want bounded", got)
	}
}

// Regression (Chen, #2948): 豆瓣Top250 titles' line answered
// playlist-OK but segment-403 while 全部 titles played. A 403
// segment retries with alternate referer/UA combinations, and a
// stream harvested from an embed frame carries the embed page as
// its referer.
func TestCZResolve403HeaderCombosAndEmbedReferer(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/play/old-1-1.html":
			w.Write([]byte(`<html><script>var p={"url":"` + server.URL + `/old/index.m3u8"};</script></html>`))
		case "/old/index.m3u8":
			w.Write([]byte("#EXTM3U\n#EXTINF:10,\nseg1.ts\n#EXT-X-ENDLIST\n"))
		case "/old/seg1.ts":
			// Segment is referer-bound to the site root.
			if r.Header.Get("Referer") != server.URL+"/" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Write([]byte("segment"))
		case "/play/embed-1-1.html":
			w.Write([]byte(`<html><iframe src="` + server.URL + `/player/frame.html"></iframe></html>`))
		case "/player/frame.html":
			w.Write([]byte(`<html><script>var p={"url":"` + server.URL + `/emb/index.m3u8"};</script></html>`))
		case "/emb/index.m3u8":
			w.Write([]byte("#EXTM3U\n#EXTINF:10,\nseg1.ts\n#EXT-X-ENDLIST\n"))
		case "/emb/seg1.ts":
			if r.Header.Get("Referer") != server.URL+"/player/frame.html" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Write([]byte("segment"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	downloader := &Downloader{client: &http.Client{}}
	media, err := downloader.resolveCZMediaFrom(context.Background(), Task{Chapter: Chapter{
		Source: sourceCZ, PageURL: server.URL + "/play/old-1-1.html",
	}}, server.URL, czTestJar(t))
	if err != nil || media.URL != server.URL+"/old/index.m3u8" ||
		media.Referer != server.URL+"/" {
		t.Fatalf("403 combo resolve = %+v, %v; want root-referer success", media, err)
	}
	media, err = downloader.resolveCZMediaFrom(context.Background(), Task{Chapter: Chapter{
		Source: sourceCZ, PageURL: server.URL + "/play/embed-1-1.html",
	}}, server.URL, czTestJar(t))
	if err != nil || media.URL != server.URL+"/emb/index.m3u8" ||
		media.Referer != server.URL+"/player/frame.html" {
		t.Fatalf("embed referer resolve = %+v, %v", media, err)
	}
}

// Regression (Chen, 2026-12-20): 《鬥破蒼穹劇場版雙帝之戰》96 分鐘
// 顯示共 2 集 1080P-1/1080P-2 — two lines of one movie, not two
// episodes. Quality/line labels merge into one 正片 chapter with
// the other line as a playback variant, in either label order and
// whether they sit in one list or one list per line.
func TestCZParseDetailMovieQualityLinesMerge(t *testing.T) {
	id := "movie_bt/movie_bt_series/doupo.html"
	singleList := `<html><head><meta property="og:title" content="鬥破蒼穹劇場版雙帝之戰 - 厂长资源"></head><body>
<h1>鬥破蒼穹劇場版雙帝之戰</h1>
<p>年份：2026 类型：動畫電影</p>
<div class="ypxingq">厂长专线</div>
<div class="paly_list_btn">
<a href="/play/doupo-1-1.html">1080P-1</a>
<a href="/play/doupo-1-2.html">1080P-2</a>
</div></body></html>`
	drama, chapters, err := czParseDetail(singleList, id, czDetailURL(id))
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].Title != "正片" || drama.TotalEpisode != 1 {
		t.Fatalf("movie chapters = %+v total=%v, want one 正片", chapters, drama.TotalEpisode)
	}
	if chapters[0].PageURL != "https://www.4kcz.com/play/doupo-1-1.html" ||
		len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] != "https://www.4kcz.com/play/doupo-1-2.html" {
		t.Fatalf("merged chapter = %+v, want line 2 as variant", chapters[0])
	}
	// Reversed label order (1-1080P) and one list per line.
	twoLists := `<html><head><meta property="og:title" content="範例電影"></head><body>
<h1>範例電影</h1><p>年份：2026 类型：电影</p>
<div class="ypxingq">线路一</div>
<div class="paly_list_btn"><a href="/play/m-1-1.html">1-1080P</a></div>
<div class="ypxingq">线路二</div>
<div class="paly_list_btn"><a href="/play/m-2-1.html">1080P-2</a></div>
</body></html>`
	_, chapters, err = czParseDetail(twoLists, id, czDetailURL(id))
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].Title != "正片" ||
		len(chapters[0].PlaybackVariants) != 1 {
		t.Fatalf("two-list movie chapters = %+v, want one 正片 with variant", chapters)
	}
	// Label classification boundaries: episode labels and bare
	// numbers are never line labels.
	for label, wantLine := range map[string]bool{
		"1080P-1": true, "1-1080P": true, "HD中字2": true, "線路1": true,
		"正片": true, "藍光": true,
		"第1集": false, "EP1": false, "1": false, "上集": false, "1080P 第1集": false,
	} {
		if _, isLine := czQualityLineLabel(label); isLine != wantLine {
			t.Fatalf("czQualityLineLabel(%q) line=%v, want %v", label, isLine, wantLine)
		}
	}
	if got := czNormalizeEpisodeTitle("1080P 第3集"); got != "第3集" {
		t.Fatalf("quality prefix not stripped: %q", got)
	}
}

// A real multi-episode series must never collapse: episode labels
// stay, many uniquely numbered quality labels are episodes renamed
// 第N集, and a mixed list only folds a line label that duplicates
// an existing episode number.
func TestCZParseDetailSeriesNotMerged(t *testing.T) {
	id := "movie_bt/movie_bt_series/series.html"
	body := `<html><head><meta property="og:title" content="範例長劇"></head><body>
<h1>範例長劇</h1><p>年份：2026 类型：电视剧</p>
<div class="paly_list_btn">`
	for episode := 1; episode <= 12; episode++ {
		body += `<a href="/play/s-1-` + itoaForTest(episode) + `.html">1080P-` + itoaForTest(episode) + `</a>`
	}
	body += `</div></body></html>`
	drama, chapters, err := czParseDetail(body, id, czDetailURL(id))
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 12 || drama.TotalEpisode != 12 {
		t.Fatalf("series chapters = %d, want 12 (never collapsed)", len(chapters))
	}
	for index, chapter := range chapters {
		if want := "第" + itoaForTest(index+1) + "集"; chapter.Title != want {
			t.Fatalf("chapter %d title = %q, want %q", index, chapter.Title, want)
		}
	}
	// Mixed: 第1集/第2集 plus an alternate-line 1080P-1 folds into
	// episode 1 as a variant; 1080P-3 beyond the episodes keeps
	// its own chapter as 第3集.
	mixed := `<html><head><meta property="og:title" content="混合劇"></head><body>
<h1>混合劇</h1><p>年份：2026 类型：电视剧</p>
<div class="paly_list_btn">
<a href="/play/x-1-1.html">第1集</a>
<a href="/play/x-1-2.html">第2集</a>
<a href="/play/x-2-1.html">1080P-1</a>
<a href="/play/x-1-3.html">1080P-3</a>
</div></body></html>`
	_, chapters, err = czParseDetail(mixed, id, czDetailURL(id))
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 3 || chapters[0].Title != "第1集" ||
		len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] != "https://www.4kcz.com/play/x-2-1.html" ||
		chapters[2].Title != "第3集" {
		t.Fatalf("mixed chapters = %+v", chapters)
	}
}

func itoaForTest(value int) string {
	if value < 10 {
		return string(rune('0' + value))
	}
	return string(rune('0'+value/10)) + string(rune('0'+value%10))
}

// Regression (Chen, 2026-12-20): only the 電視劇 category 404s.
// Its address forms include the top-level alternates, and homepage
// discovery derives the aggregate parent from subcategory links
// when the 電視劇 nav anchor itself is a dropdown "#".
func TestCZTVCategoryAlternatePathsAndDiscovery(t *testing.T) {
	addresses, err := czCatalogAddressesFrom(czBaseURL, 1,
		"movie_bt/movie_bt_series/dianshiju", "")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(addresses, " ")
	for _, want := range []string{
		"https://www.4kcz.com/movie_bt/movie_bt_series/dianshiju",
		"https://www.4kcz.com/dianshiju",
		"https://www.4kcz.com/dianshiju.html",
		"https://www.4kcz.com/movie_bt/movie_bt_series",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("tv addresses = %v, missing %q", addresses, want)
		}
	}
	if alternates := czCategoryAlternatePaths("movie_bt/movie_bt_series/hj"); len(alternates) != 0 {
		t.Fatalf("non-tv alternates = %v, want none", alternates)
	}
	home := `<html><body><header><nav><ul>
	<li><a href="/zuixindianying">最新电影</a></li>
	<li><a href="#">电视剧</a><ul>
	<li><a href="/movie_bt/movie_bt_series/guochanju">国产剧</a></li>
	<li><a href="/movie_bt/movie_bt_series/mj">美剧</a></li>
	<li><a href="/movie_bt/movie_bt_series/hj">韩剧</a></li>
	<li><a href="/movie_bt/movie_bt_series/rj">日剧</a></li>
	</ul></li></ul></nav></header></body></html>`
	if got := czDiscoverCategoryPath(home, czBaseURL,
		"movie_bt/movie_bt_series/dianshiju"); got != "/movie_bt/movie_bt_series" {
		t.Fatalf("tv parent derivation = %q, want /movie_bt/movie_bt_series", got)
	}
	// End to end: rule slug and top-level forms 404, homepage nav
	// is a dropdown, the derived parent listing serves the cards.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Write([]byte(home))
		case "/movie_bt/movie_bt_series":
			w.Write([]byte(czGenericCardFixture))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/dianshiju", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 {
		t.Fatalf("tv catalog = %d items, %v; want cards via derived parent", len(items), err)
	}
}

// Poster completeness/speed (Chen, 2026-12-20: 分類海報出來但慢）:
// cards carry every poster candidate (primary + fallbacks) so one
// dead URL needs no serial detail repair, and an http poster is
// upgraded to https primary with the http form kept as fallback.
func TestCZCardCoverCandidatesAndHTTPSUpgrade(t *testing.T) {
	body := `<html><body>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/p1.html">
<img data-original="http://img.example.com/p1.jpg" data-src="https://img2.example.com/p1.jpg" alt="海報電影">
</a><span class="jidi">HD</span></div>
</body></html>`
	items := czParseCards(body, czBaseURL)
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	if cover, _ := items[0].Cover.(string); cover != "https://img.example.com/p1.jpg" {
		t.Fatalf("cover = %q, want https-upgraded primary", cover)
	}
	joined := strings.Join(items[0].CoverCandidates, " ")
	if !strings.Contains(joined, "http://img.example.com/p1.jpg") ||
		!strings.Contains(joined, "https://img2.example.com/p1.jpg") {
		t.Fatalf("cover candidates = %v, want http original + second host", items[0].CoverCandidates)
	}
}

// Discovered category paths persist across restarts so a deep
// category loads in one request instead of re-walking the matrix.
func TestCZDiscoveredPathsPersist(t *testing.T) {
	dir := t.TempDir()
	downloader := &Downloader{cfg: Config{dataDir: dir}}
	czRememberDiscoveredCategoryPath(czBaseURL,
		"movie_bt/movie_bt_series/dianshiju", czBaseURL, "/dianshiju")
	downloader.czPersistDiscoveredPaths()
	// Simulate a restart: clear the in-memory table, reload from disk.
	czDiscoveredCategoryPaths.Lock()
	czDiscoveredCategoryPaths.paths = map[string]string{}
	czDiscoveredCategoryPaths.loadedFor = ""
	czDiscoveredCategoryPaths.Unlock()
	restarted := &Downloader{cfg: Config{dataDir: dir}}
	restarted.czEnsureDiscoveredPathsLoaded()
	if got := czDiscoveredCategoryPath(czBaseURL,
		"movie_bt/movie_bt_series/dianshiju"); got != "https://www.4kcz.com/dianshiju" {
		t.Fatalf("persisted discovered path = %q", got)
	}
}

// A short series typed 電視劇 with quality-numbered labels keeps
// its episodes; only movies/untyped works merge line labels.
func TestCZParseDetailShortSeriesQualityLabelsKept(t *testing.T) {
	id := "movie_bt/movie_bt_series/short.html"
	body := `<html><head><meta property="og:title" content="短劇集"></head><body>
<h1>短劇集</h1><p>年份：2026 类型：电视剧</p>
<div class="paly_list_btn">
<a href="/play/sh-1-1.html">1080P-1</a>
<a href="/play/sh-1-2.html">1080P-2</a>
<a href="/play/sh-1-3.html">1080P-3</a>
<a href="/play/sh-1-4.html">1080P-4</a>
</div></body></html>`
	_, chapters, err := czParseDetail(body, id, czDetailURL(id))
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 4 || chapters[0].Title != "第1集" || chapters[3].Title != "第4集" {
		t.Fatalf("short series chapters = %+v, want 4 episodes", chapters)
	}
}

// Chen 2026-12-20: 電視劇 aggregate 404s while subcategories load;
// the chip must synthesize from 國產劇/美劇/韓劇/日劇 instead.
func TestCZSeriesAggregateFromSubcategories(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie_bt/movie_bt_series/guochanju", "/movie_bt/movie_bt_series/mj":
			w.Write([]byte(czGenericCardFixture))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/dianshiju", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 {
		t.Fatalf("aggregate = %d items, %v; want deduped subcategory cards", len(items), err)
	}
}

// Season chips (Chen, 2026-12-20: 季別沒顯示）: site titles glue
// update/quality/year suffixes onto the season marker, which the
// anchored 第N季 matcher then rejects. Card/detail titles must be
// cleaned of that chrome — but not of edition words （加更版）,
// which must stay rejected as variant editions.
func TestCZTitleSuffixCleanupBuildsSeasons(t *testing.T) {
	for title, want := range map[string]string{
		"现在就出发 第四季 更新至第10集": "现在就出发 第四季",
		"现在就出发 第二季【HD中字】":   "现在就出发 第二季",
		"现在就出发 第三季 2025":    "现在就出发 第三季",
		"现在就出发 第四季加更版":      "现在就出发 第四季加更版",
		"範例電影 HD中字":         "範例電影",
		"1917":              "1917",
		"斗破苍穹 年番":           "斗破苍穹 年番",
	} {
		if got := czCleanWorkTitle(title); got != want {
			t.Fatalf("czCleanWorkTitle(%q) = %q, want %q", title, got, want)
		}
	}
	body := `<html><body><main>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s1.html"><img data-original="https://img.example.com/s1.jpg" alt="现在就出发 全12集"></a><span class="jidi">全12集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s2.html"><img data-original="https://img.example.com/s2.jpg" alt="现在就出发 第二季【HD中字】"></a><span class="jidi">全12集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s3.html"><img data-original="https://img.example.com/s3.jpg" alt="现在就出发 第三季 2025"></a><span class="jidi">全12集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s4.html"><img data-original="https://img.example.com/s4.jpg" alt="现在就出发 第四季 更新至第10集"></a><span class="jidi">更新至第10集</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/s4x.html"><img data-original="https://img.example.com/s4x.jpg" alt="现在就出发 第四季加更版"></a><span class="jidi">更新至第3集</span></div>
</main></body></html>`
	rows := czParseCards(body, czBaseURL)
	current := nativeDrama{
		ID: "4kcz:movie_bt/movie_bt_series/s4.html", Source: sourceCZ,
		SourceID: "movie_bt/movie_bt_series/s4.html", Title: "現在就出發 第四季",
	}
	seasons, err := fetchGenericSeriesSeasonsWith(
		context.Background(), current,
		func(_ context.Context, page int, _ string) ([]Drama, bool, error) {
			if page > 1 {
				return nil, false, nil
			}
			return rows, false, nil
		},
		func(_ context.Context, _ Drama) (int, error) { return 12, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 4 {
		t.Fatalf("seasons = %d, want 4 from suffixed titles: %+v (rows %+v)",
			len(seasons), seasons, rows)
	}
	// Search attempts interleave the desktop layout before the
	// remaining same-host parameter variants, so an irrelevant
	// mobile listing cannot burn the whole budget before a
	// different layout is tried.
	search, err := czCatalogAddressesFrom(czBaseURL, 1, "", "現在就出發")
	if err != nil {
		t.Fatal(err)
	}
	attempts := czCatalogAttemptsFor(search, true)
	desktopAt := -1
	for index, attempt := range attempts {
		if attempt.userAgent == adultUserAgent {
			desktopAt = index
			break
		}
	}
	if desktopAt < 0 || desktopAt > 3 {
		t.Fatalf("search desktop attempt at %d, want within first 4: %+v",
			desktopAt, attempts)
	}
}

// First-screen posters + error banner (Chen, 2026-12-20): the
// last successful category page persists across restarts, so a
// cold start paints from cache instantly and a WAF refusal over
// that cache returns items with no error (no red banner).
func TestCZCatalogCachePersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	var blocked atomic.Bool
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if blocked.Load() {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("SafeLine WAF"))
			return
		}
		w.Write([]byte(czGenericCardFixture))
	}))
	defer server.Close()
	downloader := &Downloader{cfg: Config{dataDir: dir}}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/guochanju", "", server.URL, czTestJar(t))
	if err != nil || len(items) != 2 {
		t.Fatalf("first catalog = %d items, %v", len(items), err)
	}
	// Simulate a restart: drop the in-memory cache, reload from disk.
	czCatalogSuccessCache.Lock()
	czCatalogSuccessCache.entries = map[string]czCatalogCacheEntry{}
	czCatalogSuccessCache.loadedFor = ""
	czCatalogSuccessCache.Unlock()
	blocked.Store(true)
	before := requests.Load()
	restarted := &Downloader{cfg: Config{dataDir: dir}}
	cached, _, err := restarted.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/guochanju", "", server.URL, czTestJar(t))
	if err != nil || len(cached) != 2 {
		t.Fatalf("restart cached catalog = %d items, %v; want cache with no error",
			len(cached), err)
	}
	if got := requests.Load() - before; got != 0 {
		t.Fatalf("fresh persisted cache made %d requests, want 0 (instant first screen)", got)
	}
	if cover, _ := cached[0].Cover.(string); cover == "" {
		t.Fatalf("persisted cache lost poster URLs: %+v", cached[0])
	}
	// A stale (2h) entry still returns instantly with no error
	// while the background refresh fails against the WAF.
	key := server.URL + "|1|movie_bt/movie_bt_series/guochanju"
	czCatalogSuccessCache.Lock()
	entry := czCatalogSuccessCache.entries[key]
	entry.at = time.Now().Add(-2 * time.Hour)
	czCatalogSuccessCache.entries[key] = entry
	czCatalogSuccessCache.Unlock()
	stale, _, err := restarted.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/guochanju", "", server.URL, czTestJar(t))
	if err != nil || len(stale) != 2 {
		t.Fatalf("stale SWR catalog = %d items, %v; want instant cache, no banner error",
			len(stale), err)
	}
	// Let the background refresh finish so it cannot hold the
	// catalog mutex into later tests.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		czCatalogSuccessCache.Lock()
		refreshing := czCatalogSuccessCache.refreshing[key]
		czCatalogSuccessCache.Unlock()
		if !refreshing {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Posterless-layout chase must jump straight to a different
// layout instead of re-fetching every address form on the same
// host with the same agent (first-screen poster speed).
func TestCZPosterlessChaseSkipsSameLayout(t *testing.T) {
	textOnly := `<html><body>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/t1.html"><span class="title">文字卡電影一</span></a><span class="jidi">HD</span></div>
<div class="vod-card"><a href="/movie_bt/movie_bt_series/t2.html"><span class="title">文字卡電影二</span></a><span class="jidi">HD</span></div>
</body></html>`
	var mu sync.Mutex
	var agents []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		agents = append(agents, r.Header.Get("User-Agent"))
		mu.Unlock()
		if r.Header.Get("User-Agent") == adultUserAgent {
			w.Write([]byte(czGenericCardFixture))
			return
		}
		w.Write([]byte(textOnly))
	}))
	defer server.Close()
	downloader := &Downloader{}
	items, _, err := downloader.fetchCZCatalogFrom(
		context.Background(), 1, "movie_bt/movie_bt_series/rj", "", server.URL, czTestJar(t))
	if err != nil || len(items) == 0 || czCoverCount(items) == 0 {
		t.Fatalf("posterless chase = %+v, %v; want poster layout", items, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(agents) != 2 || agents[0] != czUserAgent || agents[1] != adultUserAgent {
		t.Fatalf("posterless chase agents = %v, want [mobile desktop] with no same-layout repeats", agents)
	}
}

package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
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
	if len(categories) != 12 {
		t.Fatalf("czCategories() = %d entries, want 12", len(categories))
	}
	if categories[0].ID != "zuixindianying" || categories[0].Name != "最新電影" {
		t.Fatalf("first category = %+v", categories[0])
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
		first.Remark != "HD中字" || first.ChannelName != "廠長資源" || first.CategoryName != "廠長資源" {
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
	if got := requests.Load(); got > 3 {
		t.Fatalf("loop made %d requests, want at most 3", got)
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
		czAltHostAddress("https://4kcz.com/zuixindianying") != "https://www.4kcz.com/zuixindianying" ||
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

package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 以下 fixture 依第三方實作/索引記載的 Jable 頁面形狀手工組裝，
// 未經實站驗證（本環境出口被 Cloudflare 擋），只驗證解析與容錯邏輯。

const jableCatalogFixture = `<!doctype html><html><head><title>最新影片 - Jable.TV</title></head><body>
<div class="video-list">
  <div class="video-img-box">
    <a href="/videos/HND-765/"><img src="/static/placeholder.jpg" data-src="https://assets-cdn.jable.tv/contents/videos_screenshots/1000/1234/320x180/1.jpg" alt="HND-765 範例標題"></a>
    <div class="detail">
      <h6 class="title"><a href="/videos/HND-765/">HND-765 範例標題 中文字幕</a></h6>
      <p class="sub-title">2:05:31 123K 次觀看</p>
    </div>
  </div>
  <div class="video-img-box">
    <a href="https://jable.tv/videos/abc-123/" title="ABC-123 第二支"><img data-src="//assets-cdn.jable.tv/cover/abc-123.jpg" alt=""></a>
    <p class="sub-title">45:10</p>
  </div>
  <div class="video-img-box">
    <a href="https://evil.example/videos/HND-765/"><img src="https://evil.example/x.jpg" alt="外站不應收錄"></a>
  </div>
  <a href="/categories/chinese-subtitle/">中文字幕分類不應收錄</a>
  <a href="/tags/roleplay/">標籤不應收錄</a>
</div>
<nav class="pagination"><a href="/latest-updates/2/">2</a><a href="/latest-updates/9/">9</a></nav>
</body></html>`

const jableDetailFixture = `<!doctype html><html><head>
<title>HND-765 範例標題 - Jable.TV</title>
<meta property="og:title" content="HND-765 範例標題 中文字幕 - Jable.TV">
<meta property="og:image" content="https://assets-cdn.jable.tv/contents/videos_screenshots/1000/1234/preview.jpg">
<meta name="description" content="這是範例簡介。">
</head><body>
<h1>HND-765 範例標題</h1>
<div class="tags">
  <a href="/tags/chinese-subtitle/">中文字幕</a>
  <a href="/tags/roleplay/">角色劇情</a>
  <a href="/tags/roleplay/">角色劇情</a>
  <a href="https://evil.example/tags/fake/">外站標籤</a>
</div>
<script>var hlsUrl = 'https://cdn.example.net/hls/HND-765/master.m3u8?token=fixture';</script>
</body></html>`

func jableTestDownloader(client *http.Client) *Downloader {
	cfg := defaultConfig()
	cfg.Retries = 1
	return &Downloader{
		client: client, cfg: cfg,
		limiter: newRequestLimiter(4, 0), providerHosts: map[string]string{},
	}
}

func TestJableCategoriesAndIDValidation(t *testing.T) {
	categories := jableCategories()
	want := []nativeCategory{
		{ID: "latest", Name: "最新"},
		{ID: "hot", Name: "熱門"},
		{ID: "chinese-subtitle", Name: "中文字幕"},
		{ID: "uncensored", Name: "無碼"},
	}
	if len(categories) != len(want) {
		t.Fatalf("jableCategories = %#v", categories)
	}
	for index, entry := range want {
		if categories[index] != entry {
			t.Fatalf("jableCategories[%d] = %#v, want %#v", index, categories[index], entry)
		}
		if !validJableCategory(entry.ID) {
			t.Fatalf("validJableCategory(%q) = false", entry.ID)
		}
	}
	if !validJableCategory("") || validJableCategory("roleplay") || validJableCategory("../hot") {
		t.Fatal("Jable 分類驗證不正確")
	}
	for _, id := range []string{"HND-765", "hnd-765", "ABC123", "a_b.c-d"} {
		if !validJableID(id) {
			t.Fatalf("validJableID(%q) = false", id)
		}
	}
	for _, id := range []string{"", "../HND-765", "HND/765", "-HND-765", ".HND", "HND 765", "番號", strings.Repeat("a", 129)} {
		if validJableID(id) {
			t.Fatalf("validJableID(%q) = true, want false", id)
		}
	}
	if got := jableDetailURL("HND-765"); got != "https://jable.tv/videos/HND-765/" {
		t.Fatalf("jableDetailURL = %q", got)
	}
	if got := jableDetailURL("../evil"); got != "" {
		t.Fatalf("jableDetailURL(invalid) = %q, want empty", got)
	}
}

func TestJableCatalogURLs(t *testing.T) {
	cases := []struct {
		page     int
		category string
		query    string
		want     []string
	}{
		{1, "latest", "", []string{"https://jable.tv/latest-updates/1/"}},
		{3, "", "", []string{"https://jable.tv/latest-updates/3/"}},
		{2, "hot", "", []string{"https://jable.tv/hot/2/"}},
		{1, "chinese-subtitle", "", []string{
			"https://jable.tv/categories/chinese-subtitle/?sort_by=post_date",
			"https://jable.tv/categories/chinese-subtitle/1/?sort_by=post_date",
		}},
		{2, "chinese-subtitle", "", []string{
			"https://jable.tv/categories/chinese-subtitle/?sort_by=post_date&from=2",
			"https://jable.tv/categories/chinese-subtitle/2/?sort_by=post_date",
		}},
		{4, "uncensored", "", []string{
			"https://jable.tv/categories/uncensored/?sort_by=post_date&from=4",
			"https://jable.tv/categories/uncensored/4/?sort_by=post_date",
		}},
		{1, "latest", "HND 765", []string{
			"https://jable.tv/search/?q=HND+765",
			"https://jable.tv/search/HND%20765/",
		}},
		{2, "latest", "HND-765", []string{
			"https://jable.tv/search/2/?q=HND-765",
			"https://jable.tv/search/HND-765/2/",
		}},
	}
	for _, tc := range cases {
		got := jableCatalogURLs(jableBaseURL, tc.page, tc.category, tc.query)
		if len(got) != len(tc.want) {
			t.Fatalf("jableCatalogURLs(%d,%q,%q) = %v, want %v", tc.page, tc.category, tc.query, got, tc.want)
		}
		for index := range tc.want {
			if got[index] != tc.want[index] {
				t.Fatalf("jableCatalogURLs(%d,%q,%q)[%d] = %q, want %q",
					tc.page, tc.category, tc.query, index, got[index], tc.want[index])
			}
		}
	}
}

func TestJableParseCards(t *testing.T) {
	items := parseJableCards(jableCatalogFixture, jableBaseURL)
	if len(items) != 2 {
		t.Fatalf("parseJableCards = %d 筆：%#v, want 2（海報/標題錨點合併、外站與分類連結排除）", len(items), items)
	}
	first := items[0]
	if first.ID != "jable:HND-765" || first.Source != sourceJable || first.SourceID != "HND-765" {
		t.Fatalf("第一筆識別碼錯誤：%#v", first)
	}
	if first.Title != "HND-765 範例標題 中文字幕" || first.Name != first.Title {
		t.Fatalf("第一筆標題錯誤：%q", first.Title)
	}
	if first.Cover != "https://assets-cdn.jable.tv/contents/videos_screenshots/1000/1234/320x180/1.jpg" ||
		first.CoverURL != first.Cover {
		t.Fatalf("第一筆海報應取 data-src 而非 placeholder：%v", first.Cover)
	}
	if first.Remark != "2:05:31" {
		t.Fatalf("第一筆時長 remark = %q, want 2:05:31", first.Remark)
	}
	if first.ChannelName != "Jable" || first.CategoryName != "Jable" ||
		first.TotalEpisode != 1 || first.EpisodeCount != 1 {
		t.Fatalf("第一筆頻道/集數錯誤：%#v", first)
	}
	second := items[1]
	if second.SourceID != "abc-123" || second.Title != "ABC-123 第二支" || second.Remark != "45:10" {
		t.Fatalf("第二筆錯誤：%#v", second)
	}
	if second.Cover != "https://assets-cdn.jable.tv/cover/abc-123.jpg" {
		t.Fatalf("第二筆海報應解析 protocol-relative data-src：%v", second.Cover)
	}
	if !jableHasMorePages(jableCatalogFixture, 1) || jableHasMorePages(jableCatalogFixture, 9) {
		t.Fatal("jableHasMorePages 路徑頁碼判斷錯誤")
	}
	if !jableHasMorePages(`<a href="/categories/chinese-subtitle/?sort_by=post_date&from=5">5</a>`, 2) {
		t.Fatal("jableHasMorePages from= 判斷錯誤")
	}
}

func TestJableParseDetail(t *testing.T) {
	drama, chapters, err := parseJableDetail(jableDetailFixture, jableBaseURL, "HND-765")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "HND-765 範例標題 中文字幕" {
		t.Fatalf("詳情標題應取 og:title 並去掉站名後綴：%q", drama.Title)
	}
	if drama.Cover != "https://assets-cdn.jable.tv/contents/videos_screenshots/1000/1234/preview.jpg" {
		t.Fatalf("詳情海報應取 og:image：%v", drama.Cover)
	}
	if drama.Desc != "這是範例簡介。" || drama.Intro != drama.Desc {
		t.Fatalf("詳情簡介錯誤：%q", drama.Desc)
	}
	if len(drama.Tags) != 2 || drama.Tags[0] != "中文字幕" || drama.Tags[1] != "角色劇情" {
		t.Fatalf("詳情標籤錯誤（應去重且排除外站）：%v", drama.Tags)
	}
	if drama.ChannelName != "Jable" || drama.CategoryName != "Jable" ||
		drama.TotalEpisode != 1 || drama.EpisodeCount != 1 {
		t.Fatalf("詳情頻道/集數錯誤：%#v", drama)
	}
	if len(chapters) != 1 {
		t.Fatalf("chapters = %d, want 單一正片", len(chapters))
	}
	chapter := chapters[0]
	pageURL := "https://jable.tv/videos/HND-765/"
	if chapter.Source != sourceJable || chapter.Title != "正片" ||
		chapter.PageURL != pageURL || chapter.Referer != pageURL ||
		chapter.VideoURL != "adult-page://"+pageURL ||
		string(chapter.CurrentEpisode) != "1" ||
		chapter.ID != providerChapterID(sourceJable, "HND-765", pageURL) {
		t.Fatalf("正片 chapter 錯誤：%#v", chapter)
	}
	if _, _, err := parseJableDetail(`<html><head><title>Just a moment...</title></head>
		<body>Checking your browser before accessing jable.tv. Cloudflare Ray ID: fixture</body></html>`,
		jableBaseURL, "HND-765"); !errors.Is(err, errJableBlocked) {
		t.Fatalf("challenge 詳情頁應回被擋錯誤，got %v", err)
	}
}

func TestJableBlockedDetection(t *testing.T) {
	for _, body := range []string{
		"",
		"   \n",
		`<title>Just a moment...</title><script>window._cf_chl_opt={}</script>`,
		`Attention Required! | Cloudflare — Sorry, you have been blocked`,
		`Enable JavaScript and cookies to continue`,
	} {
		if !jableBodyBlocked(body) {
			t.Fatalf("jableBodyBlocked(%q) = false, want true", body)
		}
	}
	if jableBodyBlocked(jableCatalogFixture) {
		t.Fatal("正常目錄 fixture 不應被判為被擋")
	}
	for _, err := range []error{
		errors.New("jable.tv HTTP 403"),
		errors.New("jable.tv HTTP 403：片源要求瀏覽器驗證，目前的要求無法通過"),
		errors.New(`Get "https://jable.tv/latest-updates/1/": EOF`),
		errors.New("read: connection reset by peer"),
	} {
		if !jableErrorBlocked(err) {
			t.Fatalf("jableErrorBlocked(%v) = false, want true", err)
		}
	}
	if jableErrorBlocked(errors.New("jable.tv HTTP 404")) || jableErrorBlocked(nil) {
		t.Fatal("404/nil 不應被判為被擋")
	}
	if !strings.Contains(errJableBlocked.Error(), "設定 → Jable 人工驗證") {
		t.Fatalf("友善錯誤訊息錯誤：%v", errJableBlocked)
	}
}

func TestJableMediaCandidates(t *testing.T) {
	body := `<script>
		var hlsUrl = 'https://cdn-a.example.net/hls/master.m3u8?token=1';
		var backup = "https://cdn-b.example.net/hls/master.m3u8";
		var again = 'https://cdn-a.example.net/hls/master.m3u8?token=1';
	</script>
	<video><source src="/hls/relative.m3u8"></video>`
	got := jableMediaCandidates(body, "https://jable.tv/videos/HND-765/")
	want := []string{
		"https://cdn-a.example.net/hls/master.m3u8?token=1",
		"https://jable.tv/hls/relative.m3u8",
		"https://cdn-b.example.net/hls/master.m3u8",
	}
	if len(got) != len(want) {
		t.Fatalf("jableMediaCandidates = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("jableMediaCandidates[%d] = %q, want %q（hlsUrl 優先、去重）", index, got[index], want[index])
		}
	}
	// 正式站（https 詳情頁）不接受 http 播放網址。
	if got := jableMediaCandidates(`var hlsUrl='http://cdn.example.net/x.m3u8';`,
		"https://jable.tv/videos/HND-765/"); len(got) != 0 {
		t.Fatalf("http 候選不應被接受：%v", got)
	}
}

func TestJableCatalogSearchFallbackAndBlocked(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		if r.Header.Get("User-Agent") != adultUserAgent {
			t.Errorf("User-Agent = %q, want adultUserAgent", r.Header.Get("User-Agent"))
		}
		switch {
		case r.URL.Path == "/search/" && r.URL.Query().Get("q") == "HND-765":
			http.NotFound(w, r) // 第一種搜尋路徑形狀不符
		case r.URL.Path == "/search/HND-765/":
			_, _ = w.Write([]byte(jableCatalogFixture))
		case r.URL.Path == "/hot/1/":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<title>Just a moment...</title>Cloudflare`))
		case r.URL.Path == "/latest-updates/1/":
			// 空回應（本出口實測形狀）
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	d := jableTestDownloader(server.Client())

	items, hasMore, err := d.fetchJableCatalogFrom(context.Background(), server.URL, 1, "latest", "HND-765")
	if err != nil || len(items) != 2 || !hasMore {
		t.Fatalf("搜尋容錯結果 items=%d hasMore=%v err=%v", len(items), hasMore, err)
	}
	if len(paths) != 2 || paths[1] != "/search/HND-765/" {
		t.Fatalf("搜尋應依序嘗試兩種路徑，實際 %v", paths)
	}
	if _, _, err := d.fetchJableCatalogFrom(context.Background(), server.URL, 1, "hot", ""); !errors.Is(err, errJableBlocked) {
		t.Fatalf("403 challenge 應回友善被擋錯誤，got %v", err)
	}
	if _, _, err := d.fetchJableCatalogFrom(context.Background(), server.URL, 1, "latest", ""); !errors.Is(err, errJableBlocked) {
		t.Fatalf("空回應應回友善被擋錯誤，got %v", err)
	}
	if _, _, err := d.fetchJableCatalogFrom(context.Background(), server.URL, 1, "nope", ""); err == nil ||
		!strings.Contains(err.Error(), "分類無效") {
		t.Fatalf("無效分類應報錯，got %v", err)
	}
}

func TestJableDetailAndResolveMediaFallback(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/videos/HND-765/":
			// 第一條 hlsUrl 線路已死，第二條可用，驗證 Variants fallback。
			_, _ = fmt.Fprintf(w, `<html><head>
				<meta property="og:title" content="HND-765 範例標題 - Jable.TV">
				<meta property="og:image" content="%s/cover.jpg">
				</head><body><h1>HND-765 範例標題</h1>
				<script>var hlsUrl = '%s/dead/master.m3u8';
				var backup = '%s/live/master.m3u8';</script>
				</body></html>`, server.URL, server.URL, server.URL)
		case "/live/master.m3u8":
			if r.Header.Get("Referer") != server.URL+"/videos/HND-765/" {
				t.Errorf("播放清單 Referer = %q, want 詳情頁", r.Header.Get("Referer"))
			}
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:6.0,\nseg1.ts\n#EXT-X-ENDLIST\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	d := jableTestDownloader(server.Client())

	drama, chapters, err := d.fetchJableDetailFrom(context.Background(), server.URL, "HND-765")
	if err != nil || drama.SourceID != "HND-765" || len(chapters) != 1 {
		t.Fatalf("fetchJableDetailFrom drama=%#v chapters=%d err=%v", drama, len(chapters), err)
	}
	task := Task{DramaID: drama.ID, Chapter: chapters[0]}
	media, err := d.resolveJableMediaFrom(context.Background(), server.URL, task)
	if err != nil {
		t.Fatal(err)
	}
	if media.URL != server.URL+"/live/master.m3u8" {
		t.Fatalf("resolve 應 fallback 到可用線路，got %q", media.URL)
	}
	if media.Referer != server.URL+"/videos/HND-765/" || !strings.HasPrefix(media.Playlist, "#EXTM3U") {
		t.Fatalf("media Referer/Playlist 錯誤：referer=%q playlist=%q", media.Referer, media.Playlist)
	}
	if media.credentials == nil || media.credentials.referer != media.Referer ||
		media.credentials.userAgent != adultUserAgent {
		t.Fatalf("media credentials 錯誤：%#v", media.credentials)
	}
	// 外站 PageURL 永遠不抓；無 DramaID 可退回時直接報錯。
	foreign := Task{Chapter: Chapter{PageURL: "https://evil.example/videos/HND-765/"}}
	if _, err := d.resolveJableMediaFrom(context.Background(), server.URL, foreign); err == nil ||
		!strings.Contains(err.Error(), "播放頁網址無效") {
		t.Fatalf("外站播放頁應被拒絕，got %v", err)
	}
}

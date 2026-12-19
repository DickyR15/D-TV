package core

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestDDYSCategoriesAndIDValidation(t *testing.T) {
	categories := ddysCategories()
	wantIDs := []string{"latest", "hot", "movie", "tv", "variety", "anime"}
	if len(categories) != len(wantIDs) {
		t.Fatalf("categories = %+v", categories)
	}
	for index, want := range wantIDs {
		if categories[index].ID != want {
			t.Fatalf("category[%d] = %+v, want id %q", index, categories[index], want)
		}
		if strings.Contains(categories[index].Name, "動畫") {
			t.Fatalf("category name must use 動漫, got %q", categories[index].Name)
		}
	}
	if categories[5].Name != "動漫" || categories[3].Name != "電視劇" {
		t.Fatalf("category names = %+v", categories)
	}
	for _, valid := range []string{"", "latest", "hot", "movie", "tv", "variety", "anime"} {
		if !validDDYSCategory(valid) {
			t.Fatalf("validDDYSCategory(%q) = false", valid)
		}
	}
	for _, invalid := range []string{"bogus", "電影", "LATEST", " latest"} {
		if validDDYSCategory(invalid) {
			t.Fatalf("validDDYSCategory(%q) = true", invalid)
		}
	}
	for _, valid := range []string{"test-drama", "abc123", "987", "a.b_c-d"} {
		if !validDDYSID(valid) {
			t.Fatalf("validDDYSID(%q) = false", valid)
		}
	}
	for _, invalid := range []string{"", "../etc", "a/b", "a:b", "a b", "-abc", ".abc",
		"a..b", "hot", "latest", "search", "movies", strings.Repeat("a", 200)} {
		if validDDYSID(invalid) {
			t.Fatalf("validDDYSID(%q) = true", invalid)
		}
	}
	if got := ddysDetailURL("test-drama"); got != "https://ddys.io/movie/test-drama" {
		t.Fatalf("ddysDetailURL = %q", got)
	}
	if got := ddysDetailURL("../etc"); got != "" {
		t.Fatalf("ddysDetailURL(invalid) = %q", got)
	}
	if got := ddysPosterURL("test-drama"); got != "https://img.ddys.io/movies/test-drama.webp" {
		t.Fatalf("ddysPosterURL = %q", got)
	}
	// Presumed API / HTML URL shapes (unverified against the live site).
	if got := ddysAPICatalogURL(ddysBaseURL, 2, "tv", ""); !strings.HasPrefix(got, "https://ddys.io/api/v1/movies?") ||
		!strings.Contains(got, "type=tv") || !strings.Contains(got, "page=2") {
		t.Fatalf("api catalog url = %q", got)
	}
	if got := ddysAPICatalogURL(ddysBaseURL, 1, "", "測試"); !strings.Contains(got, "/api/v1/search?") ||
		!strings.Contains(got, "q=") {
		t.Fatalf("api search url = %q", got)
	}
	if got := ddysHTMLCatalogURL(ddysMirrorBaseURLs[0], 1, "latest", ""); got != "https://dduanys.lol/" {
		t.Fatalf("html catalog url = %q", got)
	}
}

func TestDDYSAPICatalogParsing(t *testing.T) {
	body := `{"code":0,"data":{"list":[
		{"slug":"test-drama","title":"測試劇","poster":"https://img.ddys.io/movies/test-drama.webp",
		 "score":8.5,"year":2024,"type":"tv","genres":["劇情","懸疑"],"region":"中國大陸",
		 "episode_count":12,"douban_id":"12345678","imdb_id":"tt1234567","source_count":3},
		{"id":987,"name":"測試動漫","type":"anime","rating":"9.1","release_year":"2023",
		 "url":"/movie/test-anime"},
		{"slug":"test-drama","title":"測試劇重複"}
	],"total_pages":3}}`
	items, more := parseDDYSAPICatalog(body, ddysBaseURL, 1)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if !more {
		t.Fatal("hasMore = false, want true from total_pages")
	}
	if _, more := parseDDYSAPICatalog(body, ddysBaseURL, 3); more {
		t.Fatal("hasMore on last page = true")
	}
	first := items[0]
	if first.ID != "ddys:test-drama" || first.Source != sourceDDYS || first.SourceID != "test-drama" {
		t.Fatalf("identity = %+v", first)
	}
	if first.Title != "測試劇" || first.Name != "測試劇" || first.Score != "8.5" ||
		first.OnlineDate != "2024" || first.TypeName != "電視劇" ||
		first.ChannelName != "低端影視" || first.CategoryName != "低端影視" {
		t.Fatalf("first = %+v", first)
	}
	if first.DoubanID != "12345678" || first.IMDbID != "tt1234567" {
		t.Fatalf("external ids = %+v", first)
	}
	if cover, _ := first.Cover.(string); cover != "https://img.ddys.io/movies/test-drama.webp" {
		t.Fatalf("cover = %v", first.Cover)
	}
	if count, _ := first.TotalEpisode.(int); count != 12 {
		t.Fatalf("totalEpisode = %v", first.TotalEpisode)
	}
	second := items[1]
	if second.SourceID != "test-anime" || second.TypeName != "動漫" || second.Score != "9.1" {
		t.Fatalf("second = %+v", second)
	}
	// Missing poster falls back to the observed img.ddys.io pattern.
	if cover, _ := second.Cover.(string); cover != "https://img.ddys.io/movies/test-anime.webp" {
		t.Fatalf("second cover = %v", second.Cover)
	}
	if items, _ := parseDDYSAPICatalog(`{"error":"api key required"}`, ddysBaseURL, 1); len(items) != 0 {
		t.Fatalf("error envelope items = %+v", items)
	}
	if items, _ := parseDDYSAPICatalog(`<html>not json</html>`, ddysBaseURL, 1); len(items) != 0 {
		t.Fatalf("html body items = %+v", items)
	}
}

func TestDDYSAPIDetailParsing(t *testing.T) {
	body := `{"data":{"slug":"test-drama","title":"測試劇","description":"這是簡介文字。",
		"aka":["測試別名"],"directors":["張導演"],"actors":["演員甲","演員乙"],
		"douban_id":12345678,"imdb":"tt1234567","year":2024,"type":"剧集",
		"poster":"https://img.ddys.io/movies/test-drama.webp",
		"sources":[{"name":"ddys.io","episodes":[
			{"name":"第1集","url":"https://cdn.example.com/a/1.m3u8"}]}]}}`
	drama, ok := parseDDYSAPIDetail(body, ddysBaseURL, "test-drama")
	if !ok {
		t.Fatal("detail not parsed")
	}
	if drama.Title != "測試劇" || drama.TypeName != "電視劇" ||
		drama.DoubanID != "12345678" || drama.IMDbID != "tt1234567" {
		t.Fatalf("drama = %+v", drama)
	}
	for _, want := range []string{"又名：測試別名", "導演：張導演", "主演：演員甲", "這是簡介文字"} {
		if !strings.Contains(drama.Desc, want) {
			t.Fatalf("desc missing %q: %q", want, drama.Desc)
		}
	}
	chapters := ddysChaptersFromJSON(body, ddysBaseURL, "test-drama", ddysDetailURL("test-drama"))
	if len(chapters) != 1 || chapters[0].VideoURL != "https://cdn.example.com/a/1.m3u8" ||
		chapters[0].PlayLine != "ddys.io" || chapters[0].Source != sourceDDYS {
		t.Fatalf("chapters = %+v", chapters)
	}
}

func TestDDYSHTMLCardParsing(t *testing.T) {
	body := `<html><body>
	<div class="grid">
		<div class="card">
			<a href="/movie/test-drama" title="測試劇">
				<img data-src="https://img.ddys.io/movies/test-drama.webp" alt="測試劇">
			</a>
			<div>2024 · 電視劇 · 8.5 · 3條線路</div>
		</div>
		<div class="card">
			<a href="/movie/test-movie"><img src="/poster.jpg" alt="測試電影"></a>
			<span>2023 電影 7.9分</span>
		</div>
		<a href="/movie/test-drama">測試劇</a>
		<a href="/category/movie">電影分類</a>
		<a href="https://example.com/movie/external">外部連結</a>
	</div>
	</body></html>`
	items := parseDDYSCards(body, ddysBaseURL)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	first := items[0]
	if first.SourceID != "test-drama" || first.Title != "測試劇" ||
		first.Score != "8.5" || first.OnlineDate != "2024" || first.TypeName != "電視劇" {
		t.Fatalf("first = %+v", first)
	}
	if !strings.Contains(first.Remark, "3 條線路") {
		t.Fatalf("remark = %q", first.Remark)
	}
	second := items[1]
	if second.SourceID != "test-movie" || second.Title != "測試電影" ||
		second.Score != "7.9" || second.TypeName != "電影" {
		t.Fatalf("second = %+v", second)
	}
	if cover, _ := second.Cover.(string); cover != "https://ddys.io/poster.jpg" {
		t.Fatalf("second cover = %v", second.Cover)
	}
	if len(second.CoverCandidates) != 1 ||
		second.CoverCandidates[0] != "https://img.ddys.io/movies/test-movie.webp" {
		t.Fatalf("cover candidates = %v", second.CoverCandidates)
	}
}

func TestDDYSDetailHTMLParsing(t *testing.T) {
	body := `<html><head>
	<meta property="og:title" content="測試劇 - 低端影視">
	<meta property="og:image" content="https://img.ddys.io/movies/test-drama.webp">
	<meta name="description" content="meta 簡介">
	</head><body>
	<h1>測試劇</h1>
	<div>又名：Test Drama / 測試別名</div>
	<div>2024 · 中國大陸 · 電視劇</div>
	<div>豆瓣評分：8.5 豆瓣ID：12345678 IMDb：tt1234567</div>
	<div>導演：張導演</div>
	<div>主演：演員甲 / 演員乙</div>
	<div>題材：劇情 / 懸疑</div>
	<section><h2>劇情介紹</h2>
	<p>這是一段足夠長的劇情介紹文字，用來驗證詳情頁解析可以正確擷取簡介內容，並且不會把後面的播放區塊混進來。</p></section>
	<section><h2>在线播放</h2><p>播放源 ddys.io</p>
	<a href="/play/test-drama-1">第1集</a>
	<a href="/play/test-drama-2">第2集</a>
	<a href="https://cdn.example.com/test/1.m3u8">第1集</a>
	</section>
	<section><h2>網盤資源</h2><a href="https://pan.example.com/s/abc">網盤下載</a></section>
	<a href="/movie/other-drama">其他推薦</a>
	</body></html>`
	drama, chapters, ok := parseDDYSDetailHTML(body, ddysBaseURL, "test-drama")
	if !ok {
		t.Fatal("detail not parsed")
	}
	if drama.Title != "測試劇" || drama.Score != "8.5" || drama.OnlineDate != "2024" ||
		drama.TypeName != "電視劇" || drama.DoubanID != "12345678" || drama.IMDbID != "tt1234567" {
		t.Fatalf("drama = %+v", drama)
	}
	for _, want := range []string{"又名：Test Drama", "導演：張導演", "主演：演員甲", "足夠長的劇情介紹"} {
		if !strings.Contains(drama.Desc, want) {
			t.Fatalf("desc missing %q: %q", want, drama.Desc)
		}
	}
	if strings.Contains(drama.Desc, "在线播放") {
		t.Fatalf("desc leaked play section: %q", drama.Desc)
	}
	foundRegion := false
	for _, tag := range drama.Tags {
		if tag == "中國大陸" {
			foundRegion = true
		}
	}
	if !foundRegion {
		t.Fatalf("tags = %v", drama.Tags)
	}
	if len(chapters) != 2 {
		t.Fatalf("chapters = %+v", chapters)
	}
	// Episode 1 prefers the direct HLS URL; the play page is a variant.
	if chapters[0].Title != "第1集" ||
		chapters[0].VideoURL != "https://cdn.example.com/test/1.m3u8" ||
		len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] != "page:https://ddys.io/play/test-drama-1" {
		t.Fatalf("chapter 1 = %+v", chapters[0])
	}
	if chapters[1].Title != "第2集" ||
		chapters[1].VideoURL != "adult-page://https://ddys.io/play/test-drama-2" ||
		chapters[1].PageURL != "https://ddys.io/play/test-drama-2" ||
		chapters[1].Referer != "https://ddys.io/movie/test-drama" ||
		chapters[1].Source != sourceDDYS {
		t.Fatalf("chapter 2 = %+v", chapters[1])
	}
	if chapters[0].EpisodeString(0) != "1" || chapters[1].EpisodeString(0) != "2" {
		t.Fatalf("episode numbers = %+v", chapters)
	}
}

func TestDDYSSourcesJSONChapters(t *testing.T) {
	body := `{"data":[
		{"name":"ddys.io","episodes":[
			{"name":"第1集","url":"https://cdn.example.com/a/1.m3u8"},
			{"name":"第2集","play_url":"/play/test-drama-2"},
			{"name":"網盤","url":"https://pan.example.com/s/xyz"}
		]},
		{"name":"備用線路","episodes":[
			{"name":"第1集","url":"https://cdn2.example.com/a/1.mp4"}
		]},
		{"name":"第3集","url":"https://cdn.example.com/a/3.m3u8"}
	]}`
	chapters := ddysChaptersFromJSON(body, ddysBaseURL, "test-drama", ddysDetailURL("test-drama"))
	if len(chapters) != 3 {
		t.Fatalf("chapters = %+v", chapters)
	}
	if chapters[0].VideoURL != "https://cdn.example.com/a/1.m3u8" ||
		chapters[0].PlayLine != "ddys.io" ||
		len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] != "https://cdn2.example.com/a/1.mp4" {
		t.Fatalf("chapter 1 = %+v", chapters[0])
	}
	if chapters[1].VideoURL != "adult-page://https://ddys.io/play/test-drama-2" {
		t.Fatalf("chapter 2 = %+v", chapters[1])
	}
	if chapters[2].Title != "第3集" || chapters[2].EpisodeString(0) != "3" {
		t.Fatalf("chapter 3 = %+v", chapters[2])
	}
	// Map form {"第N集": url} sorts by episode number.
	mapBody := `{"第2集":"https://cdn.example.com/a/2.m3u8","第1集":"https://cdn.example.com/a/1.m3u8"}`
	chapters = ddysChaptersFromJSON(mapBody, ddysBaseURL, "test-drama", ddysDetailURL("test-drama"))
	if len(chapters) != 2 || chapters[0].EpisodeString(0) != "1" || chapters[1].EpisodeString(0) != "2" {
		t.Fatalf("map chapters = %+v", chapters)
	}
	// Variety parts sharing one 期 number stay distinct chapters.
	variety := `{"data":[{"name":"ddys.io","episodes":[
		{"name":"第1期上","url":"https://cdn.example.com/v/1a.m3u8"},
		{"name":"第1期下","url":"https://cdn.example.com/v/1b.m3u8"},
		{"name":"第1期加更","url":"https://cdn.example.com/v/1c.m3u8"}]}]}`
	chapters = ddysChaptersFromJSON(variety, ddysBaseURL, "test-show", ddysDetailURL("test-show"))
	if len(chapters) != 3 {
		t.Fatalf("variety chapters = %+v", chapters)
	}
}

func TestDDYSBlockedDetection(t *testing.T) {
	blocked := []error{
		fmt.Errorf("ddys.io HTTP 403：Cloudflare 拒絕了目前的要求"),
		fmt.Errorf("ddys.io HTTP 403，請在 30 秒後重試"),
		errors.New("片源要求瀏覽器驗證，目前的要求無法通過"),
		ddysBlockedError(),
	}
	for _, err := range blocked {
		if !ddysIsBlockedError(err) {
			t.Fatalf("ddysIsBlockedError(%v) = false", err)
		}
	}
	for _, err := range []error{nil, errors.New("ddys.io HTTP 404"), errors.New("connection refused")} {
		if ddysIsBlockedError(err) {
			t.Fatalf("ddysIsBlockedError(%v) = true", err)
		}
	}
	message := ddysBlockedError().Error()
	for _, want := range []string{"低端影視", "暫時無法連線", "網頁驗證", "稍後重試"} {
		if !strings.Contains(message, want) {
			t.Fatalf("blocked message %q missing %q", message, want)
		}
	}
	challenge := `<html><head><title>Just a moment...</title></head>` +
		`<body>Checking your browser before accessing ddys.io. ` +
		`<script>window._cf_chl_opt={}</script> Cloudflare</body></html>`
	if !ddysBodyBlocked(challenge) {
		t.Fatal("challenge body not detected")
	}
	if ddysBodyBlocked(`<html><body><h1>測試劇</h1>劇情介紹</body></html>`) {
		t.Fatal("normal body flagged as blocked")
	}
}

func TestDDYSMediaCandidatesAndEmbeds(t *testing.T) {
	body := `<html><body>
	<script>var player = {"url":"https:\/\/cdn.example.com\/a\/1.m3u8?token=abc"};</script>
	<a href="https://cdn.example.com/a/1.mp4">備用</a>
	<iframe src="https://player.example.com/embed/123"></iframe>
	</body></html>`
	candidates := ddysMediaCandidates(body, "https://ddys.io/play/test-drama-1")
	if len(candidates) != 2 ||
		candidates[0] != "https://cdn.example.com/a/1.m3u8?token=abc" ||
		candidates[1] != "https://cdn.example.com/a/1.mp4" {
		t.Fatalf("candidates = %v", candidates)
	}
	embeds := ddysEmbedCandidates(body, "https://ddys.io/play/test-drama-1")
	if len(embeds) != 1 || embeds[0] != "https://player.example.com/embed/123" {
		t.Fatalf("embeds = %v", embeds)
	}
	if ddysSafeFetchURL("https://127.0.0.1/play") || ddysSafeFetchURL("http://ddys.io/play") ||
		ddysSafeFetchURL("https://user:pass@ddys.io/play") {
		t.Fatal("unsafe fetch URL accepted")
	}
	if !ddysSafeFetchURL("https://ddys.io/play/test-drama-1") {
		t.Fatal("safe fetch URL rejected")
	}
	chapter := ddysFallbackChapter("test-drama", ddysDetailURL("test-drama"))
	if chapter.Title != "正片" || chapter.CurrentEpisode == nil ||
		chapter.VideoURL != "adult-page://https://ddys.io/movie/test-drama" ||
		chapter.ID != providerChapterID(sourceDDYS, "test-drama", "main") {
		t.Fatalf("fallback chapter = %+v", chapter)
	}
}

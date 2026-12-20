package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestDDYSCategoriesAndIDValidation(t *testing.T) {
	categories := ddysCategories()
	// Mirrors the site navigation 首頁/電影/劇集/綜藝/動漫 (host adds
	// 全部）: no 最新/熱門 chip (Chen, 2026-12-20).
	wantIDs := []string{"movie", "tv", "variety", "anime"}
	wantNames := []string{"電影", "電視劇", "綜藝", "動漫"}
	if len(categories) != len(wantIDs) {
		t.Fatalf("categories = %+v", categories)
	}
	for index, want := range wantIDs {
		if categories[index].ID != want || categories[index].Name != wantNames[index] {
			t.Fatalf("category[%d] = %+v, want %q/%q", index, categories[index], want, wantNames[index])
		}
		if strings.Contains(categories[index].Name, "動畫") {
			t.Fatalf("category name must use 動漫, got %q", categories[index].Name)
		}
	}
	// A stored 熱門/最新 selection downgrades to 全部 instead of
	// erroring or loading a non-navigation listing.
	for _, legacy := range []string{"hot", "latest"} {
		if got := ddysAPICatalogURL(ddysBaseURL, 1, legacy, ""); !strings.Contains(got, "/api/v1/latest?") {
			t.Fatalf("legacy %q api url = %q, want /latest downgrade", legacy, got)
		}
		if got := ddysHTMLCatalogURL(ddysBaseURL, 1, legacy, ""); got != "https://ddys.io/" {
			t.Fatalf("legacy %q html url = %q, want homepage downgrade", legacy, got)
		}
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
	// Category type values: the site's own 電視劇 value is "series",
	// not the guessed "tv" that failed on device with a mirror 404
	// (2026-12-19). Aliases follow in documented order.
	if slugs := ddysCategoryTypeSlugs("tv"); len(slugs) != 4 ||
		slugs[0] != "series" || slugs[1] != "tv" || slugs[2] != "drama" || slugs[3] != "剧集" {
		t.Fatalf("tv type slugs = %v", slugs)
	}
	for category, want := range map[string]string{
		"movie": "movie", "variety": "variety", "anime": "anime",
	} {
		if slugs := ddysCategoryTypeSlugs(category); len(slugs) == 0 || slugs[0] != want {
			t.Fatalf("%s type slugs = %v, want first %q", category, slugs, want)
		}
	}
	if slugs := ddysCategoryTypeSlugs("latest"); len(slugs) != 0 {
		t.Fatalf("latest type slugs = %v", slugs)
	}
	if got := ddysAPICatalogURL(ddysBaseURL, 2, "tv", ""); !strings.HasPrefix(got, "https://ddys.io/api/v1/movies?") ||
		!strings.Contains(got, "type=series") || !strings.Contains(got, "page=2") {
		t.Fatalf("api catalog url = %q", got)
	}
	if got := ddysHTMLCatalogURL(ddysBaseURL, 1, "tv", ""); got != "https://ddys.io/movies?type=series" {
		t.Fatalf("html tv catalog url = %q", got)
	}
	if got := ddysAPICatalogURLForType(ddysBaseURL, 1, "tv", "", "剧集"); !strings.Contains(got, "type=%E5%89%A7%E9%9B%86") {
		t.Fatalf("api tv alias url = %q", got)
	}
	// A mirror failure must not leak the mirror hostname to the user.
	friendly := ddysFriendlyFailure("低端影視目錄讀取失敗",
		errors.New("dduanys.beauty HTTP 404：not found")).Error()
	if strings.Contains(friendly, "dduanys") || !strings.Contains(friendly, "HTTP 404") {
		t.Fatalf("friendly failure = %q", friendly)
	}
	// Category filtering: recognized mismatches drop out, unknown or
	// missing types stay, an all-mismatch answer becomes empty so the
	// next slug/base is tried.
	mixed := []Drama{
		{SourceID: "a", TypeName: "電視劇"},
		{SourceID: "b", TypeName: "電影"},
		{SourceID: "c", TypeName: ""},
		{SourceID: "d", TypeName: "劇情"},
	}
	if kept := ddysFilterCategoryItems(mixed, "tv"); len(kept) != 3 || kept[0].SourceID != "a" {
		t.Fatalf("filtered tv items = %+v", kept)
	}
	if kept := ddysFilterCategoryItems(mixed[1:2], "tv"); len(kept) != 0 {
		t.Fatalf("all-mismatch tv items = %+v", kept)
	}
	if kept := ddysFilterCategoryItems(mixed, "latest"); len(kept) != 4 {
		t.Fatalf("latest items = %+v", kept)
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
		first.ChannelName != "低端影視" || first.CategoryName != "電視劇" {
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
	if second.SourceID != "test-anime" || second.TypeName != "動漫" || second.Score != "9.1" ||
		second.CategoryName != "動漫" {
		t.Fatalf("second = %+v", second)
	}
	// CategoryName is the work's actual type, never the site name
	// (it rendered as a useless 「低端影視」 chip); unknown type = empty.
	for _, item := range items {
		if item.CategoryName == ddysSourceName {
			t.Fatalf("category name is site name: %+v", item)
		}
	}
	noType, _ := parseDDYSAPICatalog(
		`{"data":[{"slug":"no-type","title":"無類型","year":2024}]}`, ddysBaseURL, 1)
	if len(noType) != 1 || noType[0].CategoryName != "" || noType[0].TypeName != "" {
		t.Fatalf("no-type items = %+v", noType)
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
		first.Score != "8.5" || first.OnlineDate != "2024" || first.TypeName != "電視劇" ||
		first.CategoryName != "電視劇" {
		t.Fatalf("first = %+v", first)
	}
	if !strings.Contains(first.Remark, "3 條線路") {
		t.Fatalf("remark = %q", first.Remark)
	}
	second := items[1]
	if second.SourceID != "test-movie" || second.Title != "測試電影" ||
		second.Score != "7.9" || second.TypeName != "電影" || second.CategoryName != "電影" {
		t.Fatalf("second = %+v", second)
	}
	for _, item := range items {
		if item.CategoryName == ddysSourceName {
			t.Fatalf("card category name is site name: %+v", item)
		}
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
		drama.TypeName != "電視劇" || drama.CategoryName != "電視劇" ||
		drama.DoubanID != "12345678" || drama.IMDbID != "tt1234567" {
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

// Regression (Chen, Windows, 2026-12-19): a movie's 播放源1/2/3 entries
// are three lines of one episode, not three episodes. They must merge
// into a single 正片 chapter with the other lines as variants and the
// primary line name as PlayLine.
func TestDDYSMovieLineLabelsMergeIntoOneChapter(t *testing.T) {
	body := `{"data":{"slug":"test-movie","title":"測試電影","type":"movie",
		"sources":[
			{"name":"播放源1","url":"https://cdn.example.com/m/1.m3u8"},
			{"name":"播放源2","url":"https://cdn.example.com/m/2.m3u8"},
			{"name":"播放源3","url":"https://cdn.example.com/m/3.mp4"}
		]}}`
	chapters := ddysChaptersFromJSON(body, ddysBaseURL, "test-movie", ddysDetailURL("test-movie"))
	if len(chapters) != 1 {
		t.Fatalf("movie line chapters = %+v, want 1 chapter", chapters)
	}
	chapter := chapters[0]
	if chapter.Title != "正片" || chapter.PlayLine != "播放源1" ||
		chapter.VideoURL != "https://cdn.example.com/m/1.m3u8" ||
		chapter.EpisodeString(0) != "1" {
		t.Fatalf("movie chapter = %+v", chapter)
	}
	if len(chapter.PlaybackVariants) != 2 ||
		chapter.PlaybackVariants[0] != "https://cdn.example.com/m/2.m3u8" ||
		chapter.PlaybackVariants[1] != "https://cdn.example.com/m/3.mp4" {
		t.Fatalf("movie variants = %v, want 2 line variants", chapter.PlaybackVariants)
	}
	// The same shape from the HTML detail page, with the localized and
	// 線路 label spellings, merges the same way.
	html := `<html><head><meta property="og:title" content="測試電影 - 低端影視"></head><body>
	<h1>測試電影</h1><div>2024 · 中國大陸 · 電影</div>
	<section><h2>在线播放</h2>
	<a href="/play/test-movie-1">播放來源1</a>
	<a href="/play/test-movie-2">播放源 2</a>
	<a href="/play/test-movie-3">線路3</a>
	</section></body></html>`
	drama, chapters, ok := parseDDYSDetailHTML(html, ddysBaseURL, "test-movie")
	if !ok || drama.CategoryName != "電影" {
		t.Fatalf("movie detail = %+v ok=%v", drama, ok)
	}
	if len(chapters) != 1 || chapters[0].Title != "正片" ||
		chapters[0].PlayLine != "播放來源1" ||
		len(chapters[0].PlaybackVariants) != 2 ||
		chapters[0].PlaybackVariants[0] != "page:https://ddys.io/play/test-movie-2" ||
		chapters[0].PlaybackVariants[1] != "page:https://ddys.io/play/test-movie-3" {
		t.Fatalf("movie html chapters = %+v", chapters)
	}
	// Line-label parsing: the number is a line number, never an episode.
	for label, wantLine := range map[string]string{
		"播放源1": "播放源1", "播放來源 2": "播放來源 2", "播放来源3": "播放来源3",
		"線路1": "線路1", "线路2": "线路2", "第1線路": "第1線路",
		"播放源：ddys.io": "ddys.io",
	} {
		episode, line, pureLine, _ := ddysParseEpisodeLabel(label)
		if !pureLine || episode != 0 || line != wantLine {
			t.Fatalf("ddysParseEpisodeLabel(%q) = ep %d line %q pure %v", label, episode, line, pureLine)
		}
		if identity := ddysEpisodeIdentity(label, 1, 0); identity != "line" {
			t.Fatalf("ddysEpisodeIdentity(%q) = %q, want line", label, identity)
		}
	}
}

// Regression: a series with two lines per episode stays two chapters,
// each carrying the other line as a variant — whether the line is the
// enclosing source object or embedded in the episode label. A stray
// pure line entry mixed with episode entries becomes a variant of the
// first episode, not a fake extra episode.
func TestDDYSSeriesMultiLineMerge(t *testing.T) {
	body := `{"data":[
		{"name":"播放源1","episodes":[
			{"name":"第1集","url":"https://cdn.example.com/s/a1.m3u8"},
			{"name":"第2集","url":"https://cdn.example.com/s/a2.m3u8"}]},
		{"name":"播放源2","episodes":[
			{"name":"第1集","url":"https://cdn.example.com/s/b1.m3u8"},
			{"name":"第2集","url":"https://cdn.example.com/s/b2.m3u8"}]}
	]}`
	chapters := ddysChaptersFromJSON(body, ddysBaseURL, "test-drama", ddysDetailURL("test-drama"))
	if len(chapters) != 2 {
		t.Fatalf("series chapters = %+v, want 2 chapters", chapters)
	}
	for index, chapter := range chapters {
		wantTitle := []string{"第1集", "第2集"}[index]
		wantVariant := []string{
			"https://cdn.example.com/s/b1.m3u8",
			"https://cdn.example.com/s/b2.m3u8",
		}[index]
		if chapter.Title != wantTitle || chapter.PlayLine != "播放源1" ||
			len(chapter.PlaybackVariants) != 1 ||
			chapter.PlaybackVariants[0] != wantVariant ||
			chapter.EpisodeString(0) != []string{"1", "2"}[index] {
			t.Fatalf("series chapter %d = %+v", index, chapter)
		}
	}
	// Combined labels: 播放源N 第M集 groups by episode, line as PlayLine.
	combined := `{"data":[
		{"name":"播放源1 第1集","url":"https://cdn.example.com/s/a1.m3u8"},
		{"name":"第1集 播放源2","url":"https://cdn.example.com/s/b1.m3u8"},
		{"name":"播放源1 第2集","url":"https://cdn.example.com/s/a2.m3u8"},
		{"name":"播放源2 第2集","url":"https://cdn.example.com/s/b2.m3u8"}
	]}`
	chapters = ddysChaptersFromJSON(combined, ddysBaseURL, "test-drama", ddysDetailURL("test-drama"))
	if len(chapters) != 2 ||
		chapters[0].Title != "第1集" || chapters[0].PlayLine != "播放源1" ||
		len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] != "https://cdn.example.com/s/b1.m3u8" ||
		chapters[1].Title != "第2集" ||
		len(chapters[1].PlaybackVariants) != 1 ||
		chapters[1].PlaybackVariants[0] != "https://cdn.example.com/s/b2.m3u8" {
		t.Fatalf("combined-label chapters = %+v", chapters)
	}
	// Mixed episode entries plus a pure line entry: the line entry is
	// a variant of episode 1, not a third episode.
	mixed := `{"data":[
		{"name":"第1集","url":"https://cdn.example.com/s/a1.m3u8"},
		{"name":"第2集","url":"https://cdn.example.com/s/a2.m3u8"},
		{"name":"播放源2","url":"https://cdn.example.com/s/b1.m3u8"}
	]}`
	chapters = ddysChaptersFromJSON(mixed, ddysBaseURL, "test-drama", ddysDetailURL("test-drama"))
	if len(chapters) != 2 ||
		len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] != "https://cdn.example.com/s/b1.m3u8" ||
		len(chapters[1].PlaybackVariants) != 0 {
		t.Fatalf("mixed chapters = %+v", chapters)
	}
}

func TestDDYSGenreDictionaryNotCatalogCards(t *testing.T) {
	body := `{"data":{"genres":[{"name":"動作","slug":"action"},{"name":"科幻","slug":"sci-fi"}],
		"movies":[{"title":"範例劇 第一季","slug":"sample-s1","year":2025,"type":"series"},
		{"title":"範例劇 第二季","slug":"sample-s2","year":2026,"type":"series"}]}}`
	items, _ := parseDDYSAPICatalog(body, ddysBaseURL, 1)
	if len(items) != 2 {
		t.Fatalf("items = %+v, want only the two works", items)
	}
	for _, item := range items {
		if item.Title == "動作" || item.Title == "科幻" {
			t.Fatalf("genre dictionary leaked as card: %+v", item)
		}
	}
	// Dictionary-only answer parses to zero works so catalog loading
	// falls through to the next strategy instead of showing genres.
	only, _ := parseDDYSAPICatalog(
		`{"genres":[{"name":"動作","slug":"action"}]}`, ddysBaseURL, 1)
	if len(only) != 0 {
		t.Fatalf("dictionary-only items = %+v", only)
	}
}

// The site name and genre words must never become a category or a
// card, even when the API carries them in category/type fields
// (Chen, 2026-12-20: 低端影視 chip + genre list as cards).
func TestDDYSSiteNameAndGenreNeverCategoryOrCard(t *testing.T) {
	if got := ddysTypeName("低端影視"); got != "" {
		t.Fatalf("ddysTypeName(低端影視) = %q, want empty", got)
	}
	if got := ddysTypeName("動作"); got != "" {
		t.Fatalf("ddysTypeName(動作) = %q, want empty", got)
	}
	if !validDDYSCategory("低端影視") {
		t.Fatal("stored 低端影視 selection must downgrade to 全部, not error")
	}
	body := `{"data":[
		{"title":"動作","slug":"action","type":"電影"},
		{"title":"範例電影","slug":"sample-movie","year":2026,"type":"movie","category":"低端影視"}
	]}`
	items, _ := parseDDYSAPICatalog(body, ddysBaseURL, 1)
	if len(items) != 1 || items[0].Title != "範例電影" {
		t.Fatalf("items = %+v, want only the work", items)
	}
	if items[0].CategoryName == "低端影視" || items[0].TypeName == "低端影視" {
		t.Fatalf("site name leaked as category: %+v", items[0])
	}
	html := `<html><body>
<a href="/movie/action"><img alt="動作"></a>
<a href="/movie/sample-movie"><img alt="範例電影"></a>
</body></html>`
	cards := parseDDYSCards(html, ddysBaseURL)
	if len(cards) != 1 || cards[0].Title != "範例電影" {
		t.Fatalf("cards = %+v, want only the work", cards)
	}
}

// Regression (Chen, Windows #2948, 2026-12-20): 《陳子昂》主演混入
// 分享/複製連結/X/Telegram/Facebook/Pinterest/收藏/AD AD and
// 《洛陽味道》left-side AD. Share/ad chrome must never reach the
// cast line, tags or synopsis, from either document shape.
func TestDDYSShareAndADCleanup(t *testing.T) {
	body := `<html><head>
	<meta property="og:title" content="陳子昂 - 低端影視">
	</head><body>
	<h1>陳子昂</h1>
	<div>2025 · 中國大陸 · 紀錄片</div>
	<div>主演：演員甲 / 演員乙 分享 複製連結 X Telegram Facebook Pinterest 收藏 AD AD</div>
	<div>題材：紀錄 / AD</div>
	<section><h2>劇情介紹</h2>
	<p>AD 這是一段足夠長的劇情介紹文字，用來驗證簡介清理不會把正文刪掉，也不會留下廣告字樣在開頭位置。</p></section>
	<a href="/play/chen-1">第1集</a>
	</body></html>`
	drama, _, ok := parseDDYSDetailHTML(body, ddysBaseURL, "chen-ziang-tang-poetry")
	if !ok {
		t.Fatal("detail not parsed")
	}
	for _, junk := range []string{"分享", "複製連結", "Telegram", "Facebook",
		"Pinterest", "收藏", "AD"} {
		if strings.Contains(drama.Desc, junk) {
			t.Fatalf("desc leaked %q: %q", junk, drama.Desc)
		}
		for _, tag := range drama.Tags {
			if strings.Contains(tag, junk) {
				t.Fatalf("tag leaked %q: %v", junk, drama.Tags)
			}
		}
	}
	if !strings.Contains(drama.Desc, "主演：演員甲") ||
		!strings.Contains(drama.Desc, "足夠長的劇情介紹") {
		t.Fatalf("desc lost real content: %q", drama.Desc)
	}
	// JSON actors carrying share chrome are cleaned the same way.
	jsonBody := `{"data":{"slug":"luoyang-flavors","title":"洛陽味道","type":"纪录片",
		"actors":["AD","演員丙","分享"],"description":"AD 簡介文字夠長夠長夠長。"}}`
	parsed, ok := parseDDYSAPIDetail(jsonBody, ddysBaseURL, "luoyang-flavors")
	if !ok || strings.Contains(parsed.Desc, "AD") ||
		!strings.Contains(parsed.Desc, "主演：演員丙") {
		t.Fatalf("json drama = %+v ok=%v", parsed, ok)
	}
	// A lone X in a real title without share chrome survives.
	if got := ddysCleanShareText("X 檔案"); got != "X 檔案" {
		t.Fatalf("clean X title = %q", got)
	}
}

// Regression (Chen, #2948): 《陳子昂》海報不顯示. The detail poster
// must come from the page <img> when og:image is absent, with the
// pattern/extension variants as candidates.
func TestDDYSDetailPosterFromImg(t *testing.T) {
	body := `<html><head><title>陳子昂</title></head><body>
	<h1>陳子昂</h1>
	<img class="site-logo" src="https://ddys.io/logo.png" alt="logo">
	<img class="poster" data-src="https://img.ddys.io/movies/chen-poster.jpg" alt="陳子昂">
	<div>2025 · 中國大陸 · 紀錄片</div>
	<a href="/play/chen-1">第1集</a>
	</body></html>`
	drama, _, ok := parseDDYSDetailHTML(body, ddysBaseURL, "chen-ziang-tang-poetry")
	if !ok {
		t.Fatal("detail not parsed")
	}
	if cover, _ := drama.Cover.(string); cover != "https://img.ddys.io/movies/chen-poster.jpg" {
		t.Fatalf("cover = %v, want poster img", drama.Cover)
	}
	joined := strings.Join(drama.CoverCandidates, " ")
	for _, want := range []string{
		"https://img.ddys.io/movies/chen-ziang-tang-poetry.webp",
		"https://img.ddys.io/movies/chen-ziang-tang-poetry.jpg",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("candidates %v missing %q", drama.CoverCandidates, want)
		}
	}
	if strings.Contains(joined, "logo") {
		t.Fatalf("candidates leaked logo: %v", drama.CoverCandidates)
	}
}

// Regression (Chen, #2948): 《家族計畫》每季只有 1 集. Flat
// per-episode entries carrying only the line name, and entries
// with an explicit episode-number field, must each become an
// episode; a movie's distinct lines still merge into one.
func TestDDYSFlatLineLabelEpisodes(t *testing.T) {
	flat := `{"data":[
		{"name":"播放源1","url":"https://cdn.example.com/f/a1.m3u8"},
		{"name":"播放源1","url":"https://cdn.example.com/f/a2.m3u8"},
		{"name":"播放源1","url":"https://cdn.example.com/f/a3.m3u8"},
		{"name":"播放源2","url":"https://cdn.example.com/f/b1.m3u8"},
		{"name":"播放源2","url":"https://cdn.example.com/f/b2.m3u8"},
		{"name":"播放源2","url":"https://cdn.example.com/f/b3.m3u8"}]}`
	chapters := ddysChaptersFromJSON(flat, ddysBaseURL, "family-plan", ddysDetailURL("family-plan"))
	if len(chapters) != 3 {
		t.Fatalf("flat chapters = %d, want 3 episodes: %+v", len(chapters), chapters)
	}
	for index, chapter := range chapters {
		if chapter.EpisodeString(0) != []string{"1", "2", "3"}[index] ||
			len(chapter.PlaybackVariants) != 1 {
			t.Fatalf("chapter %d = %+v", index, chapter)
		}
	}
	numbered := `{"data":[
		{"name":"播放源1","episode":2,"url":"https://cdn.example.com/f/a2.m3u8"},
		{"name":"播放源1","episode":1,"url":"https://cdn.example.com/f/a1.m3u8"},
		{"name":"播放源2","episode_number":1,"embed_code":"<iframe src=\"https://player.example.com/embed/1\"></iframe>"}]}`
	chapters = ddysChaptersFromJSON(numbered, ddysBaseURL, "family-plan", ddysDetailURL("family-plan"))
	if len(chapters) != 2 || chapters[0].EpisodeString(0) != "1" ||
		chapters[1].EpisodeString(0) != "2" ||
		len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] != "page:https://player.example.com/embed/1" {
		t.Fatalf("numbered chapters = %+v", chapters)
	}
}

// Relative player-config media URLs and the no-online-source mark.
func TestDDYSRelativeMediaAndNoOnlineMark(t *testing.T) {
	body := `<html><script>var p={"url":"/hls/abc/index.m3u8?token=x"};</script></html>`
	candidates := ddysMediaCandidates(body, "https://ddys.io/play/test-1")
	if len(candidates) != 1 || candidates[0] != "https://ddys.io/hls/abc/index.m3u8?token=x" {
		t.Fatalf("relative candidates = %v", candidates)
	}
	drama := ddysMarkNoOnlineSource(Drama{Title: "陳子昂", Desc: "簡介", Tags: []string{"紀錄片"}})
	if drama.Remark != ddysNoOnlineSourceTag ||
		len(drama.Tags) == 0 || drama.Tags[0] != ddysNoOnlineSourceTag ||
		!strings.Contains(drama.Desc, ddysNoOnlineSourceTag) {
		t.Fatalf("marked drama = %+v", drama)
	}
}

// Regression (Chen, 2026-12-20): 《陳子昂：劃破唐詩蒼穹的流星》只有
// 網盤 — a netdisk-only work (no online-play source) must not be
// shown in catalog/search at all, not merely labelled. The payload
// itself marking it (sources list all netdisk, explicit flag, zero
// lines beside a netdisk marker, 僅網盤 badge) excludes it at parse
// time; a netdisk marker beside an online line keeps the work.
func TestDDYSNetdiskOnlyCatalogExclusion(t *testing.T) {
	body := `{"data":{"list":[
		{"slug":"chen-ziang","title":"陳子昂：劃破唐詩蒼穹的流星","year":2025,"type":"movie",
		 "sources":[{"name":"網盤資源","url":"https://pan.example.com/s/abc"},
		            {"type":"download","url":"magnet:?xt=urn:btih:abc"}]},
		{"slug":"flag-only","title":"旗標網盤片","year":2025,"type":"movie",
		 "has_online_source":false,"has_netdisk":true},
		{"slug":"zero-lines","title":"零線路網盤片","year":2025,"type":"movie",
		 "source_count":0,"netdisk_count":2},
		{"slug":"badge-only","title":"標籤網盤片","year":2025,"type":"movie",
		 "remark":"僅網盤"},
		{"slug":"both-kinds","title":"雙有片","year":2025,"type":"movie","source_count":2,
		 "sources":[{"name":"播放源1","url":"https://cdn.example.com/a/1.m3u8"},
		            {"name":"網盤資源","url":"https://pan.example.com/s/xyz"}]},
		{"slug":"netdisk-plus-unknown","title":"網盤加未知片","year":2025,"type":"movie",
		 "sources":[{"name":"網盤資源","url":"https://pan.example.com/s/abc"},
		            {"name":"神秘來源","url":"https://example.com/watch/1"}]},
		{"slug":"plain","title":"普通片","year":2025,"type":"movie","source_count":3}
	],"total_pages":2}}`
	items, more := parseDDYSAPICatalog(body, ddysBaseURL, 1)
	if !more {
		t.Fatal("hasMore = false, want true from total_pages")
	}
	kept := map[string]bool{}
	for _, item := range items {
		kept[item.SourceID] = true
	}
	for _, excluded := range []string{"chen-ziang", "flag-only", "zero-lines", "badge-only"} {
		if kept[excluded] {
			t.Fatalf("netdisk-only %q still in catalog: %+v", excluded, items)
		}
	}
	for _, want := range []string{"both-kinds", "netdisk-plus-unknown", "plain"} {
		if !kept[want] {
			t.Fatalf("playable %q wrongly excluded: %+v", want, items)
		}
	}
	// A page where every work is netdisk-only is a legitimate empty
	// page (non-nil), not a parse failure that retries mirrors.
	onlyBody := `{"data":{"list":[
		{"slug":"chen-ziang","title":"陳子昂","year":2025,"type":"movie",
		 "has_online_source":false,"has_netdisk":true}],"total_pages":3}}`
	empty, more := parseDDYSAPICatalog(onlyBody, ddysBaseURL, 1)
	if empty == nil || len(empty) != 0 || !more {
		t.Fatalf("all-netdisk page = %v more=%v, want non-nil empty with hasMore", empty, more)
	}
	// Detail parsing keeps the work so a stored favorite still opens
	// with the no-online-source notice.
	if _, ok := parseDDYSAPIDetail(
		`{"data":{"slug":"chen-ziang","title":"陳子昂","year":2025,"type":"movie",
		  "has_online_source":false,"has_netdisk":true}}`,
		ddysBaseURL, "chen-ziang"); !ok {
		t.Fatal("detail parse must keep a netdisk-only work")
	}
	if !ddysDetailBodyNetdiskOnly(
		`{"data":{"slug":"chen-ziang","title":"陳子昂","year":2025,"type":"movie",
		  "has_online_source":false,"has_netdisk":true}}`,
		ddysBaseURL, "chen-ziang") {
		t.Fatal("detail body netdisk-only verdict not detected")
	}
}

// HTML cards: a 網盤 badge with no line count excludes the card; a
// card showing both a line count and a netdisk word stays.
func TestDDYSNetdiskOnlyCardExclusion(t *testing.T) {
	body := `<html><body><div class="grid">
		<div class="card"><a href="/movie/chen-ziang" title="陳子昂">
			<img data-src="https://img.ddys.io/movies/chen-ziang.webp" alt="陳子昂"></a>
			<div>2025 · 電影 · 網盤</div></div>
		<div class="card"><a href="/movie/both-kinds" title="雙有片">
			<img data-src="https://img.ddys.io/movies/both-kinds.webp" alt="雙有片"></a>
			<div>2025 · 電影 · 2條線路 · 網盤</div></div>
		<div class="card"><a href="/movie/plain" title="普通片">
			<img data-src="https://img.ddys.io/movies/plain.webp" alt="普通片"></a>
			<div>2025 · 電影 · 3條線路</div></div>
	</div></body></html>`
	items := parseDDYSCards(body, ddysBaseURL)
	if len(items) != 2 {
		t.Fatalf("cards = %+v, want both-kinds + plain only", items)
	}
	for _, item := range items {
		if item.SourceID == "chen-ziang" {
			t.Fatalf("netdisk-only card still shown: %+v", items)
		}
	}
}

// Detail-confirmed verdicts persist: after recording, catalog/search
// filtering drops the work across a fresh Downloader (restart), the
// accumulated catalog cache does not resurrect it, and clearing the
// verdict (playable again) restores it.
func TestDDYSNetdiskOnlyExclusionListPersists(t *testing.T) {
	dir := t.TempDir()
	downloader := &Downloader{cfg: Config{dataDir: dir}}
	downloader.ddysRecordNetdiskOnly("chen-ziang")
	if !downloader.ddysIsNetdiskOnly("chen-ziang") {
		t.Fatal("recorded verdict not visible")
	}
	items := []Drama{
		{SourceID: "chen-ziang", Title: "陳子昂"},
		{SourceID: "plain", Title: "普通片"},
	}
	if kept := downloader.ddysFilterNetdiskOnly(items); len(kept) != 1 || kept[0].SourceID != "plain" {
		t.Fatalf("filtered = %+v, want plain only", kept)
	}
	// Restart: a new Downloader over the same data dir loads the list.
	restarted := &Downloader{cfg: Config{dataDir: dir}}
	if !restarted.ddysIsNetdiskOnly("chen-ziang") {
		t.Fatal("verdict did not persist across restart")
	}
	// The accumulated catalog cache must not resurrect it either.
	engine := &nativeEngine{
		downloader:    restarted,
		catalogs:      map[string][]nativeDrama{},
		catalogStates: map[string]nativeCatalogState{},
	}
	engine.catalogs[sourceDDYS] = []nativeDrama{
		{ID: "ddys:chen-ziang", Source: sourceDDYS, SourceID: "chen-ziang", Title: "陳子昂"},
		{ID: "ddys:plain", Source: sourceDDYS, SourceID: "plain", Title: "普通片"},
	}
	if cached := engine.nativeCached(sourceDDYS); len(cached.Items) != 1 ||
		cached.Items[0].SourceID != "plain" {
		t.Fatalf("cached catalog = %+v, want plain only", cached.Items)
	}
	if preview := engine.nativeCachedPreview(sourceDDYS); len(preview.Items) != 1 ||
		preview.Items[0].SourceID != "plain" {
		t.Fatalf("cached preview = %+v, want plain only", preview.Items)
	}
	// Playable again clears the verdict, persisted too.
	restarted.ddysClearNetdiskOnly("chen-ziang")
	again := &Downloader{cfg: Config{dataDir: dir}}
	if again.ddysIsNetdiskOnly("chen-ziang") {
		t.Fatal("cleared verdict still persisted")
	}
}

// Chen 2026-12-20: netdisk-only works showed 共1集「劇集」 — the
// site nav word 剧集 was harvested as a fake chapter, which also
// cleared the netdisk-only exclusion on every detail open.
func TestDDYSNavDictionaryWordIsNotEpisode(t *testing.T) {
	for _, label := range []string{"剧集", "劇集", "电影", "綜藝", "动漫", "首页"} {
		if ddysEpisodeLabelish(label) {
			t.Fatalf("nav word %q must not be episode-labelish", label)
		}
	}
	if !ddysEpisodeLabelish("第1集") || !ddysEpisodeLabelish("正片") {
		t.Fatal("real episode labels must stay labelish")
	}
	html := `<html><head><meta property="og:title" content="陳子昂 - 低端影視"></head><body><nav><a href="/">首页</a><a href="/movie">电影</a>` +
		`<a href="/series">剧集</a><a href="/variety">综艺</a>` +
		`<a href="/anime">动漫</a></nav>` +
		`<h1>陳子昂</h1><div>網盤資源 <a href="https://pan.example/x">下載</a></div>` +
		`</body></html>`
	_, chapters, ok := parseDDYSDetailHTML(html, ddysBaseURL, "chen-ziang")
	if !ok {
		t.Fatal("detail not parsed")
	}
	if len(chapters) != 0 {
		t.Fatalf("netdisk-only detail with nav = %d chapters, want 0: %+v", len(chapters), chapters)
	}
}

// Chen 2026-12-20: netdisk-only works must be deleted from the
// catalog before display, not after opening detail. The prefilter
// drops persisted netdisk verdicts, keeps persisted playable and
// line-count-evidence works without probing, and keeps unknowns
// it cannot prove (never empties the catalog on a guess).
func TestDDYSPrefilterKnownVerdicts(t *testing.T) {
	dir := t.TempDir()
	downloader := &Downloader{cfg: Config{dataDir: dir}}
	downloader.ddysRecordNetdiskOnly("ye-linglong")
	downloader.ddysClearNetdiskOnly("playable-one") // records playable
	if got := downloader.ddysKnownVerdict("ye-linglong"); got != ddysVerdictNetdiskOnly {
		t.Fatalf("netdisk verdict = %v", got)
	}
	if got := downloader.ddysKnownVerdict("playable-one"); got != ddysVerdictPlayable {
		t.Fatalf("playable verdict = %v", got)
	}
	items := []Drama{
		{SourceID: "ye-linglong", Title: "夜玲瓏"},
		{SourceID: "playable-one", Title: "可播"},
		{SourceID: "line-count", Title: "有線路", Remark: "2026 · 電影 · 3 條線路"},
		{SourceID: "!!", Title: "未知"},
	}
	kept := downloader.ddysPrefilterNetdiskOnly(context.Background(), items)
	if len(kept) != 3 {
		t.Fatalf("prefilter kept %d, want 3: %+v", len(kept), kept)
	}
	for _, item := range kept {
		if item.SourceID == "ye-linglong" {
			t.Fatal("netdisk-only work survived prefilter")
		}
	}
	// Playable verdict persists across restart.
	restarted := &Downloader{cfg: Config{dataDir: dir}}
	if got := restarted.ddysKnownVerdict("playable-one"); got != ddysVerdictPlayable {
		t.Fatalf("persisted playable verdict = %v", got)
	}
}

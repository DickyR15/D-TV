package core

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Fixture tests for gimyai劇迷 (2026-12-21, Chen screenshots).
// Shapes come from the screenshots, indexed site URLs
// (/explore/21--hits_week---------2018.html,
// /find/-eb---------1---.html, /detail/256503.html,
// /play/257946-2-1279.html) and the site's public MacCMS layout;
// the build VM is Cloudflare-blocked by the site, so live
// catalog/playback stays pending Chen's device verification.

func TestGimyCategoriesNavOrder(t *testing.T) {
	// Chen screenshots: 電視劇/短劇/電影/動漫/綜藝/漫劇 in site
	// navigation order; 首頁/排行 are not categories.
	want := []string{"電視劇", "短劇", "電影", "動漫", "綜藝", "漫劇"}
	categories := generalNewCategories(sourceGimyAI)
	if len(categories) != len(want) {
		t.Fatalf("gimy categories = %v", categories)
	}
	for index, name := range want {
		if categories[index].Name != name {
			t.Fatalf("gimy category %d = %q, want %q",
				index, categories[index].Name, name)
		}
		if !validGeneralNewCategory(sourceGimyAI, categories[index].ID) {
			t.Fatalf("gimy category id %q invalid", categories[index].ID)
		}
	}
	for _, bogus := range []string{"首頁", "排行", "紀錄片", "AI短劇", "bogus"} {
		if validGeneralNewCategory(sourceGimyAI, bogus) {
			t.Fatalf("gimy accepted non-menu category %q", bogus)
		}
	}
	if !nativePrimarySource(sourceGimyAI) ||
		!isHuangguoProviderSource(sourceGimyAI) ||
		!genericSeriesSeasonSource(sourceGimyAI) ||
		!tmdbCastEligibleSource(sourceGimyAI) ||
		!isGeneralNewSource(sourceGimyAI) {
		t.Fatal("gimyai not registered as a primary general source")
	}
	if generalNewName(sourceGimyAI) != "gimyai劇迷" {
		t.Fatalf("gimy name = %q", generalNewName(sourceGimyAI))
	}
	engine := &nativeEngine{}
	all, err := engine.nativeCategories(context.Background(), sourceGimyAI, false)
	if err != nil || len(all) != 7 || all[0].Name != "全部" ||
		all[1].Name != "電視劇" || all[6].Name != "漫劇" {
		t.Fatalf("gimy native categories = %v err=%v", all, err)
	}
	for alias, wantSource := range map[string]string{
		"gimyai": sourceGimyAI, "gimyai.tw": sourceGimyAI,
		"www.gimyai.tw": sourceGimyAI,
	} {
		if got := canonicalProviderSource(alias); got != wantSource {
			t.Fatalf("canonical %q = %q, want %q", alias, got, wantSource)
		}
		if strings.Contains(alias, ".") {
			if got := providerSourceForURL("https://" + alias + "/x"); got != wantSource {
				t.Fatalf("host %q = %q, want %q", alias, got, wantSource)
			}
		}
	}
	if !validGeneralNewID(sourceGimyAI, "256503") ||
		validGeneralNewID(sourceGimyAI, "movie/1") ||
		validGeneralNewID(sourceGimyAI, "") {
		t.Fatal("gimy id validation wrong")
	}
	if got := generalNewDetailURL(sourceGimyAI, "256503"); got !=
		"https://gimyai.tw/detail/256503.html" {
		t.Fatalf("gimy detail url = %q", got)
	}
}

func TestGimyFilterGroupsMatchScreenshots(t *testing.T) {
	optionNames := func(groups []catalogFilterGroup, id string) []string {
		for _, group := range groups {
			if group.ID == id {
				names := []string{}
				for _, option := range group.Options {
					names = append(names, option.Name)
				}
				return names
			}
		}
		return nil
	}
	join := func(values []string) string { return strings.Join(values, "/") }

	// 電視劇/短劇/漫劇 share the 類型/地區 rows (Chen screenshots).
	seriesTypes := "全部/陸劇/韓劇/美劇/日劇/台劇/港劇/短劇/AI短劇/海外劇/紀錄片"
	seriesAreas := "全部/中國大陸/韓國/日本/台灣/香港/美國/歐美/泰國/英國/法國/新加坡/越南/其他"
	for _, category := range []string{"tv", "short", "comic", ""} {
		groups := generalNewFilterGroups(sourceGimyAI, category)
		if got := join(optionNames(groups, "type")); got != seriesTypes {
			t.Fatalf("gimy %q types = %q", category, got)
		}
		if got := join(optionNames(groups, "area")); got != seriesAreas {
			t.Fatalf("gimy %q areas = %q", category, got)
		}
	}
	// 電影： 動畫電影 is a 類型 name and keeps its display name.
	movie := generalNewFilterGroups(sourceGimyAI, "movie")
	if got := join(optionNames(movie, "type")); got !=
		"全部/劇情片/動作片/科幻片/喜劇片/恐怖片/愛情片/戰爭片/動畫電影" {
		t.Fatalf("gimy movie types = %q", got)
	}
	if got := join(optionNames(movie, "area")); got !=
		"全部/美國/歐美/韓國/中國大陸/日本/台灣/香港/泰國/英國/新加坡/其他" {
		t.Fatalf("gimy movie areas = %q", got)
	}
	// 綜藝： 類型 only 全部.
	variety := generalNewFilterGroups(sourceGimyAI, "variety")
	if got := join(optionNames(variety, "type")); got != "全部" {
		t.Fatalf("gimy variety types = %q", got)
	}
	if got := join(optionNames(variety, "area")); got !=
		"全部/韓國/中國大陸/日本/美國/歐美/台灣/香港" {
		t.Fatalf("gimy variety areas = %q", got)
	}
	// 年份 starts at next year like the site row.
	years := optionNames(generalNewFilterGroups(sourceGimyAI, "tv"), "year")
	if len(years) < 3 || years[0] != "全部" || years[1] <= years[2] {
		t.Fatalf("gimy years = %v", years)
	}
	// Validation: panel values only.
	if !validGeneralNewFilters(sourceGimyAI, map[string]string{
		"type": "20", "area": "韓國", "year": "2026", "by": "hits",
	}) {
		t.Fatal("gimy valid filters rejected")
	}
	for _, filters := range []map[string]string{
		{"type": "999"}, {"area": "火星"}, {"year": "1800"},
		{"by": "random"}, {"class": "動作"},
	} {
		if validGeneralNewFilters(sourceGimyAI, filters) {
			t.Fatalf("gimy accepted invalid filters %v", filters)
		}
	}
}

func TestGimyCatalogURLs(t *testing.T) {
	cases := []struct {
		page     int
		category string
		query    string
		filters  map[string]string
		want     string
	}{
		{1, "", "", nil, "https://gimyai.tw/"},
		{1, "tv", "", nil, "https://gimyai.tw/explore/2-----------.html"},
		{2, "tv", "", nil, "https://gimyai.tw/explore/2--------2---.html"},
		{1, "short", "", nil, "https://gimyai.tw/explore/34-----------.html"},
		{1, "comic", "", nil, "https://gimyai.tw/explore/38-----------.html"},
		{1, "movie", "", nil, "https://gimyai.tw/explore/1-----------.html"},
		{1, "anime", "", nil, "https://gimyai.tw/explore/4-----------.html"},
		{1, "variety", "", nil, "https://gimyai.tw/explore/29-----------.html"},
		// 類型 selection loads the subtype listing (韓劇 = 20).
		{1, "tv", "", map[string]string{"type": "20"},
			"https://gimyai.tw/explore/20-----------.html"},
		// 地區/年份/排序 ride their explore segments.
		{3, "movie", "", map[string]string{
			"type": "6", "area": "美國", "year": "2026", "by": "hits_week",
		}, "https://gimyai.tw/explore/6-%E7%BE%8E%E5%9C%8B-hits_week------3---2026.html"},
		// A stored 類型 from another chip never loads under this
		// chip: 韓劇 (20) under 電影 falls back to 電影 (1).
		{1, "movie", "", map[string]string{"type": "20"},
			"https://gimyai.tw/explore/1-----------.html"},
		// A stored 地區 from another chip is likewise ignored.
		{1, "variety", "", map[string]string{"area": "法國"},
			"https://gimyai.tw/explore/29-----------.html"},
		// Search page 1 submits the site form shape (?wd=,
		// 14 empty fields); page 2+ pages in the actor-link
		// field shape (page field filled).
		{1, "", "範例", nil,
			"https://gimyai.tw/find/-------------.html?wd=%E7%AF%84%E4%BE%8B"},
		{2, "", "eb", nil, "https://gimyai.tw/find/-eb---------2---.html"},
		{1, "", "a-b", nil,
			"https://gimyai.tw/find/-------------.html?wd=a-b"},
	}
	for _, tc := range cases {
		urls := generalNewCatalogURLs(sourceGimyAI, tc.page, tc.category,
			tc.query, tc.filters)
		// The evidenced shape is always first; search carries
		// MacCMS-conventional fallback shapes after it (a shape
		// whose cards do not match the query is rejected).
		if len(urls) == 0 || urls[0] != tc.want ||
			(tc.query == "" && len(urls) != 1) {
			t.Fatalf("gimy urls page=%d category=%q query=%q filters=%v = %v, want first %q",
				tc.page, tc.category, tc.query, tc.filters, urls, tc.want)
		}
	}
}

func TestParseGimyCards(t *testing.T) {
	body := `<section><h2>熱播推薦</h2><div class="rail__track">
<a class="poster" href="/detail/111.html"><img src="https://imgs.example/rail.jpg">
<span class="poster__status">更新至第9集</span>
<span class="poster__title">推薦不該入列</span></a></div></section>
<main>
<a class="poster" href="/detail/256503.html"><img src="https://imgs.example/a.jpg">
<span class="poster__status">更新第24集</span>
<span class="poster__title">範例陸劇</span><span>陸劇 · 2026</span></a>
<a class="poster" href="/detail/256504.html"><img data-src="https://imgs.example/b.webp">
<span class="poster__status">35集全</span>
<span class="poster__title">範例短劇</span></a>
<a class="poster" href="/detail/256503.html"><span class="poster__title">重複卡</span></a>
<a class="poster" href="/genre/13.html"><span class="poster__title">陸劇</span></a>
</main>
<nav class="pager"><a rel="next" href="/explore/2------2---.html">下一頁</a></nav>`
	items := parseGeneralNewCards(sourceGimyAI, body, "tv")
	if len(items) != 2 {
		t.Fatalf("gimy cards = %+v", items)
	}
	if items[0].ID != "gimyai:256503" || items[0].Title != "範例陸劇" ||
		items[0].Cover != "https://imgs.example/a.jpg" ||
		items[0].CategoryName != "電視劇" || items[0].EpisodeCount != 24 {
		t.Fatalf("gimy card 0 = %+v", items[0])
	}
	if items[1].Title != "範例短劇" || items[1].EpisodeCount != 35 ||
		items[1].Cover != "https://imgs.example/b.webp" {
		t.Fatalf("gimy card 1 = %+v", items[1])
	}
	// Search/全部 cards take the category from their own type word.
	search := parseGeneralNewCards(sourceGimyAI, body, "")
	if len(search) != 2 || search[0].CategoryName != "電視劇" {
		t.Fatalf("gimy search cards = %+v", search)
	}
	if !gimyHasNextPage(body, 1) {
		t.Fatal("gimy pager rel=next missed")
	}
	if gimyHasNextPage(`<main><a class="poster" href="/detail/1.html"></a></main>`, 1) {
		t.Fatal("gimy page without pager must not claim more")
	}
	if !gimyHasNextPage(`<a href="/find/-eb---------2---.html">2</a>`, 1) {
		t.Fatal("gimy find next page missed")
	}
}

func TestParseGimyDetailLinesAndCast(t *testing.T) {
	body := `<html><head><title>範例劇線上看 - Gimy 劇迷</title>
<meta property="og:image" content="https://imgs.example/og.jpg"></head><body>
<nav class="crumb"><a href="/genre/2.html">電視劇</a>
<a href="/genre/13.html">陸劇</a></nav>
<h1 class="detail__title">範例劇</h1>
<div class="detail__poster"><img src="https://imgs.example/poster.jpg"></div>
<div class="detail__meta">
<div><span class="k">狀態</span>更新至第3集</div>
<div><span class="k">類別</span><a href="/genre/13.html">陸劇</a> 2026</div>
<div><span class="k">地區</span>中國大陸</div>
<div><span class="k">主演</span><a>演員甲</a><a>演員乙</a></div>
</div>
<p data-desc>範例簡介文字</p>
<h3 class="route-title">優質雲</h3>
<div class="episodes-route">
<a class="ep" href="/play/256503-1-1.html">第01集</a>
<a class="ep" href="/play/256503-1-2.html">第02集</a>
<a class="ep" href="/play/256503-1-3.html">第03集</a>
</div>
<h3 class="route-title">清晰雲</h3>
<div class="episodes-route">
<a class="ep" href="/play/256503-2-1.html">第1集</a>
<a class="ep" href="/play/256503-2-2.html">第2集</a>
</div>
<h3 class="route-title">備用線路</h3>
<div class="episodes-route">
<a class="ep" href="/play/256503-3-1.html">第1集</a>
<a class="ep" href="/play/256503-3-2.html">第2集</a>
<a class="ep" href="/play/256503-3-3.html">第3集</a>
<a class="ep" href="/play/256503-3-4.html">第4集</a>
</div>
<div class="rail__track">
<a class="poster" href="/detail/999.html">
<span class="poster__title">推薦作品</span></a></div>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceGimyAI, "256503",
		body, "https://gimyai.tw/detail/256503.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "範例劇" || drama.Cover != "https://imgs.example/poster.jpg" ||
		drama.CategoryName != "電視劇" || drama.Desc != "範例簡介文字" ||
		drama.OnlineDate != "2026" || drama.ReleaseStatus != "ongoing" {
		t.Fatalf("gimy drama = %+v", drama)
	}
	foundCast := false
	for _, tag := range drama.Tags {
		if tag == "主演：演員甲/演員乙" {
			foundCast = true
		}
	}
	if !foundCast {
		t.Fatalf("gimy site cast tag missing: %v", drama.Tags)
	}
	// Suspect line （備用線路） is variant-only even though it
	// lists more episodes: it never extends the list (no 第4集）
	// and never becomes canonical, but backs up listed episodes
	// in case it is a direct route under a 線路 name (Chen
	// #2985: some titles play, some do not). 清晰雲 likewise is
	// a variant route, not extra episodes.
	if len(chapters) != 3 {
		t.Fatalf("gimy chapters = %+v", chapters)
	}
	if chapters[0].PlayLine != "優質雲" ||
		len(chapters[0].PlaybackVariants) != 2 ||
		!strings.Contains(chapters[0].PlaybackVariants[0], "/play/256503-2-1.html") ||
		!strings.Contains(chapters[0].PlaybackVariants[1], "/play/256503-3-1.html") {
		t.Fatalf("gimy chapter line/variants = %+v", chapters[0])
	}
	if len(chapters[2].PlaybackVariants) != 1 ||
		!strings.Contains(chapters[2].PlaybackVariants[0], "/play/256503-3-3.html") {
		t.Fatalf("gimy chapter 3 variants = %+v", chapters[2])
	}
}

func TestParseGimyDetailMovieAndDateVariety(t *testing.T) {
	movie := `<h1 class="detail__title">範例電影</h1>
<nav class="crumb"><a href="/genre/1.html">電影</a></nav>
<h3 class="route-title">優質雲</h3>
<div class="episodes-route"><a class="ep" href="/play/100-1-1.html">HD</a></div>
<h3 class="route-title">清晰雲</h3>
<div class="episodes-route"><a class="ep" href="/play/100-2-1.html">全集</a></div>`
	drama, chapters, err := parseGeneralNewDetail(sourceGimyAI, "100",
		movie, "https://gimyai.tw/detail/100.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.CategoryName != "電影" || len(chapters) != 1 ||
		chapters[0].Title != "正片" || len(chapters[0].PlaybackVariants) != 1 {
		t.Fatalf("gimy movie = %+v chapters=%+v", drama, chapters)
	}

	// Date-named variety: lines name episodes differently and no
	// line has them all; the union is oldest-first.
	variety := `<h1 class="detail__title">範例綜藝</h1>
<nav class="crumb"><a href="/genre/29.html">綜藝</a></nav>
<h3 class="route-title">優質雲</h3>
<div class="episodes-route">
<a class="ep" href="/play/200-1-1.html">20260103期</a>
<a class="ep" href="/play/200-1-2.html">20260117期</a>
</div>
<h3 class="route-title">高速雲</h3>
<div class="episodes-route">
<a class="ep" href="/play/200-2-1.html">第20260110期</a>
<a class="ep" href="/play/200-2-2.html">20260117期</a>
</div>`
	_, chapters, err = parseGeneralNewDetail(sourceGimyAI, "200",
		variety, "https://gimyai.tw/detail/200.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 3 ||
		!strings.Contains(chapters[0].Title, "20260103") ||
		!strings.Contains(chapters[1].Title, "20260110") ||
		!strings.Contains(chapters[2].Title, "20260117") ||
		len(chapters[2].PlaybackVariants) != 1 {
		t.Fatalf("gimy variety chapters = %+v", chapters)
	}
}

func TestGimyDetailShellFailsFormally(t *testing.T) {
	if _, _, err := parseGeneralNewDetail(sourceGimyAI, "256503",
		`<html><head><title>Gimy 劇迷</title></head><body><div id="app"></div></body></html>`,
		"https://gimyai.tw/detail/256503.html"); err == nil {
		t.Fatal("gimy shell detail must fail formally")
	}
	// player_aaaa direct m3u8 harvesting (the …雲 lines).
	body := `<script>var player_aaaa={"url":"https:\/\/cdn.example\/vod\/index.m3u8","encrypt":0,"trysee":0,"points":0};var player_data={}</script>`
	candidates := generalNewMediaCandidates(body,
		"https://gimyai.tw/play/256503-1-1.html")
	if len(candidates) == 0 ||
		candidates[0] != "https://cdn.example/vod/index.m3u8" {
		t.Fatalf("gimy media candidates = %v", candidates)
	}
}

func TestGimyPlayerStreamURL(t *testing.T) {
	page := "https://gimyai.tw/play/256503-1-1.html"
	// Direct line: player_aaaa.url is the stream; url_next (next
	// episode) and unrelated page m3u8s never substitute.
	body := `<script>var player_aaaa={"flag":"play","encrypt":0,"trysee":0,"points":0,"link":"\/play\/256503-1-1.html","link_next":"\/play\/256503-1-2.html","url":"https:\/\/cdn.example\/vod\/ep1\/index.m3u8","url_next":"https:\/\/cdn.example\/vod\/ep2\/index.m3u8","from":"youzhi","server":"no","id":"256503","sid":1,"nid":1}</script>
<script>var ad="https://ads.example/pre.m3u8"</script>`
	if got := gimyPlayerStreamURL(body, page); got != "https://cdn.example/vod/ep1/index.m3u8" {
		t.Fatalf("player stream = %q", got)
	}
	// encrypt=1 percent, encrypt=2 base64(+percent) readings.
	encoded := `<script>var player_aaaa={"url":"https%3A%2F%2Fcdn.example%2Fjn%2Findex.m3u8","encrypt":1}</script>`
	if got := gimyPlayerStreamURL(encoded, page); got != "https://cdn.example/jn/index.m3u8" {
		t.Fatalf("percent player stream = %q", got)
	}
	encoded = `<script>var player_aaaa={"url":"aHR0cHM6Ly9jZG4uZXhhbXBsZS9qbi9tb3ZpZS5tcDQ=","encrypt":"2"}</script>`
	if got := gimyPlayerStreamURL(encoded, page); got != "https://cdn.example/jn/movie.mp4" {
		t.Fatalf("base64 player stream = %q", got)
	}
	// Parser line: url is a code/page, never a direct stream, and
	// a page m3u8 elsewhere must not pose as this episode.
	parser := `<script>var player_aaaa={"url":"https://jx.example/?url=abc123","encrypt":0,"from":"parse"}</script>
<script>var ad="https://ads.example/pre.m3u8"</script>`
	if got := gimyPlayerStreamURL(parser, page); got != "" {
		t.Fatalf("parser url accepted as stream: %q", got)
	}
	if !gimyHasPlayerConfig(parser) || gimyHasPlayerConfig(`<p>沒有播放器</p>`) {
		t.Fatal("player config detection wrong")
	}
	if got := gimyPlayerStreamURL(`<p>沒有播放器</p>`, page); got != "" {
		t.Fatalf("stream without player config = %q", got)
	}
}

// Playback resolves every direct line up front: a primary line
// whose playlist refuses falls to the next line inside prepare,
// and when the primary works the other line still rides as a
// media variant for segment-time fallback (Chen 2026-12-21:
// gimyai播放失敗 with catalog/detail working).
func TestResolveGimyMediaAcrossLines(t *testing.T) {
	playlist := "#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:5,\nseg1.ts\n#EXT-X-ENDLIST\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/play/"):
			line := strings.Split(strings.TrimSuffix(r.URL.Path, ".html"), "-")[1]
			fmt.Fprintf(w, `<script>var player_aaaa={"url":"http://%s/cdn/line%s/index.m3u8","encrypt":0,"url_next":"http://%s/cdn/next/index.m3u8"}</script>`,
				r.Host, line, r.Host)
		case r.URL.Path == "/cdn/line1/index.m3u8":
			// Primary line refuses the playlist outright.
			http.Error(w, "refused", http.StatusForbidden)
		case strings.HasPrefix(r.URL.Path, "/cdn/"):
			fmt.Fprint(w, playlist)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	original := gimyAIBaseURL
	gimyAIBaseURL = server.URL
	defer func() { gimyAIBaseURL = original }()

	downloader := &Downloader{client: server.Client(), cfg: defaultConfig(),
		providerHosts: map[string]string{}, limiter: newRequestLimiter(3, 0)}
	task := Task{
		DramaID: "gimyai:256503",
		Chapter: Chapter{
			ID: "gimyai:256503:1", Source: sourceGimyAI, Title: "第01集",
			PlayLine:         "優質雲",
			PageURL:          server.URL + "/play/256503-1-1.html",
			PlaybackVariants: []string{server.URL + "/play/256503-2-1.html"},
		},
	}
	media, err := downloader.resolveGeneralNewMedia(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(media.URL, "/cdn/line2/index.m3u8") {
		t.Fatalf("media = %q, want line2 after line1 refusal", media.URL)
	}
	if strings.Contains(media.URL, "next") {
		t.Fatalf("url_next leaked into playback: %q", media.URL)
	}
	for _, variant := range media.Variants {
		if strings.Contains(variant.URL, "/cdn/next/") {
			t.Fatalf("url_next leaked into variants: %+v", media.Variants)
		}
	}
}

// Distinct lines switch before Referer readings: when the
// primary line's play-page Referer is refused, the next line
// plays first and the primary's root-referer reading still rides
// as a later variant (Chen 2026-12-21: 自動換下一條線路）.
func TestResolveGimyMediaVariantsAndRootReferer(t *testing.T) {
	playlist := "#EXTM3U\n#EXTINF:5,\nseg1.ts\n#EXT-X-ENDLIST\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/play/"):
			line := strings.Split(strings.TrimSuffix(r.URL.Path, ".html"), "-")[1]
			fmt.Fprintf(w, `<script>var player_aaaa={"url":"http://%s/cdn/line%s/index.m3u8","encrypt":0}</script>`,
				r.Host, line)
		case r.URL.Path == "/cdn/line1/index.m3u8":
			if strings.Contains(r.Header.Get("Referer"), "/play/") {
				http.Error(w, "bad referer", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, playlist)
		case strings.HasPrefix(r.URL.Path, "/cdn/"):
			fmt.Fprint(w, playlist)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	original := gimyAIBaseURL
	gimyAIBaseURL = server.URL
	defer func() { gimyAIBaseURL = original }()

	downloader := &Downloader{client: server.Client(), cfg: defaultConfig(),
		providerHosts: map[string]string{}, limiter: newRequestLimiter(3, 0)}
	media, err := downloader.resolveGeneralNewMedia(context.Background(), Task{
		DramaID: "gimyai:256503",
		Chapter: Chapter{
			ID: "gimyai:256503:1", Source: sourceGimyAI, Title: "第01集",
			PageURL:          server.URL + "/play/256503-1-1.html",
			PlaybackVariants: []string{server.URL + "/play/256503-2-1.html"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(media.URL, "/cdn/line2/index.m3u8") {
		t.Fatalf("media = %q, want line2 after line1 referer refusal",
			media.URL)
	}
	foundLine1Root := false
	for _, variant := range media.Variants {
		if strings.Contains(variant.URL, "/cdn/line1/index.m3u8") &&
			variant.Referer == server.URL+"/" {
			foundLine1Root = true
		}
	}
	if !foundLine1Root {
		t.Fatalf("line1 root-referer route must ride as variant: %+v",
			media.Variants)
	}
}

// Chen 2026-12-22 (#2979): posters mismatched titles, the same
// title appeared twice with different posters/categories. Card
// identity (title/poster/detail id/category) must bind to the one
// anchor, lazy-load placeholders must not win, and same-title
// different-id works stay distinct with their own posters.
func TestParseGimyCardsIdentityBinding(t *testing.T) {
	body := `<main>
<a class="poster" href="/detail/301.html"><img src="https://imgs.example/placeholder.jpg" data-original="https://imgs.example/liaozhai-tv.jpg">
<span class="poster__status">更新至第9集</span>
<span class="poster__title">新聊齋</span><span>陸劇 · 2026</span></a>
<a class="poster" href="/detail/302.html"><img src="https://imgs.example/loading.gif" data-src="https://imgs.example/liaozhai-short.jpg">
<span class="poster__status">全40集</span>
<span class="poster__title">新聊齋</span><span>短劇 · 2026</span></a>
<a class="poster" href="/detail/303.html"><img src="https://imgs.example/logo.png">
<span class="poster__title">無海報劇</span><span>韓劇 · 2026</span></a>
</main>`
	items := parseGeneralNewCards(sourceGimyAI, body, "tv")
	if len(items) != 3 {
		t.Fatalf("gimy identity cards = %+v", items)
	}
	if items[0].ID != "gimyai:301" || items[0].Cover != "https://imgs.example/liaozhai-tv.jpg" ||
		items[0].CategoryName != "電視劇" {
		t.Fatalf("gimy card 301 = %+v", items[0])
	}
	// Same title, different id: own poster, own (subtype) category
	// even under the 電視劇 chip.
	if items[1].ID != "gimyai:302" || items[1].Cover != "https://imgs.example/liaozhai-short.jpg" ||
		items[1].CategoryName != "短劇" {
		t.Fatalf("gimy card 302 = %+v", items[1])
	}
	// Placeholder-only img yields no cover instead of logo artwork.
	if items[2].Cover != "" {
		t.Fatalf("gimy placeholder cover kept: %+v", items[2])
	}
	// Switching chips must not cross posters for the same id.
	short := parseGeneralNewCards(sourceGimyAI, `<main>
<a class="poster" href="/detail/302.html"><img data-src="https://imgs.example/liaozhai-short.jpg">
<span class="poster__title">新聊齋</span><span>短劇 · 2026</span></a></main>`, "short")
	if len(short) != 1 || short[0].Cover != items[1].Cover ||
		short[0].CategoryName != "短劇" {
		t.Fatalf("gimy short chip card = %+v", short)
	}
}

// A page-1 refresh replaces the gimyai listing wholesale: stale
// rows are not spliced back, chip rows never merge into the 全部
// aggregate, and a placeholder cover cannot overwrite a real one.
func TestGimyCatalogCacheDoesNotSpliceStale(t *testing.T) {
	engine := &nativeEngine{
		directory:     t.TempDir(),
		catalogs:      map[string][]nativeDrama{},
		catalogStates: map[string]nativeCatalogState{},
	}
	row := func(id, title, cover, category string) nativeDrama {
		return nativeDrama{
			ID: "gimyai:" + id, Source: sourceGimyAI, SourceID: id,
			Title: title, Cover: cover, Category: category,
		}
	}
	stale := nativeCatalogResult{Page: 1, HasMore: true, Items: []nativeDrama{
		row("301", "新聊齋", "https://imgs.example/old.jpg", "電視劇"),
		row("999", "舊目錄殘留", "https://imgs.example/stale.jpg", "電視劇"),
	}}
	if err := engine.saveCatalogCache("gimyai|tv", &stale); err != nil {
		t.Fatal(err)
	}
	fresh := nativeCatalogResult{Page: 1, HasMore: false, Items: []nativeDrama{
		row("301", "新聊齋", "https://imgs.example/placeholder.jpg", "電視劇"),
		row("302", "新聊齋", "https://imgs.example/short.jpg", "短劇"),
	}}
	if err := engine.saveCatalogCache("gimyai|tv", &fresh); err != nil {
		t.Fatal(err)
	}
	if len(fresh.Items) != 2 {
		t.Fatalf("gimy refresh spliced stale rows: %+v", fresh.Items)
	}
	for _, item := range fresh.Items {
		if item.ID == "gimyai:999" {
			t.Fatalf("stale row survived refresh: %+v", fresh.Items)
		}
	}
	if fresh.Items[0].Cover != "https://imgs.example/old.jpg" {
		t.Fatalf("placeholder overwrote real poster: %+v", fresh.Items[0])
	}
	if fresh.Items[1].Cover != "https://imgs.example/short.jpg" {
		t.Fatalf("same-title row lost own poster: %+v", fresh.Items[1])
	}
	if len(engine.catalogs["gimyai"]) != 0 {
		t.Fatalf("chip rows merged into 全部 aggregate: %+v", engine.catalogs["gimyai"])
	}
	if fresh.HasMore {
		t.Fatal("fresh page-1 HasMore must not inherit stale pagination")
	}
}

// Chen #2993: a failed gimyai catalog update must show the last
// complete listing — never splice the partial fetch into it and
// never discard it — and only a complete successful fetch
// replaces it wholesale.
func TestGimyCatalogUpdateFailureKeepsLastComplete(t *testing.T) {
	engine := &nativeEngine{
		directory:     t.TempDir(),
		catalogs:      map[string][]nativeDrama{},
		catalogStates: map[string]nativeCatalogState{},
	}
	row := func(id string) nativeDrama {
		return nativeDrama{
			ID: "gimyai:" + id, Source: sourceGimyAI, SourceID: id,
			Title: "作品" + id, Cover: "https://imgs.example/" + id + ".jpg",
			Category: "電視劇",
		}
	}
	complete := nativeCatalogResult{Page: 1, HasMore: true, Items: []nativeDrama{
		row("301"), row("302"),
	}}
	if err := engine.saveCatalogCache("gimyai|tv", &complete); err != nil {
		t.Fatal(err)
	}
	page2 := nativeCatalogResult{Page: 2, HasMore: false, Items: []nativeDrama{
		row("303"),
	}}
	if err := engine.saveCatalogCache("gimyai|tv", &page2); err != nil {
		t.Fatal(err)
	}
	updatedAt := engine.catalogStates["gimyai|tv"].UpdatedAt
	ids := func(items []nativeDrama) string {
		var out []string
		for _, item := range items {
			out = append(out, item.ID)
		}
		return strings.Join(out, ",")
	}
	// Partial fetch beside an error: last complete listing kept
	// exactly, partial row not spliced in, retryable warning.
	failed := nativeCatalogResult{Page: 1, Warning: "目錄讀取失敗", Items: []nativeDrama{
		row("999"),
	}}
	if err := engine.saveCatalogCache("gimyai|tv", &failed); err != nil {
		t.Fatal(err)
	}
	if ids(failed.Items) != "gimyai:301,gimyai:302,gimyai:303" ||
		ids(engine.catalogs["gimyai|tv"]) != "gimyai:301,gimyai:302,gimyai:303" {
		t.Fatalf("failed update spliced/discarded last catalog: %+v", failed.Items)
	}
	if failed.Warning == "" || !failed.HasMore || failed.Fresh ||
		failed.Page != 2 {
		t.Fatalf("failed update not retryable last-content: %+v", failed)
	}
	if !engine.catalogStates["gimyai|tv"].UpdatedAt.Equal(updatedAt) {
		t.Fatal("failed update refreshed catalog freshness")
	}
	// Empty results (with or without a warning) likewise keep it.
	for _, empty := range []nativeCatalogResult{
		{Page: 1, Warning: "目錄讀取失敗"},
		{Page: 1},
	} {
		result := empty
		if err := engine.saveCatalogCache("gimyai|tv", &result); err != nil {
			t.Fatal(err)
		}
		if ids(result.Items) != "gimyai:301,gimyai:302,gimyai:303" ||
			result.Warning == "" || !result.HasMore || result.Fresh {
			t.Fatalf("empty update discarded last catalog: %+v", result)
		}
	}
	// A complete successful fetch replaces wholesale: stale rows
	// gone, warning cleared, fresh again.
	fresh := nativeCatalogResult{Page: 1, HasMore: false, Items: []nativeDrama{
		row("401"),
	}}
	if err := engine.saveCatalogCache("gimyai|tv", &fresh); err != nil {
		t.Fatal(err)
	}
	if ids(fresh.Items) != "gimyai:401" ||
		ids(engine.catalogs["gimyai|tv"]) != "gimyai:401" ||
		fresh.Warning != "" || !fresh.Fresh {
		t.Fatalf("successful update did not replace wholesale: %+v", fresh)
	}
}

// Chen #2993 at the catalog entry point: a forced refresh whose
// fetch fails returns the last complete listing with a retryable
// warning; a filtered failure is never answered with the
// unfiltered listing, and with no last listing the formal error
// stands.
func TestGimyCatalogFailureReturnsLastComplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	original := gimyAIBaseURL
	gimyAIBaseURL = server.URL
	defer func() { gimyAIBaseURL = original }()

	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	engine.downloader.client = server.Client()
	engine.downloader.limiter = newRequestLimiter(3, 0)
	ctx := context.WithValue(context.Background(), providerTextAttemptsKey{}, 1)
	input := nativeInput{Source: sourceGimyAI, Category: "tv", Page: 1, Force: true}
	if _, err := engine.nativeCatalog(ctx, input); err == nil {
		t.Fatal("failure with no last catalog must stay a formal error")
	}
	complete := nativeCatalogResult{Page: 1, HasMore: false, Items: []nativeDrama{
		{ID: "gimyai:301", Source: sourceGimyAI, SourceID: "301",
			Title: "上次作品", Category: "電視劇"},
	}}
	if err := engine.saveCatalogCache("gimyai|tv", &complete); err != nil {
		t.Fatal(err)
	}
	result, err := engine.nativeCatalog(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || result.Items[0].ID != "gimyai:301" ||
		!strings.Contains(result.Warning, "上次內容") ||
		!strings.Contains(result.Warning, "可重試") ||
		result.Fresh || !result.HasMore {
		t.Fatalf("failed refresh did not return last complete: %+v", result)
	}
	filtered := input
	filtered.Filters = map[string]string{"area": "日本"}
	if _, err := engine.nativeCatalog(ctx, filtered); err == nil {
		t.Fatal("filtered failure must not splice the unfiltered catalog")
	}
}

// Chen #2993: automatic line switching ends in a formal error
// only after every line has failed.
func TestResolveGimyMediaAllLinesFailFormalError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/play/") {
			line := strings.Split(strings.TrimSuffix(r.URL.Path, ".html"), "-")[1]
			fmt.Fprintf(w, `<script>var player_aaaa={"url":"http://%s/cdn/line%s/index.m3u8","encrypt":0}</script>`, r.Host, line)
			return
		}
		http.Error(w, "refused", http.StatusForbidden)
	}))
	defer server.Close()
	original := gimyAIBaseURL
	gimyAIBaseURL = server.URL
	defer func() { gimyAIBaseURL = original }()

	downloader := &Downloader{client: server.Client(), cfg: defaultConfig(),
		providerHosts: map[string]string{}, limiter: newRequestLimiter(3, 0)}
	_, err := downloader.resolveGeneralNewMedia(context.Background(), Task{
		DramaID: "gimyai:256503",
		Chapter: Chapter{
			ID: "gimyai:256503:1", Source: sourceGimyAI, Title: "第01集",
			PageURL: server.URL + "/play/256503-1-1.html",
			PlaybackVariants: []string{
				"備用雲\t" + server.URL + "/play/256503-2-1.html",
			},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "播放解析失敗") {
		t.Fatalf("all lines failing must end in a formal error, got %v", err)
	}
}

// Chen #2985 shapes: a title whose only line is 線路-named, split
// episodes, JS-literal player_aaaa, stacked percent encoding, an
// embed-player line, and a parser line that must stay unused.
func TestGimySuspectOnlyLineAndSplitEpisodes(t *testing.T) {
	body := `<h1 class="detail__title">範例綜藝二</h1>
<nav class="crumb"><a href="/genre/29.html">綜藝</a></nav>
<h3 class="route-title">高速線路</h3>
<div class="episodes-route">
<a class="ep" href="/play/300-1-1.html">第01集上</a>
<a class="ep" href="/play/300-1-2.html">第01集下</a>
<a class="ep" href="/play/300-1-3.html">第02集</a>
</div>`
	_, chapters, err := parseGeneralNewDetail(sourceGimyAI, "300",
		body, "https://gimyai.tw/detail/300.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 3 || chapters[0].Title != "第01集上" ||
		chapters[1].Title != "第01集下" || chapters[2].Title != "第02集" {
		t.Fatalf("suspect-only chapters = %+v", chapters)
	}
}

func TestGimyPlayerConfigShapes(t *testing.T) {
	page := "https://gimyai.tw/play/300-1-1.html"
	// Stub mention before the real assignment; JS literal object.
	body := `<script>if (window.player_aaaa) {}</script>
<script>var player_aaaa={url:'https://cdn.example/ep1/index.m3u8',encrypt:0,url_next:'https://cdn.example/ep2/index.m3u8'};</script>`
	if got := gimyPlayerStreamURL(body, page); got != "https://cdn.example/ep1/index.m3u8" {
		t.Fatalf("js-literal stream = %q", got)
	}
	if shape := gimyPlayerShape(body, page); shape != "direct" {
		t.Fatalf("shape = %q", shape)
	}
	// Double percent-encoded encrypt=1.
	body = `<script>var player_aaaa={"url":"https%253A%252F%252Fcdn.example%252Fep1%252Findex.m3u8","encrypt":1}</script>`
	if got := gimyPlayerStreamURL(body, page); got != "https://cdn.example/ep1/index.m3u8" {
		t.Fatalf("double-encoded stream = %q", got)
	}
	// Embed player page: no direct stream, embed address bound.
	body = `<script>var player_aaaa={"url":"https://player.example/embed/abc123","encrypt":0}</script>`
	if got := gimyPlayerStreamURL(body, page); got != "" {
		t.Fatalf("embed accepted as stream: %q", got)
	}
	if got := gimyPlayerEmbedURL(body, page); got != "https://player.example/embed/abc123" {
		t.Fatalf("embed url = %q", got)
	}
	if shape := gimyPlayerShape(body, page); shape != "embed" {
		t.Fatalf("shape = %q", shape)
	}
	// Parser address: never followed.
	body = `<script>var player_aaaa={"url":"https://jx.example/?url=abc123","encrypt":0}</script>`
	if got := gimyPlayerEmbedURL(body, page); got != "" {
		t.Fatalf("parser embed followed: %q", got)
	}
	if shape := gimyPlayerShape(body, page); shape != "parser" {
		t.Fatalf("shape = %q", shape)
	}
	if shape := gimyPlayerShape(`<p>沒有播放器</p>`, page); shape != "no_config" {
		t.Fatalf("shape = %q", shape)
	}
}

// An embed-player line resolves through its own embed page; an
// unrelated iframe on a parser line must not pose as the stream.
func TestResolveGimyMediaEmbedLine(t *testing.T) {
	playlist := "#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:5,\nseg1.ts\n#EXT-X-ENDLIST\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/play/300-1-1.html":
			fmt.Fprintf(w, `<script>var player_aaaa={"url":"http://%s/embed/abc","encrypt":0}</script><iframe src="http://%s/ad.html"></iframe>`, r.Host, r.Host)
		case r.URL.Path == "/embed/abc":
			fmt.Fprintf(w, `<script>var v="http://%s/cdn/ep1/index.m3u8"</script>`, r.Host)
		case r.URL.Path == "/ad.html":
			fmt.Fprintf(w, `<script>var v="http://%s/cdn/ad/index.m3u8"</script>`, r.Host)
		case strings.HasPrefix(r.URL.Path, "/cdn/"):
			fmt.Fprint(w, playlist)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	original := gimyAIBaseURL
	gimyAIBaseURL = server.URL
	defer func() { gimyAIBaseURL = original }()

	downloader := &Downloader{client: server.Client(), cfg: defaultConfig(),
		providerHosts: map[string]string{}, limiter: newRequestLimiter(3, 0)}
	task := Task{
		DramaID: "gimyai:300",
		Chapter: Chapter{
			ID: "gimyai:300:1", Source: sourceGimyAI, Title: "第01集",
			PlayLine: "高速線路",
			PageURL:  server.URL + "/play/300-1-1.html",
		},
	}
	media, err := downloader.resolveGeneralNewMedia(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(media.URL, "/cdn/ep1/index.m3u8") {
		t.Fatalf("media = %q, want embed-bound stream", media.URL)
	}
}

// Season chips from the detail page's own rails plus bare
// trailing season numbers, without depending on search.
func TestGimySeasonsFromDetailCandidates(t *testing.T) {
	body := `<h1 class="detail__title">拜託了冰箱2</h1>
<div class="rail__track">
<a class="poster" href="/detail/401.html"><img src="https://imgs.example/a.jpg">
<span class="poster__status">更新至第10期</span>
<span class="poster__title">拜託了冰箱</span><span>綜藝 · 2024</span></a>
<a class="poster" href="/detail/402.html"><img src="https://imgs.example/b.jpg">
<span class="poster__status">更新至第3期</span>
<span class="poster__title">拜託了冰箱2</span><span>綜藝 · 2026</span></a>
<a class="poster" href="/detail/403.html"><img src="https://imgs.example/c.jpg">
<span class="poster__title">拜託了冰箱番外篇</span></a>
<a class="poster" href="/detail/404.html"><img src="https://imgs.example/d.jpg">
<span class="poster__title">其他綜藝2</span></a>
</div>`
	seeds := parseGimyDetailSeriesCandidates(body)
	if len(seeds) != 4 {
		t.Fatalf("detail candidates = %+v", seeds)
	}
	current := nativeDrama{
		ID: "gimyai:402", Source: sourceGimyAI, SourceID: "402",
		Title: "拜託了冰箱2", Category: "綜藝",
	}
	search := func(ctx context.Context, page int, query string) ([]Drama, bool, error) {
		return nil, false, fmt.Errorf("search unavailable")
	}
	count := func(ctx context.Context, item Drama) (int, error) { return 0, nil }
	seasons, err := fetchGenericSeriesSeasonsMode(
		context.Background(), current, search, count, true, nil, seeds...)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 2 || seasons[0].Number != 1 ||
		seasons[0].Drama.ID != "gimyai:401" || seasons[1].Number != 2 ||
		seasons[1].Drama.ID != "gimyai:402" {
		t.Fatalf("gimy seasons = %+v", seasons)
	}
	// 第N季 form still works from seeds, most complete single
	// record wins a duplicate season.
	body = `<div class="rail__track">
<a class="poster" href="/detail/501.html"><span class="poster__status">全26集</span>
<span class="poster__title">誅仙第三季</span></a>
<a class="poster" href="/detail/502.html"><span class="poster__status">更新第53集</span>
<span class="poster__title">誅仙第四季</span></a>
<a class="poster" href="/detail/503.html"><span class="poster__status">更新第10集</span>
<span class="poster__title">誅仙第四季</span></a>
</div>`
	current = nativeDrama{
		ID: "gimyai:502", Source: sourceGimyAI, SourceID: "502",
		Title: "誅仙第四季", Category: "動漫",
	}
	seasons, err = fetchGenericSeriesSeasonsMode(
		context.Background(), current, search, count, true, nil,
		parseGimyDetailSeriesCandidates(body)...)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 2 || seasons[0].Number != 3 ||
		seasons[1].Number != 4 || seasons[1].Drama.ID != "gimyai:502" {
		t.Fatalf("gimy numbered seasons = %+v", seasons)
	}
}

// Chen: 《快樂老家第二季》 poster opened 《東張西望》粵語 — card
// identity spliced in cache and the detail was never verified
// against the card. Title identity now binds card to detail;
// language tails and 第N季 numerals are the same work, another
// title never is.
func TestGimyTitlesMatchIdentity(t *testing.T) {
	for _, pair := range [][2]string{
		{"快樂老家第二季", "快樂老家第2季"},
		{"快樂老家第二季", "快樂老家第二季粵語"},
		{"東張西望", "東張西望粵語"},
		{"快樂老家", "快乐老家"},
		{"原名/譯名", "譯名"},
		// Canonical card vs site-alias detail page (Chen
		// 2027-01-01: gimyai 信號2 identity-mismatch).
		{"信號2", "第二個訊號"},
		{"信號2", "訊號2"},
		{"第二個訊號", "第二个信号"},
		{"飢餓遊戲：黎明收割", "飢餓遊戲收穫日出"},
		{"", "東張西望"},
	} {
		if !gimyTitlesMatch(pair[0], pair[1]) {
			t.Fatalf("same work rejected: %q vs %q", pair[0], pair[1])
		}
	}
	for _, pair := range [][2]string{
		{"快樂老家第二季", "東張西望粵語"},
		{"快樂老家第二季", "快樂老家第一季"},
		{"快樂老家", "快樂老家第二季"},
		{"信號2", "東張西望粵語"},
		{"信號", "訊號"}, // tvOnly alias never proves identity
	} {
		if gimyTitlesMatch(pair[0], pair[1]) {
			t.Fatalf("different works matched: %q vs %q", pair[0], pair[1])
		}
	}
}

// Plain-text 主演 rows (no actor anchors) and nested meta rows
// still yield the site cast; 演員 key counts too.
func TestParseGimyDetailPlainTextCast(t *testing.T) {
	body := `<h1 class="detail__title">快樂老家第二季</h1>
<nav><a href="/genre/2.html">電視劇</a></nav>
<div class="detail__meta"><dl>
<div><span class="k">演員</span>甲演員、乙演員 / 丙演員</div>
<div><span class="k">狀態</span>更新至第5集</div>
</dl></div>
<h3 class="route-title">優質雲</h3>
<div class="episodes-route"><a href="/play/700-1-1.html">第01集</a></div>`
	drama, _, err := parseGeneralNewDetail(sourceGimyAI, "700",
		body, "https://gimyai.tw/detail/700.html")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tag := range drama.Tags {
		if tag == "主演：甲演員/乙演員/丙演員" {
			found = true
		}
	}
	if !found {
		t.Fatalf("plain-text site cast missing: %v", drama.Tags)
	}
}

// Season integration: language tails after 第N季 and on the
// unnumbered first season classify as one series, and detail
// rail candidates are collected even beside a non-rail grid.
func TestGimySeasonsLanguageSuffixAndRails(t *testing.T) {
	body := `<main><a class="poster" href="/detail/900.html">
<span class="poster__title">無關作品</span></a></main>
<div class="rail__track">
<a class="poster" href="/detail/801.html"><span class="poster__status">全20集</span>
<span class="poster__title">快樂老家粵語</span><span>港劇 · 2024</span></a>
<a class="poster" href="/detail/802.html"><span class="poster__status">更新至第5集</span>
<span class="poster__title">快樂老家第二季粵語</span><span>港劇 · 2026</span></a>
<a class="poster" href="/detail/803.html"><span class="poster__title">東張西望粵語</span></a>
</div>`
	seeds := parseGimyDetailSeriesCandidates(body)
	if len(seeds) != 4 {
		t.Fatalf("detail candidates must include rails: %+v", seeds)
	}
	current := nativeDrama{
		ID: "gimyai:802", Source: sourceGimyAI, SourceID: "802",
		Title: "快樂老家第二季粵語", Category: "電視劇",
	}
	search := func(ctx context.Context, page int, query string) ([]Drama, bool, error) {
		return nil, false, fmt.Errorf("search unavailable")
	}
	count := func(ctx context.Context, item Drama) (int, error) { return 0, nil }
	seasons, err := fetchGenericSeriesSeasonsMode(
		context.Background(), current, search, count, true, nil, seeds...)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 2 || seasons[0].Number != 1 ||
		seasons[0].Drama.ID != "gimyai:801" || seasons[1].Number != 2 ||
		seasons[1].Drama.ID != "gimyai:802" {
		t.Fatalf("gimy suffix seasons = %+v", seasons)
	}
}

// gimyai joins the poster-bound rule: a fresh row's empty cover
// never refills the previous work's poster, and shared artwork
// across distinct cards is rejected for every card.
func TestGimyPosterBoundMergeAndSharedArtwork(t *testing.T) {
	previous := nativeDrama{
		ID: "gimyai:802", Source: sourceGimyAI, Title: "快樂老家第二季",
		Cover: "https://imgs.example/old.jpg",
	}
	fresh := nativeDrama{
		ID: "gimyai:802", Source: sourceGimyAI, Title: "快樂老家第二季",
	}
	if merged := mergeNativeDrama(previous, fresh); merged.Cover != "" ||
		len(merged.CoverCandidates) != 0 {
		t.Fatalf("stale gimyai poster resurrected: %+v", merged)
	}
	items := []nativeDrama{
		{ID: "gimyai:1", Source: sourceGimyAI, Title: "甲",
			Cover:           "https://imgs.example/shared.jpg",
			CoverCandidates: []string{"https://imgs.example/a.jpg"}},
		{ID: "gimyai:2", Source: sourceGimyAI, Title: "乙",
			Cover: "https://imgs.example/shared.jpg"},
	}
	bindNativeCovers(items)
	if items[0].Cover != "https://imgs.example/a.jpg" || items[1].Cover != "" {
		t.Fatalf("shared gimyai artwork not rejected: %+v", items)
	}
}

// Card status remarks carry the catalog episode count (Chen
// iOS 2026-12-23: every catalog card showed 共1集 while the
// detail page was correct). Shapes are the site's own,
// indexed 2026-12-23; no-count and date remarks stay 0.
func TestGimyRemarkEpisodeCounts(t *testing.T) {
	for remark, want := range map[string]int{
		"更新至第24集":       24,
		"更新第24集":        24,
		"更新至25集":        25,
		"全12集":          12,
		"全2期":           2,
		"35集全":          35,
		"第10集完結":        10,
		"更新至25":         25,
		"1集":            1,
		"更新至泄漏版06集":     6,
		"更新至第10期":       10,
		"已完結":           0,
		"HD":            0,
		"番外集全":          0,
		"全集完結":          0,
		"更新HD":          0,
		"正片":            0,
		"更新至20261127":   0,
		"更新至20261115期":  0,
		"更新至第20261108期": 0,
		"":              0,
	} {
		if got := gimyRemarkEpisodes(remark); got != want {
			t.Fatalf("gimyRemarkEpisodes(%q) = %d, want %d", remark, got, want)
		}
	}
	// The status is the card badge and the parsed count rides
	// the episode fields, including a no-count 已完結 card.
	body := `<main>
<a class="poster" href="/detail/301.html"><img src="https://imgs.example/a.jpg">
<span class="poster__status">更新至25集</span>
<span class="poster__title">範例劇</span><span>陸劇 · 2026</span></a>
<a class="poster" href="/detail/302.html"><img src="https://imgs.example/b.jpg">
<span class="poster__status">已完結</span>
<span class="poster__title">完結劇</span><span>陸劇 · 2026</span></a>
</main>`
	items := parseGeneralNewCards(sourceGimyAI, body, "tv")
	if len(items) != 2 || items[0].EpisodeCount != 25 ||
		items[0].Badge != "更新至25集" ||
		items[1].EpisodeCount != 0 || items[1].Badge != "已完結" {
		t.Fatalf("gimy remark cards = %+v", items)
	}
}

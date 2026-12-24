package core

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fixture tests for the 2026-12-20/21 general batch. Shapes come
// from the probe notes and live-site evidence; live
// catalog/playback stays pending Chen's device verification.

func TestGeneralNewCategories(t *testing.T) {
	// Chen 2026-12-20 screenshots: main categories only as chips,
	// subcategories live in 排序與篩選.
	want := map[string][]string{
		sourcePPNix: {"電影", "電視劇"},
	}
	for source, names := range want {
		categories := generalNewCategories(source)
		if len(categories) != len(names) {
			t.Fatalf("%s categories = %v", source, categories)
		}
		for index, name := range names {
			if categories[index].Name != name {
				t.Fatalf("%s category %d = %q, want %q", source, index, categories[index].Name, name)
			}
			if !validGeneralNewCategory(source, categories[index].ID) {
				t.Fatalf("%s category id %q invalid", source, categories[index].ID)
			}
		}
		if validGeneralNewCategory(source, "福利視頻") || validGeneralNewCategory(source, "bogus") ||
			validGeneralNewCategory(source, "熱門電影") || validGeneralNewCategory(source, "首頁") {
			t.Fatalf("%s accepted a non-menu category", source)
		}
		if !nativePrimarySource(source) || !isHuangguoProviderSource(source) ||
			!genericSeriesSeasonSource(source) || !tmdbCastEligibleSource(source) {
			t.Fatalf("%s not registered as a primary general source", source)
		}
	}
	engine := &nativeEngine{}
	categories, err := engine.nativeCategories(context.Background(), sourcePPNix, false)
	if err != nil || len(categories) != 3 || categories[0].Name != "全部" {
		t.Fatalf("ppnix categories = %v err=%v", categories, err)
	}
}

func TestDDMFDeletedRetired(t *testing.T) {
	// 蛋蛋魔法 deleted outright 2026-12-20 (Chen): no entry,
	// provider, search aggregation or authorization; old records
	// keep retired identity with a formal notice.
	if isGeneralNewSource(sourceDDMF) || nativePrimarySource(sourceDDMF) ||
		genericSeriesSeasonSource(sourceDDMF) || tmdbCastEligibleSource(sourceDDMF) {
		t.Fatal("ddmf must not be an active source")
	}
	if !retiredCatalogSource(sourceDDMF) {
		t.Fatal("ddmf must be retired for old records")
	}
	engine := &nativeEngine{}
	if _, err := engine.nativeCategories(context.Background(), sourceDDMF, false); err == nil ||
		!strings.Contains(err.Error(), "蛋蛋魔法") {
		t.Fatalf("ddmf categories err = %v", err)
	}
	if got := canonicalProviderSource("ddmf.net"); got != sourceDDMF {
		t.Fatalf("ddmf identity lost: %q", got)
	}
}

func TestGeneralNewCanonicalAliases(t *testing.T) {
	aliases := map[string]string{
		"www.ppnix.com": sourcePPNix, "lsjys11.com": sourceSA,
		"www.haopianwang.com": sourceHaopian, "juchangtv.cc": sourceJuchangTV,
	}
	for alias, want := range aliases {
		if got := canonicalProviderSource(alias); got != want {
			t.Fatalf("canonical %q = %q, want %q", alias, got, want)
		}
		if got := providerSourceForURL("https://" + alias + "/x"); got != want {
			t.Fatalf("host %q = %q, want %q", alias, got, want)
		}
	}
	if nativePrimarySource(sourceJisu) || !retiredCatalogSource(sourceJisu) {
		t.Fatal("jisuzhuiju must stay retired")
	}
}

func TestParsePPNixCards(t *testing.T) {
	body := `<a href="/tw/movie/abc123.html" title="範例電影"><img data-src="https://img.example/a.jpg" alt="範例電影"></a>
<a href="https://www.ppnix.com/tw/tv/xyz-9.html"><img src="/covers/b.jpg" alt="範例劇集"></a>
<a href="/tw/movie/"><img alt="電影"></a>`
	items := parseGeneralNewCards(sourcePPNix, body, "")
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].ID != "ppnix:movie/abc123" || items[0].Title != "範例電影" ||
		items[0].CategoryName != "電影" || items[0].Cover != "https://img.example/a.jpg" {
		t.Fatalf("movie card = %+v", items[0])
	}
	if items[1].ID != "ppnix:tv/xyz-9" || items[1].CategoryName != "電視劇" {
		t.Fatalf("tv card = %+v", items[1])
	}
	urls := generalNewCatalogURLs(sourcePPNix, 2, "movie", "", nil)
	if !strings.Contains(urls[0], "/tw/movie/") || !strings.Contains(urls[0], "2") {
		t.Fatalf("ppnix catalog urls = %v", urls)
	}
	// Site search route first: /tw/search/{keyword}--.html,
	// page empty on page 1 then 0-based; a hyphen in the
	// keyword stays one dash field.
	search := generalNewCatalogURLs(sourcePPNix, 1, "", "範例", nil)
	if len(search) < 1 ||
		search[0] != "https://www.ppnix.com/tw/search/%E7%AF%84%E4%BE%8B--.html" {
		t.Fatalf("ppnix search urls = %v", search)
	}
	search2 := generalNewCatalogURLs(sourcePPNix, 2, "", "a-b", nil)
	if len(search2) < 1 ||
		search2[0] != "https://www.ppnix.com/tw/search/a%2Db-1-.html" {
		t.Fatalf("ppnix search page2 urls = %v", search2)
	}
}

func TestSADeletedRetired(t *testing.T) {
	// SA影視 deleted outright 2026-12-21 (Chen): playback/posters
	// have no legitimate path, so no entry, provider, search
	// aggregation, authorization, TMDB cast or season lookup;
	// old records keep retired identity with a formal notice,
	// mirroring 蛋蛋魔法/好片嚴選.
	if isGeneralNewSource(sourceSA) || nativePrimarySource(sourceSA) ||
		genericSeriesSeasonSource(sourceSA) || tmdbCastEligibleSource(sourceSA) {
		t.Fatal("sa must not be an active source")
	}
	if !retiredCatalogSource(sourceSA) {
		t.Fatal("sa must be retired for old records")
	}
	engine := &nativeEngine{}
	if _, err := engine.nativeCategories(context.Background(), sourceSA, false); err == nil ||
		!strings.Contains(err.Error(), "SA影視已停止提供新目錄，僅保留舊紀錄相容性") {
		t.Fatalf("sa categories err = %v", err)
	}
	if got := canonicalProviderSource("lsjys11.com"); got != sourceSA {
		t.Fatalf("sa identity lost: %q", got)
	}
	if got := canonicalProviderSource("sa"); got != sourceSA {
		t.Fatalf("sa id identity lost: %q", got)
	}
	if urls := generalNewCatalogURLs(sourceSA, 1, "movie", "", nil); len(urls) != 0 {
		t.Fatalf("sa catalog urls must be gone: %v", urls)
	}
	if groups := generalNewFilterGroups(sourceSA, "movie"); len(groups) != 0 {
		t.Fatalf("sa filter groups must be gone: %+v", groups)
	}
	if validGeneralNewFilters(sourceSA, map[string]string{"tag_id": "33"}) {
		t.Fatal("sa filters must be gone")
	}
}

func TestJuchangTVDeletedRetired(t *testing.T) {
	// 劇場TV deleted outright 2026-12-21 (Chen: 速度慢，直接刪除）:
	// no entry, provider, search aggregation, authorization, TMDB
	// cast or season lookup; old favorites/history keep retired
	// identity with a formal notice, mirroring SA影視.
	if isGeneralNewSource(sourceJuchangTV) || nativePrimarySource(sourceJuchangTV) ||
		genericSeriesSeasonSource(sourceJuchangTV) || tmdbCastEligibleSource(sourceJuchangTV) {
		t.Fatal("juchangtv must not be an active source")
	}
	if !retiredCatalogSource(sourceJuchangTV) {
		t.Fatal("juchangtv must be retired for old records")
	}
	engine := &nativeEngine{}
	if _, err := engine.nativeCategories(context.Background(), sourceJuchangTV, false); err == nil ||
		!strings.Contains(err.Error(), "劇場TV已停止提供新目錄，僅保留舊紀錄相容性") {
		t.Fatalf("juchangtv categories err = %v", err)
	}
	if got := canonicalProviderSource("www.juchangtv.cc"); got != sourceJuchangTV {
		t.Fatalf("juchangtv identity lost: %q", got)
	}
	if got := canonicalProviderSource("juchangtv"); got != sourceJuchangTV {
		t.Fatalf("juchangtv id identity lost: %q", got)
	}
	if urls := generalNewCatalogURLs(sourceJuchangTV, 1, "movie", "", nil); len(urls) != 0 {
		t.Fatalf("juchangtv catalog urls must be gone: %v", urls)
	}
	if urls := generalNewCatalogURLs(sourceJuchangTV, 1, "", "範例", nil); len(urls) != 0 {
		t.Fatalf("juchangtv search urls must be gone: %v", urls)
	}
	if groups := generalNewFilterGroups(sourceJuchangTV, "movie"); len(groups) != 0 {
		t.Fatalf("juchangtv filter groups must be gone: %+v", groups)
	}
	if validGeneralNewFilters(sourceJuchangTV, map[string]string{"class": "动作"}) {
		t.Fatal("juchangtv filters must be gone")
	}
	if validGeneralNewID(sourceJuchangTV, "143670") ||
		generalNewDetailURL(sourceJuchangTV, "143670") != "" ||
		len(generalNewCategories(sourceJuchangTV)) != 0 {
		t.Fatal("juchangtv provider shapes must be gone")
	}
}

func TestKuboDeletedRetired(t *testing.T) {
	// 123Kubo deleted outright 2026-12-22 (Chen): no entry,
	// provider, search aggregation, authorization, verification
	// site, TMDB cast or season lookup; old favorites/history
	// keep retired identity with a formal notice, mirroring
	// 劇場TV. No eynytv or other replacement is added.
	if isGeneralNewSource(sourceKubo) || nativePrimarySource(sourceKubo) ||
		genericSeriesSeasonSource(sourceKubo) || tmdbCastEligibleSource(sourceKubo) {
		t.Fatal("123kubo must not be an active source")
	}
	if !retiredCatalogSource(sourceKubo) {
		t.Fatal("123kubo must be retired for old records")
	}
	if _, ok := verificationSiteFor(sourceKubo); ok {
		t.Fatal("123kubo verification site must be gone")
	}
	engine := &nativeEngine{}
	if _, err := engine.nativeCategories(context.Background(), sourceKubo, false); err == nil ||
		!strings.Contains(err.Error(), "123Kubo已停止提供新目錄，僅保留舊紀錄相容性") {
		t.Fatalf("123kubo categories err = %v", err)
	}
	if got := canonicalProviderSource("www.123kubo.net"); got != sourceKubo {
		t.Fatalf("123kubo identity lost: %q", got)
	}
	if got := canonicalProviderSource("123kubo"); got != sourceKubo {
		t.Fatalf("123kubo id identity lost: %q", got)
	}
	if urls := generalNewCatalogURLs(sourceKubo, 1, "movie", "", nil); len(urls) != 0 {
		t.Fatalf("123kubo catalog urls must be gone: %v", urls)
	}
	if urls := generalNewCatalogURLs(sourceKubo, 1, "", "範例", nil); len(urls) != 0 {
		t.Fatalf("123kubo search urls must be gone: %v", urls)
	}
	if groups := generalNewFilterGroups(sourceKubo, "movie"); len(groups) != 0 {
		t.Fatalf("123kubo filter groups must be gone: %+v", groups)
	}
	if validGeneralNewFilters(sourceKubo, map[string]string{"type": "6"}) {
		t.Fatal("123kubo filters must be gone")
	}
	if validGeneralNewID(sourceKubo, "cmucxzwve00yppihrsjszd7zl") ||
		generalNewDetailURL(sourceKubo, "cmucxzwve00yppihrsjszd7zl") != "" ||
		len(generalNewCategories(sourceKubo)) != 0 {
		t.Fatal("123kubo provider shapes must be gone")
	}
}

func TestHaopianDeletedRetired(t *testing.T) {
	// 好片嚴選 deleted outright 2026-12-21 (Chen): no entry,
	// provider, search aggregation, authorization, TMDB cast or
	// season lookup; old records keep retired identity with a
	// formal notice, mirroring 蛋蛋魔法.
	if isGeneralNewSource(sourceHaopian) || nativePrimarySource(sourceHaopian) ||
		genericSeriesSeasonSource(sourceHaopian) || tmdbCastEligibleSource(sourceHaopian) {
		t.Fatal("haopian must not be an active source")
	}
	if !retiredCatalogSource(sourceHaopian) {
		t.Fatal("haopian must be retired for old records")
	}
	engine := &nativeEngine{}
	if _, err := engine.nativeCategories(context.Background(), sourceHaopian, false); err == nil ||
		!strings.Contains(err.Error(), "好片嚴選") {
		t.Fatalf("haopian categories err = %v", err)
	}
	if got := canonicalProviderSource("www.haopianwang.com"); got != sourceHaopian {
		t.Fatalf("haopian identity lost: %q", got)
	}
	if urls := generalNewCatalogURLs(sourceHaopian, 1, "movie", "", nil); len(urls) != 0 {
		t.Fatalf("haopian catalog urls must be gone: %v", urls)
	}
}

func TestGeneralNewFilterGroups(t *testing.T) {
	// Subcategories belong to 排序與篩選 (Chen 2026-12-20);
	// retired sources offer none.
	if groups := generalNewFilterGroups(sourceJuchangTV, "movie"); len(groups) != 0 {
		t.Fatalf("juchangtv filter groups must be gone: %+v", groups)
	}
	if groups := generalNewFilterGroups(sourceHaopian, "movie"); len(groups) != 0 {
		t.Fatalf("haopian filter groups must be gone: %+v", groups)
	}
	if validGeneralNewFilters(sourceHaopian, map[string]string{"type": "7"}) ||
		validGeneralNewFilters(sourceJuchangTV, map[string]string{"class": "动作"}) {
		t.Fatal("filter validation wrong")
	}
	if groups := generalNewFilterGroups(sourcePPNix, "movie"); len(groups) != 0 {
		t.Fatalf("ppnix native groups = %+v (WebView panel instead)", groups)
	}
}

func TestGeneralNewChaptersMacCMSLines(t *testing.T) {
	body := `<span>劇集</span>
<a href="/vodplay/105-1-1.html">第1集</a><a href="/vodplay/105-1-2.html">第2集</a>
<a href="/vodplay/105-2-1.html">第1集</a><a href="/vodplay/105-2-2.html">第2集</a>
<a href="/vodplay/999-1-1.html">別的作品</a>`
	chapters := parseGeneralNewChapters(sourcePPNix, "105", body,
		"https://www.ppnix.com/tw/tv/105.html")
	if len(chapters) != 2 {
		t.Fatalf("chapters = %+v", chapters)
	}
	if chapters[0].PlayLine != "線路1" || len(chapters[0].PlaybackVariants) != 1 ||
		!strings.Contains(chapters[0].PlaybackVariants[0], "vodplay/105-2-1") {
		t.Fatalf("chapter line/variants = %+v", chapters[0])
	}
}

// ppnix detail pages carry episodes only in the inline player
// data (infoid + m3u8 param list, verified live 2026-12-23);
// anchor harvesting collapsed every series to one chapter
// (Chen: ppnix 電視劇都只有1集）.
func TestPPNixInlineEpisodes(t *testing.T) {
	body := `<meta property="og:title" content="範例劇">` +
		`<script>classid=2;classurl='/tv/';infoid=8948;sub='|tw|';` +
		`m3u8=['1','2','3','12']</script>`
	drama, chapters, err := parseGeneralNewDetail(sourcePPNix, "tv/8948",
		body, "https://www.ppnix.com/tw/tv/8948.html")
	if err != nil || len(chapters) != 4 {
		t.Fatalf("chapters = %+v err=%v", chapters, err)
	}
	if drama.TotalEpisode != 4 || !drama.EpisodesVerified {
		t.Fatalf("drama episodes = %+v", drama)
	}
	if chapters[0].Title != "第1集" || chapters[3].Title != "第12集" ||
		chapters[1].VideoURL != "https://www.ppnix.com/info/m3u8/8948/2.m3u8" ||
		chapters[1].PageURL != chapters[1].VideoURL {
		t.Fatalf("chapter shape = %+v", chapters)
	}
	// Movie: single quality param stays one 正片 chapter.
	movie := `<meta property="og:title" content="範例電影">` +
		`<script>classid=1;classurl='/movie/';infoid=8984;sub='';m3u8=['1080P']</script>`
	_, chapters, err = parseGeneralNewDetail(sourcePPNix, "movie/8984",
		movie, "https://www.ppnix.com/tw/movie/8984.html")
	if err != nil || len(chapters) != 1 || chapters[0].Title != "正片" ||
		chapters[0].VideoURL != "https://www.ppnix.com/info/m3u8/8984/1080P.m3u8" {
		t.Fatalf("movie chapters = %+v err=%v", chapters, err)
	}
	// Identity binding: a spliced page (infoid of another work)
	// must not lend its episodes.
	spliced := `<meta property="og:title" content="範例劇">` +
		`<script>infoid=9999;m3u8=['1','2','3']</script>`
	_, chapters, err = parseGeneralNewDetail(sourcePPNix, "tv/8948",
		spliced, "https://www.ppnix.com/tw/tv/8948.html")
	if err != nil || len(chapters) != 1 {
		t.Fatalf("spliced chapters = %+v err=%v", chapters, err)
	}
}

func TestGeneralNewDetailSingleChapterFallback(t *testing.T) {
	body := `<meta property="og:title" content="範例電影"><p>電影</p>`
	_, chapters, err := parseGeneralNewDetail(sourcePPNix, "movie/abc123", body,
		"https://www.ppnix.com/tw/movie/abc123.html")
	if err != nil || len(chapters) != 1 || chapters[0].Title != "正片" {
		t.Fatalf("chapters = %+v err=%v", chapters, err)
	}
}

func TestGeneralNewMediaCandidates(t *testing.T) {
	body := `<script>var player_aaaa={"url":"https:\/\/cdn.example\/vod\/index.m3u8?token=1","from":"x"}</script>`
	candidates := generalNewMediaCandidates(body, "https://gimyai.tw/play/105-2-1.html")
	if len(candidates) == 0 || candidates[0] != "https://cdn.example/vod/index.m3u8?token=1" {
		t.Fatalf("maccms candidates = %v", candidates)
	}
	body = `<video src="/info/m3u8/abc123/xyz.m3u8"></video>`
	candidates = generalNewMediaCandidates(body, "https://www.ppnix.com/tw/movie/abc123.html")
	if len(candidates) == 0 || candidates[0] != "https://www.ppnix.com/info/m3u8/abc123/xyz.m3u8" {
		t.Fatalf("ppnix candidates = %v", candidates)
	}
	// Encoded MacCMS player URLs (percent and base64) resolve.
	encoded := `<script>var player_aaaa={"url":"https%3A%2F%2Fcdn.example%2Fjn%2Findex.m3u8","encrypt":1}</script>`
	if got := generalNewMediaCandidates(encoded, "https://gimyai.tw/play/105-2-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/index.m3u8" {
		t.Fatalf("percent-encoded player url = %v", got)
	}
	encoded = `<script>var player_aaaa={"url":"aHR0cHM6Ly9jZG4uZXhhbXBsZS9qbi9tb3ZpZS5tcDQ=","encrypt":2}</script>`
	if got := generalNewMediaCandidates(encoded, "https://gimyai.tw/play/105-2-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/movie.mp4" {
		t.Fatalf("base64 player url = %v", got)
	}
	if candidates := generalNewMediaCandidates(`<p>沒有串流</p>`, "https://gimyai.tw/play/1-2-1.html"); len(candidates) != 0 {
		t.Fatalf("empty candidates = %v", candidates)
	}
}

func TestGeneralNewSearchFilter(t *testing.T) {
	items := []Drama{{Title: "範例劇集"}, {Title: "完全無關"}}
	matched := generalNewFilterSearchItems(items, "範例")
	if len(matched) != 1 || matched[0].Title != "範例劇集" {
		t.Fatalf("matched = %+v", matched)
	}
}

func TestGeneralNewDetailShellFailsFormally(t *testing.T) {
	if _, _, err := parseGeneralNewDetail(sourceGimyAI, "105",
		`<html><head><title>gimyai劇迷</title></head><body><div id="app"></div></body></html>`,
		"https://gimyai.tw/detail/105.html"); err == nil {
		t.Fatal("shell detail must fail formally")
	}
}

func TestGeneralNewHasNextPage(t *testing.T) {
	// Sparse page 1: 17 works but a 下一頁 ?page=2 link —
	// pagination must continue.
	doc := `<ul class="ewave-page"><li class="active"><span>1</span></li>` +
		`<li><a href="/t/20/?page=2"><span>下一页</span></a></li></ul>`
	if !generalNewHasNextPage(doc, 1, 17) {
		t.Fatal("documentary page 1 with next link must have more")
	}
	// Sparse later page still linking onward.
	if !generalNewHasNextPage(`<a href="/t/1/?page=4">下一页</a>`, 3, 12) {
		t.Fatal("sparse page with next link must have more")
	}
	// Last page: pagination block, no next link, however full.
	last := `<ul class="ewave-page"><li><a href="/t/20/?page=2">上一页</a></li>` +
		`<li class="active"><span>3</span></li></ul>`
	if generalNewHasNextPage(last, 3, 24) {
		t.Fatal("last page must not claim more")
	}
	// ppnix dash pagination shape.
	if !generalNewHasNextPage(`<a href="/tw/movie/---2-.html">2</a>`, 1, 30) {
		t.Fatal("ppnix next page shape missed")
	}
	// No pagination markup at all: count fallback only.
	if generalNewHasNextPage(`<p>目錄</p>`, 1, 5) ||
		!generalNewHasNextPage(`<p>目錄</p>`, 1, 24) {
		t.Fatal("count fallback wrong")
	}
}

// The bounded fetch budget: one attempt, short timeout, so a
// stalled page fails over to the next shape/line in well under
// the old 12s x 3 + backoff.
func TestProviderTextBudgetOverride(t *testing.T) {
	var mu sync.Mutex
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		time.Sleep(2 * time.Second)
		fmt.Fprint(w, "late")
	}))
	defer server.Close()
	downloader := &Downloader{client: server.Client(), cfg: defaultConfig(),
		providerHosts: map[string]string{},
		limiter:       newRequestLimiter(3, 0)}
	ctx := context.WithValue(context.Background(), providerTextTimeoutKey{}, 200*time.Millisecond)
	ctx = context.WithValue(ctx, providerTextAttemptsKey{}, 1)
	started := time.Now()
	if _, err := downloader.fetchProviderText(ctx, server.URL+"/detail/1.html", server.URL+"/"); err == nil {
		t.Fatal("stalled page must error")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("budgeted fetch took %v", elapsed)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits != 1 {
		t.Fatalf("attempts = %d, want 1", hits)
	}
}

// Chen 2026-12-24: ppnix 電視劇 poster badge 「2026 8 / 30」
// denominator never reached the native card, so the catalog
// read 共1集 / no badge. The fraction denominator is the
// episode count and badges 共N集; a neighbour card's fraction
// must not bleed across the bounded chunk.
func TestParsePPNixFractionBadge(t *testing.T) {
	body := `<div><a href="/tw/tv/8945.html"><img src="/a.jpg" alt="範例劇"><span>2026 8 / 30</span></a><h3>範例劇</h3></div>` +
		`<div><a href="/tw/movie/111.html"><img src="/b.jpg" alt="範例電影"></a><h3>範例電影</h3></div>` +
		`<div><a href="/tw/tv/8946.html"><img src="/c.jpg" alt="另一部劇"><span>202612 / 12</span></a><h3>另一部劇</h3></div>`
	items := parseGeneralNewCards(sourcePPNix, body, "")
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].EpisodeCount != 30 || items[0].Badge != "共30集" {
		t.Fatalf("fraction card = %+v", items[0])
	}
	// Neighbour fraction does not bleed into the movie card.
	if items[1].EpisodeCount != 0 || items[1].Badge != "" {
		t.Fatalf("movie card bled badge = %+v", items[1])
	}
	// Fused year+current shape.
	if items[2].EpisodeCount != 12 || items[2].Badge != "共12集" {
		t.Fatalf("fused fraction card = %+v", items[2])
	}
	if got := ppnixFractionEpisodeCount(`<span>2026/8/30</span>`); got != 0 {
		t.Fatalf("date read as fraction: %d", got)
	}
	if got := ppnixFractionEpisodeCount(`<span>2026 31 / 30</span>`); got != 0 {
		t.Fatalf("current>total read as fraction: %d", got)
	}
}

// Cloudflare injects its JSD script into ordinary ppnix content
// pages (verified live 2026-12-24); that alone is not a
// verification wall. Real interstitials still fail formally.
func TestGeneralNewBlockedBodyJSDScript(t *testing.T) {
	content := `<html><head><title>電視劇 - PPnix</title></head><body>` +
		`<a href="/tw/tv/9440.html">無間警探 第四季</a>` +
		`<script>var u='/cdn-cgi/challenge-platform/scripts/jsd/main.js?ray=abc';</script>` +
		`</body></html>`
	if generalNewBlockedBody(content) {
		t.Fatal("content page with JSD script read as verification wall")
	}
	for name, body := range map[string]string{
		"just a moment": `<title>Just a moment...</title>` +
			`<script src="/cdn-cgi/challenge-platform/h/b/orchestrate/chl_page/v1"></script>`,
		"challenge path": `<script src="/cdn-cgi/challenge-platform/h/b/scripts/abc"></script>`,
		"verify human":   `<p>Verify you are human</p>`,
		"cn wall":        `<p>安全验证</p>`,
	} {
		if !generalNewBlockedBody(body) {
			t.Fatalf("%s wall not detected", name)
		}
	}
}

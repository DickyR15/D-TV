package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fixture tests for the 2026-12-20 general batch. Shapes come from
// the probe notes and the live-site evidence of 2026-12-20
// （劇場TV /v/ + /p/ routes);
// live catalog/playback stays pending Chen's device verification.

func TestGeneralNewCategories(t *testing.T) {
	// Chen 2026-12-20 screenshots: main categories only as chips,
	// subcategories live in 排序與篩選.
	want := map[string][]string{
		sourcePPNix:     {"電影", "電視劇"},
		sourceJuchangTV: {"電影", "電視劇", "綜藝", "動漫", "紀錄片"},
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
	// Legacy stored category ids normalize to the semantic ids.
	legacy := []struct{ source, in, out string }{
		{sourceJuchangTV, "1", "movie"}, {sourceJuchangTV, "20", "documentary"},
	}
	for _, tc := range legacy {
		if got := generalNewNormalizeCategory(tc.source, tc.in); got != tc.out {
			t.Fatalf("normalize %s %q = %q, want %q", tc.source, tc.in, got, tc.out)
		}
		if !validGeneralNewCategory(tc.source, tc.in) {
			t.Fatalf("legacy %s %q must stay valid", tc.source, tc.in)
		}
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
	search := generalNewCatalogURLs(sourcePPNix, 1, "", "範例", nil)
	if len(search) < 3 || !strings.Contains(search[0], "/tw/search?q=") {
		t.Fatalf("ppnix search urls = %v", search)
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

func TestParseJuchangCardsAndDetail(t *testing.T) {
	body := `<a href="/v/143670-fanliju.html" title="劇場範例劇">
<span class="ewave-img-wrapper" data-original="https://img.example/j1.jpg"></span></a>
<h3 class="vod-item-title"><a href="/v/143670-fanliju.html" title="劇場範例劇">劇場範例劇</a></h3>
<a href="/t/2/">電視劇</a>`
	items := parseGeneralNewCards(sourceJuchangTV, body, "tv")
	if len(items) != 1 || items[0].ID != "juchangtv:143670" ||
		items[0].Title != "劇場範例劇" || items[0].Cover != "https://img.example/j1.jpg" ||
		items[0].CategoryName != "電視劇" {
		t.Fatalf("juchang cards = %+v", items)
	}
	if !validGeneralNewID(sourceJuchangTV, "143670") ||
		validGeneralNewID(sourceJuchangTV, "movie") {
		t.Fatal("juchang id validation wrong")
	}
	if got := generalNewDetailURL(sourceJuchangTV, "143670"); got !=
		"https://www.juchangtv.cc/v/143670-v.html" {
		t.Fatalf("juchang detail url = %q", got)
	}
	if got := generalNewCatalogURLs(sourceJuchangTV, 2, "documentary", "", nil)[0]; got !=
		"https://www.juchangtv.cc/t/20/?page=2" {
		t.Fatalf("juchang catalog urls = %v", generalNewCatalogURLs(sourceJuchangTV, 2, "documentary", "", nil))
	}
	filtered := generalNewCatalogURLs(sourceJuchangTV, 1, "movie", "",
		map[string]string{"class": "动作", "by": "hits"})
	if !strings.Contains(filtered[0], "/t/1/s/?") ||
		!strings.Contains(filtered[0], "by=hits") {
		t.Fatalf("juchang filtered urls = %v", filtered)
	}
	// Detail: 观看《…》 title cleanup, /p/ episode routes grouped
	// by line with data-label line names.
	detail := `<html><head><title>观看《蚊子杯：最后一役》2026年美国电影免费资源 - 剧场tv</title>
<meta property="og:image" content="https://img.example/j1.jpg"></head><body>
<span>電影</span>
<button data-label="高清线路1">高清线路1</button>
<button data-label="高清线路2">高清线路2</button>
<a href="/p/143670-1-1.html">第1集</a><a href="/p/143670-1-2.html">第2集</a>
<a href="/p/143670-2-1.html">第1集</a><a href="/p/143670-2-2.html">第2集</a>
<a href="/p/999999-1-1.html">別的作品</a>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceJuchangTV, "143670",
		detail, "https://www.juchangtv.cc/v/143670-fanliju.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "蚊子杯：最后一役" || len(chapters) != 2 {
		t.Fatalf("juchang detail = %+v chapters=%+v", drama, chapters)
	}
	if chapters[0].PlayLine != "高清线路1" || len(chapters[0].PlaybackVariants) != 1 ||
		!strings.Contains(chapters[0].PlaybackVariants[0], "/p/143670-2-1.html") {
		t.Fatalf("juchang chapter line/variants = %+v", chapters[0])
	}
}

func TestGeneralNewFilterGroups(t *testing.T) {
	// Subcategories belong to 排序與篩選 (Chen 2026-12-20).
	if groups := generalNewFilterGroups(sourceJuchangTV, "movie"); len(groups) == 0 ||
		groups[0].ID != "class" {
		t.Fatalf("juchang filter groups = %+v", groups)
	}
	if groups := generalNewFilterGroups(sourceHaopian, "movie"); len(groups) != 0 {
		t.Fatalf("haopian filter groups must be gone: %+v", groups)
	}
	if validGeneralNewFilters(sourceHaopian, map[string]string{"type": "7"}) ||
		validGeneralNewFilters(sourceJuchangTV, map[string]string{"class": "不存在"}) {
		t.Fatal("filter validation wrong")
	}
	if groups := generalNewFilterGroups(sourcePPNix, "movie"); len(groups) != 0 {
		t.Fatalf("ppnix native groups = %+v (WebView panel instead)", groups)
	}
}

func TestGeneralNewDetailChaptersMacCMSLines(t *testing.T) {
	body := `<html><head><meta property="og:title" content="範例劇集 - 劇場TV">
<meta property="og:image" content="https://img.example/d.jpg">
<meta name="description" content="簡介文字"></head><body>
<span>劇集</span>
<a href="/vodplay/105-1-1.html">第1集</a><a href="/vodplay/105-1-2.html">第2集</a>
<a href="/vodplay/105-2-1.html">第1集</a><a href="/vodplay/105-2-2.html">第2集</a>
<a href="/vodplay/999-1-1.html">別的作品</a>
</body></html>`
	drama, chapters, err := parseGeneralNewDetail(sourceJuchangTV, "105", body,
		"https://www.juchangtv.cc/v/105-fanli.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "範例劇集" || drama.Cover != "https://img.example/d.jpg" {
		t.Fatalf("drama = %+v", drama)
	}
	if len(chapters) != 2 {
		t.Fatalf("chapters = %+v", chapters)
	}
	if chapters[0].PlayLine != "線路1" || len(chapters[0].PlaybackVariants) != 1 ||
		!strings.Contains(chapters[0].PlaybackVariants[0], "vodplay/105-2-1") {
		t.Fatalf("chapter line/variants = %+v", chapters[0])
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
	candidates := generalNewMediaCandidates(body, "https://www.juchangtv.cc/p/105-1-1.html")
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
	if got := generalNewMediaCandidates(encoded, "https://www.juchangtv.cc/p/105-1-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/index.m3u8" {
		t.Fatalf("percent-encoded player url = %v", got)
	}
	encoded = `<script>var player_aaaa={"url":"aHR0cHM6Ly9jZG4uZXhhbXBsZS9qbi9tb3ZpZS5tcDQ=","encrypt":2}</script>`
	if got := generalNewMediaCandidates(encoded, "https://www.juchangtv.cc/p/105-1-1.html"); len(got) == 0 ||
		got[0] != "https://cdn.example/jn/movie.mp4" {
		t.Fatalf("base64 player url = %v", got)
	}
	if candidates := generalNewMediaCandidates(`<p>沒有串流</p>`, "https://www.juchangtv.cc/p/1-1-1.html"); len(candidates) != 0 {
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
	if _, _, err := parseGeneralNewDetail(sourceJuchangTV, "105",
		`<html><head><title>劇場TV</title></head><body><div id="app"></div></body></html>`,
		"https://www.juchangtv.cc/v/105-fanli.html"); err == nil {
		t.Fatal("shell detail must fail formally")
	}
}

func TestGeneralNewHasNextPage(t *testing.T) {
	// 劇場TV 紀錄片 page 1: 17 works but a 下一頁 ?page=2 link
	// (live 2026-12-21) — pagination must continue.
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

// 劇場TV speed (Chen 2026-12-21: 詳情載入有點久、點擊播放很慢）:
// lines resolve in parallel with preference order preserved, a
// stalled line only gets the post-success grace, and total
// failure stays a formal error. The fake site delays every
// ticket/resolve POST by 250ms, so the old serial loop needed
// ~1.5s for three lines; parallel needs ~0.5s.
func TestResolveJuchangMediaParallelLines(t *testing.T) {
	var mu sync.Mutex
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		posts++
		mu.Unlock()
		time.Sleep(250 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/play/ticket") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			line := int(payload["line_id"].(float64))
			fmt.Fprintf(w, `{"data":{"token":"tok-%d"}}`, line)
			return
		}
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		token, _ := payload["token"].(string)
		fmt.Fprintf(w, `{"data":{"play_url":"https://cdn.example/%s/index.m3u8"}}`, token)
	}))
	defer server.Close()
	original := juchangTVBaseURL
	juchangTVBaseURL = server.URL
	defer func() { juchangTVBaseURL = original }()

	body := `<script data-play-catalog>{"vod_id":143670,"lines":[
		{"line_id":11,"source_vod_id":143670,"episodes":[{"url_id":101,"episode_no":1}]},
		{"line_id":12,"source_vod_id":143670,"episodes":[{"url_id":102,"episode_no":1}]},
		{"line_id":13,"source_vod_id":143670,"episodes":[{"url_id":103,"episode_no":1}]}
	]}</script>`
	downloader := &Downloader{client: server.Client(), cfg: defaultConfig()}
	started := time.Now()
	streams, err := downloader.resolveJuchangMedia(
		context.Background(), server.URL+"/p/143670-2-1.html", body)
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	// Preferred line (sid=2) first, then the rest in order.
	want := []string{
		"https://cdn.example/tok-12/index.m3u8",
		"https://cdn.example/tok-11/index.m3u8",
		"https://cdn.example/tok-13/index.m3u8",
	}
	if len(streams) != len(want) {
		t.Fatalf("streams = %v", streams)
	}
	for i := range want {
		if streams[i] != want[i] {
			t.Fatalf("streams = %v, want %v", streams, want)
		}
	}
	if elapsed > 1100*time.Millisecond {
		t.Fatalf("parallel resolve took %v (serial would be ~1.5s)", elapsed)
	}
	t.Logf("3 lines x 2 POST x 250ms resolved in %v", elapsed)
}

// A line that hangs must not hold playback once another line
// succeeded (grace), and when every line is refused the error
// stays formal.
func TestResolveJuchangMediaGraceAndFormalError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/play/ticket") {
			if int(payload["line_id"].(float64)) == 11 {
				// Stalled line; unblocks when the client gives up.
				select {
				case <-time.After(3 * time.Second):
				case <-r.Context().Done():
					return
				}
			}
			fmt.Fprint(w, `{"data":{"token":"tok"}}`)
			return
		}
		fmt.Fprint(w, `{"data":{"play_url":"https://cdn.example/ok/index.m3u8"}}`)
	}))
	defer server.Close()
	original := juchangTVBaseURL
	juchangTVBaseURL = server.URL
	defer func() { juchangTVBaseURL = original }()
	body := `<script data-play-catalog>{"vod_id":1,"lines":[
		{"line_id":11,"episodes":[{"url_id":101,"episode_no":1}]},
		{"line_id":12,"episodes":[{"url_id":102,"episode_no":1}]}
	]}</script>`
	downloader := &Downloader{client: server.Client(), cfg: defaultConfig()}
	started := time.Now()
	streams, err := downloader.resolveJuchangMedia(
		context.Background(), server.URL+"/p/1-1-1.html", body)
	if err != nil || len(streams) != 1 {
		t.Fatalf("streams=%v err=%v", streams, err)
	}
	if elapsed := time.Since(started); elapsed > 2500*time.Millisecond {
		t.Fatalf("stalled line held playback for %v", elapsed)
	}

	refused := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{}}`)
	}))
	defer refused.Close()
	juchangTVBaseURL = refused.URL
	downloader = &Downloader{client: refused.Client(), cfg: defaultConfig()}
	if _, err := downloader.resolveJuchangMedia(
		context.Background(), refused.URL+"/p/1-1-1.html", body); err == nil ||
		!strings.Contains(err.Error(), "票證被拒絕") {
		t.Fatalf("refused lines err = %v", err)
	}
}

// The bounded fetch budget: one attempt, short timeout, so a
// stalled 劇場TV page fails over to the next shape/line in
// well under the old 12s x 3 + backoff.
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
	if _, err := downloader.fetchProviderText(ctx, server.URL+"/v/1-v.html", server.URL+"/"); err == nil {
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
	if _, timeout, attempts := webProviderPreparePolicy(sourceJuchangTV); timeout != 8*time.Second || attempts != 1 {
		t.Fatalf("juchang prepare policy = %v/%d", timeout, attempts)
	}
}

// Detail parse cost for a long series (3 lines x 60 episodes in
// a ~200KB page): line labels are read once, not rescanned per
// episode link.
func BenchmarkParseJuchangDetailManyEpisodes(b *testing.B) {
	var body strings.Builder
	body.WriteString(`<html><head><title>观看《範例長劇》2026年 - 剧场tv</title></head><body>`)
	for line := 1; line <= 3; line++ {
		fmt.Fprintf(&body, `<button data-label="高清线路%d">高清线路%d</button>`, line, line)
		for episode := 1; episode <= 60; episode++ {
			fmt.Fprintf(&body, `<a href="/p/143670-%d-%d.html">第%d集</a>`, line, episode, episode)
		}
	}
	body.WriteString(strings.Repeat(`<div class="related">推薦作品卡片文字填充</div>`, 4000))
	body.WriteString(`</body></html>`)
	page := body.String()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_, chapters, err := parseGeneralNewDetail(
			sourceJuchangTV, "143670", page,
			"https://www.juchangtv.cc/v/143670-v.html")
		if err != nil || len(chapters) != 60 {
			b.Fatalf("chapters=%d err=%v", len(chapters), err)
		}
	}
}

package core

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Fixture tests for 楓林網 (maple), shapes probed live
// 2026-12-21. Live catalog/playback stays pending Chen's device
// verification.

func TestMapleCategoriesAndRegistration(t *testing.T) {
	categories := mapleCategories()
	want := []string{"電視劇", "電影", "綜藝", "動漫"}
	if len(categories) != len(want) {
		t.Fatalf("maple categories = %v", categories)
	}
	for index, name := range want {
		if categories[index].Name != name {
			t.Fatalf("maple category %d = %q, want %q",
				index, categories[index].Name, name)
		}
		if !validGeneralNewCategory(sourceMaple, categories[index].ID) {
			t.Fatalf("maple category id %q invalid", categories[index].ID)
		}
	}
	// 倫理片/首頁/最近更新 never chip on this general source.
	for _, bogus := range []string{"ethical", "倫理片", "首頁", "最近更新", "cn"} {
		if validGeneralNewCategory(sourceMaple, bogus) {
			t.Fatalf("maple accepted non-menu category %q", bogus)
		}
	}
	if !nativePrimarySource(sourceMaple) ||
		!isHuangguoProviderSource(sourceMaple) ||
		!genericSeriesSeasonSource(sourceMaple) ||
		!tmdbCastEligibleSource(sourceMaple) ||
		!isGeneralNewSource(sourceMaple) {
		t.Fatal("maple not registered as a primary general source")
	}
	if got := canonicalProviderSource("8maple.st"); got != sourceMaple {
		t.Fatalf("maple alias = %q", got)
	}
	if got := generalNewName(sourceMaple); got != "楓林網" {
		t.Fatalf("maple name = %q", got)
	}
	engine := &nativeEngine{}
	items, err := engine.nativeCategories(context.Background(), sourceMaple, false)
	if err != nil || len(items) != 5 || items[0].Name != "全部" ||
		items[1].Name != "電視劇" || items[4].Name != "動漫" {
		t.Fatalf("maple native categories = %v err=%v", items, err)
	}
}

func TestMapleFilterGroups(t *testing.T) {
	groups := mapleFilterGroups("tv")
	var ids []string
	for _, group := range groups {
		ids = append(ids, group.ID+":"+group.Name)
	}
	if strings.Join(ids, ",") != "type:類型,area:地區,year:年份,lang:語言,by:排序" {
		t.Fatalf("tv groups = %v", ids)
	}
	// 類型 options are the site subtypes in display order.
	var types []string
	for _, option := range groups[0].Options[1:] {
		types = append(types, option.ID+"="+option.Name)
	}
	if strings.Join(types, ",") !=
		"cn=陸劇,kr=韓劇,us=美劇,tw=台劇,jp=日劇,hk=港劇,taidrama=泰劇,etc=海外劇" {
		t.Fatalf("tv types = %v", types)
	}
	movie := mapleFilterGroups("movie")
	ids = ids[:0]
	for _, group := range movie {
		ids = append(ids, group.ID+":"+group.Name)
	}
	if strings.Join(ids, ",") !=
		"type:類型,class:劇情,area:地區,year:年份,lang:語言,by:排序" {
		t.Fatalf("movie groups = %v", ids)
	}
	// 動畫 never displays; the site words ride as values only.
	for _, category := range []string{"tv", "movie", "show", "anime", ""} {
		for _, group := range mapleFilterGroups(category) {
			for _, option := range group.Options {
				if strings.Contains(option.Name, "動畫") {
					t.Fatalf("%s %s option displays 動畫： %q",
						category, group.ID, option.Name)
				}
			}
		}
	}
	// 綜藝/動漫 have no 語言 row on the site.
	for _, category := range []string{"show", "anime"} {
		for _, group := range mapleFilterGroups(category) {
			if group.ID == "lang" {
				t.Fatalf("%s must not offer 語言", category)
			}
		}
	}
	if !validGeneralNewFilters(sourceMaple, map[string]string{
		"type": "cn", "area": "大陸", "year": "2026",
		"lang": "國語", "by": "hits", "class": "喜劇",
	}) {
		t.Fatal("valid maple filters rejected")
	}
	if validGeneralNewFilters(sourceMaple, map[string]string{
		"type": "ethical",
	}) {
		t.Fatal("倫理片 filter accepted")
	}
}

func TestMapleCatalogURLs(t *testing.T) {
	cases := []struct {
		page     int
		category string
		query    string
		filters  map[string]string
		want     string
	}{
		{1, "", "", nil, "https://8maple.st/"},
		{2, "", "", nil,
			"https://8maple.st/filter/tv--------2---.html"},
		{1, "tv", "", nil,
			"https://8maple.st/filter/tv-----------.html"},
		{1, "tv", "", map[string]string{"type": "cn"},
			"https://8maple.st/filter/cn-----------.html"},
		{3, "tv", "", map[string]string{
			"type": "cn", "area": "大陸", "by": "time",
			"lang": "國語", "year": "2026",
		}, "https://8maple.st/filter/cn-%E5%A4%A7%E9%99%B8-time--%E5%9C%8B%E8%AA%9E----3---2026.html"},
		{1, "movie", "", map[string]string{"class": "喜劇"},
			"https://8maple.st/filter/movie---%E5%96%9C%E5%8A%87--------.html"},
		// A stored selection from another chip is ignored.
		{1, "anime", "", map[string]string{"type": "cn", "lang": "國語"},
			"https://8maple.st/filter/anime-----------.html"},
		{1, "", "流光之下", nil,
			"https://8maple.st/search/-%E6%B5%81%E5%85%89%E4%B9%8B%E4%B8%8B------------.html"},
		{2, "", "流光之下", nil,
			"https://8maple.st/search/-%E6%B5%81%E5%85%89%E4%B9%8B%E4%B8%8B---------2---.html"},
	}
	for _, item := range cases {
		urls := mapleCatalogURLs(item.page, item.category, item.query, item.filters)
		if len(urls) == 0 || urls[0] != item.want {
			t.Fatalf("mapleCatalogURLs(%d,%q,%q,%v) = %v, want %q",
				item.page, item.category, item.query, item.filters,
				urls, item.want)
		}
	}
}

const mapleListFixture = `<ul class="myui-vodlist clearfix">
<li class="col-lg-6"><div class="myui-vodlist__box">
<a class="myui-vodlist__thumb lazyload" href="/video/JFYC.html" title="花朵盛開" data-original="https://cdn02.kolvod.com/upload/vod/a.jpg">
<span class="play hidden-xs"></span>
<span class="pic-text text-right">2026-12-21</span>
<span class="pic-text text-right">更新至61集</span></a>
<div class="myui-vodlist__detail"><h4 class="title"><a href="/video/JFYC.html" title="花朵盛開">花朵盛開</a></h4>
<p class="text text-muted">主演：石橋靜河</p></div></div></li>
<li class="col-lg-6"><div class="myui-vodlist__box">
<a class="myui-vodlist__thumb lazyload" href="/video/xxxx.html" title="倫理範例" data-original="https://cdn02.kolvod.com/upload/vod/b.jpg">
<span class="pic-text text-right">HD</span></a>
<div class="myui-vodlist__detail"><h4 class="title"><a href="/video/xxxx.html">倫理範例</a></h4>
<p class="text text-muted">類型：倫理片</p></div></div></li>
</ul>
<ul class="myui-vodlist__text"><li><a href="/video/WyYC.html" title="冬季">
<span class="pull-right">更新至02集</span><span class="badge">2</span>冬季</a></li></ul>
<a href="/filter/tv--------2---.html">下一頁</a>`

func TestParseMapleCards(t *testing.T) {
	items := parseMapleCards(mapleListFixture, "tv")
	if len(items) != 1 {
		t.Fatalf("maple cards = %v", items)
	}
	item := items[0]
	if item.SourceID != "JFYC" || item.Title != "花朵盛開" ||
		item.Cover != "https://cdn02.kolvod.com/upload/vod/a.jpg" ||
		item.CategoryName != "電視劇" || item.Remark != "更新至61集" ||
		item.TotalEpisode != 61 || item.Source != sourceMaple {
		t.Fatalf("maple card = %+v", item)
	}
	if !mapleHasNextPage(mapleListFixture, 1) ||
		mapleHasNextPage(mapleListFixture, 2) {
		t.Fatal("maple pagination misread")
	}
}

const mapleDetailFixture = `<div class="myui-content__thumb">
<a class="myui-vodlist__thumb picture" href="//play.8maple.st/play/5SaC-7-1.html" title="流光之下">
<img class="lazyload" alt="流光之下" src="/load.jpg" data-original="https://cdn02.kolvod.com/upload/vod/c.jpg"/>
<span class="pic-text text-right">第45集完結</span></a></div>
<div class="myui-content__detail"><h1 class="title">流光之下</h1>
<p class="data"><span class="text-muted">分類：</span><a href="/filter/21-----------.html">陸劇</a>
<span class="text-muted">地區：</span><a href="/filter/21-x----------.html">中國大陸</a>
<span class="text-muted">年份：</span><a href="/filter/21-----------2023.html">2023</a></p>
<p class="data actor_info"><span class="text-muted">主演：</span>&nbsp;<a href="/search/-a------------.html">張涵予</a>&nbsp;&nbsp;<a href="/search/-b------------.html">藍盈瑩</a>&nbsp;</p>
<p class="data"><span class="text-muted">導演：</span>&nbsp;<a href="/search/-----c--------.html">黃俊文</a>&nbsp;</p>
<p class="data"><span class="text-muted">簡介：</span>珠寶行業的故事。</p>
<p class="data"><span class="text-muted">更新：</span><span class="text-red">第45集完結/2026-10-05</span></p></div>
<ul class="nav nav-tabs active">
<li><a href="#playlist7" data-toggle="tab">速通線路</a></li>
<li><a href="#playlist1" data-toggle="tab">無界線路</a></li></ul>
<div class="tab-content">
<div id="playlist7" class="tab-pane fade in clearfix"><ul>
<li><a class="btn" href="//play.8maple.st/play/5SaC-7-1.html">第01集</a></li>
<li><a class="btn" href="//play.8maple.st/play/5SaC-7-2.html">第02集</a></li>
<li><a class="btn" href="//play.8maple.st/play/5SaC-7-3.html">第03集</a></li>
</ul></div>
<div id="playlist1" class="tab-pane fade in clearfix"><ul>
<li><a class="btn" href="//play.8maple.st/play/5SaC-1-1.html">第01集</a></li>
<li><a class="btn" href="//play.8maple.st/play/5SaC-1-2.html">第02集</a></li>
</ul></div></div>`

func TestParseMapleDetail(t *testing.T) {
	drama, chapters, err := parseMapleDetail("5SaC", mapleDetailFixture,
		"https://8maple.st/video/5SaC.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Title != "流光之下" || drama.CategoryName != "電視劇" ||
		drama.Cover != "https://cdn02.kolvod.com/upload/vod/c.jpg" ||
		drama.OnlineDate != "2023" || drama.ReleaseStatus != "finished" ||
		!strings.Contains(drama.Desc, "珠寶行業") {
		t.Fatalf("maple drama = %+v", drama)
	}
	joined := strings.Join(drama.Tags, "|")
	if !strings.Contains(joined, "主演：張涵予/藍盈瑩") ||
		!strings.Contains(joined, "中國大陸") {
		t.Fatalf("maple tags = %v", drama.Tags)
	}
	// Lines are fallback routes, never extra episodes: 3 episodes
	// from the most complete line, the other line rides as
	// variants of episodes 1-2.
	if len(chapters) != 3 {
		t.Fatalf("maple chapters = %v", chapters)
	}
	if chapters[0].PageURL != "https://play.8maple.st/play/5SaC-7-1.html" ||
		chapters[0].PlayLine != "速通線路" ||
		len(chapters[0].PlaybackVariants) != 1 ||
		chapters[0].PlaybackVariants[0] !=
			"無界線路\thttps://play.8maple.st/play/5SaC-1-1.html" ||
		chapters[0].Source != sourceMaple {
		t.Fatalf("maple chapter 1 = %+v", chapters[0])
	}
	if len(chapters[2].PlaybackVariants) != 0 {
		t.Fatalf("maple chapter 3 variants = %v",
			chapters[2].PlaybackVariants)
	}
}

func TestMaplePlayerStream(t *testing.T) {
	body := `<script>var player_aaaa={"flag":"play","encrypt":0,` +
		`"url":"https:\/\/bfikuncdn.com\/20261002\/x\/index.m3u8",` +
		`"url_next":"https:\/\/bfikuncdn.com\/next.m3u8","from":"ikm3u8"}</script>` +
		`<a href="https://ads.example/ad.m3u8">ad</a>`
	got := gimyPlayerStreamURL(body, "https://play.8maple.st/play/JFYC-3-1.html")
	if got != "https://bfikuncdn.com/20261002/x/index.m3u8" {
		t.Fatalf("maple stream = %q", got)
	}
}

// Chen 2026-12-21: the site lists eight same-episode lines
// （愛看/快雲/八雲/幕雲/高光/秒光/無界/百事） with uneven episode
// counts. Every line must ride as a labelled fallback route of
// the same episode, never as extra episodes, and a union episode
// only a side line carries sorts at its episode number.
func TestParseMapleDetailEightLines(t *testing.T) {
	labels := []string{"愛看線路", "快雲線路", "八雲線路", "幕雲線路",
		"高光線路", "秒光線路", "無界線路", "百事線路"}
	counts := []int{36, 38, 36, 12, 36, 36, 36, 9}
	var body strings.Builder
	body.WriteString(`<h1 class="title">平凡之路</h1>` +
		`<p class="data actor_info"><span class="text-muted">主演：</span>` +
		`&nbsp;<a href="/search/-a------------.html">: 郭麒麟</a>` +
		`&nbsp;<a href="/search/-b------------.html">金晨</a>` +
		`&nbsp;<a href="/search/-c------------.html">郭麒麟</a></p>`)
	body.WriteString(`<ul class="nav nav-tabs">`)
	for index, label := range labels {
		fmt.Fprintf(&body, `<li><a href="#playlist%d">%s</a></li>`,
			index+1, label)
	}
	body.WriteString(`</ul><div class="tab-content">`)
	for index, count := range counts {
		fmt.Fprintf(&body, `<div id="playlist%d" class="tab-pane"><ul>`,
			index+1)
		for episode := 1; episode <= count; episode++ {
			fmt.Fprintf(&body,
				`<li><a href="//play.8maple.st/play/N7UC-%d-%d.html">第%02d集</a></li>`,
				index+1, episode, episode)
		}
		body.WriteString(`</ul></div>`)
	}
	body.WriteString(`</div>`)
	drama, chapters, err := parseMapleDetail("N7UC", body.String(),
		"https://8maple.st/video/N7UC.html")
	if err != nil {
		t.Fatal(err)
	}
	// Cast tag: leading colon stripped, duplicate removed.
	if joined := strings.Join(drama.Tags, "|"); !strings.Contains(
		joined, "主演：郭麒麟/金晨") {
		t.Fatalf("maple cast tag = %v", drama.Tags)
	}
	if len(chapters) != 38 {
		t.Fatalf("maple chapters = %d, want 38 episodes", len(chapters))
	}
	episode10 := chapters[9]
	if episode10.PlayLine != "快雲線路" ||
		len(episode10.PlaybackVariants) != 6 {
		t.Fatalf("episode 10 line/variants = %+v", episode10)
	}
	seenLabels := map[string]bool{episode10.PlayLine: true}
	for _, variant := range episode10.PlaybackVariants {
		label, address := generalNewVariantParts(variant)
		if label == "" || seenLabels[label] ||
			!strings.Contains(address, "-10.html") {
			t.Fatalf("episode 10 variant = %q", variant)
		}
		seenLabels[label] = true
	}
	if !seenLabels["高光線路"] || seenLabels["百事線路"] {
		t.Fatalf("episode 10 labels = %v", seenLabels)
	}
	// Episode 38 exists only on the primary line.
	if len(chapters[37].PlaybackVariants) != 0 {
		t.Fatalf("episode 38 variants = %v",
			chapters[37].PlaybackVariants)
	}
}

// Resolve switches across distinct lines: the first three lines'
// playlists refuse, the fourth plays, and the remaining lines
// (plus root-referer readings) ride as labelled variants in
// distinct-line-first order. The old four-page cap dropped lines
// five to eight entirely.
func TestResolveMapleMediaAcrossLines(t *testing.T) {
	playlist := "#EXTM3U\n#EXTINF:5,\nseg1.ts\n#EXT-X-ENDLIST\n"
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/play/"):
				line := strings.Split(
					strings.TrimSuffix(r.URL.Path, ".html"), "-")[1]
				fmt.Fprintf(w, `<script>var player_aaaa={"url":"http://%s/cdn/line%s/index.m3u8","encrypt":0}</script>`,
					r.Host, line)
			case r.URL.Path == "/cdn/line1/index.m3u8",
				r.URL.Path == "/cdn/line2/index.m3u8",
				r.URL.Path == "/cdn/line3/index.m3u8":
				http.Error(w, "refused", http.StatusForbidden)
			case strings.HasPrefix(r.URL.Path, "/cdn/"):
				fmt.Fprint(w, playlist)
			default:
				http.NotFound(w, r)
			}
		}))
	defer server.Close()
	original := mapleBaseURL
	mapleBaseURL = server.URL
	defer func() { mapleBaseURL = original }()

	labels := []string{"愛看線路", "快雲線路", "八雲線路", "幕雲線路",
		"高光線路", "秒光線路", "無界線路", "百事線路"}
	var variants []string
	for index, label := range labels[1:] {
		variants = append(variants, generalNewVariant(label,
			fmt.Sprintf("%s/play/N7UC-%d-10.html", server.URL, index+2)))
	}
	downloader := &Downloader{client: server.Client(),
		cfg: defaultConfig(), providerHosts: map[string]string{},
		limiter: newRequestLimiter(3, 0)}
	media, err := downloader.resolveGeneralNewMedia(
		context.Background(), Task{
			DramaID: "maple:N7UC",
			Chapter: Chapter{
				ID: "maple:N7UC:10", Source: sourceMaple,
				Title: "第10集", PlayLine: labels[0],
				PageURL:          server.URL + "/play/N7UC-1-10.html",
				PlaybackVariants: variants,
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(media.URL, "/cdn/line4/index.m3u8") ||
		media.Label != "幕雲線路" {
		t.Fatalf("media = %q label %q, want line4 幕雲線路",
			media.URL, media.Label)
	}
	// Untried distinct lines come before any root-referer
	// duplicate of an already-tried stream.
	var variantLabels []string
	for _, variant := range media.Variants {
		variantLabels = append(variantLabels, variant.Label)
	}
	if len(variantLabels) < 4 ||
		strings.Join(variantLabels[:4], ",") !=
			"高光線路,秒光線路,無界線路,百事線路" {
		t.Fatalf("variant labels = %v", variantLabels)
	}
}

// MacCMS vod_actor rendered as plain text (no search-link
// anchors) must still yield the site cast tag, and placeholder
// filler must not become an actor.
func TestParseMapleDetailPlainTextCast(t *testing.T) {
	body := `<h1 class="title">平凡之路</h1>` +
		`<p class="data actor_info"><span class="text-muted">主演：</span>` +
		`郭麒麟/金晨</p>` +
		`<div id="playlist1" class="tab-pane"><ul>` +
		`<li><a href="//play.8maple.st/play/N7UC-1-1.html">第01集</a></li>` +
		`</ul></div>`
	drama, _, err := parseMapleDetail("N7UC", body,
		"https://8maple.st/video/N7UC.html")
	if err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(drama.Tags, "|"); !strings.Contains(
		joined, "主演：郭麒麟/金晨") {
		t.Fatalf("maple plain-text cast tag = %v", drama.Tags)
	}
	placeholder := strings.Replace(body, "郭麒麟/金晨", "未知", 1)
	drama, _, err = parseMapleDetail("N7UC", placeholder,
		"https://8maple.st/video/N7UC.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range drama.Tags {
		if strings.HasPrefix(tag, "主演：") {
			t.Fatalf("placeholder cast tag = %v", drama.Tags)
		}
	}
}

// Chen 2026-12-22 #2979 《來自遠方》: detail showed a manual
// 播放線路 picker （速通線路）, 左欄共14集 vs 分組12集， category
// 電影 beside many episodes, and a placeholder poster. The
// episode list is the most complete single line (12); episodes
// only a side line carries （高清/HD) do not extend it, side lines
// ride as same-episode variants for automatic switching, a
// multi-episode work is not 電影， and the lazyload placeholder
// never becomes the poster.
func TestParseMapleDetailMostCompleteSingleLine(t *testing.T) {
	// Live shape of 1M3C probed 2026-12-22: 速通/愛看 hold 12
	// episodes each, 無界/幕雲 hold one unnumbered entry each
	// （高清/HD). Keying those labels as episodes made the union
	// 14 while the visible group was 12.
	var body strings.Builder
	body.WriteString(`<meta property="og:image" content="/template/mytheme/statics/img/load.jpg">` +
		`<div class="myui-content__thumb">` +
		`<a class="myui-vodlist__thumb picture" href="//play.8maple.st/play/1M3C-1-1.html" title="來自遠方">` +
		`<img class="lazyload" alt="來自遠方" src="/template/mytheme/statics/img/load.jpg" ` +
		`data-original="https://cdn02.kolvod.com/upload/vod/far.png"/></a></div>` +
		`<h1 class="title">來自遠方</h1>` +
		`<p class="data"><span class="text-muted">分類：</span>` +
		`<a href="/filter/drama-----------.html">劇情片</a></p>` +
		`<p class="data actor_info"><span class="text-muted">主演：</span>`)
	for _, name := range []string{"甲", "乙", "丙", "丁", "戊"} {
		fmt.Fprintf(&body, `&nbsp;<a href="/search/-x------------.html">%s</a>`, name)
	}
	body.WriteString(`</p><ul class="nav nav-tabs">` +
		`<li><a href="#playlist1">速通線路</a></li>` +
		`<li><a href="#playlist4">愛看線路</a></li>` +
		`<li><a href="#playlist3">幕雲線路</a></li>` +
		`<li><a href="#playlist2">無界線路</a></li></ul>` +
		`<div class="tab-content">`)
	for _, line := range []int{1, 4} {
		fmt.Fprintf(&body, `<div id="playlist%d" class="tab-pane"><ul>`, line)
		for episode := 1; episode <= 12; episode++ {
			fmt.Fprintf(&body,
				`<li><a href="//play.8maple.st/play/1M3C-%d-%d.html">第%02d集</a></li>`,
				line, episode, episode)
		}
		body.WriteString(`</ul></div>`)
	}
	body.WriteString(`<div id="playlist3" class="tab-pane"><ul>` +
		`<li><a href="//play.8maple.st/play/1M3C-3-1.html">HD</a></li>` +
		`</ul></div><div id="playlist2" class="tab-pane"><ul>` +
		`<li><a href="//play.8maple.st/play/1M3C-2-1.html">高清</a></li>` +
		`</ul></div></div>`)
	drama, chapters, err := parseMapleDetail("1M3C", body.String(),
		"https://8maple.st/video/1M3C.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 12 || drama.TotalEpisode != 12 ||
		drama.EpisodeCount != 12 {
		t.Fatalf("maple chapters=%d total=%d count=%d, want 12/12/12",
			len(chapters), drama.TotalEpisode, drama.EpisodeCount)
	}
	for index, chapter := range chapters {
		if chapter.PlayLine != "速通線路" {
			t.Fatalf("chapter %d playLine=%q, want uniform 速通線路",
				index+1, chapter.PlayLine)
		}
		want := fmt.Sprintf("https://play.8maple.st/play/1M3C-1-%d.html", index+1)
		if chapter.PageURL != want {
			t.Fatalf("chapter %d page=%q want %q", index+1, chapter.PageURL, want)
		}
	}
	// Episode 1 carries every other line as an automatic
	// fallback variant （愛看 ep1 + the unnumbered HD/高清
	// entries, which are the same work, not extra episodes);
	// episode 12 only the 愛看 line.
	if len(chapters[0].PlaybackVariants) != 3 {
		t.Fatalf("ep1 variants=%v, want 3 lines", chapters[0].PlaybackVariants)
	}
	if len(chapters[11].PlaybackVariants) != 1 ||
		!strings.Contains(chapters[11].PlaybackVariants[0], "1M3C-4-12.html") {
		t.Fatalf("ep12 variants=%v", chapters[11].PlaybackVariants)
	}
	if drama.CategoryName != "電視劇" || drama.TypeName != "電視劇" {
		t.Fatalf("maple category=%q/%q, want 電視劇",
			drama.CategoryName, drama.TypeName)
	}
	if drama.Cover != "https://cdn02.kolvod.com/upload/vod/far.png" {
		t.Fatalf("maple cover=%q, want detail poster", drama.Cover)
	}
	for _, candidate := range drama.CoverCandidates {
		if strings.Contains(candidate, "load.jpg") {
			t.Fatalf("placeholder in cover candidates: %v",
				drama.CoverCandidates)
		}
	}
	if joined := strings.Join(drama.Tags, "|"); !strings.Contains(
		joined, "主演：甲/乙/丙/丁/戊") {
		t.Fatalf("maple cast tag = %v, want 5 actors", drama.Tags)
	}
}

// A detail whose only poster-shaped address is the template
// lazyload placeholder yields no cover at all, so the real
// catalog poster survives the merge instead of being replaced.
func TestParseMapleDetailPlaceholderPosterDropped(t *testing.T) {
	body := `<meta property="og:image" content="/template/mytheme/statics/img/load.jpg">` +
		`<div class="myui-content__thumb">` +
		`<img class="lazyload" src="/template/mytheme/statics/img/load.jpg"/></div>` +
		`<h1 class="title">來自遠方</h1>` +
		`<div id="playlist7" class="tab-pane"><ul>` +
		`<li><a href="//play.8maple.st/play/Ab12-7-1.html">第01集</a></li>` +
		`</ul></div>`
	drama, _, err := parseMapleDetail("Ab12", body,
		"https://8maple.st/video/Ab12.html")
	if err != nil {
		t.Fatal(err)
	}
	if drama.Cover != "" || len(drama.CoverCandidates) != 0 {
		t.Fatalf("placeholder poster kept: cover=%q candidates=%v",
			drama.Cover, drama.CoverCandidates)
	}
	if !providerCoverLooksLikePlaceholder(
		"https://8maple.st/template/mytheme/statics/img/load.jpg") ||
		!providerCoverLooksLikePlaceholder(
			"https://8maple.st/template/mytheme/statics/img/load_f.jpg") {
		t.Fatal("template load artwork not recognised as placeholder")
	}
	if providerCoverLooksLikePlaceholder(
		"https://cdn02.kolvod.com/upload/vod/20260101/load.jpg") {
		t.Fatal("real upload named load.jpg must survive")
	}
}

// The site's own no-poster icon (100x140 near-white PNG) must
// be rejected so cover repair can find a real poster; a small
// poster with actual artwork must survive.
func TestMaplePlaceholderPosterBytes(t *testing.T) {
	encode := func(fill func(x, y int) color.Color) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 100, 140))
		for y := 0; y < 140; y++ {
			for x := 0; x < 100; x++ {
				img.Set(x, y, fill(x, y))
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	icon := encode(func(x, y int) color.Color {
		if x >= 35 && x < 65 && y >= 50 && y < 90 {
			return color.RGBA{224, 224, 224, 255}
		}
		return color.RGBA{242, 242, 242, 255}
	})
	if !nativeMaplePlaceholderPoster(icon) {
		t.Fatalf("near-white icon (%d bytes) not recognised", len(icon))
	}
	artwork := encode(func(x, y int) color.Color {
		return color.RGBA{uint8(x * 2), uint8(y), 160, 255}
	})
	if nativeMaplePlaceholderPoster(artwork) {
		t.Fatal("small real artwork must survive")
	}
	if nativeMaplePlaceholderPoster([]byte("not an image")) {
		t.Fatal("non-image must not read as placeholder icon")
	}
}

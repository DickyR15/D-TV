package core

// Regression tests for lines mistaken as episodes (Chen
// 2026-12-24): gimyai《沙丘3》a film with five playback lines
// showed five episodes, and 《心機》on 楓林網 failed playback
// although one line answered. The structural evidence is the
// sid/nid tail of the MacCMS play address
// (/play/{id}-{sid}-{nid}.html): sid is the line, nid the
// episode position within it. Lines are automatic-switch
// fallback routes, never extra episodes and never a manual
// line picker; every line dead is a formal failure.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// A film whose five lines label the one feature by quality /
// language version is one 正片 chapter with four variants.
func TestGimyMovieQualityLabelledLinesAreOneEpisode(t *testing.T) {
	body := `<h1 class="detail__title">範例電影</h1>
<nav class="crumb"><a href="/genre/1.html">電影</a></nav>
<h3 class="route-title">優質雲</h3>
<div class="episodes-route"><a href="/play/300-1-1.html">HD</a></div>
<h3 class="route-title">清晰雲</h3>
<div class="episodes-route"><a href="/play/300-2-1.html">1080P</a></div>
<h3 class="route-title">高速雲</h3>
<div class="episodes-route"><a href="/play/300-3-1.html">TC中字</a></div>
<h3 class="route-title">備用雲</h3>
<div class="episodes-route"><a href="/play/300-4-1.html">4K</a></div>
<h3 class="route-title">國語雲</h3>
<div class="episodes-route"><a href="/play/300-5-1.html">國語版</a></div>`
	drama, chapters, err := parseGeneralNewDetail(sourceGimyAI, "300",
		body, "https://gimyai.tw/detail/300.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].Title != "正片" ||
		drama.TotalEpisode != 1 ||
		len(chapters[0].PlaybackVariants) != 4 {
		t.Fatalf("movie lines became episodes: drama=%+v chapters=%+v",
			drama, chapters)
	}
}

// The same film with every line's anchor flattened into one
// DOM box (template drift / no-box fallback harvest): the sid
// index still separates the lines.
func TestGimyFlattenedLineAnchorsAreOneEpisode(t *testing.T) {
	body := `<h1 class="detail__title">範例電影</h1>
<nav class="crumb"><a href="/genre/1.html">電影</a></nav>
<h3 class="route-title">播放</h3>
<div class="episodes-route">
<a href="/play/301-1-1.html">HD</a>
<a href="/play/301-2-1.html">1080P</a>
<a href="/play/301-3-1.html">720P</a>
<a href="/play/301-4-1.html">TC中字</a>
<a href="/play/301-5-1.html">第1集</a>
</div>`
	_, chapters, err := parseGeneralNewDetail(sourceGimyAI, "301",
		body, "https://gimyai.tw/detail/301.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].Title != "正片" ||
		len(chapters[0].PlaybackVariants) != 4 {
		t.Fatalf("flattened lines became episodes: %+v", chapters)
	}
}

// No route boxes at all: the generic fallback harvest must
// read the sid/nid structure instead of flattening lines
// into one line's episodes.
func TestGeneralFallbackPlayRoutesGroupByLine(t *testing.T) {
	body := `<html><body>
<a href="/play/302-1-1.html">HD</a>
<a href="/play/302-2-1.html">1080P</a>
<a href="/play/302-3-1.html">TC中字</a>
<a href="/play/302-4-1.html">4K</a>
<a href="/play/302-5-1.html">國語版</a>
</body></html>`
	chapters := parseGeneralNewChapters(sourceGimyAI, "302", body,
		"https://gimyai.tw/detail/302.html")
	if len(chapters) != 1 || chapters[0].Title != "正片" ||
		len(chapters[0].PlaybackVariants) != 4 {
		t.Fatalf("fallback lines became episodes: %+v", chapters)
	}
}

// A series: the most complete line is canonical, a line
// labelling every episode HD matches by nid/position, and a
// side line's extra numbered episode unions at its number.
func TestGimySeriesLinesMatchByPositionAndUnionExtras(t *testing.T) {
	body := `<h1 class="detail__title">範例劇</h1>
<nav class="crumb"><a href="/genre/2.html">電視劇</a></nav>
<h3 class="route-title">優質雲</h3>
<div class="episodes-route">
<a href="/play/303-1-1.html">第01集</a>
<a href="/play/303-1-2.html">第02集</a>
<a href="/play/303-1-3.html">第03集</a>
</div>
<h3 class="route-title">高速雲</h3>
<div class="episodes-route">
<a href="/play/303-2-1.html">HD</a>
<a href="/play/303-2-2.html">HD</a>
<a href="/play/303-2-3.html">HD</a>
<a href="/play/303-2-4.html">第04集</a>
</div>`
	_, chapters, err := parseGeneralNewDetail(sourceGimyAI, "303",
		body, "https://gimyai.tw/detail/303.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 4 {
		t.Fatalf("series chapters = %+v, want 4", chapters)
	}
	// The four-episode line is canonical (most complete);
	// the numbered line backs up episodes 1-3 by nid.
	for index := 0; index < 3; index++ {
		if len(chapters[index].PlaybackVariants) != 1 ||
			!strings.Contains(chapters[index].PlaybackVariants[0],
				fmt.Sprintf("/play/303-1-%d.html", index+1)) {
			t.Fatalf("chapter %d variants = %v",
				index+1, chapters[index].PlaybackVariants)
		}
	}
	if !strings.Contains(chapters[3].PageURL, "/play/303-2-4.html") {
		t.Fatalf("union extra chapter = %+v", chapters[3])
	}
}

// Single entries at differing nids are different episodes
// that happen to sit on different lines, never one film.
func TestGimySingleEntriesAtDifferingNIDsStayEpisodes(t *testing.T) {
	body := `<h1 class="detail__title">範例劇</h1>
<h3 class="route-title">優質雲</h3>
<div class="episodes-route"><a href="/play/304-1-1.html">第1集</a></div>
<h3 class="route-title">高速雲</h3>
<div class="episodes-route"><a href="/play/304-2-2.html">第2集</a></div>`
	_, chapters, err := parseGeneralNewDetail(sourceGimyAI, "304",
		body, "https://gimyai.tw/detail/304.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 {
		t.Fatalf("differing-nid singles collapsed: %+v", chapters)
	}
}

// 楓林網《心機》shape probed live 2026-12-24: four lines carry
// six numbered episodes each and one line a single HD entry.
// The six are real episodes (the work is a series); the HD
// line rides as an episode-1 fallback variant, and no line
// becomes an extra episode.
func TestMapleSeriesWithSingleHDLineKeepsEpisodes(t *testing.T) {
	var body strings.Builder
	body.WriteString(`<h1 class="title">範例劇</h1>`)
	labels := map[int]string{
		4: "速通線路", 1: "快雲線路", 2: "幕雲線路",
		3: "高光線路", 5: "秒光線路",
	}
	for _, sid := range []int{4, 1, 2, 3, 5} {
		fmt.Fprintf(&body,
			`<a href="#playlist%d">%s</a><div id="playlist%d" class="tab-pane"><ul>`,
			sid, labels[sid], sid)
		if sid == 2 {
			body.WriteString(
				`<li><a href="//play.8maple.st/play/Ab12-2-1.html">HD</a></li>`)
		} else {
			for nid := 1; nid <= 6; nid++ {
				fmt.Fprintf(&body,
					`<li><a href="//play.8maple.st/play/Ab12-%d-%d.html">第%02d集</a></li>`,
					sid, nid, nid)
			}
		}
		body.WriteString(`</ul></div>`)
	}
	drama, chapters, err := parseMapleDetail("Ab12", body.String(),
		"https://8maple.st/video/Ab12.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 6 || drama.TotalEpisode != 6 {
		t.Fatalf("maple chapters = %d drama=%+v, want 6",
			len(chapters), drama)
	}
	// Episode 1 carries the other three series lines plus the
	// single HD line as automatic-switch variants.
	if len(chapters[0].PlaybackVariants) != 4 {
		t.Fatalf("episode 1 variants = %v, want 4 lines",
			chapters[0].PlaybackVariants)
	}
	joined := strings.Join(chapters[0].PlaybackVariants, "|")
	if !strings.Contains(joined, "/play/Ab12-2-1.html") {
		t.Fatalf("HD line missing from episode 1 variants: %v",
			chapters[0].PlaybackVariants)
	}
	for index := 1; index < 6; index++ {
		if len(chapters[index].PlaybackVariants) != 3 {
			t.Fatalf("episode %d variants = %v, want 3 lines",
				index+1, chapters[index].PlaybackVariants)
		}
	}
}

// ppnix quality params are routes of one film, not episodes;
// numeric params stay episodes.
func TestPPNixQualityParamsAreOneEpisode(t *testing.T) {
	body := `<script>infoid=12345; m3u8=['720P','1080P','HD'];</script>`
	chapters := parsePPNixChapters("movie/12345", body,
		"https://www.ppnix.com/tw/movie/12345.html")
	if len(chapters) != 1 || chapters[0].Title != "正片" ||
		len(chapters[0].PlaybackVariants) != 2 {
		t.Fatalf("ppnix quality params became episodes: %+v", chapters)
	}
	body = `<script>infoid=12345; m3u8=['1','2','3'];</script>`
	chapters = parsePPNixChapters("tv/12345", body,
		"https://www.ppnix.com/tw/tv/12345.html")
	if len(chapters) != 3 {
		t.Fatalf("ppnix numeric params = %+v, want 3 episodes", chapters)
	}
}

// duoduo/ikanbot: every line a single version-labelled entry
// is one chapter with the other lines as variants, not a
// dropped backup line.
func TestSingleEntryVersionLinesCollapseWithVariants(t *testing.T) {
	chapters, total := duoduoBuildChapters("900", "https://example.test",
		[]duoduoPlayLine{
			{Name: "線路一", Episodes: []duoduoPlayEpisode{
				{Title: "HD", URL: "https://cdn.example/1.m3u8"}}},
			{Name: "線路二", Episodes: []duoduoPlayEpisode{
				{Title: "TC中字", URL: "https://cdn.example/2.m3u8"}}},
			{Name: "線路三", Episodes: []duoduoPlayEpisode{
				{Title: "國語版", URL: "https://cdn.example/3.m3u8"}}},
		})
	if len(chapters) != 1 || total != 1 ||
		len(chapters[0].PlaybackVariants) != 2 {
		t.Fatalf("duoduo single-entry lines = %+v total=%d", chapters, total)
	}
	ikan := ikanbotBuildChapters("901", "https://example.test/play/901",
		[]ikanbotLine{
			{Flag: "1080P", Episodes: []ikanbotEpisode{
				{Name: "TC中字", URL: "https://cdn.example/1.m3u8"}}},
			{Flag: "720P", Episodes: []ikanbotEpisode{
				{Name: "國語版", URL: "https://cdn.example/2.m3u8"}}},
		})
	if len(ikan) != 1 || len(ikan[0].PlaybackVariants) != 1 {
		t.Fatalf("ikanbot single-entry lines = %+v", ikan)
	}
	// Distinct numbered singles never collapse.
	if providerSingleEntryLineTitles([]string{"第1集", "第2集"}) {
		t.Fatal("distinct numbered singles must not collapse")
	}
	if providerSingleEntryLineTitles([]string{"上集", "下集"}) {
		t.Fatal("named parts must not collapse")
	}
}

// heitao: the most complete line is canonical and every
// other line's same-nid route rides as a variant.
func TestHeitaoChaptersCarryOtherLinesAsVariants(t *testing.T) {
	document := heitaoTestDocument(t, `<!doctype html><html><body>
<a href="/index.php/vod/play/id/123/sid/1/nid/1.html">第1集</a>
<a href="/index.php/vod/play/id/123/sid/1/nid/2.html">第2集</a>
<a href="/index.php/vod/play/id/123/sid/2/nid/1.html">第1集</a>
<a href="/index.php/vod/play/id/123/sid/2/nid/2.html">第2集</a>
<a href="/index.php/vod/play/id/123/sid/3/nid/1.html">第1集</a>
</body></html>`)
	chapters := heitaoChapters(document, "https://heitaodj.com", "123")
	if len(chapters) != 2 {
		t.Fatalf("heitao chapters = %+v, want 2", chapters)
	}
	if len(chapters[0].PlaybackVariants) != 2 ||
		len(chapters[1].PlaybackVariants) != 1 {
		t.Fatalf("heitao variants = %v / %v",
			chapters[0].PlaybackVariants, chapters[1].PlaybackVariants)
	}
}

// A transient playlist disconnect retries once; a definitive
// refusal does not. Live shape: the only answering 楓林網
// line disconnected most probes.
func TestMapleTransientPlaylistDisconnectRetries(t *testing.T) {
	playlist := "#EXTM3U\n#EXTINF:5,\nseg1.ts\n#EXT-X-ENDLIST\n"
	var flakyHits, deadHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/cdn/flaky/index.m3u8":
				if flakyHits.Add(1) == 1 {
					// Drop the connection without a response,
					// like the live CDN edge did.
					hijacker, ok := w.(http.Hijacker)
					if !ok {
						t.Error("hijack unsupported")
						return
					}
					conn, _, err := hijacker.Hijack()
					if err == nil {
						conn.Close()
					}
					return
				}
				fmt.Fprint(w, playlist)
			case "/cdn/dead/index.m3u8":
				deadHits.Add(1)
				http.Error(w, "refused", http.StatusForbidden)
			default:
				http.NotFound(w, r)
			}
		}))
	defer server.Close()
	downloader := &Downloader{client: server.Client(),
		cfg: defaultConfig(), providerHosts: map[string]string{},
		limiter: newRequestLimiter(3, 0)}
	media, err := downloader.prepareWebProviderMediaWithFallback(
		context.Background(), providerMedia{
			URL:   server.URL + "/cdn/dead/index.m3u8",
			Label: "失效線路",
			Variants: []providerMedia{{
				URL:   server.URL + "/cdn/flaky/index.m3u8",
				Label: "幕雲線路",
			}},
		}, sourceMaple, "楓林網")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(media.URL, "/cdn/flaky/") {
		t.Fatalf("media = %q, want the flaky-but-alive line", media.URL)
	}
	if got := flakyHits.Load(); got != 2 {
		t.Fatalf("flaky line probed %d times, want one retry", got)
	}
	if got := deadHits.Load(); got != 1 {
		t.Fatalf("dead line probed %d times, want no retry on 403", got)
	}
}

// Every line dead is a formal failure, never a fake episode
// or a silent success.
func TestMapleAllLinesDeadFailsFormally(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/play/") {
				line := strings.Split(
					strings.TrimSuffix(r.URL.Path, ".html"), "-")[1]
				fmt.Fprintf(w, `<script>var player_aaaa={"url":"http://%s/cdn/line%s/index.m3u8","encrypt":0}</script>`,
					r.Host, line)
				return
			}
			http.Error(w, "gone", http.StatusNotFound)
		}))
	defer server.Close()
	original := mapleBaseURL
	mapleBaseURL = server.URL
	defer func() { mapleBaseURL = original }()
	downloader := &Downloader{client: server.Client(),
		cfg: defaultConfig(), providerHosts: map[string]string{},
		limiter: newRequestLimiter(3, 0)}
	_, err := downloader.resolveGeneralNewMedia(
		context.Background(), Task{
			DramaID: "maple:Ab12",
			Chapter: Chapter{
				ID: "maple:Ab12:1", Source: sourceMaple,
				Title: "第1集", PlayLine: "速通線路",
				PageURL: server.URL + "/play/Ab12-4-1.html",
				PlaybackVariants: []string{
					generalNewVariant("快雲線路",
						server.URL+"/play/Ab12-1-1.html"),
					generalNewVariant("幕雲線路",
						server.URL+"/play/Ab12-2-1.html"),
				},
			},
		})
	if err == nil {
		t.Fatal("all lines dead must fail formally")
	}
	if !strings.Contains(err.Error(), "播放解析失敗") {
		t.Fatalf("formal failure error = %v", err)
	}
}

// Chen 2026-12-24: 《沙丘3》showed 英語 / TC中字v2 as two
// options (共2集）; the site lists only TC中字v2, 英語 is the
// language metadata. Distinct version-only labels are versions
// of one film however indexed (same line nid 1/2 here), never
// episodes; a series repeating one label stays episodes.
func TestGimyLanguageVersionLabelsAreOneFilm(t *testing.T) {
	body := `<h1 class="detail__title">範例電影</h1>
<nav class="crumb"><a href="/genre/1.html">電影</a></nav>
<h3 class="route-title">DTYun</h3>
<div class="episodes-route">
<a href="/play/304-1-1.html">英語</a>
<a href="/play/304-1-2.html">TC中字v2</a>
</div>`
	drama, chapters, err := parseGeneralNewDetail(sourceGimyAI, "304",
		body, "https://gimyai.tw/detail/304.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].Title != "正片" ||
		drama.TotalEpisode != 1 ||
		len(chapters[0].PlaybackVariants) != 1 {
		t.Fatalf("language versions became episodes: drama=%+v chapters=%+v",
			drama, chapters)
	}
	// Generic fallback harvest, same shape.
	chapters = parseGeneralNewChapters(sourceGimyAI, "304",
		`<a href="/play/304-1-1.html">英語</a><a href="/play/304-1-2.html">TC中字v2</a>`,
		"https://gimyai.tw/detail/304.html")
	if len(chapters) != 1 || chapters[0].Title != "正片" ||
		len(chapters[0].PlaybackVariants) != 1 {
		t.Fatalf("fallback language versions became episodes: %+v", chapters)
	}
	// Repeated identical version label = series episodes.
	body = `<h1 class="detail__title">範例劇</h1>
<nav class="crumb"><a href="/genre/2.html">電視劇</a></nav>
<h3 class="route-title">優質雲</h3>
<div class="episodes-route">
<a href="/play/305-1-1.html">HD</a>
<a href="/play/305-1-2.html">HD</a>
<a href="/play/305-1-3.html">HD</a>
</div>`
	_, chapters, err = parseGeneralNewDetail(sourceGimyAI, "305",
		body, "https://gimyai.tw/detail/305.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 3 {
		t.Fatalf("HD-labelled series collapsed: %+v", chapters)
	}
}

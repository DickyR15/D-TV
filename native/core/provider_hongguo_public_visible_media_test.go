package core

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestHongguoPublicVisibleMediaLink(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "v1_aaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const other = "v1_bbbbbbbbbbbbbbbbbbbbbbbbbbb"
	page := `<script>window._ROUTER_DATA={"loaderData":{"player_page":{"series_id":"` + sid + `","vid":"` + vid + `"}}};</script>`
	link := `<a href="/video/public/` + vid + `/360p.mp4">打开视频</a>`
	body := page + link
	media, err := hongguoPublicWebMediaFromPage(body, sid, vid)
	if err != nil || !media.StandardHTTP || !media.fullEpisodeUnverified || media.Quality != 360 || media.URL != "https://hongguoduanju.com/video/public/"+vid+"/360p.mp4" {
		t.Fatalf("explicit public link not accepted: %v", err)
	}
	for _, bad := range []string{
		page,
		page + strings.Replace(link, vid, other, 1),
		page + strings.Replace(link, "/video/public/", "/video/private/", 1),
		page + strings.Replace(link, "360p.mp4", "360p.mp4?token=example", 1),
		page + strings.Replace(link, "打开视频", "其他影片", 1),
		page + strings.Replace(link, "href=\"/", "href=\"https://other.example/", 1),
		body + strings.Replace(link, "360p.mp4", "720p.mp4", 1),
		strings.Replace(page, `"vid":`, `"drm":true,"vid":`, 1) + link,
		strings.Replace(page, `"vid":`, `"preview":true,"vid":`, 1) + link,
		strings.Replace(page, `"vid":`, `"video_player_info":{"drm":true},"vid":`, 1) + link,
		strings.Replace(page, `"vid":`, `"video_player_info":"unknown","vid":`, 1) + link,
		strings.Replace(page, sid, "7710822671759461440", 1) + link,
	} {
		if _, err := hongguoPublicWebMediaFromPage(bad, sid, vid); err == nil {
			t.Fatal("mismatched, ambiguous or protected link accepted")
		}
	}
}

func TestHongguoPublicHTMLVideoSource(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "v1_aaaaaaaaaaaaaaaaaaaaaaaaaaa"
	page := `<script>window._ROUTER_DATA={"loaderData":{"player_page":{"series_id":"` + sid + `","vid":"` + vid + `"}}};</script>`
	path := "/video/public/" + vid + "/1080p.mp4"
	for _, markup := range []string{
		`<video src="` + path + `"></video>`,
		`<video><source src="` + path + `" type="video/mp4"></video>`,
	} {
		media, err := hongguoPublicWebMediaFromPage(page+markup, sid, vid)
		if err != nil || !media.StandardHTTP || !media.fullEpisodeUnverified || media.Quality != 1080 || media.URL != hongguoBaseURL+path {
			t.Fatalf("public video source not preserved: %v", err)
		}
	}
	for _, markup := range []string{
		`<picture><source src="` + path + `"></picture>`,
		`<video></video>`,
		`<video data-preview="true" src="` + path + `"></video>`,
		`<video data-drm="true" src="` + path + `"></video>`,
		`<video data-src="` + path + `"></video>`,
		`<video src="blob:example"></video>`,
		`<video src="` + path + `?token=secret"></video>`,
		`<video src="https://other.example` + path + `"></video>`,
		`<video src="` + strings.Replace(path,vid,"v1_bbbbbbbbbbbbbbbbbbbbbbbbbbb",1) + `"></video>`,
		`<video src="` + path + `"></video><video src="` + path + `"></video>`,
		`<video src="` + path + `"><source src="` + strings.Replace(path,"1080p","720p",1) + `"></video>`,
	} {
		if _, err := hongguoPublicWebMediaFromPage(page+markup, sid, vid); err == nil {
			t.Fatal("ambiguous, non-public, or unrelated source accepted")
		}
	}
}

func TestHongguoPublicHTMLNativeHandoff(t *testing.T) {
	const script = `module.exports.resolveMedia=task=>host.finishMedia({url:task.chapter.videoUrl,referer:task.chapter.referer})`
	testHongguoPublicHTMLNativeHandoff(t, script, "")
}

// Model the public HTML route with an inert, locally generated media body.
// No official media request is made by this test. Its purpose is to exercise
// the production resolver and the native transport choice in one path.
func testHongguoPublicHTMLNativeHandoff(t *testing.T, script, fixture string) {
	t.Helper()
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	const first = "v1_aaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const second = "v1_bbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const mediaPath = "/video/public/" + first + "/1080p.mp4"
	detail := strings.ReplaceAll(strings.ReplaceAll(publicWebDetailFixture, vid, first), "7710822671759461440", second)
	detail += `<a href="/player/` + sid + `">1</a>`
	player := `<script>window._ROUTER_DATA={"loaderData":{"player_page":{"series_id":"` + sid + `","vid":"` + first + `"}}};</script>`
	player += `<video src="` + mediaPath + `"></video>`
	body := []byte("local generated range fixture")
	if fixture != "" {
		var err error
		body, err = os.ReadFile(fixture)
		if err != nil || len(body) < 100 {
			t.Fatalf("generated fixture unavailable: %v", err)
		}
	}
	engine := sourceFixtureEngine(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "hongguoduanju.com" {
			return nil, errors.New("unexpected fixture host")
		}
		switch req.URL.Path {
		case "/detail":
			return sourceFixtureResponse(req, http.StatusOK, detail), nil
		case "/player/" + sid:
			return sourceFixtureResponse(req, http.StatusOK, player), nil
		case mediaPath:
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "video/mp4")
			http.ServeContent(rec, req, "fixture.mp4", time.Time{}, bytes.NewReader(body))
			res := rec.Result()
			res.Request = req
			return res, nil
		default:
			return nil, errors.New("unexpected fixture path")
		}
	})
	// Fail if native playback accidentally takes the alternate stream client.
	engine.downloader.streamClient = &http.Client{Transport: sourceFixtureTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("public MP4 used the wrong HTTP client")
	})}
	task := Task{DramaID: "hongguo:" + sid, Index: 1, Chapter: Chapter{
		ID: providerChapterID(sourceHongguo, sid, vid), Source: sourceHongguo, CurrentEpisode: rawEpisode(1),
	}}
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, script)
	if _, err := engine.downloader.resolveProviderMedia(ctx, task); !errors.Is(err, errHongguoFullEpisodeUnverified) {
		t.Fatalf("unverified HTML candidate reached ordinary playback: %v", err)
	}
	// Exercise the transport below the full-episode dispatch policy for
	// diagnostic purposes only. A sample never enters interactive playback.
	_, media, ok, err := engine.downloader.resolveHongguoInteractiveManifest(ctx, task)
	if err != nil || !ok || !media.StandardHTTP || !media.fullEpisodeUnverified || media.Quality != 1080 {
		t.Fatalf("public HTML and JS diagnostic resolution failed: %v", err)
	}
	plan, err := engine.nativeOpenPlayback(ctx, nativeInitialPlaybackChoice(media, 0, task))
	if err != nil {
		t.Fatal(err)
	}
	defer engine.stream.server.Close()
	defer engine.nativeReleasePlayback(plan.Session)
	if !plan.FullEpisodeUnverified || plan.Quality != 1080 || plan.Key != "" || !strings.HasPrefix(plan.URL, "http://127.0.0.1:") {
		t.Fatal("native plan lost public-media provenance or quality")
	}
	req, err := http.NewRequest(http.MethodGet, plan.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-7")
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != http.StatusPartialContent || !bytes.Equal(got, body[:8]) {
		t.Fatalf("public HTML native range failed: status=%d err=%v", res.StatusCode, err)
	}
	if fixture != "" {
		probeCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		decoded, err := exec.CommandContext(probeCtx, "ffprobe", "-v", "error", "-select_streams", "v:0", "-count_frames", "-show_entries", "stream=width,height,nb_read_frames", "-of", "csv=p=0", plan.URL).CombinedOutput()
		cancel()
		if err != nil || strings.TrimSpace(string(decoded)) != "1920,1080,750" {
			t.Fatalf("generated HTML-route fixture dimensions or frames invalid: %v", err)
		}
		mpvCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if output, err := exec.CommandContext(mpvCtx, "mpv", "--no-config", "--vo=null", "--ao=null", "--untimed", "--msg-level=all=warn", plan.URL).CombinedOutput(); err != nil {
			t.Fatalf("generated HTML-route MPV failed: %v: %s", err, output)
		}
		t.Log("DTV_PUBLIC_HTML_SYNTHETIC_HANDOFF: 1080p generated fixture; not official media")
	}
}

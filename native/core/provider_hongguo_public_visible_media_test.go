package core

import (
	"strings"
	"testing"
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

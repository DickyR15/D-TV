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
	if err != nil || media.Quality != 360 || media.URL != "https://hongguoduanju.com/video/public/"+vid+"/360p.mp4" {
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

package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestHongguoPublicNumberedOpaqueLink(t *testing.T) {
	const sid = "7710822671759461438"
	const first = "v1_aaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const second = "v1_bbbbbbbbbbbbbbbbbbbbbbbbbbb"
	detail := strings.ReplaceAll(strings.ReplaceAll(publicWebDetailFixture, "7710822671759461439", first), "7710822671759461440", second)
	detail += `<a href="/player/` + sid + `">1</a><a href="/player/` + sid + `/` + second + `">2</a>`
	path, id, ok := hongguoPublicNumberedLink(detail, sid, 1)
	if !ok || path != "/player/"+sid || id != first {
		t.Fatal("explicit first public link not accepted")
	}
	if _, _, ok := hongguoPublicNumberedLink(detail, sid, 2); ok {
		t.Fatal("nonpublic episode accepted")
	}
	for _, bad := range []string{
		strings.Replace(detail, ">1</a>", ">9</a>", 1),
		strings.Replace(detail, "href=\"/player/", "href=\"https://other.example/player/", 1),
		strings.Replace(detail, second, first, 1),
		strings.Replace(detail, `"accessible_episode_cnt":1`, `"accessible_episode_cnt":0`, 1),
	} {
		if _, _, ok := hongguoPublicNumberedLink(bad, sid, 1); ok {
			t.Fatal("ambiguous or unauthorized link accepted")
		}
	}
}

func TestHongguoPublicNumberedProductionRoute(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	const first = "v1_aaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const second = "v1_bbbbbbbbbbbbbbbbbbbbbbbbbbb"
	detail := strings.ReplaceAll(strings.ReplaceAll(publicWebDetailFixture, vid, first), "7710822671759461440", second)
	detail += `<a href="/player/` + sid + `">1</a>`
	player := strings.Replace(publicWebPlayerFixture, vid, first, 1)
	calls := 0
	d := sourceFixtureDownloader(t, func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "hongguoduanju.com" {
			return sourceFixtureResponse(req, http.StatusServiceUnavailable, "sdk stage fixture"), nil
		}
		switch req.URL.Path {
		case "/detail":
			return sourceFixtureResponse(req, http.StatusOK, detail), nil
		case "/player/" + sid:
			return sourceFixtureResponse(req, http.StatusOK, player), nil
		default:
			return sourceFixtureResponse(req, http.StatusServiceUnavailable, "sdk stage fixture"), nil
		}
	})
	task := Task{DramaID: "hongguo:" + sid, Index: 1, Chapter: Chapter{ID: providerChapterID(sourceHongguo, sid, vid), Source: sourceHongguo, CurrentEpisode: rawEpisode(1)}}
	script := `module.exports.resolveMedia=task=>host.finishMedia({url:task.chapter.videoUrl,referer:task.chapter.referer})`
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, script)
	media, err := d.resolveProviderMedia(ctx, task)
	if !errors.Is(err, errHongguoFullEpisodeUnverified) || media.URL != "" || calls != 2 {
		t.Fatalf("unverified numbered route must stop before playback: %v calls=%d", err, calls)
	}
	candidate, err := hongguoPublicWebMediaFromPage(player, sid, first)
	if err != nil || candidate.URL != "https://v.qznovelvod.com/episode.mp4" || !candidate.fullEpisodeUnverified {
		t.Fatal("numbered public candidate lost its identity or unverified status", err)
	}
	if _, err := hongguoPublicWebMediaFromPage(player, sid, second); err == nil {
		t.Fatal("wrong website identity accepted")
	}
	if _, err := hongguoPublicWebMediaFromPage(strings.Replace(player, `"height":1080`, `"height":1080,"drm":true`, 1), sid, first); err == nil {
		t.Fatal("protected media accepted")
	}
	task.Index = 2
	calls = 0
	if _, err := d.resolveProviderMedia(ctx, task); err == nil || calls < 1 {
		t.Fatal("mismatched selected episode accepted", err, calls)
	}
}

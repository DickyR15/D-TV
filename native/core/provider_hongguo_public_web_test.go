package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	openhongguo "github.com/beilunyang/openhongguo/sdk"
)

const publicWebDetailFixture = `<script>window._ROUTER_DATA={"loaderData":{"detail_page":{"isSuccess":true,"seriesDetail":{"series_id":"7710822671759461438","episode_cnt":2,"accessible_episode_cnt":1,"vid_list":["7710822671759461439","7710822671759461440"]}}}};</script>`
const publicWebPlayerFixture = `<script>window._ROUTER_DATA={"loaderData":{"player_page":{"series_id":"7710822671759461438","vid":"7710822671759461439","video_player_info":{"main_url":"https://v.qznovelvod.com/episode.mp4","height":1080,"duration":90}}}};</script>`

func TestHongguoPublicWebEpisodeScope(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	if !hongguoPublicWebEpisodeAllowed(publicWebDetailFixture,sid,vid) {
		t.Fatal("explicit public episode was not recognized")
	}
	if hongguoPublicWebEpisodeAllowed(publicWebDetailFixture,sid,"7710822671759461440") {
		t.Fatal("non-public episode was accepted")
	}
	for _, body := range []string{
		strings.Replace(publicWebDetailFixture,`"accessible_episode_cnt":1`,`"accessible_episode_cnt":0`,1),
		strings.Replace(publicWebDetailFixture,`"accessible_episode_cnt":1,`,"",1),
		strings.Replace(publicWebDetailFixture,"7710822671759461440",vid,1),
		strings.Replace(publicWebDetailFixture,`"isSuccess":true`,`"isSuccess":false`,1),
	} {
		if hongguoPublicWebEpisodeAllowed(body,sid,vid) {
			t.Fatal("invalid public scope was accepted")
		}
	}
}

func TestHongguoPublicWebRejectsProtectedOrWrongEpisode(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	if media, err := hongguoPublicWebMediaFromPage(publicWebPlayerFixture,sid,vid); err != nil || media.Quality != 1080 {
		t.Fatalf("public media not resolved: %v",err)
	}
	for _, body := range []string{
		strings.Replace(publicWebPlayerFixture,vid,"7710822671759461440",1),
		strings.Replace(publicWebPlayerFixture,`"height":1080`,`"height":1080,"drm":true`,1),
		strings.Replace(publicWebPlayerFixture,`"height":1080`,`"height":1080,"preview":true`,1),
		strings.Replace(publicWebPlayerFixture,"v.qznovelvod.com","qznovelvod.com.example.test",1),
	} {
		if _, err := hongguoPublicWebMediaFromPage(body,sid,vid); err == nil {
			t.Fatal("unsafe or mismatched media was accepted")
		}
	}
}

func TestHongguoPublicWebFallbackDuringSDKPlaybackCooldown(t *testing.T) {
	var requests int
	d := sourceFixtureDownloader(t,func(req *http.Request)(*http.Response,error){
		requests++
		if req.URL.Hostname() != "hongguoduanju.com" {
			t.Fatalf("unexpected host: %s",req.URL.Hostname())
		}
		switch req.URL.Path {
		case "/detail":
			return sourceFixtureResponse(req,http.StatusOK,publicWebDetailFixture),nil
		case "/player/7710822671759461438/7710822671759461439":
			return sourceFixtureResponse(req,http.StatusOK,publicWebPlayerFixture),nil
		default:
			t.Fatalf("unexpected request: %s",req.URL.Path)
			return nil,errors.New("unexpected request")
		}
	})
	d.hongguoSDKSession.recordPlaybackResult(openhongguo.ErrAnonymousLimited)
	ctx := context.WithValue(context.Background(),hongguoPlaybackOriginKey{},"resolve")
	task := Task{DramaID:"hongguo:7710822671759461438", Chapter:Chapter{VideoURL:"hongguo-cenc://7710822671759461439"}}
	media, err := d.resolveHongguoMedia(ctx,task)
	if err != nil || media.Quality != 1080 || requests != 2 {
		t.Fatalf("public fallback failed: quality=%d requests=%d err=%v",media.Quality,requests,err)
	}
	task.Chapter.VideoURL = "hongguo-cenc://7710822671759461440"
	_, err = d.resolveHongguoMedia(ctx,task)
	if !errors.Is(err,errHongguoSDKPlaybackCooling) || requests != 3 {
		t.Fatalf("non-public episode must stop at detail: requests=%d err=%v",requests,err)
	}
}

func TestHongguoPublicWebPortraitQualityAndBackups(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	body := strings.Replace(publicWebPlayerFixture, `"height":1080`, `"width":720,"height":1280,"backup_url":"https://b.qznovelvod.com/episode.mp4","backup_url_list":["https://b.qznovelvod.com/episode.mp4","https://c.qznovelvod.com/episode.mp4","https://qznovelvod.com.example.test/episode.mp4","https://d.qznovelvod.com:8080/episode.mp4"]`, 1)
	media, err := hongguoPublicWebMediaFromPage(body, sid, vid)
	if err != nil {
		t.Fatal(err)
	}
	if media.Quality != 720 || len(media.Variants) != 3 {
		t.Fatalf("quality=%d variants=%d", media.Quality, len(media.Variants))
	}
	if media.Variants[1].URL != "https://b.qznovelvod.com/episode.mp4" || media.Variants[2].URL != "https://c.qznovelvod.com/episode.mp4" {
		t.Fatal("backup route order or filtering incorrect")
	}
	body = strings.Replace(body, `"width":720`, `"width":480`, 1)
	if media, err := hongguoPublicWebMediaFromPage(body, sid, vid); err != nil || media.Quality != 480 {
		t.Fatalf("valid lower-quality portrait video rejected: %v", err)
	}
}

func TestHongguoPublicWebCountFormatsAndScopeErrors(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	stringCounts := strings.Replace(publicWebDetailFixture, `"episode_cnt":2`, `"episode_cnt":"2"`, 1)
	stringCounts = strings.Replace(stringCounts, `"accessible_episode_cnt":1`, `"accessible_episode_cnt":"1"`, 1)
	if err := hongguoPublicWebEpisodeScopeError(stringCounts, sid, vid); err != nil {
		t.Fatalf("decimal string counts should be accepted: %v", err)
	}
	for _, tc := range []struct {
		body string
		want string
	}{
		{strings.Replace(publicWebDetailFixture, `"episode_cnt":2`, `"episode_cnt":140`, 1), "episode_cnt=140，vid_list 長度=2"},
		{strings.Replace(publicWebDetailFixture, `"episode_cnt":2`, `"episode_cnt":true`, 1), "總集數缺失或無效"},
		{strings.Replace(publicWebDetailFixture, `"episode_cnt":2`, `"episode_cnt":2.5`, 1), "總集數缺失或無效"},
		{strings.Replace(publicWebDetailFixture, `"accessible_episode_cnt":1`, `"accessible_episode_cnt":0`, 1), "公開範圍不包含"},
		{strings.Replace(publicWebDetailFixture, `"accessible_episode_cnt":1`, `"accessible_episode_cnt":3`, 1), "公開集數缺失或無效"},
	} {
		err := hongguoPublicWebEpisodeScopeError(tc.body, sid, vid)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected %q, got %v", tc.want, err)
		}
	}
}

func TestHongguoPublicWebExplicitPublicOnlyList(t *testing.T) {
	const sid = "7710822671759461438"
	const vid1 = "7710822671759461439"
	const vid2 = "7710822671759461440"
	const vid3 = "7710822671759461441"
	const vid4 = "7710822671759461442"
	body := strings.Replace(publicWebDetailFixture, `"episode_cnt":2`, `"episode_cnt":140`, 1)
	body = strings.Replace(body, `"accessible_episode_cnt":1`, `"accessible_episode_cnt":3`, 1)
	body = strings.Replace(body, `"7710822671759461440"]`, `"7710822671759461440","7710822671759461441"]`, 1)
	for _, vid := range []string{vid1, vid2, vid3} {
		if err := hongguoPublicWebEpisodeScopeError(body, sid, vid); err != nil {
			t.Fatalf("explicitly listed public episode rejected: %v", err)
		}
	}
	if hongguoPublicWebEpisodeAllowed(body, sid, vid4) {
		t.Fatal("unlisted episode accepted")
	}
	for _, malformed := range []string{
		strings.Replace(body, `"accessible_episode_cnt":3`, `"accessible_episode_cnt":2`, 1),
		strings.Replace(body, `"accessible_episode_cnt":3`, `"accessible_episode_cnt":4`, 1),
		strings.Replace(body, `"accessible_episode_cnt":3,`, "", 1),
		strings.Replace(body, vid3, vid2, 1),
	} {
		if hongguoPublicWebEpisodeAllowed(malformed, sid, vid1) {
			t.Fatal("ambiguous public-only list accepted")
		}
	}
}

func TestHongguoPublicWebExactPlayerRoutes(t *testing.T) {
 const sid="7710822671759461438"
 const vid="7710822671759461439"
 for _,value:=range []string{"/player/"+sid+"/"+vid,"https://hongguoduanju.com/player/"+sid+"/"+vid}{
  body:=strings.Replace(publicWebDetailFixture,vid,value,1)
  if err:=hongguoPublicWebEpisodeScopeError(body,sid,vid);err!=nil{t.Fatalf("same series route rejected: %v",err)}
  if hongguoPublicWebEpisodeAllowed(body,sid,"7710822671759461440"){t.Fatal("non-public episode accepted")}
 }
 for _,value:=range []string{
  "/player/7710822671759461449/"+vid,
  "https://example.test/player/"+sid+"/"+vid,
  "/player/"+sid+"/1",
  "/player/"+sid+"/"+vid+"?token=fixture",
  "opaque-fixture",
 }{
  body:=strings.Replace(publicWebDetailFixture,vid,value,1)
  err:=hongguoPublicWebEpisodeScopeError(body,sid,vid)
  if err==nil||strings.Contains(err.Error(),value)||!strings.Contains(err.Error(),"格式="){t.Fatalf("unsafe or insufficient diagnostic: %v",err)}
 }
}

func TestHongguoOpaqueWebEpisodeFailsBeforePlayerRequest(t *testing.T) {
 const sid = "7710822671759461438"
 const vid = "7710822671759461439"
 const opaque = "opaque_fixture_12345_xyzabcdef"
 detail := strings.Replace(publicWebDetailFixture, vid, opaque, 1)
 requests := 0
 d := sourceFixtureDownloader(t, func(req *http.Request) (*http.Response, error) {
  requests++
  if req.URL.Path != "/detail" {
   t.Fatal("unverified episode must not request a player page")
  }
  return sourceFixtureResponse(req, http.StatusOK, detail), nil
 })
 _, err := d.verifyHongguoPublicWebEpisode(context.Background(), sid, vid)
 if err == nil || requests != 1 || !strings.Contains(err.Error(), "未確認對應關係") ||
    strings.Contains(err.Error(), opaque) {
  t.Fatalf("opaque episode scope was not rejected safely: requests=%d err=%v", requests, err)
 }
}

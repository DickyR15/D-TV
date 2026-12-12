package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestHongguoPlaybackWithoutModuleNeverUsesSDKOrPublicFallback(t *testing.T) {
 requests := 0
 d := sourceFixtureDownloader(t,func(req *http.Request)(*http.Response,error){
  requests++
  return sourceFixtureResponse(req,http.StatusNotFound,"unexpected playback request"),nil
 })
 d.hongguoSDKSession.recordPlaybackResult(openhongguo.ErrAnonymousLimited)
 task := Task{DramaID:"hongguo:7710822671759461438", Chapter:Chapter{ID:providerChapterID(sourceHongguo,"7710822671759461438","7710822671759461439"),Source:sourceHongguo,VideoURL:"hongguo-cenc://7710822671759461439"}}
 for _,origin:=range []string{"resolve","preload","prepareHandoff","playback_or_other"}{
  ctx:=context.WithValue(context.Background(),hongguoPlaybackOriginKey{},origin)
  if _,err:=d.resolveProviderMedia(ctx,task);!errors.Is(err,errHongguoManifestPlaybackMissing){t.Fatalf("%s: missing module did not stop: %v",origin,err)}
  if _,err:=d.resolveHongguoMedia(ctx,task);!errors.Is(err,errHongguoManifestPlaybackMissing){t.Fatalf("%s: compatibility entry did not stop: %v",origin,err)}
 }
 if requests!=0{t.Fatalf("missing module sent %d network requests",requests)}
}
func TestHongguoPublicWebPortraitQualityAndBackups(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	body := strings.Replace(publicWebPlayerFixture, `"height":1080`, `"width":720,"height":1280,"backup_url":"https://b.qznovelvod.com/episode.mp4","backup_url_list":["https://b.qznovelvod.com/episode.mp4","https://c.qznovelvod.com/episode.mp4","https://qznovelvod.com.example.test/episode.mp4","https://d.qznovelvod.com:8080/episode.mp4"]`, 1)
	media, err := hongguoPublicWebMediaFromPage(body, sid, vid)
	if err != nil {
		t.Fatal(err)
	}
	if !media.fullEpisodeUnverified {
		t.Fatal("public metadata duration must not establish full-episode verification")
	}
	for _, variant := range media.Variants {
		if !variant.fullEpisodeUnverified {
			t.Fatal("backup lost unverified episode provenance")
		}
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

func TestHongguoPublicWebProductionDirectModule(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	calls := 0
	d := sourceFixtureDownloader(t, func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "hongguoduanju.com" {
			t.Fatal("unexpected upstream host")
		}
		switch req.URL.Path {
		case "/detail":
			return sourceFixtureResponse(req, http.StatusOK, publicWebDetailFixture), nil
		case "/player/" + sid + "/" + vid:
			return sourceFixtureResponse(req, http.StatusOK, publicWebPlayerFixture), nil
		default:
			t.Fatal("unexpected upstream path")
			return nil, errors.New("unexpected request")
		}
	})
	task := Task{DramaID: "hongguo:" + sid, Chapter: Chapter{ID: providerChapterID(sourceHongguo, sid, vid), Source: sourceHongguo, VideoURL: "hongguo-cenc://" + vid}}
	script := `module.exports.resolveMedia=task=>host.finishMedia({url:task.chapter.videoUrl,referer:task.chapter.referer})`
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, script)
	media, err := d.resolveProviderMedia(ctx, task)
	if !errors.Is(err, errHongguoFullEpisodeUnverified) || media.URL != "" || calls != 2 {
		t.Fatalf("unverified direct module must stop before playback: calls=%d err=%v", calls, err)
	}
	candidate, err := hongguoPublicWebMediaFromPage(publicWebPlayerFixture, sid, vid)
	if err != nil || candidate.URL != "https://v.qznovelvod.com/episode.mp4" || candidate.Quality != 1080 || !candidate.fullEpisodeUnverified {
		t.Fatal("public candidate metadata or unverified status lost", err)
	}
}

func TestHongguoPublicWebReaderCancellation(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	for _, stage := range []int{0, 1, 2} {
		ctx, cancel := context.WithCancel(context.Background())
		if stage == 0 {
			cancel()
		}
		calls := 0
		media, err := verifyHongguoPublicWebEpisodeWithReader(ctx, sid, vid, 1, func(_ context.Context, _, _ string) (string, error) {
			calls++
			if calls == stage {
				cancel()
				return "", errors.New("late transport error")
			}
			return publicWebDetailFixture, nil
		})
		cancel()
		if !errors.Is(err, context.Canceled) || media.URL != "" || calls != stage {
			t.Fatalf("stage=%d calls=%d error=%v", stage, calls, err)
		}
	}
}

func TestHongguoPublicWebReaderDeadline(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	calls := 0
	media, err := verifyHongguoPublicWebEpisodeWithReader(ctx, sid, vid, 1, func(ctx context.Context, _, _ string) (string, error) {
		calls++
		<-ctx.Done()
		return "", errors.New("late transport error")
	})
	if !errors.Is(err, context.DeadlineExceeded) || media.URL != "" || calls != 1 {
		t.Fatalf("deadline masked: calls=%d error=%v", calls, err)
	}
}

func TestHongguoPublicEmbeddedPreviewDurationNotFullEpisodeProof(t *testing.T) {
	const sid = "7710822671759461438"
	const vid = "7710822671759461439"
	for _, duration := range []string{"10", "90", "0"} {
		body := strings.Replace(publicWebPlayerFixture, `"duration":90`, `"duration":`+duration, 1)
		media, err := hongguoPublicWebMediaFromPage(body, sid, vid)
		if err != nil || !media.fullEpisodeUnverified {
			t.Fatal("declared duration must not establish full episode", err)
		}
	}
}

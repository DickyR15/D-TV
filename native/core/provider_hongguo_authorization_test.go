package core

import (
 "errors"
 "fmt"
 "testing"
 "time"

 openhongguo "github.com/beilunyang/openhongguo/sdk"
)

func TestHongguoAuthorizationUIClassification(t *testing.T) {
 for _,tc:=range []struct{err error;want string}{
  {openhongguo.ErrDRMProtected,"hongguo_protected_media"},
  {openhongguo.ErrSignatureRejected,"hongguo_signature_rejected"},
  {openhongguo.ErrAuthenticationRequired,"hongguo_authentication_required"},
  {errManifestPlaybackLogin,"hongguo_authentication_required"},
  {errManifestPlaybackInvocation,""},
  {errHongguoFullEpisodeUnverified,"hongguo_full_episode_unverified"},
  {errHongguoPublicMediaMissing,"hongguo_full_episode_unavailable"},
  {openhongguo.ErrChallengeRequired,"hongguo_verification_required"},
  {openhongguo.ErrAnonymousLimited,""},
  {openhongguo.ErrTransport,""},
 } {
  if got:=hongguoAuthorizationFailureCode(fmt.Errorf("wrapped: %w",tc.err));got!=tc.want{t.Fatalf("got %q want %q",got,tc.want)}
 }
}

func TestHongguoProtectedResultsUseTypedFailure(t *testing.T) {
 req:=hongguoPlaybackRequest{seriesID:"1",videoID:"2"}
 _,err:=hongguoModuleMedia(req,hongguoModuleResult{Version:1,SeriesID:"1",VideoID:"2",Protected:true})
 if !errors.Is(err,openhongguo.ErrDRMProtected){t.Fatalf("protected result: %v",err)}
 raw:=`{"parse":0,"url":"https://example.test/full.mp4","header":{},"decryptionKey":"fixture","quality":1080,"expiresAt":1700000030000,"episodeId":"2","danmakuId":"hongguo:1:2"}`
 got,err:=decodeHongguoJSPlaybackResult(raw,req,time.UnixMilli(1700000000000))
 if !errors.Is(err,openhongguo.ErrDRMProtected)||len(got.Streams)!=0{t.Fatalf("protected result crossed playback boundary: %v",err)}
}

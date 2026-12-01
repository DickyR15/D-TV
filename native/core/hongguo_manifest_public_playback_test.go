package core

import(
 "context"
 "errors"
 "testing"
)
func TestManifestPublicPlaybackIndependent(t *testing.T){
 task,approved:=manifestV1PlaybackFixture()
 script:=`module.exports.resolveMedia=task=>host.finishMedia({url:task.chapter.videoUrl,referer:task.chapter.referer})`
 ctx:=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls:=0
 lookup:=func(_ context.Context,series,video string)(providerMedia,error){
  calls++
  if series!=approved.SeriesID||video!=approved.VideoID{t.Fatal("wrong episode requested")}
  return approved.Media,nil
 }
 media,jsOK,e:=manifestPublicPlayback(ctx,task,script,lookup)
 if e!=nil||!jsOK||media.URL!=approved.Media.URL||calls!=1{t.Fatal("public media not resolved independently",e,calls)}
 task.Chapter.VIP=true
 if _,_,e=manifestPublicPlayback(ctx,task,script,lookup);e==nil||calls!=1{t.Fatal("protected episode requested")}
 task.Chapter.VIP=false
 denied:=errors.New("public scope not established")
 if _,_,e=manifestPublicPlayback(ctx,task,script,func(context.Context,string,string)(providerMedia,error){return providerMedia{},denied});!errors.Is(e,denied){t.Fatal("unverified scope accepted")}
}

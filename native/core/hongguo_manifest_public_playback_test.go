package core

import(
 "context"
 "errors"
 "testing"
)
func TestManifestPublicPlaybackIndependent(t *testing.T){
 task,approved:=manifestV1PlaybackFixture()
 task.Chapter.VideoURL=approved.Media.URL
 task.Chapter.Referer=approved.Media.Referer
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

func TestManifestJSFirstNoPreResolvedMedia(t *testing.T){
 task,approved:=manifestV1PlaybackFixture()
 task.Chapter.VideoURL=""
 script:=`module.exports.resolveMedia=task=>{if(task.chapter.videoUrl!=="")throw Error("pre-resolved URL injected");return {url:"https://media.example.test/approved.mp4"}}`
 ctx:=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls:=0
 verify:=func(context.Context,string,string)(providerMedia,error){calls++;return approved.Media,nil}
 media,jsOK,e:=manifestPublicPlayback(ctx,task,script,verify)
 if e!=nil||!jsOK||media.URL!=approved.Media.URL||calls!=1{t.Fatal("JS first route failed",e,calls)}
 script=`module.exports.resolveMedia=()=>{throw Error("fixture failure")}`
 ctx=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls=0
 media,jsOK,e=manifestPublicPlayback(ctx,task,script,verify)
 if e==nil||jsOK||calls!=0||media.URL!=""{t.Fatal("module failure reached public fallback",e,calls)}
 script=`module.exports.resolveMedia=()=>({url:"https://other.example.test/denied.mp4"})`
 ctx=context.WithValue(context.Background(),manifestRankingScriptKey{},script)
 calls=0
 if _,e=manifestV1ResolveDirect(ctx,task,script,func(context.Context)(providerMedia,error){calls++;return approved.Media,nil});e==nil||calls!=1{t.Fatal("unapproved module media accepted",e,calls)}
}

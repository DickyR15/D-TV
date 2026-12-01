package core

import (
 "context"
 "errors"
)

// This route resolves only independently verified, publicly available media.
// The module is not given network credentials or the ability to create access.
type manifestPublicAttemptKey struct{}
type manifestPublicAttempt struct{ err error }
type manifestPublicLookup func(context.Context,string,string)(providerMedia,error)

func manifestPublicPlaybackIdentity(task Task)(string,string,bool){
 source,series,ok:=splitProviderDramaID(task.DramaID)
 if !ok||source!=sourceHongguo||hongguoExactID(series)==""||task.Chapter.VIP{return "","",false}
 video:=hongguoChapterVideoID(series,task.Chapter)
 if video==""||task.Chapter.ID!=providerChapterID(sourceHongguo,series,video){return "","",false}
 return series,video,true
}

func manifestPublicPlayback(ctx context.Context,task Task,script string,lookup manifestPublicLookup)(providerMedia,bool,error){
 series,video,ok:=manifestPublicPlaybackIdentity(task)
 if !ok||script==""||lookup==nil{return providerMedia{},false,errors.New("public module route unavailable")}
 // Start JS before asking the independent verifier for media.
 var approved providerMedia
 var lookupErr error
 lookedUp:=false
 verify:=func(callCtx context.Context)(providerMedia,error){
  if !lookedUp{
   lookedUp=true
   approved,lookupErr=lookup(callCtx,series,video)
  }
  return approved,lookupErr
 }
 media,e:=manifestV1ResolveDirect(ctx,task,script,verify)
 if ctx.Err()!=nil{return providerMedia{},false,ctx.Err()}
 if e==nil{return media,true,nil}
 // Keep the independently authorized public fallback, without invoking JS
 // again on a pre-resolved URL.
 approved,e=verify(ctx)
 if e!=nil{return providerMedia{},false,e}
 return approved,false,nil
}

func (d *Downloader) resolveHongguoInteractiveManifest(ctx context.Context,task Task)(context.Context,providerMedia,bool,error){
 script,_:=ctx.Value(manifestRankingScriptKey{}).(string)
 if _,_,ok:=manifestPublicPlaybackIdentity(task);!ok||script==""{
  return ctx,providerMedia{},false,nil
 }
 media,jsOK,e:=manifestPublicPlayback(ctx,task,script,d.verifyHongguoPublicWebEpisode)
 if e!=nil{
  if ctx.Err()!=nil{return ctx,providerMedia{},false,ctx.Err()}
  d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_public_route",Source:sourceHongguo,Message:"stage=public_scope_unverified sdk_retained=true"})
  return context.WithValue(ctx,manifestPublicAttemptKey{},manifestPublicAttempt{err:e}),providerMedia{},false,nil
 }
 message:="stage=public_media_approved js_validated=false backend=public_fallback sdk_invoked=false"
 if jsOK{message="stage=public_media_approved js_validated=true backend=js_first sdk_invoked=false"}
 d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_public_route",Source:sourceHongguo,Message:message})
 return ctx,media,true,nil
}

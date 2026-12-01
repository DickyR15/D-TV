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
 // The caller's native verifier, not the script, establishes public scope.
 media,e:=lookup(ctx,series,video)
 if e!=nil{return providerMedia{},false,e}
 if e=ctx.Err();e!=nil{return providerMedia{},false,e}
 resolved,e:=manifestV1FinalizeNativePlayback(ctx,task,media,script)
 if ctx.Err()!=nil{return providerMedia{},false,ctx.Err()}
 if e!=nil{
  // The exact already-approved media remains playable. A JS failure does
  // not authorize another URL or cause a second provider request.
  return media,false,nil
 }
 return resolved,true,nil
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
 message:="stage=public_media_approved js_validated=false sdk_invoked=false"
 if jsOK{message="stage=public_media_approved js_validated=true sdk_invoked=false"}
 d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_public_route",Source:sourceHongguo,Message:message})
 return ctx,media,true,nil
}

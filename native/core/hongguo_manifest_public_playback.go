package core

import (
 "context"
 "errors"
)

// This route resolves only independently verified, publicly available media.
// The module is not given network credentials or the ability to create access.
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
 // Do not resolve or return a public fallback if the module failed. If
 // the verifier already ran, preserve its independent denial or error.
 if lookedUp&&lookupErr!=nil{return providerMedia{},false,lookupErr}
 return providerMedia{},false,e
}

func (d *Downloader) resolveHongguoInteractiveManifest(ctx context.Context,task Task)(context.Context,providerMedia,bool,error){
 script,_:=ctx.Value(manifestRankingScriptKey{}).(string)
 if _,_,ok:=manifestPublicPlaybackIdentity(task);!ok||script==""{
  return ctx,providerMedia{},false,nil
 }
 media,jsOK,e:=manifestPublicPlayback(ctx,task,script,d.verifyHongguoPublicWebEpisode)
 if e!=nil{
  if ctx.Err()!=nil{return ctx,providerMedia{},false,ctx.Err()}
  d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_public_route",Source:sourceHongguo,Message:"stage=module_resolution_failed sdk_invoked=false"})
  return ctx,providerMedia{},false,e
 }
 if !jsOK{return ctx,providerMedia{},false,errHongguoManifestPlaybackUnavailable}
 message:="stage=public_media_approved js_validated=true backend=js_only sdk_invoked=false"
 d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_public_route",Source:sourceHongguo,Message:message})
 return ctx,media,true,nil
}

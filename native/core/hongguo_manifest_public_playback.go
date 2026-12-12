package core

import (
 "context"
 "errors"
 "fmt"
 "strconv"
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
 // Verify the exact public episode before projecting its media into JS.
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
 // The resolver's own bounded context can expire before the caller's.
 // Preserve that deadline rather than masking it with an upstream error.
 if errors.Is(e,context.DeadlineExceeded)||errors.Is(e,context.Canceled){return providerMedia{},false,e}
 // A failed module must never return the independently verified media as
 // a fallback. Preserve the verifier's denial or error.
 if lookedUp&&lookupErr!=nil{return providerMedia{},false,lookupErr}
 return providerMedia{},false,e
}

func (d *Downloader) resolveHongguoInteractiveManifest(ctx context.Context,task Task)(context.Context,providerMedia,bool,error){
 script,_:=ctx.Value(manifestRankingScriptKey{}).(string)
 if _,_,ok:=manifestPublicPlaybackIdentity(task);!ok||script==""{
  return ctx,providerMedia{},false,nil
 }
 // Require the explicit App episode number to agree with the selected
 // episode. The numbered public link is independent of the App video ID.
 number:=0
 if task.Index>0 && task.Chapter.EpisodeString(0)==strconv.Itoa(task.Index){number=task.Index}
 lookup:=func(ctx context.Context,series,video string)(providerMedia,error){
  candidate,err:=d.verifyHongguoPublicWebEpisodeNumber(ctx,series,video,number)
  if err!=nil{
   d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_public_verification",Source:sourceHongguo,Message:fmt.Sprintf("episode=%d result=%s",number,manifestPublicVerificationCode(err))})
  }else{
   d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_public_verification",Source:sourceHongguo,Message:fmt.Sprintf("episode=%d result=public_candidate quality=%d duration_ms=%d full_episode_verified=false",number,candidate.Quality,candidate.Duration.Milliseconds())})
  }
  return candidate,err
 }
 media,jsOK,e:=manifestPublicPlayback(ctx,task,script,lookup)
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

 // Only fixed diagnostic codes are logged; never log URLs, raw page contents,
 // tokens or provider error strings.
 func manifestPublicVerificationCode(err error) string {
  switch {
  case errors.Is(err,context.Canceled):return "canceled"
  case errors.Is(err,context.DeadlineExceeded):return "timeout"
  case errors.Is(err,errHongguoPublicMediaMissing):return "public_media_missing"
  default:return "public_verification_failed"
  }
 }

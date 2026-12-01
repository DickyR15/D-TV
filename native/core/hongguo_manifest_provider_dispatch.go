package core

import "context"

// Keep interactive module dispatch in the provider layer, not the player.
// The production module backend currently supports independently verified
// public clear media only. A complete upstream App backend is not installed.
type manifestPlaybackBackend interface {
 resolve(context.Context,Task)(context.Context,providerMedia,bool,error)
}
type manifestPublicBackend struct { downloader *Downloader }
func (b manifestPublicBackend) resolve(ctx context.Context,task Task)(context.Context,providerMedia,bool,error){
 return b.downloader.resolveHongguoInteractiveManifest(ctx,task)
}
type manifestNativePlayback func(context.Context,Task)(providerMedia,error)

// One dispatch point also makes the fallback contract testable without a
// network request. An authorized native result is retained on module failure.
func dispatchManifestPlayback(ctx context.Context,task Task,backend manifestPlaybackBackend,native manifestNativePlayback,log func(string))(providerMedia,error){
 if e:=ctx.Err();e!=nil{return providerMedia{},e}
 var media providerMedia
 var resolved bool
 var err error
 if backend!=nil{
  ctx,media,resolved,err=backend.resolve(ctx,task)
  if err!=nil{return providerMedia{},err}
  if e:=ctx.Err();e!=nil{return providerMedia{},e}
  if resolved{return media,nil}
 }
 media,err=native(ctx,task)
 if err!=nil{
  log("stage=native_resolution_failed")
  return providerMedia{},err
 }
 if e:=ctx.Err();e!=nil{return providerMedia{},e}
 if script,ok:=ctx.Value(manifestRankingScriptKey{}).(string);ok{
  selected,jsErr:=manifestV1FinalizeNativePlayback(ctx,task,media,script)
  if e:=ctx.Err();e!=nil{return providerMedia{},e}
  if jsErr==nil{log("stage=direct_media_validated backend=manifest_v1");return selected,nil}
  log("stage=native_media_retained backend=native js_status="+manifestPlaybackErrorCode(jsErr))
 }
 return media,nil
}

func (d *Downloader) resolveHongguoManifestProvider(ctx context.Context,task Task)(providerMedia,error){
 origin:=hongguoPlaybackRequestOrigin(ctx)
 script,_:=ctx.Value(manifestRankingScriptKey{}).(string)
 if script==""||(origin!="resolve"&&origin!="prepareHandoff"){
  return d.resolveHongguoMedia(ctx,task)
 }
 return dispatchManifestPlayback(ctx,task,manifestPublicBackend{downloader:d},d.resolveHongguoMedia,func(message string){
  d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_resolve",Source:sourceHongguo,Message:message})
 })
}

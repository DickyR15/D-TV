package core

import(
 "context"
 "encoding/json"
 "errors"
 "time"
 "github.com/dop251/goja"
)

// JS is invoked first, but only independently verified public clear media
// can reach the player. No App registration, signing, or decryption host.
type manifestDirectVerifier func(context.Context)(providerMedia,error)
func manifestV1ResolveDirect(parent context.Context,task Task,script string,verify manifestDirectVerifier)(media providerMedia,err error){
 series,video,ok:=manifestPublicPlaybackIdentity(task)
 if !ok||verify==nil||len(script)==0||len(script)>512<<10||len(task.Chapter.VideoURL)>8192||len(task.Chapter.Referer)>2048{
  return media,errors.New("紅果 JS 播放參數無效")
 }
 if trusted,_:=parent.Value(manifestRankingScriptKey{}).(string);trusted!=script{
  return media,errors.New("紅果模組未驗證")
 }
 input,e:=manifestV1PlaybackTask(task,manifestV1ApprovedPlayback{SeriesID:series,VideoID:video,Media:providerMedia{URL:task.Chapter.VideoURL,Referer:task.Chapter.Referer}})
 if e!=nil{return media,e}
 encoded,e:=json.Marshal(input);if e!=nil||len(encoded)>16<<10{return media,errors.New("紅果 JS 播放參數無效")}
 r,e:=newManifestV1RuntimeWithTimeout(parent,10*time.Second);if e!=nil{return media,e}
 defer func(){if e:=r.close();e!=nil{media,err=providerMedia{},e}}()
 vm:=r.vm
 var approved providerMedia
 var verifyErr error
 checked:=false
 check:=func()(providerMedia,error){
  if !checked{checked=true;approved,verifyErr=verify(r.ctx)}
  return approved,verifyErr
 }
 if e=r.host.Set("finishMedia",func(call goja.FunctionCall)goja.Value{
  obj,ok:=call.Argument(0).(*goja.Object);if !ok{panic(vm.NewTypeError("invalid media"))}
  for _,key:=range obj.Keys(){if key!="url"&&key!="referer"{panic(vm.NewTypeError("unsupported media field"))}}
  v:=obj.Get("url");if v==nil||goja.IsUndefined(v)||goja.IsNull(v){panic(vm.NewTypeError("URL required"))}
  current,e:=check();if e!=nil{panic(vm.NewTypeError("public media not verified"))}
  if current.URL!=v.String(){panic(vm.NewTypeError("media URL mismatch"))}
  if _,e=manifestV1SelectApprovedMedia(json.RawMessage(mustManifestURL(current.URL)),current);e!=nil{panic(vm.NewTypeError("media not approved"))}
  return vm.ToValue(map[string]any{"url":current.URL,"referer":current.Referer,"quality":current.Quality,"durationMs":current.Duration.Milliseconds()})
 });e!=nil{return media,e}
 if e=r.load(script);e!=nil{return media,e}
 if e=vm.Set("__manifestTask",string(encoded));e!=nil{return media,e}
 result,e:=vm.RunString(`(function(){
  if(typeof module.exports.resolveMedia!=="function")throw Error("missing resolveMedia");
  const result=module.exports.resolveMedia(JSON.parse(__manifestTask));
  if(!result||typeof result.then==="function")throw Error("synchronous result required");
  return JSON.stringify(result);
 })()`)
 if e!=nil{return media,manifestPlaybackInvocationError(r.ctx,e)}
 if len(result.String())>32<<10{return media,errors.New("紅果 JS 播放回應大小無效")}
 current,e:=check();if e!=nil{return media,e}
 selected,e:=manifestV1SelectApprovedMedia(json.RawMessage(result.String()),current)
 if e!=nil{return media,e}
 if selected.URL!=current.URL{return media,errors.New("紅果媒體主線路不符")}
 return current,nil
}

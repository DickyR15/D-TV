package core

import(
 "context"
 "encoding/json"
 "errors"
 "time"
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
 encoded,e:=json.Marshal([]any{input});if e!=nil||len(encoded)>16<<10{return media,errors.New("紅果 JS 播放參數無效")}
 r,e:=newManifestV1RuntimeWithTimeout(parent,10*time.Second);if e!=nil{return media,e}
 defer func(){if e:=r.close();e!=nil{media,err=providerMedia{},e}}()
 var approved providerMedia
 var verifyErr error
 checked:=false
 check:=func()(providerMedia,error){
  if !checked{checked=true;approved,verifyErr=verify(r.ctx)}
  return approved,verifyErr
 }
 if e=installManifestApprovedMediaHost(r,check);e!=nil{return media,e}
 if e=installManifestPublicMediaRead(r,series,video,check);e!=nil{return media,e}
 if e=r.load(script);e!=nil{return media,e}
 result,e:=r.callProviderExport("resolveMedia",encoded)
 if e!=nil{return media,manifestPlaybackInvocationError(r.ctx,e)}
 if len(result)>32<<10{return media,errors.New("紅果 JS 播放回應大小無效")}
 current,e:=check();if e!=nil{return media,e}
 selected,e:=manifestV1SelectApprovedMedia(result,current)
 if e!=nil{return media,e}
 if selected.URL!=current.URL{return media,errors.New("紅果媒體主線路不符")}
 return current,nil
}

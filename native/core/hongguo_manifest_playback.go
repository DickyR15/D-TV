package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/dop251/goja"
)

// The API 1 playback adapter accepts only media already independently
// authorized for this exact episode. A module cannot grant an entitlement,
// acquire a session, change a native URL, or supply a decryption key.
type manifestV1ApprovedPlayback struct {
	SeriesID string
	VideoID string
	Media providerMedia
}

func manifestV1PlaybackTask(task Task, approved manifestV1ApprovedPlayback) (map[string]any,error) {
	source, series, ok := splitProviderDramaID(task.DramaID)
	video := hongguoChapterVideoID(series, task.Chapter)
	if !ok || source != sourceHongguo || hongguoExactID(series)=="" ||
		video=="" || series!=approved.SeriesID || video!=approved.VideoID ||
		task.Chapter.ID!=providerChapterID(sourceHongguo,series,video) ||
		task.Chapter.VIP {
		return nil, errors.New("紅果播放授權與所選分集不符")
	}
	// Preserve the upstream task field names; never expose local output paths,
	// credentials, or the original chapter's transport fields to JavaScript.
	// Supply only the independently resolved clear-media URL.
	return map[string]any{
		"dramaId":task.DramaID, "dramaTitle":task.DramaTitle,
		"index":task.Index, "total":task.Total,
		"releaseStatus":task.ReleaseStatus,"downloadQuality":task.DownloadQuality,
		"chapter":map[string]any{
			"id":task.Chapter.ID,"source":sourceHongguo,"title":task.Chapter.Title,
			"currentEpisode":task.Chapter.CurrentEpisode,"vip":false,
			"videoUrl":approved.Media.URL,"referer":approved.Media.Referer,
		},
	},nil
}

// The return value is a selection, not a new media authorization. Match an
// exact native-approved HTTPS URL and retain the native object's attributes.
// Do not accept JS-supplied variants, credentials, playlists or keys.
func manifestV1SelectApprovedMedia(raw json.RawMessage, approved providerMedia) (providerMedia,error) {
	if len(raw)==0 || len(raw)>32<<10 {return providerMedia{},errors.New("紅果 JS 播放回應大小無效")}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw,&fields)!=nil || fields==nil {return providerMedia{},errors.New("紅果 JS 播放回應格式無效")}
	for field := range fields {
		switch field {
		case "url","quality","durationMs","referer":
		default:return providerMedia{},errors.New("紅果 JS 播放回應含未授權欄位")
		}
	}
	var selected string
	if json.Unmarshal(fields["url"],&selected)!=nil || selected=="" {
		return providerMedia{},errors.New("紅果 JS 未提供可驗證的影片網址")
	}
	u,err:=url.Parse(selected)
	if err!=nil || u.Scheme!="https" || u.Hostname()=="" || u.User!=nil || u.Fragment!="" || !isProviderHTTPMediaURL(selected) {
		return providerMedia{},errors.New("紅果 JS 播放網址無效")
	}
	if rawQuality,ok:=fields["quality"];ok {
		var quality int
		if json.Unmarshal(rawQuality,&quality)!=nil || quality<0 {return providerMedia{},errors.New("紅果 JS 畫質格式無效")}
	}
	if rawDuration,ok:=fields["durationMs"];ok {
		var duration int64
		if json.Unmarshal(rawDuration,&duration)!=nil || duration<0 {return providerMedia{},errors.New("紅果 JS 影片長度格式無效")}
	}
	candidates:=append([]providerMedia{approved},approved.Variants...)
	for _, candidate:=range candidates {
		if candidate.URL==selected && candidate.credentials==nil &&
			len(candidate.HLSKey)==0 && len(candidate.CENCKey)==0 && candidate.Playlist=="" {
			if rawReferer,ok:=fields["referer"];ok {
                var referer string
                if json.Unmarshal(rawReferer,&referer)!=nil||(referer!=""&&referer!=candidate.Referer){return providerMedia{},errors.New("紅果 JS 媒體來源不符")}
            }
            candidate.Variants=nil
			return candidate,nil
		}
	}
	return providerMedia{},errors.New("紅果 JS 影片不在已授權的分集清單")
}

// Production entry accepts only the reviewed pinned module and a native
// authorization result. The live caller may supply a clear-media result
// from an existing native resolver; no new upstream session is created.
func verifiedManifestV1Playback(ctx context.Context, script string, task Task, approved manifestV1ApprovedPlayback)(providerMedia,error){
	sum:=sha256.Sum256([]byte(script))
	trusted, _ := ctx.Value(manifestRankingScriptKey{}).(string)
	if len(script)==0 || len(script)>512<<10 || (hex.EncodeToString(sum[:])!=manifestHongguoDigest && trusted!=script) {
		return providerMedia{},errors.New("紅果模組 SHA-256 不符")
	}
	return manifestV1PlaybackOffline(ctx,script,task,approved)
}

// Separate private fixture seam; intentionally no HTTP, signing, registration,
// authentication or media decryption host functions.
func manifestV1PlaybackOffline(parent context.Context, script string, task Task, approved manifestV1ApprovedPlayback)(media providerMedia,err error){
	input,e:=manifestV1PlaybackTask(task,approved)
	if e!=nil{return media,e}
	if len(script)==0 || len(script)>512<<10{return media,errors.New("紅果 JS 大小無效")}
	if _,e:=manifestV1SelectApprovedMedia(json.RawMessage(mustManifestURL(approved.Media.URL)),approved.Media);e!=nil{return media,errors.New("紅果尚未取得可供 JS 介接的明文影片")}
	if approved.Media.credentials!=nil||len(approved.Media.HLSKey)!=0||len(approved.Media.CENCKey)!=0||approved.Media.Playlist!=""{return media,errors.New("紅果影片需要原生授權播放器")}
	runtime,e:=newManifestV1Runtime(parent)
	if e!=nil{return media,e}
	defer func(){if e:=runtime.close();e!=nil{media,err=providerMedia{},e}}()
	vm:=runtime.vm
	host:=runtime.host
	// The upstream direct-media branch calls finishMedia. This host
	// confirms the exact existing URL, never opens or fetches it.
	if e:=host.Set("finishMedia",func(call goja.FunctionCall)goja.Value{
		obj,ok:=call.Argument(0).(*goja.Object)
		if !ok{panic(vm.NewTypeError("invalid media"))}
		for _,key:=range obj.Keys(){if key!="url"&&key!="referer"{panic(vm.NewTypeError("unsupported media field"))}}
		selected:=obj.Get("url")
		if selected==nil||selected.String()!=approved.Media.URL{panic(vm.NewTypeError("media URL mismatch"))}
		return vm.ToValue(map[string]any{"url":approved.Media.URL,"referer":approved.Media.Referer,"quality":approved.Media.Quality,"durationMs":approved.Media.Duration.Milliseconds()})
	});e!=nil{return media,e}
	if e:=runtime.load(script);e!=nil{return media,errors.New("紅果 JS 初始化失敗")}
	encoded,e:=json.Marshal(input)
	if e!=nil || len(encoded)>16<<10{return media,errors.New("紅果播放參數無效")}
	if e=vm.Set("__manifestTask",string(encoded));e!=nil{return media,e}
	value,e:=vm.RunString(`(function(){
		if(typeof module.exports.resolveMedia!=="function")throw Error("missing resolveMedia");
		const result=module.exports.resolveMedia(JSON.parse(__manifestTask));
		if(!result||typeof result.then==="function")throw Error("synchronous result required");
		return JSON.stringify(result);
	})()`)
	if e!=nil{return media,manifestPlaybackInvocationError(runtime.ctx,e)}
	return manifestV1SelectApprovedMedia(json.RawMessage(value.String()),approved.Media)
}

func mustManifestURL(address string) []byte {
	raw,_:=json.Marshal(map[string]string{"url":address})
	return raw
}

// In the production playback path, never replace an existing native plan
// or retry the network merely because a module cannot handle its media.
func manifestV1FinalizeNativePlayback(ctx context.Context, task Task, media providerMedia, script string)(providerMedia,error){
	source,series,ok:=splitProviderDramaID(task.DramaID)
	if !ok||source!=sourceHongguo{return media,errors.New("invalid playback source")}
	approved:=manifestV1ApprovedPlayback{SeriesID:series,VideoID:hongguoChapterVideoID(series,task.Chapter),Media:media}
	selected,err:=verifiedManifestV1Playback(ctx,script,task,approved)
	if err!=nil{return media,err}
	if selected.URL!=media.URL{return media,errors.New("native primary media mismatch")}
	return media,nil
}

package core

import (
 "context"
 "encoding/hex"
 "encoding/json"
 "errors"
 "strings"
 "strconv"
 "time"

 "github.com/dop251/goja"
)

// Bridge only the metadata fields from a successful existing native
// request. No new endpoints, authorization headers, device IDs, media
// URLs, tokens or cryptographic material enter the module.
func manifestMetadataRow(row map[string]any) map[string]any {
 out:=map[string]any{}
 for _,key:=range []string{"series_id_str","series_id","series_title","series_name","title","name","series_cover","cover","series_intro","video_desc","episode_cnt","episode_right_text","series_status","category_name","categoryName","category","score","series_play_cnt","play_cnt"}{
  if value:=mapString(row,key);value!=""&&len(value)<=8192{out[key]=value}
 }
 return out
}

func manifestMetadataDetailProjection(result map[string]any) map[string]any{
 row:=nestedMap(result,"data","video_data")
 projected:=manifestMetadataRow(row)
 videos:=[]map[string]any{}
 for _,value:=range anyList(row["video_list"]){
  video,ok:=value.(map[string]any);if !ok{continue}
  item:=map[string]any{}
  for _,key:=range []string{"vid","vid_index","series_id"}{if s:=mapString(video,key);s!=""{item[key]=s}}
  if v,ok:=video["vertical"].(bool);ok{item["vertical"]=v}
  videos=append(videos,item)
 }
 projected["video_list"]=videos
 return map[string]any{"data":map[string]any{"video_data":projected}}
}

// Only internal data parsers of the exact pinned release are callable by
// the application. The VM never has a fetch, signing or playback host.
func manifestMetadataParse(parent context.Context,script,method string,input any,argument string)(result json.RawMessage,err error){
 if len(script)==0||len(script)>512<<10{return nil,errors.New("invalid module")}
 switch method{case "searchRows","detail","detailExport":default:return nil,errors.New("unsupported metadata parser")}
 payload,e:=json.Marshal(input);if e!=nil||len(payload)>1<<20{return nil,errors.New("metadata input limit")}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 if ctx.Err()!=nil{return nil,ctx.Err()}
 vm:=goja.New();vm.SetMaxCallStackSize(256)
 done:=make(chan struct{});stop:=context.AfterFunc(ctx,func(){defer close(done);vm.Interrupt(ctx.Err())})
 defer func(){if !stop(){<-done};if ctx.Err()!=nil{result,err=nil,ctx.Err()}}()
 host:=vm.NewObject()
 members:=map[string]any{
 "source":sourceHongguo,
 "dramaId":func(id string)string{if hongguoExactID(id)==""{panic(vm.NewTypeError("invalid drama ID"))};return providerDramaID(sourceHongguo,id)},
 "chapterId":func(series,key string)string{if hongguoExactID(series)==""||hongguoExactID(key)==""{panic(vm.NewTypeError("invalid chapter ID"))};return providerChapterID(sourceHongguo,series,key)},
 "hexDecode":func(raw string)goja.Value{
 if len(raw)>64<<10{panic(vm.NewTypeError("byte limit"))};b,e:=hex.DecodeString(raw);if e!=nil{panic(vm.NewTypeError("invalid hex"))}
 v,e:=vm.New(vm.Get("Uint8Array"),vm.ToValue(vm.NewArrayBuffer(b)));if e!=nil{panic(vm.NewTypeError("byte conversion failed"))};return v
 },
 }
 for key,value:=range members{if e:=host.Set(key,value);e!=nil{return nil,e}}
 if e:=vm.Set("host",host);e!=nil{return nil,e}
 if _,e:=vm.RunString("var module={exports:{}};var exports=module.exports;");e!=nil{return nil,errors.New("metadata initialization failed")}
 if _,e:=vm.RunString(script);e!=nil{return nil,errors.New("metadata initialization failed")}
 for key,value:=range map[string]string{"__metadataInput":string(payload),"__metadataArgument":argument,"__metadataMethod":method}{if e:=vm.Set(key,value);e!=nil{return nil,e}}
 value,e:=vm.RunString(`(function(){
 const input=JSON.parse(__metadataInput);
 let result;
 if(__metadataMethod==="searchRows"){
  if(typeof dramaFromRow!=="function")throw Error("missing parser");
  result=input.map(row=>dramaFromRow(row,"短劇")).filter(row=>row!==null);
 }else{
  if(typeof parseAppDetail!=="function")throw Error("missing parser");
  result=parseAppDetail(input,__metadataArgument);
  if(__metadataMethod==="detailExport"){
   const cached=JSON.stringify(result);
   host.cacheGet=key=>key==="detail:"+__metadataArgument?cached:null;
   if(typeof module.exports.detail!=="function")throw Error("missing detail export");
   result=module.exports.detail(__metadataArgument);
  }
 }
 if(!result||typeof result.then==="function")throw Error("synchronous result required");
 return JSON.stringify(result);
 })()`)
 if e!=nil{return nil,errors.New("metadata parser failed")}
 raw:=[]byte(value.String());if len(raw)>1<<20||!json.Valid(raw){return nil,errors.New("metadata output limit")}
 return raw,nil
}

func manifestSearchReconcile(raw json.RawMessage,native []Drama)([]Drama,error){
 var rows []Drama
 if json.Unmarshal(raw,&rows)!=nil||len(rows)>500{return native,errors.New("invalid search parser output")}
 matches:=map[string]Drama{}
 for _,row:=range rows{
  if !manifestV1DramaValid(row){return native,errors.New("invalid search identity")}
  if _,ok:=matches[row.ID];!ok{matches[row.ID]=row}
 }
 out:=append([]Drama(nil),native...)
 for i,row:=range out{
  js,ok:=matches[row.ID];if !ok||js.SourceID!=row.SourceID||strings.TrimSpace(js.Title)!=strings.TrimSpace(row.DisplayTitle()){return native,errors.New("search identity mismatch")}
  // Fill only missing display metadata. Never replace native IDs, order,
  // access flags, episode verification, or transport/cover URLs.
  if out[i].Desc==""{out[i].Desc=js.Desc}
  if out[i].Intro==""{out[i].Intro=js.Intro}
  if out[i].Heat==""{out[i].Heat=js.Heat}
 }
 return out,nil
}

 // Build a metadata-only snapshot from the SDK's already validated chapters.
 // The exported JS detail method may read this one snapshot; original
 // native chapter IDs, playback flags, URLs and ordering are retained.
 func manifestSDKDetailProjection(seriesID,title string,chapters []Chapter)(map[string]any,error){
  if !hongguoChaptersValid(seriesID,chapters)||len(chapters)>10000{return nil,errors.New("invalid SDK detail identity")}
  if strings.TrimSpace(title)==""{title=seriesID}
  videos:=make([]map[string]any,0,len(chapters))
  for i,c:=range chapters{
   if c.EpisodeString(i+1)!=strconv.Itoa(i+1){return nil,errors.New("SDK chapter sequence mismatch")}
   row:=map[string]any{"vid":hongguoChapterVideoID(seriesID,c),"vid_index":strconv.Itoa(i+1),"series_id":seriesID}
   if c.Vertical!=nil{row["vertical"]=*c.Vertical}
   videos=append(videos,row)
  }
  return map[string]any{"data":map[string]any{"video_data":map[string]any{"series_id":seriesID,"series_title":title,"episode_cnt":strconv.Itoa(len(chapters)),"video_list":videos}}},nil
 }

 func manifestSDKDetailCheck(ctx context.Context,script,seriesID,title string,chapters []Chapter)error{
  snapshot,err:=manifestSDKDetailProjection(seriesID,title,chapters);if err!=nil{return err}
  raw,err:=manifestMetadataParse(ctx,script,"detailExport",snapshot,seriesID);if err!=nil{return err}
  detail,err:=decodeManifestV1Detail(raw,seriesID,chapters);if err!=nil{return err}
  if title!=""&&detail.Drama.Title!=title{return errors.New("SDK title mismatch")}
  return nil
 }

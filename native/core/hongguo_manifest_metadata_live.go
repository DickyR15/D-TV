package core

import (
 "context"
 "encoding/json"
 "errors"
 "strings"
 "strconv"
 "time"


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
 runtime,e:=newManifestV1Runtime(parent)
 if e!=nil{return nil,e}
 defer func(){if e:=runtime.close();e!=nil{result,err=nil,e}}()
 vm:=runtime.vm
 var binding *manifestMetadataCacheBinding
 if method=="detailExport" {
  binding=manifestMetadataCacheFor(parent,script,method,argument,payload)
  if e:=binding.install(runtime);e!=nil{return nil,e}
  // Hold the snapshot gate before initialization, lookup, seeding, and
  // export. A competing invocation must not delete or replace this entry
  // between the native cache check and the JS read.
  release,e:=binding.beginExclusive(runtime.ctx)
  if e!=nil{return nil,e}
  defer release()
 }
 if e:=runtime.load(script);e!=nil{return nil,errors.New("metadata initialization failed")}
 for key,value:=range map[string]string{"__metadataInput":string(payload),"__metadataArgument":argument,"__metadataMethod":method}{if e:=vm.Set(key,value);e!=nil{return nil,e}}
 if binding!=nil {
  if cached,ok:=binding.cache.get(binding.scope,time.Now());ok{
   binding.approved=cached
  }else{
   parsed,e:=vm.RunString(`JSON.stringify(parseAppDetail(JSON.parse(__metadataInput),__metadataArgument))`)
   if e!=nil{return nil,errors.New("metadata snapshot parser failed")}
   raw:=parsed.String()
   if !json.Valid([]byte(raw)){return nil,errors.New("metadata snapshot invalid")}
   if e:=binding.seed(raw);e!=nil{return nil,e}
  }
  args,e:=json.Marshal([]string{argument})
  if e!=nil{return nil,e}
  // Use the same bounded CommonJS export contract as other metadata
  // operations. Only the exact projected cache is installed here.
  return runtime.callProviderExport("detail",args)
 }
 value,e:=vm.RunString(`(function(){
 const input=JSON.parse(__metadataInput);
 let result;
 if(__metadataMethod==="searchRows"){
  if(typeof dramaFromRow!=="function")throw Error("missing parser");
  result=input.map(row=>dramaFromRow(row,"短劇")).filter(row=>row!==null);
 }else{
  if(typeof parseAppDetail!=="function")throw Error("missing parser");
  result=parseAppDetail(input,__metadataArgument);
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
 if json.Unmarshal(raw,&rows)!=nil||rows==nil||len(rows)>500||len(rows)!=len(native){return native,errors.New("invalid search parser output")}
 matches:=map[string]Drama{}
 for _,row:=range rows{
  if !manifestV1DramaValid(row){return native,errors.New("invalid search identity")}
  if _,ok:=matches[row.ID];ok{return native,errors.New("duplicate search identity")}
  matches[row.ID]=row
 }
 out:=append([]Drama{},native...)
 for i,row:=range out{
  js,ok:=matches[row.ID];if !ok||!manifestV1DramaValid(row)||js.SourceID!=row.SourceID||strings.TrimSpace(js.Title)!=strings.TrimSpace(row.DisplayTitle()){return native,errors.New("search identity mismatch")}
  delete(matches,row.ID)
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

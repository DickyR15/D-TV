package core

import (
 "context"
 "encoding/json"
 "errors"
 "time"
 "os"
 "strings"
 "testing"
)

const manifestMetadataFixture = `
function dramaFromRow(row){return {id:host.dramaId(row.series_id),source:host.source,sourceId:row.series_id,title:row.series_title,desc:row.series_intro}}
function parseAppDetail(input,id){const row=input.data.video_data;return {drama:dramaFromRow(row),chapters:row.video_list.map(v=>({id:host.chapterId(id,v.vid),source:host.source,currentEpisode:Number(v.vid_index),vip:false}))}}
module.exports.detail=id=>JSON.parse(host.cacheGet("detail:"+id));
`

func testManifestMetadataNativeBridge(t *testing.T,script string){
 const id="7681903520873729048"
 const vid="7681903520873729049"
 row:=map[string]any{"series_id":id,"series_title":"Fixture","series_intro":"Description","episode_cnt":"1","video_list":[]any{map[string]any{"vid":vid,"vid_index":"1","series_id":id,"cookie":"secret","video_url":"https://example.test/secret"}},"token":"secret"}
 result:=map[string]any{"data":map[string]any{"video_data":row}}
 projected:=manifestMetadataDetailProjection(result)
 b,_:=json.Marshal(projected)
 if string(b)==""||projected==nil{t.Fatal("projection missing")}
 var decoded map[string]any
 _=json.Unmarshal(b,&decoded)
 detail:=nestedMap(decoded,"data","video_data")
 if _,ok:=detail["token"];ok{t.Fatal("token leaked")}
 videos:=anyList(detail["video_list"])
 if len(videos)!=1{t.Fatal("chapter missing")}
 video:=videos[0].(map[string]any)
 if _,ok:=video["cookie"];ok{t.Fatal("cookie leaked")}
 if _,ok:=video["video_url"];ok{t.Fatal("URL leaked")}
 raw,e:=manifestMetadataParse(context.Background(),script,"searchRows",[]map[string]any{manifestMetadataRow(row)},"")
 if e!=nil{t.Fatal(e)}
 native:=[]Drama{{ID:providerDramaID(sourceHongguo,id),Source:sourceHongguo,SourceID:id,Title:"Fixture"}}
 got,e:=manifestSearchReconcile(raw,native)
 if e!=nil||len(got)!=1||got[0].Desc!="Description"{t.Fatal("search metadata bridge failed",e)}
 raw,e=manifestMetadataParse(context.Background(),script,"detail",projected,id)
 if e!=nil{t.Fatal(e)}
 chapters:=[]Chapter{{ID:providerChapterID(sourceHongguo,id,vid),Source:sourceHongguo,VIP:true}}
 d,e:=decodeManifestV1Detail(raw,id,chapters)
 if e!=nil||len(d.Chapters)!=1||!d.Chapters[0].VIP{t.Fatal("detail metadata bridge failed",e)}
 if e:=manifestSDKDetailCheck(context.Background(),script,id,"Fixture",chapters);e!=nil{t.Fatal("SDK exported detail bridge failed",e)}
 bad:=append([]Chapter(nil),chapters...);bad[0].ID=providerChapterID(sourceHongguo,"1234567890123456789",vid)
 if e:=manifestSDKDetailCheck(context.Background(),script,id,"Fixture",bad);e==nil{t.Fatal("different episode accepted")}
}
func TestManifestMetadataNativeBridge(t *testing.T){testManifestMetadataNativeBridge(t,manifestMetadataFixture)}

func TestManifestMetadataNativeBridgeSettledDetail(t *testing.T) {
 const original = `module.exports.detail=id=>JSON.parse(host.cacheGet("detail:"+id));`
 const id = "7681903520873729048"
 const vid = "7681903520873729049"
 chapters:=[]Chapter{{ID:providerChapterID(sourceHongguo,id,vid),Source:sourceHongguo,VIP:true}}
 replace:=func(export string)string{return strings.Replace(manifestMetadataFixture,original,export,1)}
 good:=replace(`module.exports.detail=async function(id){
  if(this!==module.exports||typeof host.fetch!=="undefined")throw Error("bad host");
  return JSON.parse(await Promise.resolve(host.cacheGet("detail:"+id)));
 };`)
 testManifestMetadataNativeBridge(t,good)
 for _,bad:=range []string{
  `module.exports.detail=()=>new Promise(()=>{});`,
  `module.exports.detail=async()=>{throw Error("rejected")};`,
  `module.exports.detail=()=>({then:()=>{}});`,
  `module.exports.detail=async id=>{const row=JSON.parse(host.cacheGet("detail:"+id));row.chapters[0].id="hongguo:1:2";return row;};`,
  `module.exports.detail=async id=>{host.cacheSet("other","bad",100);return {};};`,
  `module.exports.detail=async id=>host.exclusive(()=>JSON.parse(host.cacheGet("detail:"+id)));`,
 }{
  if err:=manifestSDKDetailCheck(context.Background(),replace(bad),id,"Fixture",chapters);err==nil{
   t.Fatal("invalid async detail export accepted")
  }
 }
}

// Public CI lacks the private module. The private CI explicitly requires
// this test and never prints the module or its upstream material.
func TestManifestMetadataPinnedPrivateModule(t *testing.T){
 path:=os.Getenv("DTV_PRIVATE_MANIFEST_TEST")
 if path==""{t.Skip("private module not staged")}
 data,e:=os.ReadFile(path);if e!=nil{t.Fatal("private module unavailable")}
 if manifestRankingScript(context.Background(),string(data)).Value(manifestRankingScriptKey{})==nil{t.Fatal("private module digest mismatch")}
 testManifestMetadataNativeBridge(t,string(data))
 testManifestActualDirectPlayback(t,string(data))
 task,approved:=manifestV1PlaybackFixture()
 task.Chapter.VideoURL=approved.Media.URL
 task.Chapter.Referer=approved.Media.Referer
 ctx:=manifestRankingScript(context.Background(),string(data))
 media,err:=manifestV1ResolveDirect(ctx,task,string(data),func(context.Context)(providerMedia,error){return approved.Media,nil})
 if err!=nil||media.URL!=approved.Media.URL{t.Fatal("private module JS-first clear media contract failed",err)}
}

func TestManifestMetadataDetailGateBeforeSeeding(t *testing.T){
 const id="7681903520873729048"
 const vid="7681903520873729049"
 cache:=newManifestMetadataCache()
 cache.gate<-struct{}{}
 defer func(){<-cache.gate}()
 parent:=context.WithValue(context.Background(),manifestRankingScriptKey{},manifestMetadataFixture)
 parent=context.WithValue(parent,manifestMetadataCacheKey{},cache)
 ctx,cancel:=context.WithTimeout(parent,50*time.Millisecond)
 defer cancel()
 chapters:=[]Chapter{{ID:providerChapterID(sourceHongguo,id,vid),Source:sourceHongguo,VIP:true}}
 err:=manifestSDKDetailCheck(ctx,manifestMetadataFixture,id,"Fixture",chapters)
 if !errors.Is(err,context.DeadlineExceeded){t.Fatal("blocked snapshot gate did not return deadline",err)}
 cache.mu.Lock()
 defer cache.mu.Unlock()
 if len(cache.entries)!=0||cache.size!=0{t.Fatal("blocked invocation seeded a snapshot before acquiring the gate")}
}

func TestManifestMetadataSearchSnapshotExactIdentity(t *testing.T) {
 const first="7681903520873729048"
 const second="7681903520873729049"
 const extra="7681903520873729050"
 row:=func(id,title,desc string)Drama{return Drama{ID:providerDramaID(sourceHongguo,id),Source:sourceHongguo,SourceID:id,Title:title,Desc:desc}}
 native:=[]Drama{row(first,"甲",""),row(second,"乙","原生簡介")}
 jsFirst:=row(first,"甲","補充簡介")
 jsSecond:=row(second,"乙","不應覆蓋")
 raw,_:=json.Marshal([]Drama{jsSecond,jsFirst})
 got,err:=manifestSearchReconcile(raw,native)
 if err!=nil||len(got)!=2||got[0].ID!=native[0].ID||got[0].Desc!="補充簡介"||got[1].Desc!="原生簡介"||native[0].Desc!=""{t.Fatal("native order or metadata lost",err)}
 for _,rows:=range [][]Drama{
  {jsFirst},
  {jsFirst,jsFirst},
  {jsFirst,jsSecond,row(extra,"丙","")},
  {jsFirst,row(extra,"丙","")},
  {jsFirst,row(second,"錯劇","")},
 }{
  raw,_:=json.Marshal(rows)
  got,err:=manifestSearchReconcile(raw,native)
  if err==nil||len(got)!=2||got[0].Desc!=""||got[1].Desc!="原生簡介"{t.Fatal("invalid search snapshot did not retain native results")}
 }
 if _,err:=manifestSearchReconcile(json.RawMessage("null"),nil);err==nil{t.Fatal("null search output accepted")}
 if empty,err:=manifestSearchReconcile(json.RawMessage("[]"),nil);err!=nil||empty==nil||len(empty)!=0{t.Fatal("empty search output invalid",err)}
}

func TestManifestMetadataDetailPreservesNativeEpisodeOrder(t *testing.T) {
 const id="7681903520873729048"
 first:=providerChapterID(sourceHongguo,id,"7681903520873729049")
 second:=providerChapterID(sourceHongguo,id,"7681903520873729050")
 native:=[]Chapter{{ID:first,Source:sourceHongguo,VIP:true},{ID:second,Source:sourceHongguo}}
 drama:=Drama{ID:providerDramaID(sourceHongguo,id),Source:sourceHongguo,SourceID:id,Title:"測試"}
 for _,chapters:=range [][]Chapter{
  {{ID:second},{ID:first}},
  {{ID:first},{ID:first}},
  {{ID:first}},
 }{
  raw,_:=json.Marshal(manifestV1Detail{Drama:drama,Chapters:chapters})
  if _,err:=decodeManifestV1Detail(raw,id,native);err==nil{t.Fatal("unverified episode order or identity accepted")}
 }
 raw,_:=json.Marshal(manifestV1Detail{Drama:drama,Chapters:[]Chapter{{ID:first,VIP:false},{ID:second,VIP:true}}})
 got,err:=decodeManifestV1Detail(raw,id,native)
 if err!=nil||len(got.Chapters)!=2||!got.Chapters[0].VIP||got.Chapters[1].VIP{t.Fatal("native episode access flags changed",err)}
}

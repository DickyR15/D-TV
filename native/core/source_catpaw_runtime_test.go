package core

import (
 "context"
 "encoding/json"
 "errors"
 "strings"
 "testing"
)

func TestReviewedCatPawObjectAndPromiseContract(t *testing.T){
 script:=`module.exports={
 init:async function(){return true;},
 home:async function(){return {class:[]}},
 category:async function(tid,pg){return {list:[],page:pg}},
 detail:function(id){return {list:[{vod_id:id}]}},
 search:function(keyword){return JSON.stringify({list:[],keyword})},
 play:async function(){return {parse:0,url:"https://example.test/fixture.mp4"}}
 }`
 for _,tc:=range []struct{method string;args []any}{
 {"home",nil},{"category",[]any{"fixture",2}},{"detail",[]any{"7711774188112972825"}},
 {"search",[]any{"fixture"}},{"play",[]any{"fixture","1",[]string{}}},
 }{
 // nil slices marshal to null, use an empty array for calls without arguments.
 if tc.args==nil{tc.args=[]any{}}
 raw,err:=callReviewedCatPaw(context.Background(),script,tc.method,tc.args,nil)
 if err!=nil||!json.Valid([]byte(raw)){t.Fatalf("%s: %q %v",tc.method,raw,err)}
 }
}

func TestReviewedCatPawGlobalAliasesAndPlaybackJSON(t *testing.T) {
 const script = `const spider={play:async()=>({
  parse:0,url:"https://fixture.example.test/generated.mp4",
  header:{"User-Agent":"DTV-generated-fixture"},
  decryptionKey:"00112233445566778899aabbccddeeff",
  sameGlobal:window===globalThis,
  noNetwork:typeof fetch==="undefined"
 })}`
 raw,err:=callReviewedCatPaw(context.Background(),script,"play",nil,nil)
 var result struct {
  Parse int `json:"parse"`
  URL string `json:"url"`
  Header map[string]string `json:"header"`
  Key string `json:"decryptionKey"`
  SameGlobal bool `json:"sameGlobal"`
  NoNetwork bool `json:"noNetwork"`
 }
 if err!=nil || json.Unmarshal([]byte(raw),&result)!=nil ||
  result.Parse!=0 || result.URL!="https://fixture.example.test/generated.mp4" ||
  result.Header["User-Agent"]!="DTV-generated-fixture" ||
  result.Key!="00112233445566778899aabbccddeeff" || !result.SameGlobal || !result.NoNetwork {
  t.Fatal("offline fixture serialization or alias contract failed",err)
 }
}

func TestReviewedCatPawNoHostIOAndPendingRejected(t *testing.T){
 for _,script:=range []string{
 `module.exports={home:()=>fetch("https://example.test")}`,
 `module.exports={home:()=>new Promise(()=>{})}`,
 `module.exports={init:()=>false,home:()=>({})}`,
 `module.exports={home:()=>require("fs")}`,
 }{
 if _,err:=callReviewedCatPaw(context.Background(),script,"home",[]any{},nil);err==nil{t.Fatal("unsupported execution accepted")}
 }
}

func TestHongguoCatPawCatalogRetainsNativeData(t *testing.T){
 rows:=[]Drama{{ID:"hongguo:1",Title:"甲",Cover:"https://example.test/cover.jpg"},
 {ID:"hongguo:1",Title:"甲"},{ID:"hongguo:2",Title:"乙"}}
 got,err:=hongguoCatPawCatalog(context.Background(),rows,hongguoCatPawCatalogV1)
 if err!=nil||len(got)!=2||got[0].Cover!=rows[0].Cover||got[1].ID!=rows[2].ID{t.Fatalf("catalog mismatch: %v",err)}
 if _,err:=hongguoCatPawCatalog(context.Background(),rows,`module.exports={category:()=>({list:[]})}`);err==nil{t.Fatal("dropped catalogue accepted")}
}

func TestReviewedCatPawCatVodDataAliases(t *testing.T) {
 cases := []struct {
  script string
  method string
  args []any
  want string
 }{
  {`module.exports={default:{init:async()=>true,homeVod:async()=>({list:[]})}}`, "homeVod", nil, `{"list":[]}`},
  {`module.exports={player:async function(flag,id,flags){return {parse:0,url:id,flag:flag}}}`, "play", []any{"fixture","https://example.invalid/authorized.mp4",[]string{}}, `{"parse":0,"url":"https://example.invalid/authorized.mp4","flag":"fixture"}`},
  {`const spider={init:()=>true,play:function(flag,id){return JSON.stringify({parse:0,id})}}`, "player", []any{"fixture","1234567890123456789"}, `{"parse":0,"id":"1234567890123456789"}`},
  {`module.exports={play:()=>({selected:"play"}),player:()=>({selected:"player"})}`, "player", nil, `{"selected":"player"}`},
 }
 for _,tc:=range cases{
  got,err:=callReviewedCatPaw(context.Background(),tc.script,tc.method,tc.args,nil)
  if err!=nil||got!=tc.want{t.Fatalf("%s: got %q, want %q; err=%v",tc.method,got,tc.want,err)}
 }
}

func TestReviewedCatPawExtendedContractKeepsHostBoundary(t *testing.T) {
 for _,script:=range []string{
  `module.exports={player:async()=>fetch("https://example.invalid")}`,
  `module.exports={default:{player:()=>new Promise(()=>{})}}`,
  `module.exports={player:()=>require("fs")}`,
  `module.exports={player:()=>({}),init:()=>false}`,
 }{
  if _,err:=callReviewedCatPaw(context.Background(),script,"play",nil,nil);err==nil{t.Fatal("unsupported host or pending task accepted")}
 }
 if _,err:=callReviewedCatPaw(context.Background(),`module.exports={login:()=>({})}`,"login",nil,nil);err==nil{t.Fatal("unsupported method accepted")}
}

func TestReviewedCatPawRejectsNonObjectJSON(t *testing.T){
 for _,value:=range []string{`null`,`[]`,`42`,`true`,`"null"`,`"[]"`,`"42"`,`"true"`}{
  script:="module.exports={home:()=>"+value+"}"
  if _,err:=callReviewedCatPaw(context.Background(),script,"home",nil,nil);err==nil{t.Fatal("non-object JSON accepted",value)}
 }
 for _,script:=range []string{`module.exports={home:()=>({class:[]})}`,`module.exports={home:()=>JSON.stringify({class:[]})}`}{
  raw,err:=callReviewedCatPaw(context.Background(),script,"home",nil,nil)
  if err!=nil||raw!=`{"class":[]}`{t.Fatal("valid object rejected",err)}
 }
}

func TestReviewedCatVodContentAliases(t *testing.T){
 const script=`module.exports={default:{
  homeContent:filter=>({class:[],filter}),
  homeVideoContent:()=>({list:[]}),
  detailContent:ids=>({list:ids}),
  playerContent:(flag,id)=>({parse:0,url:id})
 }}`
 for _,tc:=range []struct{method string;args []any;want string}{
  {"home",nil,`{"class":[],"filter":true}`},
  {"homeVod",nil,`{"list":[]}`},
  {"detail",[]any{"1234567890123456789"},`{"list":["1234567890123456789"]}`},
  {"play",[]any{"fixture","https://example.invalid/sample.mp4"},`{"parse":0,"url":"https://example.invalid/sample.mp4"}`},
 }{
  got,err:=callReviewedCatPaw(context.Background(),script,tc.method,tc.args,nil)
  if err!=nil||got!=tc.want{t.Fatalf("%s: %q %v",tc.method,got,err)}
 }
}

func TestReviewedCatPawOfflineDiscovery(t *testing.T) {
 const script = `const meta={id:"global"};const spider={
 meta:{id:"spider"},
 init:async()=>true,
 suggestions:async(q)=>({items:[q]}),
 rankingBoards:async()=>({items:[]}),
 rankings:async(key,page)=>({list:[],key,page}),
 recommendations:async(key,page)=>({list:[],key,page}),
 seriesSeasons:async(id)=>({list:[{vod_id:id}]}),
 feed:async(page,session)=>({list:[],page,session,hasMore:false})
 };`
 for _,tc:=range []struct{method string;args []any;want string}{
  {"meta",nil,`{"id":"spider"}`},
  {"suggestions",[]any{"測試"},`{"items":["測試"]}`},
  {"rankingBoards",nil,`{"items":[]}`},
  {"rankings",[]any{"hot",2},`{"list":[],"key":"hot","page":2}`},
  {"recommendations",[]any{"new",3},`{"list":[],"key":"new","page":3}`},
  {"seriesSeasons",[]any{"1234567890123456789"},`{"list":[{"vod_id":"1234567890123456789"}]}`},
  {"feed",[]any{2,"fixture"},`{"list":[],"page":2,"session":"fixture","hasMore":false}`},
 } {
  got,err:=callReviewedCatPaw(context.Background(),script,tc.method,tc.args,nil)
  if err!=nil||got!=tc.want{t.Fatalf("%s: %q %v",tc.method,got,err)}
 }
 for _,method:=range []string{"suggestions","rankingBoards","rankings","recommendations","seriesSeasons","feed"}{
  for _,body:=range []string{`fetch("https://example.invalid/")`,`new Promise(()=>{})`,`[]`}{
   script:="module.exports={"+method+":()=>"+body+"}"
   if _,err:=callReviewedCatPaw(context.Background(),script,method,nil,nil);err==nil{t.Fatal("invalid offline result accepted",method)}
  }
 }
 for _,method:=range []string{"accountRequest","accountParse","login","qrLogin"}{
  if _,err:=callReviewedCatPaw(context.Background(),"module.exports={"+method+":()=>({})}",method,nil,nil);err==nil{t.Fatal("account method accepted",method)}
 }
}

func TestReviewedCatPawPromiseStateDiagnostics(t *testing.T) {
 for _,tc:=range []struct{script string;want error}{
  {`module.exports.detail=()=>new Promise(()=>{})`,errSourceModulePromisePending},
  {`module.exports.detail=async()=>{throw Error("private-error-body")}`,errSourceModulePromiseRejected},
  {`module.exports.detail=()=>Promise.reject("private-error-body")`,errSourceModulePromiseRejected},
 }{
  raw,err:=callReviewedCatPaw(context.Background(),tc.script,"detail",nil,nil)
  if raw!=""||!errors.Is(err,tc.want)||strings.Contains(err.Error(),"private-error-body"){t.Fatal("unexpected async diagnostic",err)}
 }
}

func TestReviewedCatPawAdditionalDisplayContracts(t *testing.T) {
 invoke:=func(script,method string,args []any)(string,error){return callReviewedCatPaw(context.Background(),script,method,args,nil)}

 // Inert display-data contracts only; no network, real sources or media.
 for _,tc:=range []struct{name,script,method,want string;args []any}{
  {"commonjs exports",`exports.home=()=>({class:[]})`,"home",`{"class":[]}`,nil},
  {"async init order",`module.exports={init:async function(){await Promise.resolve();this.count=(this.count||0)+1;return true},home:function(){return {count:this.count}}}`,"home",`{"count":1}`,nil},
  {"exact method before alias",`module.exports={homeContent:()=>({alias:true}),default:{home:()=>({exact:true})}}`,"home",`{"exact":true}`,nil},
  {"explicit filter preserved",`module.exports.homeContent=filter=>({filter})`,"home",`{"filter":false}`,[]any{false}},
  {"category args",`module.exports.categoryContent=(id,page,filter,ext)=>({id,page,filter,ext})`,"category",`{"id":"local","page":3,"filter":false,"ext":{"year":"2026"}}`,[]any{"local",3,false,map[string]any{"year":"2026"}}},
  {"search args",`module.exports.searchContent=async(key,quick,page)=>JSON.stringify({key,quick,page})`,"search",`{"key":"繁體中文","quick":true,"page":2}`,[]any{"繁體中文",true,2}},
  {"detail array preserved",`module.exports.detailContent=ids=>({list:ids})`,"detail",`{"list":["a","b"]}`,[]any{[]string{"a","b"}}},
 }{
  t.Run(tc.name,func(t *testing.T){
   got,err:=invoke(tc.script,tc.method,tc.args)
   if err!=nil||got!=tc.want{t.Fatalf("got %q, want %q; err=%v",got,tc.want,err)}
  })
 }
 for _,tc:=range []struct{name,script,method string;args []any}{
  {"missing method",`module.exports.home=()=>({})`,"search",nil},
  {"init rejects",`module.exports={init:async()=>false,home:()=>({})}`,"home",nil},
  {"init pending",`module.exports={init:()=>new Promise(()=>{}),home:()=>({})}`,"home",nil},
  {"invalid json",`module.exports.home=()=>"not JSON"`,"home",nil},
  {"scalar json",`module.exports.home=()=>"42"`,"home",nil},
  {"oversized result",`module.exports.home=()=>({text:"繁".repeat(100000)})`,"home",nil},
  {"too many args",`module.exports.home=()=>({})`,"home",[]any{1,2,3,4,5}},
 }{
  t.Run(tc.name,func(t *testing.T){
   if _,err:=invoke(tc.script,tc.method,tc.args);err==nil{t.Fatal("invalid contract accepted")}
  })
 }
}

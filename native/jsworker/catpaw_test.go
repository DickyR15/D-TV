package jsworker
import("context";"encoding/json";"errors";"net/netip";"strings";"testing";"time")

func TestGenericMethods(t *testing.T){
 script:=`module.exports={init:async()=>true,home:()=>({class:[]}),category:(id,page,filter,ext)=>({id,page}),detail:id=>({id}),search:(key,quick,page)=>({key,page}),play:(flag,id,flags)=>({parse:0,url:"https://example.test/sample.mp4"})}`
 for _,tc:=range []Request{
  {Script:script,Method:"home"},{Script:script,Method:"category",Args:[]any{"a",1,false,map[string]any{}}},
  {Script:script,Method:"detail",Args:[]any{"1"}},{Script:script,Method:"search",Args:[]any{"test",false,1}},
  {Script:script,Method:"play",Args:[]any{"direct","1",[]any{}}},
 }{b,_:=json.Marshal(tc);v,e:=Evaluate(context.Background(),b,false);if e!=nil||!json.Valid([]byte(v)){t.Fatalf("%s: %v",tc.Method,e)}}
}
func TestNetworkGuards(t *testing.T){
 for _,s:=range []string{"127.0.0.1","10.0.0.1","100.64.0.1","169.254.169.254","::1","::ffff:127.0.0.1","64:ff9b::a00:1","192.0.2.1"}{if publicIP(netip.MustParseAddr(s)){t.Fatal("nonpublic accepted",s)}}
 for _,s:=range []string{"http://example.com/","https://example.com:443/","https://example.com.evil.test/","https://user@example.com/","https://example.com/#a"}{if _,e:=allowedURL(s,"example.com");e==nil{t.Fatal("invalid url accepted",s)}}
 for _,tc:=range []Request{
  {Script:`module.exports={home:()=>fetch("https://example.com")}`,Method:"home"},
  {Script:`module.exports={home:()=>require("fs")}`,Method:"home"},
  {Script:`module.exports={home:()=>({})}`,Method:"home",AllowedHost:"example.com"},
 }{b,_:=json.Marshal(tc);if _,e:=Evaluate(context.Background(),b,false);e==nil{t.Fatal("offline restriction failed")}}
}

func TestCatVodContentAliasesOffline(t *testing.T){
 const script=`module.exports={default:{
  init:async function(){this.ready=true;return true},
  homeContent:function(filter){return {class:[],filter,ready:this.ready}},
  homeVideoContent:()=>({list:[]}),
  categoryContent:(id,page,filter,extend)=>({id,page,filter,extend}),
  detailContent:ids=>({list:ids.map(id=>({vod_id:id}))}),
  searchContent:(key,quick,page)=>JSON.stringify({key,quick,page}),
  playerContent:(flag,id,flags)=>({parse:0,url:id})
 }}`
 for _,tc:=range []struct{method string;args []any;want string}{
  {"home",nil,`{"class":[],"filter":true,"ready":true}`},
  {"homeVod",nil,`{"list":[]}`},
  {"category",[]any{"a",2,true,map[string]any{"year":"2026"}},`{"id":"a","page":2,"filter":true,"extend":{"year":"2026"}}`},
  {"detail",[]any{"1234567890123456789"},`{"list":[{"vod_id":"1234567890123456789"}]}`},
  {"detail",[]any{[]string{"a","b"}},`{"list":[{"vod_id":"a"},{"vod_id":"b"}]}`},
  {"search",[]any{"fixture",false,1},`{"key":"fixture","quick":false,"page":1}`},
  {"play",[]any{"fixture","https://example.invalid/sample.mp4",[]any{}},`{"parse":0,"url":"https://example.invalid/sample.mp4"}`},
  {"player",[]any{"fixture","https://example.invalid/sample.mp4",[]any{}},`{"parse":0,"url":"https://example.invalid/sample.mp4"}`},
 }{
  raw,_:=json.Marshal(Request{Script:script,Method:tc.method,Args:tc.args})
  got,err:=Evaluate(context.Background(),raw,false)
  if err!=nil||got!=tc.want{t.Fatalf("%s: got %q want %q err=%v",tc.method,got,tc.want,err)}
 }
}

func TestCatVodAliasPrecedenceAndBoundary(t *testing.T){
 for _,tc:=range []struct{script,method string;allowed bool}{
  {`module.exports={default:{home:()=>({exact:true})},homeContent:()=>{throw Error("alias")}}`,"home",true},
  {`module.exports={playerContent:()=>fetch("https://example.invalid")}`,"player",false},
  {`module.exports={homeContent:()=>null}`,"home",false},
  {`module.exports={homeContent:()=>[]}`,"home",false},
  {`module.exports={homeContent:()=>new Promise(()=>{})}`,"home",false},
  {`module.exports={homeContent:()=>({}),init:()=>false}`,"home",false},
  {`module.exports={login:()=>({})}`,"login",false},
 }{
  raw,_:=json.Marshal(Request{Script:tc.script,Method:tc.method})
  if _,err:=Evaluate(context.Background(),raw,false);(err==nil)!=tc.allowed{t.Fatalf("unexpected alias result: %s %v",tc.method,err)}
 }
}

func TestOfflineSharedHTML(t *testing.T){
 const script=`module.exports.home=()=>{const doc=html.parse('<article class="card"><h2>甲 &amp; 乙</h2></article>');return {name:doc.find("article.card h2").first().text(),network:typeof fetch}}`
 raw,_:=json.Marshal(Request{Script:script,Method:"home"})
 got,err:=Evaluate(context.Background(),raw,false)
 if err!=nil||got!=`{"name":"甲 & 乙","network":"undefined"}`{t.Fatalf("shared offline HTML: %q %v",got,err)}
 for _,method:=range []string{"play","player"}{
  raw,_:=json.Marshal(Request{Script:"module.exports."+method+"=()=>({text:html.parse('<p>test</p>').text()})",Method:method})
  if _,err:=Evaluate(context.Background(),raw,false);err==nil{t.Fatal("HTML granted to media operation")}
 }
 raw,_=json.Marshal(Request{Script:`module.exports.home=()=>({text:html.parse("x".repeat(131073)).text()})`,Method:"home"})
 if _,err:=Evaluate(context.Background(),raw,false);err==nil{t.Fatal("HTML input limit missing")}
 raw,_=json.Marshal(Request{Script:`module.exports.home=()=>({html:typeof html})`,Method:"home",AllowedHost:"example.com"})
 got,err=Evaluate(context.Background(),raw,true)
 if err!=nil||got!=`{"html":"undefined"}`{t.Fatalf("network mode unexpectedly enabled offline HTML: %q %v",got,err)}
}

func TestOfflineMetaAndFeedContract(t *testing.T){
 for _,tc:=range []struct{method,script,want string}{
  {"meta",`const meta={id:"fixture"};const spider={meta:{id:"spider"}}`,`{"id":"spider"}`},
  {"meta",`module.exports={default:{meta:{id:"fixture"}}}`,`{"id":"fixture"}`},
  {"feed",`module.exports.feed=async(page,session)=>({list:[],page,session})`,`{"list":[],"page":2,"session":"fixture"}`},
 }{
  raw,_:=json.Marshal(Request{Script:tc.script,Method:tc.method,Args:[]any{2,"fixture"}})
  got,err:=Evaluate(context.Background(),raw,false)
  if err!=nil||got!=tc.want{t.Fatalf("%s: got %q want %q err=%v",tc.method,got,tc.want,err)}
 }
 for _,method:=range []string{"meta","accountParse"}{
  raw,_:=json.Marshal(Request{Script:`module.exports={meta:{id:"fixture"},accountParse:()=>({})}`,Method:method,AllowedHost:"example.com"})
  if _,err:=Evaluate(context.Background(),raw,true);err==nil{t.Fatal("offline method received network grant",method)}
 }
 for _,tc:=range []Request{
  {Method:"meta",Script:`const meta=[]`},
  {Method:"feed",Script:`module.exports.feed=()=>[]`},
  {Method:"feed",Script:`module.exports.feed=()=>fetch("https://example.invalid/")`},
  {Method:"feed",Script:`module.exports.feed=()=>new Promise(()=>{})`},
 }{
  raw,_:=json.Marshal(tc)
  if _,err:=Evaluate(context.Background(),raw,false);err==nil{t.Fatal("invalid offline result accepted",tc.Method)}
 }
}

func TestCanceledWorkerRequest(t *testing.T){
 ctx,cancel:=context.WithCancel(context.Background())
 cancel()
 raw,_:=json.Marshal(Request{Script:`module.exports.home=()=>({class:[]})`,Method:"home"})
 got,err:=Evaluate(ctx,raw,false)
 if err!=context.Canceled||got!=""{t.Fatalf("canceled worker returned %q, %v",got,err)}
}

func TestWorkerPromiseDiagnostics(t *testing.T) {
 for _, tc := range []struct{
  script string
  want error
 }{
  {`module.exports.home=()=>new Promise(()=>{})`,errWorkerPromisePending},
  {`module.exports.home=async()=>{throw Error("private-error-body")}`,errWorkerPromiseRejected},
  {`module.exports.init=()=>Promise.reject("private-error-body");module.exports.home=()=>({})`,errWorkerPromiseRejected},
 }{
  raw,_:=json.Marshal(Request{Script:tc.script,Method:"home"})
  got,err:=Evaluate(context.Background(),raw,false)
  if got!=""||!errors.Is(err,tc.want)||strings.Contains(err.Error(),"private-error-body"){
   t.Fatalf("unexpected promise diagnostic: %q %v",got,err)
  }
 }
 raw,_:=json.Marshal(Request{Script:`module.exports.home=async()=>{await Promise.resolve();return {ready:true}}`,Method:"home"})
 got,err:=Evaluate(context.Background(),raw,false)
 if err!=nil||got!=`{"ready":true}`{t.Fatalf("fulfilled promise: %q %v",got,err)}
}

func TestWorkerDeadlineInterruptAndFreshRuntime(t *testing.T) {
 for _,script:=range []string{`while(true){}`,`module.exports.home=()=>{while(true){}}`}{
  ctx,cancel:=context.WithTimeout(context.Background(),50*time.Millisecond)
  raw,_:=json.Marshal(Request{Script:script,Method:"home"})
  got,err:=Evaluate(ctx,raw,false)
  cancel()
  if got!=""||!errors.Is(err,context.DeadlineExceeded){
   t.Fatalf("worker deadline: %q %v",got,err)
  }
 }
 raw,_:=json.Marshal(Request{Script:`module.exports.home=()=>({ready:true})`,Method:"home"})
 got,err:=Evaluate(context.Background(),raw,false)
 if err!=nil||got!=`{"ready":true}`{t.Fatalf("fresh runtime after interrupt: %q %v",got,err)}
}

func TestWorkerConsoleDoesNotCoerceOrExposeArguments(t *testing.T) {
 const script = `module.exports.home=()=> {
  const value={toString(){throw Error("must not stringify")},toJSON(){throw Error("must not serialize")}};
  for(const name of ["log","info","warn","error","debug","trace"])console[name](value,"private-token");
  return {ready:true, alias:window===globalThis, fetch:typeof fetch, require:typeof require};
 }`
 raw,_:=json.Marshal(Request{Script:script,Method:"home"})
 got,err:=Evaluate(context.Background(),raw,false)
 if err!=nil||got!=`{"ready":true,"alias":true,"fetch":"undefined","require":"undefined"}`{
  t.Fatalf("inert console contract: %q %v",got,err)
 }
}

func TestWorkerOfflineGlobalStateIsNotReused(t *testing.T) {
 raw,_:=json.Marshal(Request{Script:`module.exports.home=()=>{window.dtvTransientValue=1;return {ready:true}}`,Method:"home"})
 if _,err:=Evaluate(context.Background(),raw,false);err!=nil{t.Fatal(err)}
 raw,_=json.Marshal(Request{Script:`module.exports.home=()=>({isolated:typeof globalThis.dtvTransientValue==="undefined",alias:window===globalThis})`,Method:"home"})
 got,err:=Evaluate(context.Background(),raw,false)
 if err!=nil||got!=`{"isolated":true,"alias":true}`{
  t.Fatalf("runtime isolation: %q %v",got,err)
 }
}

func TestWorkerAdditionalDisplayContracts(t *testing.T) {
 invoke:=func(script,method string,args []any)(string,error){raw,err:=json.Marshal(Request{Script:script,Method:method,Args:args});if err!=nil{return "",err};return Evaluate(context.Background(),raw,false)}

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
  {"oversized result",`module.exports.home=()=>({text:"繁".repeat(2000000)})`,"home",nil},
  {"too many args",`module.exports.home=()=>({})`,"home",[]any{1,2,3,4,5}},
 }{
  t.Run(tc.name,func(t *testing.T){
   if _,err:=invoke(tc.script,tc.method,tc.args);err==nil{t.Fatal("invalid contract accepted")}
  })
 }
}

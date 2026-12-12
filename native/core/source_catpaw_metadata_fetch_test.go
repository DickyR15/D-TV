package core

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "testing"
 "time"
)

func TestReviewedCatPawMetadataFetchContract(t *testing.T) {
 const address="https://metadata.example.test/catalog"
 calls:=0
 status:=200
 client:=&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
  calls++
  if req.URL.String()!=address || req.Header.Get("Cookie")!="" || req.Header.Get("Authorization")!="" {t.Fatal("unapproved metadata transport")}
  body:=`{"id":"1234567890123456789"}`
  if req.Method=="HEAD"{body=""}
  return &http.Response{StatusCode:status,Body:io.NopCloser(strings.NewReader(body)),Header:http.Header{"Location":[]string{"https://other.example.test/"}}},nil
 })}
 broker:=&manifestHTTPHost{client:client,grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true,"HEAD":true}}},limit:2}
 const script=`module.exports={category:async()=>{
 const r=await fetch("https://metadata.example.test/catalog");
 const data=await r.json();
 const h=await fetch("https://metadata.example.test/catalog",{method:"HEAD"});
 return {id:data.id,head:h.status,ok:r.ok};
 }}`
 got,err:=callReviewedCatPawWithMetadata(context.Background(),script,"category",nil,nil,broker)
 if err!=nil || got!=`{"id":"1234567890123456789","head":200,"ok":true}` || calls!=2 {t.Fatalf("metadata contract: %s %v %d",got,err,calls)}
 for _,bad:=range []string{
 `module.exports={category:()=>fetch("https://other.example.test/")}`,
 `module.exports={category:()=>fetch("https://metadata.example.test/catalog",{method:"POST"})}`,
 `module.exports={category:()=>fetch("https://metadata.example.test/catalog",{headers:{Authorization:"test"}})}`,
 }{
 if _,err:=callReviewedCatPawWithMetadata(context.Background(),bad,"category",nil,nil,broker);err==nil {t.Fatal("unapproved metadata request accepted")}
 }
 if calls!=2 {t.Fatal("unapproved request reached transport")}
 if _,err:=callReviewedCatPawWithMetadata(context.Background(),`module.exports={play:()=>({})}`,"play",nil,nil,broker);err==nil {t.Fatal("playback metadata capability accepted")}
 for _,code:=range []int{302,403,429,444}{
 status=code
 got,err=callReviewedCatPawWithMetadata(context.Background(),`module.exports={category:async()=>{const r=await fetch("https://metadata.example.test/catalog");let denied=false;try{await r.text()}catch(e){denied=true}return {status:r.status,denied}}}`,"category",nil,nil,broker)
 if err!=nil || !strings.Contains(got,`"denied":true`) {t.Fatalf("denial not preserved: %s %v",got,err)}
 }
 if calls!=6 {t.Fatalf("unexpected retries or redirects: %d",calls)}
}

func TestReviewedCatPawMetadataFetchLimit(t *testing.T) {
 const address="https://metadata.example.test/catalog"
 calls:=0
 broker:=&manifestHTTPHost{client:&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
 calls++
 return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader("{}")),Header:http.Header{}},nil
 })},grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true}}},limit:1}
 if _,err:=callReviewedCatPawWithMetadata(context.Background(),`module.exports={category:async()=>{await fetch("https://metadata.example.test/catalog");await fetch("https://metadata.example.test/catalog");return {}}}`,"category",nil,nil,broker);err==nil || calls!=1 {t.Fatal("metadata request limit not enforced")}
}

func TestReviewedCatPawMetadataFetchPreservesExactNumericIDs(t *testing.T) {
 const address="https://metadata.example.test/catalog"
 calls:=0
 broker:=&manifestHTTPHost{
  client:&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
   calls++
   if req.Method!="GET" || req.URL.String()!=address {t.Fatal("unexpected request")}
   return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(`{"list":[{"vod_id":7681903520873729048,"vod_name":"測試"},{"vod_id":7681903520873729049,"vod_name":"測試二"}],"page":1,"score":4.5,"literal":"7681903520873729048"}`)),Header:http.Header{}},nil
  })},
  grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true}}},limit:1,
 }
 const script=`module.exports={search:async()=>{
  const r=await fetch("https://metadata.example.test/catalog");
  const data=await r.json();
  return {list:data.list,page:data.page,score:data.score,literal:data.literal};
 }}`
 got,err:=callReviewedCatPawWithMetadata(context.Background(),script,"search",nil,nil,broker)
 const want=`{"list":[{"vod_id":"7681903520873729048","vod_name":"測試"},{"vod_id":"7681903520873729049","vod_name":"測試二"}],"page":1,"score":4.5,"literal":"7681903520873729048"}`
 if err!=nil || got!=want || calls!=1 {t.Fatalf("exact metadata ID contract failed: %s %v %d",got,err,calls)}
}

func TestReviewedCatPawApprovedJSONPostMetadata(t *testing.T) {
 const address="https://metadata.example.test/query"
 const payload=`{"query":"fixture"}`
 calls:=0
 status:=200
 broker:=&manifestHTTPHost{
  client:&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
   calls++
   raw,err:=io.ReadAll(req.Body)
   if err!=nil||req.Method!="POST"||req.URL.String()!=address||string(raw)!=payload||req.Header.Get("Content-Type")!="application/json"||req.Header.Get("Authorization")!=""||req.Header.Get("Cookie")!="" {t.Fatal("unexpected approved metadata request")}
   return &http.Response{StatusCode:status,Body:io.NopCloser(strings.NewReader(`{"list":[{"vod_id":7681903520873729048,"vod_name":"Fixture","vod_content":"Description"}]}`)),Header:http.Header{"Location":[]string{"https://other.example.test/"}}},nil
  })},
  grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"POST":true}}},
  catPawMetadataPOST:map[string]string{address:payload},limit:1,
 }
 const script=`module.exports={
 search:async()=>{const r=await fetch("https://metadata.example.test/query",{method:"POST",body:JSON.stringify({query:"fixture"})});return await r.json()},
 detail:async()=>{const r=await fetch("https://metadata.example.test/query",{method:"POST",body:JSON.stringify({query:"fixture"})});return JSON.stringify(await r.json())}
 }`
 native:=Drama{ID:"hongguo:7681903520873729048",Source:sourceHongguo,SourceID:"7681903520873729048",Title:"Fixture"}
 for _,method:=range []string{"search","detail"}{
  raw,err:=callReviewedCatPawWithMetadata(context.Background(),script,method,nil,nil,broker)
  if err!=nil{t.Fatal(err)}
  rows,err:=reconcileCatPawReviewSearch(json.RawMessage(raw),[]Drama{native})
  if err!=nil||len(rows)!=1||rows[0].Desc!="Description"{t.Fatal("metadata reconciliation failed",err)}
 }
 for _,bad:=range []string{
  `fetch("https://metadata.example.test/query",{method:"POST",body:"{}"})`,
  `fetch("https://metadata.example.test/query",{method:"POST",body:{query:"fixture"}})`,
  `fetch("https://metadata.example.test/query",{method:"POST",body:'{"query":"fixture"}',headers:{Authorization:"test"}})`,
  `fetch("https://other.example.test/",{method:"POST",body:'{"query":"fixture"}'})`,
  `fetch("https://metadata.example.test/query",{method:"GET",body:'{"query":"fixture"}'})`,
 }{
  if _,err:=callReviewedCatPawWithMetadata(context.Background(),"module.exports.search=async()=>{await "+bad+";return {}}","search",nil,nil,broker);err==nil{t.Fatal("unapproved metadata request accepted")}
 }
 if calls!=2{t.Fatal("unapproved request reached transport",calls)}
 delete(broker.catPawMetadataPOST,address)
 if _,err:=callReviewedCatPawWithMetadata(context.Background(),script,"search",nil,nil,broker);err==nil||calls!=2{t.Fatal("method grant alone allowed POST")}
 broker.catPawMetadataPOST[address]=payload
 status=444
 if _,err:=callReviewedCatPawWithMetadata(context.Background(),script,"search",nil,nil,broker);err==nil||calls!=3{t.Fatal("denial was not preserved")}
 if _,err:=callReviewedCatPawWithMetadata(context.Background(),script,"play",nil,nil,broker);err==nil||calls!=3{t.Fatal("metadata permission leaked into playback")}
}

func TestReviewedCatPawMetadataJSONResponseClassification(t *testing.T) {
 const address="https://metadata.example.test/catalog"
 for _,tc:=range []struct{body string;status int;want string}{
  {"",200,"metadata JSON empty"},
  {" \r\n",200,"metadata JSON empty"},
  {"",204,"metadata JSON empty"},
  {"invalid-private-response",200,"metadata JSON invalid"},
  {"private-denial",444,"metadata response rejected"},
 }{
  calls:=0
  broker:=&manifestHTTPHost{
   client:&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
    calls++
    return &http.Response{StatusCode:tc.status,Body:io.NopCloser(strings.NewReader(tc.body)),Header:http.Header{}},nil
   })},
   grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true}}},limit:1,
  }
  const script=`module.exports.search=async()=>{
   const r=await fetch("https://metadata.example.test/catalog");
   try{await r.json();return {error:"unexpected success"};}catch(e){return {error:e.message};}
  }`
  got,err:=callReviewedCatPawWithMetadata(context.Background(),script,"search",nil,nil,broker)
  if err!=nil||got!=`{"error":"`+tc.want+`"}`||calls!=1{t.Fatalf("response classification: %s %v calls=%d",got,err,calls)}
 }
}

func TestReviewedCatPawMetadataFetchOptions(t *testing.T) {
 const address="https://metadata.example.test/catalog"
 calls:=0
 broker:=&manifestHTTPHost{client:&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
  calls++
  deadline,ok:=req.Context().Deadline()
  if !ok || time.Until(deadline)>time.Second || req.Header.Get("Accept")!="application/json" {t.Fatal("metadata options not applied")}
  return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader("{}")),Header:http.Header{"Content-Type":[]string{"application/json"},"Set-Cookie":[]string{"private"},"Location":[]string{"https://other.example.test/"}}},nil
 })},grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true}}},limit:1}
 const script=`module.exports.search=async()=>{
   const r=await fetch("https://metadata.example.test/catalog",{headers:{Accept:"application/json"},redirect:"manual",timeoutMs:1000});
   return {status:r.status,content:r.headers.get("CONTENT-TYPE"),missing:r.headers.get("Set-Cookie"),location:r.headers.get("Location"),body:await r.text()};
 }`
 got,err:=callReviewedCatPawWithMetadata(context.Background(),script,"search",nil,nil,broker)
 if err!=nil||got!=`{"status":200,"content":"application/json","missing":null,"location":null,"body":"{}"}`||calls!=1{t.Fatalf("metadata options: %s %v %d",got,err,calls)}
 for _,opts:=range []string{
  `{redirect:"follow"}`,`{timeoutMs:2001}`,`{timeoutMs:0}`,`{headers:{Cookie:"private"}}`,`{headers:{Accept:123}}`,`{headers:{Accept:"a",accept:"b"}}`,
 }{
  if _,err:=callReviewedCatPawWithMetadata(context.Background(),`module.exports.search=async()=>{await fetch("https://metadata.example.test/catalog",`+opts+`);return {}}`,"search",nil,nil,broker);err==nil{t.Fatal("invalid metadata option accepted")}
 }
 if calls!=1{t.Fatal("invalid options reached transport")}
}

func TestReviewedCatPawApprovedResponseHeaderList(t *testing.T) {
 const address="https://metadata.example.test/catalog"
 calls:=0
 broker:=&manifestHTTPHost{
  client:&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
   calls++
   return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader("{}")),Header:http.Header{
    "Cache-Control":[]string{"no-cache","max-age=60"},
    "Content-Type":[]string{"application/json"},
    "Set-Cookie":[]string{"private"},
    "Location":[]string{"https://other.example.test/"},
   }},nil
  })},
  grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true}}},limit:1,
 }
 const script=`module.exports.search=async()=>{
  const r=await fetch("https://metadata.example.test/catalog",{redirect:"manual"});
  return {cache:r.headers.get("Cache-Control"),lower:r.headers["cache-control"],
   cookie:r.headers.get("set-cookie"),location:r.headers.get("location")};
 }`
 got,err:=callReviewedCatPawWithMetadata(context.Background(),script,"search",nil,nil,broker)
 if err!=nil||calls!=1||got!=`{"cache":"no-cache, max-age=60","lower":"no-cache, max-age=60","cookie":null,"location":null}`{
  t.Fatal("approved response headers contract failed",err)
 }
}

func TestReviewedCatPawMetadataNativeTimeoutPolicy(t *testing.T) {
 const address="https://metadata.example.test/catalog"
 var budgets []time.Duration
 broker:=&manifestHTTPHost{
  client:&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
   deadline,ok:=req.Context().Deadline()
   if !ok{t.Fatal("missing request deadline")}
   budgets=append(budgets,time.Until(deadline))
   return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader("{}")),Header:http.Header{}},nil
  })},grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true}}},limit:1,
  catPawMetadataTimeoutLimit:30*time.Second,
 }
 for _,tc:=range []struct{opts string;want time.Duration}{
  {"{}",12*time.Second},{`{timeoutMs:30000}`,30*time.Second},{`{timeoutMs:5000}`,5*time.Second},
 }{
  raw,err:=callReviewedCatPawWithMetadata(context.Background(),`module.exports.search=async()=>{const r=await fetch("https://metadata.example.test/catalog",`+tc.opts+`);return {status:r.status}}`,"search",nil,nil,broker)
  if err!=nil||raw!=`{"status":200}`{t.Fatal("approved metadata timeout failed",err)}
  got:=budgets[len(budgets)-1]
  if got>tc.want||got<tc.want-2*time.Second{t.Fatalf("timeout budget %v expected %v",got,tc.want)}
 }
 if _,err:=callReviewedCatPawWithMetadata(context.Background(),`module.exports.search=async()=>{await fetch("https://metadata.example.test/catalog",{timeoutMs:30001});return {}}`,"search",nil,nil,broker);err==nil||len(budgets)!=3{t.Fatal("timeout exceeded approved policy")}
 if _,err:=callReviewedCatPawWithMetadata(context.Background(),`module.exports.search=async()=>{await fetch("https://other.example.test/",{timeoutMs:30000});return {}}`,"search",nil,nil,broker);err==nil||len(budgets)!=3{t.Fatal("timeout policy extended destination grant")}
 ctx,cancel:=context.WithTimeout(context.Background(),time.Second)
 defer cancel()
 if _,err:=callReviewedCatPawWithMetadata(ctx,`module.exports.search=async()=>{await fetch("https://metadata.example.test/catalog",{timeoutMs:30000});return {}}`,"search",nil,nil,broker);err!=nil{t.Fatal(err)}
 if len(budgets)!=4||budgets[3]>time.Second{t.Fatal("parent deadline was not preserved")}
}

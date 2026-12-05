package core

import (
 "context"
 "io"
 "net/http"
 "strings"
 "testing"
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

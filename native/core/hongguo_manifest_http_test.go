package core

import (
 "context"
 "errors"
 "io"
 "net/http"
 "strings"
 "testing"
)

func TestManifestHTTPHostContract(t *testing.T){
 const address="https://metadata.example.test/resource"
 count:=0
 client:=&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
  count++
  if req.Header.Get("Cookie")!=""||req.Header.Get("Authorization")!=""{t.Fatal("credential leak")}
  body:="fixture"
  status:=200
  if req.Method=="POST"{
   raw,_:=io.ReadAll(req.Body)
   if string(raw)!="abc"{t.Fatal("binary request lost")}
   body=string([]byte{0,255})
  }
  if req.Method=="HEAD"{body=""}
  if req.Header.Get("Accept")=="application/problem+json"{status=429;body=`{"retry":true}`}
  return &http.Response{StatusCode:status,Body:io.NopCloser(strings.NewReader(body)),Header:http.Header{"Content-Type":[]string{"application/octet-stream"}}},nil
 })}
 r,e:=newManifestV1Runtime(context.Background());if e!=nil{t.Fatal(e)};defer r.close()
 h:=&manifestHTTPHost{client:client,grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true,"HEAD":true,"POST":true}}},limit:10}
 if e=h.install(r);e!=nil{t.Fatal(e)}
 script:=`(function(){
 const url="https://metadata.example.test/resource";
 const a=host.fetchText({url});
 const b=host.fetch({url,method:"POST",body:new Uint8Array([97,98,99]),binary:true});
 const c=host.fetch({url,method:"HEAD"});
 let backoff=false;try{host.fetch({url,headers:{Accept:"application/problem+json"}})}catch(e){backoff=e.status===429&&e.backoff===true&&e.blocked===true}
 const d=host.fetch({url,headers:{Accept:"application/problem+json"},acceptStatus:[429]});
 return a.body==="fixture"&&b.body instanceof Uint8Array&&b.body[1]===255&&c.body===""&&backoff&&d.status===429&&host.preferredSite()==="https://metadata.example.test";
 })()`
 v,e:=r.vm.RunString(script);if e!=nil||!v.ToBoolean()||count!=5{t.Fatal("HTTP contract failed",e,count)}
 for _,bad:=range []string{
 `host.fetch({url:"https://other.example.test/resource"})`,
 `host.fetch({url:"https://metadata.example.test/resource",headers:{Cookie:"test"}})`,
 `host.fetch({url:"https://metadata.example.test/resource",method:"PUT"})`,
 }{if _,e:=r.vm.RunString(bad);e==nil{t.Fatal("unapproved request accepted")}}
 if count!=5{t.Fatal("rejected request reached transport")}
}

func TestManifestHTTPHostJSONHeadAndCancellation(t *testing.T){
 const address="https://metadata.example.test/head"
 ctx,cancel:=context.WithCancel(context.Background());defer cancel()
 late:=false
 client:=&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
  if late{cancel()}
  return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader("")),Header:http.Header{"Content-Type":[]string{"application/json"}}},nil
 })}
 r,e:=newManifestV1Runtime(ctx);if e!=nil{t.Fatal(e)};defer r.close()
 h:=&manifestHTTPHost{client:client,grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"HEAD":true,"GET":true}}},limit:5,jsonOnly:true}
 if e=h.install(r);e!=nil{t.Fatal(e)}
 v,e:=r.vm.RunString(`host.fetch({url:"https://metadata.example.test/head",method:"HEAD"}).status`)
 if e!=nil||v.ToInteger()!=200{t.Fatal("JSON HEAD rejected",e)}
 if _,e=r.vm.RunString(`host.fetch({url:"https://metadata.example.test/head"})`);e==nil{t.Fatal("empty JSON GET accepted")}
 late=true
 if _,e=h.request(ctx,address,"HEAD",nil,nil,0);e!=context.Canceled{t.Fatalf("late response accepted: %v",e)}
}

type manifestCanceledFixtureBody struct{cancel context.CancelFunc}
func (b manifestCanceledFixtureBody) Read(p []byte)(int,error){
 b.cancel()
 return copy(p,"partial"),errors.New("late read failure")
}
func (b manifestCanceledFixtureBody) Close()error{return nil}

func TestManifestHTTPHostCanceledBodyRead(t *testing.T){
 const address="https://metadata.example.test/resource"
 ctx,cancel:=context.WithCancel(context.Background())
 defer cancel()
 calls:=0
 host:=&manifestHTTPHost{
  client:&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
   calls++
   return &http.Response{StatusCode:200,Body:manifestCanceledFixtureBody{cancel:cancel},Header:http.Header{}},nil
  })},
  grants:map[string]manifestHTTPGrant{address:{methods:map[string]bool{"GET":true}}},limit:1,
 }
 reply,err:=host.request(ctx,address,"GET",nil,nil,0)
 if !errors.Is(err,context.Canceled)||len(reply.body)!=0||reply.status!=0||calls!=1{t.Fatal("canceled response body retained",err,calls)}
 if _,err:=host.request(ctx,address,"GET",nil,nil,0);!errors.Is(err,context.Canceled)||calls!=1{t.Fatal("canceled request reached transport again",err,calls)}
}

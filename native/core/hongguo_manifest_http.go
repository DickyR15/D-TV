package core

import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "net/url"
 "strings"
 "time"
 "unicode/utf8"

 "github.com/dop251/goja"
)

// General HTTP contract for application-approved public metadata services.
// Grant is an exact URL/method pair; a module cannot extend it. The native
// caller supplies the transport, with its own public-network policy. This
// host never imports cookies, private signing headers or playback credentials.
type manifestHTTPGrant struct {
 methods map[string]bool
}
type manifestHTTPHost struct {
 client *http.Client
 grants map[string]manifestHTTPGrant
 calls int
 limit int
 preferred string
 jsonOnly bool
}

type manifestHTTPReply struct {
 status int
 body []byte
 headers map[string]string
 address string
}

func (h *manifestHTTPHost) request(ctx context.Context,address,method string,headers map[string]string,body []byte,timeout time.Duration)(manifestHTTPReply,error){
 var out manifestHTTPReply
 u,e:=url.Parse(address)
 grant,ok:=h.grants[address]
 if e!=nil||len(address)>8192||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.Fragment!=""||u.Opaque!=""||!ok||!grant.methods[method]||h.client==nil{
  return out,errors.New("HTTP destination or method not approved")
 }
 if method!="GET"&&method!="HEAD"&&method!="POST"{return out,errors.New("unsupported HTTP method")}
 if (method!="POST"&&len(body)>0)||len(body)>128<<10{return out,errors.New("HTTP request body not approved")}
 if timeout<=0||timeout>4*time.Second{timeout=4*time.Second}
 ctx,cancel:=context.WithTimeout(ctx,timeout);defer cancel()
 req,e:=http.NewRequestWithContext(ctx,method,address,bytes.NewReader(body))
 if e!=nil{return out,e}
 req.Header.Set("Accept","application/json, text/plain, text/html")
 if method=="POST"{req.Header.Set("Content-Type","application/octet-stream")}
 if len(headers)>16{return out,errors.New("HTTP header limit")}
 for k,v:=range headers{
  switch strings.ToLower(k){
  case "accept","accept-language","cache-control","pragma","if-none-match","if-modified-since":
  case "content-type":
   if method!="POST"{return out,errors.New("HTTP content type not approved")}
  default:return out,errors.New("HTTP header not approved")
  }
  if len(v)>2048||strings.ContainsAny(v,"\r\n\x00"){return out,errors.New("invalid HTTP header")}
  req.Header.Set(k,v)
 }
 client:=*h.client
 client.Jar=nil
 client.CheckRedirect=func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}
 res,e:=client.Do(req);if e!=nil{return out,errors.New("HTTP transport failed")}
 defer res.Body.Close()
 out.status=res.StatusCode;out.address=address;out.headers=map[string]string{}
 for _,k:=range []string{"Content-Type","Content-Length","Cache-Control","ETag","Last-Modified","Retry-After"}{
  if v:=res.Header.Get(k);v!=""&&len(v)<=4096{out.headers[strings.ToLower(k)]=v}
 }
 if method!="HEAD"{
  out.body,e=io.ReadAll(io.LimitReader(res.Body,(512<<10)+1))
  if e!=nil{return manifestHTTPReply{},errors.New("HTTP response read failed")}
  if len(out.body)>512<<10{return manifestHTTPReply{},errManifestHTTPOversized}
 }
 if res.StatusCode>=200&&res.StatusCode<300{h.preferred=u.Scheme+"://"+u.Host}
 return out,nil
}

var errManifestHTTPOversized=errors.New("HTTP response too large")

func (h *manifestHTTPHost) install(r *manifestV1Runtime)error{
 vm:=r.vm
 raise:=func(message string,status int,body string,oversized bool){
  obj:=vm.NewGoError(errors.New(message))
  _=obj.Set("status",status)
  _=obj.Set("body",body)
  _=obj.Set("oversized",oversized)
  _=obj.Set("backoff",status==429||status==503)
  _=obj.Set("blocked",status==401||status==403||status==429)
  panic(obj)
 }
 // JSON/text/binary requests share one bounded, synchronous host.
 call:=func(textOnly bool)func(goja.FunctionCall)goja.Value{
  return func(call goja.FunctionCall)goja.Value{
   h.calls++;if h.calls>h.limit{raise("HTTP request limit",0,"",false)}
   obj,ok:=call.Argument(0).(*goja.Object)
   if !ok{panic(vm.NewTypeError("request object required"))}
   for _,key:=range obj.Keys(){
    switch key{case "url","method","headers","body","binary","acceptStatus","timeoutMs":
    default:panic(vm.NewTypeError("unsupported HTTP request field"))}
   }
   field:=func(key string)goja.Value{
    v:=obj.Get(key);if v==nil||goja.IsUndefined(v)||goja.IsNull(v){return nil};return v
   }
   address:=field("url");if address==nil{panic(vm.NewTypeError("URL required"))}
   method:="GET";if v:=field("method");v!=nil{method=strings.ToUpper(v.String())}
   if textOnly&&method!="GET"{panic(vm.NewTypeError("text request is read-only"))}
   headers:=map[string]string{}
   if v:=field("headers");v!=nil{
    o,ok:=v.(*goja.Object);if !ok{panic(vm.NewTypeError("invalid headers"))}
    for _,key:=range o.Keys(){headers[key]=o.Get(key).String()}
   }
   var body []byte
   if v:=field("body");v!=nil{
    switch x:=v.Export().(type){
    case string:body=[]byte(x)
    case []uint8:body=append([]byte(nil),x...)
    default:panic(vm.NewTypeError("HTTP body must be text or Uint8Array"))
    }
   }
   timeout:=4*time.Second
   if v:=field("timeoutMs");v!=nil{
    n:=v.ToInteger();if n<1||n>4000{panic(vm.NewTypeError("invalid HTTP timeout"))}
    timeout=time.Duration(n)*time.Millisecond
   }
   binary:=false;if v:=field("binary");v!=nil{binary=v.ToBoolean()}
   if textOnly&&binary{panic(vm.NewTypeError("text response required"))}
   accepted:=map[int]bool{}
   if v:=field("acceptStatus");v!=nil{
    var codes []int
    if vm.ExportTo(v,&codes)!=nil||len(codes)>16{panic(vm.NewTypeError("invalid acceptStatus"))}
    for _,code:=range codes{if code<400||code>599{panic(vm.NewTypeError("invalid acceptStatus"))};accepted[code]=true}
   }
   res,e:=h.request(r.ctx,address.String(),method,headers,body,timeout)
   if e!=nil{raise("HTTP request failed",0,"",errors.Is(e,errManifestHTTPOversized))}
   status:=res.status
   if (status<200||status>=300)&&(!accepted[status]||!json.Valid(res.body)){
    // Never echo arbitrary provider error bodies into application logs.
    raise("HTTP response rejected",status,"",false)
   }
   if h.jsonOnly&&(binary||!json.Valid(res.body)){raise("invalid JSON metadata response",status,"",false)}
   if !binary&&!utf8.Valid(res.body){raise("invalid text response",status,"",false)}
   var value any=string(res.body)
   if binary{
    v,e:=vm.New(vm.Get("Uint8Array"),vm.ToValue(vm.NewArrayBuffer(res.body)))
    if e!=nil{panic(vm.NewTypeError("byte conversion failed"))}
    value=v
   }
   return vm.ToValue(map[string]any{"status":status,"body":value,"url":res.address,"headers":res.headers})
  }
 }
 for name,value:=range map[string]any{
  "fetch":call(false),"fetchText":call(true),
  "preferredSite":func()string{return h.preferred},
  "retries":func()int{return 0},
  "maxPages":func()int{return 500},
  "sleep":func(ms int64){
   if ms<0||ms>1000{panic(vm.NewTypeError("sleep limit"))}
   timer:=time.NewTimer(time.Duration(ms)*time.Millisecond);defer timer.Stop()
   select{case <-timer.C:case <-r.ctx.Done():panic(vm.NewGoError(r.ctx.Err()))}
  },
 }{if e:=r.host.Set(name,value);e!=nil{return e}}
 return nil
}

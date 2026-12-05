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
 "strconv"
 "math"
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
 // Optional exact JSON payload approved by the native metadata caller.
 // No implicit POST permission follows from a URL/method grant.
 catPawMetadataPOST map[string]string
 // Explicit native policy for approved CatPaw metadata requests only.
 catPawMetadataTimeoutLimit time.Duration
 calls int
 limit int
 preferred string
 jsonOnly bool
 playlistGrants map[string]bool
 reservationSeq int
 reservations map[string]manifestHTTPReservation
 nextSlot time.Time
}

type manifestHTTPReply struct {
 status int
 body []byte
 headers map[string]string
 address string
}

func (h *manifestHTTPHost) request(ctx context.Context,address,method string,headers map[string]string,body []byte,timeout time.Duration)(manifestHTTPReply,error){
 return h.requestWithTimeoutLimit(ctx,address,method,headers,body,timeout,4*time.Second)
}

func (h *manifestHTTPHost) requestWithTimeoutLimit(ctx context.Context,address,method string,headers map[string]string,body []byte,timeout,limit time.Duration)(manifestHTTPReply,error){
 var out manifestHTTPReply
 if e:=ctx.Err();e!=nil{return out,e}
 u,e:=url.Parse(address)
 grant,ok:=h.grants[address]
 if e!=nil||len(address)>8192||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.Fragment!=""||u.Opaque!=""||!ok||!grant.methods[method]||h.client==nil{
  return out,errors.New("HTTP destination or method not approved")
 }
 if method!="GET"&&method!="HEAD"&&method!="POST"{return out,errors.New("unsupported HTTP method")}
 if (method!="POST"&&len(body)>0)||len(body)>128<<10{return out,errors.New("HTTP request body not approved")}
 if limit<=0||limit>30*time.Second{return out,errors.New("invalid HTTP timeout policy")}
 if timeout<=0||timeout>limit{timeout=limit}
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
 res,e:=client.Do(req);if e!=nil{if ctx.Err()!=nil{return out,ctx.Err()};return out,errManifestHTTPTransport}
 defer res.Body.Close()
 if e=ctx.Err();e!=nil{return manifestHTTPReply{},e}
 out.status=res.StatusCode;out.address=address;out.headers=map[string]string{}
 for _,k:=range []string{"Content-Type","Content-Length","Cache-Control","ETag","Last-Modified","Retry-After"}{
  v:=res.Header.Get(k)
  // Cache-Control is a comma-separated list; preserve repeated approved
  // values while keeping the existing response header exposure policy.
  if k=="Cache-Control"{v=strings.Join(res.Header.Values(k),", ")}
  if v!=""&&len(v)<=4096&&!strings.ContainsAny(v,"\r\n\x00"){out.headers[strings.ToLower(k)]=v}
 }
 if method!="HEAD"{
  out.body,e=io.ReadAll(io.LimitReader(res.Body,(512<<10)+1))
  if contextErr:=ctx.Err();contextErr!=nil{return manifestHTTPReply{},contextErr}
  if e!=nil{return manifestHTTPReply{},errors.New("HTTP response read failed")}
  if len(out.body)>512<<10{return manifestHTTPReply{},errManifestHTTPOversized}
 }
 if e=ctx.Err();e!=nil{return manifestHTTPReply{},e}
 if res.StatusCode>=200&&res.StatusCode<300{h.preferred=u.Scheme+"://"+u.Host}
 return out,nil
}

var errManifestHTTPTransport=errors.New("HTTP transport failed")
var errManifestHTTPOversized=errors.New("HTTP response too large")


type manifestHTTPReservation struct {
 address string
 expires time.Time
}

// A reservation is an invocation-local request slot, not a credential.
// Reservations cannot expand grants or be reused after a request.
func (h *manifestHTTPHost) reserve(ctx context.Context,address string)(string,error){
 grant,ok:=h.grants[address]
 if !ok||len(grant.methods)==0||h.reservationSeq>=h.limit{return "",errors.New("request slot not approved")}
 if err:=ctx.Err();err!=nil{return "",err}
 if delay:=time.Until(h.nextSlot);delay>0{
  timer:=time.NewTimer(delay);defer timer.Stop()
  select{case <-timer.C:case <-ctx.Done():return "",ctx.Err()}
 }
 if err:=ctx.Err();err!=nil{return "",err}
 h.nextSlot=time.Now().Add(100*time.Millisecond)
 h.reservationSeq++
 ticket:="slot-"+strconv.Itoa(h.reservationSeq)
 if h.reservations==nil{h.reservations=map[string]manifestHTTPReservation{}}
 h.reservations[ticket]=manifestHTTPReservation{address:address,expires:time.Now().Add(2*time.Second)}
 return ticket,nil
}

func (h *manifestHTTPHost) consumeReservation(ticket,address string)bool{
 slot,ok:=h.reservations[ticket]
 if !ok{return false}
 delete(h.reservations,ticket)
 return slot.address==address&&time.Now().Before(slot.expires)
}

// Only a separately granted, clear HLS media playlist is supported.
// No segment/key requests, DRM, master playlist traversal or rewriting.
func manifestClearPlaylist(body []byte)(int64,error){
 if len(body)==0||len(body)>512<<10||!utf8.Valid(body){return 0,errors.New("invalid playlist")}
 lines:=strings.Split(strings.ReplaceAll(string(body),"\r\n","\n"),"\n")
 if len(lines)<2||strings.TrimSpace(lines[0])!="#EXTM3U"{return 0,errors.New("invalid playlist header")}
 var total float64
 segments:=0
 pending:=false
 for _,raw:=range lines[1:]{
  line:=strings.TrimSpace(raw)
  if line==""{continue}
  if strings.HasPrefix(line,"#EXT-X-KEY")||strings.HasPrefix(line,"#EXT-X-SESSION-KEY")||strings.HasPrefix(line,"#EXT-X-STREAM-INF")||strings.HasPrefix(line,"#EXT-X-I-FRAME-STREAM-INF")||strings.HasPrefix(line,"#EXT-X-MEDIA:")||strings.HasPrefix(line,"#EXT-X-SESSION-DATA"){
   return 0,errors.New("playlist is protected or requires separate authorization")
  }
  if strings.HasPrefix(line,"#EXTINF:"){
   if pending{return 0,errors.New("invalid segment duration")}
   number:=strings.SplitN(strings.TrimPrefix(line,"#EXTINF:"),",",2)[0]
   duration,e:=strconv.ParseFloat(number,64)
   if e!=nil||math.IsNaN(duration)||math.IsInf(duration,0)||duration<=0||duration>86400{return 0,errors.New("invalid segment duration")}
   total+=duration;pending=true
   if total>86400{return 0,errors.New("playlist duration limit")}
  }else if !strings.HasPrefix(line,"#"){
   if !pending{return 0,errors.New("playlist segment has no duration")}
   u,e:=url.Parse(line)
   if e!=nil||u.User!=nil||u.Fragment!=""||u.Opaque!=""||(u.IsAbs()&&u.Scheme!="https")||strings.HasPrefix(line,"//"){return 0,errors.New("invalid segment address")}
   pending=false;segments++
   if segments>10000{return 0,errors.New("playlist segment limit")}
  }
 }
 if pending||segments==0{return 0,errors.New("playlist has no complete segments")}
 return int64(math.Round(total*1000)),nil
}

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
    switch key{case "url","method","headers","body","binary","acceptStatus","timeoutMs","ticket","mirrors":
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
   candidates:=[]string{address.String()}
   if v:=field("mirrors");v!=nil{
    if !textOnly||method!="GET"||field("ticket")!=nil{panic(vm.NewTypeError("mirrors require an unreserved text GET"))}
    var mirrors []string
    if vm.ExportTo(v,&mirrors)!=nil||len(mirrors)>3{panic(vm.NewTypeError("invalid mirror list"))}
    seen:=map[string]bool{candidates[0]:true}
    for _,mirror:=range mirrors{
     grant,ok:=h.grants[mirror]
     if !ok||!grant.methods["GET"]||seen[mirror]{panic(vm.NewTypeError("mirror not approved"))}
     seen[mirror]=true;candidates=append(candidates,mirror)
    }
   }
   if v:=field("ticket");v!=nil&&!h.consumeReservation(v.String(),address.String()){panic(vm.NewTypeError("invalid or expired request slot"))}
   var res manifestHTTPReply
   var e error
   for i,candidate:=range candidates{
    if i>0{h.calls++;if h.calls>h.limit{raise("HTTP request limit",0,"",false)}}
    res,e=h.request(r.ctx,candidate,method,headers,body,timeout)
    // Only transient network/gateway failures can advance to an explicitly
    // approved mirror. Never retry authorization, redirects or backoff.
    if i+1<len(candidates)&&r.ctx.Err()==nil&&(errors.Is(e,errManifestHTTPTransport)||(e==nil&&(res.status==502||res.status==504)&&!accepted[res.status])){continue}
    break
   }
   if e!=nil{raise("HTTP request failed",0,"",errors.Is(e,errManifestHTTPOversized))}
   status:=res.status
   if (status<200||status>=300)&&(!accepted[status]||!json.Valid(res.body)){
    // Never echo arbitrary provider error bodies into application logs.
    raise("HTTP response rejected",status,"",false)
   }
   if h.jsonOnly&&(binary||(method!="HEAD"&&!json.Valid(res.body))){raise("invalid JSON metadata response",status,"",false)}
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
  "reserve":func(call goja.FunctionCall)goja.Value{
   o,ok:=call.Argument(0).(*goja.Object);if !ok{panic(vm.NewTypeError("reservation object required"))}
   for _,key:=range o.Keys(){if key!="url"&&key!="lane"&&key!="background"{panic(vm.NewTypeError("unsupported reservation field"))}}
   address:=o.Get("url");if address==nil||goja.IsUndefined(address){panic(vm.NewTypeError("URL required"))}
   ticket,e:=h.reserve(r.ctx,address.String());if e!=nil{raise("request slot unavailable",0,"",false)}
   return vm.ToValue(ticket)
  },
  "fetchPlaylist":func(call goja.FunctionCall)goja.Value{
   h.calls++;if h.calls>h.limit{raise("HTTP request limit",0,"",false)}
   o,ok:=call.Argument(0).(*goja.Object);if !ok{panic(vm.NewTypeError("playlist request required"))}
   for _,key:=range o.Keys(){if key!="url"{panic(vm.NewTypeError("unsupported playlist request field"))}}
   address:=o.Get("url")
   if address==nil||goja.IsUndefined(address)||!h.playlistGrants[address.String()]{panic(vm.NewTypeError("playlist not independently approved"))}
   res,e:=h.request(r.ctx,address.String(),"GET",nil,nil,4*time.Second)
   if e!=nil{raise("playlist request failed",0,"",errors.Is(e,errManifestHTTPOversized))}
   if res.status!=200{raise("playlist response rejected",res.status,"",false)}
   duration,e:=manifestClearPlaylist(res.body);if e!=nil{panic(vm.NewTypeError("playlist is not an approved clear media playlist"))}
   return vm.ToValue(map[string]any{"playlist":string(res.body),"url":res.address,"durationMs":duration})
  },
  "preferredSite":func()string{return h.preferred},

 }{if e:=r.host.Set(name,value);e!=nil{return e}}
 return nil
}

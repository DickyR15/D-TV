package core

import (
 "context"
 "errors"
 "net/url"
 "time"

 "github.com/dop251/goja"
)

// Capabilities are provided by the application, not by a manifest. This
// broker is read-only and scoped to exact, independently approved URLs.
// It does not create accounts, sign requests, or obtain media credentials.
type manifestV1ReadBroker struct {
 approved map[string]bool
 read func(context.Context,string)(map[string]any,error)
 limit int
 calls int
 text bool
}

func (b *manifestV1ReadBroker) install(r *manifestV1Runtime)error{
 vm:=r.vm
 name:="fetch"
 if b.text{name="fetchText"}
 return r.host.Set(name,func(call goja.FunctionCall)goja.Value{
  b.calls++
  if b.calls>b.limit{panic(vm.NewTypeError("metadata request limit"))}
  obj,ok:=call.Argument(0).(*goja.Object)
  if !ok{panic(vm.NewTypeError("request object required"))}
  for _,key:=range obj.Keys(){
   if key=="url"||key=="method"{continue}
   if b.text&&(key=="referer"||key=="noCache"){continue}
   panic(vm.NewTypeError("unsupported metadata request field"))
  }
  raw:=obj.Get("url")
  if raw==nil||goja.IsUndefined(raw){panic(vm.NewTypeError("URL required"))}
  address:=raw.String()
  u,err:=url.Parse(address)
  if err!=nil||len(address)>8192||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.Fragment!=""||u.Opaque!=""||!b.approved[address]{
   panic(vm.NewTypeError("metadata endpoint not approved"))
  }
  method:=obj.Get("method")
  if method!=nil&&!goja.IsUndefined(method)&&method.String()!=""&&method.String()!="GET"{
   panic(vm.NewTypeError("read-only metadata host"))
  }
  if b.read==nil{panic(vm.NewTypeError("metadata transport unavailable"))}
  if err:=r.ctx.Err();err!=nil{panic(vm.NewGoError(err))}
  response,err:=b.read(r.ctx,address)
  if err!=nil{panic(vm.NewGoError(errors.New("metadata request failed")))}
  if err:=r.ctx.Err();err!=nil{panic(vm.NewGoError(err))}
  return vm.ToValue(response)
 })
}

// Only a caller-selected public metadata request may use the shared result.
// Memoization is per native operation, including failures; the module cannot
// trigger a second request through a different URL or skip a backoff.
type manifestV1PublicRead struct{
 address string
 fetch func(context.Context)(string,error)
 attempted bool
 body string
 err error
}
func (p *manifestV1PublicRead) get(ctx context.Context)(string,error){
 if err:=ctx.Err();err!=nil{return "",err}
 if !p.attempted{
  p.attempted=true
  if p.fetch==nil{p.err=errors.New("metadata transport unavailable")}else{p.body,p.err=p.fetch(ctx)}
  // Never retain partial response bytes after a transport failure.
  // A canceled fetch must not become a reusable successful snapshot.
  if err:=ctx.Err();err!=nil{p.err=err}
  if p.err==nil&&(len(p.body)==0||len(p.body)>4<<20){
   p.err=errors.New("invalid public metadata response")
  }
  if p.err!=nil{p.body=""}
 }
 if err:=ctx.Err();err!=nil{return "",err}
 return p.body,p.err
}
func (p *manifestV1PublicRead) broker()*manifestV1ReadBroker{
 return &manifestV1ReadBroker{
  approved:map[string]bool{p.address:true},limit:1,text:true,
  read:func(ctx context.Context,address string)(map[string]any,error){
   body,err:=p.get(ctx)
   if err!=nil{return nil,err}
   return map[string]any{"body":body,"url":address,"status":200,"headers":map[string]string{}},nil
  },
 }
}

// Session lifetime here means a bounded JS invocation, not a platform
// login session. Existing native authentication state is never copied.
func newManifestV1NetworkRuntime(parent context.Context)(*manifestV1Runtime,error){
 return newManifestV1RuntimeWithTimeout(parent,12*time.Second)
}

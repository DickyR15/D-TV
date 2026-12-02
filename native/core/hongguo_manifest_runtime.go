package core

import (
 "context"
 "encoding/hex"
 "errors"
 "net/url"
 "time"

 "github.com/dop251/goja"
)

// Shared subset of the public Manifest API 1 contract. Every invocation
// gets a fresh VM and a bounded lifetime. Source-specific capabilities are
// provided explicitly by the caller, never enabled by a module itself.
type manifestV1Runtime struct {
 vm *goja.Runtime
 host *goja.Object
 ctx context.Context
 cancel context.CancelFunc
 stop func() bool
 done chan struct{}
 progress manifestProgressSummary
}

func newManifestV1Runtime(parent context.Context)(*manifestV1Runtime,error){
 return newManifestV1RuntimeWithTimeout(parent,2*time.Second)
}

func newManifestV1RuntimeWithTimeout(parent context.Context, timeout time.Duration)(*manifestV1Runtime,error){
 ctx,cancel:=context.WithTimeout(parent,timeout)
 if err:=ctx.Err();err!=nil{cancel();return nil,err}
 vm:=goja.New()
 vm.SetMaxCallStackSize(256)
 r:=&manifestV1Runtime{vm:vm,host:vm.NewObject(),ctx:ctx,cancel:cancel,done:make(chan struct{})}
 r.stop=context.AfterFunc(ctx,func(){defer close(r.done);vm.Interrupt(ctx.Err())})
 members:=map[string]any{
  "source":sourceHongguo,
  "dramaId":func(id string)string{
   if hongguoExactID(id)==""{panic(vm.NewTypeError("invalid drama ID"))}
   return providerDramaID(sourceHongguo,id)
  },
  "chapterId":func(series,key string)string{
   if hongguoExactID(series)==""||hongguoExactID(key)==""{panic(vm.NewTypeError("invalid chapter ID"))}
   return providerChapterID(sourceHongguo,series,key)
  },
  "hexDecode":func(raw string)goja.Value{
   if len(raw)>64<<10{panic(vm.NewTypeError("byte limit"))}
   b,e:=hex.DecodeString(raw);if e!=nil{panic(vm.NewTypeError("invalid hex"))}
   v,e:=vm.New(vm.Get("Uint8Array"),vm.ToValue(vm.NewArrayBuffer(b)))
   if e!=nil{panic(vm.NewTypeError("byte conversion failed"))}
   return v
  },
  "preserveIntegers":manifestRankingJSON,
  "parseUrl":func(raw string)map[string]any{
   if len(raw)>16<<10{panic(vm.NewTypeError("URL limit"))}
   u,e:=url.Parse(raw);if e!=nil{panic(vm.NewTypeError("invalid URL"))}
   return map[string]any{"scheme":u.Scheme,"host":u.Host,"hostname":u.Hostname(),"port":u.Port(),"path":u.Path,"query":u.RawQuery,"fragment":u.Fragment,"userInfo":u.User!=nil,"href":u.String()}
  },
  "resolveUrl":func(base,ref string)string{
   if len(base)+len(ref)>16<<10{panic(vm.NewTypeError("URL limit"))}
   u,e:=url.Parse(base);if e!=nil{panic(vm.NewTypeError("invalid base URL"))}
   v,e:=url.Parse(ref);if e!=nil{panic(vm.NewTypeError("invalid relative URL"))}
   return u.ResolveReference(v).String()
  },
  "parseHtml":func(raw string)map[string]any{
   v,e:=manifestRankingHTML(raw);if e!=nil{panic(vm.NewGoError(e))}
   return v
  },
 }
 for k,v:=range members{if err:=r.host.Set(k,v);err!=nil{r.close();return nil,err}}
 if err:=installManifestCommonHost(r);err!=nil{r.close();return nil,err}
 if err:=installManifestTextUtilities(r);err!=nil{r.close();return nil,err}
 if err:=vm.Set("host",r.host);err!=nil{r.close();return nil,err}
 if store,ok:=parent.Value(manifestStateStoreKey{}).(*manifestStateStore);ok{
  if err:=installManifestCatalogState(r,store);err!=nil{r.close();return nil,err}
 }
 return r,nil
}

func (r *manifestV1Runtime) close()error{
 if !r.stop(){<-r.done}
 err:=r.ctx.Err()
 r.cancel()
 return err
}

func (r *manifestV1Runtime) load(script string)error{
 if len(script)==0||len(script)>512<<10{return errors.New("invalid module size")}
 if _,err:=r.vm.RunString("var module={exports:{}};var exports=module.exports;");err!=nil{return errors.New("module initialization failed")}
 program,err:=manifestRuntimeProgram(r.ctx,script)
 if err!=nil{if e:=r.ctx.Err();e!=nil{return e};return errors.New("module compilation failed")}
 if e:=r.ctx.Err();e!=nil{return e}
 if _,err=r.vm.RunProgram(program);err!=nil{if e:=r.ctx.Err();e!=nil{return e};return errors.New("module initialization failed")}
 return nil
}

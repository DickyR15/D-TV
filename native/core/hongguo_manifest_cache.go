package core

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "sync"
 "time"

 "github.com/dop251/goja"
)

const (
 manifestMetadataCacheMaxEntries = 64
 manifestMetadataCacheMaxBytes = 4 << 20
 manifestMetadataCacheMaxValue = 512 << 10
 manifestMetadataCacheMaxTTL = 5*time.Minute
)

type manifestMetadataCacheEntry struct {
 value string
 expires time.Time
}

type manifestMetadataCache struct {
 mu sync.Mutex
 entries map[string]manifestMetadataCacheEntry
 size int
 gate chan struct{}
}

func newManifestMetadataCache()*manifestMetadataCache{
 return &manifestMetadataCache{entries:make(map[string]manifestMetadataCacheEntry),gate:make(chan struct{},1)}
}

type manifestMetadataCacheKey struct{}

// A snapshot's namespace includes its module digest, exact metadata input,
// operation and identity. Never reuse a result for changed native data.
func manifestMetadataCacheScope(script,method,argument string,payload []byte)string{
 hash:=sha256.New()
 scriptHash:=sha256.Sum256([]byte(script))
 hash.Write(scriptHash[:])
 hash.Write([]byte(method+"\x00"+argument+"\x00"))
 hash.Write(payload)
 return hex.EncodeToString(hash.Sum(nil))
}
func (c *manifestMetadataCache) removeLocked(scope string){
 if item,ok:=c.entries[scope];ok{
  c.size-=len(item.value)
  delete(c.entries,scope)
 }
}
func (c *manifestMetadataCache) get(scope string,now time.Time)(string,bool){
 c.mu.Lock();defer c.mu.Unlock()
 item,ok:=c.entries[scope]
 if ok&&!now.Before(item.expires){c.removeLocked(scope);return "",false}
 return item.value,ok
}
func (c *manifestMetadataCache) put(scope,value string,ttl time.Duration,now time.Time)error{
 if len(value)>manifestMetadataCacheMaxValue||ttl<0{return errors.New("metadata cache limit")}
 if ttl==0||ttl>manifestMetadataCacheMaxTTL{ttl=manifestMetadataCacheMaxTTL}
 c.mu.Lock();defer c.mu.Unlock()
 for key,item:=range c.entries{if !now.Before(item.expires){c.removeLocked(key)}}
 c.removeLocked(scope)
 for len(c.entries)>=manifestMetadataCacheMaxEntries||c.size+len(value)>manifestMetadataCacheMaxBytes{
  oldest:=""
  for key,item:=range c.entries{
   if oldest==""||item.expires.Before(c.entries[oldest].expires){oldest=key}
  }
  if oldest==""{return errors.New("metadata cache capacity")}
  c.removeLocked(oldest)
 }
 c.entries[scope]=manifestMetadataCacheEntry{value:value,expires:now.Add(ttl)}
 c.size+=len(value)
 return nil
}
func (c *manifestMetadataCache) remove(scope string){
 c.mu.Lock();defer c.mu.Unlock();c.removeLocked(scope)
}

// Only the current projected metadata snapshot may be cached. The JS may
// read or delete its one detail key, but cannot persist arbitrary session
// data, device information, credentials, media URLs or new cache keys.
type manifestMetadataCacheBinding struct{
 cache *manifestMetadataCache
 scope,key,approved string
 exclusive bool
}

func (b *manifestMetadataCacheBinding) install(r *manifestV1Runtime)error{
 vm:=r.vm
 if err:=r.host.Set("cacheGet",func(key string)goja.Value{
  if key!=b.key{return goja.Null()}
  value,ok:=b.cache.get(b.scope,time.Now())
  if !ok{return goja.Null()}
  return vm.ToValue(value)
 });err!=nil{return err}
 if err:=r.host.Set("cacheSet",func(call goja.FunctionCall)goja.Value{
  if call.Argument(0).String()!=b.key{panic(vm.NewTypeError("metadata cache key not approved"))}
  value:=call.Argument(1)
  if goja.IsNull(value){b.cache.remove(b.scope);return goja.Undefined()}
  if goja.IsUndefined(value)||b.approved==""||value.String()!=b.approved{
   panic(vm.NewTypeError("metadata cache value not approved"))
  }
  millis:=call.Argument(2).ToInteger()
  if millis<0{panic(vm.NewTypeError("invalid metadata cache TTL"))}
  if millis>manifestMetadataCacheMaxTTL.Milliseconds(){millis=manifestMetadataCacheMaxTTL.Milliseconds()}
  if err:=b.cache.put(b.scope,b.approved,time.Duration(millis)*time.Millisecond,time.Now());err!=nil{panic(vm.NewGoError(err))}
  return goja.Undefined()
 });err!=nil{return err}
 return r.host.Set("exclusive",func(call goja.FunctionCall)goja.Value{
  fn,ok:=goja.AssertFunction(call.Argument(0))
  if !ok{panic(vm.NewTypeError("metadata exclusive callback required"))}
  release,err:=b.beginExclusive(r.ctx)
  if err!=nil{panic(vm.NewGoError(err))}
  defer release()
  value,err:=fn(goja.Undefined())
  if err!=nil{panic(err)}
  if obj,ok:=value.(*goja.Object);ok{
   then:=obj.Get("then")
   if then!=nil&&!goja.IsUndefined(then)&&!goja.IsNull(then){panic(vm.NewTypeError("synchronous exclusive required"))}
  }
  return value
 })
}

// The native export invocation can hold the same bounded gate through a
// settled Promise. JS callbacks passed to host.exclusive remain synchronous.
func (b *manifestMetadataCacheBinding) beginExclusive(ctx context.Context) (func(),error) {
 if b.exclusive{return nil,errors.New("non-reentrant metadata exclusive required")}
 select{
 case b.cache.gate<-struct{}{}:
 case <-ctx.Done():return nil,ctx.Err()
 }
 b.exclusive=true
 release:=func(){b.exclusive=false;<-b.cache.gate}
 if err:=ctx.Err();err!=nil{release();return nil,err}
 return release,nil
}

// Called only after parsing a caller-provided metadata projection. All
// results still pass the native identity and chapter checks after export.
func (b *manifestMetadataCacheBinding) seed(value string)error{
 b.approved=value
 return b.cache.put(b.scope,value,manifestMetadataCacheMaxTTL,time.Now())
}

func manifestMetadataCacheFor(ctx context.Context,script,method,argument string,payload []byte)*manifestMetadataCacheBinding{
 // Share only inside the owning engine and for the exact selected script.
 // A different script in a trusted context must not reuse the shared store.
 cache,_:=ctx.Value(manifestMetadataCacheKey{}).(*manifestMetadataCache)
 selected,_:=ctx.Value(manifestRankingScriptKey{}).(string)
 if cache==nil||selected==""||selected!=script{cache=newManifestMetadataCache()}
 return &manifestMetadataCacheBinding{cache:cache,scope:manifestMetadataCacheScope(script,method,argument,payload),key:"detail:"+argument}
}

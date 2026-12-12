package core

import(
 "context"
 "strings"
 "testing"
)
func TestManifestCatalogStatePersistsAcrossRuntime(t *testing.T){
 dir:=t.TempDir()
 store:=&manifestStateStore{directory:dir}
 ctx:=context.WithValue(context.Background(),manifestStateStoreKey{},store)
 first,e:=newManifestV1Runtime(ctx);if e!=nil{t.Fatal(e)}
 _,e=first.vm.RunString(`host.saveState("catalog",JSON.stringify({version:1,feeds:{short_play:{offset:2,initialized:true,exhausted:false}}}))`)
 first.close();if e!=nil{t.Fatal(e)}
 // A new runtime and a new store represent a restart or a module upgrade.
 ctx=context.WithValue(context.Background(),manifestStateStoreKey{},&manifestStateStore{directory:dir})
 next,e:=newManifestV1Runtime(ctx);if e!=nil{t.Fatal(e)};defer next.close()
 v,e:=next.vm.RunString(`JSON.parse(host.loadState("catalog")).feeds.short_play.offset`)
 if e!=nil||v.ToInteger()!=2{t.Fatal("catalog state lost",e)}
 for _,script:=range []string{
  `host.saveState("../other", "{}")`,
  `host.saveState("catalog", '{"version":1,"feeds":{},"deviceId":"synthetic"}')`,
  `host.saveState("catalog", '{"version":1,"feeds":{"short_play":{"sessionId":"synthetic"}}}')`,
  `host.saveState("catalog", '{"version":2,"feeds":{}}')`,
 }{if _,e=next.vm.RunString(script);e==nil{t.Fatal("invalid state accepted")}}
 raw,e:=store.load(context.Background(),"catalog")
 if e!=nil||!strings.Contains(raw,`"offset":2`){t.Fatal("rejected write replaced valid state",e)}
}
func TestManifestCatalogStateRejectsCanceledWrite(t *testing.T){
 store:=&manifestStateStore{directory:t.TempDir()}
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 if e:=store.save(ctx,"catalog",`{"version":1,"feeds":{}}`);e==nil{t.Fatal("canceled write accepted")}
}

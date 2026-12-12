package core

import (
 "context"
 "errors"
 "testing"
 "time"
)

func TestManifestMetadataCacheBounds(t *testing.T){
 c:=newManifestMetadataCache()
 now:=time.Now()
 if err:=c.put("a","value",time.Second,now);err!=nil{t.Fatal(err)}
 if v,ok:=c.get("a",now);!ok||v!="value"{t.Fatal("cache miss")}
 if _,ok:=c.get("a",now.Add(time.Second));ok{t.Fatal("expired cache hit")}
 if err:=c.put("a","value",0,now);err!=nil{t.Fatal(err)}
 if _,ok:=c.get("a",now.Add(manifestMetadataCacheMaxTTL));ok{t.Fatal("unbounded TTL")}
 if manifestMetadataCacheScope("script","detail","1",[]byte("a"))==manifestMetadataCacheScope("script","detail","1",[]byte("b")){t.Fatal("snapshot scope collision")}
 for i:=0;i<manifestMetadataCacheMaxEntries+1;i++{
  if err:=c.put(string(rune(i+1)),"v",time.Minute,now);err!=nil{t.Fatal(err)}
 }
 if len(c.entries)>manifestMetadataCacheMaxEntries{t.Fatal("cache capacity exceeded")}
}
func TestManifestMetadataCacheHost(t *testing.T){
 c:=newManifestMetadataCache()
 r,e:=newManifestV1Runtime(context.Background());if e!=nil{t.Fatal(e)};defer r.close()
 b:=&manifestMetadataCacheBinding{cache:c,scope:"snapshot",key:"detail:1"}
 if e=b.install(r);e!=nil{t.Fatal(e)}
 if e=b.seed("approved");e!=nil{t.Fatal(e)}
 v,e:=r.vm.RunString(`host.exclusive(()=>host.cacheGet("detail:1"))`)
 if e!=nil||v.String()!="approved"{t.Fatal("cache read failed",e)}
 for _,code:=range []string{
  `host.cacheSet("other","approved",100)`,
  `host.cacheSet("detail:1","secret",100)`,
  `host.exclusive(()=>host.exclusive(()=>1))`,
 }{if _,e:=r.vm.RunString(code);e==nil{t.Fatal("invalid capability accepted")}}
 if _,e=r.vm.RunString(`host.cacheSet("detail:1","approved",1000)`);e!=nil{t.Fatal(e)}
 other,e:=newManifestV1Runtime(context.Background());if e!=nil{t.Fatal(e)};defer other.close()
 if e=(&manifestMetadataCacheBinding{cache:c,scope:"snapshot",key:"detail:1"}).install(other);e!=nil{t.Fatal(e)}
 v,e=other.vm.RunString(`host.cacheGet("detail:1")`);if e!=nil||v.String()!="approved"{t.Fatal("cross-call cache failed",e)}
 if _,e=other.vm.RunString(`host.cacheSet("detail:1",null,0)`);e!=nil{t.Fatal(e)}
 if _,ok:=c.get("snapshot",time.Now());ok{t.Fatal("delete failed")}
}
func TestManifestMetadataExclusiveCancellation(t *testing.T){
 c:=newManifestMetadataCache()
 c.gate<-struct{}{}
 ctx,cancel:=context.WithTimeout(context.Background(),20*time.Millisecond);defer cancel()
 r,e:=newManifestV1Runtime(ctx);if e!=nil{t.Fatal(e)}
 b:=&manifestMetadataCacheBinding{cache:c,scope:"snapshot",key:"detail:1"}
 if e=b.install(r);e!=nil{t.Fatal(e)}
 _,err:=r.vm.RunString(`host.exclusive(()=>1)`)
 closed:=r.close()
 <-c.gate
 if err==nil||!errors.Is(closed,context.DeadlineExceeded){t.Fatal("exclusive wait not cancelled",err,closed)}
}

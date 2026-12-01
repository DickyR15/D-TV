package core

import (
 "context"
 "errors"
 "testing"
)

func TestManifestV1SharedRuntime(t *testing.T){
 r,err:=newManifestV1Runtime(context.Background())
 if err!=nil{t.Fatal(err)}
 defer r.close()
 if err=r.load(`module.exports.check=()=>({
  id:host.dramaId("7681903520873729048"),
  url:host.resolveUrl("https://example.test/a/b","../c"),
  integer:JSON.parse(host.preserveIntegers('{"id":7681903520873729048}')).id,
  bytes:host.hexDecode("00ff").length,
  absent:typeof host.fetch==="undefined"&&typeof host.finishMedia==="undefined"&&typeof host.cacheGet==="undefined"
 })`);err!=nil{t.Fatal(err)}
 v,err:=r.vm.RunString(`JSON.stringify(module.exports.check())`)
 if err!=nil||v.String()!=`{"id":"hongguo:7681903520873729048","url":"https://example.test/c","integer":"7681903520873729048","bytes":2,"absent":true}`{t.Fatal("shared contract mismatch",err)}
 other,err:=newManifestV1Runtime(context.Background());if err!=nil{t.Fatal(err)};defer other.close()
 v,err=other.vm.RunString("typeof module")
 if err!=nil||v.String()!="undefined"{t.Fatal("VM state leaked")}
}
func TestManifestV1SharedRuntimeCancellation(t *testing.T){
 ctx,cancel:=context.WithCancel(context.Background())
 cancel()
 if _,err:=newManifestV1Runtime(ctx);!errors.Is(err,context.Canceled){t.Fatal("cancellation not propagated",err)}
}

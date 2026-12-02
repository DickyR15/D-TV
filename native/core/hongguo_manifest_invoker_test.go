package core

import (
 "context"
 "errors"
 "testing"
)

func TestManifestUpstreamCommonJSInvoker(t *testing.T){
 r,e:=newManifestV1Runtime(context.Background());if e!=nil{t.Fatal(e)};defer r.close()
 script:=`module.exports={base:2,resolveMedia:function(task){return {value:this.base+task.index}}, categories:function(){return undefined}, thenable:function(){return {then:function(){}}}, asyncResult:async function(){return 1}}`
 if e=r.load(script);e!=nil{t.Fatal(e)}
 v,e:=r.callExport("resolveMedia",[]byte(`[{"index":3}]`))
 if e!=nil||v.String()!=`{"value":5}`{t.Fatal("CommonJS receiver or argument mismatch",e)}
 v,e=r.callExport("categories",[]byte("[]"))
 if e!=nil||v.String()!="null"{t.Fatal("undefined result contract mismatch",e)}
 for _,name:=range []string{"missing","thenable","asyncResult"}{
  if _,e=r.callExport(name,[]byte("[]"));e==nil{t.Fatal("invalid export accepted",name)}
 }
}
func TestManifestUpstreamInvokerCanceled(t *testing.T){
 ctx,cancel:=context.WithCancel(context.Background())
 r,e:=newManifestV1Runtime(ctx);if e!=nil{cancel();t.Fatal(e)}
 defer r.close()
 if e=r.load("module.exports.resolveMedia=()=>1");e!=nil{cancel();t.Fatal(e)}
 cancel()
 if _,e=r.callExport("resolveMedia",[]byte("[]"));!errors.Is(e,context.Canceled){t.Fatal("cancellation not propagated",e)}
}

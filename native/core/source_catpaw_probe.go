package core

import (
 "context"
 "encoding/json"
 "errors"
)

// This built-in, offline fixture exercises the shared contract without invoking
// imported code, issuing requests or changing any existing provider.
const catPawProbeScript = `module.exports={
 init:async()=>true,
 home:async()=>({class:[{type_id:"sample",type_name:"測試"}]}),
 category:async(id,page)=>({page,list:[{vod_id:"sample",vod_name:"測試"}]}),
 detail:async(id)=>({list:[{vod_id:id,vod_name:"測試"}]}),
 search:async(keyword)=>JSON.stringify({list:[{vod_id:"sample",vod_name:keyword}]}),
 play:async()=>({parse:0,url:"https://example.invalid/sample.mp4"})
}`

func catPawRuntimeProbe(ctx context.Context) (map[string]any,error) {
 methods:=[]struct { name string; args []any; key string }{
  {"home",nil,"class"},{"category",[]any{"sample",1},"list"},
  {"detail",[]any{"sample"},"list"},{"search",[]any{"測試"},"list"},
  {"play",[]any{"sample","sample",[]string{}},"url"},
 }
 passed:=make([]string,0,len(methods))
 for _,method:=range methods {
  raw,err:=callReviewedCatPaw(ctx,catPawProbeScript,method.name,method.args,nil)
  if err!=nil{return nil,err}
  var obj map[string]json.RawMessage
  if json.Unmarshal([]byte(raw),&obj)!=nil||len(obj[method.key])==0{return nil,errors.New("共用 JS 介面自我檢測失敗")}
  passed=append(passed,method.name)
 }
 return map[string]any{"engine":"Goja","methods":passed,"network":false,"externalExecution":false,"mediaPlayback":false},nil
}

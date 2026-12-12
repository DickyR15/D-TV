package core

import (
 "context"
 "encoding/json"
 "errors"
)

// This built-in, offline fixture exercises the shared contract without invoking
// imported code, issuing requests or changing any existing provider.
const catPawProbeScript = `module.exports={
 meta:{id:"fixture",name:"測試",version:"1.0.0"},
 init:async()=>true,
 home:async()=>({class:[{type_id:"sample",type_name:"測試"}]}),
 category:async(id,page)=>({page,list:[{vod_id:"sample",vod_name:"測試"}]}),
 detail:async(id)=>({list:[{vod_id:id,vod_name:"測試"}]}),
 search:async(keyword)=>JSON.stringify({list:[{vod_id:"sample",vod_name:keyword}]}),
 suggestions:async(q)=>({items:[q]}),
 rankingBoards:async()=>({items:[{id:"sample",name:"測試"}]}),
 rankings:async(key,page)=>({list:[],page,pagecount:1}),
 recommendations:async(key,page)=>({list:[],page,pagecount:1}),
 seriesSeasons:async(id)=>({list:[{vod_id:id}]}),
 feed:async(page,session)=>({list:[],page,hasMore:false}),
 play:async()=>({parse:0,url:"https://example.invalid/sample.mp4"})
}`

func catPawRuntimeProbe(ctx context.Context) (map[string]any,error) {
 methods:=[]struct { name string; args []any; key string }{
  {"meta",nil,"id"},{"home",nil,"class"},{"category",[]any{"sample",1},"list"},
  {"detail",[]any{"sample"},"list"},{"search",[]any{"測試"},"list"},
  {"suggestions",[]any{"測試"},"items"},{"rankingBoards",nil,"items"},
  {"rankings",[]any{"sample",1},"list"},{"recommendations",[]any{"sample",1},"list"},
  {"seriesSeasons",[]any{"sample"},"list"},{"feed",[]any{1,""},"list"},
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

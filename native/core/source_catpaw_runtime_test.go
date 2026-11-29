package core

import (
 "context"
 "encoding/json"
 "testing"
)

func TestReviewedCatPawObjectAndPromiseContract(t *testing.T){
 script:=`module.exports={
 init:async function(){return true;},
 home:async function(){return {class:[]}},
 category:async function(tid,pg){return {list:[],page:pg}},
 detail:function(id){return {list:[{vod_id:id}]}},
 search:function(keyword){return JSON.stringify({list:[],keyword})},
 play:async function(){return {parse:0,url:"https://example.test/fixture.mp4"}}
 }`
 for _,tc:=range []struct{method string;args []any}{
 {"home",nil},{"category",[]any{"fixture",2}},{"detail",[]any{"7711774188112972825"}},
 {"search",[]any{"fixture"}},{"play",[]any{"fixture","1",[]string{}}},
 }{
 // nil slices marshal to null, use an empty array for calls without arguments.
 if tc.args==nil{tc.args=[]any{}}
 raw,err:=callReviewedCatPaw(context.Background(),script,tc.method,tc.args,nil)
 if err!=nil||!json.Valid([]byte(raw)){t.Fatalf("%s: %q %v",tc.method,raw,err)}
 }
}

func TestReviewedCatPawNoHostIOAndPendingRejected(t *testing.T){
 for _,script:=range []string{
 `module.exports={home:()=>fetch("https://example.test")}`,
 `module.exports={home:()=>new Promise(()=>{})}`,
 `module.exports={init:()=>false,home:()=>({})}`,
 `module.exports={home:()=>require("fs")}`,
 }{
 if _,err:=callReviewedCatPaw(context.Background(),script,"home",[]any{},nil);err==nil{t.Fatal("unsupported execution accepted")}
 }
}

func TestHongguoCatPawCatalogRetainsNativeData(t *testing.T){
 rows:=[]Drama{{ID:"hongguo:1",Title:"甲",Cover:"https://example.test/cover.jpg"},
 {ID:"hongguo:1",Title:"甲"},{ID:"hongguo:2",Title:"乙"}}
 got,err:=hongguoCatPawCatalog(context.Background(),rows,hongguoCatPawCatalogV1)
 if err!=nil||len(got)!=2||got[0].Cover!=rows[0].Cover||got[1].ID!=rows[2].ID{t.Fatalf("catalog mismatch: %v",err)}
 if _,err:=hongguoCatPawCatalog(context.Background(),rows,`module.exports={category:()=>({list:[]})}`);err==nil{t.Fatal("dropped catalogue accepted")}
}

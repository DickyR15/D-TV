package core

import (
 "context"
 "encoding/json"
 "strings"
 "testing"
)

func TestManifestRankingPublicSnapshot(t *testing.T){
 board,_:=findRankingBoard("hongguo-hot")
 const id="7681903520873729048"
 const script=`module.exports.rankingPage=(board,page)=>{
 const response=host.fetchText({url:"https://hongguoduanju.com/rank/hot-drama",referer:"https://hongguoduanju.com/",noCache:false});
 const data=JSON.parse(host.preserveIntegers(response.body));
 return {items:[{rank:1,drama:{id:host.dramaId(data.id),source:host.source,sourceId:data.id,title:"Fixture"}}],totalPages:1,hasMore:false};
 };`
 result,err:=manifestRankingFromPublicBody(context.Background(),script,board,1,`{"id":7681903520873729048}`)
 if err!=nil||len(result.Items)!=1||result.Items[0].Drama.SourceID!=id{t.Fatalf("ranking snapshot mismatch: %+v %v",result,err)}
 native:=rankingPage{Items:[]rankingItem{{Rank:1,Drama:Drama{ID:providerDramaID(sourceHongguo,id),SourceID:id,Title:"Fixture",EpisodesVerified:true},Metric:"native"}},TotalPages:1}
 got,err:=manifestRankingReconcile(native,result)
 if err!=nil||!got.Items[0].Drama.EpisodesVerified||got.Items[0].Metric!="native"{t.Fatal("native metadata not preserved",err)}
 result.Items[0].Rank=2
 if _,err:=manifestRankingReconcile(native,result);err==nil{t.Fatal("changed rank accepted")}
 for _,bad:=range []string{
  `module.exports.rankingPage=()=>host.fetchText({url:"https://other.example/"})`,
  `module.exports.rankingPage=()=>host.fetchText({url:"https://hongguoduanju.com/rank/hot-drama",headers:{Authorization:"test"}})`,
  `module.exports.rankingPage=()=>({items:[]})`,
 }{if _,err:=manifestRankingFromPublicBody(context.Background(),bad,board,1,"{}");err==nil{t.Fatal("unapproved snapshot access accepted")}}
 if manifestRankingScript(context.Background(),script).Value(manifestRankingScriptKey{})!=nil{t.Fatal("unverified script accepted")}
}

func TestManifestRankingJSONPreservesExactIDs(t *testing.T){
 var value map[string]any
 raw:=manifestRankingJSON(`{"id":7681903520873729048,"n":3,"s":"7681903520873729048"}`)
 if json.Unmarshal([]byte(raw),&value)!=nil||value["id"]!="7681903520873729048"||value["n"]!=float64(3)||value["s"]!="7681903520873729048"{t.Fatal(raw)}
 tree,err:=manifestRankingHTML("<p>test</p>")
 if err!=nil{t.Fatal(err)}
 out,_:=json.Marshal(tree);if !strings.Contains(string(out),"test"){t.Fatal("HTML text lost")}
}

func TestManifestRankingHTMLUpstreamTextShape(t *testing.T){
 r,e:=newManifestV1Runtime(context.Background());if e!=nil{t.Fatal(e)};defer r.close()
 v,e:=r.vm.RunString(`(function(){
  const root=host.parseHtml('<!doctype html><!-- ignored --><h2 class="title">公開 <span>排行榜</span></h2>');
  const nodes=[root],texts=[];
  while(nodes.length){
   const node=nodes.shift();
   if(node.tag===undefined&&typeof node.text==="string") texts.push(node.text);
   for(const child of node.children||[])nodes.push(child);
  }
  const html=root.children[0],heading=html.children[1].children[0];
  return root.tag===undefined && root.attrs===undefined &&
   html.tag==="html" && heading.tag==="h2" && heading.attrs.class==="title" &&
   heading.children[0].tag===undefined && heading.children[0].children===undefined &&
   heading.children[1].attrs===undefined && texts.join("").trim()==="公開 排行榜";
 })()`)
 if e!=nil||!v.ToBoolean(){t.Fatal("upstream HTML text contract mismatch",e)}
}

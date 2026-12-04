package core

import (
 "context"
 "errors"
 "testing"
)

func TestManifestV1PublicReadShared(t *testing.T){
 board,_:=findRankingBoard("hongguo-hot")
 calls:=0
 read:=&manifestV1PublicRead{address:manifestRankingAddress(board,1),fetch:func(ctx context.Context)(string,error){
  calls++
  return `{"id":"7681903520873729048"}`,nil
 }}
 const script=`module.exports.rankingPage=(board,page)=>{
 const r=host.fetchText({url:"https://hongguoduanju.com/rank/hot-drama"});
 const id=JSON.parse(r.body).id;
 return {items:[{rank:1,drama:{id:host.dramaId(id),source:host.source,sourceId:id,title:"Fixture"}}],hasMore:false,totalPages:1};
 };`
 result,err:=manifestRankingWithReader(context.Background(),script,board,1,read)
 if err!=nil||len(result.Items)!=1||calls!=1{t.Fatal("module did not drive public read",err,calls)}
 if _,err:=read.get(context.Background());err!=nil||calls!=1{t.Fatal("native fallback repeated public request",err,calls)}
}
func TestManifestV1PublicReadRejectsExtraRequests(t *testing.T){
 board,_:=findRankingBoard("hongguo-hot")
 for _,script:=range []string{
  `module.exports.rankingPage=()=>host.fetchText({url:"https://other.example/"})`,
  `module.exports.rankingPage=()=>host.fetchText({url:"https://hongguoduanju.com/rank/hot-drama",method:"POST"})`,
  `module.exports.rankingPage=()=>host.fetchText({url:"https://hongguoduanju.com/rank/hot-drama",headers:{Cookie:"test"}})`,
 }{
  calls:=0
  read:=&manifestV1PublicRead{address:manifestRankingAddress(board,1),fetch:func(context.Context)(string,error){calls++;return "{}",nil}}
  if _,err:=manifestRankingWithReader(context.Background(),script,board,1,read);err==nil||calls!=0{t.Fatal("unapproved request reached network",err,calls)}
 }
 denied:=errors.New("provider denied")
 calls:=0
 read:=&manifestV1PublicRead{address:manifestRankingAddress(board,1),fetch:func(context.Context)(string,error){calls++;return "",denied}}
 const attempt=`module.exports.rankingPage=()=>{try{host.fetchText({url:"https://hongguoduanju.com/rank/hot-drama"})}catch(e){};return {items:[]}}`
 if _,err:=manifestRankingWithReader(context.Background(),attempt,board,1,read);err==nil{t.Fatal("provider failure accepted")}
 if _,err:=read.get(context.Background());!errors.Is(err,denied)||calls!=1{t.Fatal("provider failure not retained",err,calls)}
}

func TestManifestAsyncRankingPreservesExactReadBoundary(t *testing.T){
 board,_:=findRankingBoard("hongguo-hot")
 calls:=0
 read:=&manifestV1PublicRead{address:manifestRankingAddress(board,1),fetch:func(context.Context)(string,error){calls++;return `{"id":"1234567890123456789"}`,nil}}
 const script=`module.exports.rankingPage=async function(board,page){
 const r=await Promise.resolve(host.fetchText({url:"https://hongguoduanju.com/rank/hot-drama"}));
 const id=JSON.parse(r.body).id;
 return {items:[{rank:1,drama:{id:host.dramaId(id),source:host.source,sourceId:id,title:"Fixture"}}],hasMore:false,totalPages:1};
 }`
 result,err:=manifestRankingWithReader(context.Background(),script,board,1,read)
 if err!=nil||len(result.Items)!=1||calls!=1{t.Fatalf("async ranking contract failed: %v %d",err,calls)}
 read=&manifestV1PublicRead{address:manifestRankingAddress(board,1),fetch:func(context.Context)(string,error){calls++;return "{}",nil}}
 const bad=`module.exports.rankingPage=async()=>await Promise.resolve(host.fetchText({url:"https://other.example.invalid/"}))`
 if _,err:=manifestRankingWithReader(context.Background(),bad,board,1,read);err==nil||calls!=1{t.Fatal("async metadata expanded exact read grant")}
}

func TestManifestV1PublicReadDiscardsPartialResponse(t *testing.T){
 denied:=errors.New("transport failed")
 for _,cancelDuringRead:=range []bool{false,true}{
  ctx,cancel:=context.WithCancel(context.Background())
  calls:=0
  read:=&manifestV1PublicRead{fetch:func(context.Context)(string,error){
   calls++
   if cancelDuringRead{cancel()}
   return "partial response",denied
  }}
  want:=denied
  if cancelDuringRead{want=context.Canceled}
  body,err:=read.get(ctx)
  cancel()
  if body!=""||read.body!=""||!errors.Is(err,want){t.Fatalf("partial response retained or wrong error: %v",err)}
  body,err=read.get(context.Background())
  if body!=""||!errors.Is(err,want)||calls!=1{t.Fatalf("failed snapshot reused or refetched: %v calls=%d",err,calls)}
 }
}

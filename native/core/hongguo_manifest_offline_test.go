package core

import (
 "context"
 "testing"
)

func TestManifestOfflineCategories(t *testing.T) {
 script:=`const b=host.hexDecode("abcd"); if(!(b instanceof Uint8Array)||b[0]!==171)throw Error("bytes");
 module.exports.categories=function(force){
 if(force!==false||typeof host.fetch!=="undefined")throw Error("offline required");
 return {incomplete:true,items:["short_play","comic_series","ai_series","listen","novel"].map(id=>({id,name:id}))};
 };`
 result,err:=offlineManifestCategories(context.Background(),script)
 if err!=nil||len(result.Items)!=5||result.Items[3].Name!="聽書"{t.Fatalf("offline result: %+v %v",result,err)}
 if _,err:=verifiedHongguoManifestCategories(context.Background(),script);err==nil{t.Fatal("arbitrary fixture accepted by production verifier")}
 for _,bad:=range []string{
  `module.exports.categories=async()=>({items:[],incomplete:true})`,
  `module.exports.categories=()=>({items:[],incomplete:false})`,
  `module.exports.categories=()=>{host.fetch("https://example.test")}`,
 }{
  if _,err:=offlineManifestCategories(context.Background(),bad);err==nil{t.Fatal("unsupported result accepted")}
 }
}

func TestManifestOfflineInventoryDoesNotGrantCapabilities(t *testing.T){
 r,e:=newManifestV1Runtime(context.Background());if e!=nil{t.Fatal(e)};defer r.close()
 if e=r.load(`module.exports.categories=()=>[];module.exports.resolveMedia=()=>{throw Error("must not execute")}`);e!=nil{t.Fatal(e)}
 result,e:=manifestOfflineInventory(r);if e!=nil{t.Fatal(e)}
 contains:=func(values []string,name string)bool{for _,v:=range values{if v==name{return true}};return false}
 if !contains(result.ExportsPresent,"resolveMedia")||!contains(result.ExportsMissing,"search")||!contains(result.HostAvailable,"utf8Encode")||!contains(result.HostUnavailable,"fetch")||!contains(result.HostUnavailable,"finishMedia"){t.Fatalf("unexpected inventory: %+v",result)}
}

func TestManifestOfflineCategoryAgreement(t *testing.T){
 const base=`module.exports.categories=()=>({incomplete:true,items:["short_play","comic_series","ai_series","listen","novel"].map(id=>({id,name:id}))});`
 for _,script:=range []string{base,base+`module.exports.validCategory=id=>["short_play","comic_series","ai_series","listen","novel"].includes(id);`}{
  if _,err:=offlineManifestCategories(context.Background(),script);err!=nil{t.Fatal(err)}
 }
 for _,script:=range []string{
  base+`module.exports.validCategory=id=>id!=="novel";`,
  base+`module.exports.validCategory=()=>"true";`,
  base+`module.exports.validCategory=()=>Promise.resolve(true);`,
  base+`module.exports.validCategory=()=>host.fetch("https://example.test");`,
 }{
  if _,err:=offlineManifestCategories(context.Background(),script);err==nil{t.Fatal("invalid category agreement accepted")}
 }
}

func TestManifestAnonymousUpdateExportContract(t *testing.T){
 const base=`module.exports={
 categories:()=>({incomplete:true,items:["short_play","comic_series","ai_series","listen","novel"].map(id=>({id,name:id}))}),
 catalogPage:()=>({}),search:()=>({}),detail:()=>({}),rankingPage:()=>({}),
 resolveMedia:()=>({}),play:async()=>({parse:0,url:"",header:{}})
 };`
 if _,e:=offlineManifestCategoriesWithExports(context.Background(),base,true);e!=nil{t.Fatal("anonymous dual interface rejected",e)}
 for _,extra:=range []string{
  `module.exports.accountRequest=()=>{};`,
  `module.exports.accountParse=()=>{};`,
  `module.exports.login=()=>{};`,
  `module.exports.qrLogin=()=>{};`,
  `module.exports.qrcodeLogin=()=>{};`,
  `module.exports.syncAccount=()=>{};`,
  `module.exports.meta={features:["search","account"]};`,
 }{
  if _,e:=offlineManifestCategoriesWithExports(context.Background(),base+extra,true);e==nil{t.Fatal("account-enabled module accepted")}
 }
}

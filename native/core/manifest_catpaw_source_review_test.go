package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func TestCatPawOfflineSourceReview(t *testing.T) {
	const script = `module.exports={
	  init:async()=>true,
	  home:async function(filter){
	    if(filter!==false||typeof fetch!=="undefined")throw Error("offline only");
	    return {class:[{type_id:"real-drama",type_name:"真人剧"},{type_id:"comic-drama",type_name:"漫剧"},{type_id:"ai-drama",type_name:"AI剧"}]};
	  },
	  accountRequest:()=>{throw Error("must not be called")},
	  accountParse:()=>{throw Error("must not be called")}
	};`
	ctx := context.Background()
	rows, err := inspectCatPawOfflineCategories(ctx, script)
	if err != nil || len(rows) != 3 || rows[0].ID != "short_play" || rows[1].ID != "comic_series" || rows[2].ID != "ai_series" {
		t.Fatalf("CatPaw category projection failed: %v", err)
	}
	for _, name := range []string{"accountRequest","accountParse","login","qrLogin","syncAccount"} {
		if _, err := callReviewedCatPaw(ctx, script, name, nil, nil); err == nil {
			t.Fatal("account method callable")
		}
	}
	if _, err := reviewOriginalHongguoCatPaw(ctx, script); err == nil {
		t.Fatal("unreviewed source accepted")
	}
	for _, bad := range []string{
		`module.exports.home=()=>({class:[]})`,
		`module.exports.home=()=>({class:[{type_id:"real-drama",type_name:"x"},{type_id:"real-drama",type_name:"x"},{type_id:"ai-drama",type_name:"x"}]})`,
		`module.exports.home=()=>fetch("https://example.invalid/")`,
	} {
		if _, err := inspectCatPawOfflineCategories(ctx,bad); err == nil {
			t.Fatal("invalid offline source accepted")
		}
	}
}

// Explicit local test only. The owner supplies the original file, which is
// never checked into this repository or emitted in logs.
func TestOriginalHongguoCatPawOfflineSource(t *testing.T) {
	path := os.Getenv("DTV_HONGGUO_CATPAW_REVIEW_FILE")
	if path == "" {
		t.Skip("owner source file not configured")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("cannot read owner source file")
	}
	rows, err := reviewOriginalHongguoCatPaw(context.Background(), string(body))
	if err != nil || len(rows) != 3 {
		t.Fatal("original CatPaw offline review failed", err)
	}
	inventory, err := reviewOriginalHongguoCatPawExports(context.Background(), string(body))
	if err != nil {
		t.Fatal("original CatPaw export inventory failed", err)
	}
	for _, method := range []string{"meta","init","home","category","detail","search","suggestions","rankingBoards","rankings","recommendations","seriesSeasons","feed","danmaku","play","accountRequest","accountParse"} {
		if !inventory[method] {
			t.Errorf("expected original source export missing: %s", method)
		}
	}
	t.Log("original source digest, offline categories and export inventory verified; playback not verified")
}

func TestCatPawOfflineExportInventory(t *testing.T) {
 const script = `var spider={
  meta:{id:"fixture"},
  init:()=>{throw Error("must not invoke")},
  home:()=>{throw Error("must not invoke")},
  category:()=>{},
  detail:()=>{},
  play:()=>{throw Error("must not invoke")},
  accountRequest:()=>{throw Error("must not invoke")},
  get accountParse(){throw Error("must not read getter")}
 };
 module.exports=spider;
 spider.search=async()=>{};
 spider.danmaku=()=>{};
 spider.seriesSeasons=async()=>{};`
 ctx:=context.Background()
 inventory,err:=inspectCatPawOfflineExports(ctx,script)
 if err!=nil{t.Fatal(err)}
 for _,name:=range []string{"meta","init","home","category","detail","play","accountRequest","search","danmaku","seriesSeasons"}{
  if !inventory[name]{t.Errorf("missing export %s",name)}
 }
 for _,name:=range []string{"accountParse","player","homeVod","rankings","recommendations","feed"}{
  if inventory[name]{t.Errorf("unexpected export %s",name)}
 }
 if _,err:=reviewOriginalHongguoCatPawExports(ctx,script);err==nil{t.Fatal("unpinned source accepted")}
 if _,err:=callReviewedCatPawWithMetadata(ctx,script,"__reviewExports",nil,nil,&manifestHTTPHost{});err==nil{t.Fatal("network host supplied to inventory")}
 if _,err:=callReviewedCatPaw(ctx,script,"accountRequest",nil,nil);err==nil{t.Fatal("discovered account export became callable")}
}

func TestOriginalHongguoCatPawPublicDetail(t *testing.T) {
	path := os.Getenv("DTV_HONGGUO_CATPAW_REVIEW_FILE")
	if path == "" {
		t.Skip("owner source file not configured")
	}
	body, err := os.ReadFile(path)
	if err != nil || hongguoModuleDigest(string(body)) != hongguoCatPawReviewDigest {
		t.Fatal("original source unavailable or digest mismatch")
	}
	// Test-only synthetic public display metadata. This fetch implementation
	// has no transport and denies every address except the exact fixture page.
	// No App API, account, device or media response is supplied.
	const fixture = `
 Object.defineProperty(globalThis,"fetch",{configurable:false,writable:false,value:async function(address,options){
  if(address!=="https://hongguoduanju.com/detail?series_id=7681903520873729048")throw Error("offline metadata fixture only");
  if(options && options.method && options.method!=="GET")throw Error("read only");
  const body='window._ROUTER_DATA = {"loaderData":{"detail":{"seriesDetail":{"series_title":"Fixture","series_intro":"Synthetic description"}}}};';
  return Object.freeze({status:200,ok:true,text:async()=>body});
 }});
 `
	raw, err := callReviewedCatPaw(context.Background(), fixture+"\n"+string(body), "detail", []any{"7681903520873729048"}, nil)
	if errors.Is(err, errSourceModulePromiseRejected) {
		// The source may require an App API response before its public
		// metadata parser runs. Record this as blocked, not compatibility.
		t.Skip("original detail rejected in offline sandbox; App API and public detail compatibility remain unverified")
	}
	if err != nil {
		t.Fatal("original public detail fixture invocation failed", err)
	}
	native := Drama{ID: "hongguo:7681903520873729048", Source: sourceHongguo, SourceID: "7681903520873729048", Title: "Fixture"}
	rows, err := reconcileCatPawReviewSearch(json.RawMessage(raw), []Drama{native})
	if err != nil || len(rows) != 1 || rows[0].Desc != "Synthetic description" {
		t.Fatal("original public detail display metadata mismatch", err)
	}
	t.Log("original public detail parsed synthetic display metadata; no online or playback access verified")
}

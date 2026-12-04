package core

import (
	"context"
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
	t.Log("original source digest and offline three-category contract verified")
}

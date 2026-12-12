package core

import (
	"context"
	"os"
	"testing"
)

func TestCatPawPublicSnapshotContract(t *testing.T) {
	const script = `async function category(tid,pg){
		const resp=await fetch("https://hongguoduanju.com/category/"+tid+(pg>1?"?page="+pg:""),{headers:{"User-Agent":"fixture"}});
		const body=await resp.text();
		const data=JSON.parse(body.slice(body.indexOf("{"),-1));
		return {list:data.loaderData.category.recommendList.map(r=>({vod_id:r.video_data.series_id_str,vod_name:r.video_data.series_title,vod_content:r.video_data.series_intro}))};
	}
	module.exports={category:()=>{throw Error("App route must not run")}};`
	row := catPawSnapshotFixture()
	result, err := reviewCatPawPublicSnapshot(context.Background(), script, "real-drama", 2, []Drama{row})
	if err != nil || len(result) != 1 || result[0].SourceID != row.SourceID {
		t.Fatal("public snapshot reconciliation failed", err)
	}
	for _, bad := range []string{
		`async function category(){await fetch("https://example.invalid/");return {list:[]}}`,
		`async function category(){await fetch("https://hongguoduanju.com/category/real-drama",{method:"POST"});return {list:[]}}`,
		`async function category(){return {list:[{vod_id:"123",vod_name:"測試短劇"}]}}`,
	} {
		if _, err := reviewCatPawPublicSnapshot(context.Background(), bad, "real-drama", 1, []Drama{row}); err == nil {
			t.Fatal("unauthorized or mismatched snapshot accepted")
		}
	}
}

func catPawSnapshotFixture() Drama {
	const id = "7681903520873729048"
	return Drama{ID: providerDramaID(sourceHongguo,id), Source:sourceHongguo, SourceID:id, Title:"測試短劇", Desc:"公開簡介"}
}

func TestOriginalHongguoCatPawPublicSnapshot(t *testing.T) {
	path := os.Getenv("DTV_HONGGUO_CATPAW_REVIEW_FILE")
	if path == "" {
		t.Skip("owner source file not configured")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("cannot read owner source file")
	}
	if _, err := reviewOriginalHongguoCatPaw(context.Background(), string(body)); err != nil {
		t.Fatal("owner source digest or offline contract failed", err)
	}
	row := catPawSnapshotFixture()
	for _, route := range []string{"real-drama","comic-drama","ai-drama"} {
		result, err := reviewCatPawPublicSnapshot(context.Background(), string(body), route, 1, []Drama{row})
		if err != nil || len(result)!=1 || result[0].SourceID!=row.SourceID || result[0].Desc!=row.Desc {
			t.Fatal("original public metadata snapshot contract failed", err)
		}
	}
	t.Log("original public Web parser verified against three metadata snapshots; no network or playback")
}

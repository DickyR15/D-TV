package core

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCatPawReviewMetadataContract(t *testing.T) {
	const id = "7681903520873729048"
	const vid = "7681903520873729049"
	native := Drama{ID: providerDramaID(sourceHongguo,id), Source:sourceHongguo, SourceID:id, Title:"測試短劇"}
	chapters := []Chapter{{ID:providerChapterID(sourceHongguo,id,vid), Source:sourceHongguo, VIP:true, VideoURL:"https://example.invalid/native"}}
	const script = `const row={vod_id:"7681903520873729048",vod_name:"測試短劇",vod_content:"測試簡介",vod_pic:"https://other.invalid/cover",vod_episodes:99,vod_play_url:"ignored",vip:false};
	module.exports={
	search:async function(word,quick,page){if(word!=="測試"||quick!==false||page!==1)throw Error("arguments");return {page:1,pagecount:1,list:[row]};},
	detail:async function(id){if(id!==row.vod_id)throw Error("identity");return {list:[row]};},
	accountRequest:()=>{throw Error("forbidden")}
	};`
	ctx := context.Background()
	raw, err := callReviewedCatPaw(ctx,script,"search",[]any{"測試",false,1},nil)
	if err != nil { t.Fatal(err) }
	rows, err := reconcileCatPawReviewSearch(json.RawMessage(raw),[]Drama{native})
	if err != nil || len(rows)!=1 || rows[0].SourceID!=id || rows[0].Desc!="測試簡介" {t.Fatal("search reconciliation failed",err)}
	raw, err = callReviewedCatPaw(ctx,script,"detail",[]any{id},nil)
	if err != nil { t.Fatal(err) }
	detail, err := reconcileCatPawReviewDetail(json.RawMessage(raw),native,chapters)
	if err != nil || len(detail.Chapters)!=1 || !detail.Chapters[0].VIP || detail.Chapters[0].VideoURL!=chapters[0].VideoURL {t.Fatal("native episode metadata lost",err)}
	for _, bad := range []string{
		`{"list":[{"vod_id":7681903520873729048,"vod_name":"測試短劇"}]}`,
		`{"list":[{"vod_id":"7681903520873729049","vod_name":"測試短劇"}]}`,
		`{"list":[{"vod_id":"7681903520873729048","vod_name":"不同短劇"}]}`,
		`{"list":[{"vod_id":"7681903520873729048","vod_name":"測試短劇"},{"vod_id":"7681903520873729048","vod_name":"測試短劇"}]}`,
		`{"list":[]}`,
	} {
		if _,err:=reconcileCatPawReviewSearch(json.RawMessage(bad),[]Drama{native});err==nil{t.Fatal("incorrect source identity accepted")}
	}
}

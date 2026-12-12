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

func TestCatPawReviewMetadataReorderedSnapshot(t *testing.T) {
	const first = "7681903520873729048"
	const second = "7681903520873729049"
	native := []Drama{
		{ID: providerDramaID(sourceHongguo, first), Source: sourceHongguo, SourceID: first, Title: "甲"},
		{ID: providerDramaID(sourceHongguo, second), Source: sourceHongguo, SourceID: second, Title: "乙", Desc: "原生簡介"},
	}
	raw := json.RawMessage(`{"list":[{"vod_id":"7681903520873729049","vod_name":"乙","vod_content":"不可覆寫"},{"vod_id":"7681903520873729048","vod_name":"甲","vod_content":"補充簡介"}]}`)
	got, err := reconcileCatPawReviewSearch(raw, native)
	if err != nil || len(got) != 2 || got[0].ID != native[0].ID || got[0].Desc != "補充簡介" || got[1].Desc != "原生簡介" || native[0].Desc != "" {
		t.Fatal("native metadata and order must remain intact", err)
	}
	if _, err := reconcileCatPawReviewSearch(raw, []Drama{native[0], native[0]}); err == nil {
		t.Fatal("duplicate native identity accepted")
	}
	empty, err := reconcileCatPawReviewSearch(json.RawMessage(`{"list":[]}`), nil)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatal("valid empty result rejected", err)
	}
}

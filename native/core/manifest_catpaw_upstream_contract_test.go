package core

import (
	"context"
	"encoding/json"
	"testing"
)

// Shape reference: THLRedGuo lib/core/js/catpaw_js_runtime.dart,
// 94a06617e431f034e5d567f89d25ae0292c016bf, getMeta/home/detail.
// The fixture verifies only interoperable display data, not a provider
// transport, device session, or media authorization.
func TestCatPawUpstreamMetadataShapes(t *testing.T) {
	const row = `{"vod_id":"7681903520873729048","vod_name":"測試短劇","vod_content":"公開簡介","vod_play_url":"ignored"}`
	native := catPawSnapshotFixture()
	native.Desc = ""
	chapters := []Chapter{{ID: providerChapterID(sourceHongguo, native.SourceID, "7681903520873729049"), Source: sourceHongguo, VIP: true, VideoURL: "https://example.invalid/native"}}
	for _, raw := range []string{row, `{"vod":` + row + `}`, `{"list":[` + row + `]}`} {
		detail, err := reconcileCatPawReviewDetail(json.RawMessage(raw), native, chapters)
		if err != nil || detail.Drama.Desc != "公開簡介" || len(detail.Chapters) != 1 || !detail.Chapters[0].VIP || detail.Chapters[0].VideoURL != chapters[0].VideoURL {
			t.Fatal("CatPaw detail compatibility failed", err)
		}
	}
	for _, raw := range []string{`{"vod":` + row + `,"list":[` + row + `]}`, `{"list":[` + row + `,` + row + `]}`, `{"vod":null}`, `{"list":[]}`} {
		if _, err := reconcileCatPawReviewDetail(json.RawMessage(raw), native, chapters); err == nil {
			t.Fatal("ambiguous or invalid detail accepted")
		}
	}
	const classes = `[{type_id:"real-drama",type_name:"真人劇"},{type_id:"comic-drama",type_name:"漫劇"},{type_id:"ai-drama",type_name:"AI 劇"}]`
	for _, key := range []string{"class", "classes"} {
		script := `module.exports.home=async()=>({` + key + ":" + classes + `});`
		got, err := inspectCatPawOfflineCategories(context.Background(), script)
		if err != nil || len(got) != 3 {
			t.Fatal("CatPaw home shape incompatible", err)
		}
	}
}

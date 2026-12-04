package core

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/dop251/goja"
)

// Offline review of the original source's public Web category parser.
// The host supplies a projection of an independently obtained native
// public catalogue, never upstream credentials, account data, or media.
// There is no network connection in this VM, including during initialization.
func reviewCatPawPublicSnapshot(parent context.Context, script, route string, page int, native []Drama) (result []Drama, err error) {
	if len(script) == 0 || len(script) > catPawScriptLimit || page < 1 || page > 1000 || len(native) > 500 {
		return nil, errors.New("紅果公開分類參數無效")
	}
	switch route {
	case "real-drama", "comic-drama", "ai-drama":
	default:
		return nil, errors.New("紅果公開分類未支援")
	}
	address := "https://hongguoduanju.com/category/" + route
	if page > 1 {
		address += "?page=" + strconv.Itoa(page)
	}
	rows := make([]map[string]any, 0, len(native))
	for _, item := range native {
		if !manifestV1DramaValid(item) || len(item.Desc) > 8192 {
			return nil, errors.New("紅果公開分類識別無效")
		}
		rows = append(rows, map[string]any{"video_data": map[string]any{
			"series_id_str": item.SourceID, "series_title": item.DisplayTitle(), "series_intro": item.Desc,
		}})
	}
	encoded, err := json.Marshal(map[string]any{"loaderData": map[string]any{"category": map[string]any{"recommendList": rows}}})
	if err != nil || len(encoded) > catPawResultLimit {
		return nil, errors.New("紅果公開分類快照過大")
	}
	ctx, cancel := context.WithTimeout(parent, catPawExecutionLimit)
	defer cancel()
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); vm.Interrupt(ctx.Err()) })
	defer func() {
		if !stop() {
			<-done
		}
		if ctx.Err() != nil {
			result, err = nil, ctx.Err()
		}
	}()
	for name, value := range map[string]string{
		"snapshotURL": address, "snapshotBody": "window._ROUTER_DATA = " + string(encoded) + ";",
		"snapshotRoute": route, "snapshotPage": strconv.Itoa(page),
	} {
		if e := vm.Set(name, value); e != nil {
			return nil, errors.New("紅果公開分類沙箱初始化失敗")
		}
	}
	if _, e := vm.RunString(`var module={exports:{}};var exports=module.exports;
	(function(){
		const address=snapshotURL, body=snapshotBody;
		delete globalThis.snapshotURL;delete globalThis.snapshotBody;
		Object.defineProperty(globalThis,"fetch",{value:async function(url, options){
			if(url!==address)throw Error("snapshot URL denied");
			if(options && Object.keys(options).some(k=>k!=="headers" && k!=="method"))throw Error("snapshot options denied");
			if(options && options.method && options.method!=="GET")throw Error("snapshot read only");
			return Object.freeze({status:200,ok:true,text:async()=>body});
		}});
	})();`); e != nil {
		return nil, errors.New("紅果公開分類快照介面初始化失敗")
	}
	if _, e := vm.RunString(script); e != nil {
		return nil, errors.New("紅果原始 JS 初始化失敗")
	}
	// The original top-level category function is the public Web reader,
	// unlike the later App discovery override on spider.category.
	// Invoke only the public parser for this offline review.
	value, e := vm.RunString(`(async()=>JSON.stringify(await category(snapshotRoute,Number(snapshotPage),false,{})))()`)
	if e != nil {
		return nil, errors.New("紅果公開分類解析失敗")
	}
	raw, e := sourceModuleJSONResult(value, catPawResultLimit)
	if e != nil {
		return nil, e
	}
	return reconcileCatPawReviewSearch(json.RawMessage(raw), native)
}

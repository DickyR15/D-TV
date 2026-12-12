package core

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"

	"github.com/dop251/goja"
)

//go:embed source_modules/hanxiaoquan_metadata_v1.js
var hanxiaoquanMetadataModuleV1 string

type hanxiaoquanMetadata struct {
	Description string `json:"description"`
	Remark string `json:"remark"`
}

func hanxiaoquanModuleMetadata(parent context.Context, fields map[string]string, script string) (hanxiaoquanMetadata, error) {
	var result hanxiaoquanMetadata
	if len(script) == 0 || len(script) > hongguoModuleScriptLimit {
		return result, errors.New("韓小圈片源模組大小無效")
	}
	// Only the four metadata fields are passed across the module boundary.
	data := make(map[string]string, 4)
	for _, key := range []string{"剧情", "简介", "更新", "状态"} {
		data[key] = fields[key]
	}
	raw, err := json.Marshal(data)
	if err != nil || len(raw) > hongguoModuleResultLimit {
		return result, errors.New("韓小圈片源模組資料無效")
	}
	ctx, cancel := context.WithTimeout(parent, hongguoModuleExecutionLimit)
	defer cancel()
	if err := ctx.Err(); err != nil { return result, err }
	program, err := goja.Compile("hanxiaoquan_metadata_v1.js", script, true)
	if err != nil { return result, err }
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); vm.Interrupt(ctx.Err()) })
	defer func(){ if !stop() { <-done } }()
	if _, err := vm.RunProgram(program); err != nil { return result, err }
	transform, ok := goja.AssertFunction(vm.Get("transform"))
	if !ok { return result, errors.New("韓小圈片源模組缺少 transform") }
	value, err := transform(goja.Undefined(), vm.ToValue(string(raw)))
	if err != nil { return result, err }
	out, err := sourceModuleJSONResult(value, hongguoModuleResultLimit)
	if err != nil { return result, err }
	if err := json.Unmarshal([]byte(out), &result); err != nil { return result, err }
	// Preserve exact source values; no module-produced markup or new metadata.
	if (result.Description != data["剧情"] && result.Description != data["简介"]) ||
		(result.Remark != data["更新"] && result.Remark != data["状态"]) {
		return hanxiaoquanMetadata{}, errors.New("韓小圈片源模組回傳未核准資料")
	}
	if result.Description == "" && (data["剧情"] != "" || data["简介"] != "") ||
		result.Remark == "" && (data["更新"] != "" || data["状态"] != "") {
		return hanxiaoquanMetadata{}, errors.New("韓小圈片源模組遺失資料")
	}
	return result, ctx.Err()
}

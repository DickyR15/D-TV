package core

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"

	"github.com/dop251/goja"
)

//go:embed source_modules/ikanbot_metadata_v1.js
var ikanbotMetadataModuleV1 string

//go:embed source_modules/chaoliu_metadata_v1.js
var chaoliuMetadataModuleV1 string

// A reviewed metadata-only adapter may remove empty and duplicate fields
// while preserving their exact values and order. No playback input, cookies,
// network or access-control state is supplied.
func sourceMetadataText(parent context.Context, script string, fields []string, separator string) (string,error) {
	if len(script)==0 || len(script)>hongguoModuleScriptLimit || len(fields)>512 {
		return "",errors.New("片源中繼資料模組輸入無效")
	}
	raw,err:=json.Marshal(fields)
	if err!=nil || len(raw)>hongguoModuleResultLimit { return "",errors.New("片源中繼資料過大") }
	ctx,cancel:=context.WithTimeout(parent,hongguoModuleExecutionLimit)
	defer cancel()
	if err:=ctx.Err();err!=nil {return "",err}
	program,err:=goja.Compile("reviewed-metadata.js",script,true)
	if err!=nil {return "",err}
	vm:=goja.New()
	vm.SetMaxCallStackSize(256)
	done:=make(chan struct{})
	stop:=context.AfterFunc(ctx,func(){defer close(done);vm.Interrupt(ctx.Err())})
	defer func(){if !stop(){<-done}}()
	if _,err:=vm.RunProgram(program);err!=nil {return "",err}
	transform,ok:=goja.AssertFunction(vm.Get("transform"))
	if !ok {return "",errors.New("片源模組缺少 transform")}
	value,err:=transform(goja.Undefined(),vm.ToValue(string(raw)))
	if err!=nil{return "",err}
	out,err:=sourceModuleJSONResult(value,hongguoModuleResultLimit)
	if err!=nil{return "",err}
	var selected []string
	if err:=json.Unmarshal([]byte(out),&selected);err!=nil{return "",err}
	expected:=make([]string,0,len(fields))
	seen:=make(map[string]bool,len(fields))
	for _,field:=range fields {
		if field!="" && !seen[field] {expected=append(expected,field);seen[field]=true}
	}
	if len(selected)!=len(expected){return "",errors.New("片源模組遺失或新增資料")}
	for i,field:=range selected {
		if field!=expected[i]{return "",errors.New("片源模組回傳未核准資料")}
	}
	return strings.TrimSpace(strings.Join(selected,separator)),ctx.Err()
}

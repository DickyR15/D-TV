package core

import (
 "context"
 "encoding/json"
 "errors"
 "time"

 "github.com/dop251/goja"
)

const (
 catPawScriptLimit = 512 << 10
 catPawResultLimit = 256 << 10
 catPawExecutionLimit = 2 * time.Second
)

// A limited CatPaw-style invocation contract for reviewed bundled adapters.
// It supports object/Promise results and CommonJS exports, not arbitrary host
// capabilities or untrusted scripts. The native caller supplies inert JSON.
func callReviewedCatPaw(ctx context.Context, script, method string, args []any, data any) (result string, err error) {
 switch method {
 case "home", "category", "detail", "search", "play":
 default:
  return "",errors.New("不支援的片源模組函式")
 }
 if len(script)==0 || len(script)>catPawScriptLimit || len(args)>4 {
  return "",errors.New("片源模組輸入無效")
 }
 if args==nil { args=[]any{} }
 argsJSON,e:=json.Marshal(args)
 if e!=nil||len(argsJSON)>catPawResultLimit{return "",errors.New("片源參數無效")}
 dataJSON,e:=json.Marshal(data)
 if e!=nil||len(dataJSON)>catPawResultLimit{return "",errors.New("片源資料無效")}
 ctx,cancel:=context.WithTimeout(ctx,catPawExecutionLimit)
 defer cancel()
 if e:=ctx.Err();e!=nil{return "",e}
 program,e:=goja.Compile("reviewed-catpaw.js",script,true)
 if e!=nil{return "",errors.New("片源模組編譯失敗")}
 vm:=goja.New()
 vm.SetMaxCallStackSize(256)
 done:=make(chan struct{})
 stop:=context.AfterFunc(ctx,func(){defer close(done);vm.Interrupt(ctx.Err())})
 defer func(){
  if !stop(){<-done}
  if ctx.Err()!=nil {result,err="",ctx.Err()}
 }()
 // Install only inert data and the CommonJS export container. No require,
 // fetch, cookies, device credentials, filesystem or decryption bridge.
 if e:=vm.Set("dtvDataJSON",string(dataJSON));e!=nil{return "",e}
 if _,e:=vm.RunString("var module = {exports:{}}; var exports=module.exports;");e!=nil{return "",e}
 if _,e:=vm.RunProgram(program);e!=nil{return "",errors.New("片源模組初始化失敗")}
 wrapper,e:=vm.RunString(`(async function(method, raw) {
  const api = (typeof module.exports[method] === "function") ? module.exports :
    (typeof spider !== "undefined" ? spider : null);
  if (!api || typeof api[method] !== "function") throw Error("unsupported");
  if (typeof api.init === "function" && await api.init({}) === false) throw Error("init");
  const value = await api[method](...JSON.parse(raw));
  return typeof value === "string" ? value : JSON.stringify(value);
 })`)
 if e!=nil{return "",errors.New("片源模組介面初始化失敗")}
 call,ok:=goja.AssertFunction(wrapper)
 if !ok{return "",errors.New("片源模組介面無效")}
 value,e:=call(goja.Undefined(),vm.ToValue(method),vm.ToValue(string(argsJSON)))
 if e!=nil{return "",errors.New("片源模組執行失敗")}
 result,err=sourceModuleJSONResult(value,catPawResultLimit)
 if err==nil&&!json.Valid([]byte(result)){return "",errors.New("片源模組回傳非 JSON 資料")}
 return
}

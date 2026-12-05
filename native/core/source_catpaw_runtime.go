package core

import (
 "context"
 "encoding/json"
 "errors"
 "time"

 "duanjuapp/native/internal/catpawjson"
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
func callReviewedCatPaw(ctx context.Context, script, method string, args []any, data any) (string, error) {
 return callReviewedCatPawWithMetadata(ctx,script,method,args,data,nil)
}

// Optional read-only capability for reviewed metadata adapters. Playback
// methods never receive this host; the caller must independently grant
// each exact metadata URL. No external script is routed here.
func callReviewedCatPawWithMetadata(ctx context.Context, script, method string, args []any, data any, metadata *manifestHTTPHost) (string, error) {
 return callReviewedCatPawWithCapabilities(ctx,script,method,args,data,metadata,nil)
}

// Native opt-in for offline display-data plugins. A state object is
// selected by the native caller in its private directory, never by JS.
// No existing provider, network invocation or playback path opts in.
func callReviewedCatPawWithLocalState(ctx context.Context, script, method string, args []any, data any, state *localPluginState) (string,error) {
 if state==nil{return "",errors.New("本機插件狀態未設定")}
 return callReviewedCatPawWithCapabilities(ctx,script,method,args,data,nil,state)
}

func callReviewedCatPawWithCapabilities(ctx context.Context, script, method string, args []any, data any, metadata *manifestHTTPHost, state *localPluginState) (result string, err error) {
 if state!=nil {
  if metadata!=nil{return "",errors.New("本機狀態測試不支援網路介面")}
  switch method {
  case "home","homeVod","category","detail","search":
  default:return "",errors.New("本機狀態測試僅支援離線資料操作")
  }
 }
 if metadata!=nil && (method=="play" || method=="player") {
  return "",errors.New("播放模組不支援中繼資料網路介面")
 }
 switch method {
 case "home", "homeVod", "category", "detail", "search", "play", "player":
 case "meta", "suggestions", "rankingBoards", "rankings", "recommendations", "seriesSeasons", "feed", "__reviewExports":
  // Additional data-shape compatibility is offline only. No new
  // network grants or device/account/media capabilities are introduced.
  if metadata!=nil{return "",errors.New("此片源函式僅支援離線資料解析")}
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
 executionLimit:=catPawExecutionLimit
 if metadata!=nil {_,executionLimit=catPawMetadataTimeoutPolicy(metadata)}
 ctx,cancel:=context.WithTimeout(ctx,executionLimit)
 defer cancel()
 if e:=ctx.Err();e!=nil{return "",e}
 program,e:=goja.Compile("reviewed-catpaw.js",script,true)
 if e!=nil{return "",errors.New("片源模組編譯失敗")}
 vm:=goja.New()
 vm.SetMaxCallStackSize(256)
 // Browser-shaped global aliases only. They grant no host IO.
 if e:=vm.Set("globalThis",vm.GlobalObject());e!=nil{return "",e}
 if e:=vm.Set("window",vm.GlobalObject());e!=nil{return "",e}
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
 if metadata!=nil {
  if e:=installReviewedCatPawMetadataFetch(ctx,vm,metadata);e!=nil{return "",e}
 }
 // Preserve exact metadata IDs in both inert snapshots and approved HTTP
 // responses. This parser does not grant network or playback capabilities.
 if method!="play" && method!="player" {
  if e:=catpawjson.Install(vm);e!=nil{return "",e}
 }
 if state!=nil {
  if e:=installCatPawLocalState(ctx,vm,state);e!=nil{return "",e}
 }
 // A pure HTML parser remains limited to offline display-data operations.
 if metadata==nil && method!="play" && method!="player" {
  if e:=installCatPawOfflineHTML(ctx,vm);e!=nil{return "",e}
 }
 if _,e:=vm.RunProgram(program);e!=nil{return "",errors.New("片源模組初始化失敗")}
 wrapper,e:=vm.RunString(`(async function(method, raw) {
  // Accept reviewed CommonJS, default-export wrappers, and spider objects.
  // Prefer an exact method; the play/player alias only adapts the data API.
  const candidates = [module.exports, module.exports && module.exports.default,
    typeof spider !== "undefined" ? spider : null];
  // Inventory only: do not invoke init or any provider function.
  // Check own data descriptors rather than calling export getters.
  if (method === "__reviewExports") {
    const names = ["meta","init","home","homeVod","category","detail","search",
      "suggestions","rankingBoards","rankings","recommendations","seriesSeasons",
      "feed","danmaku","play","player","accountRequest","accountParse"];
    const result = {};
    for (const name of names) {
      result[name] = candidates.some(item => {
        if (!item) return false;
        const descriptor = Object.getOwnPropertyDescriptor(item,name);
        if (!descriptor || !Object.prototype.hasOwnProperty.call(descriptor,"value")) return false;
        return name === "meta" ? descriptor.value !== null && typeof descriptor.value === "object" && !Array.isArray(descriptor.value) : typeof descriptor.value === "function";
      });
    }
    return JSON.stringify(result);
  }
  if (method === "meta") {
    const value = (typeof spider !== "undefined" && spider && spider.meta != null) ? spider.meta :
      (typeof meta !== "undefined" ? meta :
        (candidates.find(item => item && item.meta != null) || {}).meta);
    if (!value || typeof value !== "object" || Array.isArray(value)) throw Error("invalid metadata");
    return JSON.stringify(value);
  }
  const names = ({
   home:["home","homeContent"],
   homeVod:["homeVod","homeVideoContent"],
   category:["category","categoryContent"],
   detail:["detail","detailContent"],
   search:["search","searchContent"],
   play:["play","player","playerContent"],
   player:["player","play","playerContent"]
  })[method] || [method];
  let api = null, selected = "";
  for (const name of names) {
    api = candidates.find(item => item && typeof item[name] === "function");
    if (api) { selected = name; break; }
  }
  if (!api) throw Error("unsupported");
  if (typeof api.init === "function" && await api.init({}) === false) throw Error("init");
  const args=JSON.parse(raw);
  if(selected==="detailContent"&&typeof args[0]==="string")args[0]=[args[0]];
  if(selected==="homeContent"&&args.length===0)args.push(true);
  const value = await api[selected](...args);
  return typeof value === "string" ? value : JSON.stringify(value);
 })`)
 if e!=nil{return "",errors.New("片源模組介面初始化失敗")}
 call,ok:=goja.AssertFunction(wrapper)
 if !ok{return "",errors.New("片源模組介面無效")}
 value,e:=call(goja.Undefined(),vm.ToValue(method),vm.ToValue(string(argsJSON)))
 if e!=nil{return "",errors.New("片源模組執行失敗")}
 result,err=sourceModuleJSONResult(value,catPawResultLimit)
 if err!=nil{return "",err}
 // Every supported CatPaw/CatVod data operation has an object envelope.
 // JSON null, arrays and scalars must not be treated as an empty catalog.
 var envelope map[string]json.RawMessage
 if json.Unmarshal([]byte(result),&envelope)!=nil||envelope==nil{return "",errors.New("片源模組必須回傳 JSON 物件")}
 return
}

package core

import (
 "errors"
 "github.com/dop251/goja"
)

// Adapted from Xanerix/guoapp native/core/module_script.go,
// commit 6cf9e52934dfb268c85ab70bfafd95d4d8245f3b, GPL-3.0.
// Keep upstream CommonJS invocation semantics and D-TV's existing
// synchronous contract for ordinary exports and request-specific host capability boundary.
var manifestModuleInvoker = goja.MustCompile("manifest-module-invoker", `(function(exports) {
	return function(name, encoded) {
		var target = exports[name];
		if (typeof target !== "function") throw new Error("模块未导出函数 " + name);
		var result = target.apply(exports, JSON.parse(encoded));
		if (result instanceof Promise || (result && typeof result.then === "function")) throw new Error("模块函数 " + name + " 不能是异步函数");
		return JSON.stringify(result === undefined ? null : result);
	};
})`, true)

// Metadata may await a real, already-settled Goja Promise. No host event
// loop, background tasks, additional network grants or thenable objects.
var manifestMetadataInvoker = goja.MustCompile("manifest-metadata-invoker", `(function(exports) {
 return async function(name, encoded) {
  const target=exports[name];
  if(typeof target!=="function")throw Error("missing metadata export");
  let result=target.apply(exports,JSON.parse(encoded));
  if(result && typeof result.then==="function" && !(result instanceof Promise))throw Error("unsupported thenable");
  if(result instanceof Promise) result=await result;
  return JSON.stringify(result===undefined ? null : result);
 };
})`,true)

// Permit a settled Promise only for the CatPaw playback result envelope.
// The ordinary synchronous Manifest API 1 result stays unchanged. No
// event loop, extra network capability or authorization is introduced.
var manifestPlaybackInvoker = goja.MustCompile("manifest-playback-invoker", `(function(exports) {
 return function(name, encoded) {
  const target=exports[name];
  if(typeof target!=="function")throw Error("missing playback export");
  const result=target.apply(exports,JSON.parse(encoded));
  if(result instanceof Promise) {
   return result.then(value=>{
    if(!value || typeof value!=="object" || Array.isArray(value) ||
       !Object.prototype.hasOwnProperty.call(value,"parse"))throw Error("unsupported async playback result");
    return JSON.stringify(value);
   });
  }
  if(result && typeof result.then==="function")throw Error("unsupported thenable");
  return JSON.stringify(result===undefined ? null : result);
 };
})`,true)

func manifestMetadataExport(name string)bool {
 switch name {
 case "categories","catalogPage","search","rankingPage","detail":return true
 default:return false
 }
}

func (r *manifestV1Runtime) callExport(name string, encoded []byte)(goja.Value,error){
 if err:=r.ctx.Err();err!=nil{return nil,err}
 if len(encoded)>16<<10{return nil,errors.New("module argument limit")}
 module,ok:=r.vm.Get("module").(*goja.Object)
 if !ok{return nil,errors.New("module not initialized")}
 program:=manifestModuleInvoker
 metadata:=manifestMetadataExport(name)
 if metadata {program=manifestMetadataInvoker}
 playback:=name=="resolveMedia"||name=="play"
 if playback {program=manifestPlaybackInvoker}
 factory,err:=r.vm.RunProgram(program)
 if err!=nil{return nil,err}
 bind,ok:=goja.AssertFunction(factory)
 if !ok{return nil,errors.New("module invoker unavailable")}
 bound,err:=bind(goja.Undefined(),module.Get("exports"))
 if err!=nil{return nil,err}
 call,ok:=goja.AssertFunction(bound)
 if !ok{return nil,errors.New("module export invoker unavailable")}
 value,err:=call(goja.Undefined(),r.vm.ToValue(name),r.vm.ToValue(string(encoded)))
 if e:=r.ctx.Err();e!=nil{return nil,e}
 if err!=nil{return nil,err}
 if playback {
  // Promise rejection is not a synchronous goja.Exception. Preserve only
  // the explicit authorization-denial flag, without exposing JS errors.
  if obj,ok:=value.(*goja.Object);ok&&obj.ExportType()==sourceModulePromiseType{
   if promise,ok:=obj.Export().(*goja.Promise);ok&&promise.State()==goja.PromiseStateRejected&&manifestExplicitLoginRequest(promise.Result()){
    if e:=r.ctx.Err();e!=nil{return nil,e}
    return nil,errManifestPlaybackLogin
   }
  }
 }
 if metadata || playback {
  limit:=512<<10
  if playback {limit=32<<10}
  raw,e:=sourceModuleJSONResult(value,limit)
  if e!=nil{return nil,e}
  if e:=r.ctx.Err();e!=nil{return nil,e}
  return r.vm.ToValue(raw),nil
 }
 return value,nil
}

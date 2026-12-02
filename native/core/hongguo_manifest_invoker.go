package core

import (
 "errors"
 "github.com/dop251/goja"
)

// Adapted from Xanerix/guoapp native/core/module_script.go,
// commit 6cf9e52934dfb268c85ab70bfafd95d4d8245f3b, GPL-3.0.
// Keep upstream CommonJS invocation semantics and D-TV's existing
// thenable rejection and request-specific host capability boundary.
var manifestModuleInvoker = goja.MustCompile("manifest-module-invoker", `(function(exports) {
	return function(name, encoded) {
		var target = exports[name];
		if (typeof target !== "function") throw new Error("模块未导出函数 " + name);
		var result = target.apply(exports, JSON.parse(encoded));
		if (result instanceof Promise || (result && typeof result.then === "function")) throw new Error("模块函数 " + name + " 不能是异步函数");
		return JSON.stringify(result === undefined ? null : result);
	};
})`, true)

func (r *manifestV1Runtime) callExport(name string, encoded []byte)(goja.Value,error){
 if err:=r.ctx.Err();err!=nil{return nil,err}
 if len(encoded)>16<<10{return nil,errors.New("module argument limit")}
 module,ok:=r.vm.Get("module").(*goja.Object)
 if !ok{return nil,errors.New("module not initialized")}
 factory,err:=r.vm.RunProgram(manifestModuleInvoker)
 if err!=nil{return nil,err}
 bind,ok:=goja.AssertFunction(factory)
 if !ok{return nil,errors.New("module invoker unavailable")}
 bound,err:=bind(goja.Undefined(),module.Get("exports"))
 if err!=nil{return nil,err}
 call,ok:=goja.AssertFunction(bound)
 if !ok{return nil,errors.New("module export invoker unavailable")}
 value,err:=call(goja.Undefined(),r.vm.ToValue(name),r.vm.ToValue(string(encoded)))
 if e:=r.ctx.Err();e!=nil{return nil,e}
 return value,err
}

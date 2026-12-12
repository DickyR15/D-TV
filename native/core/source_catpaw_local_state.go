package core

import (
	"context"
	"errors"

	"github.com/dop251/goja"
)

// Optional, offline-only JSON preferences for a native-selected plugin.
// No path, device identity, credentials, networking or player capability
// is granted. Existing runtimes never receive these functions by default.
func installCatPawLocalState(ctx context.Context, vm *goja.Runtime, state *localPluginState) error {
	if state == nil {
		return errors.New("本機插件狀態未設定")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := state.load()
	if err != nil {
		return errors.New("本機插件狀態讀取失敗")
	}
	if raw == nil {
		raw = []byte("{}")
	}
	if err := vm.Set("dtvInitialPluginStateJSON", string(raw)); err != nil {
		return err
	}
	if err := vm.Set("dtvNativePluginStateRead", func(call goja.FunctionCall) goja.Value {
		if err := ctx.Err(); err != nil {
			panic(vm.NewGoError(err))
		}
		if len(call.Arguments) != 0 {
			panic(vm.NewTypeError("本機插件狀態讀取不接受參數"))
		}
		value, err := state.load()
		if err != nil {
			panic(vm.NewTypeError("本機插件狀態讀取失敗"))
		}
		if value == nil {
			value = []byte("{}")
		}
		return vm.ToValue(string(value))
	}); err != nil {
		return err
	}
	writes := 0
	if err := vm.Set("dtvNativePluginStateWrite", func(call goja.FunctionCall) goja.Value {
		if err := ctx.Err(); err != nil {
			panic(vm.NewGoError(err))
		}
		if len(call.Arguments) != 1 {
			panic(vm.NewTypeError("本機插件狀態寫入參數無效"))
		}
		value, ok := call.Argument(0).(goja.String)
		if !ok || value.Length() > localPluginStateMaxBytes {
			panic(vm.NewTypeError("本機插件狀態大小或格式無效"))
		}
		writes++
		if writes > 4 {
			panic(vm.NewTypeError("本機插件狀態寫入次數超過上限"))
		}
		if err := state.save([]byte(value.String())); err != nil {
			panic(vm.NewTypeError("本機插件狀態寫入失敗"))
		}
		return vm.ToValue(true)
	}); err != nil {
		return err
	}
	_, err = vm.RunString(`(function(){
		const read=dtvNativePluginStateRead,write=dtvNativePluginStateWrite,parse=JSON.parse;
		const initial=parse(dtvInitialPluginStateJSON);
		delete globalThis.dtvInitialPluginStateJSON;
		delete globalThis.dtvNativePluginStateRead;
		delete globalThis.dtvNativePluginStateWrite;
		Object.defineProperties(globalThis,{
			dtvPluginState:{value:initial,writable:false,configurable:false},
			dtvReadPluginState:{value:function(){if(arguments.length!==0)throw Error("invalid state read");return parse(read());},writable:false,configurable:false},
			dtvWritePluginState:{value:function(raw){if(arguments.length!==1||typeof raw!=="string")throw Error("invalid state write");return write(raw);},writable:false,configurable:false}
		});
	})()`)
	return err
}

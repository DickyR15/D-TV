package jsworker

import (
	"context"
	"crypto/rand"

	"github.com/dop251/goja"
)

// Browser-shaped aliases and entropy for offline display-data initialization.
// This helper is never installed in network-enabled or media invocations.
// No additional host IO, account or playback capability is provided.
func installOfflineWebRandom(ctx context.Context, vm *goja.Runtime) error {
	if err := vm.Set("globalThis", vm.GlobalObject()); err != nil {
		return err
	}
	if err := vm.Set("window", vm.GlobalObject()); err != nil {
		return err
	}
	calls, total := 0, 0
	if err := vm.Set("dtvOfflineRandomBytes", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) != 1 {
			panic(vm.NewTypeError("invalid random request"))
		}
		n := call.Argument(0).ToInteger()
		if ctx.Err() != nil || n < 0 || n > 65536 || calls >= 64 || int64(total)+n > 256<<10 {
			panic(vm.NewTypeError("offline random quota exceeded"))
		}
		calls++
		total += int(n)
		data := make([]byte, int(n))
		if _, err := rand.Read(data); err != nil {
			panic(vm.NewTypeError("random source unavailable"))
		}
		return vm.ToValue(vm.NewArrayBuffer(data))
	}); err != nil {
		return err
	}
	_, err := vm.RunString(`(function(){
		const read=globalThis.dtvOfflineRandomBytes;
		delete globalThis.dtvOfflineRandomBytes;
		const U8=Uint8Array, put=Uint8Array.prototype.set;
		const apply=Reflect.apply;
		const typedArrayProto=Object.getPrototypeOf(U8.prototype);
		const tag=Object.getOwnPropertyDescriptor(typedArrayProto,Symbol.toStringTag).get;
		const length=Object.getOwnPropertyDescriptor(typedArrayProto,"byteLength").get;
		const crypto=Object.freeze({
			getRandomValues(array){
				if(apply(tag,array,[])!=="Uint8Array")throw new TypeError("Uint8Array required");
				const n=apply(length,array,[]);
				if(n>65536)throw new RangeError("random quota exceeded");
				apply(put,array,[new U8(read(n))]);
				return array;
			}
		});
		Object.defineProperty(globalThis,"crypto",{value:crypto,writable:false,configurable:false});
	})()`)
	return err
}

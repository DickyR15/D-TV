package core

import (
	"errors"
	"reflect"

	"github.com/dop251/goja"
)

var sourceModulePromiseType = reflect.TypeOf((*goja.Promise)(nil))

// Shared data-only result contract for reviewed bundled source modules.
// goja runs its promise jobs before returning from the outermost JS call.
// Pending promises are not allowed to block or access a host event loop.
// This is not a network bridge or a sandbox for untrusted code.
func sourceModuleJSONResult(value goja.Value, maxBytes int) (string, error) {
	if obj, ok := value.(*goja.Object); ok && obj.ExportType() == sourceModulePromiseType {
		promise, ok := obj.Export().(*goja.Promise)
		if !ok || promise.State() != goja.PromiseStateFulfilled {
			return "", errors.New("片源 JS 模組非同步工作未完成或失敗")
		}
		value = promise.Result()
	}
	raw, ok := value.(goja.String)
	if !ok || raw.Length() > maxBytes {
		return "", errors.New("片源 JS 模組回傳格式無效")
	}
	result := raw.String()
	if len(result) > maxBytes {
		return "", errors.New("片源 JS 模組回傳資料過大")
	}
	return result, nil
}

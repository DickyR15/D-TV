package core

import (
	"errors"
	"fmt"
	"reflect"

	"duanjuapp/native/jsworker"
	"github.com/dop251/goja"
)

var sourceModulePromiseType = reflect.TypeOf((*goja.Promise)(nil))

// Shared data-only result contract for reviewed bundled source modules.
// goja runs its promise jobs before returning from the outermost JS call.
// Pending promises are not allowed to block or access a host event loop.
// This is not a network bridge or a sandbox for untrusted code.
var (
	errSourceModulePromisePending  = errors.New("片源 JS 模組非同步工作尚未完成")
	errSourceModulePromiseRejected = errors.New("片源 JS 模組非同步工作遭拒或執行失敗")
)

func sourceModuleJSONResult(value goja.Value, maxBytes int) (string, error) {
	if obj, ok := value.(*goja.Object); ok && obj.ExportType() == sourceModulePromiseType {
		promise, ok := obj.Export().(*goja.Promise)
		if !ok || promise == nil {
			return "", errors.New("片源 JS 模組非同步回傳格式無效")
		}
		switch promise.State() {
		case goja.PromiseStatePending:
			return "", errSourceModulePromisePending
		case goja.PromiseStateRejected:
			// Never expose arbitrary rejection payloads or provider
			// credentials; only the sanitized stable error code crosses.
			if code := jsworker.RejectionCode(promise.Result()); code != "" {
				return "", fmt.Errorf("%w（%s）", errSourceModulePromiseRejected, code)
			}
			return "", errSourceModulePromiseRejected
		case goja.PromiseStateFulfilled:
			value = promise.Result()
		default:
			return "", errors.New("片源 JS 模組非同步狀態無效")
		}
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

package core

import (
	"encoding/json"
	"errors"

	"github.com/dop251/goja"
)

// finishMedia is a selection of the independently authorized native media,
// never a new resolution or entitlement. Both playback paths use this
// identical contract, with the native resolver owning all transport fields.
func installManifestApprovedMediaHost(r *manifestV1Runtime, verify func() (providerMedia, error)) error {
	if verify == nil {
		return errors.New("native media verifier required")
	}
	vm := r.vm
	return r.host.Set("finishMedia", func(call goja.FunctionCall) goja.Value {
		if err := r.ctx.Err(); err != nil {
			panic(vm.NewGoError(err))
		}
		obj, ok := call.Argument(0).(*goja.Object)
		if !ok {
			panic(vm.NewTypeError("媒體回傳格式無效"))
		}
		for _, key := range obj.Keys() {
			if key != "url" && key != "referer" {
				panic(vm.NewTypeError("媒體欄位未授權"))
			}
		}
		url := obj.Get("url")
		if url == nil || goja.IsUndefined(url) || goja.IsNull(url) {
			panic(vm.NewTypeError("缺少媒體網址"))
		}
		address, ok := url.Export().(string)
		if !ok || address == "" || len(address) > 8192 {
			panic(vm.NewTypeError("媒體網址格式無效"))
		}
		var referer string
		if ref := obj.Get("referer"); ref != nil && !goja.IsUndefined(ref) && !goja.IsNull(ref) {
			referer, ok = ref.Export().(string)
			if !ok || len(referer) > 2048 {
				panic(vm.NewTypeError("媒體來源格式無效"))
			}
		}
		current, err := verify()
		if cancelled := r.ctx.Err(); cancelled != nil {
			panic(vm.NewGoError(cancelled))
		}
		if err != nil || current.URL != address {
			panic(vm.NewTypeError("媒體未通過原生驗證"))
		}
		if referer != "" && referer != current.Referer {
			panic(vm.NewTypeError("媒體來源不符"))
		}
		if _, err := manifestV1SelectApprovedMedia(json.RawMessage(mustManifestURL(current.URL)), current); err != nil {
			panic(vm.NewTypeError("媒體未通過原生驗證"))
		}
		return vm.ToValue(map[string]any{"url": current.URL, "referer": current.Referer, "quality": current.Quality, "durationMs": current.Duration.Milliseconds()})
	})
}

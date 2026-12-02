package core

import (
	"encoding/json"

	"github.com/dop251/goja"
)

// finishMedia is a selection of the independently authorized native media,
// never a new resolution or entitlement. Both playback paths use this
// identical contract, with the native resolver owning all transport fields.
func installManifestApprovedMediaHost(r *manifestV1Runtime, verify func() (providerMedia, error)) error {
	vm := r.vm
	return r.host.Set("finishMedia", func(call goja.FunctionCall) goja.Value {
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
		current, err := verify()
		if err != nil || current.URL != url.String() {
			panic(vm.NewTypeError("媒體未通過原生驗證"))
		}
		if ref := obj.Get("referer"); ref != nil && !goja.IsUndefined(ref) && !goja.IsNull(ref) && ref.String() != "" && ref.String() != current.Referer {
			panic(vm.NewTypeError("媒體來源不符"))
		}
		if _, err := manifestV1SelectApprovedMedia(json.RawMessage(mustManifestURL(current.URL)), current); err != nil {
			panic(vm.NewTypeError("媒體未通過原生驗證"))
		}
		return vm.ToValue(map[string]any{"url": current.URL, "referer": current.Referer, "quality": current.Quality, "durationMs": current.Duration.Milliseconds()})
	})
}

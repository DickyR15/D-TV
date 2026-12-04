package core

import (
	"encoding/json"
	"errors"

	"github.com/dop251/goja"
)

// A signed dual-interface module can advertise the CatPaw play entry.
// The approved media and exact episode identity are native inputs. This
// never adds provider network, authentication, or decryption capability.
// Do not fall back to a different export after an attempted play fails.
func (r *manifestV1Runtime) callManifestPlaybackExport(input map[string]any, approved manifestV1ApprovedPlayback) (json.RawMessage, error) {
	module, ok := r.vm.Get("module").(*goja.Object)
	if !ok {
		return nil, errors.New("紅果 JS 尚未初始化")
	}
	exports, ok := module.Get("exports").(*goja.Object)
	if !ok {
		return nil, errors.New("紅果 JS 匯出介面無效")
	}
	method := "resolveMedia"
	args := []any{input}
	if _, ok := goja.AssertFunction(exports.Get("play")); ok {
		method = "play"
		args = []any{"hongguo", approved.Media.URL, []any{map[string]string{
			"seriesId": approved.SeriesID,
			"videoId": approved.VideoID,
			"referer": approved.Media.Referer,
		}}}
	}
	encoded, err := json.Marshal(args)
	if err != nil || len(encoded) > 16<<10 {
		return nil, errors.New("紅果播放參數無效")
	}
	return r.callProviderExport(method, encoded)
}

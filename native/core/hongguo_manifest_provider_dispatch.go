package core

import (
	"context"
	"errors"
)

var errHongguoManifestPlaybackMissing = errors.New("紅果 JS 模組尚未載入；請在設定的紅果模組管理安裝已驗證雙檔")
var errHongguoManifestPlaybackUnavailable = errors.New("紅果 JS 未取得經驗證的媒體；不使用舊版 SDK 備援")

type manifestPlaybackBackend interface {
	resolve(context.Context, Task) (context.Context, providerMedia, bool, error)
}
type manifestPublicBackend struct{ downloader *Downloader }

func (b manifestPublicBackend) resolve(ctx context.Context, task Task) (context.Context, providerMedia, bool, error) {
	return b.downloader.resolveHongguoInteractiveManifest(ctx, task)
}

// All online Hongguo playback must enter the verified module. There is no
// native playback fallback argument, including for missing modules.
func dispatchManifestPlayback(ctx context.Context, task Task, backend manifestPlaybackBackend, log func(string)) (providerMedia, error) {
	if e := ctx.Err(); e != nil {
		return providerMedia{}, e
	}
	if task.Chapter.VIP {
		return providerMedia{}, errors.New("紅果片源標示此分集目前不可播放")
	}
	if script, _ := ctx.Value(manifestRankingScriptKey{}).(string); script == "" {
		log("stage=module_missing backend=js_only sdk_invoked=false")
		return providerMedia{}, errHongguoManifestPlaybackMissing
	}
	if backend == nil {
		return providerMedia{}, errHongguoManifestPlaybackUnavailable
	}
	_, media, resolved, err := backend.resolve(ctx, task)
	if e := ctx.Err(); e != nil {
		return providerMedia{}, e
	}
	if err != nil {
		log("stage=module_resolution_failed backend=js_only sdk_invoked=false")
		return providerMedia{}, err
	}
	if !resolved || !isProviderHTTPMediaURL(media.URL) {
		log("stage=module_resolution_unavailable backend=js_only sdk_invoked=false")
		return providerMedia{}, errHongguoManifestPlaybackUnavailable
	}
	log("stage=module_resolved backend=js_only sdk_invoked=false")
	return media, nil
}

func (d *Downloader) resolveHongguoManifestProvider(ctx context.Context, task Task) (providerMedia, error) {
	return dispatchManifestPlayback(ctx, task, manifestPublicBackend{downloader: d}, func(message string) {
		d.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.manifest_resolve", Source: sourceHongguo, Message: message})
	})
}

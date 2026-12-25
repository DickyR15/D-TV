package core

import (
	"context"
	"errors"
)

var errHongguoManifestPlaybackMissing = errors.New("紅果尚無已啟用的播放模組；請查看片源診斷中的 JS 自動更新狀態")
var errHongguoManifestPlaybackUnavailable = errors.New("紅果 JS 未取得經驗證的媒體；不使用舊版 SDK 備援")
var errHongguoFullEpisodeUnverified = errors.New("紅果目前僅取得未確認為完整正片的公開影片；不播放試看片段")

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
	// The public HTML path can expose a short sample instead of the selected
	// full episode. D-TV's Hongguo playback route is full-episode only;
	// a transport success or module approval does not prove completeness.
	if media.fullEpisodeUnverified {
		log("stage=full_episode_unverified backend=js_only sdk_invoked=false")
		return providerMedia{}, errHongguoFullEpisodeUnverified
	}
	// Never let an unverified sample become a retry or quality alternative.
	if len(media.Variants) != 0 {
		variants := make([]providerMedia, 0, len(media.Variants))
		for _, candidate := range media.Variants {
			if !candidate.fullEpisodeUnverified {
				variants = append(variants, candidate)
			}
		}
		media.Variants = variants
	}
	log("stage=module_resolved backend=js_only sdk_invoked=false")
	return media, nil
}

func (d *Downloader) resolveHongguoManifestProvider(ctx context.Context, task Task) (providerMedia, error) {
	return d.resolveHongguoManifestProviderWithSDK(ctx, task, func(ctx context.Context, task Task) (providerMedia, error) {
		return d.resolveHongguoMediaWithBackend(ctx, task, hongguoSDKPlaybackBackend{downloader: d})
	})
}

// Chen 2026-12-25: JS play rejected (HTTP_444) switched stage to native
// resolve, but the native stage stopped at module_missing with the SDK
// never invoked, while the SDK detail stage had just loaded all 210
// episodes. The native stage therefore continues to the SDK playback
// backend when the JS module is missing, unavailable, or fails to
// resolve; full-episode-unverified and VIP stops never fall through.
func (d *Downloader) resolveHongguoManifestProviderWithSDK(ctx context.Context, task Task, sdk func(context.Context, Task) (providerMedia, error)) (providerMedia, error) {
	media, err := dispatchManifestPlayback(ctx, task, manifestPublicBackend{downloader: d}, func(message string) {
		d.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.manifest_resolve", Source: sourceHongguo, Message: message})
	})
	if err == nil {
		return media, nil
	}
	if ctx.Err() != nil || errors.Is(err, errHongguoFullEpisodeUnverified) || task.Chapter.VIP {
		return providerMedia{}, err
	}
	d.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.manifest_resolve", Source: sourceHongguo, Message: "stage=sdk_fallback sdk_invoked=true"})
	sdkMedia, sdkErr := sdk(ctx, task)
	if sdkErr != nil {
		return providerMedia{}, errors.Join(err, sdkErr)
	}
	return sdkMedia, nil
}

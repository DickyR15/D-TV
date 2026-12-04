package core

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// The public-web route supplies only independently verified clear media
// for the exact selected episode. The module still must resolve that
// media successfully; a failure cannot fall back to native playback.
type manifestDirectVerifier func(context.Context) (providerMedia, error)

func manifestV1ResolveDirect(parent context.Context, task Task, script string, verify manifestDirectVerifier) (media providerMedia, err error) {
	series, video, ok := manifestPublicPlaybackIdentity(task)
	if !ok || verify == nil || len(script) == 0 || len(script) > 512<<10 {
		return media, errors.New("紅果 JS 播放參數無效")
	}
	if trusted, _ := parent.Value(manifestRankingScriptKey{}).(string); trusted != script {
		return media, errors.New("紅果模組未驗證")
	}
	r, e := newManifestV1RuntimeWithTimeout(parent, 10*time.Second)
	if e != nil {
		return media, e
	}
	defer func() {
		if e := r.close(); e != nil {
			media, err = providerMedia{}, e
		}
	}()
	current, e := verify(r.ctx)
	if e != nil {
		return media, e
	}
	if e := r.ctx.Err(); e != nil {
		return media, e
	}
	// Validate each route separately so a valid alternative cannot mask
	// invalid transport attributes on the primary or another variant.
	for _, candidate := range append([]providerMedia{current}, current.Variants...) {
		candidate.Variants = nil
		if len(candidate.URL) > 8192 || len(candidate.Referer) > 2048 {
			return media, errors.New("紅果公開媒體資料超出限制")
		}
		if _, e := manifestV1SelectApprovedMedia(mustManifestURL(candidate.URL), candidate); e != nil {
			return media, e
		}
	}
	input, e := manifestV1PlaybackTask(task, manifestV1ApprovedPlayback{SeriesID: series, VideoID: video, Media: current})
	if e != nil {
		return media, e
	}
	encoded, e := json.Marshal([]any{input})
	if e != nil || len(encoded) > 16<<10 {
		return media, errors.New("紅果 JS 播放參數無效")
	}
	check := func() (providerMedia, error) { return current, r.ctx.Err() }
	if e = installManifestApprovedMediaHost(r, check); e != nil {
		return media, e
	}
	if e = installManifestPublicMediaRead(r, series, video, check); e != nil {
		return media, e
	}
	if e = r.load(script); e != nil {
		return media, e
	}
	result, e := r.callProviderExport("resolveMedia", encoded)
	if e != nil {
		return media, manifestPlaybackInvocationError(r.ctx, e)
	}
	selected, e := manifestV1SelectPlaybackResult(result, current)
	if e != nil {
		return media, e
	}
	if selected.URL != current.URL {
		return media, errors.New("紅果媒體主線路不符")
	}
	return current, nil
}

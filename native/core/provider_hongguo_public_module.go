package core

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"time"
)

//go:embed source_modules/hongguo_public_v1.js
var hongguoPublicModuleV1 string

//go:embed source_modules/hongguo_public_v2.js
var hongguoPublicModuleV2 string

// A signed manifest may select only these reviewed, packaged versions.
func (d *Downloader) hongguoBundledPublicModule() (string, string) {
	switch d.compatibilityEntry(sourceHongguo).SourceModule {
	case "native":
		return "", "native"
	case "bundled-v1":
		return hongguoPublicModuleV1, "bundled-v1"
	default:
		return hongguoPublicModuleV2, "bundled-v2"
	}
}

// The module can order already approved candidates, but cannot create a new
// candidate, modify a URL, alter identity, change quality or supply headers.
// Keep the native transport metadata and sub-second duration intact.
func hongguoPublicModuleMedia(ctx context.Context, req hongguoPlaybackRequest, approved providerMedia, script string) (providerMedia, error) {
	return hongguoPublicModuleMediaWithRunner(ctx, req, approved, script, runBundledHongguoPublicModule)
}

type hongguoPublicModuleRunner func(context.Context, hongguoPlaybackRequest, string, string) (providerMedia, error)

func runBundledHongguoPublicModule(ctx context.Context, req hongguoPlaybackRequest, script, raw string) (providerMedia, error) {
	backend, err := newHongguoJSModuleBackendWithData(script, func(ctx context.Context, actual hongguoPlaybackRequest) (string, error) {
		if actual != req {
			return "", errors.New("公開影片分集識別不符")
		}
		return raw, ctx.Err()
	})
	if err != nil {
		return providerMedia{}, err
	}
	return backend.resolve(ctx, req)
}

func hongguoPublicModuleMediaWithRunner(ctx context.Context, req hongguoPlaybackRequest, approved providerMedia, script string, run hongguoPublicModuleRunner) (providerMedia, error) {
	if err := ctx.Err(); err != nil {
		return providerMedia{}, err
	}
	type stream struct {
		URL string `json:"url"`
		Quality int `json:"quality"`
	}
	type input struct {
		SeriesID string `json:"seriesId"`
		VideoID string `json:"videoId"`
		DurationSeconds int64 `json:"durationSeconds"`
		Streams []stream `json:"streams"`
	}
	if len(approved.Variants) == 0 || len(approved.Variants) > 8 {
		return providerMedia{}, errors.New("公開影片候選清單無效")
	}
	data := input{SeriesID: req.seriesID, VideoID: req.videoID, DurationSeconds: int64(approved.Duration / time.Second)}
	allowed := make(map[string]providerMedia, len(approved.Variants))
	for _, candidate := range approved.Variants {
		allowed[candidate.URL] = candidate
		data.Streams = append(data.Streams, stream{URL: candidate.URL, Quality: candidate.Quality})
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return providerMedia{}, err
	}
	result, err := run(ctx, req, script, string(raw))
	if err != nil {
		return providerMedia{}, err
	}
	if result.Duration != time.Duration(data.DurationSeconds)*time.Second ||
		len(result.Variants) != len(allowed) {
		return providerMedia{}, errors.New("公開影片模組候選資料不符")
	}
	var variants []providerMedia
	seen := make(map[string]bool, len(allowed))
	for _, candidate := range result.Variants {
		native, ok := allowed[candidate.URL]
		if !ok || seen[candidate.URL] || native.Quality != candidate.Quality {
			return providerMedia{}, errors.New("公開影片模組回傳未核准的候選")
		}
		seen[candidate.URL] = true
		variants = append(variants, native)
	}
	if len(variants) == 0 || result.URL != variants[0].URL {
		return providerMedia{}, errors.New("公開影片模組未回傳有效候選")
	}
	selected := variants[0]
	selected.Variants = variants
	return selected, ctx.Err()
}

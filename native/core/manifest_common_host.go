package core

import (
	"context"
	"time"

	"github.com/dop251/goja"
)

// Adapted from the catalog context and sleep utilities in Xanerix/guoapp
// native/core/module_host.go (6cf9e52934dfb268c85ab70bfafd95d4d8245f3b,
// GPL-3.0). No network or credential capability is provided by these
// functions. Retry policy remains the responsibility of the native broker.
type manifestHostConfigKey struct{}

// Progress is advisory and invocation-local. Unvalidated JS rows must not
// enter the native library or be persisted as trusted catalog results.
type manifestProgressSummary struct {
	Reports int `json:"reports"`
	Latest  int `json:"latest"`
	Peak    int `json:"peak"`
}


type manifestHostConfig struct {
	maxPages int
}

func withManifestHostConfig(ctx context.Context, cfg Config) context.Context {
	pages := cfg.MaxPagesPerSort
	if pages < 1 {
		pages = defaultConfig().MaxPagesPerSort
	}
	return context.WithValue(ctx, manifestHostConfigKey{}, manifestHostConfig{maxPages: min(pages, 200)})
}

func installManifestCommonHost(r *manifestV1Runtime) error {
	vm := r.vm
	cfg, ok := r.ctx.Value(manifestHostConfigKey{}).(manifestHostConfig)
	if !ok {
		cfg.maxPages = defaultConfig().MaxPagesPerSort
	}
	for name, member := range map[string]any{
		"retries":  func() int { return 0 },
		"maxPages": func() int { return cfg.maxPages },
		"catalogContext": func() map[string]bool {
			more, _ := r.ctx.Value(libraryMoreKey{}).(bool)
			background, _ := r.ctx.Value(backgroundCatalogKey{}).(bool)
			return map[string]bool{"more": more, "background": background}
		},
		"isKnown": func(id string) bool {
			source, _, valid := splitProviderDramaID(id)
			if len(id) > 256 || !valid || source != sourceHongguo {
				return false
			}
			known, _ := r.ctx.Value(libraryKnownKey{}).(map[string]bool)
			return known[id]
		},
		"reportProgress": func(call goja.FunctionCall) goja.Value {
			if err := r.ctx.Err(); err != nil {
				panic(vm.NewGoError(err))
			}
			items, ok := call.Argument(0).(*goja.Object)
			if !ok || items.ClassName() != "Array" {
				panic(vm.NewTypeError("進度資料必須為陣列"))
			}
			count := items.Get("length").ToInteger()
			if count < 0 || count > 5000 || r.progress.Reports >= 200 {
				panic(vm.NewTypeError("進度回報超出限制"))
			}
			r.progress.Reports++
			r.progress.Latest = int(count)
			r.progress.Peak = max(r.progress.Peak, int(count))
			return goja.Undefined()
		},
		"sleep": func(ms int64) {
			if ms < 0 || ms > 1000 {
				panic(vm.NewTypeError("等待時間超出限制"))
			}
			timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-r.ctx.Done():
				panic(vm.NewGoError(r.ctx.Err()))
			}
		},
	} {
		if err := r.host.Set(name, member); err != nil {
			return err
		}
	}
	return nil
}

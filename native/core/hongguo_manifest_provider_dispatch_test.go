package core

import (
	"context"
	"errors"
	"testing"
)

type manifestFixtureBackend func(context.Context, Task) (context.Context, providerMedia, bool, error)

func (f manifestFixtureBackend) resolve(ctx context.Context, t Task) (context.Context, providerMedia, bool, error) {
	return f(ctx, t)
}

func TestManifestProviderDispatchJSOnly(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	calls := 0
	log := func(string) {}
	backend := manifestFixtureBackend(func(ctx context.Context, _ Task) (context.Context, providerMedia, bool, error) {
		calls++
		return ctx, approved.Media, true, nil
	})
	if _, e := dispatchManifestPlayback(context.Background(), task, backend, log); !errors.Is(e, errHongguoManifestPlaybackMissing) || calls != 0 {
		t.Fatal("missing module reached backend", e, calls)
	}
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, "fixture")
	media, e := dispatchManifestPlayback(ctx, task, backend, log)
	if e != nil || media.URL != approved.Media.URL || calls != 1 {
		t.Fatal("module success failed", e, calls)
	}
	backend = manifestFixtureBackend(func(ctx context.Context, _ Task) (context.Context, providerMedia, bool, error) {
		calls++
		return ctx, providerMedia{}, false, nil
	})
	if _, e = dispatchManifestPlayback(ctx, task, backend, log); !errors.Is(e, errHongguoManifestPlaybackUnavailable) || calls != 2 {
		t.Fatal("unresolved module did not stop", e, calls)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = dispatchManifestPlayback(ctx, task, backend, log); !errors.Is(e, context.Canceled) || calls != 2 {
		t.Fatal("canceled request reached backend")
	}
}
func TestManifestCompiledProgramIsolation(t *testing.T) {
	cache := &manifestProgramCache{}
	script := `var counter=0; module.exports.next=()=>++counter;`
	a, e := cache.compile(script)
	if e != nil {
		t.Fatal(e)
	}
	b, e := cache.compile(script)
	if e != nil || a != b {
		t.Fatal("program not reused", e)
	}
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, script)
	for i := 0; i < 2; i++ {
		r, e := newManifestV1Runtime(ctx)
		if e != nil {
			t.Fatal(e)
		}
		e = r.load(script)
		if e != nil {
			r.close()
			t.Fatal(e)
		}
		v, e := r.vm.RunString("module.exports.next()")
		r.close()
		if e != nil || v.ToInteger() != 1 {
			t.Fatal("VM state leaked", e)
		}
	}
	for _, s := range []string{"var a=1", "var b=2"} {
		if _, e = cache.compile(s); e != nil {
			t.Fatal(e)
		}
	}
	if len(cache.programs) != 2 {
		t.Fatal("cache limit exceeded")
	}
}
func TestManifestPlaybackExplicitLoginAndReferer(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	script := `module.exports.resolveMedia=()=>{let e=Error("private detail");e.loginRequired=true;throw e}`
	if _, e := manifestV1PlaybackOffline(context.Background(), script, task, approved); !errors.Is(e, errManifestPlaybackLogin) {
		t.Fatal("explicit login result lost", e)
	}
	good := `module.exports.resolveMedia=task=>host.finishMedia({url:task.chapter.videoUrl,referer:task.chapter.referer})`
	if m, e := manifestV1PlaybackOffline(context.Background(), good, task, approved); e != nil || m.Referer != approved.Media.Referer {
		t.Fatal("authorized referer lost", e)
	}
	bad := `module.exports.resolveMedia=task=>({url:task.chapter.videoUrl,referer:"https://other.example.test/"})`
	if _, e := manifestV1PlaybackOffline(context.Background(), bad, task, approved); e == nil {
		t.Fatal("unapproved referer accepted")
	}
}

func TestManifestProviderDispatchFullEpisodeOnly(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, "fixture")
	preview := approved.Media
	preview.fullEpisodeUnverified = true
	preview.URL = "https://example.invalid/preview.mp4"
	backend := manifestFixtureBackend(func(ctx context.Context, _ Task) (context.Context, providerMedia, bool, error) {
		return ctx, preview, true, nil
	})
	var logs []string
	log := func(s string) { logs = append(logs, s) }
	if got, e := dispatchManifestPlayback(ctx, task, backend, log); !errors.Is(e, errHongguoFullEpisodeUnverified) || got.URL != "" {
		t.Fatal("unverified full episode reached ordinary playback", e)
	}
	if len(logs) != 1 || logs[0] != "stage=full_episode_unverified backend=js_only sdk_invoked=false" {
		t.Fatal("incorrect preview diagnostic")
	}
	primary := approved.Media
	primary.Variants = []providerMedia{preview, approved.Media}
	backend = manifestFixtureBackend(func(ctx context.Context, _ Task) (context.Context, providerMedia, bool, error) {
		return ctx, primary, true, nil
	})
	got, e := dispatchManifestPlayback(ctx, task, backend, log)
	if e != nil || got.URL != primary.URL || len(got.Variants) != 1 || got.Variants[0].URL != primary.URL || len(primary.Variants) != 2 {
		t.Fatal("full episode or alternative filtering failed", e)
	}
}

func TestManifestProviderSDKFallbackOnModuleMissing(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	d := &Downloader{}
	calls := 0
	media, err := d.resolveHongguoManifestProviderWithSDK(context.Background(), task, func(context.Context, Task) (providerMedia, error) {
		calls++
		return approved.Media, nil
	})
	if err != nil || media.URL != approved.Media.URL || calls != 1 {
		t.Fatal("module missing did not fall back to SDK", err, calls)
	}
	// SDK failure keeps both stage reasons.
	_, err = d.resolveHongguoManifestProviderWithSDK(context.Background(), task, func(context.Context, Task) (providerMedia, error) {
		return providerMedia{}, errors.New("sdk stage failed")
	})
	if !errors.Is(err, errHongguoManifestPlaybackMissing) || err.Error() == "" {
		t.Fatal("joined stage error lost", err)
	}
}

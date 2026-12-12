package core

import (
	"context"
	"errors"
	"testing"
)

func TestHongguoImportedPublicChoice(t *testing.T) {
	a := providerMedia{URL: "https://example.test/a.mp4", Quality: 720}
	b := providerMedia{URL: "https://example.test/b.mp4", Quality: 1080, Referer: "https://hongguoduanju.com/"}
	approved := a
	approved.Variants = []providerMedia{a, b}
	selected, err := hongguoImportedPublicChoice(approved, b.URL)
	if err != nil || selected.URL != b.URL || selected.Quality != 1080 || selected.Referer != b.Referer || len(selected.Variants) != 0 {
		t.Fatal("approved selection not preserved")
	}
	if _, err = hongguoImportedPublicChoice(approved, "https://example.test/other.mp4"); err == nil {
		t.Fatal("unapproved URL accepted")
	}
}

func TestHongguoImportedPublicPlayResult(t *testing.T) {
	approved := providerMedia{
		URL: "https://example.test/approved.mp4", Quality: 1080,
		Referer: "https://hongguoduanju.com/", StandardHTTP: true, fullEpisodeUnverified: true,
	}
	raw := []byte(`{"parse":0,"url":"https://example.test/approved.mp4","header":{"Referer":"https://other.example.test/"}}`)
	got, err := hongguoImportedPublicPlayResult(raw, approved)
	if err != nil || got.URL != approved.URL || got.Referer != approved.Referer ||
		got.Quality != 1080 || !got.StandardHTTP || !got.fullEpisodeUnverified {
		t.Fatalf("native-approved single route attributes not preserved: %v", err)
	}
	for _, bad := range []string{
		`{"parse":1,"url":"https://example.test/approved.mp4"}`,
		`{"url":"https://example.test/approved.mp4"}`,
		`{"parse":null,"url":"https://example.test/approved.mp4"}`,
		`{"parse":0,"url":"https://example.test/approved.mp4","error":"MISSING_EPISODE"}`,
		`{"parse":0,"url":"https://example.test/other.mp4"}`,
		`{"parse":0,"url":""}`,
	} {
		if _, err := hongguoImportedPublicPlayResult([]byte(bad), approved); err == nil {
			t.Fatal("invalid or unapproved playback result accepted")
		}
	}
	approved.CENCKey = []byte{1}
	if _, err := hongguoImportedPublicPlayResult(raw, approved); err == nil {
		t.Fatal("protected media accepted")
	}
}

func TestHongguoSignedResolverCatPawEnvelope(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	approved.Media.StandardHTTP = true
	approved.Media.fullEpisodeUnverified = true
	const script = `module.exports.resolveMedia=task=>({parse:0,url:task.chapter.videoUrl,header:{"Referer":"https://other.example.test/"}})`
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, script)
	calls := 0
	got, err := manifestV1ResolveDirect(ctx, task, script, func(context.Context) (providerMedia, error) {
		calls++
		return approved.Media, nil
	})
	if err != nil || calls != 1 || got.URL != approved.Media.URL || got.Referer != approved.Media.Referer ||
		!got.StandardHTTP || !got.fullEpisodeUnverified || got.Quality != approved.Media.Quality {
		t.Fatalf("signed resolver lost approved native media: %v, calls=%d", err, calls)
	}
	for _, bad := range []string{
		`module.exports.resolveMedia=task=>({parse:null,url:task.chapter.videoUrl})`,
		`module.exports.resolveMedia=task=>({parse:1,url:task.chapter.videoUrl})`,
		`module.exports.resolveMedia=task=>({parse:0,url:task.chapter.videoUrl,cencKey:"denied"})`,
		`module.exports.resolveMedia=task=>({parse:0,url:task.chapter.videoUrl,credentials:{cookie:"denied"}})`,
		`module.exports.resolveMedia=()=>({parse:0,url:"https://other.example.test/denied.mp4"})`,
	} {
		badCtx := context.WithValue(context.Background(), manifestRankingScriptKey{}, bad)
		if _, err := manifestV1ResolveDirect(badCtx, task, bad, func(context.Context) (providerMedia, error) {
			return approved.Media, nil
		}); err == nil {
			t.Fatal("signed resolver accepted invalid CatPaw envelope")
		}
	}
}

func TestHongguoSignedResolverSettledCatPawPromise(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	const script = `module.exports.resolveMedia=async function(task){
		const url=await Promise.resolve(task.chapter.videoUrl);
		return {parse:0,url,header:{"Referer":"https://other.example.test/"}};
	}`
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, script)
	calls := 0
	verify := func(context.Context) (providerMedia, error) {
		calls++
		return approved.Media, nil
	}
	got, err := manifestV1ResolveDirect(ctx, task, script, verify)
	if err != nil || calls != 1 || got.URL != approved.Media.URL || got.Referer != approved.Media.Referer || got.Quality != approved.Media.Quality {
		t.Fatalf("settled CatPaw playback result rejected: %v, calls=%d", err, calls)
	}
	if _, err := manifestV1PlaybackOffline(ctx, script, task, approved); err != nil {
		t.Fatalf("offline result contract differs: %v", err)
	}
	for _, bad := range []string{
		`module.exports.resolveMedia=()=>new Promise(()=>{})`,
		`module.exports.resolveMedia=async()=>{throw Error("denied")}`,
		`module.exports.resolveMedia=()=>({then:()=>{throw Error("unsupported")}})`,
		`module.exports.resolveMedia=async task=>({url:task.chapter.videoUrl})`,
		`module.exports.resolveMedia=async task=>({parse:1,url:task.chapter.videoUrl})`,
		`module.exports.resolveMedia=async()=>({parse:0,url:"https://other.example.test/denied.mp4"})`,
		`module.exports.resolveMedia=async task=>({parse:0,url:task.chapter.videoUrl,cencKey:"denied"})`,
		`module.exports.resolveMedia=async()=>host.fetch({url:"https://other.example.test/"})`,
	} {
		badCtx := context.WithValue(context.Background(), manifestRankingScriptKey{}, bad)
		before := calls
		if _, err := manifestV1ResolveDirect(badCtx, task, bad, verify); err == nil || calls != before+1 {
			t.Fatal("unsupported async result accepted or verification repeated")
		}
	}
}

func TestHongguoAnonymousPlaybackDenialPreserved(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	for _, tc := range []struct {
		script string
		want   error
	}{
		{`module.exports.resolveMedia=()=>{throw {loginRequired:true}}`, errManifestPlaybackLogin},
		{`module.exports.resolveMedia=async()=>{throw {loginRequired:true}}`, errManifestPlaybackLogin},
		{`module.exports.resolveMedia=()=>Promise.reject({loginRequired:true})`, errManifestPlaybackLogin},
		{`module.exports.resolveMedia=async()=>{throw {loginRequired:"true"}}`, errManifestPlaybackInvocation},
		{`module.exports.resolveMedia=async()=>{throw Error("private failure")}`, errManifestPlaybackInvocation},
		{`module.exports.resolveMedia=()=>new Promise(()=>{})`, errManifestPlaybackInvocation},
	} {
		ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, tc.script)
		media, err := manifestV1ResolveDirect(ctx, task, tc.script, func(context.Context) (providerMedia, error) {
			return approved.Media, nil
		})
		if !errors.Is(err, tc.want) || media.URL != "" {
			t.Fatalf("anonymous failure classification: %v", err)
		}
	}
}

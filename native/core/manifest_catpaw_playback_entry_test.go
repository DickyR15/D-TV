package core

import (
	"context"
	"testing"
)

func TestManifestCatPawDirectPlayEntry(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	const script = `module.exports={
		resolveMedia:()=>{throw Error("unexpected legacy entry")},
		play:async function(flag,id,flags){
			if(flag!=="hongguo" || flags.length!==1 ||
				flags[0].seriesId!=="1234567890123456789" ||
				flags[0].videoId!=="1234567890123456790")throw Error("wrong identity");
			const media=await host.finishMedia({url:id,referer:flags[0].referer});
			return {parse:0,url:media.url,header:{}};
		}
	}`
	ctx := context.WithValue(context.Background(), manifestRankingScriptKey{}, script)
	got, err := manifestV1ResolveDirect(ctx, task, script, func(context.Context) (providerMedia, error) {
		return approved.Media, nil
	})
	if err != nil || got.URL != approved.Media.URL || got.Referer != approved.Media.Referer || got.Quality != approved.Media.Quality {
		t.Fatalf("CatPaw entry did not preserve approved media: %v", err)
	}
	if _, err := manifestV1PlaybackOffline(ctx, script, task, approved); err != nil {
		t.Fatal("offline CatPaw entry failed", err)
	}
	for _, bad := range []string{
		`module.exports={play:async()=>({parse:0,url:"https://other.example.invalid/video.mp4"}),resolveMedia:task=>({url:task.chapter.videoUrl})}`,
		`module.exports={play:async()=>{throw Error("denied")},resolveMedia:task=>({url:task.chapter.videoUrl})}`,
		`module.exports.play=async(flag,id)=>({parse:0,url:id,cencKey:"denied"})`,
	} {
		if _, err := manifestV1PlaybackOffline(context.Background(), bad, task, approved); err == nil {
			t.Fatal("denied CatPaw result accepted")
		}
	}
}

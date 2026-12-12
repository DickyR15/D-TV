package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func manifestV1PlaybackFixture()(Task,manifestV1ApprovedPlayback){
	const series="1234567890123456789"
	const video="1234567890123456790"
	task:=Task{DramaID:providerDramaID(sourceHongguo,series),Chapter:Chapter{ID:providerChapterID(sourceHongguo,series,video),Source:sourceHongguo,CurrentEpisode:json.RawMessage("1")},Index:1,Total:1,OutPath:"private-path"}
	approved:=manifestV1ApprovedPlayback{SeriesID:series,VideoID:video,Media:providerMedia{URL:"https://media.example.test/approved.mp4",Quality:720,Duration:time.Minute,Referer:"https://metadata.example.test/"}}
	return task,approved
}

func TestManifestV1PlaybackApprovedSelection(t *testing.T){
	task,approved:=manifestV1PlaybackFixture()
	const script=`module.exports.resolveMedia=function(task){
		if(task.outPath!==undefined||task.chapter.videoUrl!=="https://media.example.test/approved.mp4"||task.index!==1||task.chapter.currentEpisode!==1)throw Error("task boundary");
		return {url:"https://media.example.test/approved.mp4",quality:1080,durationMs:1000};
	}`
	media,err:=manifestV1PlaybackOffline(context.Background(),script,task,approved)
	if err!=nil||media.URL!=approved.Media.URL||media.Quality!=720||media.Duration!=time.Minute||media.Referer!=approved.Media.Referer{t.Fatalf("native media not preserved: %+v %v",media,err)}
	if _,err:=verifiedManifestV1Playback(context.Background(),script,task,approved);err==nil{t.Fatal("unverified production script accepted")}
}

func TestManifestV1PlaybackRejectsUnapprovedOutput(t *testing.T){
	task,approved:=manifestV1PlaybackFixture()
	for _,script:=range []string{
		`module.exports.resolveMedia=()=>({url:"https://media.example.test/other.mp4"})`,
		`module.exports.resolveMedia=()=>({url:"https://media.example.test/approved.mp4",credentials:{cookie:"test"}})`,
		`module.exports.resolveMedia=()=>({url:"https://media.example.test/approved.mp4",cencKey:"test"})`,
		`module.exports.resolveMedia=()=>({url:"https://media.example.test/approved.mp4",hlsKey:"test"})`,
		`module.exports.resolveMedia=()=>({url:"https://media.example.test/approved.mp4",playlist:"test"})`,
		`module.exports.resolveMedia=()=>({url:"https://media.example.test/approved.mp4",variants:[]})`,
		`module.exports.resolveMedia=()=>host.fetch({url:"https://metadata.example.test/"})`,
		`module.exports.resolveMedia=async()=>({url:"https://media.example.test/approved.mp4"})`,
		`module.exports.resolveMedia=()=>({url:""})`,
		`module.exports.resolveMedia=()=>host.finishMedia({url:"https://media.example.test/other.mp4"})`,
	}{
		if _,err:=manifestV1PlaybackOffline(context.Background(),script,task,approved);err==nil{t.Fatal("unsupported playback result accepted")}
	}
	const good=`module.exports.resolveMedia=()=>({url:"https://media.example.test/approved.mp4"})`
	task.Chapter.VIP=true
	if _,err:=manifestV1PlaybackOffline(context.Background(),good,task,approved);err==nil{t.Fatal("VIP accepted")}
	task.Chapter.VIP=false
	approved.VideoID="1234567890123456791"
	if _,err:=manifestV1PlaybackOffline(context.Background(),good,task,approved);err==nil{t.Fatal("different episode accepted")}
	task,approved=manifestV1PlaybackFixture()
	approved.Media.CENCKey=[]byte{1}
	if _,err:=manifestV1PlaybackOffline(context.Background(),good,task,approved);err==nil{t.Fatal("protected media accepted")}
	task,approved=manifestV1PlaybackFixture()
	ctx,cancel:=context.WithCancel(context.Background());cancel()
	if _,err:=manifestV1PlaybackOffline(ctx,good,task,approved);!errors.Is(err,context.Canceled){t.Fatalf("cancel not propagated: %v",err)}
}

func testManifestActualDirectPlayback(t *testing.T,script string){
 task,approved:=manifestV1PlaybackFixture()
 media,err:=manifestV1PlaybackOffline(context.Background(),script,task,approved)
 if err!=nil||media.URL!=approved.Media.URL||media.Quality!=approved.Media.Quality||media.Referer!=approved.Media.Referer{t.Fatal("actual direct resolveMedia contract failed",err)}
}
func TestManifestDirectFinishMedia(t *testing.T){
 testManifestActualDirectPlayback(t,`module.exports.resolveMedia=task=>host.finishMedia({url:task.chapter.videoUrl,referer:task.chapter.referer})`)
}

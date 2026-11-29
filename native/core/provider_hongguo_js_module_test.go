package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHongguoJSModuleThroughPlaybackBoundary(t *testing.T) {
	backend, err := newHongguoJSModuleBackend(`
		function resolveMedia(seriesId, videoId) {
			if (typeof fetch !== "undefined" || typeof require !== "undefined") throw Error("unexpected host binding");
			return JSON.stringify({version: 1, seriesId, videoId, durationSeconds: 90,
				protected: false, streams: [
					{url: "https://example.test/sample.mp4", quality: 720},
					{url: "https://example.test/high.mp4", quality: 1080},
					{url: "https://example.test/preview.mp4", quality: 2160, preview: true}
				]});
		}
	`)
	if err != nil {
		t.Fatal(err)
	}
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		t.Fatal("fixture unexpectedly reached network")
		return nil, errors.New("unexpected request")
	})
	media, err := d.resolveHongguoMediaWithBackend(context.Background(), Task{
		DramaID: "hongguo:7710822671759461438",
		Chapter: Chapter{VideoURL: "hongguo-cenc://7710822671759461439"},
	}, backend)
	if err != nil || media.Quality != 1080 || len(media.Variants) != 2 ||
		media.Duration != 90*time.Second {
		t.Fatalf("unexpected playback result: %+v %v", media, err)
	}
}

func TestHongguoJSModuleInterruptsLoop(t *testing.T) {
	backend, err := newHongguoJSModuleBackend("function resolveMedia() { while (true) {} }")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = backend.resolve(ctx, hongguoPlaybackRequest{seriesID: "1", videoID: "2"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline, got %v", err)
	}
}

func TestHongguoJSModuleRejectsMalformedResults(t *testing.T) {
	for _, raw := range []string{
		`{"version":1,"durationSeconds":-1}`,
		`{"version":1,"durationSeconds":86401}`,
		`{"version":1,"extra":true}`,
		`{"version":1} {}`,
	} {
		if _, err := decodeHongguoJSModuleResult(raw); err == nil {
			t.Fatalf("invalid result accepted: %s", raw)
		}
	}
}

func TestHongguoJSModuleReusesSessionAndSeparatesInstances(t *testing.T) {
	const script = `
		let calls = 0;
		function resolveMedia(seriesId, videoId) {
			return JSON.stringify({version:1, seriesId, videoId, durationSeconds: ++calls,
				streams:[{url:"https://example.test/sample.mp4", quality:1080}]});
		}
	`
	a, err := newHongguoJSModuleBackend(script)
	if err != nil { t.Fatal(err) }
	b, err := newHongguoJSModuleBackend(script)
	if err != nil { t.Fatal(err) }
	request := hongguoPlaybackRequest{seriesID:"1", videoID:"2"}
	for _, tc := range []struct {
		backend hongguoModuleBackend
		want time.Duration
	}{{a, time.Second}, {a, 2*time.Second}, {b, time.Second}, {a, 3*time.Second}} {
		media, err := tc.backend.resolve(context.Background(), request)
		if err != nil || media.Duration != tc.want {
			t.Fatalf("duration=%v want=%v err=%v", media.Duration, tc.want, err)
		}
	}
}

func TestHongguoJSModuleResetsAfterInterrupt(t *testing.T) {
	backend, err := newHongguoJSModuleBackend(`
		let calls = 0;
		function resolveMedia(seriesId, videoId) {
			calls++;
			if (videoId === "3") { while (true) {} }
			return JSON.stringify({version:1, seriesId, videoId, durationSeconds:calls,
				streams:[{url:"https://example.test/sample.mp4",quality:1080}]});
		}
	`)
	if err != nil { t.Fatal(err) }
	request := hongguoPlaybackRequest{seriesID:"1", videoID:"2"}
	if _, err := backend.resolve(context.Background(), request); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := backend.resolve(ctx, hongguoPlaybackRequest{seriesID:"1",videoID:"3"}); !errors.Is(err,context.DeadlineExceeded) {
		t.Fatalf("expected timeout, got %v", err)
	}
	media, err := backend.resolve(context.Background(), request)
	if err != nil || media.Duration != time.Second {
		t.Fatalf("session was not reset: %v %v", media.Duration, err)
	}
}

func TestHongguoJSModuleSessionSerializesConcurrentCalls(t *testing.T) {
	backend, err := newHongguoJSModuleBackend(`
		let calls = 0;
		function resolveMedia(seriesId,videoId) {
			return JSON.stringify({version:1,seriesId,videoId,durationSeconds:++calls,
				streams:[{url:"https://example.test/sample.mp4",quality:1080}]});
		}
	`)
	if err != nil { t.Fatal(err) }
	type outcome struct { duration time.Duration; err error }
	results := make(chan outcome, 8)
	for i:=0;i<8;i++ {
		go func() {
			m, err := backend.resolve(context.Background(), hongguoPlaybackRequest{seriesID:"1",videoID:"2"})
			results <- outcome{m.Duration,err}
		}()
	}
	seen := map[time.Duration]bool{}
	for i:=0;i<8;i++ {
		got := <-results
		if got.err != nil || seen[got.duration] || got.duration < time.Second || got.duration > 8*time.Second {
			t.Fatalf("unexpected concurrent result: %+v", got)
		}
		seen[got.duration] = true
	}
}

func TestHongguoTHLStyleModuleResult(t *testing.T) {
	backend, err := newHongguoJSModuleBackend(`
		function resolveMedia(seriesId, videoId) {
			return JSON.stringify({
				parse:0, url:"https://example.test/full.mp4", header:{"User-Agent":"fixture"},
				decryptionKey:"", mediaBytes:1000, quality:1080, qualities:[1080,720],
				expiresAt:Date.now()+30000, episodeId:videoId, danmakuId:"hongguo:"+seriesId+":"+videoId
			});
		}
	`)
	if err != nil { t.Fatal(err) }
	media, err := backend.resolve(context.Background(), hongguoPlaybackRequest{seriesID:"1",videoID:"2"})
	if err != nil || media.Quality != 1080 || media.URL != "https://example.test/full.mp4" || len(media.Variants) != 1 {
		t.Fatalf("unexpected THL-style result: %+v %v", media, err)
	}
}

func TestHongguoTHLStyleModuleRejectsUnsafeOrStaleResults(t *testing.T) {
	now := time.UnixMilli(1700000000000)
	request := hongguoPlaybackRequest{seriesID:"1",videoID:"2"}
	const good = `{"parse":0,"url":"https://example.test/full.mp4","header":{},"decryptionKey":"","quality":1080,"expiresAt":1700000030000,"episodeId":"2","danmakuId":"hongguo:1:2"}`
	if _, err := decodeHongguoJSPlaybackResult(good, request, now); err != nil { t.Fatal(err) }
	for _, tc := range []struct{ old, replacement string }{
		{`"episodeId":"2"`, `"episodeId":"3"`},
		{`"hongguo:1:2"`, `"hongguo:9:2"`},
		{`"decryptionKey":""`, `"decryptionKey":"fixture"`},
		{`"decryptionKey":"",`, ""},
		{`"expiresAt":1700000030000`, `"expiresAt":1700000004000`},
		{`"quality":1080`, `"quality":-1`},
		{`"header":{}`, `"header":{"Authorization":"fixture"}`},
		{`"parse":0`, `"parse":1`},
		{`"parse":0`, `"parse":0,"error":"EMPTY_RESPONSE"`},
	} {
		raw := strings.Replace(good, tc.old, tc.replacement, 1)
		if _, err := decodeHongguoJSPlaybackResult(raw, request, now); err == nil {
			t.Fatalf("invalid fixture accepted: %s", tc.old)
		}
	}
}

func TestHongguoJSModuleAsyncResult(t *testing.T) {
	backend, err := newHongguoJSModuleBackend(`
		async function resolveMedia(seriesId, videoId) {
			await Promise.resolve();
			return JSON.stringify({version:1,seriesId,videoId,durationSeconds:90,
				streams:[{url:"https://example.test/full.mp4",quality:480}]});
		}
	`)
	if err != nil {
		t.Fatal(err)
	}
	media, err := backend.resolve(context.Background(), hongguoPlaybackRequest{seriesID:"1",videoID:"2"})
	if err != nil || media.Quality != 480 || media.Duration != 90*time.Second {
		t.Fatalf("async module result: quality=%d duration=%v err=%v", media.Quality, media.Duration, err)
	}
}

func TestHongguoJSModuleRejectsUnsettledPromise(t *testing.T) {
	for _, script := range []string{
		"function resolveMedia() { return new Promise(function() {}); }",
		"async function resolveMedia() { throw Error('fixture'); }",
	} {
		backend, err := newHongguoJSModuleBackend(script)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := backend.resolve(context.Background(), hongguoPlaybackRequest{seriesID:"1",videoID:"2"}); err == nil {
			t.Fatal("unsettled or rejected promise accepted")
		}
	}
}

func TestHongguoJSModuleNativeDataInput(t *testing.T) {
	const script = `async function resolveMedia(seriesId,videoId,raw) {
		if(typeof fetch !== "undefined") throw Error("unexpected network");
		const data=JSON.parse(raw);
		return JSON.stringify({version:1,seriesId,videoId,streams:data.streams});
	}`
	var reads int
	backend,err := newHongguoJSModuleBackendWithData(script,func(ctx context.Context, req hongguoPlaybackRequest)(string,error){
		reads++
		if req.seriesID!="1" || req.videoID!="2" { t.Fatal("unexpected identity") }
		return `{"streams":[{"url":"https://example.test/full.mp4","quality":480}]}`,nil
	})
	if err!=nil { t.Fatal(err) }
	media,err:=backend.resolve(context.Background(),hongguoPlaybackRequest{seriesID:"1",videoID:"2"})
	if err!=nil || reads!=1 || media.Quality!=480 { t.Fatalf("native input failed: %v reads=%d quality=%d",err,reads,media.Quality) }
	for _, raw := range []string{"", "not JSON", strings.Repeat(" ",hongguoModuleResultLimit+1)} {
		b,e:=newHongguoJSModuleBackendWithData(script,func(context.Context,hongguoPlaybackRequest)(string,error){return raw,nil})
		if e!=nil { t.Fatal(e) }
		if _,e=b.resolve(context.Background(),hongguoPlaybackRequest{seriesID:"1",videoID:"2"});e==nil { t.Fatal("invalid input accepted") }
	}
}

package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Exercise three distinct episode identities and overlapping native handoff
// sessions using only local, self-generated clear media. This is not a test
// of production Hongguo availability or Flutter automatic episode switching.
func TestManifestMediaThreeEpisodeHandoff(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const script = `module.exports.resolveMedia=task=>{
		const series=task.dramaId.split(":")[1],video=task.chapter.id.split(":").pop();
		const r=JSON.parse(host.fetch({url:"https://dtv.invalid/api/v1/public-media/"+series+"/"+video}).body);
		if(r.seriesId!==series||r.videoId!==video)throw Error("episode identity mismatch");
		return host.finishMedia({url:r.url,referer:r.referer});
	}`
	testManifestMediaThreeEpisodeHandoff(t, signedRegistryFixture(t, pub, priv, "1.0.10", script))
}

// Exercise the same verified native media path using the CatPaw play export,
// rather than resolveMedia. No production source or credentials are involved.
func TestManifestMediaThreeEpisodeCatPawHandoff(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const script = `module.exports={
		resolveMedia:()=>{throw Error("unexpected resolveMedia")},
		play:async function(flag,url,flags){
			if(flag!=="hongguo"||flags.length!==1||!flags[0].seriesId||!flags[0].videoId)throw Error("invalid episode input");
			const media=await host.finishMedia({url:url,referer:flags[0].referer});
			return {parse:0,url:media.url,header:{}};
		}
	}`
	testManifestMediaThreeEpisodeHandoff(t, signedRegistryFixture(t, pub, priv, "1.0.10", script))
}

func testManifestMediaThreeEpisodeHandoff(t *testing.T, candidate hongguoManifestVerifiedRelease) {
	t.Helper()
	script := candidate.script
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.hongguoManifestCloud.install(candidate); err != nil {
		t.Fatal(err)
	}
	fixture := os.Getenv("DTV_MPV_1080P_FIXTURE")
	body := []byte("self-generated clear media range fixture")
	if fixture != "" {
		body, err = os.ReadFile(fixture)
		if err != nil || len(body) < 100 {
			t.Fatalf("missing generated fixture: %v", err)
		}
	}
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/episode-1.mp4", "/episode-2.mp4", "/episode-3.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			// Distinguish upstream episodes even when they share identical fixture bytes.
			w.Header().Set("ETag", fmt.Sprintf("%q", req.URL.Path))
			http.ServeContent(w, req, req.URL.Path, time.Time{}, bytes.NewReader(body))
		default:
			http.NotFound(w, req)
		}
	}))
	defer upstream.Close()
	engine.downloader.client = upstream.Client()
	engine.downloader.streamClient = upstream.Client()
	client := &http.Client{Timeout: 5 * time.Second}
	ctx := engine.manifestModuleContext(context.Background(), "")
	verifyCalls := 0
	seen := map[string]bool{}
	var previous nativePlan
	previousEpisode := 0

	checkRange := func(plan nativePlan, episode int) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, plan.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Range", "bytes=0-7")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, err := io.ReadAll(res.Body)
		wantETag := fmt.Sprintf("%q", fmt.Sprintf("/episode-%d.mp4", episode))
		if res.Header.Get("ETag") != wantETag {
			t.Fatalf("episode %d upstream identity mismatch", episode)
		}
		if err != nil || res.StatusCode != http.StatusPartialContent || !bytes.Equal(got, body[:8]) {
			t.Fatalf("range handoff failed: status=%d err=%v", res.StatusCode, err)
		}
	}
	checkReleased := func(plan nativePlan) {
		t.Helper()
		res, err := client.Get(plan.URL)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusGone {
			t.Fatalf("released episode remained accessible: %d", res.StatusCode)
		}
	}

	for episode := 1; episode <= 3; episode++ {
		task, approved := manifestV1PlaybackFixture()
		approved.VideoID = fmt.Sprintf("%d", int64(1234567890123456789)+int64(episode))
		task.Chapter.ID = providerChapterID(sourceHongguo, approved.SeriesID, approved.VideoID)
		task.Chapter.CurrentEpisode = json.RawMessage(fmt.Sprintf("%d", episode))
		task.Index, task.Total = episode, 3
		approved.Media.URL = fmt.Sprintf("%s/episode-%d.mp4", upstream.URL, episode)
		approved.Media.StandardHTTP = true
		approved.Media.Quality = 1080
		approved.Media.Duration = 30 * time.Second
		// Exercise the unverified marker through the same signed JS, without
		// implying the generated fixture itself is a preview.
		approved.Media.fullEpisodeUnverified = episode == 2
		media, ok, err := manifestPublicPlayback(ctx, task, script, func(_ context.Context, series, video string) (providerMedia, error) {
			verifyCalls++
			if series != approved.SeriesID || video != approved.VideoID {
				t.Fatal("incorrect episode identity")
			}
			return approved.Media, nil
		})
		if err != nil || !ok || media.URL != approved.Media.URL || media.Quality != 1080 || media.fullEpisodeUnverified != approved.Media.fullEpisodeUnverified {
			t.Fatalf("episode %d resolution failed: %v", episode, err)
		}
		choice := nativeInitialPlaybackChoice(media, 0, task)
		choice.manifestScript = script
		plan, err := engine.nativeOpenPlayback(ctx, choice)
		if err != nil {
			t.Fatal(err)
		}
		if episode == 1 {
			defer engine.stream.server.Close()
		}
		defer engine.nativeReleasePlayback(plan.Session)
		if !strings.HasPrefix(plan.URL, "http://127.0.0.1:") || plan.Key != "" || plan.Quality != 1080 || plan.FullEpisodeUnverified != approved.Media.fullEpisodeUnverified || seen[plan.Session] {
			t.Fatalf("episode %d invalid or reused playback plan", episode)
		}
		// Verify the FFI JSON contract with independently authorized fixtures.
		wire,err:=json.Marshal(plan)
		if err!=nil{t.Fatal(err)}
		var received nativePlan
		if err=json.Unmarshal(wire,&received);err!=nil{t.Fatal(err)}
		if received.Session!=plan.Session||received.URL!=plan.URL||received.Quality!=1080||
			received.FullEpisodeUnverified!=approved.Media.fullEpisodeUnverified||received.Key!=""||
			received.Headers["User-Agent"]==""{
			t.Fatal("native playback wire contract lost authorization or session metadata")
		}
		seen[plan.Session] = true
		checkRange(received, episode)
		if previous.Session != "" {
			checkRange(previous, previousEpisode)
			engine.nativeReleasePlayback(previous.Session)
			checkReleased(previous)
		}
		if fixture != "" {
			probeCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			decoded, probeErr := exec.CommandContext(probeCtx, "ffprobe", "-v", "error", "-select_streams", "v:0", "-count_frames", "-show_entries", "stream=width,height,nb_read_frames", "-of", "csv=p=0", plan.URL).CombinedOutput()
			cancel()
			if probeErr != nil || strings.TrimSpace(string(decoded)) != "1920,1080,750" {
				t.Fatalf("episode %d frame count mismatch: %v: %s", episode, probeErr, decoded)
			}
			fullCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			output, fullErr := exec.CommandContext(fullCtx, "mpv", "--no-config", "--vo=null", "--ao=null", "--untimed", "--msg-level=all=warn", plan.URL).CombinedOutput()
			cancel()
			if fullErr != nil {
				t.Fatalf("episode %d MPV failed: %v: %s", episode, fullErr, output)
			}
			t.Logf("DTV_SYNTHETIC_1080P_EPISODE: episode=%d frames=750 duration=30s", episode)
		}
		previous = plan
		previousEpisode = episode
	}
	engine.nativeReleasePlayback(previous.Session)
	checkReleased(previous)
	if verifyCalls != 3 || len(seen) != 3 {
		t.Fatalf("expected three independent verified sessions; calls=%d sessions=%d", verifyCalls, len(seen))
	}
}

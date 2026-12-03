package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManifestMediaNativeHandoff(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	script := `module.exports.resolveMedia=task=>{
		const series=task.dramaId.split(":")[1], video=task.chapter.id.split(":").pop();
		const response=host.fetch({url:"https://dtv.invalid/api/v1/public-media/"+series+"/"+video});
		const media=JSON.parse(response.body);
		return host.finishMedia({url:media.url,referer:media.referer});
	}`
	release := signedRegistryFixture(t, pub, priv, "1.0.10", script)
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.hongguoManifestCloud.install(release); err != nil {
		t.Fatal(err)
	}
	body := []byte("synthetic media fixture for HTTP range verification")
	fixture := os.Getenv("DTV_MPV_FIXTURE")
	if fixture != "" {
		body, err = os.ReadFile(fixture)
		if err != nil || len(body) < 100 {
			t.Fatalf("missing generated media fixture: %v", err)
		}
	}
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, req, "fixture.mp4", time.Time{}, bytes.NewReader(body))
	}))
	defer upstream.Close()
	engine.downloader.client = upstream.Client()
	engine.downloader.streamClient = upstream.Client()
	task, approved := manifestV1PlaybackFixture()
	approved.Media.URL = upstream.URL + "/fixture.mp4"
	approved.Media.StandardHTTP = true
	ctx := engine.manifestModuleContext(context.Background(), "")
	verifyCalls := 0
	media, err := manifestV1ResolveDirect(ctx, task, script, func(context.Context) (providerMedia, error) {
		verifyCalls++
		return approved.Media, nil
	})
	if err != nil || verifyCalls != 1 {
		t.Fatalf("public read host media handoff failed: %v, verifier calls=%d", err, verifyCalls)
	}
	choice := nativeInitialPlaybackChoice(media, 0, task)
	choice.manifestScript = script
	plan, err := engine.nativeOpenPlayback(ctx, choice)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.stream.server.Close()
	defer engine.nativeReleasePlayback(plan.Session)
	if !strings.HasPrefix(plan.URL, "http://127.0.0.1:") || plan.Key != "" || plan.Quality != approved.Media.Quality {
		t.Fatal("native loopback plan was not preserved")
	}
	req, err := http.NewRequest(http.MethodGet, plan.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-7")
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != http.StatusPartialContent || !bytes.Equal(got, body[:8]) {
		t.Fatalf("native range handoff failed: status=%d err=%v", res.StatusCode, err)
	}
	if fixture != "" {
		mpvCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		frameDir := t.TempDir()
		output, err := exec.CommandContext(mpvCtx, "mpv", "--no-config", "--vo=image", "--vo-image-format=png", "--vo-image-outdir="+frameDir, "--no-audio", "--untimed", "--frames=8", "--msg-level=all=warn", plan.URL).CombinedOutput()
		if err != nil {
			t.Fatalf("headless MPV failed: %v: %s", err, output)
		}
		frames, err := filepath.Glob(filepath.Join(frameDir, "*.png"))
		if err != nil || len(frames) != 8 {
			t.Fatalf("expected 8 decoded frames, got %d: %v: %s", len(frames), err, output)
		}
		for _, frame := range frames {
			file, err := os.Open(frame)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(file)
			file.Close()
			if err != nil || img.Bounds().Dx() != 160 || img.Bounds().Dy() != 120 {
				t.Fatalf("decoded frame invalid: %s: %v", filepath.Base(frame), err)
			}
		}
		t.Log("DTV_MPV_PLAYING: 8 decoded 160x120 PNG frames through verified JS and native loopback")
	}
	next := signedRegistryFixture(t, pub, priv, "1.0.11", `module.exports.resolveMedia=()=>null`)
	if err := engine.hongguoManifestCloud.install(next); err != nil {
		t.Fatal(err)
	}
	engine.mu.Lock()
	previous := engine.playbacks[plan.Session]
	engine.mu.Unlock()
	refresh := engine.manifestPlaybackRefreshContext(context.Background(), previous)
	if selected, _ := refresh.Value(manifestRankingScriptKey{}).(string); selected != script {
		t.Fatal("active playback switched module revision")
	}
	engine.nativeReleasePlayback(plan.Session)
	res, err = client.Get(plan.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusGone {
		t.Fatalf("released playback remained accessible: %d", res.StatusCode)
	}
}

func TestManifestMediaHostRejectsMismatchedReferer(t *testing.T) {
	task, approved := manifestV1PlaybackFixture()
	bad := `module.exports.resolveMedia=task=>host.finishMedia({url:task.chapter.videoUrl,referer:"https://other.example.invalid/"})`
	if _, err := manifestV1PlaybackOffline(context.Background(), bad, task, approved); err == nil {
		t.Fatal("unapproved referer accepted by shared host")
	}
}

func TestManifestMediaHostRejectsInvalidTypesBeforeVerification(t *testing.T) {
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	_, approved := manifestV1PlaybackFixture()
	calls := 0
	if err := installManifestApprovedMediaHost(r, func() (providerMedia, error) {
		calls++
		return approved.Media, nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`host.finishMedia({url:{toString:()=>"https://media.example.test/approved.mp4"}})`,
		`host.finishMedia({url:"https://media.example.test/approved.mp4",referer:123})`,
		`host.finishMedia({url:"x".repeat(8193)})`,
	} {
		if _, err := r.vm.RunString(bad); err == nil {
			t.Fatal("malformed media accepted")
		}
	}
	if calls != 0 {
		t.Fatal("malformed request reached verifier")
	}
	if _, err := r.vm.RunString(`host.finishMedia({url:"https://media.example.test/approved.mp4"})`); err != nil || calls != 1 {
		t.Fatalf("valid handoff failed: %v, %d", err, calls)
	}
}

func TestManifestMediaHostRejectsLateVerifierResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := newManifestV1Runtime(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	_, approved := manifestV1PlaybackFixture()
	if err := installManifestApprovedMediaHost(r, func() (providerMedia, error) {
		cancel()
		return approved.Media, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.vm.RunString(`host.finishMedia({url:"https://media.example.test/approved.mp4"})`); err == nil {
		t.Fatal("late media authorization result accepted")
	}
}

func TestManifestPlaybackActionContextUsesVerifiedModuleForPreload(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const script = `module.exports.resolveMedia=()=>null`
	const unverified = `module.exports.resolveMedia=()=>({url:"https://example.invalid/unverified.mp4"})`
	base := context.Background()
	ctx := engine.manifestPlaybackActionContext(base, sourceHongguo, "preload", unverified)
	if got := ctx.Value(manifestRankingScriptKey{}); got != nil {
		t.Fatal("unverified preload script accepted")
	}
	release := signedRegistryFixture(t, pub, priv, "1.0.10", script)
	if err := engine.hongguoManifestCloud.install(release); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"resolve", "prepareHandoff", "preload"} {
		ctx = engine.manifestPlaybackActionContext(base, sourceHongguo, action, unverified)
		if got := ctx.Value(manifestRankingScriptKey{}); got != script {
			t.Fatalf("%s did not use verified module", action)
		}
	}
	if got := engine.manifestPlaybackActionContext(base, sourceHongguo, "catalog", script).Value(manifestRankingScriptKey{}); got != nil {
		t.Fatal("playback context attached to unrelated action")
	}
	if got := engine.manifestPlaybackActionContext(base, sourceDuoduo, "preload", script).Value(manifestRankingScriptKey{}); got != nil {
		t.Fatal("Hongguo module attached to another source")
	}
}

package core

// 楓林網 line-switch speed (2026-12-22): parallel playlist
// probe, early-exit page resolve, tighter budgets. Chen already
// device-verified the behaviour being preserved (no dropdown,
// automatic line switching, 12 episodes, 5 cast); these tests
// pin the speed bounds and that every collected line still
// rides as a labelled variant. 倫理片 stays excluded (covered
// by provider_maple_test.go).

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMapleSpeedBounds(t *testing.T) {
	if !nativePlaybackRouteProbeEnabled(sourceMaple) {
		t.Fatal("maple must join the parallel route probe")
	}
	if nativePlaybackRouteProbeEnabled(sourceGimyAI) {
		t.Fatal("gimyai probe behaviour must stay unchanged")
	}
	// Two attempts since 2026-12-24: the second is only for a
	// transient disconnect (the one answering 《心機》line
	// disconnected most probes); definitive refusals never
	// retry, and the parallel grace window keeps the speed
	// bound for a line that already answered.
	if source, timeout, attempts := webProviderPreparePolicy(sourceMaple); source != sourceMaple ||
		timeout != 4*time.Second || attempts != 2 {
		t.Fatalf("maple prepare policy = %q %v %d, want maple 4s 2",
			source, timeout, attempts)
	}
	if _, timeout, _ := webProviderPreparePolicy(sourceGimyAI); timeout != 8*time.Second {
		t.Fatalf("gimyai prepare timeout = %v, want unchanged 8s", timeout)
	}
	if maplePageFetchTimeout != 6*time.Second ||
		mapleResolveGrace != 1200*time.Millisecond ||
		mapleResolveHardCap != 3500*time.Millisecond ||
		mapleResolveMinLines != 3 ||
		maplePrepareParallelLimit != 8 ||
		maplePrepareGrace != 300*time.Millisecond {
		t.Fatal("maple speed bounds drifted from the quantified values")
	}
}

// Three hanging playlists in front of a fast fourth line: the
// old sequential sweep burned 8s per hanging line (>=24s here);
// the parallel probe must return the fast line in well under
// one old budget, with the hanging lines kept as variants.
func TestMaplePrepareParallelSkipsHangingLines(t *testing.T) {
	playlist := "#EXTM3U\n#EXTINF:5,\nseg1.ts\n#EXT-X-ENDLIST\n"
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/cdn/line4/") {
				fmt.Fprint(w, playlist)
				return
			}
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
		}))
	defer server.Close()
	downloader := &Downloader{client: server.Client(),
		cfg: defaultConfig(), providerHosts: map[string]string{},
		limiter: newRequestLimiter(3, 0)}
	media := providerMedia{
		URL: server.URL + "/cdn/line1/index.m3u8", Label: "線路1"}
	for line := 2; line <= 4; line++ {
		media.Variants = append(media.Variants, providerMedia{
			URL:   fmt.Sprintf("%s/cdn/line%d/index.m3u8", server.URL, line),
			Label: fmt.Sprintf("線路%d", line),
		})
	}
	started := time.Now()
	prepared, err := downloader.prepareWebProviderMediaWithFallback(
		context.Background(), media, sourceMaple, "楓林網")
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prepared.URL, "/cdn/line4/") {
		t.Fatalf("prepared = %q, want the fast line4", prepared.URL)
	}
	if len(prepared.Variants) != 3 {
		t.Fatalf("variants = %d, want the 3 hanging lines kept",
			len(prepared.Variants))
	}
	if elapsed > 3*time.Second {
		t.Fatalf("parallel prepare took %v, want < 3s "+
			"(sequential was >= 24s for 3 hanging lines)", elapsed)
	}
}

// Three fast play pages plus hanging extra lines: the resolve
// must return after the 1.2s grace with the fast lines instead
// of waiting out the hanging pages (old: up to the 12s page
// budget), and the fast lines keep page order as variants.
func TestMapleResolveEarlyExitKeepsFastLines(t *testing.T) {
	playlist := "#EXTM3U\n#EXTINF:5,\nseg1.ts\n#EXT-X-ENDLIST\n"
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/play/"):
				line := strings.Split(
					strings.TrimSuffix(r.URL.Path, ".html"), "-")[1]
				if line == "4" || line == "5" {
					select {
					case <-r.Context().Done():
					case <-time.After(10 * time.Second):
					}
					return
				}
				fmt.Fprintf(w, `<script>var player_aaaa={"url":"http://%s/cdn/line%s/index.m3u8","encrypt":0}</script>`,
					r.Host, line)
			case strings.HasPrefix(r.URL.Path, "/cdn/"):
				fmt.Fprint(w, playlist)
			default:
				http.NotFound(w, r)
			}
		}))
	defer server.Close()
	original := mapleBaseURL
	mapleBaseURL = server.URL
	defer func() { mapleBaseURL = original }()

	var variants []string
	for line := 2; line <= 5; line++ {
		variants = append(variants, generalNewVariant(
			fmt.Sprintf("線路%d", line),
			fmt.Sprintf("%s/play/N7UC-%d-10.html", server.URL, line)))
	}
	downloader := &Downloader{client: server.Client(),
		cfg: defaultConfig(), providerHosts: map[string]string{},
		limiter: newRequestLimiter(3, 0)}
	started := time.Now()
	media, err := downloader.resolveGeneralNewMedia(
		context.Background(), Task{
			DramaID: "maple:N7UC",
			Chapter: Chapter{
				ID: "maple:N7UC:10", Source: sourceMaple,
				Title: "第10集", PlayLine: "線路1",
				PageURL:          server.URL + "/play/N7UC-1-10.html",
				PlaybackVariants: variants,
			},
		})
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("early-exit resolve took %v, want < 3s "+
			"(old flow waited out hanging pages, up to 12s)", elapsed)
	}
	labels := []string{media.Label}
	for _, variant := range media.Variants {
		labels = append(labels, variant.Label)
	}
	joined := strings.Join(labels, ",")
	for _, want := range []string{"線路1", "線路2", "線路3"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("route labels = %v, want fast lines 1-3 kept", labels)
		}
	}
}

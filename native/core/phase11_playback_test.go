package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Phase 11: duoduo routes are ordered by persisted media-host health, so a
// first-listed dead host no longer leads every title.
func TestPhase11DuoduoOrdersRoutesByHostHealth(t *testing.T) {
	downloader := &Downloader{cfg: Config{dataDir: t.TempDir()}}
	dead := "https://dead.example.test/ep1.m3u8?token=secret"
	alive := "https://alive.example.test/ep1.m3u8"
	downloader.recordProviderEndpoint(sourceDuoduo, "media", dead, time.Second, errors.New("HTTP 404"))
	downloader.recordProviderEndpoint(sourceDuoduo, "media", alive, 100*time.Millisecond, nil)
	task := Task{
		DramaID: providerDramaID(sourceDuoduo, "42"),
		Chapter: Chapter{
			ID:               providerChapterID(sourceDuoduo, "42", "1"),
			Source:           sourceDuoduo,
			VideoURL:         dead,
			PlaybackVariants: []string{alive},
		},
		Index: 1,
	}
	media, err := downloader.resolveDuoduoMedia(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if media.URL != alive || len(media.Variants) != 1 || media.Variants[0].URL != dead {
		t.Fatalf("health ordering not applied: primary=%s variants=%v", media.URL, media.Variants)
	}
}

// Phase 11: HLS probing validates playlist AND first segment; proven-dead
// routes (playlist 404, segment 404) are removed, lower quality is kept.
func TestPhase11ProbeRemovesProvenDeadHLSRoutes(t *testing.T) {
	var segmentRange atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/dead-playlist.m3u8":
			writer.WriteHeader(http.StatusNotFound)
		case "/dead-segment.m3u8":
			_, _ = io.WriteString(writer, "#EXTM3U\n#EXTINF:4,\nmissing.ts\n")
		case "/missing.ts":
			writer.WriteHeader(http.StatusNotFound)
		case "/good.m3u8":
			_, _ = io.WriteString(writer, "#EXTM3U\n#EXTINF:4,\nseg.ts\n")
		case "/seg.ts":
			segmentRange.Store(request.Header.Get("Range"))
			writer.Header().Set("Content-Type", "video/mp2t")
			_, _ = io.WriteString(writer, strings.Repeat("x", 4096))
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	media := providerMedia{
		URL: server.URL + "/dead-playlist.m3u8", Quality: 1080,
		Variants: []providerMedia{
			{URL: server.URL + "/dead-segment.m3u8", Quality: 1080},
			{URL: server.URL + "/good.m3u8", Quality: 1080},
			{URL: server.URL + "/good.m3u8?low=1", Quality: 720},
		},
	}
	engine := &nativeEngine{downloader: &Downloader{client: server.Client()}}
	ranked := engine.rankNativePlaybackRoutes(context.Background(), nativePlaybackChoices(media, 0),
		Task{DramaID: "duoduo:fixture", Index: 1})
	if len(ranked.media) != 2 {
		t.Fatalf("dead routes not removed: %d routes remain", len(ranked.media))
	}
	if ranked.media[0].URL != server.URL+"/good.m3u8" || ranked.media[1].Quality != 720 {
		t.Fatalf("unexpected ranking after dead removal: %+v", ranked.media)
	}
	if got := segmentRange.Load(); got != "bytes=0-32767" {
		t.Fatalf("segment probe range = %v, want bytes=0-32767", got)
	}
	// Probe outcomes were written back to host health.
	engine.downloader.providerHealthMu.Lock()
	health := engine.downloader.providerHealth["duoduo|media|127.0.0.1"]
	engine.downloader.providerHealthMu.Unlock()
	if health.Successes == 0 || health.Failures == 0 {
		t.Fatalf("probe results not recorded to host health: %+v", health)
	}
}

// Phase 11: when every route is proven dead the original order is retained
// for playback failover instead of emptying the list.
func TestPhase11ProbeKeepsOriginalOrderWhenAllDead(t *testing.T) {
	client := &http.Client{Transport: playbackProbeFixtureTransport(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusNotFound, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("gone")), Request: request,
		}, nil
	})}
	media := providerMedia{
		URL: "https://a.example.test/one.m3u8", Quality: 1080,
		Variants: []providerMedia{{URL: "https://b.example.test/two.m3u8", Quality: 1080}},
	}
	engine := &nativeEngine{downloader: &Downloader{client: client}}
	ranked := engine.rankNativePlaybackRoutes(context.Background(), nativePlaybackChoices(media, 0),
		Task{DramaID: "duoduo:fixture", Index: 1})
	if len(ranked.media) != 2 || ranked.media[0].URL != media.URL || ranked.media[1].URL != media.Variants[0].URL {
		t.Fatalf("all-dead order not preserved: %+v", ranked.media)
	}
}

// Phase 11: at most 8 routes are probed; the rest stay as untested
// fallbacks ahead of known failures.
func TestPhase11ProbeLimitEight(t *testing.T) {
	var probed atomic.Int32
	client := &http.Client{Transport: playbackProbeFixtureTransport(func(request *http.Request) (*http.Response, error) {
		probed.Add(1)
		return &http.Response{
			StatusCode: http.StatusServiceUnavailable, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("busy")), Request: request,
		}, nil
	})}
	media := providerMedia{URL: "https://h0.example.test/ep.mp4", Quality: 1080}
	for i := 1; i < 10; i++ {
		media.Variants = append(media.Variants, providerMedia{
			URL: fmt.Sprintf("https://h%d.example.test/ep.mp4", i), Quality: 1080,
		})
	}
	engine := &nativeEngine{downloader: &Downloader{client: client}}
	ranked := engine.rankNativePlaybackRoutes(context.Background(), nativePlaybackChoices(media, 0),
		Task{DramaID: "duoduo:fixture", Index: 1})
	if probed.Load() != 8 {
		t.Fatalf("probed %d routes, want 8", probed.Load())
	}
	if len(ranked.media) != 10 {
		t.Fatalf("503 routes must not be removed: %d remain", len(ranked.media))
	}
	if !strings.Contains(ranked.media[0].URL, "h8.") && !strings.Contains(ranked.media[0].URL, "h9.") {
		t.Fatalf("untested route should lead after probed failures: %s", ranked.media[0].URL)
	}
}

// Phase 11: StandardHTTP=false routes are probed through the stream client
// (the transport playback actually uses), StandardHTTP=true via the
// general client.
func TestPhase11ProbeUsesPlaybackClient(t *testing.T) {
	var generalHits, streamHits atomic.Int32
	makeClient := func(counter *atomic.Int32) *http.Client {
		return &http.Client{Transport: playbackProbeFixtureTransport(func(request *http.Request) (*http.Response, error) {
			counter.Add(1)
			return &http.Response{
				StatusCode: http.StatusPartialContent,
				Header:     http.Header{"Content-Type": []string{"video/mp4"}},
				Body:       io.NopCloser(strings.NewReader("synthetic-media-bytes")),
				Request:    request,
			}, nil
		})}
	}
	downloader := &Downloader{client: makeClient(&generalHits), streamClient: makeClient(&streamHits)}
	media := providerMedia{
		URL: "https://stream.example.test/ep.mp4", Quality: 1080, StandardHTTP: false,
		Variants: []providerMedia{{URL: "https://standard.example.test/ep.mp4", Quality: 1080, StandardHTTP: true}},
	}
	engine := &nativeEngine{downloader: downloader}
	_ = engine.rankNativePlaybackRoutes(context.Background(), nativePlaybackChoices(media, 0),
		Task{DramaID: "duoduo:fixture", Index: 1})
	if streamHits.Load() != 1 || generalHits.Load() != 1 {
		t.Fatalf("probe client mismatch: stream=%d general=%d", streamHits.Load(), generalHits.Load())
	}
}

// Phase 11: with one proven route the probe waits out the 800ms window for
// a possibly faster backup, but no longer.
func TestPhase11ProbeWaitWindow(t *testing.T) {
	client := &http.Client{Transport: playbackProbeFixtureTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host == "stalled.example.test" {
			<-request.Context().Done()
			return nil, request.Context().Err()
		}
		return &http.Response{
			StatusCode: http.StatusPartialContent,
			Header:     http.Header{"Content-Type": []string{"video/mp4"}},
			Body:       io.NopCloser(strings.NewReader("synthetic-media-bytes")),
			Request:    request,
		}, nil
	})}
	media := providerMedia{
		URL: "https://stalled.example.test/ep.mp4", Quality: 1080,
		Variants: []providerMedia{{URL: "https://fast.example.test/ep.mp4", Quality: 1080}},
	}
	engine := &nativeEngine{downloader: &Downloader{client: client}}
	started := time.Now()
	ranked := engine.rankNativePlaybackRoutes(context.Background(), nativePlaybackChoices(media, 0),
		Task{DramaID: "duoduo:fixture", Index: 1})
	elapsed := time.Since(started)
	if ranked.media[0].URL != "https://fast.example.test/ep.mp4" {
		t.Fatalf("proven route not first: %s", ranked.media[0].URL)
	}
	if elapsed < 600*time.Millisecond || elapsed > 1600*time.Millisecond {
		t.Fatalf("wait window elapsed %s, want ~800ms", elapsed)
	}
}

// Phase 11: route health persists to route_health.json with only
// source|role|host keys (no URL/token), reloads into a fresh downloader,
// decays after 7 days, and is capped at 512 entries.
func TestPhase11RouteHealthPersistence(t *testing.T) {
	dir := t.TempDir()
	downloader := &Downloader{cfg: Config{dataDir: dir}}
	downloader.recordProviderEndpoint(sourceDuoduo, "media", "https://alive.example.test/ep.m3u8?token=topsecret", 120*time.Millisecond, nil)
	downloader.recordProviderEndpoint(sourceDuoduo, "media", "https://dead.example.test/ep.m3u8?token=topsecret", time.Second, errors.New("HTTP 404"))
	downloader.persistRouteHealth()

	body, err := os.ReadFile(filepath.Join(dir, routeHealthFileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "topsecret") || strings.Contains(string(body), "http") || strings.Contains(string(body), "/ep.m3u8") {
		t.Fatalf("route_health.json leaked URL material: %s", body)
	}
	if !strings.Contains(string(body), "duoduo|media|alive.example.test") {
		t.Fatalf("expected host key in route_health.json: %s", body)
	}

	fresh := &Downloader{cfg: Config{dataDir: dir}}
	ordered := fresh.orderProviderEndpoints(sourceDuoduo, "media", []string{
		"https://dead.example.test/x.m3u8", "https://alive.example.test/x.m3u8",
	})
	if !strings.Contains(ordered[0], "alive.example.test") {
		t.Fatalf("persisted health not loaded: %v", ordered)
	}

	// Decay: an entry last seen 8 days ago is dropped on load.
	stale := map[string]providerEndpointHealth{
		"duoduo|media|stale.example.test": {
			Successes: 5, LastSuccess: time.Now().Add(-8 * 24 * time.Hour),
			LastSeen: time.Now().Add(-8 * 24 * time.Hour),
		},
		"duoduo|media|fresh.example.test": {
			Successes: 5, LastSuccess: time.Now(), LastSeen: time.Now(),
		},
	}
	pruneProviderHealthLocked(stale, time.Now())
	if _, exists := stale["duoduo|media|stale.example.test"]; exists {
		t.Fatal("stale health entry not decayed")
	}
	// Cap: 600 entries prune to 512, newest kept.
	many := make(map[string]providerEndpointHealth, 600)
	for i := 0; i < 600; i++ {
		many[fmt.Sprintf("duoduo|media|h%d.example.test", i)] = providerEndpointHealth{
			Successes: 1, LastSeen: time.Now().Add(time.Duration(i) * time.Second),
		}
	}
	pruneProviderHealthLocked(many, time.Now())
	if len(many) != routeHealthMaxEntries {
		t.Fatalf("health table not capped: %d", len(many))
	}
	if _, exists := many["duoduo|media|h599.example.test"]; !exists {
		t.Fatal("newest health entry was pruned")
	}
}

// Phase 11: chaoliu qualities hedge in parallel; a stalled top quality no
// longer blocks a playable lower quality for its full timeout.
func TestPhase11ChaoliuHedge(t *testing.T) {
	oldDelay := chaoliuHedgeDelay
	chaoliuHedgeDelay = 150 * time.Millisecond
	defer func() { chaoliuHedgeDelay = oldDelay }()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/slow") {
			select {
			case <-time.After(3 * time.Second):
			case <-request.Context().Done():
				return
			}
		}
		_, _ = io.WriteString(writer, "#EXTM3U\n#EXTINF:4,\nseg.ts\n")
	}))
	defer server.Close()
	downloader := &Downloader{client: server.Client()}
	attempts := []chaoliuQualityAttempt{
		{resolution: 1080, cachedURLs: []string{server.URL + "/slow.m3u8"}, referer: server.URL + "/"},
		{resolution: 720, cachedURLs: []string{server.URL + "/fast.m3u8"}, referer: server.URL + "/"},
	}
	started := time.Now()
	media, _, err := downloader.hedgeChaoliuQualities(context.Background(), attempts, server.URL+"/", server.URL+"/")
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	if media.Quality != 720 {
		t.Fatalf("hedged lower quality should win, got %d", media.Quality)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("hedge took %s, stalled quality still blocks", elapsed)
	}
}

// Phase 11: a cached chaoliu route (10m) resolves without fetching the
// work page again.
func TestPhase11ChaoliuRouteCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.WriteString(writer, "#EXTM3U\n#EXTINF:4,\nseg.ts\n")
	}))
	defer server.Close()
	downloader := &Downloader{client: server.Client()}
	sourceID := "abc_content/1/def"
	chaoliuRouteCache.Store(chaoliuRouteCacheKey(downloader, sourceID), chaoliuRouteCacheEntry{
		resolution: 1080, urls: []string{server.URL + "/cached.m3u8"},
		referer: server.URL + "/", expires: time.Now().Add(chaoliuRouteCacheTTL),
	})
	defer chaoliuRouteCache.Delete(chaoliuRouteCacheKey(downloader, sourceID))
	task := Task{
		DramaID: providerDramaID(sourceChaoliu, sourceID),
		Chapter: Chapter{
			ID:      providerChapterID(sourceChaoliu, sourceID, "https://mjv001.com/zh/x.html"),
			Source:  sourceChaoliu,
			PageURL: "https://mjv001.com/zh/x.html",
		},
		Index: 1,
	}
	media, err := downloader.resolveChaoliuMedia(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if media.Quality != 1080 || media.Playlist == "" {
		t.Fatalf("cached chaoliu route not used: %+v", media)
	}
}

// Phase 11: ppp stops chasing iframes once two full streams are known.
func TestPhase11PPPEarlyStop(t *testing.T) {
	var fetches atomic.Int32
	client := &http.Client{Transport: playbackProbeFixtureTransport(func(request *http.Request) (*http.Response, error) {
		fetches.Add(1)
		return nil, errors.New("frame fetch should not happen")
	})}
	downloader := &Downloader{client: client}
	body := `<iframe src="https://player.ppp.porn/embed/1"></iframe>` +
		`<a href="https://cdn.example.test/stream/aaa/index.m3u8">a</a>` +
		`<a href="https://cdn.example.test/stream/bbb/index.m3u8">b</a>`
	routes, err := downloader.resolveExtraAdultPPPStreams(context.Background(), body, "https://ppp.porn/watch/1")
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 2 {
		t.Fatalf("expected 2 routes, got %d", len(routes))
	}
	if fetches.Load() != 0 {
		t.Fatalf("iframes fetched despite two known streams: %d", fetches.Load())
	}
}

// Phase 11: per-source prepare budgets (madou 8s x2, chaoliu 6s x1) and
// playlist status errors stay distinguishable through wrapping for the
// madou fresh-token retry.
func TestPhase11PreparePolicyAndStatusError(t *testing.T) {
	if source, timeout, attempts := webProviderPreparePolicy("madou"); source != sourceMadou || timeout != 8*time.Second || attempts != 2 {
		t.Fatalf("madou policy = %s %s %d", source, timeout, attempts)
	}
	if source, timeout, attempts := webProviderPreparePolicy("chaoliu"); source != sourceChaoliu || timeout != 6*time.Second || attempts != 1 {
		t.Fatalf("chaoliu policy = %s %s %d", source, timeout, attempts)
	}
	wrapped := fmt.Errorf("取得madou播放清單失敗：%w",
		&playlistHTTPStatusError{status: http.StatusNotFound, err: errors.New("HTTP 404")})
	var statusErr *playlistHTTPStatusError
	if !errors.As(wrapped, &statusErr) || statusErr.status != http.StatusNotFound {
		t.Fatal("playlist 404 not distinguishable for madou retry")
	}
}

// Phase 11: preload prefetch budget is 1MiB / 3s.
func TestPhase11PreloadBudget(t *testing.T) {
	if nativePreloadLimit != 1<<20 || nativePreloadTimeout != 3*time.Second {
		t.Fatalf("preload budget = %d bytes / %s", nativePreloadLimit, nativePreloadTimeout)
	}
}

// Phase 11: refreshing a single-route source that re-issues the identical
// URL errors out instead of replaying the failed route.
func TestPhase11SingleRouteRefreshIdenticalErrors(t *testing.T) {
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	address := "https://only.example.test/ep1.m3u8"
	task := Task{
		DramaID: providerDramaID(sourceDuoduo, "42"), DramaTitle: "fixture", Index: 1,
		Chapter: Chapter{
			ID: providerChapterID(sourceDuoduo, "42", "1"), Source: sourceDuoduo, VideoURL: address,
		},
	}
	choice := nativePlaybackChoice{
		media: []providerMedia{{URL: address, Referer: "https://only.example.test/"}},
		task:  task,
	}
	_, err = engine.nativeRefreshPlaybackAfterFailures(context.Background(), choice)
	if err == nil || !strings.Contains(err.Error(), "同一條") {
		t.Fatalf("identical single-route refresh should error, got %v", err)
	}
}

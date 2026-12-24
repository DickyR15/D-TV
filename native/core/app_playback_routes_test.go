package core

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestHongguoBackupAddressesAndCodecAlternatives(t *testing.T) {
	media, err := selectHongguoAppMedia(map[string]any{"video_list": []any{
		map[string]any{"main_url": "https://media.test/hevc.mp4", "video_meta": map[string]any{"codec_type": "hevc", "definition": "1080p"}},
		map[string]any{
			"main_url":    base64.StdEncoding.EncodeToString([]byte("https://media.test/main.mp4?token=a%2Fb")),
			"backup_url":  "https://backup.test/main.mp4?token=unchanged",
			"backup_urls": []any{"https://backup.test/main.mp4?token=unchanged", "file:///invalid", "https://third.test/main.mp4"},
			"video_meta":  map[string]any{"codec_type": "h264", "definition": "1080p"},
		},
		map[string]any{"main_url": "https://media.test/low.mp4", "video_meta": map[string]any{"codec_type": "h264", "definition": "720p"}},
		map[string]any{"main_url": "https://media.test/unsupported.mp4", "backup_url": "https://backup.test/unsupported.mp4", "video_meta": map[string]any{"codec_type": "bytevc2", "definition": "2160p"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	choices := nativePlaybackChoices(media, 0)
	var addresses []string
	for _, option := range choices.media {
		addresses = append(addresses, option.URL)
	}
	want := []string{
		"https://media.test/main.mp4?token=a%2Fb", "https://backup.test/main.mp4?token=unchanged",
		"https://third.test/main.mp4", "https://media.test/hevc.mp4", "https://media.test/low.mp4",
	}
	if !reflect.DeepEqual(addresses, want) || !reflect.DeepEqual(choices.qualities, []int{1080, 720}) {
		t.Fatalf("wrong fallback order: %+v; qualities=%v", addresses, choices.qualities)
	}
	if selected := nativePlaybackChoices(media, 1080); len(selected.media) != 4 {
		t.Fatal("manual quality must preserve its backup codecs and exclude lower quality")
	}
	if selected := nativePlaybackChoices(media, 720); len(selected.media) != 1 || selected.media[0].Quality != 720 {
		t.Fatal("manual 720p selection changed")
	}
	if selected := nativePlaybackChoices(media, 2160); len(selected.media) != len(want) {
		t.Fatal("an unavailable quality should use the episode's available routes")
	}
}

func TestNativePlaybackChoicesKeepAllQualitiesForEveryProvider(t *testing.T) {
	media := providerMedia{
		URL:     "https://provider.test/360p.m3u8",
		Quality: 360,
		Variants: []providerMedia{
			{URL: "https://provider.test/480p.m3u8", Quality: 480},
			{URL: "https://provider.test/720p.m3u8", Quality: 720},
			{URL: "https://provider.test/1080p.m3u8", Quality: 1080},
			{URL: "https://provider.test/unknown.m3u8"},
		},
	}
	choice := nativePlaybackChoices(media, 0)
	var got []int
	for _, option := range choice.media {
		got = append(got, option.Quality)
	}
	if !reflect.DeepEqual(got, []int{1080, 720, 480, 360, 0}) {
		t.Fatalf("playback qualities=%v, want [1080 720 480 360 0]", got)
	}
	if !reflect.DeepEqual(choice.qualities, []int{1080, 720, 480, 360}) {
		t.Fatalf("quality menu=%v, want [1080 720 480 360]", choice.qualities)
	}
	if selected := nativePlaybackChoices(media, 480); len(selected.media) != 1 || selected.media[0].Quality != 480 {
		t.Fatalf("a saved 480p preference should select 480p, got %+v", selected.media)
	}
	if selected := nativePlaybackChoices(media, 720); len(selected.media) != 1 || selected.media[0].Quality != 720 {
		t.Fatalf("manual 720p selection was not preserved: %+v", selected.media)
	}
}

func TestNativePlaybackChoicesInferQualityFromDirectProviderURLs(t *testing.T) {
	choice := nativePlaybackChoices(providerMedia{
		URL: "https://cdn.test/360p/video.mp4",
		Variants: []providerMedia{
			{URL: "https://cdn.test/480p/video.mp4"},
			{URL: "https://cdn.test/720p/video.mp4"},
			{URL: "https://cdn.test/video_1080p.mp4"},
			{URL: "https://cdn.test/adaptive/video.mp4"},
		},
	}, 0)
	var got []int
	for _, option := range choice.media {
		got = append(got, option.Quality)
	}
	if !reflect.DeepEqual(got, []int{1080, 720, 480, 360, 0}) {
		t.Fatalf("direct URL qualities=%v, want [1080 720 480 360 0]", got)
	}
	if !reflect.DeepEqual(choice.qualities, []int{1080, 720, 480, 360}) {
		t.Fatalf("direct URL quality menu=%v, want [1080 720 480 360]", choice.qualities)
	}
}

func TestNativePlaybackRefreshRetainsAllRoutes(t *testing.T) {
	primary := []providerMedia{
		{URL: "https://fresh.test/480p.m3u8", Quality: 480},
		{URL: "https://fresh.test/1080p.m3u8", Quality: 1080},
	}
	fallback := []providerMedia{
		{URL: "https://old.test/360p.m3u8", Quality: 360},
		{URL: "https://old.test/720p.m3u8", Quality: 720},
	}
	merged := nativeMergePlaybackRoutes(primary, fallback)
	if len(merged) != 4 || merged[0].Quality != 480 || merged[1].Quality != 1080 || merged[2].Quality != 360 || merged[3].Quality != 720 {
		t.Fatalf("refreshed routes lost quality variants: %+v", merged)
	}
	qualities := nativeMergePlaybackQualities([]int{480, 1080}, []int{360, 720})
	if !reflect.DeepEqual(qualities, []int{1080, 720, 480, 360}) {
		t.Fatalf("refreshed quality menu=%v, want [1080 720 480 360]", qualities)
	}
}

func TestNativeInitialPlaybackChoiceKeepsProviderPreferredRoute(t *testing.T) {
	media := providerMedia{
		URL:     "https://provider-first.test/episode.mp4",
		Quality: 1080,
		Variants: []providerMedia{
			{URL: "https://provider-backup.test/episode.mp4", Quality: 1080},
		},
	}
	task := Task{DramaID: "hongguo:fixture", DramaTitle: "startup fixture", Index: 1}
	choice := nativeInitialPlaybackChoice(media, 0, task)
	if len(choice.media) != 2 || choice.media[0].URL != media.URL {
		t.Fatalf("initial playback should retain provider-preferred route first: %+v", choice.media)
	}
	if choice.task.DramaID != task.DramaID || choice.requestedQuality != 0 {
		t.Fatalf("initial playback context was not preserved: %+v", choice)
	}
}

func TestNativePlaybackFallbackPreservesKeysAndReleasesOnlyOldSession(t *testing.T) {
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first := providerMedia{URL: "https://first.test/video.mp4", Referer: "https://first.test/", CENCKey: []byte("0123456789abcdef"), Quality: 1080}
	second := providerMedia{URL: "https://second.test/video.mp4", Referer: "https://second.test/watch", CENCKey: []byte("fedcba9876543210"), Quality: 1080}
	first.Variants = []providerMedia{first, first, second}
	plan, err := engine.nativeOpenPlayback(context.Background(), nativePlaybackChoices(first, 0))
	if err != nil || plan.RouteCount != 2 || plan.Session == "" {
		t.Fatalf("initial playback: %+v, %v", plan, err)
	}
	next, err := engine.nativeNextPlayback(context.Background(), plan.Session)
	if err != nil {
		t.Fatal(err)
	}
	if next.URL == "" || next.Headers["Referer"] != second.Referer || next.Key != "66656463626139383736353433323130" || next.RouteIndex != 1 || next.Session == plan.Session {
		t.Fatalf("alternate route lost its credentials: %+v", next)
	}
	engine.mu.Lock()
	nextChoice := engine.playbacks[next.Session]
	engine.mu.Unlock()
	engine.stream.mu.Lock()
	nextStream := engine.stream.sessions[nextChoice.streamSession]
	engine.stream.mu.Unlock()
	if nextStream == nil {
		t.Fatal("alternate route did not open a stream session")
	}
	foundSecond := false
	nextStream.mu.Lock()
	for _, asset := range nextStream.assets {
		if asset.address == second.URL {
			foundSecond = true
		}
	}
	nextStream.mu.Unlock()
	if !foundSecond {
		t.Fatalf("alternate route opened the wrong source: %+v", nextStream.assets)
	}
	engine.nativeReleasePlayback(plan.Session)
	if _, ok := engine.playbacks[next.Session]; !ok {
		t.Fatal("releasing the old plan removed the new playback")
	}
	if _, err := engine.nativeNextPlayback(context.Background(), next.Session); err == nil {
		t.Fatal("exhausted routes restarted at the beginning")
	}
	engine.nativeReleasePlayback(next.Session)
	if len(engine.playbacks) != 0 {
		t.Fatal("playback choices leaked")
	}
}

func TestNativePlaybackHLSAlternativesAreLazyAndIsolated(t *testing.T) {
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	media := providerMedia{URL: "https://first.test/index.m3u8", Playlist: "#EXTM3U\n#EXT-X-ENDLIST\n", Quality: 1080}
	media.Variants = []providerMedia{{URL: "https://backup.test/index.m3u8", Playlist: "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-ENDLIST\n", Quality: 720}}
	plan, err := engine.nativeOpenPlayback(context.Background(), nativePlaybackChoices(media, 0))
	if err != nil {
		t.Fatal(err)
	}
	defer engine.stream.server.Close()
	if len(engine.stream.sessions) != 1 {
		t.Fatal("unused alternatives opened HLS sessions")
	}
	current, err := engine.nativeNextPlayback(context.Background(), plan.Session)
	if err != nil {
		t.Fatal(err)
	}
	late, err := engine.nativeNextPlayback(context.Background(), plan.Session)
	if err != nil {
		t.Fatal(err)
	}
	engine.nativeReleasePlayback(late.Session)
	engine.nativeReleasePlayback(plan.Session)
	response, err := http.Get(current.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || !strings.Contains(string(body), "#EXT-X-VERSION:3") {
		t.Fatalf("old/late cleanup broke the active HLS session: %s, %v", body, err)
	}
	engine.nativeReleasePlayback(current.Session)
	if len(engine.stream.sessions) != 0 || len(engine.playbacks) != 0 {
		t.Fatal("HLS fallback sessions leaked")
	}
}

func TestNativePlaybackCancellationAndCacheBound(t *testing.T) {
	engine := &nativeEngine{}
	choice := nativePlaybackChoices(providerMedia{URL: "https://example.test/video.mp4"}, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := engine.nativeOpenPlayback(ctx, choice); !errors.Is(err, context.Canceled) || len(engine.playbacks) != 0 {
		t.Fatal("canceled resolution created playback state")
	}
	for i := 0; i < 20; i++ {
		if _, err := engine.nativeOpenPlayback(context.Background(), choice); err != nil {
			t.Fatal(err)
		}
	}
	if len(engine.playbacks) != 8 {
		t.Fatal("abandoned playback choices are not bounded")
	}
	for token := range engine.playbacks {
		engine.nativeReleasePlayback(token)
	}
}

func TestNextNativePlaybackRouteSkipsCoolingCDNHosts(t *testing.T) {
	media := []providerMedia{
		{URL: "https://first.test/0.mp4"},
		{URL: "https://recently-failed.test/1.mp4"},
		{URL: "https://recently-failed.test/2.mp4"},
		{URL: "https://healthy.test/3.mp4"},
	}
	coolingHosts := map[string]bool{
		"https://recently-failed.test/1.mp4": true,
		"https://recently-failed.test/2.mp4": true,
	}
	isCooling := func(address string) bool { return coolingHosts[address] }

	if got := nextNativePlaybackRouteIndex(media, 0, isCooling); got != 3 {
		t.Fatalf("next route index=%d, want healthy host at 3", got)
	}

	// Do not terminate recovery when every remaining route is cooling down;
	// preserve sequential fallback as the last-resort chance to play.
	coolingHosts["https://healthy.test/3.mp4"] = true
	if got := nextNativePlaybackRouteIndex(media, 0, isCooling); got != 1 {
		t.Fatalf("all-cooling fallback index=%d, want original next route 1", got)
	}
	if got := nextNativePlaybackRouteIndex(media, 3, isCooling); got != len(media) {
		t.Fatalf("exhausted route index=%d, want %d", got, len(media))
	}
}

func TestNativePlaybackRefreshSkipsTriedURLsAndKeepsUnusedFallbacks(t *testing.T) {
	previous := nativePlaybackChoice{
		media: []providerMedia{
			{URL: "https://old-a.test/failed-0.mp4", Quality: 1080},
			{URL: "https://old-b.test/failed-1.mp4", Quality: 1080},
			{URL: "https://old-c.test/failed-2.mp4", Quality: 1080},
			{URL: "https://old-good.test/untried.mp4", Quality: 1080},
			{URL: "https://old-backup.test/untried.mp4", Quality: 1080},
		},
		index:            2,
		qualities:        []int{1080, 720},
		task:             Task{DramaID: "hongguo:fixture", DramaTitle: "refresh fixture", Index: 7},
		requestedQuality: 1080,
	}
	fresh := nativePlaybackChoices(providerMedia{
		URL:     "https://fresh-a.test/new.mp4",
		Quality: 1080,
		Variants: []providerMedia{
			{URL: "https://old-a.test/failed-0.mp4", Quality: 1080},
			{URL: "https://fresh-b.test/new.mp4", Quality: 1080},
		},
	}, 1080)
	attempted := previous.media[:previous.index+1]
	fresh.media = nativeExcludeAttemptedPlaybackRoutes(fresh.media, attempted)
	merged := nativeMergeRefreshedPlaybackChoice(previous, fresh, previous.media[previous.index+1:])

	got := make([]string, 0, len(merged.media))
	for _, option := range merged.media {
		got = append(got, option.URL)
	}
	want := []string{
		"https://fresh-a.test/new.mp4",
		"https://fresh-b.test/new.mp4",
		"https://old-good.test/untried.mp4",
		"https://old-backup.test/untried.mp4",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merged routes=%v, want %v", got, want)
	}
	if !reflect.DeepEqual(merged.qualities, []int{1080, 720}) {
		t.Fatalf("merged qualities=%v, want [1080 720]", merged.qualities)
	}
	if merged.index != 0 || !merged.earlyRefreshUsed || merged.requestedQuality != 1080 {
		t.Fatalf("refreshed choice lost state: %+v", merged)
	}
	if merged.task.DramaID != previous.task.DramaID {
		t.Fatalf("refreshed choice lost playback identity: %+v", merged)
	}
}

func TestNativePlaybackRefreshDoesNotDropOldRoutesWhenRefreshAddsNothing(t *testing.T) {
	previous := nativePlaybackChoice{
		media: []providerMedia{
			{URL: "https://old.test/failed.mp4", Quality: 1080},
			{URL: "https://old.test/still-available.mp4", Quality: 1080},
		},
		index:            0,
		qualities:        []int{1080},
		task:             Task{DramaID: "hongguo:fixture"},
		requestedQuality: 1080,
	}
	fresh := nativePlaybackChoices(providerMedia{
		URL:     "https://old.test/failed.mp4",
		Quality: 1080,
	}, 1080)
	fresh.media = nativeExcludeAttemptedPlaybackRoutes(fresh.media, previous.media[:1])
	merged := nativeMergeRefreshedPlaybackChoice(previous, fresh, previous.media[1:])
	if len(merged.media) != 1 || merged.media[0].URL != "https://old.test/still-available.mp4" {
		t.Fatalf("refresh discarded the only untried old route: %+v", merged.media)
	}
}

func TestNativeAdvancePlaybackChoicePreservesCoolingRoutes(t *testing.T) {
	original := nativePlaybackChoice{media: []providerMedia{
		{URL: "https://first.test/0.mp4", Quality: 1080},
		{URL: "https://cool.test/1.mp4", Quality: 1080},
		{URL: "https://cool.test/2.mp4", Quality: 720},
		{URL: "https://healthy.test/3.mp4", Quality: 720},
	}}
	cooling := func(address string) bool { return strings.Contains(address, "cool.test") }
	first := nativeAdvancePlaybackChoice(original, cooling)
	if first.index != 1 || first.media[1].URL != original.media[3].URL {
		t.Fatalf("healthy route was not prioritized: %+v", first)
	}
	if original.media[1].URL != "https://cool.test/1.mp4" {
		t.Fatal("original session was mutated")
	}
	second := nativeAdvancePlaybackChoice(first, cooling)
	third := nativeAdvancePlaybackChoice(second, cooling)
	if second.index != 2 || second.media[2].URL != original.media[1].URL ||
		third.index != 3 || third.media[3].URL != original.media[2].URL {
		t.Fatalf("untried cooling routes were lost: %+v %+v", second, third)
	}
	if exhausted := nativeAdvancePlaybackChoice(third, cooling); exhausted.index != len(original.media) {
		t.Fatal("exhausted route list did not terminate")
	}
}

func TestHongguoAutomaticQualityKeepsHigherRoutesBeforeDowngrade(t *testing.T) {
	choice := nativePlaybackChoice{
		task: Task{DramaID: "hongguo:7710822671759461438"},
		media: []providerMedia{
			{URL: "https://first.test/video.mp4", Quality: 1080},
			{URL: "https://cool.test/video.mp4", Quality: 1080},
			{URL: "https://healthy-high.test/video.mp4", Quality: 1080},
			{URL: "https://healthy-low.test/video.mp4", Quality: 720},
		},
	}
	cooling := func(address string) bool { return strings.Contains(address, "cool.test") }
	first := nativeAdvancePlaybackChoice(choice, cooling)
	if first.index != 1 || first.media[first.index].URL != choice.media[2].URL {
		t.Fatalf("healthy 1080p route was not preferred: %+v", first)
	}
	second := nativeAdvancePlaybackChoice(first, cooling)
	if second.index != 2 || second.media[second.index].Quality != 1080 {
		t.Fatalf("untried 1080p route was skipped: %+v", second)
	}
	third := nativeAdvancePlaybackChoice(second, cooling)
	if third.index != 3 || third.media[third.index].Quality != 720 {
		t.Fatalf("720p should be reached only after 1080p routes: %+v", third)
	}
	if choice.media[1].URL != "https://cool.test/video.mp4" {
		t.Fatal("original session route ordering was mutated")
	}
}

func TestHongguoAutomaticQualityRefreshPreservesHighestAvailable(t *testing.T) {
	previous := nativePlaybackChoice{
		task:      Task{DramaID: "hongguo:7710822671759461438"},
		qualities: []int{1080, 720},
	}
	fresh := nativePlaybackChoice{
		media: []providerMedia{
			{URL: "https://new.test/video.mp4", Quality: 720},
		},
		qualities: []int{720},
	}
	remaining := []providerMedia{
		{URL: "https://old.test/video.mp4", Quality: 1080},
		{URL: "https://other.test/video.mp4", Quality: 720},
	}
	merged := nativeMergeRefreshedPlaybackChoice(previous, fresh, remaining)
	if len(merged.media) != 3 || merged.media[0].Quality != 1080 ||
		merged.media[1].URL != fresh.media[0].URL {
		t.Fatalf("highest available quality was lost across refresh: %+v", merged.media)
	}
}

// Multi-line site sources （楓林網/gimyai) sweep every untried
// same-episode line before the early re-resolve refresh, which
// would return the same lines and reshuffle the sweep.
func TestNativeNextPlaybackMultiLineSweepBeforeRefresh(t *testing.T) {
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	media := providerMedia{
		URL: "https://line1.test/ep10.m3u8", Label: "愛看線路",
		Playlist: "#EXTM3U\n",
	}
	for index := 2; index <= 8; index++ {
		media.Variants = append(media.Variants, providerMedia{
			URL:   fmt.Sprintf("https://line%d.test/ep10.m3u8", index),
			Label: fmt.Sprintf("線路%d", index),
		})
	}
	choice := nativeInitialPlaybackChoice(media, 0,
		Task{DramaID: "maple:fixture", Index: 10})
	plan, err := engine.nativeOpenPlayback(context.Background(), choice)
	if err != nil {
		t.Fatal(err)
	}
	if plan.RouteCount != 8 || plan.RouteLabel != "愛看線路" {
		t.Fatalf("initial plan = %+v", plan)
	}
	// Three failed routes would normally trigger the early
	// refresh; maple must keep advancing through its lines.
	for want := 1; want < 8; want++ {
		plan, err = engine.nativeNextPlayback(
			context.Background(), plan.Session)
		if err != nil {
			t.Fatalf("route %d: %v", want, err)
		}
		if plan.RouteIndex != want || plan.RouteCount != 8 {
			t.Fatalf("route %d plan = %+v", want, plan)
		}
	}
	engine.nativeReleasePlayback(plan.Session)
}

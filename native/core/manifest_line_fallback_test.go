package core

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestKKYSRouteProbeAndPreparePolicy(t *testing.T) {
	if !nativePlaybackRouteProbeEnabled(sourceKKYS) {
		t.Fatal("kkys must be in the route probe whitelist")
	}
	source, timeout, attempts := webProviderPreparePolicy(sourceKKYS)
	if source != sourceKKYS || timeout != 7*time.Second || attempts != 1 {
		t.Fatalf("kkys policy = %q %v %d", source, timeout, attempts)
	}
	// The display name must not select a policy: callers pass the id.
	if source, _, _ := webProviderPreparePolicy("可可影視"); source == sourceKKYS {
		t.Fatal("Chinese display name must not map to the kkys policy")
	}
}

func TestManifestProviderMediaPromotesVariant(t *testing.T) {
	reply := map[string]any{
		"url": "not-a-url",
		"variants": []any{
			map[string]any{"url": "https://cdn.example.com/a/index.m3u8", "label": "線路A", "quality": float64(0)},
			map[string]any{"url": "https://cdn.example.com/b/index.m3u8", "label": "線路B"},
			map[string]any{"url": "https://cdn.example.com/a/index.m3u8", "label": "dup"},
		},
	}
	media, err := manifestProviderMedia(reply, sourceKKYS)
	if err != nil {
		t.Fatal(err)
	}
	if media.URL != "https://cdn.example.com/a/index.m3u8" || media.Label != "線路A" {
		t.Fatalf("primary not promoted: %+v", media)
	}
	if len(media.Variants) != 1 || media.Variants[0].Label != "線路B" {
		t.Fatalf("variants = %+v", media.Variants)
	}
	if _, err := manifestProviderMedia(map[string]any{"url": "x"}, sourceKKYS); err == nil {
		t.Fatal("all-invalid media must fail formally")
	}
}

func TestVerifiedPrimaryNotOvertakenByVariantQuality(t *testing.T) {
	media := providerMedia{
		URL:      "https://cdn.example.com/verified/index.m3u8",
		Playlist: "#EXTM3U\n#EXTINF:4,\nseg.ts\n",
		Quality:  0,
		Variants: []providerMedia{
			{URL: "https://cdn.example.com/claimed/index.m3u8", Quality: 2160},
		},
	}
	choice := nativePlaybackChoices(media, 0)
	if len(choice.media) != 2 || choice.media[0].URL != media.URL {
		t.Fatalf("verified primary must stay first: %+v", choice.media)
	}
	// Without verification, quality order still applies.
	media.Playlist = ""
	choice = nativePlaybackChoices(media, 0)
	if choice.media[0].Quality != 2160 {
		t.Fatalf("unverified primary should yield to quality: %+v", choice.media)
	}
}

type scriptedTransport struct {
	responses []*http.Response
	calls     int
}

func (transport *scriptedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	index := transport.calls
	transport.calls++
	if index >= len(transport.responses) {
		index = len(transport.responses) - 1
	}
	response := transport.responses[index]
	response.Request = req
	if response.Header == nil {
		response.Header = http.Header{}
	}
	response.Body = io.NopCloser(strings.NewReader("body"))
	return response, nil
}

func manifestTestTransport(base http.RoundTripper, source string, waits *[]time.Duration) *manifestFetchTransport {
	return &manifestFetchTransport{
		base: base, source: source,
		wait: func(ctx context.Context, delay time.Duration) error {
			*waits = append(*waits, delay)
			return ctx.Err()
		},
	}
}

func TestManifestFetchRetryAfterHonoured(t *testing.T) {
	base := &scriptedTransport{responses: []*http.Response{
		{StatusCode: 429, Header: http.Header{"Retry-After": []string{"3"}}},
		{StatusCode: 200},
	}}
	var waits []time.Duration
	transport := manifestTestTransport(base, sourceJisu, &waits)
	request, _ := http.NewRequest(http.MethodGet, "https://www.jisuzhuiju.com/filter", nil)
	response, err := transport.RoundTrip(request)
	if err != nil || response.StatusCode != 200 || base.calls != 2 {
		t.Fatalf("retry failed: %v %v calls=%d", response, err, base.calls)
	}
	if len(waits) != 1 || waits[0] < 3*time.Second || waits[0] > 3250*time.Millisecond {
		t.Fatalf("waits = %v", waits)
	}
}

func TestManifestFetchRetryLimits(t *testing.T) {
	// Retry-After beyond the cap: no retry, response returned as-is.
	base := &scriptedTransport{responses: []*http.Response{
		{StatusCode: 429, Header: http.Header{"Retry-After": []string{"60"}}},
	}}
	var waits []time.Duration
	transport := manifestTestTransport(base, sourceJisu, &waits)
	request, _ := http.NewRequest(http.MethodGet, "https://www.jisuzhuiju.com/filter", nil)
	response, err := transport.RoundTrip(request)
	if err != nil || response.StatusCode != 429 || base.calls != 1 || len(waits) != 0 {
		t.Fatalf("long Retry-After must not retry: %v %v calls=%d waits=%v", response, err, base.calls, waits)
	}

	// No header: 2s then 5s backoff, at most two retries.
	base = &scriptedTransport{responses: []*http.Response{
		{StatusCode: 503}, {StatusCode: 429}, {StatusCode: 429}, {StatusCode: 200},
	}}
	waits = nil
	transport = manifestTestTransport(base, sourceKKYS, &waits)
	response, err = transport.RoundTrip(request)
	if err != nil || response.StatusCode != 429 || base.calls != 3 {
		t.Fatalf("retry cap failed: %v %v calls=%d", response, err, base.calls)
	}
	if len(waits) != 2 || waits[0] < 2*time.Second || waits[0] > 2500*time.Millisecond ||
		waits[1] < 5*time.Second || waits[1] > 5500*time.Millisecond {
		t.Fatalf("backoff waits = %v", waits)
	}

	// Background/preload: fail fast, never retry.
	base = &scriptedTransport{responses: []*http.Response{{StatusCode: 429}, {StatusCode: 200}}}
	waits = nil
	transport = manifestTestTransport(base, sourceJisu, &waits)
	background := request.WithContext(context.WithValue(request.Context(), backgroundCatalogKey{}, true))
	response, err = transport.RoundTrip(background)
	if err != nil || response.StatusCode != 429 || base.calls != 1 {
		t.Fatalf("background must fail fast: %v %v calls=%d", response, err, base.calls)
	}
}

func TestJisuGateSerializesAndSpaces(t *testing.T) {
	gate := &manifestSourceGate{sem: make(chan struct{}, 1), interval: 60 * time.Millisecond}
	ctx := context.Background()
	release, err := gate.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	done := make(chan struct{})
	go func() {
		defer close(done)
		release2, err := gate.acquire(ctx)
		if err == nil {
			release2()
		}
	}()
	select {
	case <-done:
		t.Fatal("second acquire must wait for the gate")
	case <-time.After(30 * time.Millisecond):
	}
	release()
	<-done
	if elapsed := time.Since(started); elapsed < 55*time.Millisecond {
		t.Fatalf("gate interval not honoured: %v", elapsed)
	}
	if manifestGateFor(sourceKKYS) != nil || manifestGateFor(sourceFourKVM) != nil {
		t.Fatal("only jisuzhuiju is throttled")
	}
}

func TestManifestFiltersCacheHit(t *testing.T) {
	key := sourceJisu + "|1"
	manifestFiltersCache.Store(key, manifestFiltersCacheEntry{
		groups:  []catalogFilterGroup{{ID: "sort", Name: "排序"}},
		expires: time.Now().Add(time.Minute),
	})
	defer manifestFiltersCache.Delete(key)
	downloader := &Downloader{}
	groups, err := downloader.manifestFilters(context.Background(), sourceJisu, "1")
	if err != nil || len(groups) != 1 || groups[0].ID != "sort" {
		t.Fatalf("cache hit failed: %v %v", groups, err)
	}
}

func TestXYKKPresetRegistration(t *testing.T) {
	preset, ok := pureCorePresetByID(sourceXYKK)
	if !ok || preset.Kind != "manifest" || !preset.DefaultEnabled {
		t.Fatalf("xykk preset incomplete: %+v", preset)
	}
	if len(preset.ApprovedDomains) != 1 || preset.ApprovedDomains[0] != "xykk.tv" {
		t.Fatalf("xykk approved domains = %v", preset.ApprovedDomains)
	}
	names := []string{}
	for _, category := range preset.Categories {
		names = append(names, category.Name)
	}
	if strings.Join(names, "/") != "動漫/電影/電視劇/綜藝/短劇" {
		t.Fatalf("xykk categories = %v", names)
	}
	if !isManifestPresetSource(sourceXYKK) || manifestSourceName(sourceXYKK) != "小鴨看看" {
		t.Fatal("xykk manifest identity incomplete")
	}
	if canonicalProviderSource("xykk.tv") != sourceXYKK {
		t.Fatal("xykk canonical alias missing")
	}
	keys := manifestFilterKeys(sourceXYKK)
	if !keys["area"] || !keys["sort"] || !keys["year"] || len(keys) != 3 {
		t.Fatalf("xykk filter keys = %v", keys)
	}
	if !nativePrimarySource(sourceXYKK) || !tmdbCastEligibleSource(sourceXYKK) {
		t.Fatal("xykk must be a primary, cast-eligible source")
	}
	// No signing constants in the bundled copy.
	if strings.Contains(xykkPresetScript, "finishMedia") ||
		strings.Contains(xykkPresetScript, "streamLooksAlive") {
		t.Fatal("xykk preset must hand variants to the host, not probe CDNs")
	}
}

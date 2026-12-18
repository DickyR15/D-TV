package core

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"
)

// Live-network verification for manifest preset sources. Gated: set
// DTV_MANIFEST_LIVE=1. Exercises the exact production path (preset
// import, host fetch with limiter/retry transport, playlist
// preparation and variant fallback) against the real sites. Logs
// hosts and line labels only, never signed URLs.
func TestManifestSourcesLive(t *testing.T) {
	if os.Getenv("DTV_MANIFEST_LIVE") != "1" {
		t.Skip("set DTV_MANIFEST_LIVE=1 for live manifest source checks")
	}
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := engine.downloader
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	resolveFirst := func(source, category string, titles int) []providerMedia {
		items, _, err := d.fetchManifestCatalog(ctx, source, 1, category, "", nil)
		if err != nil {
			t.Fatalf("%s catalog: %v", source, err)
		}
		if len(items) == 0 {
			t.Fatalf("%s catalog empty", source)
		}
		t.Logf("%s catalog category=%s items=%d first=%s cover=%v",
			source, category, len(items), items[0].DisplayTitle(), items[0].Cover != "")
		var resolved []providerMedia
		for _, item := range items {
			if len(resolved) >= titles {
				break
			}
			_, chapters, err := d.fetchManifestDetail(ctx, source, item.SourceID)
			if err != nil || len(chapters) == 0 {
				t.Logf("%s detail %s: %v", source, item.DisplayTitle(), err)
				continue
			}
			media, err := d.resolveManifestMedia(ctx, Task{
				DramaID: item.ID, DramaTitle: item.DisplayTitle(), Chapter: chapters[0],
			})
			if err != nil {
				t.Logf("%s resolve %s: %v", source, item.DisplayTitle(), err)
				continue
			}
			host := ""
			if parsed, err := url.Parse(media.URL); err == nil {
				host = parsed.Hostname()
			}
			t.Logf("%s resolved %s label=%q host=%s variants=%d playlist=%v",
				source, item.DisplayTitle(), media.Label, host,
				len(media.Variants), media.Playlist != "")
			resolved = append(resolved, media)
		}
		if len(resolved) == 0 {
			t.Fatalf("%s: no title resolved", source)
		}
		return resolved
	}

	kkys := resolveFirst(sourceKKYS, "1", 3)
	// Deterministic dead-primary failure case: fallback must promote
	// the working variant instead of failing the episode.
	dead := providerMedia{
		URL:      "https://invalid.example.com/dead/index.m3u8",
		Referer:  kkysBaseURL + "/",
		Variants: []providerMedia{kkys[0]},
	}
	prepared, err := d.prepareWebProviderMediaWithFallback(ctx, dead, sourceKKYS, "可可影視")
	if err != nil {
		t.Fatalf("kkys dead-primary fallback: %v", err)
	}
	if prepared.URL == dead.URL || prepared.Playlist == "" {
		t.Fatalf("kkys fallback did not promote variant: host=%s", prepared.URL)
	}
	t.Logf("kkys dead-primary fallback promoted variant label=%q", prepared.Label)

	resolveFirst(sourceJisu, "1", 1)

	// xykk: page beyond 2, search, and two resolved titles.
	items, hasMore, err := d.fetchManifestCatalog(ctx, sourceXYKK, 3, "dm", "", nil)
	if err != nil || len(items) == 0 {
		t.Fatalf("xykk catalog page3: items=%d err=%v", len(items), err)
	}
	t.Logf("xykk dm page3 items=%d hasMore=%v", len(items), hasMore)
	found, _, err := d.fetchManifestCatalog(ctx, sourceXYKK, 1, "", "雪中悍刀行", nil)
	if err != nil || len(found) == 0 {
		t.Fatalf("xykk search: items=%d err=%v", len(found), err)
	}
	t.Logf("xykk search items=%d first=%s", len(found), found[0].DisplayTitle())
	resolveFirst(sourceXYKK, "movies", 2)
}

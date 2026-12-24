package core

import (
	"strings"
	"testing"
)

// Chen #2993: 5lxtv ranking-rail works/posters leaked into
// the catalog/detail — detail cover candidates must be bound
// to the work's own page only （一卡一圖， 寧缺勿錯圖）, and a
// persisted ranking poster must never resurrect.
func Test5lxtvDetailCandidatesBoundOnly(t *testing.T) {
	body := `<html><head><meta property="og:image" ` +
		`content="https://img.example/own-poster.jpg"></head><body>` +
		`<video poster="https://img.example/own-video-poster.jpg"></video>` +
		`<h2>熱門排行</h2>` +
		`<a href="/videos/rank01"><img src="https://img.example/ranking-one.jpg"></a>` +
		`<a href="/videos/rank02"><img src="https://img.example/ranking-two.jpg"></a>` +
		`<aside><img src="https://img.example/sidebar.jpg"></aside>` +
		`</body></html>`
	coverBody := xmorexStripAsideSections(xmorexStripRecommendationSections(body))
	candidates := boundDetailCoverCandidates(body, coverBody,
		"https://5lxtv.com/videos/abc123")
	for _, candidate := range candidates {
		if strings.Contains(candidate, "ranking-") ||
			strings.Contains(candidate, "sidebar") {
			t.Fatalf("ranking/sidebar poster leaked: %v", candidates)
		}
	}
	if len(candidates) == 0 || candidates[0] != "https://img.example/own-poster.jpg" {
		t.Fatalf("candidates = %v, want own og:image first", candidates)
	}
	// No og:image and only rail artwork: no poster at all,
	// never a ranking work's image.
	railOnly := `<html><body><h2>排行榜</h2>` +
		`<a href="/videos/rank01"><img src="https://img.example/ranking-one.jpg"></a>` +
		`</body></html>`
	railBody := xmorexStripAsideSections(xmorexStripRecommendationSections(railOnly))
	if got := boundDetailCoverCandidates(railOnly, railBody,
		"https://5lxtv.com/videos/abc123"); len(got) != 0 {
		t.Fatalf("rail-only candidates = %v, want none", got)
	}
}

func Test5lxtvRankingSectionStripped(t *testing.T) {
	body := `<div class="grid"><a href="/videos/aaa111">甲</a></div>` +
		`<h3>人氣排行</h3><a href="/videos/rank01">排行作品</a>` +
		`<h3>最新上架</h3><a href="/videos/bbb222">乙</a>`
	stripped := xmorexStripRecommendationSections(body)
	if strings.Contains(stripped, "rank01") {
		t.Fatalf("ranking section kept: %s", stripped)
	}
	if !strings.Contains(stripped, "aaa111") || !strings.Contains(stripped, "bbb222") {
		t.Fatalf("grid section cut: %s", stripped)
	}
}

func Test5lxtvStrictPosterIdentity(t *testing.T) {
	drama := nativeDrama{ID: "5lxtv:videos/abc123", Source: source5lxtv}
	if !nativeStrictPosterSource(drama) {
		t.Fatal("5lxtv must be a strict poster source")
	}
	if !nativeStrictPosterID(drama.ID) {
		t.Fatal("5lxtv id must be a strict poster id")
	}
	previous := nativeDrama{
		ID: drama.ID, Source: source5lxtv, SourceID: "videos/abc123",
		Title: "甲", Cover: "https://img.example/ranking-poster.jpg",
		CoverCandidates: []string{"https://img.example/ranking-other.jpg"},
	}
	fresh := nativeDrama{
		ID: drama.ID, Source: source5lxtv, SourceID: "videos/abc123",
		Title: "甲",
	}
	merged := mergeNativeDrama(previous, fresh)
	if merged.Cover != "" || len(merged.CoverCandidates) != 0 {
		t.Fatalf("ranking poster resurrected: %+v", merged)
	}
}

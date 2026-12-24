package core

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// XMOREX 無碼 posters still repeated on Chen's device in #2979
// after the exact-string bind: variant spellings of one thumb
// (bucket, resize prefix, scheme, query) are one identity, and
// a stolen fallback candidate must never survive to display.
func xmorexAssertDistinctPosters(t *testing.T, items []Drama) {
	t.Helper()
	primaries := map[string]string{}
	for _, item := range items {
		cover, _ := item.Cover.(string)
		if cover == "" {
			continue
		}
		identity := xmorexCoverIdentity(cover)
		if owner, dup := primaries[identity]; dup && owner != item.SourceID {
			t.Fatalf("poster identity %s shared by %s and %s: %+v",
				identity, owner, item.SourceID, items)
		}
		primaries[identity] = item.SourceID
	}
	for _, item := range items {
		for _, candidate := range item.CoverCandidates {
			if owner, taken := primaries[xmorexCoverIdentity(candidate)]; taken &&
				owner != item.SourceID {
				t.Fatalf("candidate %q of %s is %s's poster: %+v",
					candidate, item.SourceID, owner, items)
			}
		}
	}
}

func TestXMOREXCoverIdentityVariants(t *testing.T) {
	same := []string{
		"https://img.xmorex.com/w_330/media/videos/tmb6/211020/default.jpg",
		"http://img.xmorex.com/media/videos/tmb1/211020/default.jpg?v=2",
		"https://www.xmorex.com/w_660/media/videos/tmb/211020/1.jpg",
	}
	for _, cover := range same {
		if identity := xmorexCoverIdentity(cover); identity != "tmb:211020" {
			t.Fatalf("identity(%q) = %q, want tmb:211020", cover, identity)
		}
	}
	if xmorexCoverIdentity("https://img.xmorex.com/w_330/media/videos/tmb6/211021/default.jpg") == "tmb:211020" {
		t.Fatal("different thumb numbers collapsed")
	}
}

// Cards whose harvested primaries are variant spellings of
// one thumb: the shared identity is batch-rejected for every
// card (#2986 整批拒絕）, a card with its own next candidate
// promotes it, the rest stay empty for detail repair.
func TestXMOREXBindCoversVariantSpellings(t *testing.T) {
	body := `<a href="/video/00000000000000000001" title="甲">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb6/100/default.jpg"></a>` +
		`<a href="/video/00000000000000000002" title="乙">` +
		`<img src="http://img.xmorex.com/media/videos/tmb1/100/default.jpg?v=9">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb2/101/default.jpg"></a>` +
		`<a href="/video/00000000000000000003" title="丙">` +
		`<img src="https://img.xmorex.com/w_660/media/videos/tmb3/100/default.jpg"></a>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	xmorexAssertDistinctPosters(t, items)
	if cover, _ := items[0].Cover.(string); cover != "" {
		t.Fatalf("card 甲 kept batch-shared poster %q, want empty", cover)
	}
	if !strings.Contains(items[1].Cover.(string), "/101/") {
		t.Fatalf("card 乙 poster = %v, want its own /101/", items[1].Cover)
	}
	if cover, _ := items[2].Cover.(string); cover != "" {
		t.Fatalf("card 丙 kept shared poster %q, want empty for repair", cover)
	}
}

// A stolen candidate in either harvest direction is pruned:
// card 1's chunk fallback holds card 2's poster and vice versa.
func TestXMOREXBindCoversStolenCandidatesBothWays(t *testing.T) {
	items := []Drama{
		{SourceID: "00000000000000000001",
			Cover:           "https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg",
			CoverCandidates: []string{"https://img.xmorex.com/media/videos/tmb2/101/default.jpg"}},
		{SourceID: "00000000000000000002",
			Cover:           "https://img.xmorex.com/w_330/media/videos/tmb2/101/default.jpg",
			CoverCandidates: []string{"https://img.xmorex.com/media/videos/tmb1/100/default.jpg"}},
	}
	items = xmorexBindCovers(items, nil)
	xmorexAssertDistinctPosters(t, items)
	for _, item := range items {
		if len(item.CoverCandidates) != 0 {
			t.Fatalf("stolen candidate survived: %+v", item)
		}
	}
}

// Provenance beats order: a chunk-stealing earlier card cannot
// claim a poster the later card harvested inside its own anchor.
func TestXMOREXBoundPosterWinsOverChunkSteal(t *testing.T) {
	// Card 甲's title anchor chunk reaches card 乙's pre-anchor
	// img; 乙 wraps its own poster in its anchor.
	body := `<a href="/video/00000000000000000001">甲標題</a>` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb2/101/default.jpg">` +
		`<a href="/video/00000000000000000002" title="乙">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb2/101/default.jpg"></a>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	xmorexAssertDistinctPosters(t, items)
	if !strings.Contains(items[1].Cover.(string), "/101/") {
		t.Fatalf("card 乙 lost its own poster: %+v", items)
	}
	if cover, _ := items[0].Cover.(string); strings.Contains(cover, "/101/") {
		t.Fatalf("card 甲 displays 乙's poster: %+v", items)
	}
}

// Recommendation rails are excluded by heading structure, in
// either DOM position, without losing the grid.
func TestXMOREXRecommendationRailExcluded(t *testing.T) {
	var grid strings.Builder
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&grid,
			`<div><a href="/video/%020x" title="作品%d">`+
				`<img data-src="https://img.xmorex.com/w_330/media/videos/tmb1/%d/default.jpg" `+
				`src="https://img.xmorex.com/w_330/media/videos/tmb1/999/default.jpg">`+
				`</a></div>`, i+1, i, 100+i)
	}
	rail := `<h2>You May Also Like</h2>` +
		`<a href="/video/00000000000000000064" title="推薦甲">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"></a>` +
		`<a href="/video/00000000000000000001" title="作品0">` +
		`<img src="https://img.xmorex.com/media/videos/tmb9/100/default.jpg"></a>` +
		`<h2>Today's Popular</h2>` +
		`<a href="/video/00000000000000000065" title="推薦乙">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg"></a>`
	for name, body := range map[string]string{
		"rail after grid":  grid.String() + rail,
		"rail before grid": rail + `<h1>無碼</h1>` + grid.String(),
	} {
		items := parseNewSourceCards(sourceXMOREX, body)
		if len(items) != 12 {
			t.Fatalf("%s: items = %d %+v", name, len(items), items)
		}
		xmorexAssertDistinctPosters(t, items)
		for i, item := range items {
			cover, _ := item.Cover.(string)
			// Lazyload data-src is the real per-card poster;
			// the shared src placeholder never wins.
			if want := fmt.Sprintf("/%d/", 100+i); !strings.Contains(cover, want) {
				t.Fatalf("%s: card %d poster = %q, want %s", name, i, cover, want)
			}
		}
	}
}

// A rail heading whose section would swallow a heading-less
// grid must not truncate the catalog.
func TestXMOREXCatalogBodyKeepsGrid(t *testing.T) {
	var body strings.Builder
	body.WriteString(`<h2>Related Videos</h2>`)
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&body, `<a href="/video/%020x" title="作品%d">`+
			`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/%d/default.jpg"></a>`,
			i+1, i, 100+i)
	}
	items := parseNewSourceCards(sourceXMOREX, body.String())
	if len(items) != 12 {
		t.Fatalf("grid swallowed by rail cut: %+v", items)
	}
	xmorexAssertDistinctPosters(t, items)
}

// srcset-only lazyload: the real thumb is harvested and bound
// per card.
func TestXMOREXSrcsetPoster(t *testing.T) {
	body := `<a href="/video/00000000000000000001" title="甲">` +
		`<img srcset="https://img.xmorex.com/w_165/media/videos/tmb1/100/default.jpg 165w, ` +
		`https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg 330w"></a>` +
		`<a href="/video/00000000000000000002" title="乙">` +
		`<img srcset="https://img.xmorex.com/w_165/media/videos/tmb1/101/default.jpg 165w, ` +
		`https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg 330w"></a>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	xmorexAssertDistinctPosters(t, items)
	if !strings.Contains(items[0].Cover.(string), "/100/") ||
		!strings.Contains(items[1].Cover.(string), "/101/") {
		t.Fatalf("srcset posters misbound: %+v", items)
	}
}

// Detail cover repair must not refill from the recommendation
// rail: candidates come from the pre-rail region only.
func TestXMOREXDetailCoverExcludesRail(t *testing.T) {
	body := `<html><head><meta property="og:image" ` +
		`content="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"></head>` +
		`<body><h1>作品</h1><h2>Related Videos</h2>` +
		`<a href="/video/00000000000000000064">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/200/default.jpg"></a>` +
		`</body></html>`
	candidates := extraAdultDetailCoverCandidates(
		xmorexStripRecommendationSections(body),
		"https://tw.xmorex.com/video/00000000000000000001", sourceXMOREX)
	for _, candidate := range candidates {
		if strings.Contains(candidate, "/200/") {
			t.Fatalf("rail poster in detail candidates: %v", candidates)
		}
	}
	if len(candidates) == 0 || !strings.Contains(candidates[0], "/100/") {
		t.Fatalf("detail candidates = %v, want og:image /100/ first", candidates)
	}
}

// Category cache keys stay distinct per top category and the
// deleted 無碼流出 selection lands on 無碼， never a shared key.
func TestXMOREXCatalogCacheKeysDistinct(t *testing.T) {
	keys := map[string]string{}
	for _, category := range []string{"recent", "uncensored", "amateur"} {
		key := nativeCatalogKey(sourceXMOREX, category)
		if owner, dup := keys[key]; dup {
			t.Fatalf("cache key %q shared by %s and %s", key, owner, category)
		}
		keys[key] = category
	}
	if nativeCatalogKey(sourceXMOREX, "無碼流出") !=
		nativeCatalogKey(sourceXMOREX, "uncensored") {
		t.Fatal("retired 無碼流出 must share the 無碼 cache entry only")
	}
}

// #2985: variant spellings beyond tmbN/default.jpg are one
// identity — thumb dir, tmb-less media path, filename-carried
// id, host shard, resize segment, size suffix, extension.
func TestXMOREXCoverIdentityVariants2985(t *testing.T) {
	for _, cover := range []string{
		"https://img2.xmorex.com/w_330/media/videos/tmb6/211020/default.jpg",
		"https://img.xmorex.com/thumb/211020/1.webp",
		"https://cdn3.xmorex.com/media/videos/211020/default.jpg?v=1",
		"https://img.xmorex.com/posters/thumb_211020.jpg",
		"https://img.xmorex.com/previews/211020/cover.png",
	} {
		if identity := xmorexCoverIdentity(cover); identity != "tmb:211020" {
			t.Fatalf("identity(%q) = %q, want tmb:211020", cover, identity)
		}
	}
	a := xmorexCoverIdentity("https://img1.xmorex.com/w_330/uploads/abc_330x200.jpg")
	b := xmorexCoverIdentity("http://img2.xmorex.com/660x400/uploads/abc.webp?x=1")
	if a != b {
		t.Fatalf("non-thumb variants differ: %q vs %q", a, b)
	}
}

// #2985 root cause: img outside (before) the anchor — the chunk
// fallback stole the next card's poster, shifting every card by
// one with unique identities binding could not see. Strict
// provenance leaves such cards empty for detail repair.
func TestXMOREXImgOutsideAnchorNeverStealsNext(t *testing.T) {
	body := `<div><img src="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg">` +
		`<a href="/video/00000000000000000001">甲標題</a></div>` +
		`<div><img src="https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg">` +
		`<a href="/video/00000000000000000002">乙標題</a></div>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	for i, want := range []string{"甲標題", "乙標題"} {
		if items[i].Title != want {
			t.Fatalf("card %d title = %q, want %q", i, items[i].Title, want)
		}
		if cover, _ := items[i].Cover.(string); cover != "" {
			t.Fatalf("card %d cover = %q, want empty (unprovable), never neighbour's", i, cover)
		}
		if len(items[i].CoverCandidates) != 0 {
			t.Fatalf("card %d candidates = %v, want none", i, items[i].CoverCandidates)
		}
	}
}

// Title-anchor text binds to its own work; the next card's
// heading (before its anchor) is never stolen as title.
func TestXMOREXTitleNeverStolenFromNextCard(t *testing.T) {
	body := `<a href="/video/00000000000000000001">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"></a>` +
		`<h3>乙標題</h3>` +
		`<a href="/video/00000000000000000002">乙標題</a>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 2 || items[0].Title == "乙標題" {
		t.Fatalf("title stolen: %+v", items)
	}
	if items[1].Title != "乙標題" {
		t.Fatalf("card 乙 title = %q", items[1].Title)
	}
}

// Sidebar rail without a heading: aside cards are not catalog.
func TestXMOREXAsideRailExcluded(t *testing.T) {
	var grid strings.Builder
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&grid,
			`<div><a href="/video/%020x" title="作品%d">`+
				`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/%d/default.jpg">`+
				`</a></div>`, i+1, i, 100+i)
	}
	body := grid.String() + `<aside><a href="/video/00000000000000000064" title="側欄">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"></a></aside>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 12 {
		t.Fatalf("items = %d %+v", len(items), items)
	}
	xmorexAssertDistinctPosters(t, items)
}

// Non-thumbnail images inside the anchor (ad/avatar) never
// become primary/candidate when the real thumb is present.
func TestXMOREXBoundCoversDropsNonThumb(t *testing.T) {
	body := `<a href="/video/00000000000000000001" title="甲">` +
		`<img src="https://img.xmorex.com/ads/banner.jpg">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"></a>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 1 || !strings.Contains(items[0].Cover.(string), "/100/") ||
		len(items[0].CoverCandidates) != 0 {
		t.Fatalf("items = %+v", items)
	}
}

// Detail repair: og:image only, never rail/sidebar posters.
func TestXMOREXDetailCandidatesOgOnly(t *testing.T) {
	body := `<html><head><meta property="og:image" ` +
		`content="https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"></head>` +
		`<body><aside><img src="https://img.xmorex.com/w_330/media/videos/tmb1/200/default.jpg"></aside>` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/201/default.jpg"></body></html>`
	candidates := xmorexDetailCoverCandidates(body,
		xmorexStripAsideSections(body), "https://tw.xmorex.com/video/00000000000000000001")
	if len(candidates) != 1 || !strings.Contains(candidates[0], "/100/") {
		t.Fatalf("candidates = %v, want og /100/ only", candidates)
	}
}

// Persisted-cache resurrection: fresh empty/authoritative cover
// never refills the previous wrong/shared poster or candidates.
func TestXMOREXMergeNeverResurrectsOldCover(t *testing.T) {
	previous := nativeDrama{ID: "xmorex:00000000000000000001", Source: sourceXMOREX,
		SourceID: "00000000000000000001", Title: "甲",
		Cover:           "https://img.xmorex.com/w_330/media/videos/tmb1/999/default.jpg",
		CoverCandidates: []string{"https://img.xmorex.com/w_330/media/videos/tmb1/998/default.jpg"}}
	fresh := nativeDrama{ID: previous.ID, Source: sourceXMOREX,
		SourceID: previous.SourceID, Title: "甲"}
	merged := mergeNativeDrama(previous, fresh)
	if merged.Cover != "" || len(merged.CoverCandidates) != 0 {
		t.Fatalf("old cover resurrected: %+v", merged)
	}
	fresh.Cover = "https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"
	merged = mergeNativeDrama(previous, fresh)
	if !strings.Contains(merged.Cover, "/100/") || len(merged.CoverCandidates) != 0 {
		t.Fatalf("fresh cover not authoritative: %+v", merged)
	}
}

// Cross-page: page 2 reusing page 1's poster identity (variant
// spelling) is bound across the merged catalog.
func TestXMOREXCrossPageBind(t *testing.T) {
	page1 := []nativeDrama{{ID: "xmorex:00000000000000000001", Source: sourceXMOREX,
		SourceID: "00000000000000000001",
		Cover:    "https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"}}
	page2 := []nativeDrama{
		{ID: "xmorex:00000000000000000002", Source: sourceXMOREX,
			SourceID: "00000000000000000002",
			Cover:    "https://img2.xmorex.com/thumb/100/1.webp",
			CoverCandidates: []string{
				"https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg"}},
		{ID: "xmorex:00000000000000000003", Source: sourceXMOREX,
			SourceID: "00000000000000000003",
			Cover:    "https://img.xmorex.com/media/videos/100/default.jpg"},
	}
	items := mergeNativeCatalog(page1, page2)
	if items[0].Cover != "" {
		t.Fatalf("batch-shared poster kept by page1 card: %+v", items[0])
	}
	if !strings.Contains(items[1].Cover, "/101/") {
		t.Fatalf("page2 card kept page1 poster: %+v", items[1])
	}
	if items[2].Cover != "" {
		t.Fatalf("page2 duplicate not emptied: %+v", items[2])
	}
}

// #2986: a whole 無碼 row showed one ad creative (with ad
// wording) under different FC2 titles while other rows were
// fine. The ad image sat inside each card anchor with a
// per-card variant address; the real thumb was not in the
// anchor. Non-thumbnail artwork must never become a catalog
// poster: those cards stay empty for detail og:image repair.
func TestXMOREXAdRowNeverBecomesPoster(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 4; i++ {
		fmt.Fprintf(&body,
			`<div><a href="/video/%020x" title="FC2-PPV-%d">`+
				`<img src="https://ads%d.example.net/banner/creative-%d.jpg?click=%d">`+
				`</a></div>`, i+1, 1000+i, i, i, i)
	}
	// A normal row with the site thumbnail shape.
	for i := 0; i < 2; i++ {
		fmt.Fprintf(&body,
			`<div><a href="/video/%020x" title="作品%d">`+
				`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/%d/default.jpg">`+
				`</a></div>`, 10+i, i, 200+i)
	}
	items := parseNewSourceCards(sourceXMOREX, body.String())
	if len(items) != 6 {
		t.Fatalf("items = %+v", items)
	}
	for i := 0; i < 4; i++ {
		if cover, _ := items[i].Cover.(string); cover != "" {
			t.Fatalf("ad-row card %d cover = %q, want empty for og:image repair", i, cover)
		}
		if len(items[i].CoverCandidates) != 0 {
			t.Fatalf("ad-row card %d candidates = %v, want none", i, items[i].CoverCandidates)
		}
	}
	xmorexAssertDistinctPosters(t, items)
}

// #2986 canonical variants: rotating ad-CDN host, token path
// segment, transform segment spellings and filename variant
// suffixes are one identity, so batch rejection can see the
// shared creative however it is spelled.
func TestXMOREXCoverIdentityAdVariants2986(t *testing.T) {
	same := []string{
		"https://ads1.example.net/banner/creative.jpg",
		"https://cdn9.other.example/banner/creative.webp?click=7",
		"https://ads2.example.net/w330h440/banner/creative-large.jpg",
		"https://ads3.example.net/fit-in/330x440/banner/creative_q80.png",
		"https://ads4.example.net/0123456789abcdef0123456789abcdef/banner/creative.jpg",
		"https://ads5.example.net/banner/creative-0123abcd.jpg",
	}
	want := xmorexCoverIdentity(same[0])
	for _, cover := range same {
		if identity := xmorexCoverIdentity(cover); identity != want {
			t.Fatalf("identity(%q) = %q, want %q", cover, identity, want)
		}
	}
	if xmorexCoverIdentity("https://img.xmorex.com/thumbnails/211020/1.jpg") != "tmb:211020" {
		t.Fatal("thumbnails/<id> shape not a thumb identity")
	}
}

// #2986 stale fallback: persisted FallbackCover /
// ProviderFallbackCover (where the shared ad creative
// survived) never carry into a fresh XMOREX row, and a saved
// repair address is never reused for XMOREX/GetAV.
func TestXMOREXStaleFallbackNeverResurrects2986(t *testing.T) {
	previous := nativeDrama{ID: "xmorex:00000000000000000001", Source: sourceXMOREX,
		SourceID: "00000000000000000001", Title: "甲",
		Cover:                 "https://ads.example/banner/creative.jpg",
		FallbackCover:         "https://ads.example/banner/creative.jpg",
		ProviderFallbackCover: "https://ads.example/banner/creative.jpg"}
	fresh := nativeDrama{ID: previous.ID, Source: sourceXMOREX,
		SourceID: previous.SourceID, Title: "甲",
		Cover: "https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg"}
	merged := mergeNativeDrama(previous, fresh)
	if merged.FallbackCover != "" || merged.ProviderFallbackCover != "" {
		t.Fatalf("stale fallback resurrected: %+v", merged)
	}
	cache := &nativeCoverCache{repairs: map[string]*nativeCoverRepair{}}
	for _, id := range []string{"xmorex:00000000000000000001", "getav:zh-TW/videos/fc2-ppv-1"} {
		cache.repairs[id] = &nativeCoverRepair{
			done: make(chan struct{}), retryAt: time.Now().Add(time.Hour),
			providerAddress: "https://ads.example/banner/creative.jpg",
			address:         "https://ads.example/banner/creative.jpg",
		}
		if provider, external := cache.cachedRepair(id); provider != "" || external != "" {
			t.Fatalf("cachedRepair(%q) = %q/%q, want empty", id, provider, external)
		}
	}
}

// Query-named site-hosted covers (GetAV 無碼， Chen iOS
// 2026-12-23): one extensionless endpoint path, the image
// named in the query under an arbitrary parameter name.
// Distinct naming values are distinct posters; signing/
// sizing variants of one named image still collide, and a
// file-path cover's query never separates variants.
func TestCoverIdentityQueryNamedEndpoint(t *testing.T) {
	a := xmorexCoverIdentity("https://getav.net/cover?f=alpha")
	b := xmorexCoverIdentity("https://getav.net/cover?f=beta")
	if a == b {
		t.Fatalf("query-named covers collide: %q", a)
	}
	c := xmorexCoverIdentity("https://getav.net/cover?f=alpha&w=320&token=one")
	if a != c {
		t.Fatalf("sized/signed variant differs: %q vs %q", a, c)
	}
	d := xmorexCoverIdentity("https://img.example/ad.jpg?click=7")
	e := xmorexCoverIdentity("https://img.example/ad.jpg?click=8")
	if d != e {
		t.Fatalf("file-path query variants differ: %q vs %q", d, e)
	}
}

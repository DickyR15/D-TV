package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Known-alias table: exact alias only, TV-scoped 訊號， and a
// title merely containing an alias never rewrites.
func TestKnownTitleCorrection(t *testing.T) {
	cases := []struct{ title, category, want string }{
		{"訊號2", "電視劇", "信號2"},
		{"第二個訊號", "韓劇", "信號2"},
		{"第二個信號", "電視劇", "信號2"},
		{"第二个信号", "电视剧", "信號2"},
		{"訊號", "電視劇", "信號"},
		{"訊號", "電影", ""},   // ambiguous outside TV
		{"訊號", "", ""},     // no category evidence
		{"信號2", "電視劇", ""}, // already canonical
		{"訊號2外傳", "電視劇", ""},
		{"鬼訊號2", "電影", ""},
		{"任何事都為你做", "韓劇", ""},
		{"飢餓遊戲收穫日出", "電影", "飢餓遊戲：黎明收割"},
		{"飢餓遊戲：收穫日出", "電影", "飢餓遊戲：黎明收割"},
	}
	for _, tc := range cases {
		if got := knownTitleCorrection(tc.title, tc.category); got != tc.want {
			t.Fatalf("knownTitleCorrection(%q,%q) = %q, want %q",
				tc.title, tc.category, got, tc.want)
		}
	}
}

// Catalog normalization corrects the display title and keeps
// the site name traceable; cached rows heal the same way.
func TestApplyTitleCorrectionKeepsOriginal(t *testing.T) {
	drama := nativeNormalize(Drama{
		ID: "ppnix:tv/123", Source: sourcePPNix, SourceID: "tv/123",
		Title: "訊號2", CategoryName: "電視劇",
	})
	if drama.Title != "信號2" || drama.OriginalTitle != "訊號2" {
		t.Fatalf("normalized = %q / original %q", drama.Title, drama.OriginalTitle)
	}
	cached := migrateNativeDrama(nativeDrama{
		ID: "ikanbot:9", Source: sourceIkanBot, SourceID: "9",
		Title: "第二個訊號", Category: "電視劇",
	})
	if cached.Title != "信號2" || cached.OriginalTitle != "第二個訊號" {
		t.Fatalf("cached = %q / original %q", cached.Title, cached.OriginalTitle)
	}
	// Idempotent: a corrected row keeps its original.
	applyTitleCorrection(&cached)
	if cached.Title != "信號2" || cached.OriginalTitle != "第二個訊號" {
		t.Fatalf("reapplied = %q / original %q", cached.Title, cached.OriginalTitle)
	}
	if aliases := titleSearchAliases("信號2"); len(aliases) == 0 {
		t.Fatal("canonical search must offer site-side aliases")
	}
	if aliases := titleSearchAliases("任何事都為你做"); len(aliases) != 0 {
		t.Fatalf("unrelated search aliases = %v", aliases)
	}
}

// External consensus fixtures: 豆瓣 suggest+detail aka proof,
// 維基 redirect to a TV article, TMDB exact zh-TW title.
func titleLookupFakeServers(t *testing.T, doubanDetail string,
	wikiPage string) {
	t.Helper()
	douban := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "subject_suggest") {
				_, _ = io.WriteString(w, `[{"id":"34607563",`+
					`"title":"第二个信号","type":"movie","year":"2026"}]`)
				return
			}
			_, _ = io.WriteString(w, doubanDetail)
		}))
	t.Cleanup(douban.Close)
	wiki := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, wikiPage)
		}))
	t.Cleanup(wiki.Close)
	prevDouban, prevWiki := doubanSuggestBaseOverride, wikipediaAPIBaseOverride
	doubanSuggestBaseOverride, wikipediaAPIBaseOverride = douban.URL, wiki.URL
	t.Cleanup(func() {
		doubanSuggestBaseOverride, wikipediaAPIBaseOverride = prevDouban, prevWiki
	})
	// No TMDB credential: TMDB abstains silently.
	previous := tmdbStagedAPIKeyMaterial
	tmdbStagedAPIKeyMaterial = ""
	t.Cleanup(func() { tmdbStagedAPIKeyMaterial = previous })
}

const doubanSignalDetail = `{"id":34607563,"title":"第二个信号",` +
	`"original_title":"두번째 시그널","year":"2026",` +
	`"aka":["信号2","信号 第二季","第二次信号"]}`

const wikiSignalPage = `{"query":{"pages":[{"title":"信號2","categories":[` +
	`{"title":"Category:2026年韓國電視劇集"}]}]}}`

// 豆瓣 proves 第二个信号 via aka, 維基 proves 信號2 via
// redirect: they fold to different canonicals, so no rename
// from external consensus alone (the known table covers this
// title; here a non-table alias spelling is used to isolate
// the consensus rule).
func TestExternalTitleConsensusDisagreementKeepsTitle(t *testing.T) {
	titleLookupFakeServers(t, doubanSignalDetail, wikiSignalPage)
	downloader := &Downloader{client: &http.Client{}}
	drama := nativeDrama{
		ID: "ppnix:tv/1", Source: sourcePPNix, SourceID: "tv/1",
		Title: "第二次信号", Category: "電視劇", OnlineDate: "2026",
	}
	if got := downloader.resolveExternalTitleCorrection(
		context.Background(), drama); got != "" {
		t.Fatalf("disagreeing sources renamed to %q", got)
	}
}

// Unique 維基 redirect hit alone renames; 豆瓣 abstains when
// its detail does not prove the alias.
func TestExternalTitleWikiUniqueHitRenames(t *testing.T) {
	titleLookupFakeServers(t,
		`{"id":34607563,"title":"无关作品","aka":[]}`, wikiSignalPage)
	downloader := &Downloader{client: &http.Client{}}
	drama := nativeDrama{
		ID: "ikanbot:2", Source: sourceIkanBot, SourceID: "2",
		Title: "第二個信號", Category: "電視劇", OnlineDate: "2026",
	}
	// Known table would also catch this; call the resolver
	// directly to prove the external path.
	if got := downloader.resolveExternalTitleCorrection(
		context.Background(), drama); got != "信號2" {
		t.Fatalf("wiki unique hit = %q, want 信號2", got)
	}
}

// A disambiguation page never renames （訊號 -> 信号消歧義）.
func TestExternalTitleDisambiguationAbstains(t *testing.T) {
	titleLookupFakeServers(t, `{"id":34607563,"title":"无关","aka":[]}`,
		`{"query":{"pages":[{"title":"信号","categories":[`+
			`{"title":"Category:全部消歧義頁面"}]}]}}`)
	downloader := &Downloader{client: &http.Client{}}
	drama := nativeDrama{
		ID: "ppnix:tv/3", Source: sourcePPNix, SourceID: "tv/3",
		Title: "訊號", Category: "電視劇",
	}
	if got := downloader.resolveExternalTitleCorrection(
		context.Background(), drama); got != "" {
		t.Fatalf("disambiguation renamed to %q", got)
	}
}

// Restricted sources never query the external catalogues.
func TestExternalTitleIneligibleSourceSkips(t *testing.T) {
	downloader := &Downloader{client: &http.Client{Transport: roundTripFunc(
		func(*http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("must not be called")
		})}}
	drama := nativeDrama{ID: "jable:x", Source: "jable", Title: "訊號2"}
	if got := downloader.resolveExternalTitleCorrection(
		context.Background(), drama); got != "" {
		t.Fatalf("ineligible source renamed to %q", got)
	}
}

// 韓小圈 duplicate cards: same poster + near-identical title
// (year suffix) collapse; different season / different poster
// keep both.
func TestHanxiaoquanDedupeCards(t *testing.T) {
	poster := "https://img.example.com/poster/trap.jpg"
	items := []Drama{
		{SourceID: "1", Title: "慾望的陷阱", Cover: poster},
		{SourceID: "2", Title: "慾望的陷阱/2026", Cover: poster + "?w=300"},
		{SourceID: "3", Title: "任何事都為你做", Cover: "https://img.example.com/a.jpg"},
		{SourceID: "4", Title: "任何事都為你做", Cover: "https://img.example.com/a.jpg"},
		{SourceID: "5", Title: "我獨自盜墓第一季", Cover: "https://img.example.com/b.jpg"},
		{SourceID: "6", Title: "我獨自盜墓第二季", Cover: "https://img.example.com/b.jpg"},
		// Live shape (2026-12-26): year twin first, plain twin
		// second, different poster CDNs — plain title kept.
		{SourceID: "7", Title: "天賦2026", Cover: "https://cdn-a.example.com/t.webp"},
		{SourceID: "8", Title: "天賦", Cover: "https://cdn-b.example.com/t.jpg"},
		{SourceID: "1", Title: "慾望的陷阱", Cover: poster},
	}
	kept := dedupeHanxiaoquanCards(items)
	var ids []string
	for _, item := range kept {
		ids = append(ids, item.SourceID)
	}
	want := []string{"1", "3", "5", "6", "8"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("kept ids = %v, want %v", ids, want)
	}
	// Cross-page native rows dedupe with the same rule and
	// leave other sources untouched.
	rows := []nativeDrama{
		{ID: "hanxiaoquan:1", Source: sourceHanxiaoquan, SourceID: "1",
			Title: "慾望的陷阱", Cover: poster},
		{ID: "ppnix:tv/1", Source: sourcePPNix, SourceID: "tv/1",
			Title: "慾望的陷阱/2026", Cover: poster},
		{ID: "hanxiaoquan:2", Source: sourceHanxiaoquan, SourceID: "2",
			Title: "慾望的陷阱/2026", Cover: poster},
	}
	if got := dedupeHanxiaoquanNativeRows(rows); len(got) != 2 {
		t.Fatalf("native dedupe kept %d rows, want 2", len(got))
	}
}

// A detail count that loses the catalog budget race still
// lands in the cache from the background tail, so the next
// catalog read heals the card without a detail visit.
func TestCatalogCountBackgroundTailHealsCache(t *testing.T) {
	sourceID := fmt.Sprintf("tv/bg-%d", time.Now().UnixNano())
	items := []Drama{{
		ID: "ppnix:" + sourceID, Source: sourcePPNix, SourceID: sourceID,
		Title: "訊號2", CategoryName: "電視劇",
	}}
	// Cancel the caller immediately: the foreground budget is
	// lost, the background tail must still prove the count.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	enrichCatalogEpisodeCounts(ctx, sourcePPNix, items,
		func(itemCtx context.Context, id string) (int, error) {
			if id != sourceID {
				return 0, fmt.Errorf("unexpected id %s", id)
			}
			return 8, nil
		})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cachedCatalogEpisodeCount(sourcePPNix, sourceID) == 8 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("background tail never cached the episode count")
}

// 豆瓣 suggest labels 第二个信号 type=movie while the detail
// says tv (verified live 2026-12-26): the only exact-title
// poster hit must survive the type mismatch.
func TestDoubanSuggestedPosterTypeMismatchUniqueHit(t *testing.T) {
	body := `[{"id":"34607563","title":"第二个信号","type":"movie",` +
		`"year":"2026","img":"https://img9.doubanio.com/view/photo/` +
		`s_ratio_poster/public/p2937733355.jpg"}]`
	downloader := &Downloader{client: &http.Client{Transport: roundTripFunc(
		func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		})}}
	address, err := downloader.doubanSuggestedPosterAddress(
		context.Background(), nativeDrama{
			ID: "ppnix:tv/1", Source: sourcePPNix, Title: "第二個信號",
			Category: "電視劇", OnlineDate: "2026", Episodes: 8,
		})
	if err != nil {
		t.Fatalf("type-mismatch unique hit rejected: %v", err)
	}
	if !strings.Contains(address, "p2937733355") {
		t.Fatalf("address = %q", address)
	}
}

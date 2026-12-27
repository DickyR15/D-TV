package core

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestHanxiaoquanImageCandidatesHandleLazyAndConfiguredHosts(t *testing.T) {
	fragment := `<div class="video-cover">
		<img src="/loading.gif" data-original="/posters/original.webp"
			data-src="/posters/lazy.jpg"
			data-srcset="/posters/small.jpg 320w, /posters/large.jpg 1200w">
		<img style="background-image:url('/posters/background.jpg')" src="data:image/gif;base64,AAAA">
	</div>`
	got := hanxiaoquanImageCandidates(fragment, "https://mirror.example")
	want := []string{
		"https://mirror.example/posters/original.webp",
		"https://mirror.example/posters/lazy.jpg",
		"https://mirror.example/posters/small.jpg",
		"https://mirror.example/posters/large.jpg",
		"https://mirror.example/posters/background.jpg",
	}
	if len(got) != len(want) {
		t.Fatalf("Hanxiaoquan candidate list = %#v, want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("Hanxiaoquan candidate %d = %q, want %q (%#v)", index, got[index], want[index], got)
		}
	}
}

func TestHanxiaoquanCardAndDetailKeepPosterBackups(t *testing.T) {
	catalog := `<div class="module-item">
		<a href="/hanxiaoquan/123.html" title="測試韓劇" class="module-item-pic">
			<img src="/loading.gif" data-original="/poster/catalog-original.webp" data-src="/poster/catalog-lazy.jpg">
		</a><a href="/hanxiaoquan/123.html" class="module-item-title">測試韓劇</a>
	</div>`
	items := parseHanxiaoquanCards(catalog, "https://mirror.example")
	if len(items) != 1 {
		t.Fatalf("Hanxiaoquan cards = %d, want 1", len(items))
	}
	if items[0].Cover != "https://mirror.example/poster/catalog-original.webp" ||
		len(items[0].CoverCandidates) < 1 ||
		items[0].CoverCandidates[0] != "https://mirror.example/poster/catalog-lazy.jpg" {
		t.Fatalf("Hanxiaoquan catalog poster backups = %#v", items[0])
	}

	detail := `<meta content="/meta/poster.webp" property="og:image">
		<div class="video-cover"><img src="/loading.gif" data-original="/detail/original.jpg" data-src="/detail/lazy.webp"></div>`
	covers := hanxiaoquanDetailCoverCandidates(detail, "https://mirror.example")
	if len(covers) < 3 ||
		covers[0] != "https://mirror.example/meta/poster.webp" ||
		covers[1] != "https://mirror.example/detail/original.jpg" ||
		covers[2] != "https://mirror.example/detail/lazy.webp" {
		t.Fatalf("Hanxiaoquan detail poster candidates = %#v", covers)
	}
	if strings.Contains(strings.Join(covers, "|"), "https://www.jennyhow.com") {
		t.Fatalf("configured host was ignored for relative poster URLs: %#v", covers)
	}
}

func TestHanxiaoquanWrapperBackgroundAndSrcsetPostersAreRetained(t *testing.T) {
	fragment := `<div class="poster" style="background-image:url('/poster/background.webp')"><img data-srcset="/poster/small.jpg 320w, /poster/large.jpg 1200w" src="/loading.gif"></div>`
	got := hanxiaoquanImageCandidates(fragment, "https://mirror.example")
	want := []string{
		"https://mirror.example/poster/small.jpg",
		"https://mirror.example/poster/large.jpg",
		"https://mirror.example/poster/background.webp",
	}
	if len(got) != len(want) {
		t.Fatalf("wrapper poster candidates = %#v, want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("candidate %d = %q, want %q", index, got[index], want[index])
		}
	}
}

func TestHanxiaoquanSelectedCategoryIsPreservedForPosterMatching(t *testing.T) {
	body := `<a href="/hanxiaoquan/123.html" title="韓國動畫測試" class="module-item-pic"><img data-src="/poster.webp"></a>`
	items := parseHanxiaoquanCardsWithCategory(body, "4", "https://mirror.example")
	if len(items) != 1 || items[0].CategoryName != "動漫" {
		t.Fatalf("anime category was not preserved: %#v", items)
	}
	if got := hanxiaoquanCategoryName("2"); got != "電影" {
		t.Fatalf("movie category = %q, want 電影", got)
	}
	if got := hanxiaoquanCategoryName("3"); got != "綜藝" {
		t.Fatalf("variety category = %q, want 綜藝", got)
	}
}

func TestHanxiaoquanNoteMetadata(t *testing.T) {
	if got := hanxiaoquanNoteDate("2026-12-18"); got != "2026-12-18" {
		t.Fatalf("note date = %q", got)
	}
	if got := hanxiaoquanNoteDate("更新至12集"); got != "" {
		t.Fatalf("episode note must not become a date: %q", got)
	}
	if got := hanxiaoquanReleaseStatus("全24集"); got != "finished" {
		t.Fatalf("release status = %q", got)
	}
	if got := hanxiaoquanReleaseStatus("更新至12集"); got != "ongoing" {
		t.Fatalf("release status = %q", got)
	}
	if got := hanxiaoquanReleaseStatus("HD"); got != "" {
		t.Fatalf("unknown status must stay empty: %q", got)
	}
}

// General-source audit 2026-12-19: date-named variety labels and
// same-期 parts must not produce fake or duplicate episode numbers.
// (Live sampling was blocked by the site's browser-verification wall
// on this egress; fixture uses the label shapes seen on other general
// sources, and the playlist markup shape the parser already handles.)
func TestHanxiaoquanPlaylistVarietyLabelsRenumberSequentially(t *testing.T) {
	body := `<div id="playlist1">` +
		`<a title="20260905回顾特辑" href="/play/123-1-1.html">x</a>` +
		`<a title="第1期上" href="/play/123-1-2.html">x</a>` +
		`<a title="第1期下" href="/play/123-1-3.html">x</a>` +
		`<a title="第1期加更" href="/play/123-1-4.html">x</a>` +
		`<a title="第2期上" href="/play/123-1-5.html">x</a>` +
		`</div>`
	_, chapters, err := hanxiaoquanPickPlaylist(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 5 {
		t.Fatalf("chapters = %d, want 5", len(chapters))
	}
	for index, chapter := range chapters {
		if chapter.EpisodeString(0) != string(rune('1'+index)) {
			t.Fatalf("chapter %d number = %s title %q, want sequential",
				index, chapter.EpisodeString(0), chapter.Title)
		}
	}
}

// 韓小圈 translation-variant duplicates (Chen 2026-12-26:
// 熱烈的告別/炙熱的告別同一作品兩卡): different titles, same
// poster file. Same poster identity dedupes; a different
// season, sequel number, category or proven episode count
// always keeps both cards, and a shared placeholder address
// never merges distinct works.
func TestHanxiaoquanDedupeTranslationVariantSamePoster(t *testing.T) {
	poster := "https://img.example.com/upload/vod/20261201-1/farewell.jpg"
	// Exactly two claimants of the poster identity in this
	// batch: the translation twin merges. The season/sequel/
	// count/category guards below run as their own two-claimant
	// batches — three or more claimants would make the poster
	// generic under the batch-identity guard and nothing would
	// merge on it at all.
	items := []Drama{
		{SourceID: "11", Title: "熱烈的告別", Cover: poster,
			CategoryName: "韓劇", TotalEpisode: 12},
		// Same poster on a CDN mirror with a resize query.
		{SourceID: "12", Title: "炙熱的告別",
			Cover:        "https://cdn-mirror.example.com/upload/vod/20261201-1/farewell.jpg?w=300",
			CategoryName: "韓劇", TotalEpisode: 12},
		// Shared placeholder art never merges distinct works.
		{SourceID: "17", Title: "甲劇", CategoryName: "韓劇",
			Cover: "https://img.example.com/static/no-image.jpg"},
		{SourceID: "18", Title: "乙劇", CategoryName: "韓劇",
			Cover: "https://img.example.com/static/no-image.jpg"},
		// Catalog shape before count backfill: counts unknown,
		// same poster still dedupes the translation twin.
		{SourceID: "19", Title: "冬日的信", CategoryName: "韓劇",
			Cover: "https://img.example.com/upload/vod/letter.jpg"},
		{SourceID: "20", Title: "冬天來信", CategoryName: "韓劇",
			CoverCandidates: []string{"https://img.example.com/upload/vod/letter.jpg"}},
	}
	kept := dedupeHanxiaoquanCards(items)
	var ids []string
	for _, item := range kept {
		ids = append(ids, item.SourceID)
	}
	want := []string{"11", "17", "18", "19"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("kept ids = %v, want %v", ids, want)
	}
	// Guard pairs against the same poster: a different season,
	// trailing-number sequel, proven episode count or category
	// always keeps both cards.
	guardPairs := []Drama{
		{SourceID: "13", Title: "熱烈的告別第二季", Cover: poster,
			CategoryName: "韓劇", TotalEpisode: 12},
		{SourceID: "14", Title: "炙熱的告別2", Cover: poster,
			CategoryName: "韓劇", TotalEpisode: 12},
		{SourceID: "15", Title: "燃燒的告別", Cover: poster,
			CategoryName: "韓劇", TotalEpisode: 16},
		{SourceID: "16", Title: "熱情的告別", Cover: poster,
			CategoryName: "電影", TotalEpisode: 1},
	}
	for _, other := range guardPairs {
		pair := []Drama{items[0], other}
		if got := dedupeHanxiaoquanCards(pair); len(got) != 2 {
			t.Fatalf("guard pair with %s kept %d cards, want 2",
				other.SourceID, len(got))
		}
	}
	// The dropped twin's poster address survives as a candidate
	// behind the kept card.
	found := false
	for _, candidate := range kept[0].CoverCandidates {
		if strings.Contains(candidate, "cdn-mirror.example.com") {
			found = true
		}
	}
	if !found {
		t.Fatalf("kept card candidates = %v, want twin mirror kept",
			kept[0].CoverCandidates)
	}
	// Cross-page native rows: same rule with proven counts; a
	// count conflict keeps both seasons. Two-claimant batches,
	// as above.
	row := func(id, title string, episodes int) nativeDrama {
		return nativeDrama{
			ID: "hanxiaoquan:" + id, Source: sourceHanxiaoquan, SourceID: id,
			Title: title, Cover: poster, Category: "韓劇", Episodes: episodes,
		}
	}
	twinRows := []nativeDrama{
		row("11", "熱烈的告別", 12), row("12", "炙熱的告別", 12),
	}
	if got := dedupeHanxiaoquanNativeRows(twinRows); len(got) != 1 {
		t.Fatalf("native twin dedupe kept %d rows, want 1", len(got))
	}
	conflictRows := []nativeDrama{
		row("11", "熱烈的告別", 12), row("15", "燃燒的告別", 16),
	}
	if got := dedupeHanxiaoquanNativeRows(conflictRows); len(got) != 2 {
		t.Fatalf("native count-conflict dedupe kept %d rows, want 2", len(got))
	}
}

// 韓小圈翻譯異名雙卡的真實形狀（2026-12-26 真站：熱烈的告別
// 4665 / 炙熱的告別 4664）：海報是不同 CDN 的不同網址（同一
// 張圖），同海報 identity 合併不了；兩邊詳情的簡介/主演/集數
// 相同，集數補齊抓詳情時證明 fingerprint 後去重。簡介與主演
// 都空的作品不產生 fingerprint，不誤刪不同作。
func TestHanxiaoquanDedupeDetailFingerprint(t *testing.T) {
	detail := Drama{
		Intro: "十年無名的搞笑三人組在解散前夕迎來最後的舞台，" +
			"三人各自面對夢想與現實的抉擇，笑聲背後是告別的勇氣。",
		Tags: []string{"主演：甲演員/乙演員/丙演員", "导演 丁導演"},
	}
	for _, id := range []string{"990011", "990012", "990013"} {
		rememberHanxiaoquanFingerprint(id, detail, 12)
		defer hanxiaoquanDetailFingerprints.Delete(id)
	}
	// Empty metadata never fingerprints.
	if got := hanxiaoquanDetailFingerprint(Drama{}, 12); got != "" {
		t.Fatalf("empty detail fingerprint = %q, want empty", got)
	}
	if got := hanxiaoquanDetailFingerprint(
		Drama{Intro: "簡介"}, 12); got != "" {
		t.Fatalf("thin detail fingerprint = %q, want empty", got)
	}
	// Exactly two fingerprint claimants in the batch: the
	// translation twin merges. The season guard runs as its
	// own two-claimant batch — three claimants would make the
	// fingerprint generic under the batch-identity guard.
	items := []Drama{
		{SourceID: "990011", Title: "熱烈的告別", CategoryName: "韓劇",
			Cover: "https://p.example.com/upload/vod/20261112-1/a.webp"},
		{SourceID: "990012", Title: "炙熱的告別", CategoryName: "韓劇",
			Cover: "https://pic.example.com/upload/vod/2026-11-12/b.jpg"},
		// No proven fingerprint: similar title alone never merges.
		{SourceID: "990014", Title: "燃燒的告別", CategoryName: "韓劇",
			Cover: "https://p.example.com/upload/vod/20261112-1/d.webp"},
	}
	kept := dedupeHanxiaoquanCards(items)
	var ids []string
	for _, item := range kept {
		ids = append(ids, item.SourceID)
	}
	want := []string{"990011", "990014"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("kept ids = %v, want %v", ids, want)
	}
	// Same fingerprint but a different season marker stays.
	seasonPair := []Drama{
		items[0],
		{SourceID: "990013", Title: "熱烈的告別第二季", CategoryName: "韓劇",
			Cover: "https://p.example.com/upload/vod/20261112-1/c.webp"},
	}
	if got := dedupeHanxiaoquanCards(seasonPair); len(got) != 2 {
		t.Fatalf("fingerprint season pair kept %d cards, want 2", len(got))
	}
}

// 韓小圈「韓國動漫」無法載入更多 (Chen device 51969048544):
// weak-metadata fingerprint collapse (the single-page pager
// shape itself is covered by
// TestHanxiaoquanSinglePageCategoryHasNoMore),
// and its legacy works carry weak detail metadata — placeholder
// intro, 导演/主演 未知, one episode. A fingerprint built from
// that shape alone ("|导演未知|1") is identical for every such
// work, so the post-enrich dedupe collapsed a whole page and
// the cross-page merge dropped every distinct page-2 identity.
// Weak metadata must never fingerprint; page 2 must append its
// distinct works.
func TestHanxiaoquanAnimeLoadMoreWeakMetadataKeepsDistinctWorks(t *testing.T) {
	weak := Drama{
		Intro: "暂无简介",
		Tags:  []string{"导演 未知"},
	}
	if got := hanxiaoquanDetailFingerprint(weak, 1); got != "" {
		t.Fatalf("weak detail fingerprint = %q, want empty", got)
	}
	if got := hanxiaoquanDetailFingerprint(Drama{
		Tags: []string{"导演 内详", "主演：甲演員"},
	}, 12); got != "" {
		t.Fatalf("director-placeholder/single-cast fingerprint = %q, want empty", got)
	}
	// Two real cast names with the same count stay a usable
	// identity even without an intro (translation twin shape).
	castOnly := Drama{Tags: []string{"主演：甲演員/乙演員"}}
	if got := hanxiaoquanDetailFingerprint(castOnly, 12); got == "" {
		t.Fatal("two-real-cast fingerprint empty, want proven identity")
	}

	card := func(id, title string) string {
		return fmt.Sprintf(
			`<a href="/hanxiaoquan/%s.html" title="%s" class="module-item-pic">`+
				`<img data-src="https://img.example.com/upload/vod/%s.jpg"></a>`+
				`<div class="module-item-text">2026-12-20</div>`, id, title, id)
	}
	page1 := card("987101", "甲動漫") + card("987102", "乙動漫") +
		card("987103", "丙動漫") +
		`<a href="/hxq/4.html" class="page-number page-previous" title="首页">首页</a>` +
		`<span class="page-number page-current display">1</span>` +
		`<a href="/hxq/4-2.html" class="page-number page-next" title="下一页">下一页</a>` +
		`<a href="/hxq/4-2.html" class="page-number page-next" title="尾页">尾页</a>`
	page2 := card("987201", "丁動漫") + card("987202", "戊動漫") +
		card("987203", "己動漫") + card("987204", "庚動漫") +
		`<a href="/hxq/4.html" class="page-number page-previous" title="首页">首页</a>` +
		`<span class="page-number page-current display">2</span>` +
		`<a href="/hxq/4-3.html" class="page-number page-next" style="display:none;" title="下一页">下一页</a>` +
		`<a href="/hxq/4-2.html" class="page-number page-next" title="尾页">尾页</a>`
	for _, id := range []string{
		"987101", "987102", "987103",
		"987201", "987202", "987203", "987204",
	} {
		defer hanxiaoquanDetailFingerprints.Delete(id)
	}
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/hxq/4.html":
			return sourceFixtureResponse(request, http.StatusOK, page1), nil
		case "/hxq/4-2.html":
			return sourceFixtureResponse(request, http.StatusOK, page2), nil
		default:
			id := strings.TrimSuffix(
				strings.TrimPrefix(request.URL.Path, "/hanxiaoquan/"), ".html")
			body := `<h1 class="page-title">動漫</h1>` +
				`<span class="video-info-itemtitle">剧情</span>` +
				`<div class="video-info-item">暂无简介</div>` +
				`<span class="video-info-itemtitle">导演</span>` +
				`<div class="video-info-item">未知</div>` +
				`<span class="video-info-itemtitle">主演</span>` +
				`<div class="video-info-item">未知</div>` +
				`<div id="playlist1"><a title="第01集" href="/play/` +
				id + `-1-1.html">1</a></div>`
			return sourceFixtureResponse(request, http.StatusOK, body), nil
		}
	})

	first, more, err := d.fetchHanxiaoquanCatalogPage(
		context.Background(), 1, "4", "")
	if err != nil || len(first) != 3 || !more {
		t.Fatalf("anime page1 = %d items more=%v err=%v, want 3/true/nil",
			len(first), more, err)
	}
	second, more, err := d.fetchHanxiaoquanCatalogPage(
		context.Background(), 2, "4", "")
	if err != nil || len(second) != 4 || more {
		t.Fatalf("anime page2 = %d items more=%v err=%v, want 4/false/nil",
			len(second), more, err)
	}
	seen := map[string]bool{}
	for _, item := range first {
		seen[item.SourceID] = true
	}
	distinctNew := 0
	for _, item := range second {
		if !seen[item.SourceID] {
			distinctNew++
		}
	}
	if distinctNew != 4 {
		t.Fatalf("page2 distinct new identities = %d, want 4", distinctNew)
	}
	rows := make([]nativeDrama, 0, len(first))
	for _, item := range first {
		rows = append(rows, nativeNormalize(item))
	}
	secondRows := make([]nativeDrama, 0, len(second))
	for _, item := range second {
		secondRows = append(secondRows, nativeNormalize(item))
	}
	if merged := mergeNativeCatalog(rows, secondRows); len(merged) != 7 {
		t.Fatalf("merged anime catalog = %d rows, want 7 distinct works",
			len(merged))
	}
}

// A pager-proven next page that parses to zero cards is a
// shape failure, not the end of the catalog: it must surface
// as a retryable error instead of silently declaring no more.
func TestHanxiaoquanEmptyNextPageIsFormalError(t *testing.T) {
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		return sourceFixtureResponse(request, http.StatusOK,
			`<html><body>请稍候</body></html>`), nil
	})
	items, more, err := d.fetchHanxiaoquanCatalogPage(
		context.Background(), 2, "4", "")
	if err == nil || len(items) != 0 || more {
		t.Fatalf("empty page2 = %d items more=%v err=%v, want formal error",
			len(items), more, err)
	}
}

// Batch-identity guard: a poster identity or detail
// fingerprint claimed by three or more distinct SourceIDs in
// one dedupe batch is generic site filler, never proof two
// claimants are the same work — merging on it collapsed whole
// 韓國動漫 pages. Exactly two claimants is the
// translation-variant twin shape and still merges. The title
// signal is unaffected by a generic poster/fingerprint.
func TestHanxiaoquanDedupeBatchGenericIdentityGuard(t *testing.T) {
	genericPoster := "https://img.example.com/upload/vod/generic.jpg"
	card := func(id, title, cover string) Drama {
		return Drama{SourceID: id, Title: title, Cover: cover,
			CategoryName: "動漫", TotalEpisode: 1}
	}

	// Three distinct works sharing one poster identity: all kept.
	posterBatch := []Drama{
		card("990021", "甲動漫", genericPoster),
		card("990022", "乙動漫", genericPoster),
		card("990023", "丙動漫",
			"https://cdn.example.com/upload/vod/generic.jpg?w=300"),
	}
	if kept := dedupeHanxiaoquanCards(posterBatch); len(kept) != 3 {
		t.Fatalf("generic-poster batch kept %d cards, want 3", len(kept))
	}
	// Cross-page native rows: four claimants, all kept.
	var rows []nativeDrama
	for _, item := range append(posterBatch,
		card("990024", "丁動漫", genericPoster)) {
		rows = append(rows, nativeDrama{
			ID: "hanxiaoquan:" + item.SourceID, Source: sourceHanxiaoquan,
			SourceID: item.SourceID, Title: item.Title,
			Cover: genericPoster, Category: "動漫", Episodes: 1,
		})
	}
	if kept := dedupeHanxiaoquanNativeRows(rows); len(kept) != 4 {
		t.Fatalf("generic-poster native batch kept %d rows, want 4", len(kept))
	}
	// Exactly two poster claimants: the twin still merges.
	twinBatch := []Drama{
		card("990025", "熱烈的告別", genericPoster),
		card("990026", "炙熱的告別", genericPoster),
	}
	if kept := dedupeHanxiaoquanCards(twinBatch); len(kept) != 1 {
		t.Fatalf("two-claimant poster twin kept %d cards, want 1", len(kept))
	}
	// A generic poster does not block the title signal: the
	// same-title double import still collapses, the distinct
	// third claimant stays.
	titleBatch := []Drama{
		card("990027", "甲動漫", genericPoster),
		card("990028", "甲動漫", genericPoster),
		card("990029", "乙動漫", genericPoster),
	}
	if kept := dedupeHanxiaoquanCards(titleBatch); len(kept) != 2 {
		t.Fatalf("generic-poster title batch kept %d cards, want 2", len(kept))
	}

	// Fingerprints: three claimants of one proven fingerprint
	// are generic boilerplate; exactly two still merge.
	detail := Drama{
		Intro: "這是一段被許多舊作品共用的制式簡介文字，" +
			"內容足夠長到通過強身分門檻，卻不屬於任何一部特定作品。",
		Tags: []string{"主演：甲演員/乙演員"},
	}
	for _, id := range []string{
		"990031", "990032", "990033", "990034", "990035",
	} {
		rememberHanxiaoquanFingerprint(id, detail, 1)
		defer hanxiaoquanDetailFingerprints.Delete(id)
	}
	fingerprintBatch := []Drama{
		card("990031", "甲動漫", "https://img.example.com/a.jpg"),
		card("990032", "乙動漫", "https://img.example.com/b.jpg"),
		card("990033", "丙動漫", "https://img.example.com/c.jpg"),
	}
	if kept := dedupeHanxiaoquanCards(fingerprintBatch); len(kept) != 3 {
		t.Fatalf("generic-fingerprint batch kept %d cards, want 3", len(kept))
	}
	fingerprintTwin := []Drama{
		card("990034", "熱烈的告別", "https://img.example.com/d.jpg"),
		card("990035", "炙熱的告別", "https://img.example.com/e.jpg"),
	}
	if kept := dedupeHanxiaoquanCards(fingerprintTwin); len(kept) != 1 {
		t.Fatalf("two-claimant fingerprint twin kept %d cards, want 1",
			len(kept))
	}
}

// Real pager shape (live 2026-12-27): 韓國動漫 is ONE page of
// 29 works. Its pager renders page-current 1, a HIDDEN
// 下一页 anchor to /hxq/4-2.html and 尾页 back to /hxq/4.html;
// requesting page 2 serves page 1 again. Counting the hidden
// href as a next page invented page 2 (then 3, 4, ... via the
// count fallback), so 載入更多 re-fetched the same 29 works
// forever (Chen +1686..+1689). A visible 下一页/尾页 (最新韓劇:
// 36 cards, visible /hxq/1-2.html, 尾页 /hxq/1-60.html) is the
// only proof of more.
func TestHanxiaoquanSinglePageCategoryHasNoMore(t *testing.T) {
	single := `<a href="/hxq/4.html" class="page-number page-previous" title="首页">首页</a>` +
		`<a href="/hxq/4-0.html" class="page-number page-previous" style="display:none;" title="上一页">上一页</a>` +
		`<span class="page-number page-current display">1</span>` +
		`<a href="/hxq/4-2.html" class="page-number page-next" style="display:none;" title="下一页">下一页</a>` +
		`<a href="/hxq/4.html" class="page-number page-next" title="尾页">尾页</a>`
	if hanxiaoquanPagerHasMore(single, "4", 1, 29) {
		t.Fatal("single-page 韓國動漫 pager reported more works")
	}
	// Out-of-range page clamped back to page 1: terminal.
	if hanxiaoquanPagerHasMore(single, "4", 2, 29) {
		t.Fatal("clamped page 2 reported more works")
	}
	multi := `<span class="page-number page-current display">1</span>` +
		`<a href="/hxq/1-2.html" class="page-number page-next" title="下一页">下一页</a>` +
		`<a href="/hxq/1-60.html" class="page-number page-next" title="尾页">尾页</a>`
	if !hanxiaoquanPagerHasMore(multi, "1", 1, 36) {
		t.Fatal("visible next page not reported as more")
	}
	// No pager markup: only a full page suggests more.
	if hanxiaoquanPagerHasMore("<html></html>", "4", 1, 29) {
		t.Fatal("29 cards without pager reported more (page size is 36)")
	}
	if !hanxiaoquanPagerHasMore("<html></html>", "4", 1, 36) {
		t.Fatal("full page without pager should suggest more")
	}
}

// Chen iOS +1689: 我獨自盜墓 （動漫） beside 我獨自盜墓動漫
// （韓劇）, same poster, both 共8集 — one work double-imported
// with a genre suffix on one title and the other category's
// label on its row. Title core + same poster merges across
// the category label; same title core with different art
// across categories stays two works.
func TestHanxiaoquanGenreSuffixTwinAcrossCategories(t *testing.T) {
	poster := "https://img.example.com/upload/vod/20260701-1/tomb.jpg"
	twins := []Drama{
		{SourceID: "4550", Title: "我獨自盜墓", Cover: poster,
			CategoryName: "動漫", TotalEpisode: 8},
		{SourceID: "4568", Title: "我獨自盜墓動漫", Cover: poster,
			CategoryName: "韓劇", TotalEpisode: 8},
	}
	if kept := dedupeHanxiaoquanCards(twins); len(kept) != 1 ||
		kept[0].Title != "我獨自盜墓" {
		t.Fatalf("genre-suffix twins kept %d (%v), want the plain title only",
			len(kept), kept)
	}
	distinct := []Drama{
		{SourceID: "4550", Title: "我獨自盜墓", Cover: poster,
			CategoryName: "動漫", TotalEpisode: 8},
		{SourceID: "4569", Title: "我獨自盜墓電影", Cover: "https://img.example.com/upload/vod/other.jpg",
			CategoryName: "電影", TotalEpisode: 1},
	}
	if kept := dedupeHanxiaoquanCards(distinct); len(kept) != 2 {
		t.Fatalf("same-core different-art cross-category kept %d, want 2", len(kept))
	}
	// Native cross-page rows (the persisted catalog shape).
	rows := []nativeDrama{
		{ID: "hanxiaoquan:4550", Source: sourceHanxiaoquan, SourceID: "4550",
			Title: "我獨自盜墓", Cover: poster, Category: "動漫", Episodes: 8},
		{ID: "hanxiaoquan:4568", Source: sourceHanxiaoquan, SourceID: "4568",
			Title: "我獨自盜墓動漫", Cover: poster, Category: "韓劇", Episodes: 8},
	}
	if kept := dedupeHanxiaoquanNativeRows(rows); len(kept) != 1 {
		t.Fatalf("native genre-suffix twins kept %d, want 1", len(kept))
	}
}

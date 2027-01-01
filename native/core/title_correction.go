package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 片名校正 (Chen 2026-12-26): site titles sometimes use a wrong
// or alias name （訊號2 / 第二個訊號 for 《信號2》). Correction is
// evidence-only, never fuzzy:
//   - a small known-alias table with a cited source, applied
//     instantly in the catalog, or
//   - a 豆瓣 / TMDB / 維基 exact-or-alias unique hit resolved at
//     detail time (one title, bounded, cached); ambiguity or
//     disagreement between sources leaves the title untouched.
// The site's original name is kept in OriginalTitle so detail
// and search stay traceable to what the site calls the work.
// Catalog cards are never queried one by one against the three
// external catalogues (a page would mean ~72 requests and
// 豆瓣 rate-limits); a detail-proven correction is remembered
// and heals the catalog card on return, like episode counts.

type knownTitleAlias struct {
	canonical string
	aliases   []string
	// tvOnly aliases are ambiguous outside a TV category
	// （訊號 alone is also a physics term / disambiguation page).
	tvOnly bool
}

// Evidence (checked 2026-12-26):
//   - zh.wikipedia 《信號2》: 別名 Signal 2、第二個信號；
//     第二個信號 redirects to 信號2 (2026 韓國電視劇集）.
//   - zh.wikipedia Signal （電視劇）: 台灣名 Signal 信號，續作《信號2》.
//   - 豆瓣 subject 34607563 第二个信号 aka 信号2 / 信号 第二季 /
//     第二次信号 (2026, 8 episodes); suggest for 第二個訊號
//     returns nothing and 訊號2 returns an unrelated film, so
//     the 訊號 spellings need this table, not a live lookup.
var knownTitleAliases = []knownTitleAlias{
	// Taiwan release title vs mainland title (zh.wikipedia infobox,
	// checked 2027-01-01): 臺灣譯名《飢餓遊戲：黎明收割》,
	// mainland 《飢餓遊戲：收穫日出》.
	{canonical: "飢餓遊戲：黎明收割", aliases: []string{
		"飢餓遊戲收穫日出", "飢餓遊戲：收穫日出", "饥饿游戏：收获日出",
		"飢餓遊戲前傳：黎明反擊",
	}},
	{canonical: "信號2", aliases: []string{
		"訊號2", "讯号2", "第二個訊號", "第二个讯号",
		"第二個信號", "第二个信号", "第二次訊號", "第二次信号",
		"信號第二季", "訊號第二季", "信号第二季", "讯号第二季",
	}},
	{canonical: "信號", tvOnly: true, aliases: []string{
		"訊號", "Signal 訊號", "Signal 讯号",
	}},
}

func titleCategoryIsTV(category string) bool {
	for _, word := range []string{
		"電視劇", "电视剧", "連續劇", "连续剧", "影集", "劇集", "剧集",
		"韓劇", "韩剧", "日劇", "日剧", "陸劇", "陆剧", "台劇", "台剧",
		"港劇", "港剧", "美劇", "美剧", "英劇", "英剧", "中國劇", "中国剧",
	} {
		if strings.Contains(category, word) {
			return true
		}
	}
	return false
}

// knownTitleCorrection returns the canonical display title for
// an exact known alias, or "" when the title is not in the
// table. Exact match only (punctuation/space/simplified
// folding); a title merely containing an alias never rewrites.
func knownTitleCorrection(title, category string) string {
	key := normalizeBangumiPosterExactTitle(title)
	if key == "" {
		return ""
	}
	for _, entry := range knownTitleAliases {
		if entry.tvOnly && !titleCategoryIsTV(category) {
			continue
		}
		if normalizeBangumiPosterExactTitle(entry.canonical) == key {
			return ""
		}
		for _, alias := range entry.aliases {
			if normalizeBangumiPosterExactTitle(alias) == key {
				return entry.canonical
			}
		}
	}
	return ""
}

// knownTitleSameWork reports whether two titles name the same
// work through the known alias table (canonical vs site alias,
// alias vs alias): a 《信號2》 card opening a 《第二個訊號》
// detail page is one work, and identity checks must not reject
// it (Chen 2027-01-01: gimyai 信號2 identity-mismatch).
// tvOnly entries stay out: 訊號 alone is a disambiguation term.
func knownTitleSameWork(a, b string) bool {
	left := normalizeBangumiPosterExactTitle(a)
	right := normalizeBangumiPosterExactTitle(b)
	if left == "" || right == "" {
		return false
	}
	for _, entry := range knownTitleAliases {
		if entry.tvOnly {
			continue
		}
		names := map[string]bool{
			normalizeBangumiPosterExactTitle(entry.canonical): true,
		}
		for _, alias := range entry.aliases {
			names[normalizeBangumiPosterExactTitle(alias)] = true
		}
		if names[left] && names[right] {
			return true
		}
	}
	return false
}

// titleSearchAliases returns site-side names to retry a search
// with when the user typed the canonical title but the site
// lists the work under an alias （搜尋信號2，站方叫訊號2).
func titleSearchAliases(query string) []string {
	key := normalizeBangumiPosterExactTitle(query)
	var aliases []string
	for _, entry := range knownTitleAliases {
		if normalizeBangumiPosterExactTitle(entry.canonical) != key {
			continue
		}
		aliases = append(aliases, entry.aliases...)
	}
	return aliases
}

type titleCorrectionEntry struct {
	canonical string
	original  string
	expiresAt time.Time
}

var titleCorrectionCache sync.Map // source|sourceID -> titleCorrectionEntry

const titleCorrectionCacheTTL = 7 * 24 * time.Hour

func rememberTitleCorrection(source, sourceID, canonical, original string) {
	source = canonicalProviderSource(source)
	sourceID = strings.TrimSpace(sourceID)
	canonical = strings.TrimSpace(canonical)
	original = strings.TrimSpace(original)
	if sourceID == "" || canonical == "" || original == "" ||
		normalizeBangumiPosterExactTitle(canonical) ==
			normalizeBangumiPosterExactTitle(original) {
		return
	}
	titleCorrectionCache.Store(source+"|"+sourceID, titleCorrectionEntry{
		canonical: canonical, original: original,
		expiresAt: time.Now().Add(titleCorrectionCacheTTL)})
}

func cachedTitleCorrection(source, sourceID string) (string, string) {
	key := canonicalProviderSource(source) + "|" + strings.TrimSpace(sourceID)
	if cached, ok := titleCorrectionCache.Load(key); ok {
		if hit, valid := cached.(titleCorrectionEntry); valid &&
			time.Now().Before(hit.expiresAt) {
			return hit.canonical, hit.original
		}
		titleCorrectionCache.Delete(key)
	}
	return "", ""
}

// applyTitleCorrection rewrites a display title from the known
// table or a detail-proven cached correction, preserving the
// site name in OriginalTitle. Idempotent: an already-corrected
// row keeps its original.
func applyTitleCorrection(drama *nativeDrama) {
	if drama == nil || strings.TrimSpace(drama.Title) == "" {
		return
	}
	if canonical := knownTitleCorrection(drama.Title, drama.Category); canonical != "" {
		if drama.OriginalTitle == "" {
			drama.OriginalTitle = drama.Title
		}
		drama.Title = canonical
		rememberTitleCorrection(drama.Source, drama.SourceID,
			canonical, drama.OriginalTitle)
		return
	}
	if canonical, original := cachedTitleCorrection(drama.Source, drama.SourceID); canonical != "" &&
		normalizeBangumiPosterExactTitle(drama.Title) ==
			normalizeBangumiPosterExactTitle(original) {
		drama.Title = canonical
		if drama.OriginalTitle == "" {
			drama.OriginalTitle = original
		}
	}
}

// --- external exact/alias resolution (detail time) ---

type titleLookupResult struct {
	source    string // 豆瓣 / TMDB / 維基
	canonical string // unique exact/alias hit's canonical title
	ambiguous bool   // exact hits exist but cannot be narrowed to one
	taiwan    bool   // explicit 臺灣譯名 from 維基: wins regional variants
}

// titleCorrectionEligible limits external lookups to the general
// film/TV sources (same gate as TMDB cast); restricted and
// short-drama sources never query the three catalogues.
func titleCorrectionEligible(source string) bool {
	return tmdbCastEligibleSource(source)
}

var (
	doubanSuggestBaseOverride    string
	wikipediaAPIBaseOverride     string
	titleLookupHTTPClientForTest *http.Client
)

func titleLookupClient(d *Downloader) *http.Client {
	if titleLookupHTTPClientForTest != nil {
		return titleLookupHTTPClientForTest
	}
	if d == nil || d.client == nil {
		return nil
	}
	client := *d.client
	client.Timeout = 5 * time.Second
	return &client
}

func titleLookupGetJSON(ctx context.Context, client *http.Client,
	endpoint string, headers map[string]string, target any) error {
	request, err := http.NewRequestWithContext(
		context.WithValue(ctx, nativeCoverNetworkKey{}, true),
		http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "application/json")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return &titleLookupHTTPError{status: response.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(body) > 1<<20 {
		return &titleLookupHTTPError{status: -1}
	}
	return json.Unmarshal(body, target)
}

type titleLookupHTTPError struct{ status int }

func (e *titleLookupHTTPError) Error() string {
	if e.status < 0 {
		return "片名查詢回應無效"
	}
	return "片名查詢回應 HTTP " + strconv.Itoa(e.status)
}

// doubanTitleLookup: suggest by the site title, then prove the
// alias relationship from the subject detail (title / original
// / aka must contain the site title exactly). A fuzzy suggest
// hit alone never renames. Multiple proven subjects with
// different canonical titles (year cannot narrow) = ambiguous.
// Note 豆瓣 suggest labels some TV works type=movie （第二个信号
// verified 2026-12-26), so type is judged from the detail, and
// a type mismatch only abstains, never blocks.
func (d *Downloader) doubanTitleLookup(ctx context.Context, drama nativeDrama) titleLookupResult {
	result := titleLookupResult{source: "豆瓣"}
	client := titleLookupClient(d)
	if client == nil {
		return result
	}
	base := doubanSuggestBaseOverride
	if base == "" {
		base = "https://movie.douban.com"
	}
	endpoint := base + "/j/subject_suggest?q=" + url.QueryEscape(drama.Title)
	var rows []map[string]any
	if err := titleLookupGetJSON(ctx, client, endpoint, map[string]string{
		"Referer": "https://movie.douban.com/", "Origin": "https://movie.douban.com",
		"X-Requested-With": "XMLHttpRequest",
	}, &rows); err != nil {
		return result
	}
	want := normalizeBangumiPosterExactTitle(drama.Title)
	sourceYear := posterSourceYear(drama.OnlineDate)
	proven := map[string]string{} // canonical key -> display
	provenYear := map[string]string{}
	checked := 0
	for _, row := range rows {
		id := strings.TrimSpace(duoduoString(row["id"]))
		if !validDoubanSubjectID(id) || checked >= 3 {
			continue
		}
		checked++
		detail, err := d.doubanSubjectDetail(ctx, client, id)
		if err != nil {
			continue
		}
		names := []string{detail.Title, detail.OriginalTitle}
		names = append(names, detail.Aka...)
		matched := false
		for _, name := range names {
			if normalizeBangumiPosterExactTitle(name) == want {
				matched = true
				break
			}
		}
		if !matched || strings.TrimSpace(detail.Title) == "" {
			continue
		}
		key := normalizeBangumiPosterExactTitle(detail.Title)
		proven[key] = detail.Title
		provenYear[key] = bangumiPosterYear(detail.Year)
	}
	if len(proven) == 0 {
		return result
	}
	if len(proven) == 1 {
		for _, display := range proven {
			result.canonical = display
		}
		return result
	}
	if sourceYear != "" {
		var yearMatches []string
		for key, display := range proven {
			if provenYear[key] == sourceYear {
				yearMatches = append(yearMatches, display)
			}
		}
		if len(yearMatches) == 1 {
			result.canonical = yearMatches[0]
			return result
		}
	}
	result.ambiguous = true
	return result
}

type doubanSubjectDetail struct {
	Title         string
	OriginalTitle string
	Aka           []string
	Year          string
}

// doubanSubjectDetail reads the Rexxar detail (movie path
// redirects to tv for series; the client follows it).
func (d *Downloader) doubanSubjectDetail(ctx context.Context,
	client *http.Client, id string) (doubanSubjectDetail, error) {
	var detail doubanSubjectDetail
	endpoint := doubanMobileDetailURL + url.PathEscape(id)
	if doubanSuggestBaseOverride != "" {
		endpoint = doubanSuggestBaseOverride + "/rexxar/api/v2/movie/" +
			url.PathEscape(id)
	}
	var payload struct {
		ID            json.Number `json:"id"`
		Title         string      `json:"title"`
		OriginalTitle string      `json:"original_title"`
		Aka           []string    `json:"aka"`
		Year          string      `json:"year"`
	}
	if err := titleLookupGetJSON(ctx, client, endpoint, map[string]string{
		"User-Agent": doubanMobileUserAgent,
		"Referer":    "https://m.douban.com/movie/subject/" + id + "/",
		"Origin":     "https://m.douban.com",
	}, &payload); err != nil {
		return detail, err
	}
	if payload.ID.String() != "" && payload.ID.String() != id {
		return detail, &titleLookupHTTPError{status: -2}
	}
	detail.Title = strings.TrimSpace(payload.Title)
	detail.OriginalTitle = strings.TrimSpace(payload.OriginalTitle)
	detail.Aka = payload.Aka
	detail.Year = payload.Year
	return detail, nil
}

// tmdbTitleLookup: exact Title/OriginalTitle hit in zh-TW
// search; canonical is the zh-TW title. No staged credential
// means silent abstention (fail-closed, same as poster/cast).
func (d *Downloader) tmdbTitleLookup(ctx context.Context, drama nativeDrama) titleLookupResult {
	result := titleLookupResult{source: "TMDB"}
	key := tmdbCredential()
	client := titleLookupClient(d)
	if key == "" || client == nil {
		return result
	}
	want := normalizeBangumiPosterExactTitle(drama.Title)
	sourceYear := posterSourceYear(drama.OnlineDate)
	proven := map[string]string{}
	provenYear := map[string]string{}
	for _, mediaType := range tmdbMediaTypeOrder(drama) {
		candidates, err := tmdbSearch(ctx, client, key, mediaType, drama.Title, "")
		if err != nil {
			continue
		}
		for _, candidate := range candidates {
			if normalizeBangumiPosterExactTitle(candidate.Title) != want &&
				normalizeBangumiPosterExactTitle(candidate.OriginalTitle) != want {
				continue
			}
			if strings.TrimSpace(candidate.Title) == "" {
				continue
			}
			ckey := normalizeBangumiPosterExactTitle(candidate.Title)
			proven[ckey] = candidate.Title
			provenYear[ckey] = candidate.Year
		}
	}
	if len(proven) == 1 {
		for _, display := range proven {
			result.canonical = display
		}
		return result
	}
	if len(proven) > 1 {
		if sourceYear != "" {
			var yearMatches []string
			for ckey, display := range proven {
				if provenYear[ckey] == sourceYear {
					yearMatches = append(yearMatches, display)
				}
			}
			if len(yearMatches) == 1 {
				result.canonical = yearMatches[0]
				return result
			}
		}
		result.ambiguous = true
	}
	return result
}

// wikipediaTitleLookup: an exact page title or a redirect
// (alias) to a film/TV article. Disambiguation pages and
// non-work articles abstain （訊號 -> 信号消歧義 verified
// 2026-12-26); a missing page is no evidence either way.
func (d *Downloader) wikipediaTitleLookup(ctx context.Context, drama nativeDrama) titleLookupResult {
	result := titleLookupResult{source: "維基"}
	client := titleLookupClient(d)
	if client == nil {
		return result
	}
	base := wikipediaAPIBaseOverride
	if base == "" {
		base = "https://zh.wikipedia.org"
	}
	query := url.Values{}
	query.Set("action", "query")
	query.Set("titles", drama.Title)
	query.Set("redirects", "1")
	query.Set("prop", "categories|extracts")
	query.Set("exintro", "1")
	query.Set("explaintext", "1")
	query.Set("cllimit", "50")
	query.Set("format", "json")
	query.Set("formatversion", "2")
	var payload struct {
		Query struct {
			Pages []struct {
				Title      string `json:"title"`
				Missing    bool   `json:"missing"`
			Extract    string `json:"extract"`
				Categories []struct {
					Title string `json:"title"`
				} `json:"categories"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := titleLookupGetJSON(ctx, client,
		base+"/w/api.php?"+query.Encode(), nil, &payload); err != nil {
		return result
	}
	for _, page := range payload.Query.Pages {
		if page.Missing || strings.TrimSpace(page.Title) == "" {
			continue
		}
		work := false
		for _, category := range page.Categories {
			name := category.Title
			if strings.Contains(name, "消歧義") || strings.Contains(name, "消歧义") {
				work = false
				break
			}
			for _, word := range []string{
				"電視劇", "电视剧", "連續劇", "连续剧", "影集", "劇集", "剧集",
				"電影", "电影", "動畫", "动画", "綜藝", "综艺", "電視節目", "电视节目",
			} {
				if strings.Contains(name, word) {
					work = true
				}
			}
		}
		if work {
			// Regional titles: zh.wikipedia article may be titled
			// with the mainland name while the infobox/intro gives
			// 臺灣譯名《X》. Taiwan wording wins for display
			// (Chen 2027-01-01, all film sources).
			if taiwan := taiwanTitleFromWikiExtract(page.Extract); taiwan != "" {
				result.canonical = taiwan
				result.taiwan = true
				return result
			}
			result.canonical = strings.TrimSpace(page.Title)
			return result
		}
	}
	// Search fallback: site title may lack the colon or use a
	// regional alias, so no exact page exists. Accept only a
	// unique work article whose title/intro contains the site
	// title exactly (normalized); prefer its Taiwan title.
	search := url.Values{}
	search.Set("action", "query")
	search.Set("generator", "search")
	search.Set("gsrsearch", drama.Title)
	search.Set("gsrlimit", "5")
	search.Set("prop", "categories|extracts")
	search.Set("exintro", "1")
	search.Set("explaintext", "1")
	search.Set("cllimit", "50")
	search.Set("format", "json")
	search.Set("formatversion", "2")
	var found struct {
		Query struct {
			Pages []struct {
				Title      string `json:"title"`
				Extract    string `json:"extract"`
				Categories []struct {
					Title string `json:"title"`
				} `json:"categories"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := titleLookupGetJSON(ctx, client,
		base+"/w/api.php?"+search.Encode(), nil, &found); err != nil {
		return result
	}
	want := normalizeBangumiPosterExactTitle(drama.Title)
	matches := map[string]bool{}
	for _, page := range found.Query.Pages {
		work := false
		for _, category := range page.Categories {
			if strings.Contains(category.Title, "消歧") {
				work = false
				break
			}
			for _, word := range []string{"電視劇", "电视剧", "電影", "电影", "動畫", "动画", "綜藝", "综艺"} {
				if strings.Contains(category.Title, word) {
					work = true
				}
			}
		}
		if !work {
			continue
		}
		hay := normalizeBangumiPosterExactTitle(page.Title + page.Extract)
		if want == "" || !strings.Contains(hay, want) {
			continue
		}
		canonical := strings.TrimSpace(page.Title)
		if taiwan := taiwanTitleFromWikiExtract(page.Extract); taiwan != "" {
			canonical = taiwan
		}
		matches[canonical] = true
	}
	if len(matches) == 1 {
		for canonical := range matches {
			result.canonical = canonical
		}
	} else if len(matches) > 1 {
		result.ambiguous = true
	}
	return result
}

var taiwanWikiTitlePattern = regexp.MustCompile(
	`(?:臺灣|台灣)譯名[：:]?\s*《([^》]{2,60})》`)

func taiwanTitleFromWikiExtract(extract string) string {
	match := taiwanWikiTitlePattern.FindStringSubmatch(extract)
	if match == nil {
		return ""
	}
	return strings.TrimSpace(match[1])
}

// resolveExternalTitleCorrection runs the three lookups in
// parallel and applies the consensus rule: at least one unique
// hit, no conflicting unique hit, and no ambiguous source.
// Display form prefers 維基/TMDB (traditional) over 豆瓣
// (simplified) when they fold to the same canonical.
func (d *Downloader) resolveExternalTitleCorrection(ctx context.Context, drama nativeDrama) string {
	if !titleCorrectionEligible(drama.Source) ||
		len([]rune(strings.TrimSpace(drama.Title))) < 2 {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	results := make(chan titleLookupResult, 3)
	go func() { results <- d.doubanTitleLookup(ctx, drama) }()
	go func() { results <- d.tmdbTitleLookup(ctx, drama) }()
	go func() { results <- d.wikipediaTitleLookup(ctx, drama) }()
	byKey := map[string]string{}
	taiwanCanonical := ""
	priority := map[string]int{"維基": 3, "TMDB": 2, "豆瓣": 1}
	bestPriority := map[string]int{}
	for range 3 {
		lookup := <-results
		if lookup.ambiguous {
			return ""
		}
		if lookup.canonical == "" {
			continue
		}
		if lookup.taiwan {
			taiwanCanonical = lookup.canonical
		}
		key := normalizeBangumiPosterExactTitle(lookup.canonical)
		if priority[lookup.source] > bestPriority[key] {
			bestPriority[key] = priority[lookup.source]
			byKey[key] = lookup.canonical
		}
	}
	if taiwanCanonical != "" {
		if normalizeBangumiPosterExactTitle(taiwanCanonical) ==
			normalizeBangumiPosterExactTitle(drama.Title) {
			return ""
		}
		return taiwanCanonical
	}
	if len(byKey) != 1 {
		return ""
	}
	for _, display := range byKey {
		if normalizeBangumiPosterExactTitle(display) ==
			normalizeBangumiPosterExactTitle(drama.Title) {
			return "" // already canonical (modulo script folding)
		}
		return display
	}
	return ""
}

// correctDetailTitle applies known/cached correction first and
// only spends external lookups when neither proves a rename.
func (d *Downloader) correctDetailTitle(ctx context.Context, drama *nativeDrama) {
	if drama == nil {
		return
	}
	before := drama.Title
	applyTitleCorrection(drama)
	if drama.Title != before {
		return
	}
	canonical := d.resolveExternalTitleCorrection(ctx, *drama)
	if canonical == "" {
		return
	}
	if drama.OriginalTitle == "" {
		drama.OriginalTitle = drama.Title
	}
	drama.Title = canonical
	rememberTitleCorrection(drama.Source, drama.SourceID,
		canonical, drama.OriginalTitle)
}

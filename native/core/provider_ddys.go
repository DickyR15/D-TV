package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	htmlnet "golang.org/x/net/html"
)

// 低端影視 (ddys.io) adapter.
//
// Evidence levels (2026-12-19): the site's own pages were observed from a
// network where ddys.io opens normally — homepage cards link to
// /movie/<slug> with title/year/type/score/line-count, detail pages carry
// the poster at https://img.ddys.io/movies/<slug>.webp plus 又名，
// 年份·地區·類型， 豆瓣評分/豆瓣ID/IMDb, 導演/主演， 劇情介紹， 在线播放
// and 網盤資源 sections, and the mirror domains below are the site's
// published alternates. The site also documents an open API under
// https://ddys.io/api/v1 whose read tools (movies/latest/hot/search/
// suggest/movie/sources/types/genres/regions) need no API key; only
// logged-in tools do.
//
// NOT verified from this environment (its egress is Cloudflare-blocked
// with HTTP 403, so no live ddys.io response was ever seen here): the
// exact API paths/parameters/response shapes and the playback page
// structure. The API paths below are the presumed REST mapping
// (/movies, /latest, /hot, /search?q=, /movies/{slug},
// /movies/{slug}/sources) and every response is parsed generically
// (field-name aliases, object-array walking) with an HTML fallback, so a
// wrong guess degrades to page parsing instead of failing. Playback
// resolution scans the play/detail page (and one iframe/embed layer) for
// m3u8/mp4 candidates. All of this still needs on-device verification
// from a network where the site opens; when the site blocks the request
// we surface a friendly error and never try to bypass the verification.
//
// Device-verified corrections (Chen, Windows, 2026-12-19): a movie's
// play entries are labelled 播放源1/2/3 (one episode, several lines —
// not three episodes), and the 電視劇 category failed with a mirror
// HTTP 404 when type=tv was guessed. The site's own type values are
// movie/series/variety/anime (homepage filters 電影/剧集/综艺/动漫；
// the official static-mirror data uses the same English values), so
// 電視劇 maps to type=series first, with tv/drama/剧集 as fallbacks.
const (
	sourceDDYS       = "ddys"
	ddysBaseURL      = "https://ddys.io"
	ddysAPIBaseURL   = "https://ddys.io/api/v1"
	ddysSourceName   = "低端影視"
	ddysCatalogLimit = 30
	ddysMaxCards     = 200
	ddysMaxChapters  = 2000
)

var ddysMirrorBaseURLs = []string{
	"https://dduanys.lol",
	"https://dduanys.homes",
	"https://dduanys.beauty",
}

var (
	ddysIDPattern            = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._-]{0,127}$`)
	ddysMP4Pattern           = regexp.MustCompile(`(?i)https?://[^"'<>\s]+\.(?:mp4|m4v|webm)(?:\?[^"'<>\s]*)?`)
	ddysRelativeMediaPattern = regexp.MustCompile("(?i)[\"']((?:/|//)[^\"'<>\\s]+\\.(?:m3u8|mp4|m4v|webm)(?:\\?[^\"'<>\\s]*)?)[\"']")
	ddysYearPattern          = regexp.MustCompile(`(?:19|20)[0-9]{2}`)
	ddysScorePattern         = regexp.MustCompile(`(?:豆瓣)?(?:評分|评分)\s*[:：]?\s*([0-9]+(?:\.[0-9]+)?)`)
	ddysCardScorePat         = regexp.MustCompile(`(?:^|[\s·|/])([0-9]\.[0-9])(?:\s*分)?(?:$|[\s·|/])`)
	ddysDoubanIDPattern      = regexp.MustCompile(`(?i)(?:douban\.com/subject/|豆瓣\s*(?:ID|id)?\s*[:：]?\s*)([0-9]{5,})`)
	ddysIMDbPattern          = regexp.MustCompile(`(?i)\btt[0-9]{7,}\b`)
	ddysLinesPattern         = regexp.MustCompile(`([0-9]+)\s*(?:條|条)?\s*(?:線路|线路|播放源)`)
	ddysIframePattern        = regexp.MustCompile(`(?is)<iframe\b[^>]*\b(?:data-lazy-src|data-src|src)\s*=\s*['"]([^'"]+)['"]`)
	ddysAnchorHrefPat        = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*['"]([^'"]+)['"]`)
	ddysHTTPStatusPat        = regexp.MustCompile(`HTTP\s+([0-9]{3})`)
	// A pure play-line label: 播放源1 / 播放來源 2 / 線路3 / 第1線路 /
	// line 1, optionally carrying a quality suffix — the site's own
	// heading for 《小城大事》 is 「播放源 2 (1080P)」 with only that
	// one line present (Chen, 2026-12-20). Without the suffix the
	// label was not a line at all and "(1080P)" was read as episode
	// 1080, collapsing 第01-04集 into one chapter. The numbers are
	// the line number and the resolution, never an episode number.
	ddysPureLineLabelPat = regexp.MustCompile(`(?i)^\s*(?:(?:播放源|播放來源|播放来源|線路|线路|line|source|server)\s*[-_#]?\s*(?:[0-9]+|[一二三四五六七八九十]+)?|第\s*[0-9一二三四五六七八九十]+\s*(?:條|条)?\s*(?:線路|线路))(?:\s*[-·|/]?\s*(?:\(\s*)?(?:4320|2160|1440|1080|720|576|540|480|360|240)p?\s*(?:\))?|\s*[-·|/]?\s*(?:\(\s*)?(?:4k|uhd|fhd|hd|sd|藍光|蓝光|高清|超清)(?:\s*\))?)?\s*$`)
	// 播放源：ddys.io — a line label carrying the line's own name,
	// again with an optional quality suffix.
	ddysNamedLineLabelPat = regexp.MustCompile(`(?i)^\s*(?:播放源|播放來源|播放来源|線路|线路|line|source|server)\s*[:：]\s*(\S{1,64}?)(?:\s*\(\s*(?:4320|2160|1440|1080|720|576|540|480|360|240)p?\s*\))?\s*$`)
	// A line token embedded in a longer label, e.g. 播放源1 第2集 or
	// 播放源 2 (1080P) 第01集 — the quality part rides with the token
	// so it cannot leak into the episode label.
	ddysLineTokenPat = regexp.MustCompile(`(?i)(?:播放源|播放來源|播放来源|線路|线路|line|source|server)\s*[-_#]?\s*[0-9]+(?:\s*\(\s*(?:4320|2160|1440|1080|720|576|540|480|360|240)p?\s*\))?`)
	// A standalone quality token inside an episode label, e.g.
	// "(1080P) 第01集" / "第01集 1080P": resolution, never an episode.
	ddysQualityTokenPat = regexp.MustCompile(`(?i)(?:\(\s*|\[\s*|【\s*)?(?:4320|2160|1440|1080|720|576|540|480|360|240)p(?:\s*\)|\s*\]|\s*】)?`)
)

// ddysCategories lists the category chips after the host's 全部,
// mirroring the site's own navigation （首頁/電影/劇集/綜藝/動漫 →
// 全部/電影/電視劇/綜藝/動漫）. There is no 最新 chip: 全部 already
// loads the latest listing (both mapped to /latest), and Chen
// confirmed on device (2026-12-20) the two were identical. 熱門 is
// likewise not a site navigation entry, so it is not a chip either
// (2026-12-20); a stored "hot" selection downgrades to 全部.
func ddysCategories() []nativeCategory {
	return []nativeCategory{
		{ID: "movie", Name: "電影"},
		{ID: "tv", Name: "電視劇"},
		{ID: "variety", Name: "綜藝"},
		{ID: "anime", Name: "動漫"},
	}
}

func validDDYSCategory(category string) bool {
	// "latest"/"hot" are no longer chips (the site navigation has
	// neither), but a stored selection from an older build must keep
	// loading as 全部 instead of erroring.
	if category == "" || category == "latest" || category == "hot" ||
		category == ddysSourceName || category == "低端影视" {
		// A stored 低端影視 selection from a build that leaked the site
		// name as a chip downgrades to 全部 instead of erroring.
		return true
	}
	for _, item := range ddysCategories() {
		if item.ID == category {
			return true
		}
	}
	return false
}

// ddysCategoryTypeSlugs maps a D-TV category id to the site's type
// values, most likely first. The site's own values are
// movie/series/variety/anime — 電視劇 is "series", not the guessed
// "tv" that made the category fail on device (2026-12-19). The
// remaining entries are documented aliases (the homepage filter labels
// 电影/剧集/综艺/动漫 and the common English synonyms) tried in order
// when the primary value returns nothing.
func ddysCategoryTypeSlugs(category string) []string {
	switch category {
	case "movie":
		return []string{"movie", "电影"}
	case "tv":
		return []string{"series", "tv", "drama", "剧集"}
	case "variety":
		return []string{"variety", "综艺"}
	case "anime":
		return []string{"anime", "动漫"}
	}
	return nil
}

// ddysCategoryTypeName is the localized type name a category's items
// should carry, used to reject an unfiltered/wrong-type answer.
func ddysCategoryTypeName(category string) string {
	switch category {
	case "movie":
		return "電影"
	case "tv":
		return "電視劇"
	case "variety":
		return "綜藝"
	case "anime":
		return "動漫"
	}
	return ""
}

// ddysFilterCategoryItems drops items whose recognized type is not the
// requested category (a wrong type slug can return the unfiltered
// catalog or another type). Items with no type, or an unrecognized
// type string (e.g. a genre leaked into the type field), are kept —
// only a recognized mismatch is evidence against the item. When every
// item is a recognized mismatch the result is empty so the caller
// tries the next slug/base instead of showing the wrong category.
func ddysFilterCategoryItems(items []Drama, category string) []Drama {
	want := ddysCategoryTypeName(category)
	if want == "" || len(items) == 0 {
		return items
	}
	recognized := map[string]bool{
		"電影": true, "電視劇": true, "綜藝": true, "動漫": true, "紀錄片": true,
	}
	var kept []Drama
	for _, item := range items {
		if item.TypeName == want || !recognized[item.TypeName] {
			kept = append(kept, item)
		}
	}
	return kept
}

// ddysFriendlyFailure is the user-facing form of a fetch failure: the
// HTTP status when known, never the raw error text — that text carries
// mirror hostnames (dduanys.*) the user should not have to read.
func ddysFriendlyFailure(prefix string, err error) error {
	if err != nil {
		if match := ddysHTTPStatusPat.FindStringSubmatch(err.Error()); len(match) > 1 {
			return fmt.Errorf("%s（HTTP %s），請稍後重試", prefix, match[1])
		}
	}
	return errors.New(prefix + "，請稍後重試")
}

// validDDYSID accepts the slug shape used by /movie/<slug> and the poster
// URL pattern: letters/digits plus . _ -, never a path or a reserved word
// that would collide with the site's own routes.
func validDDYSID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || strings.Contains(id, "..") || !ddysIDPattern.MatchString(id) {
		return false
	}
	switch strings.ToLower(id) {
	case "latest", "hot", "search", "suggest", "movie", "movies", "api",
		"types", "genres", "regions", "sources", "play", "watch":
		return false
	}
	return true
}

func ddysDetailURL(id string) string {
	return ddysDetailURLForBase(ddysBaseURL, id)
}

func ddysDetailURLForBase(base, id string) string {
	id = strings.TrimSpace(id)
	if !validDDYSID(id) {
		return ""
	}
	return strings.TrimRight(base, "/") + "/movie/" + url.PathEscape(id)
}

func ddysPosterURL(id string) string {
	id = strings.TrimSpace(id)
	if !validDDYSID(id) {
		return ""
	}
	return "https://img.ddys.io/movies/" + url.PathEscape(id) + ".webp"
}

func ddysBases() []string {
	bases := make([]string, 0, len(ddysMirrorBaseURLs)+1)
	seen := map[string]bool{}
	for _, base := range append([]string{ddysBaseURL}, ddysMirrorBaseURLs...) {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base != "" && !seen[base] {
			seen[base] = true
			bases = append(bases, base)
		}
	}
	return bases
}

func ddysIsSiteHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "ddys.io", "www.ddys.io", "img.ddys.io",
		"dduanys.lol", "www.dduanys.lol",
		"dduanys.homes", "www.dduanys.homes",
		"dduanys.beauty", "www.dduanys.beauty":
		return true
	}
	return false
}

// ddysBlockedError is the single user-facing message for Cloudflare /
// verification blocks. We never attempt to solve or bypass the check.
func ddysBlockedError() error {
	return errors.New("低端影視站方暫時無法連線（可能需要完成網頁驗證），請稍後重試")
}

func ddysIsBlockedError(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	lower := strings.ToLower(message)
	return strings.Contains(message, "HTTP 403") ||
		strings.Contains(message, "HTTP 429") ||
		strings.Contains(lower, "cloudflare") ||
		strings.Contains(lower, "just a moment") ||
		strings.Contains(lower, "attention required") ||
		strings.Contains(message, "瀏覽器驗證") ||
		strings.Contains(message, "要求驗證") ||
		strings.Contains(message, "暫時無法連線")
}

func ddysBodyBlocked(body string) bool {
	lower := strings.ToLower(body)
	if strings.Contains(lower, "_cf_chl") || strings.Contains(lower, "cf-challenge") {
		return true
	}
	if !strings.Contains(lower, "cloudflare") {
		return false
	}
	return strings.Contains(lower, "just a moment") ||
		strings.Contains(lower, "attention required") ||
		strings.Contains(lower, "sorry, you have been blocked") ||
		strings.Contains(lower, "you are unable to access") ||
		strings.Contains(lower, "verify you are human")
}

// ddysFetch is fetchProviderText with a browser user agent plus challenge
// page detection for 200 responses that are really a verification wall.
func (d *Downloader) ddysFetch(ctx context.Context, address, referer string) (string, error) {
	requestContext := context.WithValue(ctx, providerTextUserAgentKey{}, adultUserAgent)
	body, err := d.fetchProviderText(requestContext, address, referer)
	if err != nil {
		return "", err
	}
	if ddysBodyBlocked(body) {
		return "", ddysBlockedError()
	}
	return body, nil
}

// Presumed REST mapping for the documented open API (see header comment);
// every caller falls back to HTML when these guesses miss. The category
// type value comes from ddysCategoryTypeSlugs (電視劇 = series first).
func ddysAPICatalogURL(base string, page int, category, query string) string {
	typeSlug := ""
	if slugs := ddysCategoryTypeSlugs(category); len(slugs) > 0 {
		typeSlug = slugs[0]
	}
	return ddysAPICatalogURLForType(base, page, category, query, typeSlug)
}

func ddysAPICatalogURLForType(base string, page int, category, query, typeSlug string) string {
	apiBase := strings.TrimRight(base, "/") + "/api/v1"
	if strings.TrimRight(base, "/") == ddysBaseURL {
		apiBase = ddysAPIBaseURL
	}
	params := url.Values{}
	params.Set("page", strconv.Itoa(page))
	params.Set("limit", strconv.Itoa(ddysCatalogLimit))
	path := "/movies"
	switch {
	case strings.TrimSpace(query) != "":
		path = "/search"
		params.Set("q", strings.TrimSpace(query))
		params.Set("keyword", strings.TrimSpace(query))
	case category == "latest" || category == "hot" || category == "" || category == ddysSourceName || category == "低端影视":
		// Stored 最新/熱門 selections downgrade to 全部 (see
		// ddysCategories); neither is a site navigation entry.
		path = "/latest"
	default:
		path = "/movies"
		params.Set("type", typeSlug)
	}
	return apiBase + path + "?" + params.Encode()
}

func ddysHTMLCatalogURL(base string, page int, category, query string) string {
	typeSlug := ""
	if slugs := ddysCategoryTypeSlugs(category); len(slugs) > 0 {
		typeSlug = slugs[0]
	}
	return ddysHTMLCatalogURLForType(base, page, category, query, typeSlug)
}

func ddysHTMLCatalogURLForType(base string, page int, category, query, typeSlug string) string {
	base = strings.TrimRight(base, "/")
	params := url.Values{}
	if page > 1 {
		params.Set("page", strconv.Itoa(page))
	}
	path := "/"
	switch {
	case strings.TrimSpace(query) != "":
		path = "/search"
		params.Set("q", strings.TrimSpace(query))
	case category == "latest" || category == "hot" || category == "" || category == ddysSourceName || category == "低端影视":
		path = "/"
	default:
		path = "/movies"
		params.Set("type", typeSlug)
	}
	address := base + path
	if encoded := params.Encode(); encoded != "" {
		address += "?" + encoded
	}
	return address
}

func ddysAPIMovieURL(base, id string) string {
	return strings.TrimRight(base, "/") + "/api/v1/movies/" + url.PathEscape(id)
}

func ddysAPISourcesURL(base, id string) string {
	return ddysAPIMovieURL(base, id) + "/sources"
}

func (d *Downloader) fetchDDYSCatalog(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	if page < 1 || page > 100000 {
		return nil, false, errors.New("目錄頁碼無效")
	}
	if !validDDYSCategory(category) {
		return nil, false, errors.New("低端影視分類無效")
	}
	query = strings.TrimSpace(query)
	if len([]rune(query)) > 256 {
		return nil, false, errors.New("搜尋關鍵字過長")
	}
	// Main site first, mirrors only as fallback. A mirror failure must
	// not override the main site's result or error, so the main site's
	// outcome is tracked separately and preferred at the end.
	var lastErr, mainErr error
	blocked := false
	sawEmptyPage := false
	mainRespondedEmpty := false
	record := func(base string, err error) {
		if err == nil {
			return
		}
		lastErr = err
		if base == ddysBaseURL {
			mainErr = err
		}
		if ddysIsBlockedError(err) {
			blocked = true
		}
	}
	// Typed categories try each documented type value in order
	// （電視劇： series, tv, drama, 剧集）; search/latest/hot have one
	// fixed path.
	typeSlugs := ddysCategoryTypeSlugs(category)
	if query != "" || len(typeSlugs) == 0 {
		typeSlugs = []string{""}
	}
	for _, base := range ddysBases() {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		// Strategy 1: the official open API (presumed REST paths).
		for _, typeSlug := range typeSlugs {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			body, err := d.ddysFetch(ctx, ddysAPICatalogURLForType(base, page, category, query, typeSlug), base+"/")
			if err != nil {
				record(base, err)
				continue
			}
			if items, more := parseDDYSAPICatalog(body, base, page); items != nil {
				if len(items) == 0 {
					// The page answered but every work on it is
					// netdisk-only: a legitimate empty page, not a
					// reason to ask mirrors for the same page.
					return items, more, nil
				}
				if query == "" {
					items = ddysFilterCategoryItems(items, category)
				}
				if len(items) > 0 {
					// Detail-confirmed netdisk-only works stay out
					// of catalog and search alike; if that empties
					// the page it is still this page's result.
					return d.ddysPrefilterNetdiskOnly(ctx, items), more, nil
				}
			}
			if base == ddysBaseURL && (query != "" || page > 1) {
				if _, isJSON := ddysDecodeJSON(body); isJSON {
					// The main site answered with a parseable but
					// empty catalog: that is its result, and a
					// mirror 404 afterwards must not turn it into
					// an error.
					mainRespondedEmpty = true
				}
			}
		}
		// Strategy 2: homepage / category / search page card anchors.
		// HTML attempts are bounded to the primary and Chinese type
		// values; the API loop above already covers every alias.
		htmlSlugs := typeSlugs
		if len(htmlSlugs) > 2 {
			htmlSlugs = []string{typeSlugs[0], typeSlugs[len(typeSlugs)-1]}
		}
		for _, typeSlug := range htmlSlugs {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			body, err := d.ddysFetch(ctx, ddysHTMLCatalogURLForType(base, page, category, query, typeSlug), base+"/")
			if err != nil {
				record(base, err)
				continue
			}
			items := parseDDYSCards(body, base)
			if items != nil && len(items) == 0 {
				// Cards answered but every one is netdisk-only.
				return items, adultCatalogHasMorePages(body, page, 0), nil
			}
			if query != "" {
				items = ddysFilterSearchItems(items, query)
			} else {
				items = ddysFilterCategoryItems(items, category)
			}
			if len(items) > 0 {
				return d.ddysPrefilterNetdiskOnly(ctx, items),
					adultCatalogHasMorePages(body, page, len(items)), nil
			}
			// A real page with no (matching) cards is a legitimate
			// empty result (end of list / no search match), not a
			// failure.
			sawEmptyPage = true
		}
	}
	if sawEmptyPage || mainRespondedEmpty {
		return []Drama{}, false, nil
	}
	if blocked && (mainErr == nil || ddysIsBlockedError(mainErr)) {
		return nil, false, ddysBlockedError()
	}
	if mainErr != nil {
		return nil, false, ddysFriendlyFailure("低端影視目錄讀取失敗", mainErr)
	}
	if lastErr != nil {
		return nil, false, ddysFriendlyFailure("低端影視目錄讀取失敗", lastErr)
	}
	return []Drama{}, false, nil
}

// ddysFilterSearchItems guards against a search URL whose query parameter
// the site ignores (returning the generic homepage): unrelated cards must
// not be presented as search results. Alias/original-title matches can be
// lost here, which is why this only applies to the HTML fallback — the
// API search result is trusted as-is.
func ddysFilterSearchItems(items []Drama, query string) []Drama {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return items
	}
	var matched []Drama
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Title), needle) {
			matched = append(matched, item)
		}
	}
	return matched
}

func (d *Downloader) fetchDDYSDetail(ctx context.Context, id string) (Drama, []Chapter, error) {
	id = strings.TrimSpace(id)
	if !validDDYSID(id) {
		return Drama{}, nil, errors.New("低端影視作品識別碼無效")
	}
	var lastErr, mainErr error
	blocked := false
	record := func(base string, err error) {
		if err == nil {
			return
		}
		lastErr = err
		if base == ddysBaseURL {
			mainErr = err
		}
		if ddysIsBlockedError(err) {
			blocked = true
		}
	}
	for _, base := range ddysBases() {
		if err := ctx.Err(); err != nil {
			return Drama{}, nil, err
		}
		detailURL := ddysDetailURLForBase(base, id)
		var drama Drama
		haveDrama := false
		var chapters []Chapter
		// sourcesAnswered/htmlAnswered record that a document which
		// should carry playable sources actually answered; only then
		// may an empty chapter list be reported as "no online
		// source" instead of a transient failure.
		sourcesAnswered, htmlAnswered := false, false
		// htmlOnlineEvidence: the detail page shows an online-play
		// section. With it, zero parsed chapters is a parser miss —
		// never a netdisk-only verdict or exclusion record.
		htmlOnlineEvidence := false
		htmlNetdiskEvidence := false
		// apiNetdiskOnly: the API detail document itself marks the
		// work netdisk-only, which is a verdict even if the sources
		// document then fails to answer.
		apiNetdiskOnly := false
		// needsMoreChapters: a single chapter for a work the API
		// itself calls multi-episode (or a series/variety type) is
		// the line-level partial answer Chen saw on 《家族計畫》
		// (每季只有 1 集） — keep looking instead of stopping at 1.
		needsMoreChapters := func() bool {
			if len(chapters) == 0 {
				return true
			}
			if !haveDrama {
				return false
			}
			// The API's own episode count outranks a partial parse
			// at any length: stopping at 2 of 4 episodes is the
			// same defect as stopping at 1 (小城大事 第01-04集).
			if count, ok := drama.EpisodeCount.(int); ok && count > len(chapters) {
				return true
			}
			if len(chapters) > 1 {
				return false
			}
			switch drama.TypeName {
			case "電視劇", "綜藝", "動漫", "紀錄片":
				return true
			}
			return false
		}
		// Strategy 1: API movie (+ embedded sources), then API sources.
		body, err := d.ddysFetch(ctx, ddysAPIMovieURL(base, id), detailURL)
		if err == nil {
			if parsed, ok := parseDDYSAPIDetail(body, base, id); ok {
				drama, haveDrama = parsed, true
				chapters = ddysChaptersFromJSON(body, base, id, detailURL)
				apiNetdiskOnly = ddysDetailBodyNetdiskOnly(body, base, id)
			}
		} else {
			record(base, err)
		}
		if haveDrama && needsMoreChapters() {
			body, err = d.ddysFetch(ctx, ddysAPISourcesURL(base, id), detailURL)
			if err == nil {
				if _, isJSON := ddysDecodeJSON(body); isJSON {
					sourcesAnswered = true
				}
				if richer := ddysChaptersFromJSON(body, base, id, detailURL); len(richer) > len(chapters) {
					chapters = richer
				}
			} else {
				record(base, err)
			}
		}
		// Strategy 2: HTML detail page — full fallback, or metadata /
		// chapter enrichment when the API answer was partial.
		if !haveDrama || needsMoreChapters() {
			body, err = d.ddysFetch(ctx, detailURL, base+"/")
			if err == nil {
				text := providerHTMLPlainText(body)
				htmlOnlineEvidence = ddysPageOnlineEvidence(text)
				htmlNetdiskEvidence = ddysPageNetdiskOnlyEvidence(text)
				if htmlDrama, htmlChapters, ok := parseDDYSDetailHTML(body, base, id); ok {
					htmlAnswered = true
					if !haveDrama {
						drama, haveDrama = htmlDrama, true
					} else {
						drama = ddysMergeDrama(drama, htmlDrama)
					}
					if len(htmlChapters) > len(chapters) {
						chapters = htmlChapters
					}
				}
			} else {
				record(base, err)
			}
		}
		if haveDrama {
			if len(chapters) == 0 {
				// Positive-evidence bar: mark/record only when the
				// API itself says netdisk-only, or the detail page
				// shows netdisk resources with no online section,
				// or both documents answered with neither online
				// evidence nor chapters. An online section with a
				// parser miss keeps the fallback chapter and is
				// never recorded (他鄉的童年 第二季誤判).
				confirmedNoOnline := !htmlOnlineEvidence &&
					(apiNetdiskOnly || htmlNetdiskEvidence ||
						(sourcesAnswered && htmlAnswered))
				if confirmedNoOnline {
					// Confirmed no online source: no fake fallback
					// chapter, so detail shows no episode count
					// and no play button (Chen 2026-12-20). The
					// fallback chapter below is only for the
					// unconfirmed/transient case, where resolving
					// the detail page may still find a line.
					drama = ddysMarkNoOnlineSource(drama)
					// Detail-confirmed netdisk-only: record the
					// verdict so catalog/search stop showing the
					// work (Chen, 2026-12-20). The detail page
					// itself still opens from favorites/history
					// with the notice above.
					d.ddysRecordNetdiskOnly(id)
				} else {
					chapters = []Chapter{ddysFallbackChapter(id, detailURL)}
				}
			} else {
				// Parsed playable chapters are online evidence and
				// win over any API netdisk flag: clear the verdict.
				d.ddysClearNetdiskOnly(id)
			}
			// Poster-pattern extension variants as cover fallbacks:
			// some titles' poster is .jpg/.png, not .webp, and the
			// guessed .webp then 404s into a blank poster (Chen:
			// 《陳子昂》海報不顯示）. Candidates only — the cover
			// repair path tries them when the primary fails.
			if cover, _ := drama.Cover.(string); cover == ddysPosterURL(id) {
				for _, ext := range []string{".jpg", ".png"} {
					variant := "https://img.ddys.io/movies/" + url.PathEscape(id) + ext
					found := false
					for _, candidate := range drama.CoverCandidates {
						if candidate == variant {
							found = true
						}
					}
					if !found {
						drama.CoverCandidates = append(drama.CoverCandidates, variant)
					}
				}
			}
			drama.Desc = ddysCleanShareText(drama.Desc)
			drama.Intro = drama.Desc
			drama.Tags = ddysCleanShareList(drama.Tags)
			// The warning lives only in Remark (rendered once);
			// stale tag/desc copies never reach the detail page.
			drama = ddysStripNoOnlineWarning(drama)
			drama.TotalEpisode = len(chapters)
			drama.EpisodeCount = len(chapters)
			return drama, chapters, nil
		}
	}
	if blocked && (mainErr == nil || ddysIsBlockedError(mainErr)) {
		return Drama{}, nil, ddysBlockedError()
	}
	if mainErr != nil {
		return Drama{}, nil, ddysFriendlyFailure("低端影視作品詳情讀取失敗", mainErr)
	}
	if lastErr != nil {
		return Drama{}, nil, ddysFriendlyFailure("低端影視作品詳情讀取失敗", lastErr)
	}
	return Drama{}, nil, errors.New("低端影視詳情頁缺少作品標題，請稍後重試")
}

// ddysNoOnlineSourceTag marks a work whose detail/sources documents
// answered successfully but carried no playable online source (only
// netdisk/download resources, or no source at all). The detail page
// shows it as a tag/notice instead of letting playback fail cold
// (Chen, 2026-12-20: 《陳子昂》《洛陽味道》沒有可用的播放網址）.
const ddysNoOnlineSourceTag = "目前沒有線上播放來源"

// ddysStripNoOnlineWarning removes the no-online-source warning
// from a description/tags: the warning is shown exactly once, as
// the detail warning (app_runtime derives it from Remark), and
// must not also ride in the tag chips, the synopsis, or the 又名
// prefix line (Chen, 2026-12-20: 他鄉的童年 warning 重複出現在
// 標籤與簡介). Stale cached copies carrying the old tag/desc
// prefix are cleaned by the same path.
func ddysStripNoOnlineWarning(drama Drama) Drama {
	var tags []string
	for _, tag := range drama.Tags {
		if !strings.Contains(tag, ddysNoOnlineSourceTag) {
			tags = append(tags, tag)
		}
	}
	drama.Tags = tags
	strip := func(value string) string {
		var lines []string
		for _, line := range strings.Split(value, "\n") {
			cleaned := line
			for _, phrase := range []string{
				ddysNoOnlineSourceTag + "（站方可能僅提供網盤資源）",
				ddysNoOnlineSourceTag + "(站方可能僅提供網盤資源)",
				ddysNoOnlineSourceTag,
			} {
				cleaned = strings.ReplaceAll(cleaned, phrase, "")
			}
			cleaned = strings.ReplaceAll(cleaned, "又名： / ", "又名：")
			cleaned = strings.ReplaceAll(cleaned, "又名：/", "又名：")
			cleaned = strings.Trim(cleaned, " \t·・|/：:，,、-—")
			if cleaned != "" && cleaned != "又名" && cleaned != "又名：" {
				lines = append(lines, cleaned)
			}
		}
		return strings.Join(lines, "\n")
	}
	drama.Desc = strip(drama.Desc)
	drama.Intro = strip(drama.Intro)
	if drama.Intro == "" {
		drama.Intro = drama.Desc
	}
	return drama
}

// ddysMarkNoOnlineSource labels a work the site answered for but
// offers no online source for (netdisk-only or none), so the
// detail page says so instead of playback failing cold. Only
// Remark carries the signal; the visible warning is rendered
// once from it, never duplicated into tags or synopsis.
func ddysMarkNoOnlineSource(drama Drama) Drama {
	drama = ddysStripNoOnlineWarning(drama)
	drama.Remark = ddysNoOnlineSourceTag
	return drama
}

// ---------------------------------------------------------------------------
// Netdisk-only works (Chen, 2026-12-20: 《陳子昂：劃破唐詩蒼穹的流星》
// 只有網盤 — a work with no online-play source must not be shown at
// all, not merely labelled). Layers, cheapest first:
//
//  1. Catalog/search payloads that themselves say so (an explicit
//     no-online flag, a sources list whose every entry is a netdisk/
//     download entry, a zero online-line count beside a netdisk
//     marker, or a 僅網盤 card badge) are excluded at parse time.
//  2. A work whose detail/sources documents answered but carried no
//     playable chapter is recorded in a persisted exclusion list;
//     later catalog/search loads filter it out without re-asking.
//  3. If a later detail load finds playable chapters again (the site
//     added a line), the exclusion is cleared — the list is a cache
//     of a site state, not a permanent ban. Entries also expire
//     after ddysNetdiskOnlyMaxAge so a stale verdict is re-earned.
//
// Detection is deliberately conservative: a netdisk marker alone
// never excludes (most works carry both), and an unclassifiable
// sources entry keeps the work. Only positive evidence of "netdisk
// and nothing online" excludes.
// ---------------------------------------------------------------------------

const (
	ddysNetdiskOnlyFileName = "ddys_netdisk_only.json"
	ddysNetdiskOnlyMaxAge   = 30 * 24 * time.Hour
	ddysNetdiskOnlyMaxItems = 2000
	ddysPlayableMaxAge      = 7 * 24 * time.Hour
	ddysPlayableMaxItems    = 4000
)

// ddysNetdiskMarkers are words that only describe download/netdisk
// resources, never an online-play line.
var ddysNetdiskMarkers = []string{
	"網盤", "网盘", "雲盤", "云盘", "下載", "下载", "download", "netdisk",
	"百度盤", "百度盘", "夸克", "阿里雲盤", "阿里云盘", "迅雷", "磁力",
	"magnet", "torrent", "種子", "种子",
}

// ddysOnlineMarkers describe an online-play line/source. The
// section-heading variants matter for variety/documentary works
// （他鄉的童年 第二季， Chen 2026-12-20): a detail page whose play
// section is headed 在线观看/播放列表 instead of 在线播放 was read
// as "netdisk and nothing online" and the work was excluded even
// though the site plays it. A marker only ever keeps a work
// visible / playable — it never excludes — so the list errs wide.
var ddysOnlineMarkers = []string{
	"在線播放", "在线播放", "線上播放", "线上播放", "播放源", "播放來源",
	"播放来源", "線路", "线路", "在線觀看", "在线观看", "線上觀看",
	"线上观看", "播放列表", "選集播放", "选集播放", "立即播放",
	"online", "stream", "hls", "m3u8",
}

// ddysEpisodeEvidencePattern matches update/episode-count wording
// （更新至第5期 / 全12集 / 第01集）: a card or catalog object carrying
// it beside a netdisk word is not proven netdisk-only — the
// prefilter probe / detail evidence decides, not the badge.
var ddysEpisodeEvidencePattern = regexp.MustCompile(`(?:更新至|更新到|全|共)\s*第?\s*[0-9]+\s*[集話话期回]|第\s*0*[0-9]+\s*[集話话期回]`)

// ddysPageOnlineEvidence reports whether a detail page's text
// carries an online-play section. When it does, an empty chapter
// parse is a parser miss, never a netdisk-only verdict.
func ddysPageOnlineEvidence(text string) bool {
	return ddysTextHasAny(text, ddysOnlineMarkers)
}

// ddysPageNetdiskOnlyEvidence is the positive-evidence bar for
// excluding a work from its detail page: netdisk resources are
// present AND no online-play section is. Anything weaker (no
// chapters parsed, a netdisk word alone) keeps the work.
func ddysPageNetdiskOnlyEvidence(text string) bool {
	return ddysTextHasAny(text, ddysNetdiskMarkers) &&
		!ddysPageOnlineEvidence(text)
}

func ddysTextHasAny(text string, markers []string) bool {
	lower := strings.ToLower(text)
	for _, marker := range markers {
		if strings.Contains(lower, strings.ToLower(marker)) {
			return true
		}
	}
	return false
}

// ddysExplicitNetdiskOnlyText matches phrases that state outright
// that only a netdisk resource exists.
func ddysExplicitNetdiskOnlyText(text string) bool {
	for _, phrase := range []string{
		"僅網盤", "仅网盘", "只有網盤", "只有网盘", "僅提供網盤", "仅提供网盘",
		"僅有網盤", "仅有网盘", "無線上播放", "无在线播放", "沒有線上播放",
		"没有在线播放", "暫無播放源", "暂无播放源", "無播放源", "无播放源",
		"netdisk only", "download only",
	} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(phrase)) {
			return true
		}
	}
	return false
}

// ddysJSONBool reads a boolean-ish field: JSON bool, 0/1 number, or
// "true"/"false"/"yes"/"no" string. present=false when the field is
// absent or unreadable, so a missing flag is never read as false.
func ddysJSONBool(normalized map[string]any, keys ...string) (value, present bool) {
	for _, key := range keys {
		raw, ok := normalized[ddysNormalizeKey(key)]
		if !ok {
			continue
		}
		switch item := raw.(type) {
		case bool:
			return item, true
		case json.Number:
			if number, err := item.Int64(); err == nil {
				return number != 0, true
			}
		case float64:
			return item != 0, true
		case string:
			switch strings.ToLower(strings.TrimSpace(item)) {
			case "true", "yes", "1", "是", "有":
				return true, true
			case "false", "no", "0", "否", "無", "无":
				return false, true
			}
		}
	}
	return false, false
}

// ddysJSONCount reads an integer count field, reporting presence so
// an explicit 0 is distinguishable from an absent field.
func ddysJSONCount(normalized map[string]any, keys ...string) (int, bool) {
	for _, key := range keys {
		text := ddysJSONText(normalized[ddysNormalizeKey(key)])
		if text == "" {
			continue
		}
		if count, err := strconv.Atoi(text); err == nil {
			return count, true
		}
	}
	return 0, false
}

// ddysSourceEntryKind classifies one sources-list entry as "online",
// "netdisk" or "" (unknown). A nested episodes array with any
// playable-looking URL is online; an entry whose type/name says
// netdisk, or whose only URL is a netdisk/download URL, is netdisk.
func ddysSourceEntryKind(entry any, base string) string {
	switch item := entry.(type) {
	case string:
		if len(ddysParsePlayListString(item)) > 0 &&
			!ddysTextHasAny(item, ddysNetdiskMarkers) {
			return "online"
		}
		if ddysIsNetdiskURL(item) || ddysTextHasAny(item, ddysNetdiskMarkers) {
			return "netdisk"
		}
		if resolved := ddysResolveCandidateURL(base, item); resolved != "" &&
			(ddysIsMediaURL(resolved) || ddysLooksLikePlayTarget(resolved)) {
			return "online"
		}
		return ""
	case map[string]any:
		normalized := ddysNormalizedMap(item)
		label := ddysMapString(normalized,
			"type", "kind", "source_type", "category", "name", "title",
			"label", "provider", "flag", "from")
		if ddysExplicitNetdiskOnlyText(label) {
			return "netdisk"
		}
		rawURL := ddysMapString(normalized,
			"url", "link", "href", "play_url", "video_url", "stream_url",
			"episode_url", "watch_url", "play_link", "video_link",
			"stream_link", "player_url", "embed_url",
			"m3u8", "file", "src", "source_url", "address", "download_url",
			"netdisk_url", "pan_url")
		// Nested episode rows: any playable row makes the line
		// online. Variety/documentary sources nest under more key
		// spellings than series do; a missed key here once left an
		// online line "unknown" beside a netdisk entry.
		for _, key := range []string{
			"episodes", "episode", "items", "list", "urls", "links",
			"chapters", "videos", "play_list", "playlist", "playlists",
			"data", "children", "eps", "parts",
		} {
			switch rows := normalized[ddysNormalizeKey(key)].(type) {
			case []any:
				kind := ""
				for _, row := range rows {
					switch ddysSourceEntryKind(row, base) {
					case "online":
						return "online"
					case "netdisk":
						kind = "netdisk"
					}
				}
				if kind != "" {
					return kind
				}
			case map[string]any:
				// {"第01期": "https://.../play/1"} map form.
				kind := ""
				for rowLabel, row := range rows {
					if text, isText := row.(string); isText &&
						ddysEpisodeLabelish(rowLabel) &&
						ddysResolveCandidateURL(base, text) != "" &&
						!ddysIsNetdiskURL(text) {
						return "online"
					}
					if ddysSourceEntryKind(row, base) == "netdisk" {
						kind = "netdisk"
					}
				}
				if kind != "" {
					return kind
				}
			case string:
				// TVBox-style play list "第01集$url#第02集$url".
				if len(ddysParsePlayListString(rows)) > 0 &&
					!ddysTextHasAny(rows, ddysNetdiskMarkers) {
					return "online"
				}
			}
		}
		if rawURL != "" && ddysIsNetdiskURL(rawURL) {
			return "netdisk"
		}
		if ddysTextHasAny(label, ddysNetdiskMarkers) &&
			!ddysTextHasAny(label, ddysOnlineMarkers) {
			return "netdisk"
		}
		if rawURL != "" {
			if resolved := ddysResolveCandidateURL(base, rawURL); resolved != "" &&
				(ddysIsMediaURL(resolved) || ddysLooksLikePlayTarget(resolved) ||
					ddysEpisodeLabelish(label)) {
				return "online"
			}
		}
		if ddysTextHasAny(label, ddysOnlineMarkers) {
			return "online"
		}
		return ""
	}
	return ""
}

// ddysObjectNetdiskOnly reports whether a catalog/search movie
// object positively states it has netdisk resources and no online
// source. See the layer comment above for the evidence rules.
func ddysObjectNetdiskOnly(object map[string]any, base string) bool {
	normalized := ddysNormalizedMap(object)
	netdiskSignal := false
	if value, present := ddysJSONBool(normalized,
		"has_netdisk", "has_download", "netdisk_available", "has_pan"); present && value {
		netdiskSignal = true
	}
	if count, present := ddysJSONCount(normalized,
		"netdisk_count", "download_count", "pan_count"); present && count > 0 {
		netdiskSignal = true
	}
	for _, key := range []string{
		"netdisk_url", "pan_url", "download_url", "netdisk", "pan", "downloads",
	} {
		if ddysMapString(normalized, key) != "" {
			netdiskSignal = true
		}
	}
	// Online evidence anywhere wins over every netdisk signal
	// below — flags, zero counts and an all-netdisk list under one
	// key included. The online lines of a variety/documentary work
	// can sit under online_sources/play_list while its netdisk
	// entries sit under resources; scanning only the old key list
	// read that shape as netdisk-only and excluded a playable
	// work (他鄉的童年 第二季, Chen 2026-12-20).
	if count, present := ddysJSONCount(normalized,
		"online_source_count", "play_source_count", "online_count",
		"source_count", "line_count", "lines_count", "sources_count"); present && count > 0 {
		return false
	}
	allNetdiskList := false
	for _, key := range []string{
		"sources", "play_sources", "online_sources", "lines",
		"resources", "play_list", "playlist", "episodes", "videos",
	} {
		rows, ok := normalized[ddysNormalizeKey(key)].([]any)
		if !ok || len(rows) == 0 {
			continue
		}
		online, netdisk, unknown := 0, 0, 0
		for _, row := range rows {
			switch ddysSourceEntryKind(row, base) {
			case "online":
				online++
			case "netdisk":
				netdisk++
			default:
				unknown++
			}
		}
		if online > 0 {
			return false
		}
		if netdisk > 0 && unknown == 0 {
			allNetdiskList = true
		}
		if netdisk > 0 {
			netdiskSignal = true
		}
	}
	if allNetdiskList {
		return true
	}
	// Explicit "only netdisk" wording in a status/remark field.
	for _, key := range []string{"status", "remark", "note", "label", "badge", "quality"} {
		if ddysExplicitNetdiskOnlyText(ddysMapString(normalized, key)) {
			return true
		}
	}
	// Explicit no-online flags. The unambiguous names stand alone;
	// the ambiguous ones (playable/online) need a netdisk companion
	// so a region/VIP flag is never read as netdisk-only.
	if value, present := ddysJSONBool(normalized,
		"has_online_source", "has_play_source", "has_online", "has_stream"); present && !value {
		return true
	}
	if value, present := ddysJSONBool(normalized,
		"playable", "online_available", "can_play", "has_video"); present && !value && netdiskSignal {
		return true
	}
	// Zero online lines beside a netdisk marker. The count alone is
	// not enough: an unpopulated 0 default must not empty the
	// catalog, and update/episode wording beside it (更新至第5期)
	// means the probe/detail evidence decides instead.
	if count, present := ddysJSONCount(normalized,
		"source_count", "line_count", "lines_count", "sources_count",
		"online_count", "play_count"); present && count == 0 && netdiskSignal {
		for _, key := range []string{"status", "remark", "note", "label", "badge", "update_status"} {
			if ddysEpisodeEvidencePattern.MatchString(ddysMapString(normalized, key)) {
				return false
			}
		}
		return true
	}
	return false
}

// ddysCardNetdiskOnly reads an HTML catalog card's text: an explicit
// 僅網盤 phrase, or a 網盤 badge with no line/online marker beside
// it. Cards normally show title/year/type/score/line-count, so a
// netdisk word with no line count is the site's netdisk-only badge.
func ddysCardNetdiskOnly(cardText string) bool {
	if ddysExplicitNetdiskOnlyText(cardText) {
		return true
	}
	if !ddysTextHasAny(cardText, ddysNetdiskMarkers) {
		return false
	}
	if ddysLinesPattern.MatchString(cardText) ||
		ddysTextHasAny(cardText, ddysOnlineMarkers) ||
		ddysEpisodeEvidencePattern.MatchString(cardText) {
		// A variety/documentary card can carry 更新至第5期 beside a
		// 網盤 badge with no line count （他鄉的童年 第二季）; that is
		// not positive netdisk-only evidence. Keep the card and let
		// the prefilter probe decide from the detail page.
		return false
	}
	return true
}

// ddysNetdiskOnlyStore is the persisted exclusion list: slug →
// unix time the detail verdict was recorded. It lives beside the
// Downloader (registry pattern, like route health) so no Downloader
// struct change is needed; one engine owns one Downloader.
type ddysNetdiskOnlyStore struct {
	mu       sync.Mutex
	loaded   bool
	entries  map[string]int64
	playable map[string]int64
}

var ddysNetdiskOnlyStores sync.Map // map[*Downloader]*ddysNetdiskOnlyStore

func (d *Downloader) ddysNetdiskOnly() *ddysNetdiskOnlyStore {
	if d == nil {
		return nil
	}
	store, _ := ddysNetdiskOnlyStores.LoadOrStore(d, &ddysNetdiskOnlyStore{
		entries:  map[string]int64{},
		playable: map[string]int64{},
	})
	return store.(*ddysNetdiskOnlyStore)
}

func (d *Downloader) ddysNetdiskOnlyPath() string {
	if d == nil || strings.TrimSpace(d.cfg.dataDir) == "" {
		return ""
	}
	return filepath.Join(d.cfg.dataDir, ddysNetdiskOnlyFileName)
}

// ddysEnsureNetdiskOnlyLoaded lazily reads the persisted list once;
// expired or invalid entries are dropped on load.
func (d *Downloader) ddysEnsureNetdiskOnlyLoaded() *ddysNetdiskOnlyStore {
	store := d.ddysNetdiskOnly()
	if store == nil {
		return nil
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.loaded {
		return store
	}
	store.loaded = true
	path := d.ddysNetdiskOnlyPath()
	if path == "" {
		return store
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return store
	}
	var file struct {
		Version  int              `json:"version"`
		Entries  map[string]int64 `json:"entries"`
		Playable map[string]int64 `json:"playable"`
	}
	if json.Unmarshal(body, &file) != nil {
		return store
	}
	cutoff := time.Now().Add(-ddysNetdiskOnlyMaxAge).Unix()
	for slug, at := range file.Entries {
		if validDDYSID(slug) && at >= cutoff {
			store.entries[slug] = at
		}
	}
	playableCutoff := time.Now().Add(-ddysPlayableMaxAge).Unix()
	for slug, at := range file.Playable {
		if validDDYSID(slug) && at >= playableCutoff {
			if _, excluded := store.entries[slug]; !excluded {
				store.playable[slug] = at
			}
		}
	}
	return store
}

// ddysPersistNetdiskOnlyLocked writes the list atomically (tmp +
// rename, 0600). Best-effort: a failed write keeps the in-memory
// exclusion for this run. Caller holds store.mu.
func (d *Downloader) ddysPersistNetdiskOnlyLocked(store *ddysNetdiskOnlyStore) {
	path := d.ddysNetdiskOnlyPath()
	if path == "" {
		return
	}
	// Cap the list, evicting the oldest verdicts first.
	for len(store.entries) > ddysNetdiskOnlyMaxItems {
		oldest, oldestAt := "", int64(0)
		for slug, at := range store.entries {
			if oldest == "" || at < oldestAt {
				oldest, oldestAt = slug, at
			}
		}
		delete(store.entries, oldest)
	}
	for len(store.playable) > ddysPlayableMaxItems {
		oldest, oldestAt := "", int64(0)
		for slug, at := range store.playable {
			if oldest == "" || at < oldestAt {
				oldest, oldestAt = slug, at
			}
		}
		delete(store.playable, oldest)
	}
	body, err := json.Marshal(struct {
		Version  int              `json:"version"`
		Entries  map[string]int64 `json:"entries"`
		Playable map[string]int64 `json:"playable"`
	}{Version: 2, Entries: store.entries, Playable: store.playable})
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, body, 0600) != nil {
		return
	}
	if os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
}

// ddysRecordNetdiskOnly records (or refreshes) a detail-confirmed
// netdisk-only verdict and persists it.
func (d *Downloader) ddysRecordNetdiskOnly(id string) {
	id = strings.TrimSpace(id)
	if !validDDYSID(id) {
		return
	}
	store := d.ddysEnsureNetdiskOnlyLoaded()
	if store == nil {
		return
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	store.entries[id] = time.Now().Unix()
	delete(store.playable, id)
	d.ddysPersistNetdiskOnlyLocked(store)
}

// ddysClearNetdiskOnly removes a verdict after a detail load found
// playable chapters again.
func (d *Downloader) ddysClearNetdiskOnly(id string) {
	id = strings.TrimSpace(id)
	if !validDDYSID(id) {
		return
	}
	store := d.ddysEnsureNetdiskOnlyLoaded()
	if store == nil {
		return
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	changed := false
	if _, exists := store.entries[id]; exists {
		delete(store.entries, id)
		changed = true
	}
	if at, exists := store.playable[id]; !exists ||
		at < time.Now().Add(-ddysPlayableMaxAge).Unix() {
		store.playable[id] = time.Now().Unix()
		changed = true
	}
	if changed {
		d.ddysPersistNetdiskOnlyLocked(store)
	}
}

// ddysIsNetdiskOnly reports whether slug is on the exclusion list
// (and unexpired).
func (d *Downloader) ddysIsNetdiskOnly(id string) bool {
	store := d.ddysEnsureNetdiskOnlyLoaded()
	if store == nil {
		return false
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	at, exists := store.entries[strings.TrimSpace(id)]
	if !exists {
		return false
	}
	if at < time.Now().Add(-ddysNetdiskOnlyMaxAge).Unix() {
		delete(store.entries, strings.TrimSpace(id))
		return false
	}
	return true
}

// ddysFilterNetdiskOnly drops exclusion-listed works from a
// catalog/search page. No per-item request is made.
func (d *Downloader) ddysFilterNetdiskOnly(items []Drama) []Drama {
	if len(items) == 0 {
		return items
	}
	store := d.ddysEnsureNetdiskOnlyLoaded()
	if store == nil {
		return items
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.entries) == 0 {
		return items
	}
	cutoff := time.Now().Add(-ddysNetdiskOnlyMaxAge).Unix()
	kept := items[:0:0]
	for _, item := range items {
		if at, exists := store.entries[item.SourceID]; exists && at >= cutoff {
			continue
		}
		kept = append(kept, item)
	}
	return kept
}

// Catalog/search pre-filter (Chen, 2026-12-20: 網盤-only 直接刪除
// 不顯示，不能靠點開才排除）. The catalog payload carries no
// online-source marker for these works, so each unknown work on the
// page is probed once — bounded-parallel, per-item timeout, overall
// budget — and the verdict is persisted (netdisk-only into the
// exclusion list, playable into the playable list) so later pages
// cost zero requests. A work is dropped only on positive evidence:
// an answered sources/detail page with netdisk resources and no
// online section/chapters. Unknowns (timeout, block, ambiguous
// answer) stay visible rather than emptying the catalog on a guess;
// they are re-probed on the next load because no verdict was stored.
const (
	ddysPrefilterConcurrency = 6
	ddysPrefilterItemTimeout = 4 * time.Second
	ddysPrefilterBudget      = 10 * time.Second
)

type ddysPlayableVerdict int

const (
	ddysVerdictUnknown ddysPlayableVerdict = iota
	ddysVerdictPlayable
	ddysVerdictNetdiskOnly
)

// ddysKnownVerdict returns the persisted verdict for slug, if any.
func (d *Downloader) ddysKnownVerdict(id string) ddysPlayableVerdict {
	store := d.ddysEnsureNetdiskOnlyLoaded()
	if store == nil {
		return ddysVerdictUnknown
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	id = strings.TrimSpace(id)
	if at, exists := store.entries[id]; exists &&
		at >= time.Now().Add(-ddysNetdiskOnlyMaxAge).Unix() {
		return ddysVerdictNetdiskOnly
	}
	if at, exists := store.playable[id]; exists &&
		at >= time.Now().Add(-ddysPlayableMaxAge).Unix() {
		return ddysVerdictPlayable
	}
	return ddysVerdictUnknown
}

// ddysProbeVerdict judges one work from its sources document and
// detail page (either may be empty when that fetch failed). Online
// evidence in either document — parsed chapters or an online-play
// section — always wins; a netdisk verdict needs positive evidence
// and no online evidence anywhere. Split out of the fetch loop so
// the 他鄉的童年 (playable variety) and 夜玲瓏 (netdisk-only)
// shapes are fixture-testable without the live site.
func ddysProbeVerdict(sourcesBody, detailBody, base, id string) ddysPlayableVerdict {
	netdiskEvidence := false
	if sourcesBody != "" {
		if chapters := ddysChaptersFromJSON(sourcesBody, base, id,
			ddysDetailURLForBase(base, id)); len(chapters) > 0 {
			return ddysVerdictPlayable
		}
		if value, isJSON := ddysDecodeJSON(sourcesBody); isJSON {
			if object, ok := value.(map[string]any); ok &&
				ddysObjectNetdiskOnly(object, base) {
				netdiskEvidence = true
			}
		}
	}
	if detailBody != "" {
		if _, chapters, _ := parseDDYSDetailHTML(detailBody, base, id); len(chapters) > 0 {
			return ddysVerdictPlayable
		}
		text := providerHTMLPlainText(detailBody)
		if ddysPageOnlineEvidence(text) {
			// The site shows an online-play section even though
			// chapter parsing found nothing: playable, never
			// excluded on a parser miss.
			return ddysVerdictPlayable
		}
		if ddysPageNetdiskOnlyEvidence(text) {
			netdiskEvidence = true
		}
	}
	if netdiskEvidence {
		return ddysVerdictNetdiskOnly
	}
	return ddysVerdictUnknown
}

// ddysProbePlayable checks one work's sources/detail evidence. The
// sources API is tried first (one small JSON answer); the detail
// page is always consulted before a netdisk verdict is returned,
// because its 在线播放/在线观看 section is the ground truth and a
// sources-shape misread must not exclude a playable work.
// Mirrors are tried only when a base does not answer at all.
func (d *Downloader) ddysProbePlayable(ctx context.Context, id string) ddysPlayableVerdict {
	if !validDDYSID(id) {
		return ddysVerdictUnknown
	}
	for _, base := range ddysBases() {
		if ctx.Err() != nil {
			return ddysVerdictUnknown
		}
		answered := false
		sourcesBody, detailBody := "", ""
		if body, err := d.ddysFetch(ctx, ddysAPISourcesURL(base, id), base+"/"); err == nil {
			answered = true
			sourcesBody = body
			if verdict := ddysProbeVerdict(sourcesBody, "", base, id); verdict == ddysVerdictPlayable {
				return verdict
			}
		}
		if body, err := d.ddysFetch(ctx, ddysDetailURLForBase(base, id), base+"/"); err == nil {
			answered = true
			detailBody = body
		}
		if answered {
			return ddysProbeVerdict(sourcesBody, detailBody, base, id)
		}
	}
	return ddysVerdictUnknown
}

// ddysPrefilterNetdiskOnly drops exclusion-listed works and probes
// unknown works on the page before display. Works whose catalog
// remark already carries a line count are playable evidence and
// skip the probe.
func (d *Downloader) ddysPrefilterNetdiskOnly(ctx context.Context, items []Drama) []Drama {
	items = d.ddysFilterNetdiskOnly(items)
	if len(items) == 0 {
		return items
	}
	type probe struct {
		index   int
		verdict ddysPlayableVerdict
	}
	unknown := make([]int, 0, len(items))
	for index, item := range items {
		if ddysLinesPattern.MatchString(item.Remark) {
			continue
		}
		if d.ddysKnownVerdict(item.SourceID) == ddysVerdictUnknown {
			unknown = append(unknown, index)
		}
	}
	if len(unknown) == 0 {
		return items
	}
	budgetCtx, cancel := context.WithTimeout(ctx, ddysPrefilterBudget)
	defer cancel()
	results := make(chan probe, len(unknown))
	semaphore := make(chan struct{}, ddysPrefilterConcurrency)
	var workers sync.WaitGroup
	for _, index := range unknown {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			select {
			case semaphore <- struct{}{}:
			case <-budgetCtx.Done():
				results <- probe{index: index}
				return
			}
			defer func() { <-semaphore }()
			itemCtx, cancelItem := context.WithTimeout(budgetCtx, ddysPrefilterItemTimeout)
			verdict := d.ddysProbePlayable(itemCtx, items[index].SourceID)
			cancelItem()
			results <- probe{index: index, verdict: verdict}
		}(index)
	}
	go func() { workers.Wait(); close(results) }()
	dropped := map[int]bool{}
	probed, netdisk := 0, 0
	for result := range results {
		probed++
		switch result.verdict {
		case ddysVerdictNetdiskOnly:
			dropped[result.index] = true
			netdisk++
			d.ddysRecordNetdiskOnly(items[result.index].SourceID)
		case ddysVerdictPlayable:
			d.ddysClearNetdiskOnly(items[result.index].SourceID)
		}
	}
	d.recordDiagnostic(diagnosticEvent{
		Level: "info", Event: "catalog.prefilter", Source: sourceDDYS,
		Message: fmt.Sprintf("items=%d unknown=%d probed=%d netdisk_dropped=%d",
			len(items), len(unknown), probed, netdisk),
	})
	if len(dropped) == 0 {
		return items
	}
	kept := make([]Drama, 0, len(items)-len(dropped))
	for index, item := range items {
		if !dropped[index] {
			kept = append(kept, item)
		}
	}
	return kept
}

var (
	// Share/ad chrome the detail page mixes into the flattened text
	// right after 主演 (Chen, 2026-12-20: 主演混入 分享/複製連結/X/
	// Telegram/Facebook/Pinterest/收藏/AD AD, and a bare AD at the
	// left of 《洛陽味道》). These tokens are never cast, genre or
	// synopsis content.
	ddysShareTokenPattern = regexp.MustCompile(`(?i)(?:分享|複製連結|复制链接|複製鏈接|复制链接|telegram|facebook|pinterest|twitter|whatsapp|收藏|加入書籤|加入书签)`)
	ddysADTokenPattern    = regexp.MustCompile(`(?i)(?:^|[\s·|/：:，,、\-—])(?:AD|廣告|广告)(?:$|[\s·|/：:，,、\-—])`)
	ddysXTokenPattern     = regexp.MustCompile(`(?:^|\s)X(?:\s|$)`)
)

// ddysCleanShareText strips share-button and ad-slot text from a
// metadata field or synopsis. Field values lose every share/AD
// token; a synopsis additionally loses the trailing share block
// (everything from the first share marker that is followed by
// another share/social token) so real prose before it survives.
func ddysCleanShareText(value string) string {
	if strings.Contains(value, "\n") {
		// Preserve the 又名/導演/主演 line structure of a synopsis.
		var lines []string
		for _, line := range strings.Split(value, "\n") {
			if cleaned := ddysCleanShareText(line); cleaned != "" {
				lines = append(lines, cleaned)
			}
		}
		return strings.Join(lines, "\n")
	}
	value = adultClean(value)
	if value == "" {
		return ""
	}
	if index := ddysShareTokenPattern.FindStringIndex(value); index != nil {
		tail := value[index[0]:]
		if len(ddysShareTokenPattern.FindAllString(tail, -1)) >= 2 ||
			ddysXTokenPattern.MatchString(tail) {
			value = strings.TrimSpace(value[:index[0]])
		}
	}
	hadShareChrome := ddysShareTokenPattern.MatchString(value) ||
		ddysADTokenPattern.MatchString(value)
	value = ddysShareTokenPattern.ReplaceAllString(value, " ")
	if hadShareChrome {
		// The share row's X (Twitter) button; a lone X in a real
		// title/cast value without share chrome is kept.
		value = ddysXTokenPattern.ReplaceAllString(value, " ")
	}
	for ddysADTokenPattern.MatchString(value) {
		value = ddysADTokenPattern.ReplaceAllString(value, " ")
	}
	value = adultClean(value)
	return strings.Trim(value, "·・|/：:，,、-— ")
}

// ddysCleanShareList cleans a name/tag list, dropping entries that
// are only share/ad chrome.
func ddysCleanShareList(values []string) []string {
	var out []string
	for _, value := range values {
		if cleaned := ddysCleanShareText(value); cleaned != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

func ddysFallbackChapter(id, detailURL string) Chapter {
	return Chapter{
		ID:             providerChapterID(sourceDDYS, id, "main"),
		Source:         sourceDDYS,
		Title:          "正片",
		VideoURL:       "adult-page://" + detailURL,
		PageURL:        detailURL,
		Referer:        detailURL,
		CurrentEpisode: rawEpisode(1),
	}
}

func ddysMergeDrama(primary, extra Drama) Drama {
	// Clean before comparing lengths: the HTML synopsis used to win
	// precisely because share/AD chrome made it longer than the API
	// synopsis (Chen, 2026-12-20).
	primary.Desc = ddysCleanShareText(primary.Desc)
	extra.Desc = ddysCleanShareText(extra.Desc)
	if primary.Desc == "" || len([]rune(extra.Desc)) > len([]rune(primary.Desc)) {
		primary.Desc, primary.Intro = extra.Desc, extra.Desc
	} else {
		primary.Intro = primary.Desc
	}
	if cover, _ := primary.Cover.(string); cover == "" {
		primary.Cover, primary.CoverURL = extra.Cover, extra.CoverURL
	}
	// Union cover candidates from both documents: a primary cover
	// that 404s (Chen: 《陳子昂》海報不顯示） must still fall back to
	// the HTML og:image / poster <img> instead of showing nothing.
	{
		seen := map[string]bool{}
		var candidates []string
		primaryCover, _ := primary.Cover.(string)
		extraCover, _ := extra.Cover.(string)
		for _, candidate := range append(
			append([]string{extraCover}, extra.CoverCandidates...),
			primary.CoverCandidates...) {
			candidate = strings.TrimSpace(candidate)
			if candidate != "" && candidate != primaryCover && !seen[candidate] {
				seen[candidate] = true
				candidates = append(candidates, candidate)
			}
		}
		if len(candidates) > 8 {
			candidates = candidates[:8]
		}
		primary.CoverCandidates = candidates
	}
	primary.Tags = ddysCleanShareList(primary.Tags)
	extra.Tags = ddysCleanShareList(extra.Tags)
	if primary.Score == "" {
		primary.Score = extra.Score
	}
	if primary.DoubanID == "" {
		primary.DoubanID = extra.DoubanID
	}
	if primary.IMDbID == "" {
		primary.IMDbID = extra.IMDbID
	}
	if primary.OnlineDate == "" {
		primary.OnlineDate = extra.OnlineDate
	}
	if primary.TypeName == "" {
		primary.TypeName = extra.TypeName
	}
	if primary.CategoryName == "" || primary.CategoryName == ddysSourceName {
		primary.CategoryName = extra.CategoryName
	}
	if primary.CategoryName == ddysSourceName {
		primary.CategoryName = primary.TypeName
	}
	seen := map[string]bool{}
	for _, tag := range primary.Tags {
		seen[tag] = true
	}
	for _, tag := range extra.Tags {
		if tag != "" && !seen[tag] {
			seen[tag] = true
			primary.Tags = append(primary.Tags, tag)
		}
	}
	return primary
}

// ---------------------------------------------------------------------------
// Generic JSON parsing. The API response shape is unconfirmed, so objects
// are matched by field-name aliases (case/underscore-insensitive) and the
// whole document is walked for candidate movie / episode objects instead
// of assuming one envelope layout.
// ---------------------------------------------------------------------------

func ddysNormalizeKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.ReplaceAll(key, "_", "")
	key = strings.ReplaceAll(key, "-", "")
	return key
}

func ddysNormalizedMap(object map[string]any) map[string]any {
	normalized := make(map[string]any, len(object))
	for key, value := range object {
		normalized[ddysNormalizeKey(key)] = value
	}
	return normalized
}

func ddysJSONText(value any) string {
	switch item := value.(type) {
	case string:
		return strings.TrimSpace(item)
	case json.Number:
		return item.String()
	case float64:
		return strconv.FormatFloat(item, 'f', -1, 64)
	case map[string]any:
		normalized := ddysNormalizedMap(item)
		for _, key := range []string{"url", "src", "name", "title", "value"} {
			if text := ddysJSONText(normalized[key]); text != "" {
				return text
			}
		}
	case []any:
		for _, entry := range item {
			if text := ddysJSONText(entry); text != "" {
				return text
			}
		}
	}
	return ""
}

func ddysMapString(object map[string]any, keys ...string) string {
	for _, key := range keys {
		if text := ddysJSONText(object[ddysNormalizeKey(key)]); text != "" {
			return text
		}
	}
	return ""
}

func ddysMapStrings(object map[string]any, keys ...string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(text string) {
		text = ddysCleanShareText(text)
		if text != "" && !seen[text] {
			seen[text] = true
			out = append(out, text)
		}
	}
	for _, key := range keys {
		switch value := object[ddysNormalizeKey(key)].(type) {
		case string:
			for _, part := range strings.FieldsFunc(value, func(r rune) bool {
				return r == '/' || r == ',' || r == '、' || r == '|' || r == '，'
			}) {
				add(part)
			}
		case []any:
			for _, entry := range value {
				add(ddysJSONText(entry))
			}
		}
	}
	return out
}

func ddysDecodeJSON(body string) (any, bool) {
	decoder := json.NewDecoder(strings.NewReader(strings.TrimSpace(body)))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return nil, false
	}
	return root, true
}

func ddysSlugFromValue(raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, `\/`, "/"))
	if raw == "" {
		return ""
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Path != "" {
		segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		for index := 0; index+1 < len(segments); index++ {
			if segments[index] == "movie" || segments[index] == "movies" {
				slug, unescapeErr := url.PathUnescape(segments[index+1])
				if unescapeErr == nil && validDDYSID(slug) {
					return slug
				}
				return ""
			}
		}
		if strings.Contains(raw, "/") {
			return ""
		}
	}
	if validDDYSID(raw) {
		return raw
	}
	return ""
}

// ddysDictionaryTitle reports whether a title is a genre/type/site
// dictionary word rather than a work. The site's genre list leaked
// into the catalog as poster cards under a 低端影視 chip (Chen,
// 2026-12-20); such entries must never become cards or categories.
func ddysDictionaryTitle(title string) bool {
	switch strings.ReplaceAll(adultClean(title), " ", "") {
	case ddysSourceName, "低端影视", "ddys", "動作", "动作", "科幻", "動畫", "动画",
		"動漫", "动漫", "喜劇", "喜剧", "愛情", "爱情", "劇情", "剧情", "恐怖",
		"驚悚", "惊悚", "懸疑", "悬疑", "犯罪", "戰爭", "战争", "歷史", "历史",
		"古裝", "古装", "武俠", "武侠", "奇幻", "冒險", "冒险", "家庭",
		"紀錄片", "纪录片", "電影", "电影", "電視劇", "电视剧", "劇集", "剧集",
		"綜藝", "综艺", "類型", "类型", "全部", "最新", "熱門", "热门":
		return true
	}
	return false
}

func ddysTypeName(raw string) string {
	value := strings.ToLower(adultClean(raw))
	if value == ddysSourceName || value == "低端影视" || value == "ddys" {
		// The site name is not a category: an API category field
		// carrying it became the 低端影視 chip.
		return ""
	}
	switch {
	case value == "":
		return ""
	case strings.Contains(value, "電影") || strings.Contains(value, "电影") ||
		value == "movie" || value == "film":
		return "電影"
	case strings.Contains(value, "電視劇") || strings.Contains(value, "电视剧") ||
		strings.Contains(value, "劇集") || strings.Contains(value, "剧集") ||
		value == "tv" || value == "series" || value == "drama":
		return "電視劇"
	case strings.Contains(value, "綜藝") || strings.Contains(value, "综艺") ||
		value == "variety" || value == "show":
		return "綜藝"
	case strings.Contains(value, "動漫") || strings.Contains(value, "动漫") ||
		strings.Contains(value, "動畫") || strings.Contains(value, "动画") ||
		value == "anime" || value == "animation":
		return "動漫"
	case strings.Contains(value, "紀錄") || strings.Contains(value, "纪录") ||
		value == "documentary":
		return "紀錄片"
	}
	if len([]rune(value)) <= 12 && !ddysDictionaryTitle(raw) {
		return adultClean(raw)
	}
	return ""
}

func ddysScoreText(raw string) string {
	score, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || score <= 0 || score > 10 {
		return ""
	}
	return strconv.FormatFloat(score, 'f', -1, 64)
}

func ddysYearText(raw string) string {
	return ddysYearPattern.FindString(raw)
}

func ddysDoubanIDText(raw string) string {
	if match := ddysDoubanIDPattern.FindStringSubmatch(raw); len(match) > 1 {
		return match[1]
	}
	raw = strings.TrimSpace(raw)
	if raw != "" && len(raw) >= 5 {
		for _, r := range raw {
			if r < '0' || r > '9' {
				return ""
			}
		}
		return raw
	}
	return ""
}

func ddysIMDbIDText(raw string) string {
	return strings.ToLower(ddysIMDbPattern.FindString(raw))
}

func ddysResolveCover(base, raw, slug string) (string, []string) {
	cover := ""
	raw = strings.TrimSpace(strings.ReplaceAll(raw, `\/`, "/"))
	if raw != "" {
		if !strings.Contains(raw, "/") && !strings.Contains(raw, ":") {
			// Bare filename: the site serves posters from img.ddys.io.
			cover = "https://img.ddys.io/movies/" + url.PathEscape(raw)
		} else {
			cover = adultSafeImageURL(base, raw)
		}
	}
	poster := ddysPosterURL(slug)
	if cover == "" {
		return poster, nil
	}
	if poster != "" && poster != cover {
		return cover, []string{poster}
	}
	return cover, nil
}

func ddysDramaFromJSONObject(object map[string]any, base string) (Drama, int, bool) {
	normalized := ddysNormalizedMap(object)
	title := adultClean(ddysMapString(normalized,
		"title", "name", "movie_title", "cn_title", "zh_title",
		"display_title", "original_title"))
	if title == "" {
		return Drama{}, 0, false
	}
	slug := ""
	for _, key := range []string{"slug", "url", "link", "detail_url", "path", "href",
		"movie_id", "id", "code", "key", "uuid"} {
		if slug = ddysSlugFromValue(ddysMapString(normalized, key)); slug != "" {
			break
		}
	}
	if slug == "" {
		return Drama{}, 0, false
	}
	// Dictionary entries (genres/types/regions: {name, slug} only) are
	// not works. A real catalog object carries at least one substantive
	// field; without this the genre list renders as poster cards.
	substantive := false
	for _, key := range []string{
		"poster", "poster_url", "cover", "cover_url", "image", "image_url",
		"img", "pic", "picture", "thumbnail", "thumb",
		"year", "release_year", "publish_year", "release_date", "date",
		"type", "type_name", "category", "category_name", "kind",
		"description", "desc", "intro", "synopsis", "overview", "summary",
		"douban_score", "douban_rating", "score", "rating",
		"episode_count", "total_episodes", "episodes_count", "total_episode",
		"douban_id", "imdb_id", "actors", "directors",
	} {
		if ddysMapString(normalized, key) != "" {
			substantive = true
			break
		}
	}
	if !substantive {
		return Drama{}, 0, false
	}
	score := 0
	cover, coverCandidates := ddysResolveCover(base, ddysMapString(normalized,
		"poster", "poster_url", "cover", "cover_url", "image", "image_url",
		"img", "pic", "picture", "thumbnail", "thumb", "backdrop", "backdrop_url"), slug)
	if cover != "" {
		score += 2
	}
	typeName := ddysTypeName(ddysMapString(normalized,
		"type", "type_name", "category", "category_name", "kind"))
	year := ddysYearText(ddysMapString(normalized,
		"year", "release_year", "publish_year", "release_date", "date", "online_date"))
	rating := ddysScoreText(ddysMapString(normalized,
		"douban_score", "douban_rating", "score", "rating", "rate", "imdb_score"))
	if rating != "" {
		score++
	}
	if year != "" {
		score++
	}
	if typeName != "" {
		score++
	}
	desc := ddysCleanShareText(providerHTMLPlainText(ddysMapString(normalized,
		"description", "desc", "intro", "synopsis", "overview", "summary", "plot", "content")))
	if desc != "" {
		score += 2
	}
	if ddysDictionaryTitle(title) && desc == "" && year == "" && rating == "" {
		// A genre/type dictionary entry that carried a type field
		// (so it passed the substantive check) is still not a work.
		return Drama{}, 0, false
	}
	doubanID := ddysDoubanIDText(ddysMapString(normalized, "douban_id", "doubanid", "douban"))
	imdbID := ddysIMDbIDText(ddysMapString(normalized, "imdb_id", "imdbid", "imdb"))
	if doubanID != "" || imdbID != "" {
		score++
	}
	tags := []string{}
	seenTags := map[string]bool{}
	addTags := func(values []string) {
		for _, tag := range values {
			tag = adultClean(tag)
			if tag != "" && len([]rune(tag)) <= 24 && !seenTags[tag] && len(tags) < 12 {
				seenTags[tag] = true
				tags = append(tags, tag)
			}
		}
	}
	if typeName != "" {
		addTags([]string{typeName})
	}
	addTags(ddysMapStrings(normalized, "genres", "genre", "tags", "categories"))
	addTags(ddysMapStrings(normalized, "region", "regions", "area", "country", "countries"))
	episodeCount := 0
	for _, key := range []string{"episode_count", "total_episodes", "episodes_count",
		"total_episode", "chapter_count", "episodes", "series_count"} {
		if count, err := strconv.Atoi(ddysMapString(normalized, key)); err == nil && count > 0 && count < 100000 {
			episodeCount = count
			break
		}
	}
	remarkParts := []string{}
	if year != "" {
		remarkParts = append(remarkParts, year)
	}
	if typeName != "" {
		remarkParts = append(remarkParts, typeName)
	}
	if lines := ddysMapString(normalized, "source_count", "line_count", "lines_count", "sources_count"); lines != "" {
		if count, err := strconv.Atoi(lines); err == nil && count > 0 {
			remarkParts = append(remarkParts, fmt.Sprintf("%d 條線路", count))
		}
	}
	drama := Drama{
		ID: providerDramaID(sourceDDYS, slug), Source: sourceDDYS, SourceID: slug,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(desc, 12000), Intro: truncate(desc, 12000),
		Cover: cover, CoverURL: cover, CoverCandidates: coverCandidates,
		ChannelName: ddysSourceName, CategoryName: typeName,
		TypeName: typeName, Score: rating, OnlineDate: year,
		DoubanID: doubanID, IMDbID: imdbID, Tags: tags,
		Remark:        strings.Join(remarkParts, " · "),
		ReleaseStatus: adultClean(ddysMapString(normalized, "status", "update_status", "release_status", "remark")),
		Badge:         truncate(adultClean(ddysMapString(normalized, "quality", "definition", "label", "badge")), 24),
	}
	if episodeCount > 0 {
		drama.TotalEpisode = episodeCount
		drama.EpisodeCount = episodeCount
	}
	// 又名 / 導演 / 主演 have no dedicated Drama fields; keep them at the
	// top of the synopsis so the detail page still shows them.
	prefix := []string{}
	if aka := ddysMapStrings(normalized, "aka", "alias", "aliases", "other_names", "also_known_as"); len(aka) > 0 {
		prefix = append(prefix, "又名："+strings.Join(aka, " / "))
	}
	if directors := ddysMapStrings(normalized, "directors", "director"); len(directors) > 0 {
		prefix = append(prefix, "導演："+strings.Join(directors, " / "))
	}
	if actors := ddysMapStrings(normalized, "actors", "actor", "cast", "starring", "stars"); len(actors) > 0 {
		prefix = append(prefix, "主演："+strings.Join(actors, " / "))
	}
	if len(prefix) > 0 {
		full := strings.Join(prefix, "\n")
		if desc != "" {
			full += "\n\n" + desc
		}
		drama.Desc = truncate(full, 12000)
		drama.Intro = drama.Desc
		score++
	}
	return drama, score, true
}

// ddysCollectJSONDramas walks the document collecting candidate movie
// objects in first-seen order, keeping the richest copy per slug. Nested
// episode/source/related blocks of a matched movie are not recursed into,
// so episode rows cannot masquerade as catalog entries. With
// excludeNetdiskOnly (catalog/search), a work the payload itself
// marks netdisk-only is dropped entirely (Chen, 2026-12-20); detail
// parsing keeps it so a stored favorite still opens with the
// no-online-source notice.
func ddysCollectJSONDramas(root any, base string, excludeNetdiskOnly bool) []Drama {
	type entry struct {
		drama   Drama
		score   int
		removed bool
	}
	positions := map[string]int{}
	excluded := map[string]bool{}
	var entries []entry
	var walk func(value any, depth int)
	walk = func(value any, depth int) {
		if depth > 12 || len(entries) >= ddysMaxCards {
			return
		}
		switch item := value.(type) {
		case map[string]any:
			if drama, score, ok := ddysDramaFromJSONObject(item, base); ok {
				if excludeNetdiskOnly && ddysObjectNetdiskOnly(item, base) {
					// Positive netdisk-only evidence in any copy
					// of the work excludes it, even if a thinner
					// copy was already collected.
					excluded[drama.SourceID] = true
					if index, exists := positions[drama.SourceID]; exists {
						entries[index].removed = true
					}
				} else if !excluded[drama.SourceID] {
					if index, exists := positions[drama.SourceID]; exists {
						if score > entries[index].score {
							entries[index] = entry{drama: drama, score: score}
						}
					} else {
						positions[drama.SourceID] = len(entries)
						entries = append(entries, entry{drama: drama, score: score})
					}
				}
				for key, child := range item {
					switch ddysNormalizeKey(key) {
					case "episodes", "sources", "playsources", "lines", "related",
						"recommendations", "recommends", "actors", "cast", "directors",
						"genres", "dictionaries", "dictionary", "types",
						"regions", "categories", "tags":
						continue
					}
					walk(child, depth+1)
				}
				return
			}
			for key, child := range item {
				switch ddysNormalizeKey(key) {
				case "genres", "dictionaries", "dictionary", "types",
					"regions", "categories", "tags":
					continue
				}
				walk(child, depth+1)
			}
		case []any:
			for _, child := range item {
				walk(child, depth+1)
			}
		}
	}
	walk(root, 0)
	items := make([]Drama, 0, len(entries))
	for _, entry := range entries {
		if !entry.removed {
			items = append(items, entry.drama)
		}
	}
	return items
}

func ddysJSONHasMore(root any, page, itemCount int) bool {
	more := itemCount >= 20
	var walk func(value any, depth int)
	walk = func(value any, depth int) {
		if depth > 8 {
			return
		}
		switch item := value.(type) {
		case map[string]any:
			normalized := ddysNormalizedMap(item)
			for _, key := range []string{"totalpages", "totalpage", "pages", "pagecount", "lastpage"} {
				if total, err := strconv.Atoi(ddysJSONText(normalized[key])); err == nil && total > page {
					more = true
				}
			}
			for _, key := range []string{"hasmore", "hasnext", "nextpage"} {
				text := strings.ToLower(ddysJSONText(normalized[key]))
				if text == "true" || text == "1" {
					more = true
				}
			}
			if next := ddysJSONText(normalized["next"]); next != "" && next != "null" {
				more = true
			}
			for _, key := range []string{"total", "count", "totalcount"} {
				if total, err := strconv.Atoi(ddysJSONText(normalized[key])); err == nil &&
					itemCount > 0 && total > page*itemCount {
					more = true
				}
			}
			for _, child := range item {
				walk(child, depth+1)
			}
		case []any:
			for _, child := range item {
				walk(child, depth+1)
			}
		}
	}
	walk(root, 0)
	return more
}

// parseDDYSAPICatalog excludes netdisk-only works the payload
// itself marks. A non-nil empty result means the page answered but
// every work on it was netdisk-only — a legitimate empty page the
// caller returns as-is instead of trying mirrors for the same page.
func parseDDYSAPICatalog(body, base string, page int) ([]Drama, bool) {
	root, ok := ddysDecodeJSON(body)
	if !ok {
		return nil, false
	}
	items := ddysCollectJSONDramas(root, base, true)
	if len(items) == 0 {
		if raw := ddysCollectJSONDramas(root, base, false); len(raw) > 0 {
			return []Drama{}, ddysJSONHasMore(root, page, len(raw))
		}
		return nil, false
	}
	return items, ddysJSONHasMore(root, page, len(items))
}

// ddysDetailBodyNetdiskOnly reports whether the API detail document
// itself marks the requested work netdisk-only (see
// ddysObjectNetdiskOnly), so the exclusion verdict does not depend
// on the sources document also answering.
func ddysDetailBodyNetdiskOnly(body, base, id string) bool {
	root, ok := ddysDecodeJSON(body)
	if !ok {
		return false
	}
	found := false
	var walk func(value any, depth int)
	walk = func(value any, depth int) {
		if found || depth > 12 {
			return
		}
		switch item := value.(type) {
		case map[string]any:
			if drama, _, isDrama := ddysDramaFromJSONObject(item, base); isDrama &&
				drama.SourceID == id && ddysObjectNetdiskOnly(item, base) {
				found = true
				return
			}
			for _, child := range item {
				walk(child, depth+1)
			}
		case []any:
			for _, child := range item {
				walk(child, depth+1)
			}
		}
	}
	walk(root, 0)
	return found
}

func parseDDYSAPIDetail(body, base, id string) (Drama, bool) {
	root, ok := ddysDecodeJSON(body)
	if !ok {
		return Drama{}, false
	}
	items := ddysCollectJSONDramas(root, base, false)
	for _, item := range items {
		if item.SourceID == id {
			return item, true
		}
	}
	// A single-object answer whose slug field we could not read still
	// describes the requested work; adopt it under the requested id.
	if len(items) == 1 {
		item := items[0]
		item.ID = providerDramaID(sourceDDYS, id)
		item.SourceID = id
		if cover, _ := item.Cover.(string); cover == "" {
			item.Cover = ddysPosterURL(id)
			item.CoverURL = item.Cover
		}
		return item, true
	}
	return Drama{}, false
}

type ddysEpisodeCandidate struct {
	Label string
	Line  string
	URL   string
	Order int
}

func ddysIsImageURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	path := strings.ToLower(parsed.Path)
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".svg", ".avif"} {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return false
}

// ddysIsNetdiskURL excludes cloud-drive / download links: the detail page
// lists download resources next to the online-play section, and only the
// latter is playable here. Hosts are matched by generic drive/download
// words in the hostname rather than a per-service list.
func ddysIsNetdiskURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return false
	}
	// Non-http schemes (download-manager links) are never playable.
	if colon := strings.Index(lower, ":"); colon > 0 {
		scheme := lower[:colon]
		if scheme != "http" && scheme != "https" && !strings.Contains(scheme, "/") {
			return true
		}
	}
	parsed, err := url.Parse(lower)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	for _, label := range strings.Split(host, ".") {
		switch label {
		case "pan", "drive", "download", "downloads":
			return true
		}
	}
	return strings.Contains(host, "pan") && strings.Contains(parsed.Path, "/s/")
}

func ddysIsMediaURL(raw string) bool {
	if !isProviderHTTPMediaURL(raw) || ddysIsNetdiskURL(raw) {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	path := strings.ToLower(parsed.Path)
	for _, ext := range []string{".m3u8", ".mp4", ".m4v", ".webm", ".mov", ".flv", ".ts"} {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return strings.Contains(path, "/stream") &&
		strings.Contains(strings.ToLower(parsed.RawQuery), "m3u8")
}

// ddysSafeFetchURL gates page fetches (play pages, iframe/embed targets):
// https only, no credentials, no loopback/private literal hosts.
func ddysSafeFetchURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsLoopback() && !ip.IsPrivate() &&
			!ip.IsLinkLocalUnicast() && !ip.IsUnspecified()
	}
	return true
}

func ddysResolveCandidateURL(base, raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, `\/`, "/"))
	raw = strings.Trim(raw, "\"'")
	if raw == "" || ddysIsNetdiskURL(raw) || ddysIsImageURL(raw) {
		return ""
	}
	resolved := adultResolvePlaybackURL(base, raw)
	if resolved == "" {
		// adultResolvePlaybackURL insists on https; keep an explicit
		// http media URL as-is (the media layer accepts http).
		if isProviderHTTPMediaURL(raw) {
			resolved = raw
		} else {
			return ""
		}
	}
	if ddysIsMediaURL(resolved) {
		if parsed, err := url.Parse(resolved); err == nil {
			if ip := net.ParseIP(parsed.Hostname()); ip != nil &&
				(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
				return ""
			}
		}
		return resolved
	}
	if !ddysSafeFetchURL(resolved) {
		return ""
	}
	return resolved
}

// ddysLooksLikePlayTarget reports whether a URL plausibly leads to
// playback (media file or a play/watch/episode page), as opposed to a
// detail, listing, or external reference link.
func ddysLooksLikePlayTarget(raw string) bool {
	if ddysIsMediaURL(raw) {
		return true
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	path := strings.ToLower(parsed.Path)
	for _, marker := range []string{"/play", "/watch", "/episode", "/player", "/embed", "/stream"} {
		if strings.Contains(path, marker) {
			return true
		}
	}
	query := parsed.Query()
	return query.Get("ep") != "" || query.Get("episode") != "" || query.Get("play") != ""
}

func ddysEpisodeLabelish(label string) bool {
	label = strings.TrimSpace(label)
	if label == "" {
		return false
	}
	// Bare dictionary/category words （劇集/剧集/電影…) are site
	// navigation, never an episode label: the nav "剧集" contains
	// 集 and was harvested as a fake sole chapter on netdisk-only
	// works, which then cleared their exclusion record every time
	// detail opened (Chen 2026-12-20: 《陳子昂》《洛陽味道》共1集
	// 集名「劇集」). A real stream URL is unaffected — callers only
	// drop candidates that are neither media nor play-targets.
	if ddysDictionaryTitle(label) {
		return false
	}
	if _, isLine := ddysLineLabelName(label); isLine {
		return true
	}
	if ikanbotEpisodeOrder(label, 0) > 0 {
		return true
	}
	for _, marker := range []string{"正片", "播放", "第", "集", "話", "话", "期", "EP", "ep"} {
		if strings.Contains(label, marker) {
			return true
		}
	}
	return false
}

func ddysGenericJSONKey(key string) bool {
	switch ddysNormalizeKey(key) {
	case "url", "link", "href", "src", "file", "playurl", "videourl",
		"streamurl", "m3u8", "sourceurl", "name", "title", "label",
		"source", "provider", "line", "server", "flag", "from",
		"poster", "cover", "image", "slug", "id", "type", "year",
		"score", "rating", "description", "desc":
		return true
	}
	return false
}

// ddysParsePlayListString parses a TVBox-style play list carried
// as one string: "第01集$url#第02集$url" (a bare "$url" entry is
// allowed). Returns label/URL pairs; anything without the $/#
// structure returns nil so ordinary text is never read as episodes.
func ddysParsePlayListString(value string) [][2]string {
	value = strings.TrimSpace(value)
	if !strings.Contains(value, "$") {
		return nil
	}
	var pairs [][2]string
	for _, entry := range strings.Split(value, "#") {
		label, raw, found := strings.Cut(strings.TrimSpace(entry), "$")
		if !found {
			continue
		}
		raw = strings.TrimSpace(raw)
		if raw == "" || ddysIsNetdiskURL(raw) {
			continue
		}
		if !strings.HasPrefix(raw, "http://") &&
			!strings.HasPrefix(raw, "https://") &&
			!strings.HasPrefix(raw, "/") {
			continue
		}
		pairs = append(pairs, [2]string{adultClean(label), raw})
	}
	return pairs
}

// ddysChaptersFromJSON generically extracts episode/line candidates from
// an API movie or sources document: {name,url} objects, line objects with
// nested episode arrays, {"第1集": url} maps, and bare media URL arrays.
// Download-resource and reference links are excluded.
func ddysChaptersFromJSON(body, base, id, detailURL string) []Chapter {
	root, ok := ddysDecodeJSON(body)
	if !ok {
		return nil
	}
	var candidates []ddysEpisodeCandidate
	order := 0
	add := func(label, line, raw string) {
		resolved := ddysResolveCandidateURL(base, raw)
		if resolved == "" {
			return
		}
		label = adultClean(label)
		line = adultClean(line)
		// The movie's own detail link is not an episode — unless
		// the entry itself is episode/line-labelled, which is how
		// a variety work's episodes can point back at the detail
		// URL with a source/episode query the play-target check
		// does not recognise (?source=1&e=1). Dropping those made
		// a playable work parse to zero chapters and read as
		// netdisk-only (他鄉的童年 第二季).
		if slug := ddysSlugFromValue(resolved); slug == id &&
			!ddysLooksLikePlayTarget(resolved) &&
			!ddysEpisodeLabelish(label) {
			return
		}
		if parsed, err := url.Parse(resolved); err == nil &&
			(parsed.Path == "" || parsed.Path == "/") && !ddysIsMediaURL(resolved) {
			return
		}
		for _, marker := range []string{"網盤", "网盘", "下載", "下载", "豆瓣", "IMDb", "imdb"} {
			if strings.Contains(label, marker) || strings.Contains(line, marker) {
				return
			}
		}
		if !ddysIsMediaURL(resolved) && !ddysLooksLikePlayTarget(resolved) &&
			!ddysEpisodeLabelish(label) && line == "" {
			return
		}
		order++
		candidates = append(candidates, ddysEpisodeCandidate{
			Label: label, Line: line, URL: resolved, Order: order,
		})
	}
	var walk func(value any, line string, depth int)
	walk = func(value any, line string, depth int) {
		if depth > 12 || len(candidates) >= ddysMaxChapters {
			return
		}
		switch item := value.(type) {
		case map[string]any:
			normalized := ddysNormalizedMap(item)
			label := ddysMapString(normalized,
				"name", "title", "label", "episode_name", "ep_name", "episode_title",
				"ep_title", "chapter_name", "chapter_title")
			ownLine := ddysMapString(normalized,
				"source", "provider", "line", "line_name", "server", "flag", "from",
				"source_name", "line_title", "provider_name")
			rawURL := ddysMapString(normalized,
				"play_url", "playurl", "video_url", "videourl", "stream_url",
				"streamurl", "m3u8", "m3u8_url", "mp4", "mp4_url", "hls", "hls_url",
				"video", "embed", "embed_url", "iframe", "iframe_url", "player",
				"player_url", "play", "watch_url", "url", "link", "href", "file",
				"src", "source_url", "address", "link_url", "target_url",
				"play_link", "watch", "stream", "file_url", "media_url", "media",
				"episode_url", "watch_link", "video_link", "stream_link")
			if rawURL == "" {
				// Embed/player HTML carried in a code field:
				// {"embed_code": "<iframe src=...>"}.
				if code := ddysMapString(normalized,
					"embed_code", "player_code", "iframe_code", "html", "code"); code != "" {
					if match := ddysIframePattern.FindStringSubmatch(code); len(match) > 1 {
						rawURL = match[1]
					} else if candidates := ddysMediaCandidates(code, base); len(candidates) > 0 {
						rawURL = candidates[0]
					}
				}
			}
			// An explicit episode-number field beside a pure line
			// label ({"name":"播放源1","episode":3,"url":...}) is
			// the episode identity; without it every episode of a
			// series collapses into one line chapter (Chen:
			// 《家族計畫》每季只有 1 集）.
			if rawURL != "" {
				if _, isLine := ddysLineLabelName(label); isLine || label == "" ||
					ikanbotQualityOnlyLabel(label) {
					for _, key := range []string{"episode", "episode_number",
						"episode_no", "ep", "ep_number", "number", "index",
						"sort", "seq", "episode_index"} {
						if number, err := strconv.Atoi(ddysMapString(normalized, key)); err == nil &&
							number > 0 && number < 100000 {
							if _, isLine := ddysLineLabelName(label); isLine && ownLine == "" {
								ownLine = label
							}
							label = fmt.Sprintf("第%d集", number)
							break
						}
					}
				}
				add(label, firstNonEmpty(ownLine, line), rawURL)
			}
			childLine := firstNonEmpty(ownLine, line)
			if label != "" && rawURL == "" {
				if _, _, isDrama := ddysDramaFromJSONObject(item, base); !isDrama {
					// {name: "ddys.io", episodes: [...]} — the name is
					// the line. A movie object's title is not.
					childLine = label
				}
			}
			for key, child := range item {
				switch ddysNormalizeKey(key) {
				case "poster", "cover", "image", "img", "pic", "thumbnail",
					"douban", "imdb", "related", "recommendations", "genres",
					"tags", "actors", "cast", "directors", "aka", "aliases":
					continue
				}
				if text, isText := child.(string); isText {
					// TVBox-style play list under a sources key:
					// {"play_list": "第01集$url#第02集$url"}.
					if pairs := ddysParsePlayListString(text); len(pairs) > 0 {
						listLine := childLine
						if _, isLine := ddysLineLabelName(key); isLine {
							listLine = key
						}
						for _, pair := range pairs {
							add(pair[0], listLine, pair[1])
						}
						continue
					}
					// {"第1集": "https://.../1.m3u8"} map form.
					if !ddysGenericJSONKey(key) &&
						(ddysEpisodeLabelish(key) || ddysIsMediaURL(ddysResolveCandidateURL(base, text))) {
						add(key, childLine, text)
					}
					continue
				}
				walk(child, childLine, depth+1)
			}
		case []any:
			for _, child := range item {
				if text, isText := child.(string); isText {
					if pairs := ddysParsePlayListString(text); len(pairs) > 0 {
						for _, pair := range pairs {
							add(pair[0], line, pair[1])
						}
						continue
					}
					if ddysIsMediaURL(ddysResolveCandidateURL(base, text)) {
						add("", line, text)
					}
					continue
				}
				walk(child, line, depth+1)
			}
		}
	}
	walk(root, "", 0)
	return ddysBuildChapters(id, detailURL, candidates)
}

// ddysLineLabelName reports whether a label is purely a play-line
// label （播放源1 / 播放來源 2 / 線路3 / 第1線路 / 播放源：ddys.io) and
// returns the line name to show as PlayLine. Such a label names a
// line, not an episode: its number must never become an episode
// number (Chen's movie detail showed 播放來源 1/2/3 as three
// episodes, 2026-12-19).
func ddysLineLabelName(label string) (string, bool) {
	label = adultClean(label)
	if label == "" {
		return "", false
	}
	if ddysPureLineLabelPat.MatchString(label) {
		return label, true
	}
	if match := ddysNamedLineLabelPat.FindStringSubmatch(label); len(match) > 1 {
		name := adultClean(match[1])
		// 播放源：第1集 names an episode, not a line.
		if name != "" && (ikanbotQualityOnlyLabel(name) ||
			(ikanbotEpisodeOrder(name, 0) == 0 && !ddysEpisodeLabelish(name))) {
			return name, true
		}
	}
	return "", false
}

// ddysParseEpisodeLabel splits a candidate label into its episode
// number, embedded line name, and the label with any line token
// removed. A pure line label has no episode; a combined label
// （播放源1 第2集 / 第2集 播放源1) yields episode 2 on line 播放源1.
func ddysParseEpisodeLabel(label string) (episode int, line string, pureLine bool, stripped string) {
	label = adultClean(label)
	if name, isLine := ddysLineLabelName(label); isLine {
		return 0, name, true, ""
	}
	stripped = label
	if token := ddysLineTokenPat.FindString(label); token != "" {
		line = adultClean(token)
		stripped = adultClean(strings.Trim(
			ddysLineTokenPat.ReplaceAllString(label, " "), " :：-·|/"))
	}
	// A quality token left beside the episode （播放源 2 (1080P)
	// 第01集 already loses it with the line token; "(1080P) 第01集"
	// and "第01集 1080P" do not) is resolution, not an episode:
	// ikanbotEpisodeOrder would otherwise read 1080 as the episode
	// and merge every episode of the line into one chapter.
	if cleaned := adultClean(strings.Trim(
		ddysQualityTokenPat.ReplaceAllString(stripped, " "), " :：-·|/()[]【】")); cleaned != "" {
		stripped = cleaned
	} else if line != "" {
		return 0, line, true, ""
	}
	if stripped == "" {
		if line != "" {
			return 0, line, true, ""
		}
		return 0, "", false, ""
	}
	return ikanbotEpisodeOrder(stripped, 0), line, false, stripped
}

func ddysEpisodeIdentity(label string, episode, index int) string {
	_, _, pureLine, stripped := ddysParseEpisodeLabel(label)
	if pureLine {
		// Every pure line label shares one identity: a movie's
		// 播放源1/2/3 are lines of a single chapter.
		return "line"
	}
	if episode > 0 {
		// Variety parts （上/下/加更/花絮/特輯） sharing one 期 number are
		// distinct episodes and must not collapse into one chapter.
		for _, marker := range []string{"上", "下", "加更", "花絮", "特輯", "特辑", "先導", "先导", "預告", "预告"} {
			if strings.Contains(stripped, marker) {
				return providerEpisodeIdentity(stripped, index)
			}
		}
		return fmt.Sprintf("ep:%d", episode)
	}
	return providerEpisodeIdentity(stripped, index)
}

func ddysCandidateRank(candidate ddysEpisodeCandidate) int {
	// Prefer direct media over play pages, HLS over progressive files.
	if ddysIsMediaURL(candidate.URL) {
		if strings.Contains(strings.ToLower(candidate.URL), ".m3u8") {
			return 0
		}
		return 1
	}
	return 2
}

// ddysBuildChapters groups candidates by episode identity: multiple lines
// for the same episode collapse into one chapter whose variants are the
// alternate media URLs (plain) and play pages ("page:<url>"). Pure line
// labels （播放源1/2/3) are lines of one chapter, never episodes: when
// every candidate is a line label they form a single 正片 chapter, and
// when episode-labelled candidates also exist the line candidates ride
// along as variants of the first episode instead of becoming fake
// episodes of their own.
func ddysBuildChapters(id, detailURL string, candidates []ddysEpisodeCandidate) []Chapter {
	// A pure line label repeated on the SAME line with distinct
	// URLs cannot be that line's single movie entry — it is a flat
	// per-episode list whose entries carry only the line name
	// (Chen, 2026-12-20: 《家族計畫》每季只有 1 集）. Number those
	// entries by their position within the line so each becomes an
	// episode and the other lines' same-position entries merge as
	// variants. A movie's distinct 播放源1/2/3 (one entry per line)
	// is untouched.
	{
		lineCounts := map[string]int{}
		lineOf := func(candidate ddysEpisodeCandidate) (string, bool) {
			label := adultClean(candidate.Label)
			if name, isLine := ddysLineLabelName(label); isLine {
				return firstNonEmpty(adultClean(candidate.Line), name), true
			}
			if (label == "" || ikanbotQualityOnlyLabel(label)) &&
				adultClean(candidate.Line) != "" {
				return adultClean(candidate.Line), true
			}
			return "", false
		}
		seen := map[string]bool{}
		for _, candidate := range candidates {
			if candidate.URL == "" || seen[candidate.URL] {
				continue
			}
			seen[candidate.URL] = true
			if line, ok := lineOf(candidate); ok {
				lineCounts[line]++
			}
		}
		positions := map[string]int{}
		seen = map[string]bool{}
		for index := range candidates {
			candidate := &candidates[index]
			if candidate.URL == "" || seen[candidate.URL] {
				continue
			}
			seen[candidate.URL] = true
			line, ok := lineOf(*candidate)
			if !ok || lineCounts[line] < 2 {
				continue
			}
			positions[line]++
			if candidate.Line == "" {
				candidate.Line = line
			}
			candidate.Label = fmt.Sprintf("第%d集", positions[line])
		}
	}
	type group struct {
		identity string
		episode  int
		order    int
		lineOnly bool
		members  []ddysEpisodeCandidate
	}
	// One unnamed (or quality-only) entry per line is that line's
	// movie entry; several unnamed entries on the same line are
	// distinct episodes and keep their positional identity.
	unlabeledLineCounts := map[string]int{}
	for _, candidate := range candidates {
		label := adultClean(candidate.Label)
		if (label == "" || ikanbotQualityOnlyLabel(label)) && adultClean(candidate.Line) != "" {
			unlabeledLineCounts[adultClean(candidate.Line)]++
		}
	}
	groups := map[string]*group{}
	var ordered []*group
	seenURLs := map[string]bool{}
	for index, candidate := range candidates {
		if candidate.URL == "" || seenURLs[candidate.URL] {
			continue
		}
		seenURLs[candidate.URL] = true
		episode, lineName, pureLine, stripped := ddysParseEpisodeLabel(candidate.Label)
		if pureLine {
			if lineName != "" {
				candidate.Line = lineName
			}
		} else if candidate.Line == "" && lineName != "" {
			candidate.Line = lineName
		}
		label := adultClean(candidate.Label)
		if !pureLine && (label == "" || ikanbotQualityOnlyLabel(label)) &&
			candidate.Line != "" && unlabeledLineCounts[adultClean(candidate.Line)] == 1 {
			pureLine = true
			episode = 0
			stripped = ""
		}
		identity := "line"
		if !pureLine {
			identity = ddysEpisodeIdentity(stripped, episode, index)
		}
		existing, found := groups[identity]
		if !found {
			existing = &group{
				identity: identity, episode: episode,
				order: candidate.Order, lineOnly: pureLine,
			}
			groups[identity] = existing
			ordered = append(ordered, existing)
		}
		existing.members = append(existing.members, candidate)
		if len(ordered) >= ddysMaxChapters {
			break
		}
	}
	// Mixed episode + line candidates: the line entries are alternate
	// lines (variants), not extra episodes.
	if len(ordered) > 1 {
		var lineGroup *group
		var rest []*group
		for _, item := range ordered {
			if item.lineOnly {
				lineGroup = item
			} else {
				rest = append(rest, item)
			}
		}
		if lineGroup != nil && len(rest) > 0 {
			target := rest[0]
			for _, item := range rest {
				if item.episode > 0 && (target.episode == 0 || item.episode < target.episode) {
					target = item
				}
			}
			target.members = append(target.members, lineGroup.members...)
			ordered = rest
		}
	}
	sort.SliceStable(ordered, func(left, right int) bool {
		a, b := ordered[left], ordered[right]
		if a.episode > 0 && b.episode > 0 && a.episode != b.episode {
			return a.episode < b.episode
		}
		if (a.episode > 0) != (b.episode > 0) {
			return a.episode > 0
		}
		return a.order < b.order
	})
	episodeCounts := map[int]int{}
	for _, item := range ordered {
		if item.episode > 0 {
			episodeCounts[item.episode]++
		}
	}
	chapters := make([]Chapter, 0, len(ordered))
	for position, item := range ordered {
		members := append([]ddysEpisodeCandidate(nil), item.members...)
		sort.SliceStable(members, func(left, right int) bool {
			if ddysCandidateRank(members[left]) != ddysCandidateRank(members[right]) {
				return ddysCandidateRank(members[left]) < ddysCandidateRank(members[right])
			}
			return members[left].Order < members[right].Order
		})
		primary := members[0]
		var variants []string
		for _, member := range members[1:] {
			if ddysIsMediaURL(member.URL) {
				variants = append(variants, member.URL)
			} else {
				variants = append(variants, "page:"+member.URL)
			}
		}
		// The title comes from the first real episode label; a pure
		// line label （播放源1) is the PlayLine, never the title.
		title := ""
		for _, member := range members {
			_, _, memberPureLine, memberStripped := ddysParseEpisodeLabel(member.Label)
			if !memberPureLine && memberStripped != "" &&
				!ikanbotQualityOnlyLabel(memberStripped) {
				title = memberStripped
				break
			}
		}
		if title == "" {
			if len(ordered) == 1 {
				title = "正片"
			} else if item.episode > 0 {
				title = fmt.Sprintf("第%d集", item.episode)
			} else {
				title = fmt.Sprintf("第%d集", position+1)
			}
		}
		current := position + 1
		if item.episode > 0 && episodeCounts[item.episode] == 1 {
			current = item.episode
		}
		chapter := Chapter{
			ID:               providerChapterID(sourceDDYS, id, item.identity),
			Source:           sourceDDYS,
			Title:            truncate(title, 128),
			PageURL:          detailURL,
			Referer:          detailURL,
			PlayLine:         truncate(primary.Line, 64),
			PlaybackVariants: variants,
			CurrentEpisode:   rawEpisode(current),
		}
		if ddysIsMediaURL(primary.URL) {
			chapter.VideoURL = primary.URL
		} else {
			chapter.PageURL = primary.URL
			chapter.VideoURL = "adult-page://" + primary.URL
		}
		chapters = append(chapters, chapter)
	}
	return chapters
}

// ---------------------------------------------------------------------------
// HTML parsing: homepage/category/search cards and the detail page.
// ---------------------------------------------------------------------------

func ddysSlugFromHref(href, base string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	resolved := adultResolvePlaybackURL(base, href)
	if resolved == "" {
		return ""
	}
	parsed, err := url.Parse(resolved)
	if err != nil || !ddysIsSiteHost(parsed.Hostname()) {
		return ""
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) != 2 || (segments[0] != "movie" && segments[0] != "movies") {
		return ""
	}
	slug, err := url.PathUnescape(segments[1])
	if err != nil || !validDDYSID(slug) {
		return ""
	}
	return slug
}

func ddysCardImage(card *htmlnet.Node, base string) string {
	for _, node := range providerHTMLNodes(card, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "img"
	}) {
		for _, attr := range []string{"data-src", "data-original", "data-lazy-src", "src"} {
			raw := strings.TrimSpace(providerHTMLAttr(node, attr))
			if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") {
				continue
			}
			if cover := adultSafeImageURL(base, raw); cover != "" &&
				adultImageCandidateScore(cover, 0, 0, providerHTMLAttr(node, "class")) >= 0 {
				return cover
			}
		}
		if srcset := providerHTMLAttr(node, "srcset"); srcset != "" {
			for _, candidate := range adultImageSrcsetCandidates(srcset) {
				if cover := adultSafeImageURL(base, candidate); cover != "" {
					return cover
				}
			}
		}
	}
	return ""
}

func ddysCleanCardTitle(title string) string {
	title = adultClean(title)
	// Card text often concatenates title + year + type + score + lines;
	// strip those trailing fragments when the title came from raw text.
	title = ddysLinesPattern.ReplaceAllString(title, " ")
	title = regexp.MustCompile(`\s*(?:19|20)[0-9]{2}\s*(?:·|・|\|)?\s*(?:電影|电影|劇集|剧集|電視劇|电视剧|綜藝|综艺|動漫|动漫)?\s*(?:[0-9]\.[0-9]\s*分?)?\s*$`).ReplaceAllString(title, "")
	title = regexp.MustCompile(`\s*[0-9]\.[0-9]\s*分?\s*$`).ReplaceAllString(title, "")
	return strings.TrimSpace(title)
}

// parseDDYSCards parses catalog/search cards, dropping netdisk-only
// works the card itself marks （僅網盤 badge, or a 網盤 badge with no
// line count — Chen, 2026-12-20). A non-nil empty result means cards
// answered but every one was netdisk-only.
func parseDDYSCards(body, base string) []Drama {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var items []Drama
	positions := map[string]int{}
	excluded := map[string]bool{}
	anchors := providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	})
	for _, anchor := range anchors {
		slug := ddysSlugFromHref(providerHTMLAttr(anchor, "href"), base)
		if slug == "" {
			continue
		}
		// Climb to the smallest card ancestor that still belongs to this
		// slug alone (a grid container holding many cards is too far).
		card := anchor
		for parent, depth := anchor.Parent, 0; parent != nil && depth < 5; parent, depth = parent.Parent, depth+1 {
			if parent.Type != htmlnet.ElementNode {
				continue
			}
			switch parent.Data {
			case "div", "article", "li", "section":
			default:
				continue
			}
			otherSlug := false
			for _, sibling := range providerHTMLNodes(parent, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode && node.Data == "a"
			}) {
				if other := ddysSlugFromHref(providerHTMLAttr(sibling, "href"), base); other != "" && other != slug {
					otherSlug = true
					break
				}
			}
			if otherSlug {
				depth = 5
				break
			}
			if ddysCardImage(parent, base) != "" {
				card = parent
				depth = 5
			}
		}
		title := adultClean(providerHTMLAttr(anchor, "title"))
		if title == "" {
			title = adultClean(providerHTMLAttr(anchor, "aria-label"))
		}
		if title == "" {
			for _, node := range providerHTMLNodes(card, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode && node.Data == "img"
			}) {
				if alt := adultClean(providerHTMLAttr(node, "alt")); alt != "" {
					title = alt
					break
				}
			}
		}
		if title == "" {
			for _, tag := range []string{"h2", "h3", "h4"} {
				heading := adultHTMLFirst(card, func(node *htmlnet.Node) bool {
					return node.Type == htmlnet.ElementNode && node.Data == tag
				})
				if heading != nil {
					title = adultClean(providerHTMLText(heading))
					if title != "" {
						break
					}
				}
			}
		}
		if title == "" {
			title = ddysCleanCardTitle(providerHTMLText(anchor))
		}
		if title == "" {
			title = ddysCleanCardTitle(providerHTMLText(card))
		}
		if title == "" {
			title = slug
		}
		if ddysDictionaryTitle(title) {
			continue
		}
		cardText := providerHTMLText(card)
		if excluded[slug] || ddysCardNetdiskOnly(cardText) ||
			ddysExplicitNetdiskOnlyText(providerHTMLAttr(anchor, "title")) {
			// Netdisk-only card: never shown. A bare poster anchor
			// for the same slug collected earlier is removed below.
			excluded[slug] = true
			continue
		}
		cover := ddysCardImage(card, base)
		poster := ddysPosterURL(slug)
		var coverCandidates []string
		if cover == "" {
			cover = poster
		} else if poster != "" && poster != cover {
			coverCandidates = []string{poster}
		}
		year := ddysYearPattern.FindString(cardText)
		typeName := ""
		for _, marker := range []string{"電影", "电影", "劇集", "剧集", "電視劇", "电视剧", "綜藝", "综艺", "動漫", "动漫"} {
			if strings.Contains(cardText, marker) {
				typeName = ddysTypeName(marker)
				break
			}
		}
		rating := ""
		if match := ddysScorePattern.FindStringSubmatch(cardText); len(match) > 1 {
			rating = ddysScoreText(match[1])
		}
		if rating == "" {
			if match := ddysCardScorePat.FindStringSubmatch(" " + cardText + " "); len(match) > 1 {
				rating = ddysScoreText(match[1])
			}
		}
		remarkParts := []string{}
		if year != "" {
			remarkParts = append(remarkParts, year)
		}
		if typeName != "" {
			remarkParts = append(remarkParts, typeName)
		}
		if match := ddysLinesPattern.FindStringSubmatch(cardText); len(match) > 1 {
			remarkParts = append(remarkParts, match[1]+" 條線路")
		}
		var tags []string
		if typeName != "" {
			tags = []string{typeName}
		}
		drama := Drama{
			ID: providerDramaID(sourceDDYS, slug), Source: sourceDDYS, SourceID: slug,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover, CoverCandidates: coverCandidates,
			ChannelName: ddysSourceName, CategoryName: typeName,
			TypeName: typeName, Score: rating, OnlineDate: year, Tags: tags,
			Remark: strings.Join(remarkParts, " · "),
		}
		if index, exists := positions[slug]; exists {
			// Keep the richer copy (real title / cover beats a bare link).
			existing := items[index]
			if (existing.Title == slug && title != slug) ||
				(existing.Score == "" && rating != "") {
				items[index] = drama
			}
			continue
		}
		positions[slug] = len(items)
		items = append(items, drama)
		if len(items) >= ddysMaxCards {
			break
		}
	}
	if len(excluded) > 0 {
		kept := make([]Drama, 0, len(items))
		for _, item := range items {
			if !excluded[item.SourceID] {
				kept = append(kept, item)
			}
		}
		items = kept
	}
	return items
}

func ddysDetailTitle(body string, document *htmlnet.Node) string {
	title := adultClean(adultMetaValue(body, "og:title"))
	if title == "" {
		if heading := adultHTMLFirst(document, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "h1"
		}); heading != nil {
			title = adultClean(providerHTMLText(heading))
		}
	}
	if title == "" {
		if match := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`).FindStringSubmatch(body); len(match) > 1 {
			title = adultClean(match[1])
		}
	}
	// Strip site-name suffixes like "片名 - 低端影視" / "片名 | ddys.io".
	for _, separator := range []string{" - ", " | ", " – ", " — ", "_"} {
		if index := strings.LastIndex(title, separator); index > 0 {
			suffix := strings.ToLower(title[index+len(separator):])
			if strings.Contains(suffix, "低端") || strings.Contains(suffix, "ddys") ||
				strings.Contains(suffix, "dduanys") || strings.Contains(suffix, "影視") ||
				strings.Contains(suffix, "影视") {
				title = strings.TrimSpace(title[:index])
			}
		}
	}
	return title
}

func ddysTextField(text string, labels []string, stopLabels []string) string {
	for _, label := range labels {
		pattern := regexp.MustCompile(regexp.QuoteMeta(label) + `\s*[:：]?\s*(.{1,160}?)(?:\s+(?:` +
			strings.Join(stopLabels, "|") + `)(?:\s*[:：]|\s|$)|\s+(?:(?:19|20)[0-9]{2}\s*[·・|]|豆瓣|IMDb)|$)`)
		if match := pattern.FindStringSubmatch(text); len(match) > 1 {
			value := adultClean(match[1])
			value = strings.Trim(value, "·・|/ ")
			if value != "" {
				return value
			}
		}
	}
	return ""
}

// ddysDetailCover collects poster candidates from the detail page:
// og/twitter image first, then poster-like <img> elements (lazy-load
// attributes and srcset included), then the img.ddys.io pattern and
// its extension variants. Chen's 《陳子昂》 showed no poster when
// only og:image + the guessed .webp were consulted; a page <img>
// that actually renders on the site is the ground truth.
func ddysDetailCover(body string, document *htmlnet.Node, base, id string) (string, []string) {
	type scored struct {
		address string
		score   int
		order   int
	}
	var choices []scored
	seen := map[string]bool{}
	order := 0
	add := func(raw string, score int) {
		address := adultSafeImageURL(base, raw)
		if address == "" || seen[address] {
			return
		}
		if adultImageCandidateScore(address, 0, 0, "") < 0 {
			return
		}
		seen[address] = true
		order++
		choices = append(choices, scored{address, score, order})
	}
	add(adultMetaValue(body, "og:image"), 100)
	add(adultMetaValue(body, "twitter:image"), 95)
	for _, node := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "img"
	}) {
		context := strings.ToLower(providerHTMLAttr(node, "class") + " " +
			providerHTMLAttr(node, "alt") + " " + providerHTMLAttr(node, "id"))
		for _, marker := range []string{"logo", "icon", "avatar", "share",
			"social", "qr", "banner", "ad-", "-ad", "advert"} {
			if strings.Contains(context, marker) {
				context = ""
				break
			}
		}
		if context == "" && providerHTMLAttr(node, "class") != "" {
			continue
		}
		score := 10
		for _, marker := range []string{"poster", "cover", "thumb"} {
			if strings.Contains(context, marker) {
				score += 40
			}
		}
		for _, attr := range []string{"data-src", "data-original", "data-lazy-src", "src"} {
			raw := strings.TrimSpace(providerHTMLAttr(node, attr))
			if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") {
				continue
			}
			bonus := 0
			if strings.Contains(raw, "img.ddys.io") || strings.Contains(raw, id) {
				bonus = 30
			}
			add(raw, score+bonus)
			break
		}
		if srcset := providerHTMLAttr(node, "srcset"); srcset != "" {
			for _, candidate := range adultImageSrcsetCandidates(srcset) {
				add(candidate, score)
			}
		}
	}
	sort.SliceStable(choices, func(left, right int) bool {
		if choices[left].score != choices[right].score {
			return choices[left].score > choices[right].score
		}
		return choices[left].order < choices[right].order
	})
	var addresses []string
	for _, choice := range choices {
		addresses = append(addresses, choice.address)
	}
	poster := ddysPosterURL(id)
	for _, variant := range []string{poster,
		"https://img.ddys.io/movies/" + url.PathEscape(id) + ".jpg",
		"https://img.ddys.io/movies/" + url.PathEscape(id) + ".png"} {
		if variant == "" {
			continue
		}
		found := false
		for _, address := range addresses {
			if address == variant {
				found = true
			}
		}
		if !found {
			addresses = append(addresses, variant)
		}
	}
	if len(addresses) == 0 {
		return "", nil
	}
	candidates := addresses[1:]
	if len(candidates) > 8 {
		candidates = candidates[:8]
	}
	return addresses[0], candidates
}

func parseDDYSDetailHTML(body, base, id string) (Drama, []Chapter, bool) {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return Drama{}, nil, false
	}
	title := ddysDetailTitle(body, document)
	if title == "" {
		return Drama{}, nil, false
	}
	detailURL := ddysDetailURLForBase(base, id)
	text := providerHTMLText(document)
	cover, coverCandidates := ddysDetailCover(body, document, base, id)
	// 年份·地區·類型 line, e.g. "2024 · 中國大陸 · 電視劇".
	year, region, typeName := "", "", ""
	metaLine := regexp.MustCompile(`((?:19|20)[0-9]{2})\s*[·・|/]\s*([^\s·・|/]{2,12})\s*[·・|/]\s*(電影|电影|劇集|剧集|電視劇|电视剧|綜藝|综艺|動漫|动漫|紀錄片|纪录片)`)
	if match := metaLine.FindStringSubmatch(text); len(match) > 3 {
		year, region, typeName = match[1], match[2], ddysTypeName(match[3])
	}
	if year == "" {
		year = ddysYearText(ddysTextField(text,
			[]string{"年份", "上映年份", "年代"},
			[]string{"地區", "地区", "類型", "类型", "導演", "导演", "主演"}))
	}
	if region == "" {
		region = ddysTextField(text,
			[]string{"地區", "地区", "國家", "国家", "產地", "产地"},
			[]string{"類型", "类型", "題材", "题材", "導演", "导演", "主演", "語言", "语言"})
	}
	if typeName == "" {
		typeName = ddysTypeName(ddysTextField(text,
			[]string{"類型", "类型"},
			[]string{"題材", "题材", "導演", "导演", "主演", "年份", "地區", "地区"}))
	}
	rating := ""
	if match := ddysScorePattern.FindStringSubmatch(text); len(match) > 1 {
		rating = ddysScoreText(match[1])
	}
	doubanID := ddysDoubanIDText(text)
	imdbID := ddysIMDbIDText(text)
	stop := []string{"導演", "导演", "主演", "編劇", "编剧", "類型", "类型", "題材", "题材",
		"年份", "地區", "地区", "劇情介紹", "剧情介绍", "簡介", "简介", "在线播放", "在線播放",
		"分享", "複製連結", "复制链接", "Telegram", "Facebook", "Pinterest", "收藏", "AD"}
	aka := ddysCleanShareText(ddysTextField(text, []string{"又名", "別名", "别名"}, stop))
	directors := ddysCleanShareText(ddysTextField(text, []string{"導演", "导演"}, stop))
	actors := ddysCleanShareText(ddysTextField(text, []string{"主演", "演員", "演员"}, stop))
	genres := ddysCleanShareText(ddysTextField(text, []string{"題材", "题材"}, stop))
	// Synopsis: prefer the 劇情介紹 section, fall back to meta description.
	desc := ""
	if match := regexp.MustCompile(`(?:劇情介紹|剧情介绍|劇情簡介|剧情简介|內容簡介|内容简介|簡介|简介)\s*[:：]?\s*(.{20,1000}?)(?:在线播放|在線播放|播放源|網盤資源|网盘资源|相關推薦|相关推荐|猜你喜歡|猜你喜欢|$)`).FindStringSubmatch(text); len(match) > 1 {
		desc = ddysCleanShareText(match[1])
	}
	metaDesc := ddysCleanShareText(firstNonEmpty(
		adultMetaValue(body, "og:description"), adultMetaValue(body, "description")))
	if len([]rune(metaDesc)) > len([]rune(desc)) {
		desc = metaDesc
	}
	prefix := []string{}
	if aka != "" {
		prefix = append(prefix, "又名："+aka)
	}
	if directors != "" {
		prefix = append(prefix, "導演："+directors)
	}
	if actors != "" {
		prefix = append(prefix, "主演："+actors)
	}
	if len(prefix) > 0 {
		full := strings.Join(prefix, "\n")
		if desc != "" {
			full += "\n\n" + desc
		}
		desc = full
	}
	tags := []string{}
	seenTags := map[string]bool{}
	for _, tag := range append([]string{typeName, region},
		strings.FieldsFunc(genres, func(r rune) bool {
			return r == '/' || r == ',' || r == '、' || r == '|' || r == '，' || r == ' '
		})...) {
		tag = ddysCleanShareText(tag)
		if tag != "" && len([]rune(tag)) <= 24 && !seenTags[tag] && len(tags) < 12 {
			seenTags[tag] = true
			tags = append(tags, tag)
		}
	}
	drama := Drama{
		ID: providerDramaID(sourceDDYS, id), Source: sourceDDYS, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(desc, 12000), Intro: truncate(desc, 12000),
		Cover: cover, CoverURL: cover, CoverCandidates: coverCandidates,
		ChannelName: ddysSourceName, CategoryName: typeName,
		TypeName: typeName, Score: rating, OnlineDate: year, Tags: tags,
		DoubanID: doubanID, IMDbID: imdbID,
	}
	chapters := ddysChaptersFromDetailHTML(body, document, base, id, detailURL)
	return drama, chapters, true
}

// ddysChaptersFromDetailHTML harvests episode/play anchors and data-*
// media attributes from the detail page, excluding download resources,
// other titles' detail links, and reference sites.
func ddysChaptersFromDetailHTML(body string, document *htmlnet.Node, base, id, detailURL string) []Chapter {
	var candidates []ddysEpisodeCandidate
	order := 0
	add := func(label, raw string) {
		resolved := ddysResolveCandidateURL(base, raw)
		if resolved == "" {
			return
		}
		label = adultClean(label)
		for _, marker := range []string{"網盤", "网盘", "下載", "下载", "豆瓣", "IMDb", "imdb"} {
			if strings.Contains(label, marker) {
				return
			}
		}
		if slug := ddysSlugFromHref(resolved, base); slug != "" && slug != id {
			return // another title's card / recommendation
		}
		if !ddysIsMediaURL(resolved) && !ddysLooksLikePlayTarget(resolved) &&
			!ddysEpisodeLabelish(label) {
			return
		}
		if resolved == detailURL && !ddysEpisodeLabelish(label) {
			return
		}
		order++
		candidates = append(candidates, ddysEpisodeCandidate{
			Label: label, URL: resolved, Order: order,
		})
	}
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	}) {
		href := providerHTMLAttr(anchor, "href")
		if href == "" {
			continue
		}
		label := firstNonEmpty(providerHTMLAttr(anchor, "title"),
			providerHTMLAttr(anchor, "aria-label"), providerHTMLText(anchor))
		add(label, href)
	}
	for _, node := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode
	}) {
		for _, attr := range []string{
			"data-url", "data-src", "data-play", "data-hls", "data-video",
			"data-href", "data-link", "data-play-url", "data-episode-url",
			"data-watch-url", "data-stream-url",
		} {
			raw := providerHTMLAttr(node, attr)
			if raw == "" {
				continue
			}
			label := firstNonEmpty(providerHTMLAttr(node, "data-name"),
				providerHTMLAttr(node, "data-title"),
				providerHTMLAttr(node, "aria-label"),
				providerHTMLAttr(node, "title"), providerHTMLText(node))
			if episode := firstNonEmpty(providerHTMLAttr(node, "data-episode"),
				providerHTMLAttr(node, "data-ep")); episode != "" {
				if number, err := strconv.Atoi(strings.TrimSpace(episode)); err == nil && number > 0 {
					label = fmt.Sprintf("第%d集", number)
				}
			}
			if ddysIsMediaURL(ddysResolveCandidateURL(base, raw)) || ddysEpisodeLabelish(label) {
				add(label, raw)
			}
		}
	}
	chapters := ddysBuildChapters(id, detailURL, candidates)
	// An embedded player / direct media URL on the detail page
	// itself is a fallback route for the first chapter, not an
	// extra episode — and when no anchor candidates exist at all
	// it is the only chapter. (Titles whose play section is just
	// an iframe used to resolve to 沒有可用的播放網址.)
	var extras []string
	for _, media := range ddysMediaCandidates(body, detailURL) {
		extras = append(extras, media)
	}
	for _, match := range ddysIframePattern.FindAllStringSubmatch(body, -1) {
		if len(match) > 1 {
			if embed := ddysResolveCandidateURL(detailURL, match[1]); embed != "" &&
				ddysSafeFetchURL(embed) && !ddysIsMediaURL(embed) {
				extras = append(extras, "page:"+embed)
			}
		}
	}
	if len(chapters) == 0 {
		var mediaCandidates []ddysEpisodeCandidate
		for _, extra := range extras {
			order++
			mediaCandidates = append(mediaCandidates, ddysEpisodeCandidate{
				URL: strings.TrimPrefix(extra, "page:"), Order: order,
			})
		}
		return ddysBuildChapters(id, detailURL, mediaCandidates)
	}
	known := map[string]bool{chapters[0].VideoURL: true, chapters[0].PageURL: true}
	for _, variant := range chapters[0].PlaybackVariants {
		known[variant] = true
		known[strings.TrimPrefix(variant, "page:")] = true
	}
	for _, extra := range extras {
		if known[extra] || known[strings.TrimPrefix(extra, "page:")] {
			continue
		}
		known[extra] = true
		chapters[0].PlaybackVariants = append(chapters[0].PlaybackVariants, extra)
		if len(chapters[0].PlaybackVariants) >= 6 {
			break
		}
	}
	return chapters
}

// ddysMediaCandidates scans page text/scripts for m3u8/mp4 URLs (HLS
// first), reusing the adult providers' extraction helpers.
func ddysMediaCandidates(body, pageURL string) []string {
	normalized := strings.ReplaceAll(body, `\/`, "/")
	normalized = strings.ReplaceAll(normalized, `\u0026`, "&")
	var hls, progressive []string
	seen := map[string]bool{}
	add := func(raw string, target *[]string) {
		candidate := strings.TrimRight(strings.TrimSpace(raw), ".,;:)]}>\"'")
		resolved := ddysResolveCandidateURL(pageURL, candidate)
		if resolved == "" || !ddysIsMediaURL(resolved) || seen[resolved] {
			return
		}
		seen[resolved] = true
		*target = append(*target, resolved)
	}
	if found := adultFindM3U8(normalized, pageURL); found != "" {
		add(found, &hls)
	}
	if found := parseDataHLS(normalized, pageURL); found != "" {
		add(found, &hls)
	}
	for _, match := range adultM3U8Pattern.FindAllString(normalized, -1) {
		add(match, &hls)
	}
	for _, match := range ddysMP4Pattern.FindAllString(normalized, -1) {
		add(match, &progressive)
	}
	// Relative / protocol-relative media URLs in player configs
	// ({"url":"/hls/a/index.m3u8"}): the absolute-URL patterns
	// above never see them.
	for _, match := range ddysRelativeMediaPattern.FindAllStringSubmatch(normalized, -1) {
		if len(match) < 2 {
			continue
		}
		if strings.Contains(strings.ToLower(match[1]), ".m3u8") {
			add(match[1], &hls)
		} else {
			add(match[1], &progressive)
		}
	}
	candidates := append(hls, progressive...)
	if len(candidates) > 8 {
		candidates = candidates[:8]
	}
	return candidates
}

// ddysEmbedCandidates returns one layer of iframe/embed/player targets to
// scan when the play page itself carries no media URL.
func ddysEmbedCandidates(body, pageURL string) []string {
	var candidates []string
	seen := map[string]bool{pageURL: true}
	add := func(raw string) {
		resolved := ddysResolveCandidateURL(pageURL, raw)
		if resolved == "" || seen[resolved] || ddysIsMediaURL(resolved) {
			return
		}
		if !ddysSafeFetchURL(resolved) || ddysIsNetdiskURL(resolved) {
			return
		}
		seen[resolved] = true
		candidates = append(candidates, resolved)
	}
	for _, match := range ddysIframePattern.FindAllStringSubmatch(body, -1) {
		if len(match) > 1 {
			add(match[1])
		}
	}
	for _, match := range ddysAnchorHrefPat.FindAllStringSubmatch(body, -1) {
		if len(match) > 1 && ddysLooksLikePlayTarget(match[1]) {
			add(match[1])
		}
		if len(candidates) >= 4 {
			break
		}
	}
	if len(candidates) > 4 {
		candidates = candidates[:4]
	}
	return candidates
}

func (d *Downloader) ddysPrepareMedia(ctx context.Context, mediaURLs []string, referer string) (providerMedia, error) {
	var urls []string
	seen := map[string]bool{}
	for _, raw := range mediaURLs {
		resolved := ddysResolveCandidateURL(referer, raw)
		if resolved == "" || !ddysIsMediaURL(resolved) || seen[resolved] {
			continue
		}
		seen[resolved] = true
		urls = append(urls, resolved)
		if len(urls) >= 6 {
			break
		}
	}
	if len(urls) == 0 {
		return providerMedia{}, errors.New("低端影視沒有可用的播放線路")
	}
	credentials := &providerMediaCredentials{referer: referer, userAgent: adultUserAgent}
	media := providerMedia{
		URL: urls[0], Referer: referer, credentials: credentials,
		StandardHTTP: runtime.GOOS == "android",
	}
	for _, variant := range urls[1:] {
		media.Variants = append(media.Variants, providerMedia{
			URL: variant, Referer: referer, credentials: credentials,
			StandardHTTP: runtime.GOOS == "android",
		})
	}
	return d.prepareWebProviderMediaWithFallback(ctx, media, sourceDDYS, ddysSourceName)
}

// resolveDDYSMedia: direct media chapters prepare immediately; play-page
// chapters are fetched and scanned for m3u8/mp4, following one
// iframe/embed layer when needed. Referer is the detail page. The exact
// player structure is unconfirmed (see header comment), so every step
// degrades to the next candidate instead of failing hard.
func (d *Downloader) resolveDDYSMedia(ctx context.Context, task Task) (providerMedia, error) {
	chapter := task.Chapter
	sourceID := ""
	if source, id, ok := strings.Cut(strings.TrimSpace(task.DramaID), ":"); ok &&
		canonicalProviderSource(source) == sourceDDYS {
		sourceID = strings.TrimSpace(id)
	}
	if chapter.Source != sourceDDYS && sourceID == "" {
		return providerMedia{}, errors.New("低端影視播放分集資訊無效，請重新整理")
	}
	detailURL := ddysDetailURL(sourceID)
	referer := firstNonEmpty(chapter.Referer, detailURL, ddysBaseURL+"/")
	pageURL := strings.TrimSpace(chapter.PageURL)
	if pageURL == "" && strings.HasPrefix(chapter.VideoURL, "adult-page://") {
		pageURL = strings.TrimPrefix(chapter.VideoURL, "adult-page://")
	}
	if pageURL == "" {
		pageURL = detailURL
	}
	// Direct media first, with variant media as fallbacks.
	var directMedia []string
	if ddysIsMediaURL(chapter.VideoURL) {
		directMedia = append(directMedia, chapter.VideoURL)
	}
	var variantPages []string
	for _, variant := range chapter.PlaybackVariants {
		if strings.HasPrefix(variant, "page:") {
			variantPages = append(variantPages, strings.TrimPrefix(variant, "page:"))
		} else if ddysIsMediaURL(variant) {
			directMedia = append(directMedia, variant)
		} else if ddysSafeFetchURL(variant) {
			variantPages = append(variantPages, variant)
		}
	}
	var lastErr error
	blocked := false
	record := func(err error) {
		if err == nil {
			return
		}
		lastErr = err
		if ddysIsBlockedError(err) {
			blocked = true
		}
	}
	if len(directMedia) > 0 {
		media, err := d.ddysPrepareMedia(ctx, directMedia, referer)
		if err == nil {
			return media, nil
		}
		record(err)
		if ctx.Err() != nil {
			return providerMedia{}, ctx.Err()
		}
		// Stale direct URLs fall through to a fresh page scan.
	}
	// scanPage fetches one play/detail page and tries its media
	// candidates, then one iframe/embed layer.
	scanPage := func(page, pageReferer string) (providerMedia, bool) {
		if err := ctx.Err(); err != nil {
			return providerMedia{}, false
		}
		body, err := d.ddysFetch(ctx, page, pageReferer)
		if err != nil {
			record(err)
			return providerMedia{}, false
		}
		if candidates := ddysMediaCandidates(body, page); len(candidates) > 0 {
			media, err := d.ddysPrepareMedia(ctx, candidates, page)
			if err == nil {
				return media, true
			}
			record(err)
			if ctx.Err() != nil {
				return providerMedia{}, false
			}
		}
		// One iframe/embed layer, then a second nested player frame
		// when the first frame only delegates again. Bounded and
		// visited-set guarded; ad frames that yield no media are
		// skipped, never followed further.
		visited := map[string]bool{page: true}
		frontier := ddysEmbedCandidates(body, page)
		for depth := 0; depth < 2 && len(frontier) > 0; depth++ {
			var next []string
			for _, embed := range frontier {
				if visited[embed] {
					continue
				}
				visited[embed] = true
				if err := ctx.Err(); err != nil {
					return providerMedia{}, false
				}
				embedBody, err := d.ddysFetch(ctx, embed, page)
				if err != nil {
					record(err)
					continue
				}
				candidates := ddysMediaCandidates(embedBody, embed)
				if len(candidates) > 0 {
					media, err := d.ddysPrepareMedia(ctx, candidates, embed)
					if err == nil {
						return media, true
					}
					record(err)
					if ctx.Err() != nil {
						return providerMedia{}, false
					}
					continue
				}
				if depth == 0 {
					next = append(next, ddysEmbedCandidates(embedBody, embed)...)
				}
			}
			if len(next) > 4 {
				next = next[:4]
			}
			frontier = next
		}
		return providerMedia{}, false
	}
	pages := []string{}
	seenPages := map[string]bool{}
	addPage := func(page string) {
		page = strings.TrimSpace(page)
		if page != "" && ddysSafeFetchURL(page) && !seenPages[page] {
			seenPages[page] = true
			pages = append(pages, page)
		}
	}
	for _, page := range append(append([]string{}, variantPages...), pageURL, detailURL) {
		addPage(page)
	}
	for _, page := range pages {
		if media, ok := scanPage(page, referer); ok {
			return media, nil
		}
		if err := ctx.Err(); err != nil {
			return providerMedia{}, err
		}
	}
	// Fallback stages for a title whose stored chapter carries no
	// usable URL (Chen, 2026-12-20: 沒有可用的播放網址 while another
	// title played): the same detail page on each mirror base, then
	// the API movie/sources documents on every base, matching this
	// episode. Only reached after the stored pages failed, so a
	// normally resolving title costs no extra requests.
	if sourceID != "" && validDDYSID(sourceID) {
		for _, base := range ddysBases()[1:] {
			mirrorDetail := ddysDetailURLForBase(base, sourceID)
			if mirrorDetail == "" || seenPages[mirrorDetail] {
				continue
			}
			seenPages[mirrorDetail] = true
			if media, ok := scanPage(mirrorDetail, base+"/"); ok {
				return media, nil
			}
			if err := ctx.Err(); err != nil {
				return providerMedia{}, err
			}
		}
		episode := chapter.EpisodeString(1)
		for _, base := range ddysBases() {
			baseDetail := ddysDetailURLForBase(base, sourceID)
			for _, address := range []string{
				ddysAPISourcesURL(base, sourceID),
				ddysAPIMovieURL(base, sourceID),
			} {
				if err := ctx.Err(); err != nil {
					return providerMedia{}, err
				}
				body, err := d.ddysFetch(ctx, address, baseDetail)
				if err != nil {
					record(err)
					continue
				}
				// Direct media anywhere in the document first.
				if candidates := ddysMediaCandidates(body, address); len(candidates) > 0 {
					media, err := d.ddysPrepareMedia(ctx, candidates, baseDetail)
					if err == nil {
						return media, nil
					}
					record(err)
					if ctx.Err() != nil {
						return providerMedia{}, ctx.Err()
					}
				}
				chapters := ddysChaptersFromJSON(body, base, sourceID, baseDetail)
				var matched *Chapter
				for index := range chapters {
					if chapters[index].EpisodeString(index+1) == episode {
						matched = &chapters[index]
						break
					}
				}
				if matched == nil && len(chapters) == 1 {
					matched = &chapters[0]
				}
				if matched == nil {
					continue
				}
				var mediaURLs []string
				var apiPages []string
				collect := func(raw string) {
					raw = strings.TrimSpace(strings.TrimPrefix(raw, "page:"))
					raw = strings.TrimPrefix(raw, "adult-page://")
					if ddysIsMediaURL(raw) {
						mediaURLs = append(mediaURLs, raw)
					} else if ddysSafeFetchURL(raw) && !seenPages[raw] {
						apiPages = append(apiPages, raw)
					}
				}
				collect(matched.VideoURL)
				collect(matched.PageURL)
				for _, variant := range matched.PlaybackVariants {
					collect(variant)
				}
				if len(mediaURLs) > 0 {
					media, err := d.ddysPrepareMedia(ctx, mediaURLs, baseDetail)
					if err == nil {
						return media, nil
					}
					record(err)
					if ctx.Err() != nil {
						return providerMedia{}, ctx.Err()
					}
				}
				for _, page := range apiPages {
					seenPages[page] = true
					if media, ok := scanPage(page, baseDetail); ok {
						return media, nil
					}
					if err := ctx.Err(); err != nil {
						return providerMedia{}, err
					}
				}
			}
		}
	}
	if blocked {
		return providerMedia{}, ddysBlockedError()
	}
	if lastErr != nil {
		return providerMedia{}, ddysFriendlyFailure("低端影視播放解析失敗", lastErr)
	}
	if pageURL == detailURL && len(variantPages) == 0 && len(directMedia) == 0 {
		// The stored chapter was the detail-page fallback: the
		// site offered no online source for this title at all.
		return providerMedia{}, errors.New("低端影視目前沒有線上播放來源，站方可能僅提供網盤資源或尚未提供線上播放")
	}
	return providerMedia{}, errors.New("低端影視目前沒有可用的播放網址；站方可能要求驗證、封鎖請求或已變更播放器")
}

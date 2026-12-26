package core

// General （影視） sources added 2026-12-20/21 (Chen request):
// ppnix, gimyai劇迷 and 楓林網 （蛋蛋魔法， 好片嚴選， SA影視， 劇場TV
// and 123Kubo deleted outright at Chen's direction; only their
// retired identities remain).
// They join the primary
// general group (default on, old full-general profiles auto-granted
// in lib/local_profiles.dart).
//
// Evidence level: fixture-tested only. The shapes below come from
// the 2026-12-20 probe notes; catalog/search/play URL shapes marked
// untested are tried in order (first shape that parses cards wins)
// and playback extraction is generic HTML/player-JS m3u8/mp4
// harvesting. Nothing here bypasses a verification wall or paywall:
// a blocked or stream-less page fails formally and Chen's device
// verification is the ground truth before any of these counts as
// playable. 極速追劇 is deliberately NOT re-added: external evidence
// 2026-12-19 showed it down (504, stale cache), so playback cannot
// be guaranteed; its legacy identity stays retired.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	htmlnet "golang.org/x/net/html"
)

const (
	sourcePPNix  = "ppnix"
	sourceGimyAI = "gimyai"
	sourceMaple  = "maple"
	// 楓林網 resolve speed bounds (2026-12-22); see the early-exit
	// collection in resolveGeneralNewMedia. Quantified against
	// the old behaviour: per-page fetch budget 12s -> 6s, and a
	// hanging extra line no longer gates playback past 1.2s
	// (>=3 lines in) or 3.5s (>=1 line in).
	maplePageFetchTimeout = 6 * time.Second
	mapleResolveGrace     = 1200 * time.Millisecond
	mapleResolveHardCap   = 3500 * time.Millisecond
	mapleResolveMinLines  = 3
	// Retired identities only (deleted outright; see
	// retiredCatalogSource): no provider, catalog or search.
	sourceKubo      = "123kubo"
	sourceSA        = "sa"
	sourceDDMF      = "ddmf"
	sourceHaopian   = "haopian"
	sourceJuchangTV = "juchangtv"
)

var (
	ppnixBaseURL  = "https://www.ppnix.com"
	gimyAIBaseURL = "https://gimyai.tw"
	mapleBaseURL  = "https://8maple.st"
)

// isGeneralNewSource reports whether source is one of this batch.
func isGeneralNewSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourcePPNix, sourceGimyAI, sourceMaple:
		return true
	}
	return false
}

func generalNewName(source string) string {
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return "ppnix"
	case sourceGimyAI:
		return "gimyai劇迷"
	case sourceMaple:
		return "楓林網"
	}
	return "影視片源"
}

func generalNewBaseURL(source string) string {
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return ppnixBaseURL
	case sourceGimyAI:
		return gimyAIBaseURL
	case sourceMaple:
		return mapleBaseURL
	}
	return ""
}

// generalNewCategories mirrors each site's own main navigation
// (Chen screenshots): ppnix 電影/電視劇 （熱門電影 deleted;
// genre/area/year are filters, never chips) and gimyai's six
// categories. The host 全部 chip is the site
// 首頁 aggregate. Subcategories live in the 排序與篩選 panel
// (generalNewFilterGroups), never in the chip row. Category ids
// are semantic so a site renumbering cannot silently remap a
// stored selection; legacy ids normalize in
// generalNewNormalizeCategory.
func generalNewCategories(source string) []nativeCategory {
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return []nativeCategory{
			{ID: "movie", Name: "電影"},
			{ID: "tv", Name: "電視劇"},
		}
	case sourceGimyAI:
		return gimyCategories()
	case sourceMaple:
		return mapleCategories()
	}
	return nil
}

// generalNewNormalizeCategory maps legacy category ids (stored
// selections / cache keys from the first build) onto the current
// semantic ids, preserving what the user actually selected. No
// current source needs a mapping; retired sources never reach
// here (retiredCatalogSource fails them first).
func generalNewNormalizeCategory(source, category string) string {
	return strings.TrimSpace(category)
}

func validGeneralNewCategory(source, category string) bool {
	category = generalNewNormalizeCategory(source, category)
	if category == "" {
		return true
	}
	for _, item := range generalNewCategories(source) {
		if item.ID == category {
			return true
		}
	}
	return false
}

func generalNewCategoryName(source, category string) string {
	category = generalNewNormalizeCategory(source, category)
	for _, item := range generalNewCategories(source) {
		if item.ID == category {
			return item.Name
		}
	}
	return ""
}

var (
	ppnixIDPattern = regexp.MustCompile(`^(?:movie|tv)/[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	// gimyai detail addresses are /detail/{numeric id}.html.
	generalNewNumericIDPattern = regexp.MustCompile(`^[0-9]{1,12}$`)
)

func validGeneralNewID(source, id string) bool {
	id = strings.TrimSpace(id)
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return ppnixIDPattern.MatchString(id)
	case sourceGimyAI:
		return generalNewNumericIDPattern.MatchString(id)
	case sourceMaple:
		return mapleIDPattern.MatchString(id)
	}
	return false
}

// generalNewDetailURLs lists detail page shapes, evidenced first.
func generalNewDetailURLs(source, id string) []string {
	if !validGeneralNewID(source, id) {
		return nil
	}
	base := generalNewBaseURL(source)
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		// /tw/{movie|tv}/{id}.html evidenced; no-/tw fallback.
		return []string{base + "/tw/" + id + ".html", base + "/" + id + ".html"}
	case sourceGimyAI:
		return []string{base + "/detail/" + id + ".html"}
	case sourceMaple:
		return []string{base + "/video/" + id + ".html"}
	}
	return nil
}

func generalNewDetailURL(source, id string) string {
	if urls := generalNewDetailURLs(source, id); len(urls) > 0 {
		return urls[0]
	}
	return ""
}

// generalNewCatalogURLs lists catalog/search addresses in the
// sites' own evidenced shapes (2026-12-20 live checks). filters
// are the 排序與篩選 panel selections (validated by
// validGeneralNewFilters); subcategory/genre/area/year/sort ride
// the site's own filter parameters, never the chip row.
func generalNewCatalogURLs(source string, page int, category, query string, filters map[string]string) []string {
	source = canonicalProviderSource(source)
	category = generalNewNormalizeCategory(source, category)
	base := generalNewBaseURL(source)
	query = strings.TrimSpace(query)
	pageText := strconv.Itoa(page)
	var urls []string
	add := func(address string) {
		if address != "" && !containsString(urls, address) {
			urls = append(urls, address)
		}
	}
	switch source {
	case sourcePPNix:
		if query != "" {
			// Site search route /tw/search/{keyword}--.html
			// ({keyword}-{page}-{sort} dash fields, page empty
			// on page 1 then 0-based; public parser references
			// agree on the /cn/ spelling). The guessed ?q=
			// shapes never searched (Chen 2026-12-23). A hyphen
			// in the keyword rides percent-encoded so it stays
			// one field. Guessed shapes remain fallbacks only.
			kw := strings.ReplaceAll(url.PathEscape(query), "-", "%2D")
			pageField := ""
			if page > 1 {
				pageField = strconv.Itoa(page - 1)
			}
			add(base + "/tw/search/" + kw + "-" + pageField + "-.html")
			q := url.QueryEscape(query)
			add(base + "/tw/search?q=" + q + "&page=" + pageText)
			add(base + "/tw/search?wd=" + q + "&page=" + pageText)
		} else if category == "" {
			add(base + "/tw/")
			add(base + "/")
		} else {
			// /tw/{movie|tv}/{genre}-{country}-{year}-{page}-{sort}.html
			// with empty filters; prefix and dash count unconfirmed.
			add(base + "/tw/" + category + "/---" + pageText + "-.html")
			add(base + "/" + category + "/---" + pageText + "-.html")
			add(base + "/tw/" + category + "/----" + pageText + ".html")
			add(base + "/tw/" + category + "/?page=" + pageText)
			add(base + "/tw/" + category + "/" + pageText + ".html")
			add(base + "/" + category + "/?page=" + pageText)
		}
	case sourceGimyAI:
		for _, address := range gimyCatalogURLs(page, category, query, filters) {
			add(address)
		}
	case sourceMaple:
		for _, address := range mapleCatalogURLs(page, category, query, filters) {
			add(address)
		}
	}
	return urls
}

// fetchGeneralNewText fetches one general-batch page. Callers
// that already fall back across address shapes / play pages /
// lines pass providerTextAttemptsKey=1 so one stalled page
// cannot burn 12s x 3 + backoff (~41s) before the fallback is
// tried. Correctness is unchanged: the same shapes, lines and
// formal errors, just bounded waits.
func (d *Downloader) fetchGeneralNewText(ctx context.Context, source, address, referer string) (string, error) {
	ctx = context.WithValue(ctx, providerTextUserAgentKey{}, adultUserAgent)
	body, err := d.fetchProviderText(ctx, address, referer)
	if err != nil {
		return "", err
	}
	if generalNewBlockedBody(body) {
		return "", errors.New("站方要求人工驗證或限制存取")
	}
	return body, nil
}

// generalNewJSDScriptPattern matches Cloudflare's JavaScript
// Detections script, which the edge injects into ordinary content
// pages (verified live on ppnix catalog/search/detail pages
// 2026-12-24: full card lists plus this script, no wall). It is
// not a verification interstitial; a real challenge page carries
// challenge-platform/h/ paths and the strong markers below.
var generalNewJSDScriptPattern = regexp.MustCompile(
	`(?i)/cdn-cgi/challenge-platform/scripts/jsd/[^'"\s]*`)

// generalNewBlockedBody spots verification-wall interstitials so
// they surface as a formal access error instead of an empty
// catalog. The wall itself is never bypassed.
func generalNewBlockedBody(body string) bool {
	lower := generalNewJSDScriptPattern.ReplaceAllString(
		strings.ToLower(body), "")
	for _, marker := range []string{
		"just a moment", "cf-challenge", "challenge-platform",
		"verify you are human", "人機驗證", "人机验证", "安全驗證", "安全验证",
	} {
		if strings.Contains(lower, marker) && !strings.Contains(lower, "voddetail") &&
			!strings.Contains(lower, "vodplay") && !strings.Contains(lower, "/vod/") {
			return true
		}
	}
	return false
}

// fetchGeneralNewCatalog retries a canonical-title search with
// the site-side alias names when the canonical query finds
// nothing （搜尋信號2，站方叫訊號2/第二個訊號）; results still
// display under the corrected canonical title.
func (d *Downloader) fetchGeneralNewCatalog(ctx context.Context, source string, page int, category, query string, filterSets ...map[string]string) ([]Drama, bool, error) {
	items, hasMore, err := d.fetchGeneralNewCatalogQuery(ctx, source, page, category, query, filterSets...)
	if err == nil && len(items) > 0 {
		return items, hasMore, nil
	}
	if page == 1 && query != "" {
		for _, alias := range titleSearchAliases(query) {
			aliasItems, aliasMore, aliasErr := d.fetchGeneralNewCatalogQuery(ctx, source, page, category, alias, filterSets...)
			if aliasErr == nil && len(aliasItems) > 0 {
				return aliasItems, aliasMore, nil
			}
		}
	}
	return items, hasMore, err
}

func (d *Downloader) fetchGeneralNewCatalogQuery(ctx context.Context, source string, page int, category, query string, filterSets ...map[string]string) ([]Drama, bool, error) {
	source = canonicalProviderSource(source)
	category = generalNewNormalizeCategory(source, category)
	var filters map[string]string
	if len(filterSets) > 0 {
		filters = filterSets[0]
	}
	if !isGeneralNewSource(source) || page < 1 || page > 100000 ||
		!validGeneralNewCategory(source, category) {
		return nil, false, errors.New("影視片源目錄條件無效")
	}
	query = strings.TrimSpace(query)
	base := generalNewBaseURL(source)
	var lastErr error
	for _, address := range generalNewCatalogURLs(source, page, category, query, filters) {
		body, err := d.fetchGeneralNewText(ctx, source, address, base+"/")
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			continue
		}
		items := parseGeneralNewCards(source, body, category)
		if query != "" && !((source == sourceGimyAI &&
			strings.Contains(address, "/find/")) ||
			(source == sourcePPNix &&
				strings.Contains(address, "/tw/search/"))) {
			// The evidenced search shapes (gimyai /find/,
			// ppnix /tw/search/{keyword}--.html) are the sites'
			// own search: they also match cast/director names,
			// so title-filtering their results dropped every
			// work found by actor (Chen 2026-12-23:
			// 搜尋找不到作品）. Only the unproven fallback
			// shapes stay filtered.
			matched := generalNewFilterSearchItems(items, query)
			if len(matched) == 0 {
				// A shape that answers with unrelated cards is
				// not the search endpoint; try the next shape.
				lastErr = fmt.Errorf("%s 搜尋沒有符合「%s」的作品", generalNewName(source), query)
				continue
			}
			items = matched
		}
		if len(items) == 0 {
			lastErr = fmt.Errorf("%s 目錄沒有可辨識的作品卡片", generalNewName(source))
			continue
		}
		if source == sourcePPNix || source == sourceMaple {
			// ppnix TV cards mostly carry an empty note and
			// 楓林網 已完結/HD中字/date-期 remarks state no
			// count (live 2026-12-26); backfill unknowns from
			// detail, bounded and cached. 電影/正片 cards are
			// already proven 1 and never fetched.
			enrichCatalogEpisodeCounts(ctx, source, items,
				func(itemCtx context.Context, sourceID string) (int, error) {
					detail, chapters, err := d.fetchGeneralNewDetail(itemCtx, source, sourceID)
					if err != nil {
						return 0, err
					}
					return detailChapterEpisodeCount(detail, chapters), nil
				})
		}
		if source == sourceGimyAI {
			return items, gimyHasNextPage(body, page), nil
		}
		if source == sourceMaple {
			return items, mapleHasNextPage(body, page), nil
		}
		return items, generalNewHasNextPage(body, page, len(items)), nil
	}
	if lastErr == nil {
		lastErr = errors.New("目錄讀取失敗")
	}
	return nil, false, fmt.Errorf("%s 目錄讀取失敗：%w", generalNewName(source), lastErr)
}

// generalNewHasNextPage decides pagination from the site's own
// next-page link, never from a card-count threshold: a sparse
// page (17 works) can still link ?page=2, and the old len>=20
// rule truncated such listings at page 1. A page with no next
// link is the end however full it is; the count fallback only
// covers shapes whose pagination markup carries no recognizable
// next link at all.
func generalNewHasNextPage(body string, page, itemCount int) bool {
	next := strconv.Itoa(page + 1)
	for _, pattern := range []string{
		`[?&]page=` + next + `(?:[&"'#\s]|$)`,
		`/page/` + next + `(?:\.html|/|[?"'#\s]|$)`,
		`---` + next + `-\.html`,
	} {
		if regexp.MustCompile(pattern).MatchString(body) {
			return true
		}
	}
	if regexp.MustCompile(`(?is)<a\b[^>]*\brel\s*=\s*['"]next['"]`).MatchString(body) {
		return true
	}
	// Explicit pagination block without a next link = last page.
	if strings.Contains(body, "ewave-page") ||
		regexp.MustCompile(`(?i)class=["'][^"']*pagination`).MatchString(body) {
		return false
	}
	return itemCount >= 20
}

// generalNewFilterSearchItems keeps title-matching cards only, so
// an unproven search shape that falls back to a listing cannot
// pass unrelated works off as search results.
func generalNewFilterSearchItems(items []Drama, query string) []Drama {
	needle := hongguoSearchText(query)
	if needle == "" {
		return items
	}
	var matched []Drama
	for _, item := range items {
		if strings.Contains(hongguoSearchText(item.Title), needle) {
			matched = append(matched, item)
		}
	}
	return matched
}

var (
	generalNewAnchorPattern = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*['"]([^'"]+)['"][^>]*>`)
	generalNewRemarkPattern = regexp.MustCompile(`(?is)class=["'][^"']*(?:pic-text|remark|note|badge|status)[^"']*["'][^>]*>([^<]+)<`)
	generalNewEpisodeCount  = regexp.MustCompile(`(?:更新至|更新到|全|共)\s*第?\s*([0-9]+)\s*[集話话期回]`)
	// ppnix poster badge 「2026 8 / 30」 (year, current/total;
	// fused 「20268 / 30」) or a bare fraction badge element.
	// The denominator is the episode count; harvesting only
	// 更新至/共N集 left native ppnix cards badgeless while the
	// WebView catalog read 共1集 (Chen 2026-12-24).
	ppnixYearFractionPattern = regexp.MustCompile(`(?:^|\s)(?:19|20)[0-9]{2}\s*([0-9]{1,4})\s*/\s*([0-9]{1,4})(?:\s|$)`)
	ppnixBareFractionPattern = regexp.MustCompile(`>\s*([0-9]{1,4})\s*/\s*([0-9]{1,4})\s*<`)
)

// ppnixFractionEpisodeCount reads the denominator of a ppnix
// poster fraction badge inside one card chunk. The chunk is
// already bounded at the next different work's anchor, so a
// neighbour's fraction cannot bleed in; a date (2026/8/30)
// never matches and total must cover the current episode.
func ppnixFractionEpisodeCount(chunk string) int {
	for _, match := range [][]string{
		ppnixYearFractionPattern.FindStringSubmatch(adultClean(chunk)),
		ppnixBareFractionPattern.FindStringSubmatch(chunk),
	} {
		if len(match) < 3 {
			continue
		}
		current, err1 := strconv.Atoi(match[1])
		total, err2 := strconv.Atoi(match[2])
		if err1 == nil && err2 == nil && current >= 1 &&
			total >= current && total <= 9999 {
			return total
		}
	}
	return 0
}

// generalNewIDFromHref extracts the detail identity from a card
// href, or "" when the href is not a detail link for the source.
func generalNewIDFromHref(source, href string) string {
	href = html.UnescapeString(strings.TrimSpace(href))
	parsed, err := url.Parse(href)
	if err != nil {
		return ""
	}
	path := parsed.Path
	var id string
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		m := regexp.MustCompile(`^/(?:tw/)?(movie|tv)/([A-Za-z0-9][A-Za-z0-9._-]*)\.html$`).FindStringSubmatch(path)
		if len(m) > 2 {
			id = m[1] + "/" + m[2]
		}
	case sourceGimyAI:
		if m := gimyDetailHrefPattern.FindStringSubmatch(path); len(m) > 1 {
			id = m[1]
		}
	case sourceMaple:
		if m := mapleDetailHrefPattern.FindStringSubmatch(path); len(m) > 1 {
			id = m[1]
		}
	}
	if !validGeneralNewID(source, id) {
		return ""
	}
	return id
}

// generalNewChunkCategory reads a card's category from type links
// or category words in its chunk (simplified/traditional folded).
// "" means unrecognized.
func generalNewChunkCategory(source, chunk string) string {
	if m := regexp.MustCompile(`(?i)(?:vodshow|vodtype|vod/type/id)/([0-9]{1,3})(?:[-./?]|$)`).
		FindStringSubmatch(chunk); len(m) > 1 {
		if name := generalNewCategoryName(source, m[1]); name != "" {
			return name
		}
	}
	text := adultClean(chunk)
	aliases := map[string][]string{
		"電影":  {"電影", "电影", "動作片", "动作片", "愛情片", "爱情片", "恐怖片", "劇情片", "剧情片", "喜劇片", "喜剧片", "科幻片"},
		"電視劇": {"電視劇", "电视剧", "連續劇", "连续剧", "陸劇", "陆剧", "韓劇", "韩剧", "日劇", "日剧", "台劇", "台剧", "港劇", "港剧", "美劇", "美剧", "劇集", "剧集"},
		"連續劇": {"連續劇", "连续剧"}, "劇集": {"劇集", "剧集"},
		"綜藝": {"綜藝", "综艺"}, "動漫": {"動漫", "动漫", "動畫", "动画"},
		"紀錄片": {"紀錄片", "纪录片"}, "短劇": {"短劇", "短剧"}, "音樂": {"音樂", "音乐"},
		"漫劇":   {"漫劇", "漫剧", "AI短劇", "AI漫劇"},
		"AI劇集": {"AI劇集", "AI剧集", "AI短劇", "AI漫劇"},
	}
	for _, item := range generalNewCategories(source) {
		for _, alias := range aliases[item.Name] {
			if strings.Contains(text, alias) {
				return item.Name
			}
		}
	}
	return ""
}

// JSON field vocabularies for SPA/MacCMS payloads (MacCMS
// JSON-LD): title and poster hide under many keys.
var (
	generalNewJSONTitleKeys = []string{
		"vod_name", "name", "title", "vod_title", "movie_name",
		"cn_name", "zh_name",
	}
	generalNewJSONCoverKeys = []string{
		"vod_pic", "pic", "cover", "poster", "img", "image", "thumb",
		"thumbnail", "vod_pic_thumb", "cover_url", "poster_url",
		"pic_url", "img_url", "image_url", "thumb_url",
	}
)

// generalNewGarbageTitle reports whether a card/detail title is
// really the work identity posing as a title: empty, the id
// itself (SA slug-hash, 好片嚴選 numeric id 31866), or an episode
// remark. A genuine numeric title ("1917") differs from the id
// and passes.
func generalNewGarbageTitle(title, id string) bool {
	title = adultClean(title)
	if title == "" || title == id {
		return true
	}
	switch title {
	case "SA影視", "SA影视", "蛋蛋魔法", "好片嚴選", "好片严选",
		"劇場TV", "剧场TV", "gimyai劇迷", "Gimy 劇迷", "Gimy劇迷", "劇迷",
		"楓林網", "枫林网",
		// Page/button labels posing as titles (Chen 2026-12-20:
		// 好片嚴選 cards titled 影片詳情， SA影視 a 播放 card).
		"影片詳情", "影片详情", "查看詳情", "查看详情", "詳情", "详情",
		"立即播放", "播放", "正片", "查看更多", "更多":
		return true
	}
	if strings.HasPrefix(title, "豆瓣") && len([]rune(title)) <= 10 {
		return true
	}
	// SA slug-hash fallback (jiajincha-fc15b595df3238d3): an
	// all-lowercase ascii slug is the identity, never a title.
	if regexp.MustCompile(`^[a-z][a-z0-9_]*-[0-9a-f]{8,}$`).MatchString(title) {
		return true
	}
	if generalNewEpisodeCount.MatchString(title) &&
		len([]rune(title)) <= 12 {
		return true
	}
	return false
}

// generalNewCardTitle repairs a card title from the chunk: anchor
// title attribute, the anchor's own inner text, poster alt, a
// heading/title-class element, any later anchor's title/text, and
// JSON title fields. Candidates equal to the id (numeric-id or
// slug fallback) are skipped, never returned.
func generalNewCardTitle(anchorTag, chunk, id string) string {
	candidates := []string{adultAttribute(anchorTag, "title")}
	if end := strings.Index(strings.ToLower(chunk), "</a>"); end >= 0 {
		candidates = append(candidates, adultClean(chunk[:end]))
	}
	for _, img := range adultImagePattern.FindAllString(chunk, -1) {
		candidates = append(candidates,
			adultAttribute(img, "alt"), adultAttribute(img, "title"))
	}
	for _, pattern := range []string{
		`(?is)<h[1-6]\b[^>]*>(?:<a\b[^>]*>)?([^<]+)`,
		`(?is)class=["'][^"']*(?:title|name)[^"']*["'][^>]*>(?:<a\b[^>]*>)?([^<]+)`,
	} {
		for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(chunk, -1) {
			if len(m) > 1 {
				candidates = append(candidates, m[1])
			}
		}
	}
	for _, m := range generalNewAnchorPattern.FindAllStringSubmatchIndex(chunk, -1) {
		tag := newSourceAnchorTag(chunk, m[0])
		candidates = append(candidates, adultAttribute(tag, "title"))
		rest := chunk[m[0]:]
		if end := strings.Index(strings.ToLower(rest), "</a>"); end >= 0 {
			candidates = append(candidates, adultClean(rest[:end]))
		}
	}
	candidates = append(candidates,
		generalNewJSONStringField(chunk, generalNewJSONTitleKeys...))
	for _, candidate := range candidates {
		candidate = adultClean(candidate)
		// Poster alt text carries a cover suffix （奧德賽封面圖）.
		for _, suffix := range []string{"豎版海報", "封面圖", "封面图", "海報", "海报"} {
			candidate = strings.TrimSpace(strings.TrimSuffix(candidate, suffix))
		}
		// Inner text may glue the episode remark to the title.
		candidate = strings.TrimSpace(regexp.MustCompile(
			`(?:更新至|更新到|全|共)\s*第?\s*[0-9]+\s*[集話话期回].*$`).
			ReplaceAllString(candidate, ""))
		if !generalNewGarbageTitle(candidate, id) {
			return candidate
		}
	}
	return ""
}

// generalNewCardCover repairs a card poster: the shared lazy-load
// extraction first, then data-original/style backgrounds on any
// element in the chunk and JSON poster fields.
func generalNewCardCover(anchorTag, chunk, base string) string {
	if cover := newSourceCardCover(anchorTag, chunk, base); cover != "" {
		return cover
	}
	for _, m := range regexp.MustCompile(`(?is)\b(?:data-original|data-src|data-lazy-src|data-echo|data-poster|poster)\s*=\s*['"]([^'"]+)['"]`).
		FindAllStringSubmatch(chunk, -1) {
		if len(m) > 1 {
			if resolved := adultSafeImageURL(base, m[1]); resolved != "" {
				return resolved
			}
		}
	}
	for _, m := range adultCSSImagePattern.FindAllStringSubmatch(chunk, -1) {
		if len(m) > 1 {
			raw := strings.Trim(strings.TrimSpace(m[1]), `"'`)
			if resolved := adultSafeImageURL(base, raw); resolved != "" {
				return resolved
			}
		}
	}
	if raw := generalNewJSONStringField(chunk, generalNewJSONCoverKeys...); raw != "" {
		return adultSafeImageURL(base, raw)
	}
	return ""
}

// parseGeneralNewCards parses catalog/search cards generically:
// detail anchors with poster + title, plus detail paths embedded
// in SPA JSON with nearby title/cover fields. category is
// the requested category id ("" for 全部/search): cards from a
// category page carry that category; search/all cards carry the
// category read from the card itself.
//
// A card whose title cannot be repaired past its own id/slug is
// garbage (SPA shell card, 好片嚴選 numeric-id title): it is
// dropped without marking the id seen, so a later anchor/JSON
// object for the same work can still repair it, and a catalog of
// only garbage fails formally instead of succeeding with one
// slug card. ppnix keeps its original extraction untouched.
func parseGeneralNewCards(source, body, category string) []Drama {
	source = canonicalProviderSource(source)
	if source == sourceGimyAI {
		if items := parseGimyCards(body, category); len(items) > 0 {
			return items
		}
		// Template drift: shared card extraction still applies.
	}
	if source == sourceMaple {
		if items := parseMapleCards(body, category); len(items) > 0 {
			return items
		}
		// Template drift: shared card extraction still applies.
	}
	base := generalNewBaseURL(source)
	requested := generalNewCategoryName(source, category)
	var items []Drama
	seen := map[string]bool{}
	add := func(id, title, cover, remark, chunk string) {
		if id == "" || seen[id] {
			return
		}
		title = adultClean(title)
		// Poster-alt cover suffixes （奧德賽封面圖） are not titles.
		for _, suffix := range []string{"豎版海報", "封面圖", "封面图", "海報", "海报"} {
			title = strings.TrimSpace(strings.TrimSuffix(title, suffix))
		}
		if source != sourcePPNix && generalNewGarbageTitle(title, id) {
			// Not seen: a later shape may carry the real title.
			return
		}
		cardCategory := requested
		if cardCategory == "" {
			cardCategory = generalNewChunkCategory(source, chunk)
			if source == sourcePPNix && strings.HasPrefix(id, "movie/") {
				cardCategory = "電影"
			}
			if source == sourcePPNix && strings.HasPrefix(id, "tv/") {
				cardCategory = "電視劇"
			}
		}
		seen[id] = true
		if title == "" {
			title = id
		}
		episodes := 0
		if m := generalNewEpisodeCount.FindStringSubmatch(adultClean(chunk)); len(m) > 1 {
			episodes, _ = strconv.Atoi(m[1])
		}
		badge := ""
		if source == sourcePPNix {
			if total := ppnixFractionEpisodeCount(chunk); total > episodes {
				episodes = total
			}
			if episodes > 0 {
				badge = fmt.Sprintf("共%d集", episodes)
			}
		}
		items = append(items, Drama{
			ID: providerDramaID(source, id), Source: source, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover,
			ChannelName:  generalNewName(source),
			CategoryName: cardCategory, TypeName: cardCategory,
			Remark:       truncate(adultClean(remark), 64),
			Badge:        badge,
			TotalEpisode: episodes, EpisodeCount: episodes,
		})
	}
	anchorMatches := generalNewAnchorPattern.FindAllStringSubmatchIndex(body, -1)
	for index, m := range anchorMatches {
		href := body[m[2]:m[3]]
		id := generalNewIDFromHref(source, href)
		if id == "" {
			continue
		}
		anchorTag := newSourceAnchorTag(body, m[0])
		// Bound the card chunk at the next different work's detail
		// anchor so title/poster/category/adult/episode evidence
		// cannot bleed across cards (the garbage-card repair
		// depends on this).
		chunkEnd := min(len(body), m[0]+1800)
		for _, next := range anchorMatches[index+1:] {
			if next[0] >= chunkEnd {
				break
			}
			if nextID := generalNewIDFromHref(source, body[next[2]:next[3]]); nextID != "" && nextID != id {
				chunkEnd = next[0]
				break
			}
		}
		chunk := body[m[0]:chunkEnd]
		remark := ""
		if rm := generalNewRemarkPattern.FindStringSubmatch(chunk); len(rm) > 1 {
			remark = rm[1]
		}
		title := newSourceCardTitle(anchorTag, chunk)
		cover := newSourceCardCover(anchorTag, chunk, base+"/")
		if source != sourcePPNix {
			if generalNewGarbageTitle(title, id) {
				title = generalNewCardTitle(anchorTag, chunk, id)
			}
			if cover == "" {
				cover = generalNewCardCover(anchorTag, chunk, base+"/")
			}
		}
		add(id, title, cover, remark, chunk)
		if len(items) >= 200 {
			return items
		}
	}
	// SPA/JSON fallback: detail paths inside script JSON with
	// title/cover fields nearby.
	// Each chunk is bounded by the neighbouring different work's
	// detail path, and the field closest to this work's path
	// wins, so titles/posters/episode counts cannot bleed across
	// cards in a dense payload.
	type jsonCard struct {
		id         string
		start, end int
	}
	var jsonCards []jsonCard
	for _, m := range regexp.MustCompile(`(?i)(?:/voddetail/|/vod/)([A-Za-z0-9][A-Za-z0-9._-]*)`).
		FindAllStringSubmatchIndex(body, -1) {
		// Re-derive through the href rules so /vod/show-style
		// routes and invalid ids never become cards.
		raw := body[m[0]:m[1]]
		id := generalNewIDFromHref(source, raw)
		if id == "" {
			// JSON paths may carry the language prefix or the
			// .html suffix outside the captured span.
			id = generalNewIDFromHref(source, "/tw"+raw+".html")
		}
		if id == "" {
			continue
		}
		jsonCards = append(jsonCards, jsonCard{id, m[0], m[1]})
	}
	for index, card := range jsonCards {
		if seen[card.id] {
			continue
		}
		start := max(0, card.start-1200)
		end := min(len(body), card.end+1200)
		for _, prev := range jsonCards[:index] {
			if prev.id != card.id && prev.end > start && prev.end <= card.start {
				start = prev.end
			}
		}
		for _, next := range jsonCards[index+1:] {
			if next.id != card.id && next.start < end && next.start >= card.end {
				end = next.start
				break
			}
		}
		title, cover, remark, evidence := generalNewJSONCardFields(
			source, body, start, end, card.start, card.end, card.id, base)
		add(card.id, title, cover, remark, evidence)
		if len(items) >= 200 {
			return items
		}
	}
	return items
}

// generalNewJSONCardFields extracts title/cover/remark/evidence
// for one JSON card. The enclosing {...} object is tried first —
// in a dense payload the next card's title can sit closer to this
// card's detail path than its own title does — and the wider
// neighbour-bounded chunk is the fallback for nested shapes
// whose title lives in a parent object.
func generalNewJSONCardFields(source, body string, start, end, anchorStart, anchorEnd int, id, base string) (string, string, string, string) {
	extract := func(chunkStart, chunkEnd int) (string, string, string, string) {
		chunk := body[chunkStart:chunkEnd]
		title := generalNewJSONFieldNear(chunk, anchorStart-chunkStart,
			anchorEnd-chunkStart, generalNewJSONTitleKeys...)
		cover := ""
		if raw := generalNewJSONFieldNear(chunk, anchorStart-chunkStart,
			anchorEnd-chunkStart, generalNewJSONCoverKeys...); raw != "" {
			cover = adultSafeImageURL(base+"/", raw)
		}
		remark, evidence := generalNewJSONEvidence(source, chunk,
			anchorStart-chunkStart, anchorEnd-chunkStart, title)
		return title, cover, remark, evidence
	}
	objectStart := start
	if index := strings.LastIndex(body[start:anchorStart], "{"); index >= 0 {
		objectStart = start + index
	}
	objectEnd := end
	if index := strings.Index(body[anchorEnd:end], "}"); index >= 0 {
		objectEnd = anchorEnd + index + 1
	}
	if title, cover, remark, evidence := extract(objectStart, objectEnd); !generalNewGarbageTitle(title, id) {
		return title, cover, remark, evidence
	}
	return extract(start, end)
}

// generalNewJSONEvidence builds the category/episode/adult
// evidence for a JSON card from its own fields only (title, type,
// remark), so a neighbouring object's 更新至第N集 or category word
// inside the bounded chunk cannot bleed into this card. An adult
// marker anywhere in the bounded chunk still counts for 蛋蛋魔法.
func generalNewJSONEvidence(source, chunk string, anchorStart, anchorEnd int, title string) (string, string) {
	remark := generalNewJSONFieldNear(chunk, anchorStart, anchorEnd,
		"vod_remarks", "remarks", "remark", "note", "status", "vod_note")
	typeName := generalNewJSONFieldNear(chunk, anchorStart, anchorEnd,
		"type_name", "category_name", "type", "category", "channel")
	evidence := title + " " + typeName + " " + remark
	if name := generalNewCategoryName(source, strings.ToLower(typeName)); name != "" {
		evidence += " " + name
	}
	if m := regexp.MustCompile(`(?i)"(?:type_id|category_id|tid)"\s*:\s*"?([0-9]{1,3})`).
		FindStringSubmatch(chunk); len(m) > 1 {
		evidence += " vodshow/" + m[1] + "/"
	}
	return remark, evidence
}

// generalNewJSONFieldNear reads the string field closest to the
// anchor span [anchorStart, anchorEnd) inside a bounded chunk,
// undoing \/ and \uXXXX escapes via the JSON decoder. Closeness
// keeps a neighbouring card's fields from winning when both
// objects' fields fall inside the chunk; key order breaks ties.
func generalNewJSONFieldNear(chunk string, anchorStart, anchorEnd int, keys ...string) string {
	best := ""
	bestDistance := -1
	for _, key := range keys {
		pattern := regexp.MustCompile(`(?i)"` + regexp.QuoteMeta(key) + `"\s*:\s*"((?:\\.|[^"\\])*)"`)
		for _, m := range pattern.FindAllStringSubmatchIndex(chunk, -1) {
			value := generalNewJSONUnescape(chunk[m[2]:m[3]])
			if value == "" {
				continue
			}
			distance := 0
			switch {
			case m[1] <= anchorStart:
				distance = anchorStart - m[1]
			case m[0] >= anchorEnd:
				distance = m[0] - anchorEnd
			}
			if bestDistance < 0 || distance < bestDistance {
				best, bestDistance = value, distance
			}
		}
	}
	return best
}

func generalNewJSONUnescape(raw string) string {
	var value string
	if err := json.Unmarshal([]byte(strconv.Quote(raw)), &value); err == nil &&
		strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(strings.ReplaceAll(raw, `\/`, "/"))
}

// generalNewJSONStringField reads a string field from a JSON-ish
// chunk, undoing \/ and \uXXXX escapes via the JSON decoder.
var generalNewJSONFieldPatterns sync.Map // key -> *regexp.Regexp

func generalNewJSONStringField(chunk string, keys ...string) string {
	for _, key := range keys {
		// Most pages carry none of these keys; a substring probe
		// avoids a full-body regex scan per key, and compiled
		// patterns are cached instead of rebuilt per call.
		if !strings.Contains(chunk, `"`+key+`"`) {
			continue
		}
		cached, _ := generalNewJSONFieldPatterns.LoadOrStore(key,
			regexp.MustCompile(`(?i)"`+regexp.QuoteMeta(key)+`"\s*:\s*"((?:\\.|[^"\\])*)"`))
		pattern := cached.(*regexp.Regexp)
		if m := pattern.FindStringSubmatch(chunk); len(m) > 1 {
			if value := generalNewJSONUnescape(m[1]); value != "" {
				return value
			}
		}
	}
	return ""
}

func (d *Downloader) fetchGeneralNewDetail(ctx context.Context, source, id string) (Drama, []Chapter, error) {
	source = canonicalProviderSource(source)
	if !validGeneralNewID(source, id) {
		return Drama{}, nil, errors.New("作品識別碼無效")
	}
	base := generalNewBaseURL(source)
	var lastErr error
	// One attempt per address shape: the shape list itself is
	// the redundancy, so a stalled shape fails over in seconds
	// instead of retrying in place.
	detailCtx := context.WithValue(ctx, providerTextAttemptsKey{}, 1)
	for _, address := range generalNewDetailURLs(source, id) {
		body, err := d.fetchGeneralNewText(detailCtx, source, address, base+"/")
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return Drama{}, nil, ctx.Err()
			}
			continue
		}
		drama, chapters, parseErr := parseGeneralNewDetail(source, id, body, address)
		if parseErr != nil {
			lastErr = parseErr
			continue
		}
		return drama, chapters, nil
	}
	if lastErr == nil {
		lastErr = errors.New("詳情讀取失敗")
	}
	return Drama{}, nil, fmt.Errorf("%s 作品詳情讀取失敗：%w", generalNewName(source), lastErr)
}

// generalNewSiteCastTag extracts the site's own 主演 list from a
// detail page. ppnix links each actor (/casts/{name}--.html inside
// the 主演/Casts product-excerpt row, verified live 2026-12-22);
// Legacy details carry a plain 主演：a b c / a,b row before
// 分類/簡介. Placeholder values （未知/內詳） never become cast
// members.
func generalNewSiteCastTag(source, body string) string {
	if source == sourcePPNix {
		row := regexp.MustCompile(
			`(?is)(?:主演|Casts?)[：:]\s*<span>(.*?)</span>`).
			FindStringSubmatch(body)
		if len(row) > 1 {
			var names []string
			for _, anchor := range regexp.MustCompile(
				`(?is)<a\b[^>]*>([^<]+)</a>`).
				FindAllStringSubmatch(row[1], -1) {
				names = append(names, adultClean(anchor[1]))
			}
			if tag := siteCastTag(names); tag != "" {
				return tag
			}
		}
	}
	match := regexp.MustCompile(
		`(?is)(?:主演|演員|演员)[：:]\s*(.*?)(?:<br|</p>|</div>|</li>|分類[：:]|分类[：:]|導演[：:]|导演[：:]|簡介[：:]|简介[：:]|劇情簡介|剧情简介)`).
		FindStringSubmatch(body)
	if len(match) < 2 {
		return ""
	}
	text := adultClean(match[1])
	if len([]rune(text)) > 200 {
		text = string([]rune(text)[:200])
	}
	return siteCastTag(splitSiteCastNames(text))
}

func parseGeneralNewDetail(source, id, body, pageURL string) (Drama, []Chapter, error) {
	source = canonicalProviderSource(source)
	if source == sourceGimyAI {
		return parseGimyDetail(id, body, pageURL)
	}
	if source == sourceMaple {
		return parseMapleDetail(id, body, pageURL)
	}
	base := generalNewBaseURL(source)
	title := extraAdultTitle(body, id)
	title = regexp.MustCompile(`(?i)\s*[-|—_]\s*(?:ppnix.*|SA影視.*|SA影视.*|蛋蛋魔法.*|好片嚴選.*|好片严选.*)$`).
		ReplaceAllString(title, "")
	title = strings.TrimSpace(title)
	// Site detail titles may wrap the work name:
	// 观看《蚊子杯…》2026年…
	// The bracketed name is the title; an alias after '/' drops.
	if m := regexp.MustCompile(`《([^》/]+)(?:/[^》]*)?》`).FindStringSubmatch(title); len(m) > 1 {
		title = strings.TrimSpace(m[1])
	}
	if source != sourcePPNix && generalNewGarbageTitle(title, id) {
		// SPA/MacCMS payloads carry the real title in JSON even
		// when og:title/h1 are missing or echo the id.
		for _, candidate := range []string{
			generalNewJSONStringField(body, generalNewJSONTitleKeys...),
			adultMetaValue(body, "og:title"),
			adultMetaValue(body, "twitter:title"),
		} {
			candidate = adultClean(candidate)
			candidate = regexp.MustCompile(`(?i)\s*[-|—_]\s*(?:SA影視.*|SA影视.*|蛋蛋魔法.*|好片嚴選.*|好片严选.*)$`).
				ReplaceAllString(candidate, "")
			if !generalNewGarbageTitle(candidate, id) &&
				candidate != generalNewName(source) {
				title = strings.TrimSpace(candidate)
				break
			}
		}
	}
	if title == "" {
		title = id
	}
	meta := adultMetaValues(body,
		"description", "og:description", "og:image", "twitter:image", "image")
	desc := adultClean(meta["description"])
	if desc == "" {
		desc = adultClean(meta["og:description"])
	}
	covers := extraAdultDetailCoverCandidates(body, base+"/", source)
	if source != sourcePPNix {
		// og:image is the site's declared poster (蛋蛋魔法 detail
		// had none because only scored <img> candidates were
		// trusted); JSON poster fields cover SPA shells.
		var declared []string
		metaCovers := []string{meta["og:image"], meta["twitter:image"], meta["image"]}
		if metaCovers[0] == "" && metaCovers[1] == "" && metaCovers[2] == "" {
			// JSON poster fields only when no meta poster is
			// declared; scanning the body for them on every
			// detail was pure cost when og:image existed.
			metaCovers = append(metaCovers,
				generalNewJSONStringField(body, generalNewJSONCoverKeys...))
		}
		for _, raw := range metaCovers {
			if address := adultSafeImageURL(base+"/", raw); address != "" {
				declared = append(declared, address)
			}
		}
		covers = nativeUniqueCoverAddresses(append(declared, covers...)...)
	}
	cover := ""
	if len(covers) > 0 {
		cover = covers[0]
	}
	category := generalNewChunkCategory(source, body[:min(len(body), 30000)])
	if source == sourcePPNix {
		if strings.HasPrefix(id, "movie/") {
			category = "電影"
		} else {
			category = "電視劇"
		}
	}
	drama := Drama{
		ID: providerDramaID(source, id), Source: source, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(desc, 12000), Intro: truncate(desc, 12000),
		Cover: cover, CoverURL: cover,
		CoverCandidates: nativeCoverBackupAddresses(covers),
		ChannelName:     generalNewName(source),
		CategoryName:    category, TypeName: category,
	}
	// Site 主演 names ride the shared tag (Chen 2026-12-21 逐站
	// 主演檢查）: ppnix product-excerpt 主演/Casts links (verified
	// live 2026-12-22) and the legacy plain 主演 row.
	if tag := generalNewSiteCastTag(source, body); tag != "" {
		drama.Tags = append(drama.Tags, tag)
	}
	chapters := parseGeneralNewChapters(source, id, body, pageURL)
	if source != sourcePPNix && generalNewGarbageTitle(title, id) {
		// No real title and no play list: this is a shell/soft-404
		// page, not the work. Fail so the next detail shape is
		// tried instead of serving an id-titled garbage detail.
		hasPlayList := len(chapters) > 1 ||
			(len(chapters) == 1 && chapters[0].PageURL != pageURL)
		if !hasPlayList && len(generalNewMediaCandidates(body, pageURL)) == 0 {
			return Drama{}, nil, errors.New("詳情頁沒有可辨識的作品資訊")
		}
	}
	drama.TotalEpisode = len(chapters)
	drama.EpisodeCount = len(chapters)
	drama.EpisodesVerified = len(chapters) > 1
	return drama, chapters, nil
}

type generalNewEpisodeLink struct {
	line     int
	episode  int
	title    string
	url      string
	lineName string
}

// generalNewLineNameBefore reads the play-node label （江南云线路）
// heading the playlist that contains the link at offset: the last
// …线路/線路 word in the preceding markup.
func generalNewLineNameBefore(body string, offset int) string {
	start := max(0, offset-3000)
	matches := generalNewLineNamePattern.FindAllStringSubmatch(body[start:offset], -1)
	if len(matches) == 0 {
		return ""
	}
	name := adultClean(matches[len(matches)-1][1])
	// Strip list/heading debris glued to the label.
	for _, separator := range []string{"：", ":", "、", ",", "，"} {
		if index := strings.LastIndex(name, separator); index >= 0 {
			name = strings.TrimSpace(name[index+len(separator):])
		}
	}
	if len([]rune(name)) > 24 {
		return ""
	}
	return name
}

var (
	// MacCMS play routes: optional /tw/ language prefix,
	// optional index.php, alphanumeric work id, and the
	// .html suffix may be absent. The id group excludes '-' so the
	// -{line}-{episode} tail stays unambiguous.
	generalNewMacCMSPlayPattern = regexp.MustCompile(`(?i)(?:^|/)(?:tw/)?(?:index\.php/)?vodplay/([A-Za-z0-9]{1,64})-([0-9]{1,3})-([0-9]{1,5})(?:\.html)?(?:[/?#"'<>\s]|$)`)
	generalNewMacCMSPlayV10     = regexp.MustCompile(`(?i)(?:^|/)(?:tw/)?(?:index\.php/)?vod/play/id/([A-Za-z0-9]{1,64})/sid/([0-9]{1,3})/nid/([0-9]{1,5})`)
	// gimyai/楓林網 play routes: /play/{id}-{sid}-{nid}.html, on
	// the site host or a play subdomain. The sid/nid tail is the
	// line/episode structure; reading these as generic anchors
	// flattened every line into one line's episodes (Chen
	// 2026-12-24: gimyai《沙丘3》5 線路顯示 5 集）.
	generalNewPlayPattern     = regexp.MustCompile(`(?i)(?:^|/)play/([A-Za-z0-9]{1,64})-([0-9]{1,3})-([0-9]{1,5})(?:\.html)?(?:[/?#"'<>\s]|$)`)
	generalNewLineNamePattern = regexp.MustCompile(`([^\s<>|]{1,24}(?:线路|線路))`)
	generalNewEpisodeTitlePat = regexp.MustCompile(`第\s*([0-9]+)\s*[集話话期回]|(?i)\bEP?\s*([0-9]+)\b|^\s*([0-9]+)\s*$`)
)

// parseGeneralNewChapters builds the episode list: MacCMS play
// links grouped by line (primary line = most episodes, other lines
// become playback variants of the same episode),
// generic play/episode anchors otherwise, and a single 正片 chapter
// resolving from the detail page when no play list is in the markup.
// ppnixInlineEpisodePattern reads the detail page's inline player
// data (verified live 2026-12-23): infoid=<numeric id> and
// m3u8=['1','2',…] listing every episode param for 電視劇， or a
// single quality param (['1080P']) for 電影. The site player
// builds each stream as /info/m3u8/{infoid}/{param}.m3u8. There
// are no episode anchors in the markup, so anchor harvesting
// alone collapsed every series to one 正片 chapter (Chen
// 2026-12-23: ppnix 電視劇都只有1集）.
var ppnixInlineEpisodePattern = regexp.MustCompile(
	`infoid\s*=\s*([0-9]{1,12})\s*;[^<]{0,200}?m3u8\s*=\s*\[([^\]]*)\]`)

var ppnixEpisodeParamPattern = regexp.MustCompile(
	`['"]([A-Za-z0-9][A-Za-z0-9._-]{0,31})['"]`)

// parsePPNixChapters builds chapters from the inline episode
// params. The infoid must match the work id's numeric suffix
// (identity binding: a spliced page must not lend its episodes
// to another work). Returns nil when the inline data is absent
// or mismatched so the generic path still applies.
func parsePPNixChapters(id, body, pageURL string) []Chapter {
	match := ppnixInlineEpisodePattern.FindStringSubmatch(body)
	if len(match) < 3 {
		return nil
	}
	suffix := id
	if index := strings.LastIndex(id, "/"); index >= 0 {
		suffix = id[index+1:]
	}
	if match[1] != suffix {
		return nil
	}
	var params []string
	seen := map[string]bool{}
	for _, param := range ppnixEpisodeParamPattern.
		FindAllStringSubmatch(match[2], -1) {
		if len(param) > 1 && !seen[param[1]] {
			seen[param[1]] = true
			params = append(params, param[1])
		}
		if len(params) >= 2000 {
			break
		}
	}
	if len(params) == 0 {
		return nil
	}
	base := generalNewBaseURL(sourcePPNix)
	// Quality/version params only (['720P','1080P']): those are
	// routes of the one film, not episodes. One 正片 chapter,
	// the other qualities ride as automatic-switch variants.
	qualityOnly := len(params) > 1
	for _, param := range params {
		if !gimyVersionOnlyLabel(param) {
			qualityOnly = false
			break
		}
	}
	if qualityOnly {
		stream := func(param string) string {
			return base + "/info/m3u8/" + match[1] + "/" + param + ".m3u8"
		}
		var variants []string
		for _, param := range params[1:] {
			variants = append(variants,
				generalNewVariant(param, stream(param)))
		}
		return []Chapter{{
			ID:     providerChapterID(sourcePPNix, id, "1"),
			Source: sourcePPNix,
			Title:  "正片", PageURL: stream(params[0]),
			Referer: pageURL, VideoURL: stream(params[0]),
			CurrentEpisode:   rawEpisode(1),
			PlaybackVariants: variants,
		}}
	}
	chapters := make([]Chapter, 0, len(params))
	for index, param := range params {
		order := index + 1
		title := "正片"
		if len(params) > 1 {
			if number, err := strconv.Atoi(param); err == nil {
				title = fmt.Sprintf("第%d集", number)
			} else {
				title = param
			}
		}
		stream := base + "/info/m3u8/" + match[1] + "/" + param + ".m3u8"
		chapters = append(chapters, Chapter{
			ID:     providerChapterID(sourcePPNix, id, strconv.Itoa(order)),
			Source: sourcePPNix, Title: title,
			PageURL: stream, Referer: pageURL,
			VideoURL: stream, CurrentEpisode: rawEpisode(order),
		})
	}
	return chapters
}

func parseGeneralNewChapters(source, id, body, pageURL string) []Chapter {
	if source == sourcePPNix {
		if chapters := parsePPNixChapters(id, body, pageURL); len(chapters) > 0 {
			return chapters
		}
	}
	base := generalNewBaseURL(source)
	var links []generalNewEpisodeLink
	seenURL := map[string]bool{}
	// One route per structured (line, episode): the same
	// MacCMS route harvested as an anchor and again as a bare
	// playlist node (possibly on a sibling play host) is one
	// route, not two.
	seenRoute := map[[2]int]bool{}
	addLink := func(line, episode int, title, rawURL, lineName string, structured ...bool) {
		resolved := generalResolveMediaURL(pageURL, html.UnescapeString(strings.TrimSpace(rawURL)))
		if resolved == "" || seenURL[resolved] {
			return
		}
		if len(structured) > 0 && structured[0] && episode > 0 {
			route := [2]int{line, episode}
			if seenRoute[route] {
				return
			}
			seenRoute[route] = true
		}
		seenURL[resolved] = true
		if line < 1 {
			line = 1
		}
		links = append(links, generalNewEpisodeLink{
			line: line, episode: episode,
			title: truncate(adultClean(title), 128), url: resolved,
			lineName: lineName,
		})
	}
	for _, m := range generalNewAnchorPattern.FindAllStringSubmatchIndex(body, -1) {
		href := body[m[2]:m[3]]
		chunk := body[m[0]:min(len(body), m[0]+600)]
		inner := ""
		if end := strings.Index(strings.ToLower(chunk), "</a>"); end >= 0 {
			inner = chunk[:end]
		}
		label := adultClean(inner)
		if label == "" {
			label = adultClean(adultAttribute(newSourceAnchorTag(body, m[0]), "title"))
		}
		structured := false
		for _, pattern := range []*regexp.Regexp{
			generalNewMacCMSPlayPattern, generalNewMacCMSPlayV10,
			generalNewPlayPattern,
		} {
			pm := pattern.FindStringSubmatch(href)
			if len(pm) <= 3 {
				continue
			}
			structured = true
			if pm[1] != id {
				break
			}
			line, _ := strconv.Atoi(pm[2])
			episode, _ := strconv.Atoi(pm[3])
			addLink(line, episode, label, href,
				generalNewLineNameBefore(body, m[0]), true)
			break
		}
		if structured {
			continue
		}
		// Generic play/episode anchors: the href must look like a
		// play route for this work (carries the id) or the label
		// must read as an episode of a play route.
		lowerHref := strings.ToLower(href)
		playRoute := strings.Contains(lowerHref, "/play") ||
			strings.Contains(lowerHref, "vodplay") ||
			strings.Contains(lowerHref, "/watch")
		if !playRoute {
			continue
		}
		episode := generalNewEpisodeNumber(label)
		if !strings.Contains(href, id) && episode == 0 {
			continue
		}
		addLink(1, episode, label, href, generalNewLineNameBefore(body, m[0]))
	}
	// Playlist nodes （江南云线路） sometimes expose vodplay routes
	// outside anchors (data-url/onclick/JS lists); harvest those
	// too so the episode list survives a non-anchor template.
	macPatterns := []*regexp.Regexp{generalNewMacCMSPlayPattern, generalNewMacCMSPlayV10, generalNewPlayPattern}
	for _, pattern := range macPatterns {
		for _, m := range pattern.FindAllStringSubmatchIndex(body, -1) {
			if body[m[2]:m[3]] != id {
				continue
			}
			line, _ := strconv.Atoi(body[m[4]:m[5]])
			episode, _ := strconv.Atoi(body[m[6]:m[7]])
			raw := strings.Trim(body[m[0]:m[1]], `"'<> `)
			if !strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "http") {
				raw = "/" + raw
			}
			label := ""
			chunk := body[m[0]:min(len(body), m[0]+300)]
			if end := strings.Index(strings.ToLower(chunk), "</a>"); end >= 0 {
				label = adultClean(chunk[:end])
			}
			addLink(line, episode, label, raw, generalNewLineNameBefore(body, m[0]), true)
		}
	}
	if len(links) == 0 {
		return []Chapter{{
			ID: providerChapterID(source, id, "1"), Source: source, Title: "正片",
			PageURL: pageURL, Referer: base + "/",
			VideoURL: "adult-page://" + pageURL, CurrentEpisode: rawEpisode(1),
		}}
	}
	// Distinct version-only labels （英語 / TC中字v2) are
	// language/subtitle versions of one film, not episodes
	// (Chen 2026-12-24 gimyai《沙丘3》共2集）: one 正片, the
	// rest automatic-switch variants. A series repeating one
	// label (HD, HD, HD) stays episodes.
	if len(links) >= 2 && len(links) <= 6 {
		seenLabels := map[string]bool{}
		versionFilm := true
		for _, link := range links {
			label := strings.ReplaceAll(strings.TrimSpace(link.title), " ", "")
			if label == "" || !gimyVersionOnlyLabel(label) || seenLabels[label] {
				versionFilm = false
				break
			}
			seenLabels[label] = true
		}
		if versionFilm {
			var variants []string
			for _, link := range links[1:] {
				name := link.lineName
				if name == "" {
					name = link.title
				}
				variants = append(variants, generalNewVariant(name, link.url))
			}
			return []Chapter{{
				ID: providerChapterID(source, id, "1"), Source: source,
				Title: "正片", PlayLine: links[0].lineName,
				PageURL: links[0].url, Referer: pageURL,
				VideoURL:         "adult-page://" + links[0].url,
				CurrentEpisode:   rawEpisode(1),
				PlaybackVariants: variants,
			}}
		}
	}
	lines := map[int][]generalNewEpisodeLink{}
	var lineOrder []int
	for _, link := range links {
		if _, ok := lines[link.line]; !ok {
			lineOrder = append(lineOrder, link.line)
		}
		lines[link.line] = append(lines[link.line], link)
	}
	sort.Ints(lineOrder)
	for _, line := range lineOrder {
		sort.SliceStable(lines[line], func(i, j int) bool {
			a, b := lines[line][i], lines[line][j]
			if a.episode > 0 && b.episode > 0 {
				return a.episode < b.episode
			}
			return false
		})
	}
	primary := lineOrder[0]
	for _, line := range lineOrder {
		if len(lines[line]) > len(lines[primary]) {
			primary = line
		}
	}
	var chapters []Chapter
	known := map[string]bool{}
	appendChapter := func(link generalNewEpisodeLink, variants []string) {
		order := len(chapters) + 1
		title := link.title
		if title == "" || generalNewEpisodeNumber(title) == 0 && len(lines[primary]) > 1 {
			title = fmt.Sprintf("第%d集", order)
		}
		if len(lines[primary]) == 1 && len(chapters) == 0 &&
			(title == "" || generalNewEpisodeNumber(title) <= 1) {
			title = "正片"
		}
		playLine := link.lineName
		if playLine == "" && len(lineOrder) > 1 {
			playLine = fmt.Sprintf("線路%d", link.line)
		}
		chapters = append(chapters, Chapter{
			ID: providerChapterID(source, id, strconv.Itoa(order)), Source: source,
			Title: title, PlayLine: playLine,
			PageURL: link.url, Referer: pageURL,
			VideoURL: "adult-page://" + link.url, CurrentEpisode: rawEpisode(order),
			PlaybackVariants: variants,
		})
		known[link.url] = true
		for _, variant := range variants {
			_, address := generalNewVariantParts(variant)
			known[address] = true
		}
	}
	for position, link := range lines[primary] {
		var variants []string
		for _, line := range lineOrder {
			if line == primary {
				continue
			}
			candidate := ""
			candidateLine := ""
			for _, other := range lines[line] {
				if link.episode > 0 && other.episode == link.episode {
					candidate = other.url
					candidateLine = other.lineName
					break
				}
			}
			if candidate == "" && position < len(lines[line]) {
				candidate = lines[line][position].url
				candidateLine = lines[line][position].lineName
			}
			if candidateLine == "" {
				candidateLine = fmt.Sprintf("線路%d", line)
			}
			if candidate != "" && candidate != link.url &&
				!generalNewVariantKnown(variants, candidate) {
				variants = append(variants,
					generalNewVariant(candidateLine, candidate))
			}
		}
		appendChapter(link, variants)
	}
	if source != sourceMaple {
		// 楓林網 keeps exactly the most complete single line
		// (see gimyChapters canonicalOnly); side-line-only
		// episodes must not re-enter through this fallback.
		chapterByEpisode := map[int]int{}
		for position, link := range lines[primary] {
			if link.episode > 0 {
				if _, ok := chapterByEpisode[link.episode]; !ok {
					chapterByEpisode[link.episode] = position
				}
			}
		}
		for _, line := range lineOrder {
			if line == primary {
				continue
			}
			for _, link := range lines[line] {
				if known[link.url] {
					continue
				}
				// A side route for an episode the primary
				// line already lists is a fallback variant,
				// never another episode — however it was
				// labelled (Chen 2026-12-24: 線路誤作集數）.
				if link.episode > 0 {
					if index, ok := chapterByEpisode[link.episode]; ok {
						lineName := link.lineName
						if lineName == "" {
							lineName = fmt.Sprintf("線路%d", line)
						}
						if !generalNewVariantKnown(
							chapters[index].PlaybackVariants, link.url) {
							chapters[index].PlaybackVariants = append(
								chapters[index].PlaybackVariants,
								generalNewVariant(lineName, link.url))
						}
						known[link.url] = true
						continue
					}
				}
				appendChapter(link, nil)
				if link.episode > 0 {
					chapterByEpisode[link.episode] = len(chapters) - 1
				}
			}
		}
	}
	return chapters
}

func generalNewEpisodeNumber(label string) int {
	m := generalNewEpisodeTitlePat.FindStringSubmatch(strings.TrimSpace(label))
	if len(m) < 2 {
		return 0
	}
	for _, group := range m[1:] {
		if group != "" {
			number, _ := strconv.Atoi(group)
			return number
		}
	}
	return 0
}

// generalNewMediaCandidates harvests direct stream URLs from a
// play/detail page: MacCMS player variable first, then every
// m3u8/mp4 URL (escaped slashes and percent-encoding undone),
// including ppnix's /info/m3u8/{id}/{param}.m3u8 shape. HLS first.
func generalNewMediaCandidates(body, pageURL string) []string {
	var hls, files []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimRight(strings.TrimSpace(html.UnescapeString(raw)), ".,;:)]}\"'")
		resolved := generalResolveMediaURL(pageURL, raw)
		if resolved == "" || seen[resolved] || !isProviderHTTPMediaURL(resolved) {
			return
		}
		seen[resolved] = true
		if strings.Contains(strings.ToLower(resolved), ".m3u8") {
			hls = append(hls, resolved)
		} else {
			files = append(files, resolved)
		}
	}
	if found := macCMSStreamURL(body, pageURL); found != "" {
		add(found)
	}
	// MacCMS player variable ("url": …) may point at an mp4 or be
	// percent/base64-encoded (encrypt=1/2); decode before giving
	// up on the play page （蛋蛋魔法 江南云线路）.
	for _, m := range regexp.MustCompile(`(?i)"url"\s*:\s*"((?:\\.|[^"\\])*)"`).
		FindAllStringSubmatch(body, -1) {
		if len(m) < 2 {
			continue
		}
		candidate := generalNewJSONUnescape(m[1])
		for _, decoded := range generalNewDecodedMediaURLs(candidate) {
			add(decoded)
		}
	}
	unescaped := strings.ReplaceAll(body, `\/`, "/")
	if strings.Contains(unescaped, "%3A%2F") || strings.Contains(unescaped, "%3a%2f") {
		if decoded, err := url.QueryUnescape(unescaped); err == nil {
			unescaped += "\n" + decoded
		}
	}
	mediaPattern := regexp.MustCompile(`(?i)(?:https?:)?//[^"'<>\s\\]+?\.(?:m3u8|mp4|m4v|webm)(?:\?[^"'<>\s\\]*)?|/[^"'<>\s\\]+?\.(?:m3u8|mp4|m4v|webm)(?:\?[^"'<>\s\\]*)?`)
	for _, match := range mediaPattern.FindAllString(unescaped, -1) {
		add(match)
	}
	return append(hls, files...)
}

// generalNewDecodedMediaURLs yields the plain, percent-decoded
// and base64-decoded readings of a player URL that actually look
// like stream addresses.
func generalNewDecodedMediaURLs(candidate string) []string {
	var out []string
	seen := map[string]bool{}
	push := func(value string) {
		value = strings.TrimSpace(value)
		lower := strings.ToLower(value)
		if value == "" || seen[value] ||
			(!strings.Contains(lower, ".m3u8") && !strings.Contains(lower, ".mp4")) {
			return
		}
		seen[value] = true
		out = append(out, value)
	}
	push(candidate)
	if decoded, err := url.QueryUnescape(candidate); err == nil {
		push(decoded)
	}
	compact := strings.NewReplacer("-", "+", "_", "/").Replace(candidate)
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding,
	} {
		if decoded, err := encoding.DecodeString(compact); err == nil {
			push(string(decoded))
		}
	}
	return out
}

// PlaybackVariants entries may carry their site line name as
// "label\turl" (楓林網/gimyai same-episode lines), so each fallback
// route keeps its own label instead of inheriting the primary
// line's. Plain URLs (retained chapters, other sources) parse with
// an empty label and keep working.
func generalNewVariant(label, address string) string {
	label = strings.TrimSpace(strings.ReplaceAll(label, "\t", " "))
	if label == "" {
		return address
	}
	return label + "\t" + address
}

func generalNewVariantParts(variant string) (label, address string) {
	if label, address, found := strings.Cut(variant, "\t"); found {
		return strings.TrimSpace(label), strings.TrimSpace(address)
	}
	return "", strings.TrimSpace(variant)
}

func generalNewVariantKnown(variants []string, address string) bool {
	for _, variant := range variants {
		if _, known := generalNewVariantParts(variant); known == address {
			return true
		}
	}
	return false
}

// maplePlayPageKey marks 楓林網 line play-page fetches so the
// request limiter gives each line its own gate instead of
// serializing every line behind one per-source gate.
type maplePlayPageKey struct{}

func (d *Downloader) resolveGeneralNewMedia(ctx context.Context, task Task) (providerMedia, error) {
	source, id, ok := splitProviderDramaID(task.DramaID)
	if !ok || !isGeneralNewSource(source) {
		// Fall back to the chapter's own source identity.
		source = canonicalProviderSource(task.Chapter.Source)
		if !isGeneralNewSource(source) {
			return providerMedia{}, errors.New("影視片源分集資訊無效，請重新整理")
		}
	}
	name := generalNewName(source)
	base := generalNewBaseURL(source)
	type playPage struct{ url, label string }
	pages := []playPage{}
	seenPage := map[string]bool{}
	addPage := func(candidate, label string) {
		candidate = strings.TrimSpace(strings.TrimPrefix(candidate, "adult-page://"))
		if candidate == "" || seenPage[candidate] {
			return
		}
		if generalResolveMediaURL(base+"/", candidate) == "" {
			return
		}
		seenPage[candidate] = true
		pages = append(pages, playPage{candidate, label})
	}
	addPage(task.Chapter.PageURL, task.Chapter.PlayLine)
	for _, variant := range task.Chapter.PlaybackVariants {
		label, address := generalNewVariantParts(variant)
		addPage(address, label)
	}
	if len(pages) == 0 && validGeneralNewID(source, id) {
		// Rebuild from identity: MacCMS play page, then detail.
		addPage(generalNewDetailURL(source, id), task.Chapter.PlayLine)
	}
	if len(pages) == 0 {
		return providerMedia{}, fmt.Errorf("%s 播放頁網址無效，請重新整理詳情", name)
	}
	// One attempt per play page: variant pages are the
	// redundancy.
	pageCtx := context.WithValue(ctx, providerTextAttemptsKey{}, 1)
	type foundMedia struct{ address, referer, label string }
	// pageCandidates resolves one play page to its stream
	// candidates. gimyai pages resolve through player_aaaa only
	// (see gimyPlayerStreamURL): a parser-code url or an
	// unrelated page m3u8 must not pose as this episode's stream
	// and block the other lines.
	pageCandidates := func(page playPage) ([]foundMedia, error) {
		// A chapter whose page address is already the stream
		// (ppnix inline episode params resolve straight to
		// /info/m3u8/{id}/{param}.m3u8) needs no page fetch:
		// fetching the playlist and scanning it as markup
		// would find no stream and fail the episode.
		if parsed, err := url.Parse(page.url); err == nil &&
			isProviderHTTPMediaURL(page.url) &&
			(strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") ||
				strings.HasSuffix(strings.ToLower(parsed.Path), ".mp4")) {
			referer := task.Chapter.Referer
			if referer == "" {
				referer = base + "/"
			}
			return []foundMedia{{page.url, referer, page.label}}, nil
		}
		body, err := d.fetchGeneralNewText(pageCtx, source, page.url, base+"/")
		if err != nil {
			if source == sourceGimyAI {
				status := 0
				if match := genericHTTPStatusPattern.FindStringSubmatch(err.Error()); match != nil {
					status, _ = strconv.Atoi(match[1])
				}
				d.recordDiagnostic(diagnosticEvent{
					Level: "warn", Event: "gimyai.playback", Source: source,
					HTTPStatus: status,
					Message: fmt.Sprintf(
						"stage=line label=%s shape=fetch_error status=%d",
						page.label, status),
				})
			}
			return nil, err
		}
		var found []foundMedia
		playerBound := (source == sourceGimyAI || source == sourceMaple) &&
			gimyHasPlayerConfig(body)
		embedOnly := ""
		if playerBound {
			if stream := gimyPlayerStreamURL(body, page.url); stream != "" {
				found = append(found, foundMedia{stream, page.url, page.label})
			} else {
				// The site's own embed player page is the only
				// second hop allowed; a parser address yields
				// "" here and the line fails formally.
				embedOnly = gimyPlayerEmbedURL(body, page.url)
			}
			if source == sourceGimyAI {
				d.recordDiagnostic(diagnosticEvent{
					Level: "info", Event: "gimyai.playback", Source: source,
					Message: fmt.Sprintf("stage=line label=%s shape=%s",
						page.label, gimyPlayerShape(body, page.url)),
				})
			}
		} else {
			for _, address := range generalNewMediaCandidates(body, page.url) {
				found = append(found, foundMedia{address, page.url, page.label})
			}
		}
		if len(found) == 0 {
			// One iframe/embed layer of the play page. When
			// player_aaaa bound this episode, only its own
			// embed address may be followed — an unrelated
			// iframe (ad/recommendation) must not pose as
			// this episode's stream.
			embeds := generalEmbedURLs(body, page.url)
			if source == sourceGimyAI && playerBound {
				embeds = nil
				if embedOnly != "" {
					embeds = []string{embedOnly}
				}
			}
			for _, embed := range embeds {
				embedBody, embedErr := d.fetchGeneralNewText(pageCtx, source, embed, page.url)
				if embedErr != nil {
					err = embedErr
					continue
				}
				if (source == sourceGimyAI || source == sourceMaple) && gimyHasPlayerConfig(embedBody) {
					if stream := gimyPlayerStreamURL(embedBody, embed); stream != "" {
						found = append(found, foundMedia{stream, embed, page.label})
					}
				} else {
					for _, address := range generalNewMediaCandidates(embedBody, embed) {
						found = append(found, foundMedia{address, embed, page.label})
					}
				}
				if len(found) > 0 {
					break
				}
			}
		}
		if len(found) == 0 {
			if err == nil {
				err = fmt.Errorf("%s 播放頁沒有提供可播放串流（m3u8/mp4）", name)
			}
			return nil, err
		}
		return found, nil
	}
	toCandidates := func(found []foundMedia, limit int) []providerMedia {
		var candidates []providerMedia
		appendCandidate := func(item foundMedia, referer string) {
			if len(candidates) >= limit {
				return
			}
			label := item.label
			if label == "" {
				label = task.Chapter.PlayLine
			}
			candidates = append(candidates, providerMedia{
				URL: item.address, Referer: referer, Label: label,
				credentials: &providerMediaCredentials{referer: referer, userAgent: adultUserAgent},
			})
		}
		// Distinct site lines first: automatic fallback must switch
		// to the next line, not retry the same stream with another
		// Referer while untried lines wait (Chen 2026-12-21:
		// 楓林網站方八條線路，DTV 無自動換線）. Some line CDNs accept
		// the site root as Referer but refuse the play page (or the
		// reverse at segment time), so both readings stay as routes,
		// root-referer duplicates after every distinct line.
		for _, item := range found {
			appendCandidate(item, item.referer)
		}
		if source == sourceGimyAI || source == sourceMaple {
			for _, item := range found {
				if item.referer != base+"/" {
					appendCandidate(item, base+"/")
				}
			}
		}
		return candidates
	}
	if source == sourceMaple {
		// Tighter per-page budget + per-line limiter gate for
		// every maple play page, single-line titles included.
		pageCtx = context.WithValue(
			context.WithValue(pageCtx,
				providerTextTimeoutKey{}, maplePageFetchTimeout),
			maplePlayPageKey{}, true)
	}
	var lastErr error
	if (source == sourceGimyAI || source == sourceMaple) && len(pages) > 1 {
		// Resolve every direct line up front (in parallel, page
		// order preserved): the old flow returned as soon as the
		// primary line's playlist fetched, so a line whose
		// segments then refused playback had no other-line route
		// left and the episode failed outright (Chen 2026-12-21:
		// gimyai播放失敗）. Other lines now ride as media variants
		// for the player's route fallback, and a primary line
		// that refuses at playlist time falls to the next line
		// inside prepare.
		// 楓林網 lists up to eight same-episode lines; the old
		// four-page cap silently dropped half of them.
		if len(pages) > 10 {
			pages = pages[:10]
		}
		type pageResult struct {
			found []foundMedia
			err   error
		}
		results := make([]pageResult, len(pages))
		if source == sourceMaple {
			// 楓林網 speed (2026-12-22): do not let the slowest
			// line's play page gate playback. Before, every page
			// was awaited at the default 12s fetch budget, so one
			// hanging line delayed an otherwise-ready episode by
			// up to 12s. Now each page gets a 6s budget and the
			// resolve returns early once enough lines are in
			// (>=3 lines after a 1.2s grace, or >=1 line at a
			// 3.5s hard cap); collected lines keep page order and
			// ride as labelled variants exactly as before. With
			// no line resolved yet it still waits for every page
			// (bounded by the 6s budget) and fails formally.
			// Lines dropped by the early exit are not lost for
			// good: a later refresh re-resolves every line.
			mapleCtx, cancelMaple := context.WithCancel(pageCtx)
			pageCtx = mapleCtx
			defer cancelMaple()
			type indexedResult struct {
				index  int
				result pageResult
			}
			collected := make(chan indexedResult, len(pages))
			for index, page := range pages {
				go func(index int, page playPage) {
					found, err := pageCandidates(page)
					collected <- indexedResult{
						index, pageResult{found, err}}
				}(index, page)
			}
			grace := time.NewTimer(mapleResolveGrace)
			defer grace.Stop()
			hardCap := time.NewTimer(mapleResolveHardCap)
			defer hardCap.Stop()
			graceElapsed := false
			capElapsed := false
			resolvedLines := 0
			completed := 0
		collectMaple:
			for completed < len(pages) {
				select {
				case item := <-collected:
					completed++
					results[item.index] = item.result
					if item.result.err == nil &&
						len(item.result.found) > 0 {
						resolvedLines++
					}
					if graceElapsed &&
						resolvedLines >= mapleResolveMinLines {
						break collectMaple
					}
					if capElapsed && resolvedLines >= 1 {
						break collectMaple
					}
				case <-grace.C:
					graceElapsed = true
					if resolvedLines >= mapleResolveMinLines {
						break collectMaple
					}
				case <-hardCap.C:
					capElapsed = true
					if resolvedLines >= 1 {
						break collectMaple
					}
				case <-ctx.Done():
					break collectMaple
				}
			}
			cancelMaple()
		} else {
			var wait sync.WaitGroup
			for index, page := range pages {
				wait.Add(1)
				go func(index int, page playPage) {
					defer wait.Done()
					found, err := pageCandidates(page)
					results[index] = pageResult{found, err}
				}(index, page)
			}
			wait.Wait()
		}
		if ctx.Err() != nil {
			return providerMedia{}, ctx.Err()
		}
		var found []foundMedia
		for _, result := range results {
			if result.err != nil {
				lastErr = result.err
				continue
			}
			if len(result.found) == 0 {
				continue
			}
			// One stream per line: extra candidates from the
			// same page are the same route, not redundancy.
			found = append(found, result.found[0])
		}
		if len(found) > 0 {
			candidates := toCandidates(found, 20)
			media := candidates[0]
			media.Variants = candidates[1:]
			prepared, err := d.prepareWebProviderMediaWithFallback(ctx, media, source, name)
			if err == nil {
				return prepared, nil
			}
			lastErr = err
			if ctx.Err() != nil {
				return providerMedia{}, ctx.Err()
			}
		}
	} else {
		for _, page := range pages {
			found, err := pageCandidates(page)
			if err != nil {
				lastErr = err
				if ctx.Err() != nil {
					return providerMedia{}, ctx.Err()
				}
				continue
			}
			candidates := toCandidates(found, 4)
			media := candidates[0]
			media.Variants = candidates[1:]
			prepared, err := d.prepareWebProviderMediaWithFallback(ctx, media, source, name)
			if err == nil {
				return prepared, nil
			}
			lastErr = err
			if ctx.Err() != nil {
				return providerMedia{}, ctx.Err()
			}
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%s 播放解析失敗", name)
	}
	return providerMedia{}, fmt.Errorf("%s 播放解析失敗：%w；請稍後重試或改用其他片源", name, lastErr)
}

// generalResolveMediaURL resolves a possibly-relative media/page URL
// against its page, rejecting non-http(s) schemes and credentials.
func generalResolveMediaURL(base, raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	reference, err := url.Parse(raw)
	if err != nil || reference.User != nil {
		return ""
	}
	resolved := reference
	if !reference.IsAbs() {
		baseURL, parseErr := url.Parse(base)
		if parseErr != nil {
			return ""
		}
		resolved = baseURL.ResolveReference(reference)
	}
	if (resolved.Scheme != "https" && resolved.Scheme != "http") || resolved.Hostname() == "" || resolved.User != nil {
		return ""
	}
	return resolved.String()
}

// generalEmbedURLs returns one layer of iframe/embed targets from a
// play page.
func generalEmbedURLs(body, pageURL string) []string {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var embeds []string
	seen := map[string]bool{}
	for _, node := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && (node.Data == "iframe" || node.Data == "embed")
	}) {
		raw := firstNonEmpty(providerHTMLAttr(node, "src"), providerHTMLAttr(node, "data-src"))
		resolved := generalResolveMediaURL(pageURL, html.UnescapeString(strings.TrimSpace(raw)))
		if resolved == "" || seen[resolved] || resolved == pageURL {
			continue
		}
		seen[resolved] = true
		embeds = append(embeds, resolved)
		if len(embeds) >= 3 {
			break
		}
	}
	return embeds
}

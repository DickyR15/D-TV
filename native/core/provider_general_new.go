package core

// General （影視） sources added 2026-12-20 (Chen request): ppnix,
// SA影視， 蛋蛋魔法， 好片嚴選 and 劇場TV. They join the primary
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
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	htmlnet "golang.org/x/net/html"
)

const (
	sourcePPNix     = "ppnix"
	sourceSA        = "sa"
	sourceDDMF      = "ddmf"
	sourceHaopian   = "haopian"
	sourceJuchangTV = "juchangtv"
)

var (
	ppnixBaseURL     = "https://www.ppnix.com"
	saBaseURL        = "https://www.lsjys11.com"
	ddmfBaseURL      = "https://ddmf.net"
	haopianBaseURL   = "https://haopianwang.com"
	juchangTVBaseURL = "https://www.juchangtv.cc"
)

// isGeneralNewSource reports whether source is one of this batch.
func isGeneralNewSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourcePPNix, sourceSA, sourceDDMF, sourceHaopian, sourceJuchangTV:
		return true
	}
	return false
}

func generalNewName(source string) string {
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return "ppnix"
	case sourceSA:
		return "SA影視"
	case sourceDDMF:
		return "蛋蛋魔法"
	case sourceHaopian:
		return "好片嚴選"
	case sourceJuchangTV:
		return "劇場TV"
	}
	return "影視片源"
}

func generalNewBaseURL(source string) string {
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return ppnixBaseURL
	case sourceSA:
		return saBaseURL
	case sourceDDMF:
		return ddmfBaseURL
	case sourceHaopian:
		return haopianBaseURL
	case sourceJuchangTV:
		return juchangTVBaseURL
	}
	return ""
}

// generalNewCategories mirrors each site's own navigation (Chen:
// 分類與網頁相同）. SA影視's 短劇/英文短劇 sections stay out until
// Chen decides; 蛋蛋魔法 lists only its four general categories —
// its 福利視頻/直播 sections are never offered, and neither is a
// 全部/最新 aggregate that would mix them in (app_categories.go
// suppresses the host 全部 chip for ddmf, and an empty stored
// category loads 電影）.
func generalNewCategories(source string) []nativeCategory {
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return []nativeCategory{
			{ID: "movie", Name: "電影"},
			{ID: "tv", Name: "電視劇"},
		}
	case sourceSA:
		return []nativeCategory{
			{ID: "movie", Name: "電影"},
			{ID: "series", Name: "連續劇"},
			{ID: "variety", Name: "綜藝"},
			{ID: "anime", Name: "動漫"},
			{ID: "documentary", Name: "紀錄片"},
		}
	case sourceDDMF:
		// MacCMS type ids: 電視劇2/綜藝3/動漫4 evidenced, 電影1 inferred.
		return []nativeCategory{
			{ID: "1", Name: "電影"},
			{ID: "2", Name: "電視劇"},
			{ID: "3", Name: "綜藝"},
			{ID: "4", Name: "動漫"},
		}
	case sourceHaopian:
		// MacCMS type ids in site menu order (second-hand evidence).
		return []nativeCategory{
			{ID: "1", Name: "電影"},
			{ID: "2", Name: "電視劇"},
			{ID: "3", Name: "綜藝"},
			{ID: "4", Name: "動漫"},
			{ID: "5", Name: "紀錄片"},
			{ID: "6", Name: "短劇"},
		}
	case sourceJuchangTV:
		return []nativeCategory{
			{ID: "movie", Name: "電影"},
			{ID: "tv", Name: "劇集"},
			{ID: "anime", Name: "動漫"},
			{ID: "variety", Name: "綜藝"},
		}
	}
	return nil
}

func validGeneralNewCategory(source, category string) bool {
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
	for _, item := range generalNewCategories(source) {
		if item.ID == category {
			return item.Name
		}
	}
	return ""
}

var (
	ppnixIDPattern     = regexp.MustCompile(`^(?:movie|tv)/[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	saIDPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,127}$`)
	generalNewNumIDPat = regexp.MustCompile(`^[0-9]{1,12}$`)
)

func validGeneralNewID(source, id string) bool {
	id = strings.TrimSpace(id)
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return ppnixIDPattern.MatchString(id)
	case sourceSA:
		return saIDPattern.MatchString(id)
	case sourceDDMF, sourceHaopian, sourceJuchangTV:
		return generalNewNumIDPat.MatchString(id)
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
	case sourceSA:
		return []string{base + "/movie/detail/" + url.PathEscape(id)}
	case sourceDDMF, sourceHaopian:
		return []string{
			base + "/voddetail/" + id + ".html",
			base + "/index.php/voddetail/" + id + ".html",
			base + "/index.php/vod/detail/id/" + id + ".html",
		}
	case sourceJuchangTV:
		return []string{base + "/vod/" + id, base + "/vod/" + id + ".html"}
	}
	return nil
}

func generalNewDetailURL(source, id string) string {
	if urls := generalNewDetailURLs(source, id); len(urls) > 0 {
		return urls[0]
	}
	return ""
}

// generalNewCatalogURLs lists catalog/search URL shapes to try in
// order. Evidenced shapes come first; untested shapes are common
// conventions for the site's stack (MacCMS / search-page params),
// each accepted only when it parses into cards (and, for search,
// title-matching cards), so a wrong shape cannot silently serve
// the homepage as a category/search result.
func generalNewCatalogURLs(source string, page int, category, query string) []string {
	source = canonicalProviderSource(source)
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
			// Search shape unproven: in-site search conventions.
			kw := url.QueryEscape(query)
			add(base + "/tw/search?q=" + kw + "&page=" + pageText)
			add(base + "/tw/search?wd=" + kw + "&page=" + pageText)
			add(base + "/tw/search/" + url.PathEscape(query) + "/" + pageText + ".html")
			add(base + "/tw/search.html?wd=" + kw + "&page=" + pageText)
			add(base + "/search?q=" + kw + "&page=" + pageText)
			add(base + "/search?wd=" + kw + "&page=" + pageText)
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
	case sourceSA:
		// Search shape evidenced: /search?keywords=&page_size=24
		// (page param inferred). Catalog hides behind the SPA API,
		// so category browsing reuses the search shape with
		// category parameters in several conventions.
		if query != "" {
			add(base + "/search?keywords=" + url.QueryEscape(query) +
				"&page_size=24&page=" + pageText)
		} else if category == "" {
			add(base + "/search?keywords=&page_size=24&page=" + pageText)
			add(base + "/")
		} else {
			name := generalNewCategoryName(source, category)
			numeric := strconv.Itoa(saCategoryNumeric(category))
			for _, param := range []struct{ key, value string }{
				{"type", category}, {"type", name}, {"category", category},
				{"channel", category}, {"type", numeric}, {"category_id", numeric},
			} {
				add(base + "/search?keywords=&page_size=24&page=" + pageText +
					"&" + param.key + "=" + url.QueryEscape(param.value))
			}
			add(base + "/movie/list?type=" + url.QueryEscape(category) + "&page=" + pageText)
			add(base + "/list?type=" + url.QueryEscape(category) + "&page=" + pageText)
		}
	case sourceDDMF, sourceHaopian:
		// MacCMS conventions: vodshow/vodsearch.
		if query != "" {
			kw := url.PathEscape(query)
			add(base + "/vodsearch/" + kw + "-------------.html")
			if page > 1 {
				add(base + "/vodsearch/" + kw + "----------" + pageText + "---.html")
			}
			add(base + "/vodsearch.html?wd=" + url.QueryEscape(query) + "&page=" + pageText)
			add(base + "/index.php/vodsearch.html?wd=" + url.QueryEscape(query) + "&page=" + pageText)
			add(base + "/index.php/vod/search/wd/" + kw + "/page/" + pageText + ".html")
			add(base + "/search?wd=" + url.QueryEscape(query) + "&page=" + pageText)
		} else {
			if category == "" && source == sourceHaopian {
				add(base + "/")
			}
			if category == "" {
				// ddmf 全部 is never an aggregate (adult sections
				// would mix in); empty loads 電影.
				category = "1"
			}
			add(base + "/vodshow/" + category + "--------" + pageText + "---.html")
			add(base + "/vodshow/" + category + ".html?page=" + pageText)
			add(base + "/index.php/vodshow/" + category + "--------" + pageText + "---.html")
			add(base + "/vodtype/" + category + "-" + pageText + ".html")
			add(base + "/index.php/vod/type/id/" + category + "/page/" + pageText + ".html")
		}
	case sourceJuchangTV:
		if query != "" {
			kw := url.QueryEscape(query)
			add(base + "/search?wd=" + kw + "&page=" + pageText)
			add(base + "/vod/search?wd=" + kw + "&page=" + pageText)
			add(base + "/search?q=" + kw + "&page=" + pageText)
			add(base + "/vodsearch/" + url.PathEscape(query) + "-------------.html")
			add(base + "/vod/search.html?wd=" + kw + "&page=" + pageText)
		} else if category == "" {
			add(base + "/")
			add(base + "/vodshow/1--------" + pageText + "---.html")
		} else {
			numeric := strconv.Itoa(juchangCategoryNumeric(category))
			add(base + "/vodshow/" + category + "--------" + pageText + "---.html")
			add(base + "/vodshow/" + numeric + "--------" + pageText + "---.html")
			add(base + "/category/" + category + "?page=" + pageText)
			add(base + "/" + category + "?page=" + pageText)
			add(base + "/vodtype/" + numeric + "-" + pageText + ".html")
			add(base + "/vod/type/" + numeric + "?page=" + pageText)
		}
	}
	return urls
}

func saCategoryNumeric(category string) int {
	for index, item := range generalNewCategories(sourceSA) {
		if item.ID == category {
			return index + 1
		}
	}
	return 1
}

func juchangCategoryNumeric(category string) int {
	for index, item := range generalNewCategories(sourceJuchangTV) {
		if item.ID == category {
			return index + 1
		}
	}
	return 1
}

func (d *Downloader) fetchGeneralNewText(ctx context.Context, address, referer string) (string, error) {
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

// generalNewBlockedBody spots verification-wall interstitials so
// they surface as a formal access error instead of an empty
// catalog. The wall itself is never bypassed.
func generalNewBlockedBody(body string) bool {
	lower := strings.ToLower(body)
	for _, marker := range []string{
		"just a moment", "cf-challenge", "challenge-platform",
		"verify you are human", "人機驗證", "人机验证", "安全驗證", "安全验证",
	} {
		if strings.Contains(lower, marker) && !strings.Contains(lower, "voddetail") &&
			!strings.Contains(lower, "/movie/detail/") {
			return true
		}
	}
	return false
}

func (d *Downloader) fetchGeneralNewCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama, bool, error) {
	source = canonicalProviderSource(source)
	if !isGeneralNewSource(source) || page < 1 || page > 100000 ||
		!validGeneralNewCategory(source, category) {
		return nil, false, errors.New("影視片源目錄條件無效")
	}
	query = strings.TrimSpace(query)
	base := generalNewBaseURL(source)
	var lastErr error
	for _, address := range generalNewCatalogURLs(source, page, category, query) {
		body, err := d.fetchGeneralNewText(ctx, address, base+"/")
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			continue
		}
		items := parseGeneralNewCards(source, body, category)
		if query != "" {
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
		return items, len(items) >= 20, nil
	}
	if lastErr == nil {
		lastErr = errors.New("目錄讀取失敗")
	}
	return nil, false, fmt.Errorf("%s 目錄讀取失敗：%w", generalNewName(source), lastErr)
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
)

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
	case sourceSA:
		m := regexp.MustCompile(`^/movie/detail/([A-Za-z0-9][A-Za-z0-9._-]*)/?$`).FindStringSubmatch(path)
		if len(m) > 1 {
			id = m[1]
		}
	case sourceDDMF, sourceHaopian:
		m := regexp.MustCompile(`^/(?:index\.php/)?(?:voddetail/|vod/detail/id/)([0-9]{1,12})(?:\.html)?/?$`).FindStringSubmatch(path)
		if len(m) > 1 {
			id = m[1]
		}
	case sourceJuchangTV:
		m := regexp.MustCompile(`^/vod/([0-9]{1,12})(?:\.html)?/?$`).FindStringSubmatch(path)
		if len(m) > 1 {
			id = m[1]
		}
	}
	if !validGeneralNewID(source, id) {
		return ""
	}
	return id
}

// ddmfAdultMarkers are section words that must never enter the
// general catalog: 蛋蛋魔法 also carries 福利視頻/直播 sections.
var ddmfAdultMarkers = []string{
	"福利視頻", "福利视频", "福利", "直播", "成人視頻", "成人视频", "18禁", "倫理片", "伦理片",
}

func ddmfChunkAdult(chunk string) bool {
	text := adultClean(chunk)
	for _, marker := range ddmfAdultMarkers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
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
		"電影": {"電影", "电影"}, "電視劇": {"電視劇", "电视剧"},
		"連續劇": {"連續劇", "连续剧"}, "劇集": {"劇集", "剧集"},
		"綜藝": {"綜藝", "综艺"}, "動漫": {"動漫", "动漫", "動畫", "动画"},
		"紀錄片": {"紀錄片", "纪录片"}, "短劇": {"短劇", "短剧"},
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

// parseGeneralNewCards parses catalog/search cards generically:
// detail anchors with poster + title, plus detail paths embedded
// in SPA JSON (SA影視） with nearby title/cover fields. category is
// the requested category id ("" for 全部/search): cards from a
// category page carry that category; search/all cards carry the
// category read from the card itself. For ddmf the adult filter
// always applies and a search/all card whose category cannot be
// recognized is dropped rather than risk surfacing 福利/直播.
func parseGeneralNewCards(source, body, category string) []Drama {
	source = canonicalProviderSource(source)
	base := generalNewBaseURL(source)
	requested := generalNewCategoryName(source, category)
	var items []Drama
	seen := map[string]bool{}
	add := func(id, title, cover, remark, chunk string) {
		if id == "" || seen[id] {
			return
		}
		if source == sourceDDMF && ddmfChunkAdult(chunk) {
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
			if source == sourceDDMF && cardCategory == "" {
				// Unclassifiable ddmf card: drop (adult filter).
				return
			}
		}
		seen[id] = true
		title = adultClean(title)
		if title == "" {
			title = id
		}
		episodes := 0
		if m := generalNewEpisodeCount.FindStringSubmatch(adultClean(chunk)); len(m) > 1 {
			episodes, _ = strconv.Atoi(m[1])
		}
		items = append(items, Drama{
			ID: providerDramaID(source, id), Source: source, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover,
			ChannelName:  generalNewName(source),
			CategoryName: cardCategory, TypeName: cardCategory,
			Remark:       truncate(adultClean(remark), 64),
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
		// anchor so category/adult/episode evidence cannot bleed
		// across cards (ddmf adult filter depends on this).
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
		add(id, newSourceCardTitle(anchorTag, chunk),
			newSourceCardCover(anchorTag, chunk, base+"/"), remark, chunk)
		if len(items) >= 200 {
			return items
		}
	}
	// SPA/JSON fallback: detail paths inside script JSON with
	// title/cover fields nearby (SA影視 catalog API payloads).
	for _, m := range regexp.MustCompile(`(?i)(?:/movie/detail/|/voddetail/|/vod/)([A-Za-z0-9][A-Za-z0-9._-]*)`).
		FindAllStringSubmatchIndex(body, -1) {
		id := generalNewIDFromHref(source, body[m[0]:m[1]])
		if id == "" || seen[id] {
			continue
		}
		start := max(0, m[0]-900)
		chunk := body[start:min(len(body), m[1]+900)]
		title := generalNewJSONStringField(chunk, "title", "name", "vod_name")
		cover := generalNewJSONStringField(chunk, "cover", "poster", "pic", "vod_pic", "image", "thumb")
		if resolved := adultSafeImageURL(base+"/", cover); resolved != "" {
			cover = resolved
		} else {
			cover = ""
		}
		add(id, title, cover, "", chunk)
		if len(items) >= 200 {
			break
		}
	}
	return items
}

// generalNewJSONStringField reads a string field from a JSON-ish
// chunk, undoing \/ and \uXXXX escapes via the JSON decoder.
func generalNewJSONStringField(chunk string, keys ...string) string {
	for _, key := range keys {
		pattern := regexp.MustCompile(`(?i)"` + regexp.QuoteMeta(key) + `"\s*:\s*"((?:\\.|[^"\\])*)"`)
		if m := pattern.FindStringSubmatch(chunk); len(m) > 1 {
			var value string
			if err := json.Unmarshal([]byte(strconv.Quote(m[1])), &value); err == nil &&
				strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
			if value := strings.ReplaceAll(m[1], `\/`, "/"); strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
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
	for _, address := range generalNewDetailURLs(source, id) {
		body, err := d.fetchGeneralNewText(ctx, address, base+"/")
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

func parseGeneralNewDetail(source, id, body, pageURL string) (Drama, []Chapter, error) {
	source = canonicalProviderSource(source)
	base := generalNewBaseURL(source)
	if source == sourceDDMF {
		// A detail page that declares itself 福利/直播 is not a
		// general work; refuse it formally (adult filter).
		head := body[:min(len(body), 20000)]
		if ddmfChunkAdult(adultMetaValue(head, "og:title")+" "+generalNewChunkCategory(source, head)) &&
			generalNewChunkCategory(source, head) == "" {
			return Drama{}, nil, errors.New("蛋蛋魔法此作品不屬於影視分類")
		}
	}
	title := extraAdultTitle(body, id)
	title = regexp.MustCompile(`(?i)\s*[-|—_]\s*(?:ppnix.*|SA影視.*|SA影视.*|蛋蛋魔法.*|好片嚴選.*|好片严选.*|劇場TV.*|剧场TV.*)$`).
		ReplaceAllString(title, "")
	title = strings.TrimSpace(title)
	if title == "" {
		title = id
	}
	desc := adultClean(adultMetaValue(body, "description"))
	if desc == "" {
		desc = adultClean(adultMetaValue(body, "og:description"))
	}
	covers := extraAdultDetailCoverCandidates(body, base+"/", source)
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
	chapters := parseGeneralNewChapters(source, id, body, pageURL)
	drama.TotalEpisode = len(chapters)
	drama.EpisodeCount = len(chapters)
	drama.EpisodesVerified = len(chapters) > 1
	return drama, chapters, nil
}

type generalNewEpisodeLink struct {
	line    int
	episode int
	title   string
	url     string
}

var (
	generalNewMacCMSPlayPattern = regexp.MustCompile(`(?i)/(?:index\.php/)?vodplay/([0-9]{1,12})-([0-9]{1,3})-([0-9]{1,5})\.html`)
	generalNewMacCMSPlayV10     = regexp.MustCompile(`(?i)/(?:index\.php/)?vod/play/id/([0-9]{1,12})/sid/([0-9]{1,3})/nid/([0-9]{1,5})`)
	generalNewEpisodeTitlePat   = regexp.MustCompile(`第\s*([0-9]+)\s*[集話话期回]|(?i)\bEP?\s*([0-9]+)\b|^\s*([0-9]+)\s*$`)
)

// parseGeneralNewChapters builds the episode list: MacCMS play
// links grouped by line (primary line = most episodes, other lines
// become playback variants of the same episode),
// generic play/episode anchors otherwise, and a single 正片 chapter
// resolving from the detail page when no play list is in the markup.
func parseGeneralNewChapters(source, id, body, pageURL string) []Chapter {
	base := generalNewBaseURL(source)
	var links []generalNewEpisodeLink
	seenURL := map[string]bool{}
	addLink := func(line, episode int, title, rawURL string) {
		resolved := generalResolveMediaURL(pageURL, html.UnescapeString(strings.TrimSpace(rawURL)))
		if resolved == "" || seenURL[resolved] {
			return
		}
		seenURL[resolved] = true
		if line < 1 {
			line = 1
		}
		links = append(links, generalNewEpisodeLink{
			line: line, episode: episode,
			title: truncate(adultClean(title), 128), url: resolved,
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
		if pm := generalNewMacCMSPlayPattern.FindStringSubmatch(href); len(pm) > 3 {
			if pm[1] != id {
				continue
			}
			line, _ := strconv.Atoi(pm[2])
			episode, _ := strconv.Atoi(pm[3])
			addLink(line, episode, label, href)
			continue
		}
		if pm := generalNewMacCMSPlayV10.FindStringSubmatch(href); len(pm) > 3 {
			if pm[1] != id {
				continue
			}
			line, _ := strconv.Atoi(pm[2])
			episode, _ := strconv.Atoi(pm[3])
			addLink(line, episode, label, href)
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
		addLink(1, episode, label, href)
	}
	if len(links) == 0 {
		return []Chapter{{
			ID: providerChapterID(source, id, "1"), Source: source, Title: "正片",
			PageURL: pageURL, Referer: base + "/",
			VideoURL: "adult-page://" + pageURL, CurrentEpisode: rawEpisode(1),
		}}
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
		playLine := ""
		if len(lineOrder) > 1 {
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
			known[variant] = true
		}
	}
	for position, link := range lines[primary] {
		var variants []string
		for _, line := range lineOrder {
			if line == primary {
				continue
			}
			candidate := ""
			for _, other := range lines[line] {
				if link.episode > 0 && other.episode == link.episode {
					candidate = other.url
					break
				}
			}
			if candidate == "" && position < len(lines[line]) {
				candidate = lines[line][position].url
			}
			if candidate != "" && candidate != link.url && !containsString(variants, candidate) {
				variants = append(variants, candidate)
			}
		}
		appendChapter(link, variants)
	}
	for _, line := range lineOrder {
		if line == primary {
			continue
		}
		for _, link := range lines[line] {
			if !known[link.url] {
				appendChapter(link, nil)
			}
		}
	}
	return chapters
}

func generalNewEpisodeNumber(label string) int {
	m := generalNewEpisodeTitlePat.FindStringSubmatch(strings.TrimSpace(label))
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
	pages := []string{}
	seenPage := map[string]bool{}
	addPage := func(candidate string) {
		candidate = strings.TrimSpace(strings.TrimPrefix(candidate, "adult-page://"))
		if candidate == "" || seenPage[candidate] {
			return
		}
		if generalResolveMediaURL(base+"/", candidate) == "" {
			return
		}
		seenPage[candidate] = true
		pages = append(pages, candidate)
	}
	addPage(task.Chapter.PageURL)
	for _, variant := range task.Chapter.PlaybackVariants {
		addPage(variant)
	}
	if len(pages) == 0 && validGeneralNewID(source, id) {
		// Rebuild from identity: MacCMS play page, then detail.
		if source == sourceDDMF || source == sourceHaopian {
			episode, _ := strconv.Atoi(task.Chapter.EpisodeString(task.Index))
			if episode < 1 {
				episode = 1
			}
			addPage(fmt.Sprintf("%s/vodplay/%s-1-%d.html", base, id, episode))
		}
		addPage(generalNewDetailURL(source, id))
	}
	if len(pages) == 0 {
		return providerMedia{}, fmt.Errorf("%s 播放頁網址無效，請重新整理詳情", name)
	}
	var lastErr error
	for _, page := range pages {
		body, err := d.fetchGeneralNewText(ctx, page, base+"/")
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return providerMedia{}, ctx.Err()
			}
			continue
		}
		type foundMedia struct{ address, referer string }
		var found []foundMedia
		for _, address := range generalNewMediaCandidates(body, page) {
			found = append(found, foundMedia{address, page})
		}
		if len(found) == 0 {
			// One iframe/embed layer of the play page.
			for _, embed := range generalEmbedURLs(body, page) {
				embedBody, embedErr := d.fetchGeneralNewText(ctx, embed, page)
				if embedErr != nil {
					lastErr = embedErr
					continue
				}
				for _, address := range generalNewMediaCandidates(embedBody, embed) {
					found = append(found, foundMedia{address, embed})
				}
				if len(found) > 0 {
					break
				}
			}
		}
		if len(found) == 0 {
			lastErr = fmt.Errorf("%s 播放頁沒有提供可播放串流（m3u8/mp4）", name)
			continue
		}
		var candidates []providerMedia
		for _, item := range found {
			if len(candidates) >= 4 {
				break
			}
			candidates = append(candidates, providerMedia{
				URL: item.address, Referer: item.referer, Label: task.Chapter.PlayLine,
				credentials: &providerMediaCredentials{referer: item.referer, userAgent: adultUserAgent},
			})
		}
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

package core

// General （影視） sources added 2026-12-20 (Chen request): ppnix,
// SA影視， 好片嚴選 and 劇場TV （蛋蛋魔法 deleted outright the same
// day at Chen's direction; only its retired identity remains).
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
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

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
	haopianBaseURL   = "https://haopianwang.com"
	juchangTVBaseURL = "https://www.juchangtv.cc"
)

// isGeneralNewSource reports whether source is one of this batch.
func isGeneralNewSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourcePPNix, sourceSA, sourceHaopian, sourceJuchangTV:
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
	case sourceHaopian:
		return haopianBaseURL
	case sourceJuchangTV:
		return juchangTVBaseURL
	}
	return ""
}

// generalNewCategories mirrors each site's own main navigation
// (Chen 2026-12-20 screenshots): ppnix 電影/電視劇 （熱門電影
// deleted; genre/area/year are filters, never chips), SA影視
// 電影/電視劇/綜藝/動漫/紀錄片/短劇/音樂， 好片嚴選
// 電影/劇集/綜藝/動漫/短劇/紀錄片/熱播榜， 劇場TV
// 電影/電視劇/綜藝/動漫/紀錄片. The host 全部 chip is the site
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
	case sourceSA:
		return []nativeCategory{
			{ID: "movie", Name: "電影"},
			{ID: "tv", Name: "電視劇"},
			{ID: "variety", Name: "綜藝"},
			{ID: "anime", Name: "動漫"},
			{ID: "documentary", Name: "紀錄片"},
			{ID: "short", Name: "短劇"},
			{ID: "music", Name: "音樂"},
		}
	case sourceHaopian:
		return []nativeCategory{
			{ID: "movie", Name: "電影"},
			{ID: "tv", Name: "劇集"},
			{ID: "variety", Name: "綜藝"},
			{ID: "anime", Name: "動漫"},
			{ID: "short", Name: "短劇"},
			{ID: "documentary", Name: "紀錄片"},
			{ID: "rank", Name: "熱播榜"},
		}
	case sourceJuchangTV:
		return []nativeCategory{
			{ID: "movie", Name: "電影"},
			{ID: "tv", Name: "電視劇"},
			{ID: "variety", Name: "綜藝"},
			{ID: "anime", Name: "動漫"},
			{ID: "documentary", Name: "紀錄片"},
		}
	}
	return nil
}

// generalNewNormalizeCategory maps legacy category ids (stored
// selections / cache keys from the first build) onto the current
// semantic ids, preserving what the user actually selected:
// SA 連續劇 (series) is 電視劇； 好片嚴選 numeric ids keep their
// old meaning (5 was 紀錄片， 6 was 短劇 — the site menu order is
// the reverse, which is exactly why ids are semantic now);
// 劇場TV numeric type ids map to their section.
func generalNewNormalizeCategory(source, category string) string {
	category = strings.TrimSpace(category)
	switch canonicalProviderSource(source) {
	case sourceSA:
		if category == "series" {
			return "tv"
		}
	case sourceHaopian:
		switch category {
		case "1":
			return "movie"
		case "2":
			return "tv"
		case "3":
			return "variety"
		case "4":
			return "anime"
		case "5":
			return "documentary"
		case "6":
			return "short"
		}
	case sourceJuchangTV:
		switch category {
		case "1":
			return "movie"
		case "2":
			return "tv"
		case "3":
			return "variety"
		case "4":
			return "anime"
		case "20":
			return "documentary"
		}
	}
	return category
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
	ppnixIDPattern     = regexp.MustCompile(`^(?:movie|tv)/[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	saIDPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,127}$`)
	generalNewNumIDPat = regexp.MustCompile(`^[0-9]{1,12}$`)
	// 劇場TV detail addresses are /v/{numeric id}-{slug}.html
	// (verified 2026-12-20); the stored id is the numeric part so
	// detail/play addresses rebuild without the slug.
	juchangIDPattern = regexp.MustCompile(`^[0-9]{1,12}$`)
)

func validGeneralNewID(source, id string) bool {
	id = strings.TrimSpace(id)
	switch canonicalProviderSource(source) {
	case sourcePPNix:
		return ppnixIDPattern.MatchString(id)
	case sourceSA:
		return saIDPattern.MatchString(id)
	case sourceHaopian:
		return generalNewNumIDPat.MatchString(id)
	case sourceJuchangTV:
		return juchangIDPattern.MatchString(id)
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
	case sourceHaopian:
		// Evidenced detail shape is /tw/voddetail/{id}.html; the
		// no-prefix MacCMS shapes stay as fallbacks.
		return []string{
			base + "/tw/voddetail/" + id + ".html",
			base + "/voddetail/" + id + ".html",
			base + "/tw/index.php/voddetail/" + id + ".html",
			base + "/index.php/voddetail/" + id + ".html",
			base + "/tw/vod/detail/id/" + id + ".html",
			base + "/index.php/vod/detail/id/" + id + ".html",
		}
	case sourceJuchangTV:
		// /v/{id}-{slug}.html is the evidenced shape; the bare
		// /v/{id}.html and MacCMS shapes stay as fallbacks.
		return []string{
			base + "/v/" + id + "-v.html",
			base + "/v/" + id + ".html",
			base + "/vod/" + id,
			base + "/voddetail/" + id + ".html",
		}
	}
	return nil
}

func generalNewDetailURL(source, id string) string {
	if urls := generalNewDetailURLs(source, id); len(urls) > 0 {
		return urls[0]
	}
	return ""
}

// Site type ids behind the semantic category ids, verified
// against the live sites 2026-12-20: SA影視 cat_id
// （電影13/電視劇12/綜藝11/動漫14/紀錄片15/短劇16/音樂17 from its
// SSR filter payload), 好片嚴選 vodshow type ids
// （電影1/劇集2/綜藝3/動漫4/短劇5/紀錄片6, 熱播榜 is
// /tw/label/rank.html), 劇場TV /t/{id}/ （電影1/電視劇2/綜藝3/
// 動漫4/紀錄片20).
func saCategoryID(category string) string {
	switch generalNewNormalizeCategory(sourceSA, category) {
	case "movie":
		return "13"
	case "tv":
		return "12"
	case "variety":
		return "11"
	case "anime":
		return "14"
	case "documentary":
		return "15"
	case "short":
		return "16"
	case "music":
		return "17"
	}
	return ""
}

func haopianCategoryID(category string) string {
	switch generalNewNormalizeCategory(sourceHaopian, category) {
	case "movie":
		return "1"
	case "tv":
		return "2"
	case "variety":
		return "3"
	case "anime":
		return "4"
	case "short":
		return "5"
	case "documentary":
		return "6"
	}
	return ""
}

func juchangCategoryID(category string) string {
	switch generalNewNormalizeCategory(sourceJuchangTV, category) {
	case "movie":
		return "1"
	case "tv":
		return "2"
	case "variety":
		return "3"
	case "anime":
		return "4"
	case "documentary":
		return "20"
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
		// SSR list/search pages carry the results in the Nuxt
		// payload (the JSON API answers obfuscated and is not
		// touched). The SSR page parameter is ignored by the
		// site, so pagination widens page_size and the caller
		// slices this page's window out of the payload.
		pageSize := strconv.Itoa(saCatalogPageSize * page)
		if query != "" {
			add(base + "/search?keywords=" + url.QueryEscape(query) +
				"&page_size=" + pageSize)
		} else {
			params := url.Values{"position": {"movie"}, "page_size": {pageSize}}
			if catID := saCategoryID(category); catID != "" {
				params.Set("cat_id", catID)
			}
			for _, key := range []string{"tag_id", "area", "language", "year", "update_status", "order"} {
				if value := strings.TrimSpace(filters[key]); value != "" {
					params.Set(key, value)
				}
			}
			add(base + "/movie/list?" + params.Encode())
		}
	case sourceHaopian:
		if query != "" {
			// Evidenced: GET /vodsearch.html?wd= (site search form).
			address := base + "/vodsearch.html?wd=" + url.QueryEscape(query)
			if page > 1 {
				address += "&page=" + pageText
			}
			add(address)
			add(base + "/tw/vodsearch.html?wd=" + url.QueryEscape(query) + "&page=" + pageText)
		} else if category == "rank" {
			add(base + "/tw/label/rank.html")
		} else {
			typeID := haopianCategoryID(category)
			if typeID == "" {
				// 全部/首頁： the homepage carries real cards.
				if page == 1 {
					add(base + "/tw/")
				}
				typeID = "1"
			}
			if sub := strings.TrimSpace(filters["type"]); sub != "" {
				typeID = sub
			}
			// /vodshow/{id}[/area/{area}][/year/{year}][/by/{by}]
			// [/page/{n}].html (combination verified live).
			path := "/vodshow/" + typeID
			if area := strings.TrimSpace(filters["area"]); area != "" {
				path += "/area/" + url.PathEscape(area)
			}
			if year := strings.TrimSpace(filters["year"]); year != "" {
				path += "/year/" + year
			}
			if by := strings.TrimSpace(filters["by"]); by != "" {
				path += "/by/" + by
			}
			if page > 1 {
				path += "/page/" + pageText
			}
			add(base + path + ".html")
			if page == 1 && len(filters) == 0 {
				add(base + "/tw/vodshow/" + typeID + ".html")
			}
		}
	case sourceJuchangTV:
		if query != "" {
			kw := url.QueryEscape(query)
			add(base + "/search?q=" + kw + "&page=" + pageText)
			add(base + "/search?wd=" + kw + "&page=" + pageText)
		} else {
			typeID := juchangCategoryID(category)
			if typeID == "" {
				if page == 1 {
					add(base + "/")
				}
				typeID = "1"
			}
			params := url.Values{}
			for _, key := range []string{"class", "area", "year", "by"} {
				if value := strings.TrimSpace(filters[key]); value != "" {
					params.Set(key, value)
				}
			}
			if page > 1 {
				params.Set("page", pageText)
			}
			if len(params) == 0 {
				add(base + "/t/" + typeID + "/")
			} else if filters["class"] != "" || filters["area"] != "" ||
				filters["year"] != "" || filters["by"] != "" {
				// Filtered listings live under /t/{id}/s/?…
				add(base + "/t/" + typeID + "/s/?" + params.Encode())
			} else {
				add(base + "/t/" + typeID + "/?" + params.Encode())
			}
		}
	}
	return urls
}

const saCatalogPageSize = 48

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
			!strings.Contains(lower, "/movie/detail/") &&
			!strings.Contains(lower, "vodplay") && !strings.Contains(lower, "/vod/") {
			return true
		}
	}
	return false
}

func (d *Downloader) fetchGeneralNewCatalog(ctx context.Context, source string, page int, category, query string, filterSets ...map[string]string) ([]Drama, bool, error) {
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
		if source == sourceSA {
			// SSR pagination widens page_size; slice this page's
			// window (ads already dropped by the payload parser).
			start := (page - 1) * saCatalogPageSize
			if start >= len(items) {
				return nil, false, fmt.Errorf("%s 目錄沒有更多作品", generalNewName(source))
			}
			end := min(len(items), start+saCatalogPageSize)
			return items[start:end], end < len(items) || len(items) >= saCatalogPageSize*page, nil
		}
		if len(items) == 0 {
			lastErr = fmt.Errorf("%s 目錄沒有可辨識的作品卡片", generalNewName(source))
			continue
		}
		if category == "rank" {
			return items, false, nil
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
	case sourceHaopian:
		// 好片嚴選 detail links carry a /tw/ language prefix
		// (/tw/voddetail/{id}.html); bare shapes appear on
		// filtered listings.
		m := regexp.MustCompile(`^/(?:tw/)?(?:index\.php/)?(?:voddetail/|vod/detail/id/)([0-9]{1,12})(?:\.html)?/?$`).FindStringSubmatch(path)
		if len(m) > 1 {
			id = m[1]
		}
	case sourceJuchangTV:
		// Evidenced detail shape /v/{numeric id}-{slug}.html.
		m := regexp.MustCompile(`^/v/([0-9]{1,12})-[A-Za-z0-9._-]+\.html$`).FindStringSubmatch(path)
		if len(m) > 1 {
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
		"電影": {"電影", "电影"}, "電視劇": {"電視劇", "电视剧", "連續劇", "连续剧"},
		"連續劇": {"連續劇", "连续剧"}, "劇集": {"劇集", "剧集"},
		"綜藝": {"綜藝", "综艺"}, "動漫": {"動漫", "动漫", "動畫", "动画"},
		"紀錄片": {"紀錄片", "纪录片"}, "短劇": {"短劇", "短剧"}, "音樂": {"音樂", "音乐"},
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

// JSON field vocabularies for SPA/MacCMS payloads (SA影視 Nuxt
// data, MacCMS JSON-LD): title and poster hide under many keys.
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
		"劇場TV", "剧场TV",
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

// --- SA影視 Nuxt payload -------------------------------------------------
//
// SA影視 list/search/detail pages are SSR: the results ride the
// __NUXT_DATA__ devalue payload (the JSON API answers obfuscated
// and is deliberately not touched). The payload is a flat array;
// objects reference values by index, and ["ShallowReactive", n] /
// ["Reactive", n] wrappers point at their payload. Resolving it
// yields the site's own card fields (name/slug/id/img/category/
// duration), so no anchor scraping is involved and ad entries
// (type "ad") are dropped by type, never shown as works.

func parseNuxtPayload(body string) []any {
	match := regexp.MustCompile(`(?is)<script[^>]*id="__NUXT_DATA__"[^>]*>(.*?)</script>`).
		FindStringSubmatch(body)
	if len(match) < 2 {
		return nil
	}
	var data []any
	if err := json.Unmarshal([]byte(match[1]), &data); err != nil {
		return nil
	}
	return data
}

func nuxtResolve(data []any, value any, depth int) any {
	if depth > 24 {
		return nil
	}
	switch typed := value.(type) {
	case float64:
		index := int(typed)
		if typed == float64(index) && index >= 0 && index < len(data) {
			return nuxtResolve(data, data[index], depth+1)
		}
		return typed
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = nuxtResolve(data, item, depth+1)
		}
		return out
	case []any:
		if len(typed) == 2 {
			if _, ok := typed[0].(string); ok {
				if _, ok := typed[1].(float64); ok {
					return nuxtResolve(data, typed[1], depth+1)
				}
			}
		}
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = nuxtResolve(data, item, depth+1)
		}
		return out
	}
	return value
}

// nuxtDataEntry resolves the payload entry whose key starts with
// prefix (e.g. "/search/movie-POST-"), or nil.
func nuxtDataEntry(body, prefix string) any {
	data := parseNuxtPayload(body)
	if len(data) < 3 {
		return nil
	}
	// data[1] is {data: <root index>, state: …, …}; the root map
	// carries the "/search/movie-POST-…" style keys.
	var roots []map[string]any
	if head, ok := data[1].(map[string]any); ok {
		if index, ok := head["data"].(float64); ok &&
			int(index) >= 0 && int(index) < len(data) {
			if root, ok := data[int(index)].(map[string]any); ok {
				roots = append(roots, root)
			}
		}
	}
	for _, item := range data {
		if root, ok := item.(map[string]any); ok {
			roots = append(roots, root)
		}
	}
	for _, root := range roots {
		for key, value := range root {
			if strings.HasPrefix(key, prefix) {
				return nuxtResolve(data, value, 0)
			}
		}
	}
	return nil
}

func nuxtString(object map[string]any, key string) string {
	if value, ok := object[key].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

// parseSACatalogPayload reads /search/movie results from the SSR
// payload: real works only (type video, real title, poster);
// search highlight markup is stripped from titles.
func parseSACatalogPayload(body, category string) []Drama {
	entry, ok := nuxtDataEntry(body, "/search/movie-POST-").(map[string]any)
	if !ok {
		return nil
	}
	rows, _ := entry["data"].([]any)
	requested := generalNewCategoryName(sourceSA, category)
	var items []Drama
	seen := map[string]bool{}
	for _, row := range rows {
		object, ok := row.(map[string]any)
		if !ok || nuxtString(object, "type") != "video" {
			continue
		}
		slug := nuxtString(object, "slug")
		rawID := nuxtString(object, "id")
		if slug == "" || rawID == "" {
			continue
		}
		id := slug + "-" + rawID
		title := adultClean(regexp.MustCompile(`(?s)<[^>]*>`).
			ReplaceAllString(nuxtString(object, "name"), ""))
		cover := adultSafeImageURL(saBaseURL+"/", nuxtString(object, "img"))
		if seen[id] || cover == "" || generalNewGarbageTitle(title, id) {
			continue
		}
		seen[id] = true
		cardCategory := requested
		if cardCategory == "" {
			cardCategory = generalNewChunkCategory(sourceSA,
				nuxtString(object, "category"))
		}
		remark := nuxtString(object, "duration")
		episodes := 0
		if m := generalNewEpisodeCount.FindStringSubmatch(remark); len(m) > 1 {
			episodes, _ = strconv.Atoi(m[1])
		}
		items = append(items, Drama{
			ID: providerDramaID(sourceSA, id), Source: sourceSA, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover,
			ChannelName:  generalNewName(sourceSA),
			CategoryName: cardCategory, TypeName: cardCategory,
			Remark:       truncate(remark, 64),
			TotalEpisode: episodes, EpisodeCount: episodes,
		})
	}
	return items
}

// parseGeneralNewCards parses catalog/search cards generically:
// detail anchors with poster + title, plus detail paths embedded
// in SPA JSON (SA影視） with nearby title/cover fields. category is
// the requested category id ("" for 全部/search): cards from a
// category page carry that category; search/all cards carry the
// category read from the card itself. For ddmf the adult filter
// always applies and a search/all card whose category cannot be
// recognized is dropped rather than risk surfacing 福利/直播.
//
// A card whose title cannot be repaired past its own id/slug is
// garbage (SA影視 SPA shell card, 好片嚴選 numeric-id title): it is
// dropped without marking the id seen, so a later anchor/JSON
// object for the same work can still repair it, and a catalog of
// only garbage fails formally instead of succeeding with one
// slug card. ppnix keeps its original extraction untouched.
func parseGeneralNewCards(source, body, category string) []Drama {
	source = canonicalProviderSource(source)
	if source == sourceSA {
		if items := parseSACatalogPayload(body, category); len(items) > 0 {
			return items
		}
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
		// anchor so title/poster/category/adult/episode evidence
		// cannot bleed across cards (ddmf adult filter and the
		// SA garbage card both depend on this).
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
	// title/cover fields nearby (SA影視 catalog API payloads).
	// Each chunk is bounded by the neighbouring different work's
	// detail path, and the field closest to this work's path
	// wins, so titles/posters/episode counts cannot bleed across
	// cards in a dense payload.
	type jsonCard struct {
		id         string
		start, end int
	}
	var jsonCards []jsonCard
	for _, m := range regexp.MustCompile(`(?i)(?:/movie/detail/|/voddetail/|/vod/)([A-Za-z0-9][A-Za-z0-9._-]*)`).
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
	if source == sourceSA {
		// Nuxt payloads may list works as slug objects with no
		// detail path at all (the router builds /movie/detail/
		// {slug} client-side). A slug/id object counts only with
		// a real title AND a poster in its own bounded chunk.
		slugPattern := regexp.MustCompile(`(?i)"(?:slug|vod_slug|detail_slug|id)"\s*:\s*"([A-Za-z0-9][A-Za-z0-9._-]*-[A-Za-z0-9._-]*)"`)
		matches := slugPattern.FindAllStringSubmatchIndex(body, -1)
		for index, m := range matches {
			id := body[m[2]:m[3]]
			if seen[id] || !validGeneralNewID(source, id) {
				continue
			}
			start := max(0, m[0]-1200)
			end := min(len(body), m[1]+1200)
			for _, prev := range matches[:index] {
				if prev[1] > start && prev[1] <= m[0] &&
					body[prev[2]:prev[3]] != id {
					start = prev[1]
				}
			}
			for _, next := range matches[index+1:] {
				if next[0] < end && next[0] >= m[1] &&
					body[next[2]:next[3]] != id {
					end = next[0]
					break
				}
			}
			title, cover, remark, evidence := generalNewJSONCardFields(
				source, body, start, end, m[0], m[1], id, base)
			if cover == "" {
				continue
			}
			add(id, title, cover, remark, evidence)
			if len(items) >= 200 {
				break
			}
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
func generalNewJSONStringField(chunk string, keys ...string) string {
	for _, key := range keys {
		pattern := regexp.MustCompile(`(?i)"` + regexp.QuoteMeta(key) + `"\s*:\s*"((?:\\.|[^"\\])*)"`)
		if m := pattern.FindStringSubmatch(chunk); len(m) > 1 {
			if value := generalNewJSONUnescape(m[1]); value != "" {
				return value
			}
		}
	}
	return ""
}

// parseSADetailPayload reads the /movie/detail SSR payload: real
// title/poster/category plus the episode list (links items carry
// each episode's lid). Playback itself goes through the site's
// obfuscated API, which is not touched; chapters resolve from
// the detail page and fail formally if no stream is exposed.
func parseSADetailPayload(id, body, pageURL string) (Drama, []Chapter, bool) {
	entry, ok := nuxtDataEntry(body, "/movie/detail-POST-").(map[string]any)
	if !ok {
		return Drama{}, nil, false
	}
	data, ok := entry["data"].(map[string]any)
	if !ok {
		return Drama{}, nil, false
	}
	title := adultClean(nuxtString(data, "name"))
	if generalNewGarbageTitle(title, id) {
		return Drama{}, nil, false
	}
	cover := adultSafeImageURL(saBaseURL+"/", nuxtString(data, "img"))
	category := ""
	if categoryObject, ok := data["category"].(map[string]any); ok {
		category = generalNewChunkCategory(sourceSA,
			nuxtString(categoryObject, "name"))
	}
	desc := adultClean(nuxtString(data, "description"))
	drama := Drama{
		ID: providerDramaID(sourceSA, id), Source: sourceSA, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(desc, 12000), Intro: truncate(desc, 12000),
		Cover: cover, CoverURL: cover,
		ChannelName:  generalNewName(sourceSA),
		CategoryName: category, TypeName: category,
	}
	var chapters []Chapter
	if links, ok := data["links"].([]any); ok && len(links) > 0 {
		if group, ok := links[0].(map[string]any); ok {
			if episodes, ok := group["items"].([]any); ok {
				for index, row := range episodes {
					object, ok := row.(map[string]any)
					if !ok {
						continue
					}
					episodeTitle := adultClean(nuxtString(object, "name"))
					if episodeTitle == "" {
						episodeTitle = fmt.Sprintf("第%d集", index+1)
					}
					chapters = append(chapters, Chapter{
						ID:     providerChapterID(sourceSA, id, strconv.Itoa(index+1)),
						Source: sourceSA, Title: episodeTitle,
						PageURL: pageURL, Referer: saBaseURL + "/",
						VideoURL:       "adult-page://" + pageURL,
						CurrentEpisode: rawEpisode(index + 1),
					})
				}
			}
		}
	}
	if len(chapters) == 0 {
		chapters = []Chapter{{
			ID: providerChapterID(sourceSA, id, "1"), Source: sourceSA,
			Title: "正片", PageURL: pageURL, Referer: saBaseURL + "/",
			VideoURL: "adult-page://" + pageURL, CurrentEpisode: rawEpisode(1),
		}}
	}
	drama.TotalEpisode = len(chapters)
	drama.EpisodeCount = len(chapters)
	drama.EpisodesVerified = len(chapters) > 1
	return drama, chapters, true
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
	if source == sourceSA {
		if drama, chapters, ok := parseSADetailPayload(id, body, pageURL); ok {
			return drama, chapters, nil
		}
	}
	base := generalNewBaseURL(source)
	title := extraAdultTitle(body, id)
	title = regexp.MustCompile(`(?i)\s*[-|—_]\s*(?:ppnix.*|SA影視.*|SA影视.*|蛋蛋魔法.*|好片嚴選.*|好片严选.*|劇場TV.*|剧场TV.*)$`).
		ReplaceAllString(title, "")
	title = strings.TrimSpace(title)
	// Site detail titles wrap the work name: 好片嚴選
	// 《奧德賽/奧德賽2026》(2026)HD… and 劇場TV 观看《蚊子杯…》2026年…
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
			candidate = regexp.MustCompile(`(?i)\s*[-|—_]\s*(?:SA影視.*|SA影视.*|蛋蛋魔法.*|好片嚴選.*|好片严选.*|劇場TV.*|剧场TV.*)$`).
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
	desc := adultClean(adultMetaValue(body, "description"))
	if desc == "" {
		desc = adultClean(adultMetaValue(body, "og:description"))
	}
	covers := extraAdultDetailCoverCandidates(body, base+"/", source)
	if source != sourcePPNix {
		// og:image is the site's declared poster (蛋蛋魔法 detail
		// had none because only scored <img> candidates were
		// trusted); JSON poster fields cover SPA shells.
		var declared []string
		for _, raw := range []string{
			adultMetaValue(body, "og:image"),
			adultMetaValue(body, "twitter:image"),
			adultMetaValue(body, "image"),
			generalNewJSONStringField(body, generalNewJSONCoverKeys...),
		} {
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
	// MacCMS play routes: optional /tw/ language prefix （好片嚴選）,
	// optional index.php, alphanumeric work id （劇場TV), and the
	// .html suffix may be absent. The id group excludes '-' so the
	// -{line}-{episode} tail stays unambiguous.
	generalNewMacCMSPlayPattern = regexp.MustCompile(`(?i)(?:^|/)(?:tw/)?(?:index\.php/)?vodplay/([A-Za-z0-9]{1,64})-([0-9]{1,3})-([0-9]{1,5})(?:\.html)?(?:[/?#"'<>\s]|$)`)
	generalNewMacCMSPlayV10     = regexp.MustCompile(`(?i)(?:^|/)(?:tw/)?(?:index\.php/)?vod/play/id/([A-Za-z0-9]{1,64})/sid/([0-9]{1,3})/nid/([0-9]{1,5})`)
	// 劇場TV play routes: /p/{numeric id}-{line}-{episode}.html.
	generalNewJuchangPlayPattern = regexp.MustCompile(`(?i)(?:^|/)p/([0-9]{1,12})-([0-9]{1,3})-([0-9]{1,5})\.html(?:[/?#"'<>\s]|$)`)
	generalNewLineNamePattern   = regexp.MustCompile(`([^\s<>|]{1,24}(?:线路|線路))`)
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
	addLink := func(line, episode int, title, rawURL, lineName string) {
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
		if pm := generalNewMacCMSPlayPattern.FindStringSubmatch(href); len(pm) > 3 {
			if pm[1] != id {
				continue
			}
			line, _ := strconv.Atoi(pm[2])
			episode, _ := strconv.Atoi(pm[3])
			addLink(line, episode, label, href, generalNewLineNameBefore(body, m[0]))
			continue
		}
		if pm := generalNewMacCMSPlayV10.FindStringSubmatch(href); len(pm) > 3 {
			if pm[1] != id {
				continue
			}
			line, _ := strconv.Atoi(pm[2])
			episode, _ := strconv.Atoi(pm[3])
			addLink(line, episode, label, href, generalNewLineNameBefore(body, m[0]))
			continue
		}
		if source == sourceJuchangTV {
			if pm := generalNewJuchangPlayPattern.FindStringSubmatch(href); len(pm) > 3 {
				if pm[1] != id {
					continue
				}
				line, _ := strconv.Atoi(pm[2])
				episode, _ := strconv.Atoi(pm[3])
				// Line label rides the playlist tab's data-label.
				addLink(line, episode, label, href, juchangLineLabel(body, line))
				continue
			}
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
	for _, pattern := range []*regexp.Regexp{generalNewMacCMSPlayPattern, generalNewMacCMSPlayV10} {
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
			addLink(line, episode, label, raw, generalNewLineNameBefore(body, m[0]))
		}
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

// juchangLineLabel reads the playlist tab label （高清线路1） for a
// line index from the detail page's data-label attributes, in
// DOM order.
func juchangLineLabel(body string, line int) string {
	labels := regexp.MustCompile(`data-label="([^"]+)"`).
		FindAllStringSubmatch(body, -1)
	seen := map[string]bool{}
	var ordered []string
	for _, match := range labels {
		label := adultClean(html.UnescapeString(match[1]))
		if label != "" && !seen[label] {
			seen[label] = true
			ordered = append(ordered, label)
		}
	}
	if line >= 1 && line <= len(ordered) {
		return ordered[line-1]
	}
	return ""
}

type juchangPlayCatalog struct {
	VodID int64 `json:"vod_id"`
	Lines []struct {
		LineID      int64 `json:"line_id"`
		SourceVodID int64 `json:"source_vod_id"`
		Episodes    []struct {
			URLID     int64 `json:"url_id"`
			EpisodeNo int   `json:"episode_no"`
		} `json:"episodes"`
	} `json:"lines"`
}

// resolveJuchangMedia runs the site's own public playback flow
// (verified live 2026-12-20): the play page embeds
// script[data-play-catalog] with line/episode ids; POST
// /api/v2/vods/{id}/play/ticket {vod_id,line_id,url_id,
// source_vod_id} with the site Origin returns a token, and POST
// /api/v2/play/resolve {token} returns play_url. No verification
// or paywall is bypassed; a refused ticket fails formally.
func (d *Downloader) resolveJuchangMedia(ctx context.Context, page, body string) ([]string, error) {
	match := regexp.MustCompile(`(?i)/p/([0-9]{1,12})-([0-9]{1,3})-([0-9]{1,5})\.html`).
		FindStringSubmatch(page)
	if len(match) < 4 {
		return nil, errors.New("劇場TV播放頁形狀無效")
	}
	vodID, _ := strconv.ParseInt(match[1], 10, 64)
	sid, _ := strconv.Atoi(match[2])
	nid, _ := strconv.Atoi(match[3])
	catalogMatch := regexp.MustCompile(`(?is)<script[^>]*data-play-catalog[^>]*>(.*?)</script>`).
		FindStringSubmatch(body)
	if len(catalogMatch) < 2 {
		return nil, errors.New("劇場TV播放頁沒有線路資料")
	}
	var catalog juchangPlayCatalog
	if err := json.Unmarshal([]byte(catalogMatch[1]), &catalog); err != nil {
		return nil, errors.New("劇場TV線路資料無法解析")
	}
	if catalog.VodID != 0 {
		vodID = catalog.VodID
	}
	type lineChoice struct{ lineID, urlID, sourceVodID int64 }
	var choices []lineChoice
	for index, line := range catalog.Lines {
		for _, episode := range line.Episodes {
			if episode.EpisodeNo == nid && episode.URLID > 0 {
				choice := lineChoice{line.LineID, episode.URLID, line.SourceVodID}
				if index == sid-1 {
					choices = append([]lineChoice{choice}, choices...)
				} else {
					choices = append(choices, choice)
				}
			}
		}
	}
	if len(choices) == 0 {
		return nil, errors.New("劇場TV此集沒有可用線路")
	}
	post := func(address string, payload map[string]any) (map[string]any, error) {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		request, err := http.NewRequestWithContext(requestCtx,
			http.MethodPost, address, bytes.NewReader(encoded))
		if err != nil {
			return nil, err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", juchangTVBaseURL)
		request.Header.Set("Referer", page)
		request.Header.Set("User-Agent", adultUserAgent)
		response, err := d.client.Do(request)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		if err != nil {
			return nil, err
		}
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, errors.New("劇場TV播放服務回應無法解析")
		}
		return decoded, nil
	}
	var streams []string
	var lastErr error
	for _, choice := range choices {
		if len(streams) >= 3 {
			break
		}
		sourceVodID := choice.sourceVodID
		if sourceVodID == 0 {
			sourceVodID = vodID
		}
		ticket, err := post(fmt.Sprintf("%s/api/v2/vods/%d/play/ticket",
			juchangTVBaseURL, vodID), map[string]any{
			"vod_id": vodID, "line_id": choice.lineID,
			"url_id": choice.urlID, "source_vod_id": sourceVodID,
		})
		if err != nil {
			lastErr = err
			continue
		}
		token := ""
		if data, ok := ticket["data"].(map[string]any); ok {
			token, _ = data["token"].(string)
		}
		if token == "" {
			lastErr = errors.New("劇場TV播放票證被拒絕")
			continue
		}
		resolved, err := post(juchangTVBaseURL+"/api/v2/play/resolve",
			map[string]any{"token": token})
		if err != nil {
			lastErr = err
			continue
		}
		playURL := ""
		if data, ok := resolved["data"].(map[string]any); ok {
			playURL, _ = data["play_url"].(string)
		}
		if address := generalResolveMediaURL(page, playURL); address != "" &&
			isProviderHTTPMediaURL(address) && !containsString(streams, address) {
			streams = append(streams, address)
		} else {
			lastErr = errors.New("劇場TV播放服務沒有回傳串流")
		}
	}
	if len(streams) == 0 && lastErr != nil {
		return nil, lastErr
	}
	return streams, nil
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
		if source == sourceHaopian {
			episode, _ := strconv.Atoi(task.Chapter.EpisodeString(task.Index))
			if episode < 1 {
				episode = 1
			}
			if source == sourceHaopian {
				addPage(fmt.Sprintf("%s/tw/vodplay/%s-1-%d.html", base, id, episode))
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
		if source == sourceJuchangTV {
			if streams, err := d.resolveJuchangMedia(ctx, page, body); err == nil {
				for _, address := range streams {
					found = append(found, foundMedia{address, page})
				}
			} else {
				lastErr = err
			}
		}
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

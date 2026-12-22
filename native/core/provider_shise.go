package core

// shise (tw.shise.me) restricted source added 2026-12-22 (Chen
// request). The build network cannot reach the site (domain
// blocked), so no shape below is live-verified; integration is
// fixture-tested only and awaits Chen's device verification,
// like the 2026-12-20 second batch. No verification wall or
// paywall is bypassed; a blocked site fails formally.
//
// Structure evidence (factual shapes only, no code copied):
//   - XIU2/UserScript Autopage rules group shise.me with
//     xchina.co / crxs.me / 8se.me / litu100.xyz under one
//     template: listing items are ".videos>div.item" /
//     ".list>div.item", ad items carry exoclick classes, and
//     paging is an "a.next" link inside ".pager".
//   - Public TVBox-family parsers for the same template
//     (jie20091116/PY py/XChina.py and mirrors, license
//     unstated — structure borrowed, code not copied) show:
//     video listings at /videos/<page>.html and
//     /videos/<segment>.html paging to
//     /videos/<segment>/<page>.html, detail pages at
//     /video/id-<hex>.html, keyword search at
//     /videos/keyword-<word>.html, cards as anchors to the
//     detail page wrapping a ".img" element whose style
//     carries the poster, and playback sources as src:'...'
//     entries inside a VideoPlayer script on the detail page
//     (quality in the /<height>.m3u8 filename).
//
// Categories are read from the site's own navigation at
// runtime (names and order exactly as the site shows them),
// never guessed: the /videos root is the 全部 catalog and
// every other /videos/<segment> nav entry becomes a chip.
// Photo/novel/comic sections are not video listings and are
// never offered. Subcategory links harvested from listing
// pages (tag-/series-/category-/type- segments that are not
// main categories) live in 排序與篩選， never as chips.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const sourceShise = "shise"

var shiseBaseURL = "https://tw.shise.me"

var (
	// Detail identity is the hex token in /video/id-<hex>.html.
	shiseIDPattern = regexp.MustCompile(`^[0-9a-f]{8,64}$`)
	// A category/subcategory segment under /videos/: series-<hex>,
	// tag-<slug> and friends. Keyword search and detail ids are
	// never categories; pure numbers are pagination.
	shiseSegmentPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,80}$`)
	shiseCardPattern    = regexp.MustCompile(
		`(?is)<a\b[^>]*href=["'](?:https?:)?//(?:[a-z0-9-]+\.)?shise\.me/video/id-([0-9a-f]{8,64})\.html(?:[?#][^"']*)?["'][^>]*>` +
			`|<a\b[^>]*href=["']/video/id-([0-9a-f]{8,64})\.html(?:[?#][^"']*)?["'][^>]*>`)
	shiseNavRegionPattern = regexp.MustCompile(`(?is)<(?:nav|header)\b[^>]*>.*?</(?:nav|header)\s*>`)
	shiseListingPathPat   = regexp.MustCompile(`^/videos(?:/([a-z0-9][a-z0-9_-]*))?(?:\.html)?/?$`)
	shiseNextLinkPattern  = regexp.MustCompile(`(?is)<a\b[^>]*class=["'][^"']*\bnext\b[^"']*["'][^>]*>`)
	shiseDurationPattern  = regexp.MustCompile(`\b\d{1,3}:\d{2}(?::\d{2})?\b`)
	shiseScriptPattern    = regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script\s*>`)
	shiseSrcPattern       = regexp.MustCompile(`(?is)\bsrc\s*:\s*['"]([^'"]+)['"]`)
	shiseVideoTagPattern  = regexp.MustCompile(`(?is)<(?:video|source)\b[^>]*>`)
	shiseQualityPattern   = regexp.MustCompile(`(?i)(?:/|[-_])(\d{3,4})(?:p)?\.m3u8(?:[?#]|$)`)
)

// validShiseSegment reports whether a /videos/<segment> value may
// become a category or subcategory listing.
func validShiseSegment(segment string) bool {
	if !shiseSegmentPattern.MatchString(segment) {
		return false
	}
	if strings.HasPrefix(segment, "keyword-") ||
		strings.HasPrefix(segment, "id-") {
		return false
	}
	if _, err := strconv.Atoi(segment); err == nil {
		return false // pagination, not a category
	}
	return true
}

func validShiseCategory(category string) bool {
	return category == "" || validShiseSegment(category)
}

// shiseCatalogURL builds a listing/search address in the site's
// own paging shape (see header evidence).
func shiseCatalogURL(segment string, page int, query string) string {
	if query != "" {
		address := shiseBaseURL + "/videos/keyword-" + url.PathEscape(query)
		if page > 1 {
			return address + "/" + strconv.Itoa(page) + ".html"
		}
		return address + ".html"
	}
	if segment == "" {
		return shiseBaseURL + "/videos/" + strconv.Itoa(page) + ".html"
	}
	if page > 1 {
		return shiseBaseURL + "/videos/" + segment + "/" +
			strconv.Itoa(page) + ".html"
	}
	return shiseBaseURL + "/videos/" + segment + ".html"
}

// Nav labels that are site chrome, never categories.
var shiseNavJunkNames = map[string]bool{
	"首頁": true, "首页": true, "更多": true, "下一頁": true,
	"上一頁": true, "下一页": true, "上一页": true, "登入": true,
	"登录": true, "註冊": true, "注册": true, "搜尋": true,
	"搜索": true, "我的": true, "收藏": true, "歷史": true,
	"历史": true, "下載": true, "下载": true, "廣告": true,
	"广告": true, "全部": true, "全部影片": true, "全部视频": true,
}

// parseShiseNavCategories extracts the video categories from
// site navigation HTML in document order: anchors to
// /videos/<segment> listings on the site's own host. The
// /videos root is reported separately (it is the 全部 catalog,
// never a duplicate chip). Nav/header regions are preferred
// when they yield categories, so listing-page section headings
// and footer links cannot invent chips.
func parseShiseNavCategories(body string) (categories []nativeCategory, foundRoot bool) {
	regions := shiseNavRegionPattern.FindAllString(body, -1)
	if len(regions) > 0 {
		for _, region := range regions {
			cats, root := parseShiseNavAnchors(region)
			categories = append(categories, cats...)
			foundRoot = foundRoot || root
		}
		// Deduplicate across regions, first occurrence wins.
		seen := map[string]bool{}
		kept := categories[:0]
		for _, cat := range categories {
			if seen[cat.ID] {
				continue
			}
			seen[cat.ID] = true
			kept = append(kept, cat)
		}
		categories = kept
		if len(categories) > 0 || foundRoot {
			return categories, foundRoot
		}
	}
	return parseShiseNavAnchors(body)
}

func parseShiseNavAnchors(body string) ([]nativeCategory, bool) {
	var categories []nativeCategory
	seen := map[string]bool{}
	foundRoot := false
	for _, m := range av123AnchorPattern.FindAllStringSubmatch(body, -1) {
		href := strings.TrimSpace(adultAttribute("<a "+m[1]+">", "href"))
		parsed, err := url.Parse(href)
		if err != nil || parsed.User != nil {
			continue
		}
		if parsed.Host != "" {
			host := strings.ToLower(parsed.Hostname())
			if host != "shise.me" && !strings.HasSuffix(host, ".shise.me") {
				continue
			}
		}
		pathMatch := shiseListingPathPat.FindStringSubmatch(parsed.Path)
		if pathMatch == nil {
			continue
		}
		name := adultClean(av123TagStripPattern.ReplaceAllString(m[2], " "))
		if name == "" || len([]rune(name)) > 16 || shiseNavJunkNames[name] {
			continue
		}
		if _, err := strconv.Atoi(name); err == nil {
			continue
		}
		segment := pathMatch[1]
		if segment == "" {
			foundRoot = true
			continue
		}
		if !validShiseSegment(segment) || seen[segment] {
			continue
		}
		seen[segment] = true
		categories = append(categories, nativeCategory{ID: segment, Name: name})
		if len(categories) >= 24 {
			break
		}
	}
	return categories, foundRoot
}

// Subcategory options harvested from listing pages: segment ->
// site label. The panel reads this cache; a selection is also
// accepted by shape alone so a stored pick survives a restart
// before the next harvest.
var (
	shiseSubMu    sync.Mutex
	shiseSubCache []catalogFilterOption
	shiseMainSegs = map[string]bool{}
)

var shiseSubPrefixes = []string{"tag-", "series-", "category-", "type-", "genre-"}

// harvestShiseSubcategories records subcategory links from a
// listing/home page: /videos/<segment> anchors with a known
// subcategory prefix that are not main categories. Main
// category segments learned from the nav are excluded so a
// chip can never reappear as a filter option.
func harvestShiseSubcategories(body string) {
	shiseSubMu.Lock()
	main := shiseMainSegs
	shiseSubMu.Unlock()
	seen := map[string]bool{}
	var options []catalogFilterOption
	for _, m := range av123AnchorPattern.FindAllStringSubmatch(body, -1) {
		href := strings.TrimSpace(adultAttribute("<a "+m[1]+">", "href"))
		parsed, err := url.Parse(href)
		if err != nil || parsed.User != nil {
			continue
		}
		if parsed.Host != "" {
			host := strings.ToLower(parsed.Hostname())
			if host != "shise.me" && !strings.HasSuffix(host, ".shise.me") {
				continue
			}
		}
		pathMatch := shiseListingPathPat.FindStringSubmatch(parsed.Path)
		if pathMatch == nil {
			continue
		}
		segment := pathMatch[1]
		if !validShiseSegment(segment) || main[segment] || seen[segment] {
			continue
		}
		prefixed := false
		for _, prefix := range shiseSubPrefixes {
			if strings.HasPrefix(segment, prefix) {
				prefixed = true
				break
			}
		}
		if !prefixed {
			continue
		}
		name := adultClean(av123TagStripPattern.ReplaceAllString(m[2], " "))
		if name == "" || len([]rune(name)) > 24 || shiseNavJunkNames[name] {
			continue
		}
		seen[segment] = true
		options = append(options, catalogFilterOption{ID: segment, Name: name})
		if len(options) >= 60 {
			break
		}
	}
	if len(options) == 0 {
		return
	}
	shiseSubMu.Lock()
	shiseSubCache = options
	shiseSubMu.Unlock()
}

// shiseFilterGroups offers the harvested subcategories in
// 排序與篩選 (never chips). No site sort parameter is
// evidenced for this template, so no sort group is invented;
// the generic local sort still applies.
func shiseFilterGroups() []catalogFilterGroup {
	shiseSubMu.Lock()
	options := append([]catalogFilterOption{}, shiseSubCache...)
	shiseSubMu.Unlock()
	if len(options) == 0 {
		return nil
	}
	group := catalogFilterGroup{ID: "sub", Name: "子分類",
		Options: []catalogFilterOption{{ID: "", Name: "全部"}}}
	group.Options = append(group.Options, options...)
	return []catalogFilterGroup{group}
}

func shiseSubcategorySelection(filters map[string]string) string {
	segment := strings.TrimSpace(filters["sub"])
	if validShiseSegment(segment) {
		return segment
	}
	return ""
}

// fetchShiseCategories reads the homepage navigation. A page
// with no video nav at all (verification wall, template
// change) is a formal error, never an invented menu.
func (d *Downloader) fetchShiseCategories(ctx context.Context) ([]nativeCategory, error) {
	body, _, err := d.fetchNewSourceText(ctx, sourceShise,
		shiseBaseURL+"/", shiseBaseURL+"/")
	if err != nil {
		return nil, fmt.Errorf("shise 分類讀取失敗：%w", err)
	}
	categories, foundRoot := parseShiseNavCategories(body)
	if len(categories) == 0 && !foundRoot {
		return nil, newSourceEmptyCatalogError(sourceShise, body)
	}
	shiseSubMu.Lock()
	shiseMainSegs = map[string]bool{}
	for _, cat := range categories {
		shiseMainSegs[cat.ID] = true
	}
	shiseSubMu.Unlock()
	harvestShiseSubcategories(body)
	return categories, nil
}

// shiseCatalogBody cuts recommendation/aside rails before card
// parsing (same heading-structure rule as XMOREX), abandoned
// when the cut would swallow the grid itself.
func shiseCatalogBody(body string) string {
	stripped := xmorexStripAsideSections(xmorexStripRecommendationSections(body))
	if stripped == body {
		return body
	}
	before := len(shiseCardPattern.FindAllStringIndex(body, -1))
	after := len(shiseCardPattern.FindAllStringIndex(stripped, -1))
	if after == 0 || (before >= 12 && after*2 < before) {
		return body
	}
	return stripped
}

type shiseCard struct {
	id, title, remark string
	covers            []string
}

// parseShiseCards reads listing cards with strict per-card
// provenance （寧缺勿錯圖）: title and poster come only from
// inside the work's own anchor element (the template wraps
// the .img poster element in the detail anchor), so a
// neighbour's artwork can never be attributed to this card.
// A card whose anchor carries no poster stays empty for
// detail-page repair. External/ad anchors never match the
// detail-link pattern.
func parseShiseCards(body string) []shiseCard {
	body = shiseCatalogBody(body)
	matches := shiseCardPattern.FindAllStringSubmatchIndex(body, -1)
	var cards []shiseCard
	for index, m := range matches {
		rawID := ""
		if m[2] >= 0 {
			rawID = body[m[2]:m[3]]
		} else if len(m) > 5 && m[4] >= 0 {
			rawID = body[m[4]:m[5]]
		}
		id := strings.ToLower(rawID)
		if !shiseIDPattern.MatchString(id) {
			continue
		}
		chunk := newSourceCardChunk(body, matches, index)
		inner := chunk
		if end := strings.Index(strings.ToLower(chunk), "</a>"); end >= 0 {
			inner = chunk[:end+len("</a>")]
		}
		anchorTag := newSourceAnchorTag(body, m[0])
		covers := newSourceCardCovers(anchorTag, inner, shiseBaseURL+"/")
		title := adultClean(adultAttribute(anchorTag, "title"))
		if title == "" {
			// Anchor text minus tag/duration noise: the template
			// puts duration badges inside the card, not the title.
			text := adultClean(av123TagStripPattern.ReplaceAllString(inner, " "))
			text = adultClean(shiseDurationPattern.ReplaceAllString(text, " "))
			if len([]rune(text)) >= 2 {
				title = text
			}
		}
		remark := ""
		if dm := shiseDurationPattern.FindString(chunk); dm != "" {
			remark = dm
		}
		cards = append(cards, shiseCard{
			id: id, title: title, remark: remark, covers: covers,
		})
	}
	return cards
}

// shiseHasMore: the site's own a.next pager link (evidenced
// for shise.me in the Autopage rule) is authoritative; without
// pager markup a full page means more.
func shiseHasMore(body string, itemCount int) bool {
	if shiseNextLinkPattern.MatchString(body) {
		return true
	}
	if strings.Contains(body, `class="pager"`) ||
		strings.Contains(body, "class='pager'") {
		return false
	}
	return itemCount >= 12
}

// shiseStream is one playback source from the detail page.
type shiseStream struct {
	url     string
	quality int
}

// shiseStreamRejected reports ad/preview/sample streams, which
// must never be handed to the player as the work itself.
func shiseStreamRejected(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil {
		return true
	}
	path := strings.ToLower(parsed.Path)
	for _, marker := range []string{
		"preview", "trailer", "sample", "/ads/", "/ad/", "advert",
	} {
		if strings.Contains(path, marker) {
			return true
		}
	}
	return false
}

// parseShiseStreams extracts the work's playback sources from
// its detail page: src:'...' entries in VideoPlayer scripts
// first (the template's player config), then any script src:
// stream and <video>/<source> tags bound to this page.
// Ad/preview streams are rejected; qualities sort highest
// first so playback starts at the site's best rendition.
func parseShiseStreams(body, pageURL string) []shiseStream {
	seen := map[string]bool{}
	var streams []shiseStream
	add := func(raw string) {
		raw = strings.TrimSpace(strings.ReplaceAll(raw, `\/`, "/"))
		if raw == "" {
			return
		}
		lower := strings.ToLower(raw)
		path := lower
		if cut := strings.IndexAny(path, "?#"); cut >= 0 {
			path = path[:cut]
		}
		if !strings.HasSuffix(path, ".m3u8") && !strings.HasSuffix(path, ".mp4") {
			return
		}
		address := adultResolvePlaybackURL(pageURL, raw)
		if address == "" || seen[address] || shiseStreamRejected(address) {
			return
		}
		seen[address] = true
		quality := 0
		if m := shiseQualityPattern.FindStringSubmatch(address); len(m) > 1 {
			quality, _ = strconv.Atoi(m[1])
		}
		streams = append(streams, shiseStream{url: address, quality: quality})
	}
	for _, script := range shiseScriptPattern.FindAllStringSubmatch(body, -1) {
		if !strings.Contains(script[1], "VideoPlayer") {
			continue
		}
		for _, m := range shiseSrcPattern.FindAllStringSubmatch(script[1], -1) {
			add(m[1])
		}
	}
	if len(streams) == 0 {
		for _, script := range shiseScriptPattern.FindAllStringSubmatch(body, -1) {
			for _, m := range shiseSrcPattern.FindAllStringSubmatch(script[1], -1) {
				add(m[1])
			}
		}
		for _, tag := range shiseVideoTagPattern.FindAllString(body, -1) {
			add(adultAttribute(tag, "src"))
		}
	}
	sort.SliceStable(streams, func(i, j int) bool {
		return streams[i].quality > streams[j].quality
	})
	return streams
}

// resolveShiseMedia resolves playback from the detail page's
// own player sources and prepares the highest quality in the
// DTV player (playlist probe = existence check), with lower
// renditions as fallback routes. No source on the page is a
// formal failure — never an ad/preview substitute.
func (d *Downloader) resolveShiseMedia(ctx context.Context, id string) (providerMedia, error) {
	address := newSourceDetailURL(sourceShise, id)
	body, final, err := d.fetchNewSourceText(ctx, sourceShise, address, address)
	if err != nil {
		return providerMedia{}, fmt.Errorf("shise 播放頁讀取失敗：%w", err)
	}
	streams := parseShiseStreams(body, final)
	if len(streams) == 0 {
		return providerMedia{}, errors.New("shise 詳情頁沒有播放來源")
	}
	cred := &providerMediaCredentials{referer: final, userAgent: adultUserAgent}
	var lastErr error
	for index, stream := range streams {
		prepared, err := d.prepareWebProviderMedia(ctx, providerMedia{
			URL: stream.url, Referer: final, credentials: cred,
			Quality: stream.quality,
		}, sourceShise, "shise")
		if err != nil {
			lastErr = err
			continue
		}
		for _, fallback := range streams[index+1:] {
			prepared.Variants = append(prepared.Variants, providerMedia{
				URL: fallback.url, Referer: final, credentials: cred,
				Quality: fallback.quality,
			})
		}
		return prepared, nil
	}
	return providerMedia{}, fmt.Errorf("shise 播放解析失敗：%w", lastErr)
}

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
// runtime, never guessed: the /videos root is the 全部
// catalog and exactly six main categories chip, in Chen's
// iOS order (2026-12-23): 中文AV/日本AV/模特私拍/業餘拍攝/
// 情色電影/其他影片. AI視頻 is not offered at all — neither
// its chip nor the subcategories under it. Every other
// /videos/<segment> entry under a main category is that
// category's subcategory, in site order, and lives in
// 排序與篩選， never as a chip. Photo/novel/comic sections
// are not video listings and are never offered.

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
	"分類": true, "分类": true, "影片分類": true, "视频分类": true,
}

// The six main categories Chen specified on iOS (2026-12-23),
// in chip order. Segments are read from the site's own links
// at runtime; only the names/order are fixed here.
var shiseMainCategories = []string{
	"中文AV", "日本AV", "模特私拍", "業餘拍攝", "情色電影", "其他影片",
}

// Site label spellings for the six mains (simplified forms the
// site may serve), mapped to the main index. Display always
// uses Chen's names above.
var shiseMainAliases = map[string]int{
	"中文AV": 0, "中國AV": 0, "中国AV": 0,
	"日本AV": 1,
	"模特私拍": 2, "模特兒私拍": 2,
	"業餘拍攝": 3, "业余拍摄": 3,
	"情色電影": 4, "情色电影": 4,
	"其他影片": 5, "其他視頻": 5, "其他视频": 5,
}

// AI sections are not offered (Chen: AI視頻不加入）: the section
// header and every subcategory under it stay out of the chips
// and the panel alike.
var shiseExcludedSections = map[string]bool{
	"AI視頻": true, "AI视频": true, "AI影片": true,
	"AI短劇": true, "AI短剧": true,
}

var shiseNavCountPattern = regexp.MustCompile(`\s*[（(]\s*\d+\s*[)）]\s*$`)

// cleanShiseNavName strips markup noise and a trailing
// "(1234)" work count from a navigation label.
func cleanShiseNavName(raw string) string {
	name := adultClean(av123TagStripPattern.ReplaceAllString(raw, " "))
	return strings.TrimSpace(shiseNavCountPattern.ReplaceAllString(name, ""))
}

func compactShiseNavName(name string) string {
	return strings.ReplaceAll(name, " ", "")
}

type shiseNavAnchor struct {
	segment string
	name    string
}

// shiseMenu is one parsed site menu: the six mains (segment
// per main index, "" when the site did not list it), each
// main's subcategories in site order, unassigned options, and
// the excluded AI section's segments.
type shiseMenu struct {
	mainSegments [6]string
	subs         [6][]catalogFilterOption
	generic      []catalogFilterOption
	excluded     map[string]bool
	foundRoot    bool
}

func (menu shiseMenu) mains() []nativeCategory {
	var categories []nativeCategory
	for index, segment := range menu.mainSegments {
		if segment != "" {
			categories = append(categories, nativeCategory{
				ID: segment, Name: shiseMainCategories[index],
			})
		}
	}
	return categories
}

func (menu shiseMenu) mainIndex(segment string) int {
	for index, main := range menu.mainSegments {
		if main != "" && main == segment {
			return index
		}
	}
	return -1
}

// parseShiseMenu extracts the menu from site navigation HTML.
// Nav/header regions are preferred when they contain a main
// category, so listing-page section headings and footer links
// cannot invent categories; a sidebar menu outside nav/header
// (with only a root link in the header) falls back to the
// whole document. Anchors are read in document order: a main
// category header owns the subcategory entries that follow it
// until the next main (or excluded AI) header.
func parseShiseMenu(body string) shiseMenu {
	if regions := shiseNavRegionPattern.FindAllString(body, -1); len(regions) > 0 {
		var anchors []shiseNavAnchor
		foundRoot := false
		for _, region := range regions {
			regionAnchors, root := parseShiseNavAnchors(region)
			anchors = append(anchors, regionAnchors...)
			foundRoot = foundRoot || root
		}
		menu := buildShiseMenu(anchors, foundRoot)
		if len(menu.mains()) > 0 {
			return menu
		}
	}
	anchors, foundRoot := parseShiseNavAnchors(body)
	return buildShiseMenu(anchors, foundRoot)
}

// parseShiseNavCategories keeps the chip view of the menu:
// the six mains in Chen's order, plus whether the /videos
// root （全部 catalog) was present.
func parseShiseNavCategories(body string) ([]nativeCategory, bool) {
	menu := parseShiseMenu(body)
	return menu.mains(), menu.foundRoot
}

func parseShiseNavAnchors(body string) ([]shiseNavAnchor, bool) {
	var anchors []shiseNavAnchor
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
		segment := pathMatch[1]
		if segment == "" {
			// The /videos root is the 全部 catalog, whatever
			// label （全部影片/成人影片/…) the site gives it.
			foundRoot = true
			continue
		}
		if !validShiseSegment(segment) {
			continue
		}
		name := cleanShiseNavName(m[2])
		if name == "" || len([]rune(name)) > 24 {
			continue
		}
		if _, err := strconv.Atoi(name); err == nil {
			continue
		}
		anchors = append(anchors, shiseNavAnchor{segment: segment, name: name})
		if len(anchors) >= 400 {
			break
		}
	}
	return anchors, foundRoot
}

func buildShiseMenu(anchors []shiseNavAnchor, foundRoot bool) shiseMenu {
	menu := shiseMenu{excluded: map[string]bool{}, foundRoot: foundRoot}
	seen := map[string]bool{}
	// current: -2 before any section header, -1 inside the
	// excluded AI section, otherwise the owning main index.
	current := -2
	for _, anchor := range anchors {
		compact := compactShiseNavName(anchor.name)
		if index, isMain := shiseMainAliases[compact]; isMain {
			current = index
			if menu.mainSegments[index] == "" && !seen[anchor.segment] {
				menu.mainSegments[index] = anchor.segment
				seen[anchor.segment] = true
			}
			continue
		}
		if shiseExcludedSections[compact] {
			current = -1
			menu.excluded[anchor.segment] = true
			seen[anchor.segment] = true
			continue
		}
		if shiseNavJunkNames[compact] || seen[anchor.segment] {
			continue
		}
		seen[anchor.segment] = true
		option := catalogFilterOption{ID: anchor.segment, Name: anchor.name}
		switch {
		case current >= 0:
			if len(menu.subs[current]) < 60 {
				menu.subs[current] = append(menu.subs[current], option)
			}
		case current == -1:
			menu.excluded[anchor.segment] = true
		default:
			// Before any section header only prefixed
			// subcategory shapes are kept; anything else is
			// site chrome or a content rail, not a menu entry.
			for _, prefix := range shiseSubPrefixes {
				if strings.HasPrefix(anchor.segment, prefix) &&
					len(menu.generic) < 60 {
					menu.generic = append(menu.generic, option)
					break
				}
			}
		}
	}
	return menu
}

// The harvested menu, shared by the category chips and the
// 排序與篩選 panel. A stored subcategory pick is also accepted
// by shape alone so it survives a restart before the next
// harvest, unless the harvest knows it is a main or an
// excluded AI segment.
var (
	shiseSubMu       sync.Mutex
	shiseMenuCache   shiseMenu
	shiseMenuCached  bool
	shiseSubPrefixes = []string{"tag-", "series-", "category-", "type-", "genre-"}
)

// mergeShiseMenu folds a fresh parse into the cache: main
// segments and excluded segments always refresh; a main's
// subcategory list is replaced only by a parse at least as
// complete, so a truncated mobile menu cannot shrink the
// panel a fuller page already harvested.
func mergeShiseMenu(parsed shiseMenu) {
	shiseSubMu.Lock()
	defer shiseSubMu.Unlock()
	if !shiseMenuCached {
		shiseMenuCache = shiseMenu{excluded: map[string]bool{}}
		shiseMenuCached = true
	}
	for index, segment := range parsed.mainSegments {
		if segment != "" {
			shiseMenuCache.mainSegments[index] = segment
		}
	}
	for index := range parsed.subs {
		if len(parsed.subs[index]) >= len(shiseMenuCache.subs[index]) &&
			len(parsed.subs[index]) > 0 {
			shiseMenuCache.subs[index] = parsed.subs[index]
		}
	}
	if len(parsed.generic) >= len(shiseMenuCache.generic) &&
		len(parsed.generic) > 0 {
		shiseMenuCache.generic = parsed.generic
	}
	for segment := range parsed.excluded {
		shiseMenuCache.excluded[segment] = true
	}
	shiseMenuCache.foundRoot = shiseMenuCache.foundRoot || parsed.foundRoot
}

func cachedShiseMenu() shiseMenu {
	shiseSubMu.Lock()
	defer shiseSubMu.Unlock()
	return shiseMenuCache
}

// harvestShiseSubcategories records the menu from a home or
// listing page (the navigation is on every page, so this also
// restores the panel after a restart with cached chips). When
// the navigation carries no subcategories for the category
// being browsed, prefixed subcategory links elsewhere on the
// page (tag-/series-/category-/type- segments that are not
// mains, excluded, or another main's known subcategory) fill
// that main's group in document order — the pre-2026-12-23
// harvest, kept as fallback only so content tag links never
// append out of order behind a complete navigation list.
func harvestShiseSubcategories(body, currentSegment string) {
	parsed := parseShiseMenu(body)
	mergeShiseMenu(parsed)
	menu := cachedShiseMenu()
	currentMain := menu.mainIndex(currentSegment)
	// Fallback target: the browsed main when its group is still
	// empty, or the generic group when no main was parsed at
	// all (the old whole-page harvest).
	targetMain := -1
	switch {
	case currentMain >= 0 && len(menu.subs[currentMain]) == 0:
		targetMain = currentMain
	case currentSegment == "" && len(menu.mains()) == 0 &&
		len(menu.generic) == 0:
		targetMain = -2
	default:
		return
	}
	known := map[string]bool{}
	for _, segment := range menu.mainSegments {
		known[segment] = true
	}
	for segment := range menu.excluded {
		known[segment] = true
	}
	for index := range menu.subs {
		for _, option := range menu.subs[index] {
			known[option.ID] = true
		}
	}
	for _, option := range menu.generic {
		known[option.ID] = true
	}
	var options []catalogFilterOption
	for _, anchor := range mustShiseAnchors(body) {
		if known[anchor.segment] || shiseNavJunkNames[compactShiseNavName(anchor.name)] {
			continue
		}
		prefixed := false
		for _, prefix := range shiseSubPrefixes {
			if strings.HasPrefix(anchor.segment, prefix) {
				prefixed = true
				break
			}
		}
		if !prefixed {
			continue
		}
		known[anchor.segment] = true
		options = append(options, catalogFilterOption{
			ID: anchor.segment, Name: anchor.name,
		})
		if len(options) >= 60 {
			break
		}
	}
	if len(options) == 0 {
		return
	}
	shiseSubMu.Lock()
	defer shiseSubMu.Unlock()
	if targetMain >= 0 {
		if len(shiseMenuCache.subs[targetMain]) == 0 {
			shiseMenuCache.subs[targetMain] = options
		}
	} else if len(shiseMenuCache.generic) == 0 {
		shiseMenuCache.generic = options
	}
}

func mustShiseAnchors(body string) []shiseNavAnchor {
	anchors, _ := parseShiseNavAnchors(body)
	return anchors
}

// shiseFilterGroups offers the subcategories in 排序與篩選
// (never chips), grouped under their main category in Chen's
// order with options in site order: a main chip offers only
// its own group, 全部 offers every group (sex8zy pattern), and
// a stored subcategory category offers its parent group. No
// site sort parameter is evidenced for this template, so no
// sort group is invented; the generic local sort still applies.
func shiseFilterGroups(category string) []catalogFilterGroup {
	menu := cachedShiseMenu()
	groupFor := func(index int) (catalogFilterGroup, bool) {
		if len(menu.subs[index]) == 0 {
			return catalogFilterGroup{}, false
		}
		group := catalogFilterGroup{
			ID:   "sub-" + strconv.Itoa(index),
			Name: shiseMainCategories[index] + "子分類",
			Options: []catalogFilterOption{
				{ID: "", Name: "全部"},
			},
		}
		group.Options = append(group.Options, menu.subs[index]...)
		return group, true
	}
	if index := menu.mainIndex(category); index >= 0 {
		if group, ok := groupFor(index); ok {
			return []catalogFilterGroup{group}
		}
		return nil
	}
	if category != "" {
		for index := range menu.subs {
			for _, option := range menu.subs[index] {
				if option.ID == category {
					if group, ok := groupFor(index); ok {
						return []catalogFilterGroup{group}
					}
					return nil
				}
			}
		}
	}
	var groups []catalogFilterGroup
	for index := range shiseMainCategories {
		if group, ok := groupFor(index); ok {
			groups = append(groups, group)
		}
	}
	if len(menu.generic) > 0 {
		group := catalogFilterGroup{ID: "sub", Name: "子分類",
			Options: []catalogFilterOption{{ID: "", Name: "全部"}}}
		group.Options = append(group.Options, menu.generic...)
		groups = append(groups, group)
	}
	return groups
}

// shiseKnownNonSubcategory reports segments the harvest knows
// must never load as a subcategory pick: a main category (its
// chip already loads it) or an excluded AI segment.
func shiseKnownNonSubcategory(segment string) bool {
	menu := cachedShiseMenu()
	return menu.mainIndex(segment) >= 0 || menu.excluded[segment]
}

func shiseSubcategorySelection(filters map[string]string) string {
	for index := range shiseMainCategories {
		segment := strings.TrimSpace(filters["sub-"+strconv.Itoa(index)])
		if validShiseSegment(segment) && !shiseKnownNonSubcategory(segment) {
			return segment
		}
	}
	segment := strings.TrimSpace(filters["sub"])
	if validShiseSegment(segment) && !shiseKnownNonSubcategory(segment) {
		return segment
	}
	return ""
}

// sanitizeShiseCategories reduces a persisted category menu
// (written by a build that chipped every nav entry, AI視頻
// included) to 全部 plus the six mains in Chen's order with
// canonical names, keeping the site segments the old menu
// recorded. Subcategories and AI entries drop out; they live
// in 排序與篩選 or nowhere.
func sanitizeShiseCategories(cached []nativeCategory) []nativeCategory {
	result := []nativeCategory{{Name: "全部"}}
	for index, name := range shiseMainCategories {
		for _, category := range cached {
			if category.ID == "" || !validShiseSegment(category.ID) {
				continue
			}
			if alias, ok := shiseMainAliases[compactShiseNavName(
				cleanShiseNavName(category.Name))]; ok && alias == index {
				result = append(result, nativeCategory{
					ID: category.ID, Name: name,
				})
				break
			}
		}
	}
	return result
}

// rememberShiseMainSegments registers main segments learned
// from a sanitized cached menu so the panel can map a chip to
// its group before the next navigation harvest.
func rememberShiseMainSegments(categories []nativeCategory) {
	parsed := shiseMenu{excluded: map[string]bool{}}
	for _, category := range categories {
		if index, ok := shiseMainAliases[compactShiseNavName(
			category.Name)]; ok && validShiseSegment(category.ID) {
			parsed.mainSegments[index] = category.ID
		}
	}
	mergeShiseMenu(parsed)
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
	// Chips are the six mains in Chen's order; the same parse
	// fills the panel's subcategory groups (AI section dropped).
	harvestShiseSubcategories(body, "")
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

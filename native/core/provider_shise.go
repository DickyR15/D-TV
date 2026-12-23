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
// The /videos root is the 全部 catalog and exactly six main
// categories chip, in Chen's iOS order (2026-12-23):
// 中文AV/日本AV/模特私拍/業餘拍攝/情色電影/其他影片. Five
// mains carry the real listing paths Chen supplied from the
// site itself (2026-12-23, shiseMainSegments) and are never
// provisional; 日本AV keeps its harvested segment (the one
// main Chen's device already read), chipping as a
// provisional seed id only until that harvest lands
// (display guaranteed, path never invented: loading it
// re-harvests and fails formally naming the category).
// Subcategory paths are still read from the site's own
// navigation at runtime, never guessed. Chen's device
// showed only 全部+日本AV: a partial navigation harvest
// (header menu carrying one main, the rest in a sidebar
// the nav-region parse never reached) was persisted and
// then served from cache forever. The harvest now merges
// nav/header regions with the whole document and re-reads
// the root and a known main listing while 日本AV or
// subcategory paths are missing.
// AI視頻 is not offered at all — neither
// its chip nor the subcategories under it. Subcategories
// live in 排序與篩選， never as chips: the panel offers
// exactly Chen's complete subcategory list (2026-12-23) in
// his order for the first five mains — 其他影片 has none —
// as a provisional seed, because the build network still
// cannot read the site navigation to verify each path. A
// seed pick carries no invented segment; the harvested
// navigation's same-name entry supplies the real
// /videos/<segment> path at load time, and a pick whose
// path cannot be harvested fails formally instead of
// silently loading the parent catalog. Photo/novel/comic
// sections are not video listings and are never offered.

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
	shiseSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,80}$`)
	shiseCardPattern    = regexp.MustCompile(
		`(?is)<a\b[^>]*href=["'](?:https?:)?//(?:[a-z0-9-]+\.)?shise\.me/video/id-([0-9a-f]{8,64})\.html(?:[?#][^"']*)?["'][^>]*>` +
			`|<a\b[^>]*href=["']/video/id-([0-9a-f]{8,64})\.html(?:[?#][^"']*)?["'][^>]*>`)
	shiseNavRegionPattern = regexp.MustCompile(`(?is)<(?:nav|header)\b[^>]*>.*?</(?:nav|header)\s*>`)
	shiseListingPathPat   = regexp.MustCompile(`^/videos(?:/([A-Za-z0-9][A-Za-z0-9_-]*))?(?:\.html)?/?$`)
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
	return category == "" || validShiseSegment(category) ||
		shiseSeedMainIndex(category) >= 0
}

// Provisional main-category id for 日本AV before its site
// segment is harvested (the other five mains have Chen's
// real paths, shiseMainSegments): the chip displays
// (Chen's six always show), but no listing path is
// invented — loading it re-reads the navigation and fails
// formally naming the category when the segment still
// cannot be read, exactly like a seed subcategory pick.
// The colon shape can never collide with a real
// /videos/<segment>.
const shiseSeedMainPrefix = "seed-main:"

func shiseSeedMainID(index int) string {
	return shiseSeedMainPrefix + strconv.Itoa(index)
}

func shiseSeedMainIndex(category string) int {
	if !strings.HasPrefix(category, shiseSeedMainPrefix) {
		return -1
	}
	index, err := strconv.Atoi(strings.TrimPrefix(category, shiseSeedMainPrefix))
	if err != nil || index < 0 || index >= len(shiseMainCategories) {
		return -1
	}
	return index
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

// Real main-category listing segments Chen supplied from
// the site itself (2026-12-23):
//
//	中文AV   /videos/cat-cn.html
//	模特私拍 /videos/series-6030196781d85.html
//	業餘拍攝 /videos/series-617d3e7acdcc8.html
//	情色電影 /videos/series-61c4d9b653b6d.html
//	其他影片 /videos/series-60192e83c9e05.html
//
// These five are authoritative — a harvested or cached
// segment never repoints them — so their chips are never
// provisional and tapping one reads exactly that path.
// 日本AV (index 1) already had a working harvested path on
// Chen's device and keeps it; no segment is guessed here.
var shiseMainSegments = [6]string{
	"cat-cn",
	"",
	"series-6030196781d85",
	"series-617d3e7acdcc8",
	"series-61c4d9b653b6d",
	"series-60192e83c9e05",
}

// shiseMainSegment is the listing segment for one main:
// Chen's real path where he supplied one, else the
// harvested segment (日本AV), else "" (provisional).
func (menu shiseMenu) mainSegment(index int) string {
	if fixed := shiseMainSegments[index]; fixed != "" {
		return fixed
	}
	return menu.mainSegments[index]
}

// Chen's complete subcategory list (2026-12-23), in his order
// per main category; 其他影片 (index 5) deliberately has no
// subcategories and AI視頻 is not included at all. This is a
// provisional seed: names/order are Chen's, but no listing
// path is guessed here — the site navigation harvest supplies
// each same-name entry's real segment (see
// resolveShiseSeedSegment), so a seed option id is just
// "seed:<name>" until that harvest lands.
var shiseSeedSubcategories = [6][]string{
	{ // 中文AV (33)
		"麻豆傳媒", "獨立創作者", "糖心 Vlog", "蜜桃傳媒", "星空傳媒",
		"天美傳媒", "香蕉視頻", "果凍傳媒", "杏吧原版", "精東影業",
		"其他中文 AV", "愛豆傳媒", "IBiZa Media", "性視界", "ED Mosaic",
		"大象傳媒", "扣扣傳媒", "蘿莉社", "SA 國際傳媒", "抖陰",
		"葫蘆影業", "烏托邦", "愛神傳媒", "樂播傳媒", "91茄子",
		"JVID", "草莓視頻", "YOYO", "51吃瓜", "哔哩傳媒",
		"映秀傳媒", "西瓜影視", "思春社",
	},
	{ // 日本AV
		"有碼 AV", "無碼 AV", "AV 解說",
	},
	{ // 模特私拍
		"PANS 視頻", "其他模特私拍", "熱舞", "相約中國", "果哥作品",
		"SweatGirl", "風吟鳥唱作品", "色藝無間", "黃甫", "日月俱樂部",
	},
	{ // 業餘拍攝
		"探花現場", "主播現場",
	},
	{ // 情色電影
		"華語電影", "日韓電影", "歐美電影",
	},
	nil, // 其他影片： no subcategories (Chen 2026-12-23)
}

const shiseSeedPrefix = "seed:"

func shiseSeedOptionID(name string) string {
	return shiseSeedPrefix + name
}

// shiseSeedName reports whether value is a seed pick of the
// given main category, returning Chen's display name.
func shiseSeedName(mainIndex int, value string) (string, bool) {
	if mainIndex < 0 || mainIndex >= len(shiseSeedSubcategories) ||
		!strings.HasPrefix(value, shiseSeedPrefix) {
		return "", false
	}
	name := strings.TrimPrefix(value, shiseSeedPrefix)
	for _, seed := range shiseSeedSubcategories[mainIndex] {
		if seed == name {
			return seed, true
		}
	}
	return "", false
}

// shiseSeedMainForName maps a navigation label to the main
// group Chen's seed list puts it in, by canonical name key;
// -1 when the label is not a seed subcategory.
func shiseSeedMainForName(name string) int {
	key := shiseNameKey(name)
	for index, seeds := range shiseSeedSubcategories {
		for _, seed := range seeds {
			if shiseNameKey(seed) == key {
				return index
			}
		}
	}
	return -1
}

// Site label spellings for the six mains (simplified forms the
// site may serve), mapped to the main index. Display always
// uses Chen's names above.
var shiseMainAliases = map[string]int{
	"中文AV": 0, "中國AV": 0, "中国AV": 0,
	"日本AV": 1,
	"模特私拍": 2, "模特兒私拍": 2, "模特儿私拍": 2,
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
	// Fold full-width latin/digits （中文ＡＶ) and drop spaces,
	// so label spelling variants still match the six mains.
	var builder strings.Builder
	for _, value := range name {
		switch {
		case value == ' ' || value == '\t' || value == '　':
			continue
		case value >= 'Ａ' && value <= 'Ｚ':
			value = value - 'Ａ' + 'A'
		case value >= 'ａ' && value <= 'ｚ':
			value = value - 'ａ' + 'a'
		case value >= '０' && value <= '９':
			value = value - '０' + '0'
		}
		builder.WriteRune(value)
	}
	return builder.String()
}

// shiseNameKey canonicalizes a subcategory name for matching
// Chen's seed list against the site's own navigation labels:
// case/space/punctuation-insensitive and traditional folded
// to simplified (the site may serve either script), reusing
// the OpenCC character map. Display names are untouched.
func shiseNameKey(name string) string {
	var builder strings.Builder
	for _, value := range strings.ToLower(cleanShiseNavName(name)) {
		switch value {
		case ' ', '\t', '-', '_', '·', '・', '/', '\\', '(', ')', '（', '）':
			continue
		}
		builder.WriteRune(hongguoSimplifiedRune(value))
	}
	return builder.String()
}

// shiseNameAltKey is the looser match key: studio suffixes and
// the AV token the site may or may not carry （麻豆 vs 麻豆傳媒，
// 有碼 vs 有碼 AV, AV解說 vs 解說） are stripped from both
// sides. It is only accepted when it matches exactly one
// harvested segment, so it can never pick between rivals.
func shiseNameAltKey(name string) string {
	key := shiseNameKey(name)
	key = strings.TrimPrefix(key, "av")
	key = strings.TrimSuffix(key, "av")
	for _, suffix := range []string{
		"国际传媒", "传媒", "视频", "影视", "影业", "电影", "作品",
		"现场", "原版", "vlog", "media",
	} {
		if trimmed := strings.TrimSuffix(key, suffix); trimmed != key &&
			trimmed != "" {
			key = trimmed
			break
		}
	}
	return key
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
	if index := shiseSeedMainIndex(segment); index >= 0 {
		return index
	}
	for index, fixed := range shiseMainSegments {
		if fixed != "" && fixed == segment {
			return index
		}
	}
	// A segment an older build harvested/cached for a main
	// still maps to that main (panel grouping, non-
	// subcategory guard), even though the chip itself now
	// carries Chen's real path.
	for index, main := range menu.mainSegments {
		if main != "" && main == segment {
			return index
		}
	}
	return -1
}

// chipCategories is the six mains in Chen's order, always:
// Chen's real segment (shiseMainSegments) or 日本AV's
// harvested segment, the provisional seed id only while
// 日本AV is still unharvested (never an invented path).
func (menu shiseMenu) chipCategories() []nativeCategory {
	categories := make([]nativeCategory, 0, len(shiseMainCategories))
	for index, name := range shiseMainCategories {
		id := menu.mainSegment(index)
		if id == "" {
			id = shiseSeedMainID(index)
		}
		categories = append(categories, nativeCategory{ID: id, Name: name})
	}
	return categories
}

// harvestedMainsComplete reports whether the navigation
// itself named every main. Chen's fixed paths must not
// count here: a header carrying only 日本AV still has to
// merge with the document sidebar that carries the
// subcategory links, or the panel seed paths never land.
func (menu shiseMenu) harvestedMainsComplete() bool {
	for _, segment := range menu.mainSegments {
		if segment == "" {
			return false
		}
	}
	return true
}

func (menu shiseMenu) mainsComplete() bool {
	for index := range shiseMainCategories {
		if menu.mainSegment(index) == "" {
			return false
		}
	}
	return true
}

// parseShiseMenu extracts the menu from site navigation HTML.
// Nav/header regions alone win only when they already carry
// all six mains; a partial header (e.g. only 日本AV, rest in a
// sidebar/dropdown) merges with the whole document, nav
// segments winning — a partial harvest must never persist as
// the whole menu (round11-C). Anchors are read in document
// order: a main
// category header owns the subcategory entries that follow it
// until the next main (or excluded AI) header.
func parseShiseMenu(body string) shiseMenu {
	anchors, foundRoot := parseShiseNavAnchors(body)
	document := buildShiseMenu(anchors, foundRoot)
	regions := shiseNavRegionPattern.FindAllString(body, -1)
	if len(regions) == 0 {
		return document
	}
	var navAnchors []shiseNavAnchor
	navRoot := false
	for _, region := range regions {
		regionAnchors, root := parseShiseNavAnchors(region)
		navAnchors = append(navAnchors, regionAnchors...)
		navRoot = navRoot || root
	}
	nav := buildShiseMenu(navAnchors, navRoot)
	if nav.harvestedMainsComplete() {
		return nav
	}
	// A header menu carrying only some mains （日本AV alone on
	// Chen's device) must not hide the rest of the menu in a
	// sidebar/dropdown outside nav/header: merge both parses,
	// nav segments winning, subcategory lists unioned. The
	// panel only ever offers Chen's seed names, so extra
	// document links can only supply same-name paths.
	return mergeShiseMenus(nav, document)
}

// mergeShiseMenus unions two parses of (possibly) different
// pages: the first parse's main segments win, subcategory
// and generic lists union by segment/name, excluded AI
// segments accumulate.
func mergeShiseMenus(first, second shiseMenu) shiseMenu {
	merged := shiseMenu{
		excluded:  map[string]bool{},
		foundRoot: first.foundRoot || second.foundRoot,
	}
	for index := range merged.mainSegments {
		merged.mainSegments[index] = first.mainSegments[index]
		if merged.mainSegments[index] == "" {
			merged.mainSegments[index] = second.mainSegments[index]
		}
		merged.subs[index] = mergeShiseOptions(
			append([]catalogFilterOption{}, first.subs[index]...),
			second.subs[index])
	}
	merged.generic = mergeShiseOptions(
		append([]catalogFilterOption{}, first.generic...), second.generic)
	for segment := range first.excluded {
		merged.excluded[segment] = true
	}
	for segment := range second.excluded {
		merged.excluded[segment] = true
	}
	return merged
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
			// Before any section header (main headings may be
			// plain text with only subcategory links under
			// them): an anchor naming one of Chen's seed
			// subcategories belongs to that seed's main group
			// whatever its segment shape; other prefixed
			// subcategory shapes are kept generically;
			// anything else is site chrome or a content rail,
			// not a menu entry.
			if index := shiseSeedMainForName(anchor.name); index >= 0 {
				if len(menu.subs[index]) < 60 {
					menu.subs[index] = append(menu.subs[index], option)
				}
				continue
			}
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

// mergeShiseOptions unions harvested options into the cached
// list: an option whose segment or canonical name is already
// known is skipped, so the first (navigation) harvest of a
// name keeps its path and later tag links or a truncated
// mobile menu can neither shrink nor repoint it, while names
// only a fuller page carries still land.
func mergeShiseOptions(existing, fresh []catalogFilterOption) []catalogFilterOption {
	return mergeShiseOptionsMode(existing, fresh, false)
}

// mergeShiseOptionsMode unions fresh options into existing.
// With replaceSameName, a fresh option replaces the existing
// same-name entry: a navigation parse that carries the main
// category itself is stronger evidence than an earlier
// tag-link fallback for the same seed name. Without it the
// first entry wins, so a truncated menu or content tag link
// can never repoint a harvested path.
func mergeShiseOptionsMode(existing, fresh []catalogFilterOption, replaceSameName bool) []catalogFilterOption {
	seenSegment := map[string]bool{}
	seenName := map[string]bool{}
	for _, option := range existing {
		seenSegment[option.ID] = true
		seenName[shiseNameKey(option.Name)] = true
	}
	for _, option := range fresh {
		key := shiseNameKey(option.Name)
		if seenName[key] && replaceSameName {
			for index, current := range existing {
				if shiseNameKey(current.Name) == key {
					delete(seenSegment, current.ID)
					existing[index] = option
					seenSegment[option.ID] = true
					break
				}
			}
			continue
		}
		if seenSegment[option.ID] || seenName[key] {
			continue
		}
		seenSegment[option.ID] = true
		seenName[key] = true
		existing = append(existing, option)
		if len(existing) >= 160 {
			break
		}
	}
	return existing
}

// mergeShiseMenu folds a fresh parse into the cache: main
// segments and excluded segments always refresh; subcategory
// lists union (see mergeShiseOptions) so seed-name resolution
// only ever gains paths during a run.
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
		// A parse carrying this main category is navigation
		// evidence: its same-name subcategory replaces an
		// earlier tag-link fallback.
		shiseMenuCache.subs[index] = mergeShiseOptionsMode(
			shiseMenuCache.subs[index], parsed.subs[index],
			parsed.mainSegments[index] != "")
	}
	shiseMenuCache.generic = mergeShiseOptions(
		shiseMenuCache.generic, parsed.generic)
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
// restores seed-path resolution after a restart with cached
// chips). While any seed name still has no harvested path,
// prefixed subcategory links elsewhere on the page
// (tag-/series-/category-/type- segments that are not mains
// or excluded AI entries) are unioned in as fallback path
// evidence — the panel itself always shows Chen's seed list,
// so content tag links can only supply a same-name path,
// never an extra option or a repointed one.
func harvestShiseSubcategories(body, currentSegment string) {
	parsed := parseShiseMenu(body)
	mergeShiseMenu(parsed)
	if shiseAllSeedsResolved() {
		return
	}
	menu := cachedShiseMenu()
	currentMain := menu.mainIndex(currentSegment)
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
		if len(options) >= 160 {
			break
		}
	}
	if len(options) == 0 {
		return
	}
	shiseSubMu.Lock()
	defer shiseSubMu.Unlock()
	if currentMain >= 0 {
		shiseMenuCache.subs[currentMain] = mergeShiseOptions(
			shiseMenuCache.subs[currentMain], options)
	} else {
		shiseMenuCache.generic = mergeShiseOptions(
			shiseMenuCache.generic, options)
	}
}

func mustShiseAnchors(body string) []shiseNavAnchor {
	anchors, _ := parseShiseNavAnchors(body)
	return anchors
}

// resolveShiseSeedSegment finds the harvested site segment
// for one seed name: exact canonical-name match in its own
// main group first, then any other harvested group (the
// navigation assignment may differ from Chen's grouping),
// then the looser alt key only when it names exactly one
// segment. Excluded AI and main segments never resolve.
// "" means the path is not harvested yet — provisional, not
// a guessed segment.
func resolveShiseSeedSegment(mainIndex int, name string) string {
	menu := cachedShiseMenu()
	usable := func(option catalogFilterOption) bool {
		return validShiseSegment(option.ID) &&
			menu.mainIndex(option.ID) < 0 && !menu.excluded[option.ID]
	}
	key := shiseNameKey(name)
	search := func(options []catalogFilterOption) string {
		for _, option := range options {
			if usable(option) && shiseNameKey(option.Name) == key {
				return option.ID
			}
		}
		return ""
	}
	if mainIndex >= 0 && mainIndex < len(menu.subs) {
		if segment := search(menu.subs[mainIndex]); segment != "" {
			return segment
		}
	}
	for index := range menu.subs {
		if index == mainIndex {
			continue
		}
		if segment := search(menu.subs[index]); segment != "" {
			return segment
		}
	}
	if segment := search(menu.generic); segment != "" {
		return segment
	}
	alt := shiseNameAltKey(name)
	found := ""
	for index := range menu.subs {
		for _, option := range menu.subs[index] {
			if usable(option) && shiseNameAltKey(option.Name) == alt {
				if found != "" && found != option.ID {
					return ""
				}
				found = option.ID
			}
		}
	}
	for _, option := range menu.generic {
		if usable(option) && shiseNameAltKey(option.Name) == alt {
			if found != "" && found != option.ID {
				return ""
			}
			found = option.ID
		}
	}
	return found
}

func shiseAllSeedsResolved() bool {
	for index, seeds := range shiseSeedSubcategories {
		for _, name := range seeds {
			if resolveShiseSeedSegment(index, name) == "" {
				return false
			}
		}
	}
	return true
}

// shiseSubcategoriesHarvested reports whether any subcategory
// path evidence has landed this run; the panel triggers one
// navigation read while it has not.
func shiseSubcategoriesHarvested() bool {
	menu := cachedShiseMenu()
	if len(menu.generic) > 0 {
		return true
	}
	for index := range menu.subs {
		if len(menu.subs[index]) > 0 {
			return true
		}
	}
	return false
}

// shiseFilterGroups offers Chen's seed subcategories in
// 排序與篩選 (never chips), grouped under their main
// category in his order: a main chip offers only its own
// group, 其他影片 offers none, 全部 offers every group
// (sex8zy pattern), and a harvested subcategory category
// offers its seed parent group. Option ids stay seed ids
// whether or not the path is harvested yet, so a stored
// pick keeps matching its option. No site sort parameter is
// evidenced for this template, so no sort group is invented;
// the generic local sort still applies.
func shiseFilterGroups(category string) []catalogFilterGroup {
	menu := cachedShiseMenu()
	groupFor := func(index int) (catalogFilterGroup, bool) {
		if len(shiseSeedSubcategories[index]) == 0 {
			return catalogFilterGroup{}, false
		}
		group := catalogFilterGroup{
			ID:   "sub-" + strconv.Itoa(index),
			Name: shiseMainCategories[index] + "子分類",
			Options: []catalogFilterOption{
				{ID: "", Name: "全部"},
			},
		}
		for _, name := range shiseSeedSubcategories[index] {
			group.Options = append(group.Options, catalogFilterOption{
				ID: shiseSeedOptionID(name), Name: name,
			})
		}
		return group, true
	}
	if index := menu.mainIndex(category); index >= 0 {
		if group, ok := groupFor(index); ok {
			return []catalogFilterGroup{group}
		}
		return nil
	}
	if category != "" {
		// A stored subcategory segment offers the seed group
		// whose name its harvested path resolves.
		for index, seeds := range shiseSeedSubcategories {
			for _, name := range seeds {
				if resolveShiseSeedSegment(index, name) == category {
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
	return groups
}

// shiseKnownNonSubcategory reports segments the harvest knows
// must never load as a subcategory pick: a main category (its
// chip already loads it) or an excluded AI segment.
func shiseKnownNonSubcategory(segment string) bool {
	menu := cachedShiseMenu()
	return menu.mainIndex(segment) >= 0 || menu.excluded[segment]
}

// shiseSubcategoryPick reads the panel pick: a seed pick
// resolves through the harvest to its real segment, or
// reports its name/main as unresolved; a segment-shaped pick
// stored by an older build still loads its own listing.
// Legacy generic/sub-5 picks (其他影片 has no subcategories
// in Chen's list) are ignored so they cannot filter
// invisibly.
func shiseSubcategoryPick(filters map[string]string) (segment, unresolved string, mainIndex int) {
	return shiseSubcategoryPickFor("", filters)
}

// shiseSubcategoryPickFor is category-aware like sex8zy: under
// a known main chip only that main's group applies （其他影片
// has none, so a stale seed pick never hijacks its catalog);
// under 全部 or an unknown/subcategory category any group may
// apply.
func shiseSubcategoryPickFor(category string, filters map[string]string) (segment, unresolved string, mainIndex int) {
	onlyMain := cachedShiseMenu().mainIndex(category)
	for index := range shiseSeedSubcategories {
		if onlyMain >= 0 && index != onlyMain {
			continue
		}
		if len(shiseSeedSubcategories[index]) == 0 {
			continue
		}
		value := strings.TrimSpace(filters["sub-"+strconv.Itoa(index)])
		if value == "" {
			continue
		}
		if name, ok := shiseSeedName(index, value); ok {
			if resolved := resolveShiseSeedSegment(index, name); resolved != "" {
				return resolved, "", index
			}
			return "", name, index
		}
		if validShiseSegment(value) && !shiseKnownNonSubcategory(value) {
			return value, "", index
		}
	}
	return "", "", -1
}

func shiseSubcategorySelection(filters map[string]string) string {
	segment, _, _ := shiseSubcategoryPick(filters)
	return segment
}

// resolveShiseSubcategory is the catalog-load pick: an
// unresolved seed first re-reads the site navigation (home,
// then its parent main listing) for the same-name path, and
// only then fails formally naming the subcategory — never a
// guessed segment and never a silent parent catalog.
func (d *Downloader) resolveShiseSubcategory(ctx context.Context, category string, filters map[string]string) (string, error) {
	segment, unresolved, mainIndex := shiseSubcategoryPickFor(category, filters)
	if unresolved == "" {
		return segment, nil
	}
	_, _ = d.fetchShiseCategories(ctx)
	segment, unresolved, mainIndex = shiseSubcategoryPickFor(category, filters)
	if unresolved == "" {
		return segment, nil
	}
	if main := cachedShiseMenu().mainSegment(mainIndex); main != "" {
		address := shiseCatalogURL(main, 1, "")
		if body, _, err := d.fetchNewSourceText(ctx, sourceShise,
			address, shiseBaseURL+"/"); err == nil {
			harvestShiseSubcategories(body, main)
		}
		segment, unresolved, _ = shiseSubcategoryPickFor(category, filters)
		if unresolved == "" {
			return segment, nil
		}
	}
	return "", fmt.Errorf(
		"shise 子分類「%s」尚未取得站方路徑，請重新開啟 shise 後再選一次",
		unresolved)
}

// sanitizeShiseCategories reduces a persisted category menu
// (written by a build that chipped every nav entry, AI視頻
// included, or by a partial harvest that recorded only
// 日本AV) to 全部 plus the six mains in Chen's order with
// canonical names. The five mains Chen supplied real paths
// for always carry those segments (a stale cached segment
// never repoints them); 日本AV keeps the segment the old
// menu recorded, or its provisional seed id when it never
// recorded one. Subcategories and AI entries drop out;
// they live in 排序與篩選 or nowhere.
func sanitizeShiseCategories(cached []nativeCategory) []nativeCategory {
	result := []nativeCategory{{Name: "全部"}}
	for index, name := range shiseMainCategories {
		id := shiseMainSegments[index]
		if id == "" {
			id = shiseSeedMainID(index)
		}
		for _, category := range cached {
			if shiseMainSegments[index] != "" {
				break
			}
			if category.ID == "" || !validShiseSegment(category.ID) {
				continue
			}
			if alias, ok := shiseMainAliases[compactShiseNavName(
				cleanShiseNavName(category.Name))]; ok && alias == index {
				id = category.ID
				break
			}
		}
		result = append(result, nativeCategory{ID: id, Name: name})
	}
	return result
}

// shiseCategoriesComplete reports whether every main
// carries a real segment (Chen's five supplied paths plus
// 日本AV's harvested one); a menu whose 日本AV is still a
// seed id is displayable but must keep re-harvesting
// instead of being served from cache forever (the
// 全部+日本AV freeze).
func shiseCategoriesComplete(categories []nativeCategory) bool {
	real := 0
	for _, category := range categories {
		if validShiseSegment(category.ID) {
			real++
		}
	}
	return real >= len(shiseMainCategories)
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

// fetchShiseCategories reads the site navigation and returns
// the six mains in Chen's order (Chen's real segments, seed
// id only for an unharvested 日本AV). While 日本AV is
// missing it also reads the /videos root listing and one
// known main listing — the full menu may live in a sidebar
// only those pages carry — merging every parse. A site with
// no video nav at all (verification wall, template change)
// is a formal error, never an invented menu.
func (d *Downloader) fetchShiseCategories(ctx context.Context) ([]nativeCategory, error) {
	body, _, err := d.fetchNewSourceText(ctx, sourceShise,
		shiseBaseURL+"/", shiseBaseURL+"/")
	if err != nil {
		// The homepage may refuse while listings answer; the
		// root listing carries the same navigation.
		rootBody, _, rootErr := d.fetchNewSourceText(ctx, sourceShise,
			shiseCatalogURL("", 1, ""), shiseBaseURL+"/")
		if rootErr != nil {
			return nil, fmt.Errorf("shise 分類讀取失敗：%w", err)
		}
		body = rootBody
	}
	menu := parseShiseMenu(body)
	harvestShiseSubcategories(body, "")
	// Extra reads while 日本AV is unharvested or any panel
	// seed subcategory still has no harvested path: the
	// full menu may live in a sidebar only those pages
	// carry. Chen's fixed main paths alone must not stop
	// the subcategory harvest.
	needsMore := func() bool {
		return !cachedShiseMenu().mainsComplete() ||
			!shiseAllSeedsResolved()
	}
	if needsMore() {
		if rootBody, _, rootErr := d.fetchNewSourceText(ctx, sourceShise,
			shiseCatalogURL("", 1, ""), shiseBaseURL+"/"); rootErr == nil {
			harvestShiseSubcategories(rootBody, "")
			menu = mergeShiseMenus(menu, parseShiseMenu(rootBody))
		}
	}
	if needsMore() {
		// One known main listing: its sidebar is the last
		// bounded place the full menu may live.
		for index := range shiseMainCategories {
			segment := cachedShiseMenu().mainSegment(index)
			if segment == "" {
				continue
			}
			address := shiseCatalogURL(segment, 1, "")
			if mainBody, _, mainErr := d.fetchNewSourceText(ctx, sourceShise,
				address, shiseBaseURL+"/"); mainErr == nil {
				harvestShiseSubcategories(mainBody, segment)
				menu = mergeShiseMenus(menu, parseShiseMenu(mainBody))
			}
			break
		}
	}
	merged := mergeShiseMenus(cachedShiseMenu(), menu)
	if len(merged.mains()) == 0 && !merged.foundRoot {
		return nil, newSourceEmptyCatalogError(sourceShise, body)
	}
	// Chips are the six mains in Chen's order; the same parse
	// fills the panel's subcategory groups (AI section dropped).
	return merged.chipCategories(), nil
}

// resolveShiseMainCategory maps a provisional seed main id
// to its real segment — Chen's supplied path for the five
// fixed mains, 日本AV's harvested segment (re-reading the
// navigation once) — and a 日本AV segment that still cannot
// be read fails formally naming it, never a guessed path
// and never the 全部 catalog under the category's name.
// Real segments and "" pass through unchanged, so tapping
// a fixed main reads exactly Chen's path.
func (d *Downloader) resolveShiseMainCategory(ctx context.Context, category string) (string, error) {
	index := shiseSeedMainIndex(category)
	if index < 0 {
		return category, nil
	}
	if segment := cachedShiseMenu().mainSegment(index); segment != "" {
		return segment, nil
	}
	_, _ = d.fetchShiseCategories(ctx)
	if segment := cachedShiseMenu().mainSegment(index); segment != "" {
		return segment, nil
	}
	return "", fmt.Errorf(
		"shise 分類「%s」尚未取得站方路徑，請重新開啟 shise 後再選一次",
		shiseMainCategories[index])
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

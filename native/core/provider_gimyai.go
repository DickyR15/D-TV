package core

// gimyai劇迷 (https://gimyai.tw/) — general （影視） source added
// 2026-12-21 (Chen request, screenshots). MacCMS site:
//   - lists:  /explore/{typeId}-{area}-{by}------{page}---{year}.html
//     (12 dash segments; area/by/page/year positions verified from
//     indexed site URLs, e.g. /explore/21--hits_week---------2018.html
//     and /explore/21--time_add------1---2018.html)
//   - genre:  /genre/{typeId}.html, detail: /detail/{vodId}.html,
//     play:   /play/{vodId}-{line}-{episode}.html,
//     search: the site form submits
//     /find/-------------.html?wd={keyword}; its actor links
//     use /find/-{keyword}------------.html (14 segments,
//     page field empty on page 1; page 2+ fills the field:
//     /find/-{keyword}---------2---.html)
//   - detail lines are .route-title + .episodes-route blocks; the
//     direct lines （…雲） embed player_aaaa whose url is the m3u8.
//     「…線路」 lines were assumed parser codes/pages and dropped,
//     but Chen 2026-12-22 (#2985) still saw some titles play and
//     some not, so a dropped line may be a title's only direct
//     route: 線路-named lines now ride as variant-only routes
//     (never canonical, never extend the episode list) and the
//     resolver still accepts only a direct player_aaaa stream
//     from them, so a true parser line fails formally per line
//     instead of posing as playback.
//
// Evidence level: the build VM's egress is Cloudflare-blocked by the
// site (403 on every path, 2026-12-21), so catalog/detail/playback
// are fixture-tested from Chen's screenshots, indexed site pages and
// the public URL shapes above; poster CDN answers 200 from here.
// Playback failed on Chen's device 2026-12-21 with catalog/detail
// working; the play path now resolves every direct line's
// player_aaaa stream up front (see gimyPlayerStreamURL and
// resolveGeneralNewMedia) so a dead/refusing primary line falls
// back to the other lines instead of failing the episode.
// Nothing bypasses a verification wall: a blocked page fails
// formally and Chen's device verification is the ground truth
// before this source counts as playable.

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	htmlnet "golang.org/x/net/html"
)

// gimyCategories mirrors the site navigation order (Chen
// screenshots): 電視劇/短劇/電影/動漫/綜藝/漫劇. 首頁/排行 are not
// categories; the host 全部 chip is the site home aggregate.
func gimyCategories() []nativeCategory {
	return []nativeCategory{
		{ID: "tv", Name: "電視劇"},
		{ID: "short", Name: "短劇"},
		{ID: "movie", Name: "電影"},
		{ID: "anime", Name: "動漫"},
		{ID: "variety", Name: "綜藝"},
		{ID: "comic", Name: "漫劇"},
	}
}

// Site type ids behind the semantic category ids. 短劇 (34) and
// 漫劇 (38, breadcrumb 電視劇 > AI短劇） are 電視劇 subtypes promoted
// to the main navigation, which is why their 類型 filter row is the
// 電視劇 row with 短劇/AI短劇 selected (Chen screenshots).
func gimyCategoryTypeID(category string) string {
	switch category {
	case "tv":
		return "2"
	case "short":
		return "34"
	case "movie":
		return "1"
	case "anime":
		return "4"
	case "variety":
		return "29"
	case "comic":
		return "38"
	}
	return ""
}

// gimyTypeParent maps a site type/subtype id to the chip category
// it belongs to, for card/detail category names.
func gimyTypeParent(typeID string) string {
	switch typeID {
	case "2", "13", "14", "15", "16", "20", "21", "22", "31":
		return "電視劇"
	case "34":
		return "短劇"
	case "38":
		return "漫劇"
	case "1", "6", "7", "8", "9", "10", "11", "12", "24":
		return "電影"
	case "4":
		return "動漫"
	case "29":
		return "綜藝"
	}
	return ""
}

// 類型 filter options per category (Chen screenshots; values are
// the site's subtype ids, in the site's display order). Selecting
// one loads that subtype's explore listing, exactly like the site.
var gimySeriesTypes = [][2]string{
	{"13", "陸劇"}, {"20", "韓劇"}, {"16", "美劇"}, {"15", "日劇"},
	{"14", "台劇"}, {"21", "港劇"}, {"34", "短劇"}, {"38", "AI短劇"},
	{"31", "海外劇"}, {"22", "紀錄片"},
}

var gimyMovieTypes = [][2]string{
	{"11", "劇情片"}, {"6", "動作片"}, {"9", "科幻片"}, {"7", "喜劇片"},
	{"10", "恐怖片"}, {"8", "愛情片"}, {"12", "戰爭片"}, {"24", "動畫電影"},
}

func gimyTypesFor(category string) [][2]string {
	switch category {
	case "tv", "short", "comic":
		return gimySeriesTypes
	case "movie":
		return gimyMovieTypes
	}
	// 動漫/綜藝： the site 類型 row offers only 全部.
	return nil
}

// 地區 filter values per category, in the site's display order
// (Chen screenshots). 動漫 has no screenshot: values are the
// site's own area vocabulary for the type, deduplicated to the
// display forms used by the other categories — device-check item.
func gimyAreasFor(category string) []string {
	switch category {
	case "movie":
		return []string{
			"美國", "歐美", "韓國", "中國大陸", "日本", "台灣", "香港",
			"泰國", "英國", "新加坡", "其他",
		}
	case "anime":
		return []string{"中國大陸", "日本", "美國", "歐美", "台灣", "香港", "韓國"}
	case "variety":
		return []string{"韓國", "中國大陸", "日本", "美國", "歐美", "台灣", "香港"}
	default: // tv / short / comic
		return []string{
			"中國大陸", "韓國", "日本", "台灣", "香港", "美國", "歐美",
			"泰國", "英國", "法國", "新加坡", "越南", "其他",
		}
	}
}

func gimyYearGroup() catalogFilterGroup {
	options := []catalogFilterOption{{ID: "", Name: "全部"}}
	// The site year row starts at next year (2027 in Chen's
	// 2026 screenshots) and runs past 2013.
	for year := time.Now().Year() + 1; year >= 2013; year-- {
		value := strconv.Itoa(year)
		options = append(options, catalogFilterOption{ID: value, Name: value})
	}
	return catalogFilterGroup{ID: "year", Name: "年份", Options: options}
}

// gimyFilterGroups returns the 排序與篩選 groups for one category
// ("" = 全部 uses the 電視劇 groups, the first navigation entry;
// filtered 全部 loads the 電視劇 explore listing).
func gimyFilterGroups(category string) []catalogFilterGroup {
	if category == "" {
		category = "tv"
	}
	groups := []catalogFilterGroup{}
	// 類型 row mirrors the site even when it offers only 全部
	// （動漫/綜藝）, per Chen's screenshots.
	groups = append(groups,
		generalNewFilterGroup("type", "類型", gimyTypesFor(category)...))
	groups = append(groups,
		generalNewFilterGroup("area", "地區",
			generalNewValuePairs(gimyAreasFor(category))...),
		gimyYearGroup(),
		generalNewFilterGroup("by", "排序",
			[2]string{"time", "最近更新"},
			[2]string{"time_add", "最新上架"},
			[2]string{"hits_week", "本週人氣"},
			[2]string{"hits", "總人氣"}),
	)
	return groups
}

// gimyCatalogURLs builds the site's own explore/find addresses.
// Filter values that do not belong to the current category (a
// stored selection from another chip) are ignored instead of
// loading a different category's listing under this chip.
func gimyCatalogURLs(page int, category, query string, filters map[string]string) []string {
	base := generalNewBaseURL(sourceGimyAI)
	query = strings.TrimSpace(query)
	if query != "" {
		segments := make([]string, 14)
		// A hyphen inside the keyword would shift every dash
		// field after it; percent-encode it so the keyword
		// stays one field.
		segments[1] = strings.ReplaceAll(url.PathEscape(query), "-", "%2D")
		// Page 1 is the empty field in the site's own search
		// links; an explicit 1 canonicalizes back to it.
		if page > 1 {
			segments[10] = strconv.Itoa(page)
		}
		// The site's own search form submits
		// /find/-------------.html?wd={keyword} (14 empty
		// fields; public parser references agree), while its
		// actor links use the field spelling above. Page 1
		// tries the form shape first, then the field shape;
		// page 2+ pages in the field shape (the form shape
		// carries no proven page field). MacCMS-conventional
		// shapes are fallbacks only, and fetchGeneralNewCatalog
		// title-filters those, so a wrong shape cannot pass a
		// listing off as search results (season discovery
		// depends on this search).
		vodSegments := make([]string, 12)
		vodSegments[0] = url.PathEscape(query)
		if page > 1 {
			vodSegments[8] = strconv.Itoa(page)
		}
		fieldShape := base + "/find/" + strings.Join(segments, "-") + ".html"
		formShape := base + "/find/" +
			strings.Join(make([]string, 14), "-") + ".html?wd=" +
			url.QueryEscape(query)
		urls := []string{fieldShape, formShape}
		if page == 1 {
			urls = []string{formShape, fieldShape}
		}
		return append(urls,
			base+"/vodsearch/"+strings.Join(vodSegments, "-")+".html",
			base+"/find.html?wd="+url.QueryEscape(query)+
				"&page="+strconv.Itoa(page),
		)
	}
	area := strings.TrimSpace(filters["area"])
	if area != "" && !containsString(gimyAreasFor(category), area) {
		area = ""
	}
	by := strings.TrimSpace(filters["by"])
	switch by {
	case "time", "time_add", "hits_week", "hits":
	default:
		by = ""
	}
	year := strings.TrimSpace(filters["year"])
	if year != "" {
		if value, err := strconv.Atoi(year); err != nil ||
			value < 1900 || value > time.Now().Year()+1 {
			year = ""
		}
	}
	typeID := gimyCategoryTypeID(category)
	if selected := strings.TrimSpace(filters["type"]); selected != "" {
		for _, pair := range gimyTypesFor(category) {
			if pair[0] == selected {
				typeID = selected
				break
			}
		}
	}
	if category == "" && area == "" && by == "" && year == "" &&
		strings.TrimSpace(filters["type"]) == "" {
		// 全部 with no filter is the site home aggregate; it has
		// no pager, so pagination honestly ends there.
		if page == 1 {
			return []string{base + "/"}
		}
		typeID = gimyCategoryTypeID("tv")
	}
	if typeID == "" {
		typeID = gimyCategoryTypeID("tv")
	}
	segments := make([]string, 12)
	segments[0] = typeID
	if area != "" {
		segments[1] = url.PathEscape(area)
	}
	segments[2] = by
	if page > 1 {
		segments[8] = strconv.Itoa(page)
	}
	segments[11] = year
	return []string{base + "/explore/" + strings.Join(segments, "-") + ".html"}
}

// gimyHasNextPage reads pagination from the site's own pager
// (rel=next) or next-page explore/find link, never from a card
// count: the home aggregate and sparse filtered pages must not
// claim a next page they do not link to.
func gimyHasNextPage(body string, page int) bool {
	if regexp.MustCompile(`(?is)<a\b[^>]*\brel\s*=\s*['"]next['"]`).MatchString(body) {
		return true
	}
	next := strconv.Itoa(page + 1)
	for _, pattern := range []string{
		`/(?:explore|find)/[^"'<>\s]*-` + next + `---[^"'<>\s]*\.html`,
		`/genre/[0-9]+-` + next + `\.html`,
		`[?&]page=` + next + `(?:[&"'#\s]|$)`,
	} {
		if regexp.MustCompile(pattern).MatchString(body) {
			return true
		}
	}
	return false
}

var (
	gimyDetailHrefPattern = regexp.MustCompile(`^/detail/([0-9]{1,12})\.html$`)
	gimyPlayHrefPattern   = regexp.MustCompile(`^/play/([0-9]{1,12})-([0-9]{1,3})-([0-9]{1,5})\.html$`)
	// Card status remarks (site shapes, indexed pages
	// 2026-12-23): 更新至第24集 / 更新第24集 / 更新至25集 /
	// 全12集 / 全2期 / 35集全 / 第10集完結 / 更新至25 (bare) /
	// 1集 (bare) / 更新至泄漏版06集. 已完結 / HD / 番外集全 /
	// 全集完結 carry no count, and a date remark
	// (更新至20261115期, 更新至20261127) is not a count either:
	// every pattern either anchors the whole remark or demands
	// a unit right after at most 4 digits, so an 8-digit date
	// can never match its last digits.
	gimyRemarkCountPatterns = []*regexp.Regexp{
		regexp.MustCompile(
			`(?:更新至|更新到|更新|全|共)\s*(?:泄漏版|抢先版|搶先版)?\s*第?\s*([0-9]{1,4})\s*[集話话回期]`),
		regexp.MustCompile(`([0-9]{1,4})\s*[集期]全`),
		regexp.MustCompile(`第\s*([0-9]{1,4})\s*[集期]完結`),
		regexp.MustCompile(`^(?:更新至|更新到)\s*第?\s*([0-9]{1,4})$`),
		regexp.MustCompile(`^([0-9]{1,4})[集期]$`),
	}
)

func gimyRemarkEpisodes(remark string) int {
	remark = strings.TrimSpace(remark)
	for _, pattern := range gimyRemarkCountPatterns {
		if m := pattern.FindStringSubmatch(remark); len(m) > 1 {
			count, _ := strconv.Atoi(m[1])
			return count
		}
	}
	return 0
}

// gimyCardCategory maps a card's own type word （陸劇 · 2026,
// AI短劇…) to its chip category; longest subtype names first so
// AI短劇 never reads as 短劇 and 動畫電影 never as 動漫.
func gimyCardCategory(text string) string {
	for _, pair := range []struct{ word, category string }{
		{"AI短劇", "漫劇"}, {"AI漫劇", "漫劇"}, {"動畫電影", "電影"},
		{"紀錄片", "電視劇"}, {"海外劇", "電視劇"},
		{"陸劇", "電視劇"}, {"韓劇", "電視劇"}, {"美劇", "電視劇"},
		{"日劇", "電視劇"}, {"台劇", "電視劇"}, {"港劇", "電視劇"},
		{"劇情片", "電影"}, {"動作片", "電影"}, {"科幻片", "電影"},
		{"喜劇片", "電影"}, {"恐怖片", "電影"}, {"愛情片", "電影"},
		{"戰爭片", "電影"},
		{"電視劇", "電視劇"}, {"短劇", "短劇"}, {"電影", "電影"},
		{"動漫", "動漫"}, {"綜藝", "綜藝"}, {"漫劇", "漫劇"},
	} {
		if strings.Contains(text, pair.word) {
			return pair.category
		}
	}
	return ""
}

func gimyNodeClassContains(node *htmlnet.Node, fragment string) bool {
	return strings.Contains(providerHTMLAttr(node, "class"), fragment)
}

func gimyInsideRail(node *htmlnet.Node) bool {
	for current := node; current != nil; current = current.Parent {
		if current.Type == htmlnet.ElementNode &&
			gimyNodeClassContains(current, "rail") {
			return true
		}
	}
	return false
}

// gimyImgCovers reads one card/detail img's own poster addresses,
// lazy-load attributes first (MacCMS puts a placeholder in src and
// the real poster in data-original/data-src; 楓林網 uses the same
// order). Placeholder-looking addresses never become the cover, so
// they cannot overwrite a real poster downstream (Chen 2026-12-22:
// gimyai 海報錯位）.
func gimyImgCovers(img *htmlnet.Node) []string {
	base := generalNewBaseURL(sourceGimyAI)
	var covers []string
	for _, attr := range []string{"data-original", "data-src", "src"} {
		address := adultSafeImageURL(base+"/", providerHTMLAttr(img, attr))
		if address == "" || providerCoverLooksLikePlaceholder(address) {
			continue
		}
		covers = append(covers, address)
	}
	return nativeUniqueCoverAddresses(covers...)
}

func gimyFirstDescendant(node *htmlnet.Node, match func(*htmlnet.Node) bool) *htmlnet.Node {
	matches := providerHTMLNodes(node, match)
	if len(matches) == 0 {
		return nil
	}
	return matches[0]
}

// parseGimyCards parses a.poster cards (title .poster__title,
// status .poster__status, poster img). Recommendation rails
// (.rail__track, e.g. 熱播推薦 on genre pages) are excluded on
// listing pages so a filtered listing never leaks unfiltered
// rail titles; the home aggregate keeps its rails because they
// are its content. category is the requested chip id ("" for
// 全部/search).
func parseGimyCards(body, category string) []Drama {
	return parseGimyCardsMode(body, category, false)
}

func parseGimyCardsMode(body, category string, includeRails bool) []Drama {
	requested := generalNewCategoryName(sourceGimyAI, category)
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	anchors := providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a" &&
			providerHTMLClass(node, "poster")
	})
	collect := func(includeRails bool) []Drama {
		var items []Drama
		seen := map[string]bool{}
		for _, anchor := range anchors {
			if !includeRails && gimyInsideRail(anchor) {
				continue
			}
			href := strings.TrimSpace(providerHTMLAttr(anchor, "href"))
			parsed, parseErr := url.Parse(href)
			if parseErr != nil {
				continue
			}
			m := gimyDetailHrefPattern.FindStringSubmatch(parsed.Path)
			if len(m) < 2 || seen[m[1]] {
				continue
			}
			id := m[1]
			titleNode := gimyFirstDescendant(anchor, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode &&
					providerHTMLClass(node, "poster__title")
			})
			title := ""
			if titleNode != nil {
				title = adultClean(providerHTMLText(titleNode))
			}
			if generalNewGarbageTitle(title, id) {
				continue
			}
			statusNode := gimyFirstDescendant(anchor, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode &&
					providerHTMLClass(node, "poster__status")
			})
			remark := ""
			if statusNode != nil {
				remark = adultClean(providerHTMLText(statusNode))
			}
			// Title, poster and detail id all come from this one
			// anchor; nothing is borrowed from neighbouring cards.
			var covers []string
			if img := gimyFirstDescendant(anchor, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode && node.Data == "img"
			}); img != nil {
				covers = gimyImgCovers(img)
			}
			cover := ""
			if len(covers) > 0 {
				cover = covers[0]
			}
			// The card's own type word wins over the requested chip:
			// the 電視劇 listing also carries 短劇/漫劇 subtype cards,
			// and labelling them 電視劇 let the library merge leak
			// them (and stale copies) across chips. Title/remark text
			// is stripped first so a title containing 短劇/電影 does
			// not mislabel the card.
			cardText := adultClean(providerHTMLText(anchor))
			cardText = strings.Replace(cardText, title, "", 1)
			cardText = strings.Replace(cardText, remark, "", 1)
			cardCategory := gimyCardCategory(cardText)
			if cardCategory == "" {
				cardCategory = requested
			}
			seen[id] = true
			episodes := gimyRemarkEpisodes(remark)
			items = append(items, Drama{
				ID: providerDramaID(sourceGimyAI, id), Source: sourceGimyAI,
				SourceID: id,
				Title:    truncate(title, 512), Name: truncate(title, 512),
				Cover: cover, CoverURL: cover,
				CoverCandidates: nativeCoverBackupAddresses(covers),
				ChannelName:     generalNewName(sourceGimyAI),
				CategoryName:    cardCategory, TypeName: cardCategory,
				Remark: truncate(remark, 64),
				// The card's own status is the poster badge
				// （更新至25集 / 35集全 / 已完結 / HD), exactly
				// as the site shows it; without it a remark
				// carrying no count （已完結） showed nothing
				// and the WebView catalog showed a fake 共1集
				// for every work (Chen iOS 2026-12-23).
				Badge:        truncate(remark, 64),
				TotalEpisode: episodes, EpisodeCount: episodes,
			})
			if len(items) >= 200 {
				break
			}
		}
		return items
	}
	if includeRails {
		return collect(true)
	}
	if items := collect(false); len(items) > 0 {
		return items
	}
	// Home aggregate (or a template without rails): rails are the
	// content there.
	return collect(true)
}

type gimyLine struct {
	label    string
	episodes []gimyEpisode
	// suspect marks a 「…線路」-named line: possibly a parser
	// route, possibly a direct route under a 線路 name. It may
	// only ride as a same-episode variant (or canonical when
	// it is the only line); see gimyChapters.
	suspect bool
}

type gimyEpisode struct {
	label string
	url   string
	key   string
	// sid/nid are the MacCMS line/episode indexes carried by the
	// play address itself (/play/{id}-{sid}-{nid}.html): sid is
	// the playback line, nid the episode's position within that
	// line. They are the structural evidence that separates
	// lines from episodes when the DOM grouping or the anchor
	// labels lie (Chen 2026-12-24: gimyai《沙丘3》電影顯示 5 集，
	// 實際是 5 條線路各 1 個正片）. Zero when the address shape
	// carries no indexes.
	sid int
	nid int
}

var (
	gimyDateKeyPattern   = regexp.MustCompile(`(?:^|[^0-9])(20[0-9]{2})[-.]?(0[1-9]|1[0-2])[-.]?(0[1-9]|[12][0-9]|3[01])(?:[^0-9]|$)`)
	gimyShortDatePattern = regexp.MustCompile(`^(?:E[0-9]+\.)?([0-9]{2})(0[1-9]|1[0-2])(0[1-9]|[12][0-9]|3[01])P?$`)
)

// gimyEpisodeKey normalizes an episode label across lines:
// dates (20240107 / 第20240107期 / E721.240929) and numbers
// （第01集 / 01 / EP1) match; anything else is its own label.
func gimyEpisodeKey(label string) string {
	compact := strings.ReplaceAll(strings.TrimSpace(label), " ", "")
	if m := gimyDateKeyPattern.FindStringSubmatch(compact); len(m) > 3 {
		return m[1] + m[2] + m[3]
	}
	if m := gimyShortDatePattern.FindStringSubmatch(strings.ToUpper(compact)); len(m) > 3 {
		return "20" + m[1] + m[2] + m[3]
	}
	if number := generalNewEpisodeNumber(compact); number > 0 &&
		len([]rune(compact)) <= 12 {
		key := strconv.Itoa(number)
		// 上/下/中 splits and 特輯/花絮 extras are distinct
		// episodes, not variants of the numbered episode:
		// keying them alike merged 第01集上/下 into one chapter
		// and hid the other half (綜藝/動漫 shapes).
		for _, suffix := range []string{"上", "下", "中", "特輯", "特辑", "花絮", "花絮版", "純享", "纯享", "加更"} {
			if strings.Contains(compact, suffix) {
				return key + suffix
			}
		}
		return key
	}
	return compact
}

func gimyIsDateKey(key string) bool {
	return len(key) == 8 && strings.HasPrefix(key, "20") &&
		regexp.MustCompile(`^[0-9]{8}$`).MatchString(key)
}

// parseGimyLines reads .route-title + .episodes-route blocks.
// 「…線路」 lines are kept but flagged suspect (variant-only in
// gimyChapters): dropping them outright left titles whose only
// direct route carries a 線路 name with no playable line.
func parseGimyLines(document *htmlnet.Node, id, pageURL string) []gimyLine {
	var lines []gimyLine
	boxes := providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode &&
			providerHTMLClass(node, "episodes-route")
	})
	for _, box := range boxes {
		label := ""
		for sibling := box.PrevSibling; sibling != nil; sibling = sibling.PrevSibling {
			if sibling.Type != htmlnet.ElementNode {
				continue
			}
			if providerHTMLClass(sibling, "route-title") {
				label = adultClean(providerHTMLText(sibling))
			}
			break
		}
		suspect := strings.Contains(label, "線路") ||
			strings.Contains(label, "线路")
		var episodes []gimyEpisode
		seen := map[string]bool{}
		for _, anchor := range providerHTMLNodes(box, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "a"
		}) {
			href := strings.TrimSpace(providerHTMLAttr(anchor, "href"))
			parsed, parseErr := url.Parse(href)
			if parseErr != nil {
				continue
			}
			m := gimyPlayHrefPattern.FindStringSubmatch(parsed.Path)
			if len(m) < 4 || m[1] != id {
				continue
			}
			resolved := generalResolveMediaURL(pageURL, href)
			if resolved == "" || seen[resolved] {
				continue
			}
			seen[resolved] = true
			episodeLabel := adultClean(providerHTMLText(anchor))
			sid, _ := strconv.Atoi(m[2])
			nid, _ := strconv.Atoi(m[3])
			episodes = append(episodes, gimyEpisode{
				label: episodeLabel, url: resolved,
				key: gimyEpisodeKey(episodeLabel),
				sid: sid, nid: nid,
			})
		}
		if len(episodes) > 0 {
			if label == "" {
				label = "播放"
			}
			lines = append(lines, gimyLine{
				label: label, episodes: episodes, suspect: suspect,
			})
		}
	}
	return lines
}

// gimyVersionOnlyLabel reports whether an anchor label names a
// quality/language/version （1080P / 4K / HD / TC中字 / 國語版 /
// 正片 / 全集） rather than an episode. Such a label carries no
// episode identity: five lines each labelling the one film
// differently are one episode with five routes, never five
// episodes (Chen 2026-12-24: gimyai《沙丘3》5 線路顯示 5 集）,
// and a series line labelling every episode HD must match the
// other lines by position, not collapse into one entry.
func gimyVersionOnlyLabel(label string) bool {
	compact := strings.ReplaceAll(strings.TrimSpace(label), " ", "")
	if compact == "" {
		return true
	}
	if gimyIsDateKey(gimyEpisodeKey(compact)) {
		return false
	}
	if ikanbotQualityOnlyLabel(compact) {
		return true
	}
	lower := strings.ToLower(compact)
	// Quality tails glued to a version word: TC1080P, HD中字,
	// 1080P中字, 4K國語…
	trimmed := regexp.MustCompile(
		`(?i)(?:4320|2160|1440|1080|720|576|540|480|360|240)p|4k|8k|fhd|uhd|hd|sd|v[0-9]+$`).
		ReplaceAllString(lower, "")
	for _, word := range []string{
		"tc", "sc", "中字", "字幕", "國語", "国语", "粵語", "粤语",
		"英語", "英语", "英文", "日語", "日语", "韓語", "韩语",
		"台語", "台语", "雙語", "双语", "原聲", "原声", "配音",
		"正片", "全集", "高清", "超清", "藍光", "蓝光", "標清", "标清",
		"完整版", "完結版", "完结版", "版",
	} {
		trimmed = strings.ReplaceAll(trimmed, word, "")
	}
	return strings.Trim(trimmed, "-_·:：()（）【】[]") == ""
}

// gimyRegroupLinesBySID rebuilds the line grouping from the
// sid index in each play address. The DOM grouping is only a
// hint: a template that flattens every line's anchors into one
// .episodes-route box (or the no-box fallback harvest) made
// five nid=1 film routes read as five episodes of one line,
// and a box per episode would do the reverse. Episodes whose
// address carries no sid keep their DOM box as their line.
func gimyRegroupLinesBySID(lines []gimyLine) []gimyLine {
	hasSID := false
	for _, line := range lines {
		for _, episode := range line.episodes {
			if episode.sid > 0 {
				hasSID = true
			}
		}
	}
	if !hasSID {
		return lines
	}
	type group struct {
		line    gimyLine
		seenURL map[string]bool
		// suspectAll tracks whether every box contributing to
		// this sid was a suspect （…線路） box.
		suspectAll bool
	}
	var order []int
	groups := map[int]*group{}
	for boxIndex, line := range lines {
		for _, episode := range line.episodes {
			key := episode.sid
			if key <= 0 {
				// No structural index: the DOM box is the line.
				key = -(boxIndex + 1)
			}
			current, ok := groups[key]
			if !ok {
				current = &group{
					line:       gimyLine{label: line.label},
					seenURL:    map[string]bool{},
					suspectAll: true,
				}
				groups[key] = current
				order = append(order, key)
			}
			if !line.suspect {
				current.suspectAll = false
			}
			if current.line.label == "" || current.line.label == "播放" {
				if line.label != "" {
					current.line.label = line.label
				}
			}
			if current.seenURL[episode.url] {
				continue
			}
			current.seenURL[episode.url] = true
			current.line.episodes = append(current.line.episodes, episode)
		}
	}
	regrouped := make([]gimyLine, 0, len(order))
	for _, key := range order {
		current := groups[key]
		current.line.suspect = current.suspectAll && key > 0 &&
			(strings.Contains(current.line.label, "線路") ||
				strings.Contains(current.line.label, "线路"))
		if len(current.line.episodes) > 0 {
			regrouped = append(regrouped, current.line)
		}
	}
	return regrouped
}

// gimyChapters builds the episode list from direct lines: the
// most complete line is canonical (清晰雲 counts its own way and
// often refuses, so it only decides when it is the only line),
// other lines become playback variants of the same episode, and
// date-named shows union every line's dates oldest-first.
// Lines are fallback routes, never extra episodes: the grouping
// comes from the sid index in the play addresses
// (gimyRegroupLinesBySID), episode identity from the label
// (date / explicit number / name), and quality/version labels
// match across lines by nid/position instead of posing as
// distinct episodes.
//
// canonicalOnly （楓林網, Chen 2026-12-22 《來自遠方》共14集 vs
// 分組12集）: the episode list is exactly the most complete
// single line. Episodes only a side line carries do not extend
// the list — the union made the detail count disagree with the
// visible group and exposed the side lines as a manual 播放線路
// picker instead of automatic fallback. Side lines still ride
// as same-episode variants for resolve/open/stall switching.
func gimyChapters(source, id string, lines []gimyLine, pageURL string, canonicalOnly bool) []Chapter {
	lines = gimyRegroupLinesBySID(lines)
	if len(lines) == 0 {
		return nil
	}
	ordered := append([]gimyLine(nil), lines...)
	sort.SliceStable(ordered, func(i, j int) bool {
		// Suspect （…線路） lines sort after every direct line:
		// they are fallback routes, never the canonical list
		// while a direct line exists.
		if ordered[i].suspect != ordered[j].suspect {
			return ordered[j].suspect
		}
		iClear := strings.Contains(ordered[i].label, "清晰")
		jClear := strings.Contains(ordered[j].label, "清晰")
		if iClear != jClear {
			return jClear
		}
		return len(ordered[i].episodes) > len(ordered[j].episodes)
	})
	primary := ordered[0]
	// A film: every line holds a single entry for the same
	// episode. The nid index decides when present (five lines
	// at nid=1 are one 正片 however their anchors are labelled
	// — HD / 1080P / TC中字 / 第1集）; differing nids are
	// different episodes that happen to sit on different
	// lines, never one film. Without nid evidence the label
	// rule applies as before.
	single := true
	singleNID := 0
	for _, line := range ordered {
		if len(line.episodes) != 1 {
			single = false
			break
		}
		episode := line.episodes[0]
		if episode.nid > 0 {
			if singleNID == 0 {
				singleNID = episode.nid
			} else if episode.nid != singleNID {
				single = false
				break
			}
			continue
		}
		if gimyIsDateKey(episode.key) ||
			(!gimyVersionOnlyLabel(episode.label) &&
				generalNewEpisodeNumber(episode.label) > 1) {
			single = false
			break
		}
	}
	// Distinct version-only labels （英語 / TC中字v2, Chen
	// 2026-12-24 《沙丘3》共2集） are language/subtitle versions
	// of one film, however the site indexes them (same line
	// nid 1/2 included): the language metadata label is not an
	// episode. A series labelling every episode the same (HD,
	// HD, HD) repeats one label and stays episodes.
	if !single {
		seenLabels := map[string]bool{}
		versionFilm := true
		total := 0
		for _, line := range ordered {
			for _, episode := range line.episodes {
				total++
				label := strings.ReplaceAll(strings.TrimSpace(episode.label), " ", "")
				if label == "" || !gimyVersionOnlyLabel(label) || seenLabels[label] {
					versionFilm = false
				}
				seenLabels[label] = true
			}
		}
		if versionFilm && total >= 2 && total <= 6 {
			single = true
		}
	}
	type entry struct {
		label    string
		lineName string
		url      string
		variants []string
		key      string
		// number is the explicit episode number, or the
		// nid/position for version-labelled entries; 0 for
		// date/named entries.
		number int
		nid    int
	}
	var entries []*entry
	if single {
		var variants []string
		for _, line := range ordered {
			for _, episode := range line.episodes {
				if episode.url != primary.episodes[0].url &&
					!generalNewVariantKnown(variants, episode.url) {
					variants = append(variants,
						generalNewVariant(line.label, episode.url))
				}
			}
		}
		entries = append(entries, &entry{
			label: "正片", lineName: primary.label,
			url: primary.episodes[0].url, variants: variants,
		})
	} else {
		dated := 0
		for _, episode := range primary.episodes {
			if gimyIsDateKey(episode.key) {
				dated++
			}
		}
		byDate := dated*2 > len(primary.episodes)
		byKey := map[string]*entry{}
		// entryKey is the identity one anchor claims: its date,
		// its explicit number (with 上/下/特輯 suffix), its name,
		// or — for a quality/version label, which names no
		// episode — its nid/position within its line.
		entryKey := func(episode gimyEpisode, position int) (string, int) {
			if gimyIsDateKey(episode.key) {
				return episode.key, 0
			}
			if gimyVersionOnlyLabel(episode.label) {
				number := episode.nid
				if number <= 0 {
					number = position + 1
				}
				return "pos:" + strconv.Itoa(number), number
			}
			if number := generalNewEpisodeNumber(episode.label); number > 0 &&
				episode.key != "" {
				// episode.key is the number, or number+suffix
				// for 上/下/特輯 parts.
				return episode.key, number
			}
			return episode.key, 0
		}
		findEntry := func(episode gimyEpisode, position int) *entry {
			key, number := entryKey(episode, position)
			if existing, ok := byKey[key]; ok {
				return existing
			}
			if gimyVersionOnlyLabel(episode.label) {
				// A version-labelled anchor matches the entry
				// at its nid/position, whatever that entry's
				// own label calls it （第03集 on the primary
				// line, HD on this one).
				for _, existing := range entries {
					if episode.nid > 0 && existing.nid == episode.nid {
						return existing
					}
					if number > 0 && existing.number == number &&
						!gimyIsDateKey(existing.key) {
						return existing
					}
				}
				if position < len(entries) && !byDate {
					return entries[position]
				}
				return nil
			}
			if number > 0 {
				// An explicitly numbered anchor matches a
				// version-labelled primary entry at that
				// position (primary labels every episode HD,
				// this line numbers them).
				if existing, ok := byKey["pos:"+strconv.Itoa(number)]; ok {
					return existing
				}
			}
			return nil
		}
		addVariant := func(target *entry, lineLabel, address string) {
			if address != target.url &&
				!generalNewVariantKnown(target.variants, address) {
				target.variants = append(target.variants,
					generalNewVariant(lineLabel, address))
			}
		}
		for lineIndex, line := range ordered {
			for position, episode := range line.episodes {
				if line.suspect && !primary.suspect {
					// Variant-only: a suspect line never extends
					// the episode list (its extra entries may be
					// parser codes), it only backs up an episode
					// a direct line already lists.
					if target := findEntry(episode, position); target != nil {
						addVariant(target, line.label, episode.url)
					}
					continue
				}
				if canonicalOnly && lineIndex > 0 {
					if target := findEntry(episode, position); target != nil {
						addVariant(target, line.label, episode.url)
						continue
					}
					// Side-line-only episode: not part of the
					// canonical single-line list. An unnumbered
					// single entry （高清/HD, the whole work on
					// one line) is not an episode either, but it
					// is a same-work fallback route: attach it
					// to the first canonical episode so automatic
					// switching can still reach it (live
					// 2026-12-22: that HD line was the only one
					// whose segment fetched).
					if len(line.episodes) == 1 &&
						gimyVersionOnlyLabel(episode.label) &&
						len(entries) > 0 {
						addVariant(entries[0], line.label, episode.url)
					}
					continue
				}
				if byDate && !gimyIsDateKey(episode.key) &&
					line.label != primary.label {
					// Non-date extras on side lines are not
					// episodes of a date-named show.
					continue
				}
				if target := findEntry(episode, position); target != nil {
					addVariant(target, line.label, episode.url)
					continue
				}
				key, number := entryKey(episode, position)
				created := &entry{
					label: episode.label, lineName: line.label,
					url: episode.url, key: key,
					number: number, nid: episode.nid,
				}
				entries = append(entries, created)
				if _, ok := byKey[key]; !ok {
					byKey[key] = created
				}
			}
		}
		if byDate {
			sort.SliceStable(entries, func(i, j int) bool {
				iDate, jDate := gimyIsDateKey(entries[i].key), gimyIsDateKey(entries[j].key)
				if iDate != jDate {
					return jDate
				}
				return entries[i].key < entries[j].key
			})
		} else {
			// A side line can carry an episode the primary line
			// lacks (楓林網 lines hold 38/36/12/9 episodes of one
			// show); union extras belong at their episode number,
			// not appended after the finale. Named/date extras
			// keep display order instead.
			numbered := len(entries) > 0
			for _, item := range entries {
				if item.number <= 0 {
					numbered = false
					break
				}
			}
			if numbered {
				sort.SliceStable(entries, func(i, j int) bool {
					return entries[i].number < entries[j].number
				})
			}
		}
	}
	chapters := make([]Chapter, 0, len(entries))
	for index, item := range entries {
		order := index + 1
		title := item.label
		if title == "" {
			title = "第" + strconv.Itoa(order) + "集"
		}
		chapters = append(chapters, Chapter{
			ID:     providerChapterID(source, id, strconv.Itoa(order)),
			Source: source, Title: truncate(title, 128),
			PlayLine: item.lineName,
			PageURL:  item.url, Referer: pageURL,
			VideoURL:         "adult-page://" + item.url,
			CurrentEpisode:   rawEpisode(order),
			PlaybackVariants: item.variants,
		})
	}
	return chapters
}

// parseGimyDetail parses h1.detail__title / .detail__poster /
// .detail__meta / [data-desc] with generic fallbacks, so a
// template drift degrades to the shared MacCMS parsing instead
// of a garbage detail.
func parseGimyDetail(id, body, pageURL string) (Drama, []Chapter, error) {
	base := generalNewBaseURL(sourceGimyAI)
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return Drama{}, nil, errGimyDetailShell
	}
	title := ""
	if node := gimyFirstDescendant(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode &&
			providerHTMLClass(node, "detail__title")
	}); node != nil {
		title = adultClean(providerHTMLText(node))
	}
	if generalNewGarbageTitle(title, id) {
		title = extraAdultTitle(body, id)
		title = regexp.MustCompile(
			`(?i)\s*(?:線上看|在线看)?\s*[-|—_]\s*(?:Gimy.*|gimyai.*|劇迷.*)$`).
			ReplaceAllString(title, "")
		title = strings.TrimSpace(strings.TrimSuffix(title, "線上看"))
	}
	if generalNewGarbageTitle(title, id) {
		return Drama{}, nil, errGimyDetailShell
	}
	cover := ""
	var covers []string
	if poster := gimyFirstDescendant(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode &&
			providerHTMLClass(node, "detail__poster")
	}); poster != nil {
		if img := gimyFirstDescendant(poster, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "img"
		}); img != nil {
			covers = append(covers, gimyImgCovers(img)...)
		}
	}
	for _, raw := range []string{
		adultMetaValue(body, "og:image"),
		adultMetaValue(body, "twitter:image"),
	} {
		if address := adultSafeImageURL(base+"/", raw); address != "" &&
			!providerCoverLooksLikePlaceholder(address) {
			covers = append(covers, address)
		}
	}
	covers = nativeUniqueCoverAddresses(covers...)
	if len(covers) > 0 {
		cover = covers[0]
	}
	desc := ""
	if node := providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		if node.Type != htmlnet.ElementNode {
			return false
		}
		for _, attribute := range node.Attr {
			if attribute.Key == "data-desc" {
				return true
			}
		}
		return false
	}); len(node) > 0 {
		desc = adultClean(providerHTMLText(node[0]))
	}
	if desc == "" {
		desc = adultClean(adultMetaValue(body, "description"))
	}
	if desc == "" {
		desc = adultClean(adultMetaValue(body, "og:description"))
	}
	// Category from the breadcrumb genre links, then meta text.
	category := ""
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a" &&
			strings.Contains(providerHTMLAttr(node, "href"), "/genre/")
	}) {
		if m := regexp.MustCompile(`/genre/([0-9]{1,3})(?:[-.]|$)`).
			FindStringSubmatch(providerHTMLAttr(anchor, "href")); len(m) > 1 {
			if parent := gimyTypeParent(m[1]); parent != "" {
				category = parent
				// A subtype breadcrumb （電視劇 > AI短劇） is more
				// specific than its parent; keep scanning.
				if m[1] == "34" || m[1] == "38" {
					break
				}
			}
		}
	}
	// Meta rows: 主演 names ride Tags for the site-cast fallback
	// (TMDB → 豆瓣 → 站方）, 類別/地區/語言 become tags, 狀態 and
	// year feed release metadata.
	var tags []string
	releaseStatus := ""
	onlineDate := ""
	meta := gimyFirstDescendant(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode &&
			providerHTMLClass(node, "detail__meta")
	})
	if meta != nil {
		// Rows are the .k key's parent element, not only direct
		// children of .detail__meta: a template nesting rows in
		// a <dl>/wrapper div hid every meta row (cast included).
		var rows []*htmlnet.Node
		seenRows := map[*htmlnet.Node]bool{}
		for _, keyNode := range providerHTMLNodes(meta, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode &&
				providerHTMLClass(node, "k")
		}) {
			if keyNode.Parent != nil && keyNode.Parent != meta &&
				!seenRows[keyNode.Parent] {
				seenRows[keyNode.Parent] = true
				rows = append(rows, keyNode.Parent)
			}
		}
		for _, row := range rows {
			keyNode := gimyFirstDescendant(row, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode &&
					providerHTMLClass(node, "k")
			})
			if keyNode == nil {
				continue
			}
			key := adultClean(providerHTMLText(keyNode))
			var names []string
			for _, anchor := range providerHTMLNodes(row, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode && node.Data == "a"
			}) {
				if name := adultClean(providerHTMLText(anchor)); name != "" &&
					!containsString(names, name) {
					names = append(names, name)
				}
			}
			value := adultClean(strings.TrimPrefix(
				adultClean(providerHTMLText(row)), key))
			switch {
			case strings.HasPrefix(key, "主演"), strings.HasPrefix(key, "演員"),
				strings.HasPrefix(key, "演员"):
				// Anchored names first; a plain-text 主演 row
				// （主演：甲、乙 with no actor links) is still the
				// site cast — reading only anchors left those
				// details with no 主演陣容 at all (Chen).
				castNames := names
				if len(castNames) == 0 {
					castNames = splitSiteCastNames(
						strings.TrimLeft(value, "：: "))
				}
				if tag := siteCastTag(castNames); tag != "" &&
					!containsString(tags, tag) {
					tags = append(tags, tag)
				}
			case strings.HasPrefix(key, "類別"), strings.HasPrefix(key, "类别"):
				if category == "" {
					category = gimyCardCategory(value)
				}
				for _, name := range names {
					if len(tags) < 8 && !containsString(tags, name) {
						tags = append(tags, name)
					}
				}
				if m := regexp.MustCompile(`\b(?:19|20)[0-9]{2}\b`).
					FindString(value); m != "" {
					onlineDate = m
				}
			case strings.HasPrefix(key, "地區"), strings.HasPrefix(key, "地区"),
				strings.HasPrefix(key, "語言"), strings.HasPrefix(key, "语言"):
				if value != "" && len(tags) < 8 && !containsString(tags, value) {
					tags = append(tags, value)
				}
			case strings.HasPrefix(key, "狀態"), strings.HasPrefix(key, "状态"):
				if strings.Contains(value, "完結") || strings.Contains(value, "完结") {
					releaseStatus = "finished"
				} else if value != "" {
					releaseStatus = "ongoing"
				}
			}
		}
	}
	// No meta cast row parsed (template drift): the shared
	// plain 主演 row extraction still applies, like ppnix.
	hasCast := false
	for _, tag := range tags {
		if strings.HasPrefix(tag, "主演") {
			hasCast = true
		}
	}
	if !hasCast {
		if tag := generalNewSiteCastTag(sourceGimyAI, body); tag != "" {
			tags = append(tags, tag)
		}
	}
	chapters := gimyChapters(sourceGimyAI, id, parseGimyLines(document, id, pageURL), pageURL, false)
	if len(chapters) == 0 {
		// Template drift: shared MacCMS play-link parsing.
		chapters = parseGeneralNewChapters(sourceGimyAI, id, body, pageURL)
	}
	drama := Drama{
		ID: providerDramaID(sourceGimyAI, id), Source: sourceGimyAI,
		SourceID: id,
		Title:    truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(desc, 12000), Intro: truncate(desc, 12000),
		Cover: cover, CoverURL: cover,
		CoverCandidates: nativeCoverBackupAddresses(covers),
		ChannelName:     generalNewName(sourceGimyAI),
		CategoryName:    category, TypeName: category,
		Tags: tags, ReleaseStatus: releaseStatus, OnlineDate: onlineDate,
	}
	drama.TotalEpisode = len(chapters)
	drama.EpisodeCount = len(chapters)
	drama.EpisodesVerified = len(chapters) > 1
	return drama, chapters, nil
}

var errGimyDetailShell = &gimyDetailShellError{}

type gimyDetailShellError struct{}

func (*gimyDetailShellError) Error() string {
	return "詳情頁沒有可辨識的作品資訊"
}

// gimyPlayerConfig extracts player_aaaa.url/encrypt from a play
// page. Every occurrence is tried: a template may mention
// player_aaaa (a guard, a comment, an empty stub) before the real
// assignment, and reading only the first occurrence made those
// titles unplayable while others worked. The object may be JSON
// or a JS literal (single quotes, unquoted keys) depending on the
// line's player template, so a field-level fallback reads
// url/encrypt out of the same object text.
func gimyPlayerConfig(body string) (rawURL string, encrypt int, found bool) {
	for offset := 0; offset < len(body); {
		index := strings.Index(body[offset:], "player_aaaa")
		if index < 0 {
			return "", 0, found
		}
		text := body[offset+index:]
		offset += index + len("player_aaaa")
		open := strings.Index(text, "{")
		if open < 0 || open > 200 {
			continue
		}
		object := gimyBalancedObject(text[open:])
		if object == "" {
			continue
		}
		var config struct {
			URL     string `json:"url"`
			Encrypt any    `json:"encrypt"`
		}
		if err := json.Unmarshal([]byte(object), &config); err == nil &&
			strings.TrimSpace(config.URL) != "" {
			encrypt = 0
			switch value := config.Encrypt.(type) {
			case float64:
				encrypt = int(value)
			case string:
				encrypt, _ = strconv.Atoi(strings.TrimSpace(value))
			}
			return strings.TrimSpace(config.URL), encrypt, true
		}
		if m := gimyPlayerURLFieldPattern.FindStringSubmatch(object); len(m) > 2 {
			raw := firstNonEmpty(m[1], m[2])
			raw = strings.ReplaceAll(raw, `\/`, "/")
			encrypt = 0
			if e := gimyPlayerEncryptFieldPattern.FindStringSubmatch(object); len(e) > 1 {
				encrypt, _ = strconv.Atoi(e[1])
			}
			if strings.TrimSpace(raw) != "" {
				return strings.TrimSpace(raw), encrypt, true
			}
		}
		found = true
	}
	return "", 0, found
}

var (
	// "url":"..." / 'url':'...' / url:"..." inside the
	// player_aaaa object only (never url_next: the field name
	// must end at the quote/colon, so url_next cannot match).
	gimyPlayerURLFieldPattern = regexp.MustCompile(
		`(?i)["']?url["']?\s*:\s*(?:"((?:\\.|[^"\\])*)"|'((?:\\.|[^'\\])*)')`)
	gimyPlayerEncryptFieldPattern = regexp.MustCompile(
		`(?i)["']?encrypt["']?\s*:\s*["']?([0-9]+)`)
)

// gimyBalancedObject returns the balanced {...} prefix of text,
// honouring single- and double-quoted strings.
func gimyBalancedObject(text string) string {
	depth := 0
	var quote byte
	escaped := false
	for i := 0; i < len(text); i++ {
		value := text[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if value == '\\' {
				escaped = true
				continue
			}
			if value == quote {
				quote = 0
			}
			continue
		}
		switch value {
		case '"', '\'':
			quote = value
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return text[:i+1]
			}
		}
	}
	return ""
}

// gimyDecodedPlayerURL applies the MacCMS encrypt convention:
// 1 = percent-encoded, 2 = base64 (then percent-encoded);
// decoding a value the site itself publishes is not reversing
// encryption. Percent layers may stack (a percent-encoded
// base64 payload, or a double-encoded address), so unescape is
// repeated while it still changes an encoded-looking value.
func gimyDecodedPlayerURL(raw string, encrypt int) string {
	unescape := func(value string) string {
		for i := 0; i < 3 && strings.Contains(value, "%"); i++ {
			decoded, err := url.QueryUnescape(value)
			if err != nil || decoded == value {
				break
			}
			value = decoded
		}
		return value
	}
	switch encrypt {
	case 1:
		return unescape(raw)
	case 2:
		compact := strings.NewReplacer("-", "+", "_", "/").
			Replace(unescape(raw))
		decoded, err := base64.StdEncoding.DecodeString(compact)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(compact)
		}
		if err != nil {
			return ""
		}
		return unescape(string(decoded))
	}
	return raw
}

func gimyIsDirectStream(resolved string) bool {
	if resolved == "" || !isProviderHTTPMediaURL(resolved) {
		return false
	}
	lower := strings.ToLower(resolved)
	return strings.Contains(lower, ".m3u8") ||
		strings.Contains(lower, ".mp4") ||
		strings.Contains(lower, ".m4v") ||
		strings.Contains(lower, "/m3u8/")
}

// gimyPlayerStreamURL reads the MacCMS player_aaaa config of a
// gimyai play page and returns its direct stream address, or ""
// when the page carries no player_aaaa or its url is not a direct
// stream (a parser code/page). Only player_aaaa.url counts:
// url_next is the NEXT episode's stream and any other m3u8 on the
// page (ads, recommendations) is not this episode — harvesting
// those let a wrong-but-fetchable playlist "succeed" prepare and
// blocked the other lines' fallback (Chen 2026-12-21).
func gimyPlayerStreamURL(body, pageURL string) string {
	raw, encrypt, _ := gimyPlayerConfig(body)
	if raw == "" {
		return ""
	}
	resolved := generalResolveMediaURL(pageURL,
		gimyDecodedPlayerURL(raw, encrypt))
	if !gimyIsDirectStream(resolved) {
		return ""
	}
	return resolved
}

// gimyPlayerEmbedURL returns the site's own player embed address
// when player_aaaa.url is an embed player page rather than a
// direct stream (some lines/categories hand playback to an embed
// host). A parser address — one carrying the work as a url/v
// query code, or a parse/jx path — is never followed: that is
// the 「…線路」 parser route, not this episode's player.
func gimyPlayerEmbedURL(body, pageURL string) string {
	raw, encrypt, _ := gimyPlayerConfig(body)
	if raw == "" {
		return ""
	}
	resolved := generalResolveMediaURL(pageURL,
		gimyDecodedPlayerURL(raw, encrypt))
	if resolved == "" || gimyIsDirectStream(resolved) ||
		!isProviderHTTPMediaURL(resolved) {
		return ""
	}
	parsed, err := url.Parse(resolved)
	if err != nil {
		return ""
	}
	query := parsed.Query()
	if query.Get("url") != "" || query.Get("v") != "" ||
		query.Get("vid") != "" {
		return ""
	}
	lowerPath := strings.ToLower(parsed.Path)
	if strings.Contains(lowerPath, "parse") ||
		strings.Contains(lowerPath, "/jx") ||
		strings.Contains(lowerPath, "jiexi") {
		return ""
	}
	return resolved
}

// gimyPlayerShape classifies a play page for device diagnostics
// (counts/shapes only, no URL or title): direct stream, embed
// player, parser address, config without url, or no config.
// This is the discriminator for Chen's next device log: it says
// which shape each failing line actually served.
func gimyPlayerShape(body, pageURL string) string {
	raw, _, found := gimyPlayerConfig(body)
	switch {
	case !found:
		return "no_config"
	case raw == "":
		return "config_no_url"
	case gimyPlayerStreamURL(body, pageURL) != "":
		return "direct"
	case gimyPlayerEmbedURL(body, pageURL) != "":
		return "embed"
	default:
		return "parser"
	}
}

// gimyHasPlayerConfig reports whether the play page carries a
// player_aaaa config at all. When it does, only its url is this
// episode's stream; generic page harvesting must not substitute
// an unrelated m3u8.
func gimyHasPlayerConfig(body string) bool {
	return strings.Contains(body, "player_aaaa")
}

// gimySeriesTitle is duoduoSeriesTitle plus the bare trailing
// season number gimyai variety/TV titles use （拜託了冰箱2,
// 戀愛兄妹2, 喜人奇妙夜3 — indexed detail pages 2026-12-22),
// which the 第N季 pattern misses, so those seasons never
// appeared. A trailing year-like or multi-digit number is not a
// season, and the base must be a real title.
func gimySeriesTitle(title string) (base string, number int, unit string, ok bool) {
	// Language/version suffixes ride after the season marker on
	// this site （快樂老家第二季粵語）; the anchored 第N季 pattern
	// missed those seasons entirely.
	title = gimyStripTitleSuffix(title)
	if base, number, unit, ok = duoduoSeriesTitle(title); ok {
		return base, number, unit, true
	}
	trimmed := strings.TrimSpace(title)
	runes := []rune(trimmed)
	if len(runes) < 3 {
		return "", 0, "", false
	}
	last := runes[len(runes)-1]
	if last < '2' || last > '9' {
		return "", 0, "", false
	}
	prev := runes[len(runes)-2]
	if prev >= '0' && prev <= '9' {
		return "", 0, "", false
	}
	base = strings.TrimSpace(string(runes[:len(runes)-1]))
	if len([]rune(base)) < 2 {
		return "", 0, "", false
	}
	return base, int(last - '0'), "季", true
}

// parseGimyDetailSeriesCandidates reads the detail page's own
// poster cards (recommendation/同系列 rails) as season
// candidates. Season discovery previously depended only on the
// unproven search shape, so a search failure silently meant no
// season chips; the detail page the user already opened carries
// the sibling links. Classification (exact base title + season
// marker) still happens in fetchGenericSeriesSeasonsMode, so a
// recommendation rail cannot invent a season.
func parseGimyDetailSeriesCandidates(body string) []Drama {
	return parseGimyCardsMode(body, "", true)
}

// gimyTitleSuffixes are language/version tails the site appends
// to a work title （東張西望粵語, 快樂老家第二季粵語, …國語版）.
// They name the same work/season, so identity and season
// classification strip them; anything else stays part of the
// title and a mismatch stays a mismatch.
var gimyTitleSuffixes = []string{
	"粵語版", "粤语版", "國語版", "国语版", "普通話版", "普通话版",
	"粵語", "粤语", "國語", "国语", "普通話", "普通话",
	"中字版", "字幕版", "完整版", "完結版", "完结版", "高清版",
	"中字", "字幕", "線上看", "在线看",
}

func gimyStripTitleSuffix(title string) string {
	title = strings.TrimSpace(title)
	for {
		trimmed := regexp.MustCompile(`[（(](?:19|20)[0-9]{2}[）)]$`).
			ReplaceAllString(title, "")
		trimmed = strings.TrimSpace(strings.Trim(trimmed, "（）()【】[]"))
		changed := trimmed != title
		title = trimmed
		for _, suffix := range gimyTitleSuffixes {
			if strings.HasSuffix(title, suffix) &&
				len([]rune(title)) > len([]rune(suffix))+1 {
				title = strings.TrimSpace(strings.TrimSuffix(title, suffix))
				title = strings.TrimSpace(strings.Trim(title, "（）()【】[]-—_·:："))
				changed = true
				break
			}
		}
		if !changed {
			return title
		}
	}
}

var gimySeasonNumeralPattern = regexp.MustCompile(
	`第\s*([0-9]{1,3}|[零〇一二三四五六七八九十百]+)\s*(季|部)`)

// gimyTitleIdentityKey canonicalizes a title for card↔detail
// identity comparison: simplified/traditional and punctuation
// folded (hongguoSearchText), language/version suffix stripped,
// 第N季 numerals canonicalized （第二季 == 第2季）.
func gimyTitleIdentityKey(title string) string {
	title = gimyStripTitleSuffix(adultClean(title))
	title = gimySeasonNumeralPattern.ReplaceAllStringFunc(title,
		func(match string) string {
			parts := gimySeasonNumeralPattern.FindStringSubmatch(match)
			number := duoduoChineseSeasonNumber(parts[1])
			if number <= 0 {
				return match
			}
			return "第" + strconv.Itoa(number) + parts[2]
		})
	return hongguoSearchText(title)
}

// gimyTitlesMatch reports whether a catalog card title and the
// detail page title name the same work. Chen: a 《快樂老家第二季》
// poster opened 《東張西望》粵語 — the card identity (id/title/
// poster) had spliced in cache, and nothing verified the detail
// against the card, so the wrong work displayed as if correct.
// An empty/garbage side cannot prove a mismatch and passes;
// two real, different titles never match. Slash aliases
// （原名/譯名） match on any segment.
func gimyTitlesMatch(cardTitle, detailTitle string) bool {
	card := gimyTitleIdentityKey(cardTitle)
	detail := gimyTitleIdentityKey(detailTitle)
	if card == "" || detail == "" {
		return true
	}
	if card == detail {
		return true
	}
	// Known alias table: card shows the canonical name （信號2),
	// detail page carries a site alias （第二個訊號/訊號2) — one
	// work (Chen 2027-01-01). Different works still mismatch.
	if knownTitleSameWork(cardTitle, detailTitle) {
		return true
	}
	for _, segment := range strings.FieldsFunc(cardTitle,
		func(r rune) bool { return r == '/' || r == '／' }) {
		if key := gimyTitleIdentityKey(segment); key != "" && key == detail {
			return true
		}
	}
	for _, segment := range strings.FieldsFunc(detailTitle,
		func(r rune) bool { return r == '/' || r == '／' }) {
		if key := gimyTitleIdentityKey(segment); key != "" && key == card {
			return true
		}
	}
	return false
}

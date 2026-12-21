package core

// gimyai劇迷 (https://gimyai.tw/) — general （影視） source added
// 2026-12-21 (Chen request, screenshots). MacCMS site:
//   - lists:  /explore/{typeId}-{area}-{by}------{page}---{year}.html
//     (12 dash segments; area/by/page/year positions verified from
//     indexed site URLs, e.g. /explore/21--hits_week---------2018.html
//     and /explore/21--time_add------1---2018.html)
//   - genre:  /genre/{typeId}.html, detail: /detail/{vodId}.html,
//     play:   /play/{vodId}-{line}-{episode}.html,
//     search: /find/-{keyword}---------{page}---.html (14 segments;
//     indexed shape, e.g. /find/-eb---------1---.html)
//   - detail lines are .route-title + .episodes-route blocks; the
//     direct lines （…雲） embed player_aaaa whose url is the m3u8,
//     while 「…線路」 lines hold parser codes/pages and are never used.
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
		segments[1] = url.PathEscape(query)
		segments[10] = strconv.Itoa(page)
		return []string{base + "/find/" + strings.Join(segments, "-") + ".html"}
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
	// Card status remarks: 更新至第24集 / 更新第24集 / 全12集 /
	// 35集全 / 更新至20261115期 (date-named variety is not a count).
	gimyRemarkCountPattern = regexp.MustCompile(
		`(?:更新至|更新到|更新|全|共)\s*第?\s*([0-9]{1,4})\s*[集話话回]|([0-9]{1,4})\s*集全`)
)

func gimyRemarkEpisodes(remark string) int {
	m := gimyRemarkCountPattern.FindStringSubmatch(remark)
	if len(m) < 3 {
		return 0
	}
	for _, group := range m[1:] {
		if group != "" {
			count, _ := strconv.Atoi(group)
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
				Remark:       truncate(remark, 64),
				TotalEpisode: episodes, EpisodeCount: episodes,
			})
			if len(items) >= 200 {
				break
			}
		}
		return items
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
}

type gimyEpisode struct {
	label string
	url   string
	key   string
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
		return strconv.Itoa(number)
	}
	return compact
}

func gimyNumericKeys(keys []string) bool {
	if len(keys) == 0 {
		return false
	}
	for _, key := range keys {
		if _, err := strconv.Atoi(key); err != nil {
			return false
		}
	}
	return true
}

func gimyIsDateKey(key string) bool {
	return len(key) == 8 && strings.HasPrefix(key, "20") &&
		regexp.MustCompile(`^[0-9]{8}$`).MatchString(key)
}

// parseGimyLines reads .route-title + .episodes-route blocks,
// skipping 「…線路」 parser lines (their entries are codes or
// other platforms' pages, never direct streams).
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
		if strings.Contains(label, "線路") || strings.Contains(label, "线路") {
			continue
		}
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
			episodes = append(episodes, gimyEpisode{
				label: episodeLabel, url: resolved,
				key: gimyEpisodeKey(episodeLabel),
			})
		}
		if len(episodes) > 0 {
			if label == "" {
				label = "播放"
			}
			lines = append(lines, gimyLine{label: label, episodes: episodes})
		}
	}
	return lines
}

// gimyChapters builds the episode list from direct lines: the
// most complete line is canonical (清晰雲 counts its own way and
// often refuses, so it only decides when it is the only line),
// other lines become playback variants of the same episode key,
// and date-named shows union every line's dates oldest-first.
// Lines are fallback routes, never extra episodes.
//
// canonicalOnly （楓林網, Chen 2026-12-22 《來自遠方》共14集 vs
// 分組12集）: the episode list is exactly the most complete
// single line. Episodes only a side line carries do not extend
// the list — the union made the detail count disagree with the
// visible group and exposed the side lines as a manual 播放線路
// picker instead of automatic fallback. Side lines still ride
// as same-episode variants for resolve/open/stall switching.
func gimyChapters(source, id string, lines []gimyLine, pageURL string, canonicalOnly bool) []Chapter {
	if len(lines) == 0 {
		return nil
	}
	ordered := append([]gimyLine(nil), lines...)
	sort.SliceStable(ordered, func(i, j int) bool {
		iClear := strings.Contains(ordered[i].label, "清晰")
		jClear := strings.Contains(ordered[j].label, "清晰")
		if iClear != jClear {
			return jClear
		}
		return len(ordered[i].episodes) > len(ordered[j].episodes)
	})
	primary := ordered[0]
	// A film: every line holds a single unnumbered entry.
	single := true
	for _, line := range ordered {
		if len(line.episodes) != 1 ||
			gimyIsDateKey(line.episodes[0].key) ||
			generalNewEpisodeNumber(line.episodes[0].label) > 1 {
			single = false
			break
		}
	}
	type entry struct {
		label    string
		lineName string
		url      string
		variants []string
	}
	var entries []entry
	if single {
		var variants []string
		for _, line := range ordered[1:] {
			if line.episodes[0].url != primary.episodes[0].url {
				variants = append(variants,
					generalNewVariant(line.label, line.episodes[0].url))
			}
		}
		entries = append(entries, entry{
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
		keys := []string{}
		byKey := map[string]*entry{}
		addKey := func(key string) *entry {
			if existing, ok := byKey[key]; ok {
				return existing
			}
			created := &entry{}
			byKey[key] = created
			keys = append(keys, key)
			return created
		}
		for lineIndex, line := range ordered {
			for _, episode := range line.episodes {
				if canonicalOnly && lineIndex > 0 {
					if _, known := byKey[episode.key]; !known {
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
							generalNewEpisodeNumber(episode.label) == 0 &&
							!gimyIsDateKey(episode.key) && len(keys) > 0 {
							target := byKey[keys[0]]
							if episode.url != target.url &&
								!generalNewVariantKnown(target.variants, episode.url) {
								target.variants = append(target.variants,
									generalNewVariant(line.label, episode.url))
							}
						}
						continue
					}
				}
				if byDate && !gimyIsDateKey(episode.key) &&
					line.label != primary.label {
					// Non-date extras on side lines are not
					// episodes of a date-named show.
					continue
				}
				target := addKey(episode.key)
				if target.url == "" {
					target.label = episode.label
					target.lineName = line.label
					target.url = episode.url
				} else if episode.url != target.url &&
					!generalNewVariantKnown(target.variants, episode.url) {
					target.variants = append(target.variants,
						generalNewVariant(line.label, episode.url))
				}
			}
		}
		if byDate {
			sort.SliceStable(keys, func(i, j int) bool {
				iDate, jDate := gimyIsDateKey(keys[i]), gimyIsDateKey(keys[j])
				if iDate != jDate {
					return jDate
				}
				return keys[i] < keys[j]
			})
		} else if gimyNumericKeys(keys) {
			// A side line can carry an episode the primary line
			// lacks (楓林網 lines hold 38/36/12/9 episodes of one
			// show); union extras belong at their episode number,
			// not appended after the finale.
			sort.SliceStable(keys, func(i, j int) bool {
				left, _ := strconv.Atoi(keys[i])
				right, _ := strconv.Atoi(keys[j])
				return left < right
			})
		}
		for _, key := range keys {
			entries = append(entries, *byKey[key])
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
		var rows []*htmlnet.Node
		for child := meta.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == htmlnet.ElementNode {
				rows = append(rows, child)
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
			case strings.HasPrefix(key, "主演"):
				if len(names) > 0 {
					if len(names) > 12 {
						names = names[:12]
					}
					tags = append(tags, "主演："+strings.Join(cleanCastNames(names), "/"))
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

// gimyPlayerStreamURL reads the MacCMS player_aaaa config of a
// gimyai play page and returns its direct stream address, or ""
// when the page carries no player_aaaa or its url is not a direct
// stream (a parser code/page for a 「…線路」 route, which is never
// used). Only player_aaaa.url counts: url_next is the NEXT
// episode's stream and any other m3u8 on the page (ads,
// recommendations) is not this episode — harvesting those let a
// wrong-but-fetchable playlist "succeed" prepare and blocked the
// other lines' fallback (Chen 2026-12-21: gimyai播放失敗）.
// encrypt follows the MacCMS convention: 1 = percent-encoded,
// 2 = base64 (then percent-encoded); decoding a value the site
// itself publishes is not reversing encryption.
func gimyPlayerStreamURL(body, pageURL string) string {
	index := strings.Index(body, "player_aaaa")
	if index < 0 {
		return ""
	}
	text := body[index:]
	open := strings.Index(text, "{")
	if open < 0 {
		return ""
	}
	depth, inString, escaped, end := 0, false, false, -1
scan:
	for i := open; i < len(text); i++ {
		value := text[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if value == '\\' {
				escaped = true
				continue
			}
			if value == '"' {
				inString = false
			}
			continue
		}
		switch value {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end = i
				break scan
			}
		}
	}
	if end < 0 {
		return ""
	}
	var config struct {
		URL     string `json:"url"`
		Encrypt any    `json:"encrypt"`
	}
	if err := json.Unmarshal([]byte(text[open:end+1]), &config); err != nil {
		return ""
	}
	raw := strings.TrimSpace(config.URL)
	encrypt := 0
	switch value := config.Encrypt.(type) {
	case float64:
		encrypt = int(value)
	case string:
		encrypt, _ = strconv.Atoi(strings.TrimSpace(value))
	}
	switch encrypt {
	case 1:
		if decoded, err := url.QueryUnescape(raw); err == nil {
			raw = decoded
		}
	case 2:
		compact := strings.NewReplacer("-", "+", "_", "/").Replace(raw)
		decoded, err := base64.StdEncoding.DecodeString(compact)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(compact)
		}
		if err != nil {
			return ""
		}
		raw = string(decoded)
		if unescaped, err := url.QueryUnescape(raw); err == nil {
			raw = unescaped
		}
	}
	resolved := generalResolveMediaURL(pageURL, raw)
	if resolved == "" || !isProviderHTTPMediaURL(resolved) {
		return ""
	}
	lower := strings.ToLower(resolved)
	if !strings.Contains(lower, ".m3u8") && !strings.Contains(lower, ".mp4") &&
		!strings.Contains(lower, "/m3u8/") {
		// Parser page/code, not a direct stream.
		return ""
	}
	return resolved
}

// gimyHasPlayerConfig reports whether the play page carries a
// player_aaaa config at all. When it does, only its url is this
// episode's stream; generic page harvesting must not substitute
// an unrelated m3u8.
func gimyHasPlayerConfig(body string) bool {
	return strings.Contains(body, "player_aaaa")
}

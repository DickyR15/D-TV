package core

// 楓林網 (https://8maple.st/) — general （影視） source added
// 2026-12-21 (Chen request). MacCMS (mytheme) site, probed live
// from the build VM the same day (site answers 200 here):
//   - nav: 電視劇 / 電影 / 綜藝 / 動漫 / 倫理片. 倫理片 is NOT a
//     chip: it is adult content and this is a general source, so
//     it is excluded entirely (Chen to confirm). 首頁/最近更新
//     are not categories; the host 全部 chip is the home aggregate.
//   - lists: /filter/{type}-{area}-{by}-{class}-{lang}-{letter}
//     ---{page}---{year}.html (12 segments; positions verified
//     from the site's own filter/pager links, combined filters
//     verified live). Subtype slugs （陸劇=cn, 劇情片=drama, …)
//     ride segment 0 like the site.
//   - detail: /video/{code}.html; play pages live on
//     play.8maple.st/play/{code}-{line}-{episode}.html and carry
//     player_aaaa encrypt=0 with a direct m3u8 url.
//   - search: /search/-{keyword}---------{page}---.html
//     (14 segments, keyword at 1, page at 10).
//
// Evidence level: catalog/detail/search/filter shapes and one
// line's stream (master + variant playlist + TS segment, real
// 0x47 sync bytes) verified live from the VM 2026-12-21. Some
// lines refuse this egress (region-denied / 404), so playback
// resolves every line up front and falls back across lines like
// gimyai; Chen's device verification is still the ground truth
// before this source counts as playable. Nothing bypasses a
// verification wall or paywall.

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	htmlnet "golang.org/x/net/html"
)

// mapleCategories mirrors the site navigation order. 倫理片
// (the fifth nav entry) is deliberately absent: adult content
// must not ride a general source.
func mapleCategories() []nativeCategory {
	return []nativeCategory{
		{ID: "tv", Name: "電視劇"},
		{ID: "movie", Name: "電影"},
		{ID: "show", Name: "綜藝"},
		{ID: "anime", Name: "動漫"},
	}
}

// 類型 filter options per category: the site's subtype slugs in
// display order (probed 2026-12-21 from each /type/ page).
// 動畫片 displays as 動漫片 (Chen: 顯示動漫，不顯示動畫）.
var mapleTypes = map[string][][2]string{
	"tv": {
		{"cn", "陸劇"}, {"kr", "韓劇"}, {"us", "美劇"}, {"tw", "台劇"},
		{"jp", "日劇"}, {"hk", "港劇"}, {"taidrama", "泰劇"},
		{"etc", "海外劇"},
	},
	"movie": {
		{"drama", "劇情片"}, {"action", "動作片"},
		{"sciencefiction", "科幻片"}, {"comedy", "喜劇片"},
		{"love", "愛情片"}, {"war", "戰爭片"}, {"horror", "恐怖片"},
		{"cartoon", "動漫片"}, {"documentary", "紀錄片"},
	},
	"show": {
		{"jpkrtvshow", "日韓綜藝"}, {"cntvshow", "大陸綜藝"},
		{"ustvshow", "歐美綜藝"}, {"twhktvshow", "台港綜藝"},
	},
	"anime": {
		{"jpkranime", "日韓動漫"}, {"cnanime", "國產動漫"},
		{"usaanime", "歐美動漫"},
	},
}

// 地區 filter values per category, site display order.
var mapleAreas = map[string][]string{
	"tv": {
		"大陸", "韓國", "歐美", "美國", "日本", "臺灣", "香港", "泰國",
		"英國", "新加坡", "法國", "意大利", "其他",
	},
	"movie": {
		"美國", "歐美", "韓國", "大陸", "日本", "臺灣", "香港", "泰國",
		"英國", "新加坡", "法國", "意大利", "其他",
	},
	"show":  {"大陸", "中國大陸", "韓國", "臺灣", "美國", "歐美", "日本", "香港"},
	"anime": {"日本", "美國", "歐美", "大陸", "臺灣", "香港", "韓國"},
}

// 劇情 (genre class) row: 電影 only on the site. The site lists
// 恐怖 twice; deduplicated. Value 動畫 displays as 動漫.
var mapleClasses = [][2]string{
	{"喜劇", "喜劇"}, {"愛情", "愛情"}, {"恐怖", "恐怖"},
	{"動作", "動作"}, {"科幻", "科幻"}, {"劇情", "劇情"},
	{"戰爭", "戰爭"}, {"警匪", "警匪"}, {"犯罪", "犯罪"},
	{"動畫", "動漫"}, {"奇幻", "奇幻"}, {"武俠", "武俠"},
	{"冒險", "冒險"}, {"槍戰", "槍戰"}, {"懸疑", "懸疑"},
	{"驚悚", "驚悚"}, {"經典", "經典"}, {"青春", "青春"},
	{"文藝", "文藝"}, {"微電影", "微電影"}, {"古裝", "古裝"},
	{"歷史", "歷史"}, {"運動", "運動"}, {"農村", "農村"},
	{"兒童", "兒童"}, {"網絡電影", "網絡電影"},
}

// 語言 row: 電視劇/電影 only on the site.
var mapleLangs = map[string][]string{
	"tv":    {"國語", "英語", "粵語", "閩南語", "韓語", "日語", "其它"},
	"movie": {"國語", "英語", "粵語", "閩南語", "韓語", "日語", "法語", "德語", "其它"},
}

func mapleYearGroup(category string) catalogFilterGroup {
	oldest := 2010
	if category == "show" || category == "anime" {
		oldest = 2012
	}
	options := []catalogFilterOption{{ID: "", Name: "全部"}}
	for year := time.Now().Year(); year >= oldest; year-- {
		value := strconv.Itoa(year)
		options = append(options, catalogFilterOption{ID: value, Name: value})
	}
	return catalogFilterGroup{ID: "year", Name: "年份", Options: options}
}

// mapleFilterGroups returns the 排序與篩選 groups for one
// category in the site panel's own row order （類型/劇情/地區/
// 年份/語言/排序； the site's 字母 row is not offered, matching
// the other general sources). "" = 全部 uses the 電視劇 groups,
// the first navigation entry; filtered 全部 loads the 電視劇
// listing, exactly like gimyai.
func mapleFilterGroups(category string) []catalogFilterGroup {
	if category == "" {
		category = "tv"
	}
	groups := []catalogFilterGroup{
		generalNewFilterGroup("type", "類型", mapleTypes[category]...),
	}
	if category == "movie" {
		groups = append(groups,
			generalNewFilterGroup("class", "劇情", mapleClasses...))
	}
	groups = append(groups,
		generalNewFilterGroup("area", "地區",
			generalNewValuePairs(mapleAreas[category])...),
		mapleYearGroup(category),
	)
	if langs := mapleLangs[category]; len(langs) > 0 {
		groups = append(groups,
			generalNewFilterGroup("lang", "語言",
				generalNewValuePairs(langs)...))
	}
	groups = append(groups,
		generalNewFilterGroup("by", "排序",
			[2]string{"time", "時間"},
			[2]string{"hits", "人氣"},
			[2]string{"score", "評分"}),
	)
	return groups
}

// mapleCatalogURLs builds the site's own filter/search
// addresses. Filter values that do not belong to the current
// category (a stored selection from another chip) are ignored
// instead of loading a different category's listing.
func mapleCatalogURLs(page int, category, query string, filters map[string]string) []string {
	base := generalNewBaseURL(sourceMaple)
	query = strings.TrimSpace(query)
	if query != "" {
		segments := make([]string, 14)
		segments[1] = url.PathEscape(query)
		if page > 1 {
			segments[10] = strconv.Itoa(page)
		}
		return []string{
			base + "/search/" + strings.Join(segments, "-") + ".html",
			// The search form's own GET shape as a second try.
			base + "/search/-------------.html?wd=" +
				url.QueryEscape(query) + "&page=" + strconv.Itoa(page),
		}
	}
	effective := category
	if effective == "" {
		effective = "tv"
	}
	typeSlug := effective
	if selected := strings.TrimSpace(filters["type"]); selected != "" {
		for _, pair := range mapleTypes[effective] {
			if pair[0] == selected {
				typeSlug = selected
				break
			}
		}
	}
	area := strings.TrimSpace(filters["area"])
	if area != "" && !containsString(mapleAreas[effective], area) {
		area = ""
	}
	class := ""
	if effective == "movie" {
		if selected := strings.TrimSpace(filters["class"]); selected != "" {
			for _, pair := range mapleClasses {
				if pair[0] == selected {
					class = selected
					break
				}
			}
		}
	}
	lang := strings.TrimSpace(filters["lang"])
	if lang != "" && !containsString(mapleLangs[effective], lang) {
		lang = ""
	}
	by := strings.TrimSpace(filters["by"])
	switch by {
	case "time", "hits", "score":
	default:
		by = ""
	}
	year := strings.TrimSpace(filters["year"])
	if year != "" {
		if value, err := strconv.Atoi(year); err != nil ||
			value < 1900 || value > time.Now().Year() {
			year = ""
		}
	}
	if category == "" && typeSlug == "tv" && area == "" &&
		class == "" && lang == "" && by == "" && year == "" {
		// 全部 with no filter is the site home aggregate; it has
		// no pager, so pagination honestly ends there.
		if page == 1 {
			return []string{base + "/"}
		}
	}
	segments := make([]string, 12)
	segments[0] = typeSlug
	if area != "" {
		segments[1] = url.PathEscape(area)
	}
	segments[2] = by
	if class != "" {
		segments[3] = url.PathEscape(class)
	}
	if lang != "" {
		segments[4] = url.PathEscape(lang)
	}
	if page > 1 {
		segments[8] = strconv.Itoa(page)
	}
	segments[11] = year
	return []string{base + "/filter/" + strings.Join(segments, "-") + ".html"}
}

// mapleHasNextPage reads pagination from the site's own pager
// links, never from a card count.
func mapleHasNextPage(body string, page int) bool {
	next := strconv.Itoa(page + 1)
	for _, pattern := range []string{
		`/(?:filter|search)/[^"'<>\s]*-` + next + `---[^"'<>\s]*\.html`,
		`/type/[a-z]+-` + next + `\.html`,
		`[?&]page=` + next + `(?:[&"'#\s]|$)`,
	} {
		if regexp.MustCompile(pattern).MatchString(body) {
			return true
		}
	}
	return false
}

var (
	mapleDetailHrefPattern = regexp.MustCompile(`^/video/([A-Za-z0-9]{2,16})\.html$`)
	maplePlayHrefPattern   = regexp.MustCompile(
		`^(?:https?:)?//play\.8maple\.st/play/([A-Za-z0-9]{2,16})-([0-9]{1,3})-([0-9]{1,5})\.html$`)
	mapleIDPattern = regexp.MustCompile(`^[A-Za-z0-9]{2,16}$`)
)

// mapleCardCategory maps a subtype word to its chip category.
func mapleCardCategory(text string) string {
	for _, pair := range []struct{ word, category string }{
		{"日韓綜藝", "綜藝"}, {"大陸綜藝", "綜藝"}, {"歐美綜藝", "綜藝"},
		{"台港綜藝", "綜藝"}, {"日韓動漫", "動漫"}, {"國產動漫", "動漫"},
		{"歐美動漫", "動漫"},
		{"陸劇", "電視劇"}, {"韓劇", "電視劇"}, {"美劇", "電視劇"},
		{"台劇", "電視劇"}, {"日劇", "電視劇"}, {"港劇", "電視劇"},
		{"泰劇", "電視劇"}, {"海外劇", "電視劇"},
		{"劇情片", "電影"}, {"動作片", "電影"}, {"科幻片", "電影"},
		{"喜劇片", "電影"}, {"愛情片", "電影"}, {"戰爭片", "電影"},
		{"恐怖片", "電影"}, {"動畫片", "電影"}, {"動漫片", "電影"},
		{"紀錄片", "電影"},
		{"電視劇", "電視劇"}, {"電影", "電影"}, {"綜藝", "綜藝"},
		{"動漫", "動漫"},
	} {
		if strings.Contains(text, pair.word) {
			return pair.category
		}
	}
	return ""
}

// mapleCoverURL resolves a poster address, dropping the
// template's lazyload placeholder (statics/img/load.jpg): a
// placeholder must never be stored as the poster or overwrite
// the real catalog cover on merge (Chen 2026-12-22).
func mapleCoverURL(base, raw string) string {
	cover := adultSafeImageURL(base+"/", raw)
	if cover == "" || providerCoverLooksLikePlaceholder(cover) {
		return ""
	}
	return cover
}

// parseMapleCards parses a.myui-vodlist__thumb cards (title
// attribute, data-original poster, pic-text status). The home
// aggregate's ranking text lists use plain anchors, so they
// never duplicate or garble the section cards. A card chunk
// naming 倫理片 (search can surface it) is dropped: adult
// content must not ride this general source.
func parseMapleCards(body, category string) []Drama {
	base := generalNewBaseURL(sourceMaple)
	requested := generalNewCategoryName(sourceMaple, category)
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var items []Drama
	seen := map[string]bool{}
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a" &&
			providerHTMLClass(node, "myui-vodlist__thumb")
	}) {
		href := strings.TrimSpace(providerHTMLAttr(anchor, "href"))
		parsed, parseErr := url.Parse(href)
		if parseErr != nil {
			continue
		}
		m := mapleDetailHrefPattern.FindStringSubmatch(parsed.Path)
		if len(m) < 2 || seen[m[1]] {
			continue
		}
		id := m[1]
		title := adultClean(providerHTMLAttr(anchor, "title"))
		if generalNewGarbageTitle(title, id) {
			continue
		}
		// Status remark: the pic-text that is not a bare date.
		remark := ""
		for _, span := range providerHTMLNodes(anchor, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode &&
				providerHTMLClass(node, "pic-text")
		}) {
			text := adultClean(providerHTMLText(span))
			if text == "" ||
				regexp.MustCompile(`^[0-9]{4}[-/][0-9]{1,2}[-/][0-9]{1,2}$`).MatchString(text) {
				continue
			}
			remark = text
		}
		cover := mapleCoverURL(base,
			providerHTMLAttr(anchor, "data-original"))
		if cover == "" {
			if style := providerHTMLAttr(anchor, "style"); style != "" {
				if sm := adultCSSImagePattern.FindStringSubmatch(style); len(sm) > 1 {
					cover = mapleCoverURL(base,
						strings.Trim(strings.TrimSpace(sm[1]), `"'`))
				}
			}
		}
		if cover == "" {
			if img := gimyFirstDescendant(anchor, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode && node.Data == "img"
			}); img != nil {
				for _, attr := range []string{"data-original", "data-src", "src"} {
					if cover = mapleCoverURL(base,
						providerHTMLAttr(img, attr)); cover != "" {
						break
					}
				}
			}
		}
		// Card category (and the 倫理片 exclusion) from the
		// enclosing list item's own text.
		cardCategory := requested
		chunk := ""
		for parent, depth := anchor.Parent, 0; parent != nil && depth < 4; parent, depth = parent.Parent, depth+1 {
			if parent.Type == htmlnet.ElementNode && parent.Data == "li" {
				chunk = adultClean(providerHTMLText(parent))
				break
			}
		}
		if strings.Contains(chunk, "倫理") {
			continue
		}
		if cardCategory == "" {
			cardCategory = mapleCardCategory(chunk)
		}
		seen[id] = true
		episodes := gimyRemarkEpisodes(remark)
		items = append(items, Drama{
			ID: providerDramaID(sourceMaple, id), Source: sourceMaple,
			SourceID: id,
			Title:    truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover,
			ChannelName:  generalNewName(sourceMaple),
			CategoryName: cardCategory, TypeName: cardCategory,
			Remark:       truncate(remark, 64),
			TotalEpisode: episodes, EpisodeCount: episodes,
		})
		if len(items) >= 200 {
			break
		}
	}
	return items
}

// parseMapleLines reads the nav-tabs line labels plus their
// #playlist{sid} panes. Every line is a direct player_aaaa
// route on this site (verified live); lines are fallback
// routes, never extra episodes.
func parseMapleLines(document *htmlnet.Node, id, pageURL string) []gimyLine {
	labels := map[string]string{}
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a" &&
			strings.HasPrefix(providerHTMLAttr(node, "href"), "#playlist")
	}) {
		sid := strings.TrimPrefix(providerHTMLAttr(anchor, "href"), "#playlist")
		if label := adultClean(providerHTMLText(anchor)); label != "" {
			labels[sid] = label
		}
	}
	var lines []gimyLine
	for _, pane := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode &&
			providerHTMLClass(node, "tab-pane") &&
			strings.HasPrefix(providerHTMLAttr(node, "id"), "playlist")
	}) {
		sid := strings.TrimPrefix(providerHTMLAttr(pane, "id"), "playlist")
		var episodes []gimyEpisode
		seen := map[string]bool{}
		for _, anchor := range providerHTMLNodes(pane, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "a"
		}) {
			href := strings.TrimSpace(providerHTMLAttr(anchor, "href"))
			m := maplePlayHrefPattern.FindStringSubmatch(href)
			if len(m) < 4 || m[1] != id || m[2] != sid {
				continue
			}
			resolved := generalResolveMediaURL(pageURL, href)
			if resolved == "" || seen[resolved] {
				continue
			}
			seen[resolved] = true
			episodeLabel := adultClean(providerHTMLText(anchor))
			lineIndex, _ := strconv.Atoi(m[2])
			episodeIndex, _ := strconv.Atoi(m[3])
			episodes = append(episodes, gimyEpisode{
				label: episodeLabel, url: resolved,
				key: gimyEpisodeKey(episodeLabel),
				sid: lineIndex, nid: episodeIndex,
			})
		}
		if len(episodes) > 0 {
			label := labels[sid]
			if label == "" {
				label = "播放"
			}
			lines = append(lines, gimyLine{label: label, episodes: episodes})
		}
	}
	return lines
}

var errMapleDetailShell = &mapleDetailShellError{}

type mapleDetailShellError struct{}

func (*mapleDetailShellError) Error() string {
	return "詳情頁沒有可辨識的作品資訊"
}

// parseMapleDetail parses h1.title / myui-content__thumb poster
// / p.data meta rows （分類/地區/年份/主演/導演/簡介/更新）.
func parseMapleDetail(id, body, pageURL string) (Drama, []Chapter, error) {
	base := generalNewBaseURL(sourceMaple)
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return Drama{}, nil, errMapleDetailShell
	}
	title := ""
	if node := gimyFirstDescendant(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "h1" &&
			providerHTMLClass(node, "title")
	}); node != nil {
		title = adultClean(providerHTMLText(node))
	}
	if generalNewGarbageTitle(title, id) {
		title = extraAdultTitle(body, id)
		title = regexp.MustCompile(
			`(?i)\s*(?:線上看|在线看)?\s*[-|—_]\s*(?:.*楓林網.*|8maple.*)$`).
			ReplaceAllString(title, "")
		title = strings.TrimSpace(strings.TrimSuffix(title, "線上看"))
	}
	if generalNewGarbageTitle(title, id) {
		return Drama{}, nil, errMapleDetailShell
	}
	cover := ""
	if thumb := gimyFirstDescendant(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode &&
			providerHTMLClass(node, "myui-content__thumb")
	}); thumb != nil {
		if img := gimyFirstDescendant(thumb, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "img"
		}); img != nil {
			for _, attr := range []string{"data-original", "data-src", "src"} {
				if cover = mapleCoverURL(base,
					providerHTMLAttr(img, attr)); cover != "" {
					break
				}
			}
		}
	}
	var covers []string
	if cover != "" {
		covers = append(covers, cover)
	}
	for _, raw := range []string{
		adultMetaValue(body, "og:image"),
		adultMetaValue(body, "twitter:image"),
	} {
		if address := mapleCoverURL(base, raw); address != "" {
			covers = append(covers, address)
		}
	}
	covers = nativeUniqueCoverAddresses(covers...)
	if len(covers) > 0 {
		cover = covers[0]
	}
	// Meta rows. 主演 names ride Tags for the site-cast fallback
	// (TMDB → 豆瓣 → 站方）; 分類 maps to the chip category;
	// 更新 carries the release status; 年份 the online date.
	category := ""
	desc := ""
	releaseStatus := ""
	onlineDate := ""
	var tags []string
	for _, row := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "p" &&
			providerHTMLClass(node, "data")
	}) {
		// One row can carry several labelled fields （分類/地區/
		// 年份 share a row): walk it in document order, each
		// label span starts a field.
		type field struct {
			names []string
			value string
		}
		fields := map[string]*field{}
		var order []string
		current := ""
		var walk func(node *htmlnet.Node)
		walk = func(node *htmlnet.Node) {
			if node.Type == htmlnet.ElementNode && node.Data == "span" &&
				providerHTMLClass(node, "text-muted") {
				label := strings.TrimSpace(strings.TrimSuffix(
					strings.TrimSuffix(adultClean(providerHTMLText(node)), "："), ":"))
				if label != "" {
					current = label
					if fields[current] == nil {
						fields[current] = &field{}
						order = append(order, current)
					}
				}
				return
			}
			if node.Type == htmlnet.ElementNode && node.Data == "a" &&
				current != "" {
				if name := adultClean(providerHTMLText(node)); name != "" &&
					!containsString(fields[current].names, name) {
					fields[current].names = append(fields[current].names, name)
				}
				return
			}
			if node.Type == htmlnet.TextNode && current != "" {
				fields[current].value += node.Data
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
		walk(row)
		for _, key := range order {
			names := fields[key].names
			value := adultClean(fields[key].value)
			if value == "" && len(names) > 0 {
				value = strings.Join(names, " ")
			}
			switch key {
			case "分類", "分类", "類型", "类型":
				if category == "" && len(names) > 0 {
					category = mapleCardCategory(names[0])
					if category == "" && names[0] == "倫理片" {
						category = "倫理片"
					}
				}
			case "地區", "地区":
				if len(names) > 0 && len(tags) < 8 &&
					!containsString(tags, names[0]) {
					tags = append(tags, names[0])
				}
			case "年份":
				if m := regexp.MustCompile(`\b(?:19|20)[0-9]{2}\b`).
					FindString(value); m != "" {
					onlineDate = m
				}
			case "主演":
				// Anchor names are the verified shape; a plain
				// text row (MacCMS vod_actor rendered without
				// search links) carries the names in the field
				// value instead and must not read as no cast.
				// siteCastTag applies the shared placeholder /
				// length / limit rules the anchor path skipped.
				castNames := names
				if len(castNames) == 0 && value != "" {
					castNames = splitSiteCastNames(value)
				}
				if tag := siteCastTag(castNames); tag != "" &&
					!containsString(tags, tag) {
					tags = append(tags, tag)
				}
			case "簡介", "简介":
				if desc == "" {
					desc = value
				}
			case "更新":
				if strings.Contains(value, "完結") || strings.Contains(value, "完结") {
					releaseStatus = "finished"
				} else if value != "" {
					releaseStatus = "ongoing"
				}
			}
		}
	}
	if desc == "" {
		desc = adultClean(adultMetaValue(body, "description"))
	}
	if desc == "" {
		desc = adultClean(adultMetaValue(body, "og:description"))
	}
	chapters := gimyChapters(sourceMaple, id,
		parseMapleLines(document, id, pageURL), pageURL, true)
	if len(chapters) == 0 {
		// Template drift: shared MacCMS play-link parsing. Its
		// generic anchor path keys on the work id in the href,
		// which the play-host links carry.
		chapters = parseGeneralNewChapters(sourceMaple, id, body, pageURL)
	}
	if len(chapters) > 1 && category == "電影" {
		// A multi-episode work is not a movie (Chen 2026-12-22:
		// 分類電影卻多集）. The site subtype （劇情片…) or the
		// catalog chip it was opened from must not label a
		// series as 電影 beside its episode list.
		category = "電視劇"
	}
	drama := Drama{
		ID: providerDramaID(sourceMaple, id), Source: sourceMaple,
		SourceID: id,
		Title:    truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(desc, 12000), Intro: truncate(desc, 12000),
		Cover: cover, CoverURL: cover,
		CoverCandidates: nativeCoverBackupAddresses(covers),
		ChannelName:     generalNewName(sourceMaple),
		CategoryName:    category, TypeName: category,
		Tags: tags, ReleaseStatus: releaseStatus, OnlineDate: onlineDate,
	}
	drama.TotalEpisode = len(chapters)
	drama.EpisodeCount = len(chapters)
	drama.EpisodesVerified = len(chapters) > 1
	return drama, chapters, nil
}

package core

// 123Kubo 酷播 (https://123kubo.net/) — general （影視） source
// added 2026-12-21 (Chen request). Display name 123Kubo: the
// site's own title branding is 「123Kubo 酷播」 and the bare
// 酷播 name collides with unrelated 酷播365/酷播網 sites.
//
// Evidence level: fixture-tested only. The build VM's egress is
// Cloudflare-challenged by the site (403 "Just a moment...",
// rechecked 2026-12-22 on / and /browse: HTTP 403 challenge
// page, i.e. blocked at the HTTP/verification layer, not DNS or
// TLS), so nothing here was verified against the live site from
// this network. Category paths are Chen's own 2026-12-21 list
// from his device (/browse /short /movie /ai /series /variety
// /anime /doc /browse?g=other, in that order); names 電影/劇集/
// 動漫/AI劇集 come from his screenshot nav and indexed page
// titles, 短劇/綜藝/紀錄片/其他 are the paths' own labels and
// stay device-unverified. Other shapes come from search-indexed
// site pages (crawled 2026-10). Two URL generations coexist:
//   - current frontend: /movie （電影）, /series （電視劇， filters
//     ?area=cn|kr&lang=zh|ko|yue&year=YYYY), /search?wd=…,
//     play /play/{cuid}/{episode} with 選集/換一條線 loaded by
//     JS （光速資源・線路1 etc.) and a 影片介紹 block on the
//     play page itself;
//   - legacy MacCMS routes still indexed with the new branding:
//     /show/{typeId}/area/{地區}/lang/{語言}/year/{年}/by/
//     {hits|score|time}/page/{n}.html, /vod/{id}.html,
//     /play/{id}-{line}-{episode}.html, /type/{id}.html.
// Catalog tries the evidenced current route first for 電影/電視劇
// and the evidenced legacy route first for 綜藝/動漫 (their
// current-frontend paths are unconfirmed; /variety and /anime
// ride as later fallbacks only). A filtered request never falls
// back to a shape that cannot express the filter, so a selection
// cannot silently load the unfiltered listing. Playback resolves
// through the shared general-batch harvest (player m3u8/mp4,
// one iframe layer, other lines as variants); the play page's
// JS-loaded stream was not observable from here, so playback is
// device-unverified. Like ppnix, the source also joins the
// in-app human-verification browse path (lib/supjav_verification
// .dart) because of the Cloudflare wall; nothing bypasses it.

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// kuboCategories mirrors Chen's 2026-12-21 device category paths
// in his order: /browse （全部， the host chip) /short /movie /ai
// /series /variety /anime /doc /browse?g=other. The guessed
// 電影/電視劇/綜藝/動漫 set is gone: /series is 劇集 (indexed page
// title + screenshot nav), and 短劇/AI劇集/紀錄片/其他 are real
// chips now. Subtypes （陸劇/動作片…) live in 排序與篩選， never in
// the chip row; display 動漫， never 動畫.
func kuboCategories() []nativeCategory {
	return []nativeCategory{
		{ID: "short", Name: "短劇"},
		{ID: "movie", Name: "電影"},
		{ID: "ai", Name: "AI劇集"},
		{ID: "series", Name: "劇集"},
		{ID: "variety", Name: "綜藝"},
		{ID: "anime", Name: "動漫"},
		{ID: "doc", Name: "紀錄片"},
		{ID: "other", Name: "其他"},
	}
}

// kuboCategoryPath is the current-frontend listing path Chen
// supplied per category ("" = 全部 = /browse).
func kuboCategoryPath(category string) string {
	switch category {
	case "", "browse":
		return "/browse"
	case "short":
		return "/short"
	case "movie":
		return "/movie"
	case "ai":
		return "/ai"
	case "series":
		return "/series"
	case "variety":
		return "/variety"
	case "anime":
		return "/anime"
	case "doc":
		return "/doc"
	case "other":
		return "/browse?g=other"
	}
	return ""
}

// Legacy MacCMS type ids behind the semantic category ids
// (indexed: /show/1 電影， /show/2 劇集， /show/3 綜藝，
// /show/4 動漫）. 短劇/AI劇集/紀錄片/其他 have no evidenced legacy
// id and never guess one.
func kuboCategoryTypeID(category string) string {
	switch category {
	case "movie":
		return "1"
	case "series":
		return "2"
	case "variety":
		return "3"
	case "anime":
		return "4"
	}
	return ""
}

// 類型 filter options per category, in the site's own filter
// order (legacy panel: 動作片/喜劇片/愛情片/科幻片/恐怖片/劇情片/
// 戰爭片/紀錄片/微電影/動漫片/倫理片）. Only values evidenced in
// indexed site URLs are offered （動作片6/愛情片8/恐怖片10/劇情片11
// legacy ids, 科幻片 as the current genre=scifi slug, 港劇14/
// 日劇16/陸劇21, 日韓動漫33); unevidenced subtype ids/slugs are
// not offered, so a selection can never load a wrong listing
// under a guessed value.
func kuboTypesFor(category string) [][2]string {
	switch category {
	case "movie":
		return [][2]string{
			{"6", "動作片"}, {"8", "愛情片"}, {"scifi", "科幻片"},
			{"10", "恐怖片"}, {"11", "劇情片"},
		}
	case "series":
		return [][2]string{
			{"21", "陸劇"}, {"14", "港劇"}, {"16", "日劇"},
		}
	case "anime":
		return [][2]string{{"33", "日韓動漫"}}
	}
	return nil
}

// 地區 filter values are the site's own legacy panel vocabulary
// （大陸/香港/臺灣/美國/法國/英國/日本/韓國/德國/泰國/加拿大/其他）
// plus 歐美 (current-frontend area button / filter chip).
// 語言 values are the indexed lang vocabulary.
var kuboAreas = []string{
	"大陸", "香港", "臺灣", "美國", "歐美", "日本", "韓國",
	"英國", "法國", "德國", "泰國", "加拿大", "其他",
}

var kuboLanguages = []string{"國語", "粵語", "韓語", "日語", "英語"}

// Current-frontend query codes evidenced in indexed URLs
// (area=cn, area=kr, lang=zh, lang=ko, lang=yue). Values with
// no evidenced code are not mapped: the legacy route carries
// them instead of guessing a code that might filter wrongly.
var kuboAreaCodes = map[string]string{"大陸": "cn", "韓國": "kr"}
var kuboLanguageCodes = map[string]string{
	"國語": "zh", "韓語": "ko", "粵語": "yue",
}

func kuboYearGroup() catalogFilterGroup {
	options := []catalogFilterOption{{ID: "", Name: "全部"}}
	for year := time.Now().Year() + 1; year >= 2000; year-- {
		value := strconv.Itoa(year)
		options = append(options, catalogFilterOption{ID: value, Name: value})
	}
	return catalogFilterGroup{ID: "year", Name: "年份", Options: options}
}

// kuboFilterGroups returns the 排序與篩選 groups for one category.
// Only categories with evidenced filter shapes offer groups
// （電影/劇集 current+legacy, 綜藝/動漫 legacy); 短劇/AI劇集/紀錄片/
// 其他/全部 offer none rather than guessed parameters that could
// load a wrong listing — their site filter rows are
// device-unverified (Cloudflare wall from here).
func kuboFilterGroups(category string) []catalogFilterGroup {
	switch category {
	case "movie", "series", "variety", "anime":
	default:
		return nil
	}
	return []catalogFilterGroup{
		generalNewFilterGroup("type", "類型", kuboTypesFor(category)...),
		generalNewFilterGroup("area", "地區",
			generalNewValuePairs(kuboAreas)...),
		generalNewFilterGroup("lang", "語言",
			generalNewValuePairs(kuboLanguages)...),
		kuboYearGroup(),
		generalNewFilterGroup("by", "排序",
			[2]string{"time", "時間"},
			[2]string{"hits", "人氣"},
			[2]string{"score", "評分"}),
	}
}

// kuboCatalogURLs lists catalog/search addresses, evidenced
// shapes first. Filter values that do not belong to the current
// category (a stored selection from another chip) are ignored
// instead of loading a different category's listing.
func kuboCatalogURLs(page int, category, query string, filters map[string]string) []string {
	base := generalNewBaseURL(sourceKubo)
	query = strings.TrimSpace(query)
	pageText := strconv.Itoa(page)
	if query != "" {
		kw := url.QueryEscape(query)
		urls := []string{base + "/search?wd=" + kw}
		if page > 1 {
			urls = []string{
				base + "/search?wd=" + kw + "&page=" + pageText,
				base + "/search/" + url.PathEscape(query) +
					"/page/" + pageText + ".html",
			}
		}
		return urls
	}
	if kuboCategoryPath(category) == "" {
		category = ""
	}
	area := strings.TrimSpace(filters["area"])
	if area != "" && !containsString(kuboAreas, area) {
		area = ""
	}
	lang := strings.TrimSpace(filters["lang"])
	if lang != "" && !containsString(kuboLanguages, lang) {
		lang = ""
	}
	by := strings.TrimSpace(filters["by"])
	switch by {
	case "hits", "score", "time":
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
	typeID := kuboCategoryTypeID(category)
	typeSelected := false
	genreSlug := ""
	if selected := strings.TrimSpace(filters["type"]); selected != "" {
		for _, pair := range kuboTypesFor(category) {
			if pair[0] == selected {
				if _, err := strconv.Atoi(selected); err == nil {
					typeID = selected
				} else {
					genreSlug = selected
				}
				typeSelected = true
				break
			}
		}
	}
	// Categories without an evidenced filter shape ignore filter
	// selections entirely: the plain Chen path is the listing.
	if kuboFilterGroups(category) == nil {
		area, lang, by, year = "", "", "", ""
		typeSelected, genreSlug = false, ""
		typeID = kuboCategoryTypeID(category)
	}
	filtered := area != "" || lang != "" || by != "" || year != "" ||
		typeSelected

	// Current-frontend route (Chen's paths). It cannot express
	// 類型/排序， and only evidenced area/lang codes ride it; when
	// it cannot express the whole selection it is omitted so the
	// filtered request cannot degrade to an unfiltered listing.
	current := ""
	if (!typeSelected || genreSlug != "") && by == "" &&
		(area == "" || kuboAreaCodes[area] != "") &&
		(lang == "" || kuboLanguageCodes[lang] != "") {
		route := kuboCategoryPath(category)
		params := url.Values{}
		if strings.Contains(route, "?") {
			parts := strings.SplitN(route, "?", 2)
			route = parts[0]
			params, _ = url.ParseQuery(parts[1])
		}
		if genreSlug != "" {
			params.Set("genre", genreSlug)
		}
		if area != "" {
			params.Set("area", kuboAreaCodes[area])
		}
		if lang != "" {
			params.Set("lang", kuboLanguageCodes[lang])
		}
		if year != "" {
			params.Set("year", year)
		}
		if page > 1 {
			params.Set("page", pageText)
		}
		current = base + route
		if encoded := params.Encode(); encoded != "" {
			current += "?" + encoded
		}
	}
	if genreSlug != "" && current != "" {
		return []string{current}
	}
	if !filtered {
		// Plain category listing: Chen's path first, evidenced
		// legacy listing as fallback where one exists.
		urls := []string{current}
		if typeID != "" {
			legacy := base + "/show/" + typeID
			if page > 1 {
				legacy += "/page/" + pageText
			}
			urls = append(urls, legacy+".html")
		}
		return urls
	}
	// Filtered: the legacy /show/{type}/… route expresses every
	// filter; the current route rides first only when it can
	// express the whole selection.
	if typeID == "" {
		if current != "" {
			return []string{current}
		}
		return []string{base + kuboCategoryPath(category)}
	}
	legacy := base + "/show/" + typeID
	if area != "" {
		legacy += "/area/" + url.PathEscape(area)
	}
	if lang != "" {
		legacy += "/lang/" + url.PathEscape(lang)
	}
	if year != "" {
		legacy += "/year/" + year
	}
	if by != "" {
		legacy += "/by/" + by
	}
	if page > 1 {
		legacy += "/page/" + pageText
	}
	legacy += ".html"
	if current != "" {
		return []string{current, legacy}
	}
	return []string{legacy}
}

// kuboHasNextPage reads pagination from the site's own next
// links (legacy /page/{n} segment, current ?page=, 下一頁）,
// never from a card count alone.
func kuboHasNextPage(body string, page int) bool {
	next := strconv.Itoa(page + 1)
	for _, pattern := range []string{
		`/page/` + next + `(?:\.html|/|[?"'#\s]|$)`,
		`[?&]page=` + next + `(?:[&"'#\s]|$)`,
	} {
		if regexp.MustCompile(pattern).MatchString(body) {
			return true
		}
	}
	if regexp.MustCompile(`(?is)<a\b[^>]*\brel\s*=\s*['"]next['"]`).MatchString(body) {
		return true
	}
	return strings.Contains(body, "下一頁") ||
		strings.Contains(body, "下一页")
}

var (
	// Current-frontend work ids are cuid-shaped
	// (cmucxzwve00yppihrsjszd7zl); legacy ids are numeric.
	kuboCuidPattern    = regexp.MustCompile(`^[a-z][a-z0-9]{19,31}$`)
	kuboPlayCuidHref   = regexp.MustCompile(`^/play/([a-z][a-z0-9]{19,31})(?:/[0-9]{1,5})?/?$`)
	kuboDetailCuidHref = regexp.MustCompile(`^/(?:detail|vod)/([a-z][a-z0-9]{19,31})(?:\.html)?/?$`)
	kuboVodHref        = regexp.MustCompile(`^/vod/([0-9]{1,12})\.html$`)
	kuboPlayLegacyHref = regexp.MustCompile(`^/play/([0-9]{1,12})-[0-9]{1,3}-[0-9]{1,5}\.html$`)
)

func validKuboID(id string) bool {
	id = strings.TrimSpace(id)
	return kuboCuidPattern.MatchString(id) ||
		generalNewNumericIDPattern.MatchString(id)
}

// kuboIDFromHref extracts the work identity from a card href
// across both URL generations, or "" for navigation/filter/
// footer links.
func kuboIDFromHref(path string) string {
	for _, pattern := range []*regexp.Regexp{
		kuboPlayCuidHref, kuboDetailCuidHref,
		kuboVodHref, kuboPlayLegacyHref,
	} {
		if m := pattern.FindStringSubmatch(path); len(m) > 1 {
			return m[1]
		}
	}
	return ""
}

func kuboDetailURLs(id string) []string {
	base := generalNewBaseURL(sourceKubo)
	if kuboCuidPattern.MatchString(id) {
		// The play page carries 影片介紹 + 選集 itself.
		return []string{
			base + "/play/" + id + "/1",
			base + "/detail/" + id,
		}
	}
	return []string{
		base + "/vod/" + id + ".html",
		base + "/play/" + id + "-1-1.html",
	}
}

// parseKuboCards parses catalog/search cards: the shared anchor
// extraction (detail/play anchors with poster + title, garbage
// titles dropped) plus a JSON supplement for SPA payloads whose
// cards exist only as /play/{cuid}/{episode} paths near
// title/cover fields.
func parseKuboCards(body, category string) []Drama {
	items := parseGeneralNewCards(sourceKubo, body, category)
	if len(items) >= 200 {
		return items
	}
	base := generalNewBaseURL(sourceKubo)
	requested := generalNewCategoryName(sourceKubo, category)
	seen := map[string]bool{}
	for _, item := range items {
		seen[item.SourceID] = true
	}
	type jsonCard struct {
		id         string
		start, end int
	}
	var cards []jsonCard
	for _, m := range regexp.MustCompile(
		`/play/([a-z][a-z0-9]{19,31})/[0-9]{1,5}`).
		FindAllStringSubmatchIndex(body, -1) {
		cards = append(cards, jsonCard{body[m[2]:m[3]], m[0], m[1]})
	}
	for index, card := range cards {
		if seen[card.id] {
			continue
		}
		start := max(0, card.start-1200)
		end := min(len(body), card.end+1200)
		for _, prev := range cards[:index] {
			if prev.id != card.id && prev.end > start && prev.end <= card.start {
				start = prev.end
			}
		}
		for _, next := range cards[index+1:] {
			if next.id != card.id && next.start < end && next.start >= card.end {
				end = next.start
				break
			}
		}
		title, cover, remark, evidence := generalNewJSONCardFields(
			sourceKubo, body, start, end, card.start, card.end,
			card.id, base)
		title = adultClean(title)
		if generalNewGarbageTitle(title, card.id) {
			continue
		}
		cardCategory := requested
		if cardCategory == "" {
			cardCategory = generalNewChunkCategory(sourceKubo, evidence)
		}
		seen[card.id] = true
		episodes := 0
		if m := generalNewEpisodeCount.FindStringSubmatch(
			adultClean(evidence)); len(m) > 1 {
			episodes, _ = strconv.Atoi(m[1])
		}
		items = append(items, Drama{
			ID: providerDramaID(sourceKubo, card.id), Source: sourceKubo,
			SourceID: card.id,
			Title:    truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover,
			ChannelName:  generalNewName(sourceKubo),
			CategoryName: cardCategory, TypeName: cardCategory,
			Remark:       truncate(adultClean(remark), 64),
			TotalEpisode: episodes, EpisodeCount: episodes,
		})
		if len(items) >= 200 {
			break
		}
	}
	return items
}

// kuboCleanTitle strips the site's detail/play title wrappers:
// 「一斬蒼穹線上看・第 14 集｜123Kubo 酷播」,
// 「擇日飛昇 更新至第16集・陸漫線上看・第 16 集｜123Kubo 酷播」.
func kuboCleanTitle(title string) string {
	title = adultClean(title)
	if index := strings.Index(title, "｜"); index >= 0 {
		title = strings.TrimSpace(title[:index])
	}
	title = regexp.MustCompile(`\s*(?:更新至|更新到|更新)\s*第?\s*[0-9]+\s*[集話话期回].*$`).
		ReplaceAllString(title, "")
	title = regexp.MustCompile(`\s*線上看.*$`).ReplaceAllString(title, "")
	title = regexp.MustCompile(`\s*[-|—_]\s*(?:123Kubo.*|酷播.*|99酷播.*)$`).
		ReplaceAllString(title, "")
	return strings.TrimSpace(title)
}

var (
	kuboPlayAnchorPattern = regexp.MustCompile(
		`^/play/(?:([a-z][a-z0-9]{19,31})/([0-9]{1,5})|([0-9]{1,12})-([0-9]{1,3})-([0-9]{1,5})\.html)$`)
	kuboEpisodeTotalPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bEP\s*[0-9]+\s*/\s*([0-9]{1,5})\b`),
		regexp.MustCompile(`(?:更新至|更新到|更新)\s*第?\s*([0-9]{1,5})\s*[集話话回]`),
		regexp.MustCompile(`全\s*([0-9]{1,5})\s*[集話话回]`),
	}
)

// parseKuboChapters builds the episode list. Play anchors for
// this work group by line (primary = most episodes, other lines
// become playback variants of the same episode, never extra
// episodes). When the play page loads its 選集 by JS and no
// anchors are in the markup, the declared total (EP 14 / 14,
// 更新至14集） synthesizes the evidenced /play/{id}/{episode}
// addresses. A work with no episode evidence is one 正片.
func parseKuboChapters(id, body, pageURL string) []Chapter {
	base := generalNewBaseURL(sourceKubo)
	type link struct {
		line, episode int
		title, url    string
	}
	var links []link
	seenURL := map[string]bool{}
	for _, m := range generalNewAnchorPattern.FindAllStringSubmatchIndex(body, -1) {
		href := strings.TrimSpace(body[m[2]:m[3]])
		parsed, err := url.Parse(href)
		if err != nil {
			continue
		}
		pm := kuboPlayAnchorPattern.FindStringSubmatch(parsed.Path)
		if len(pm) < 6 {
			continue
		}
		line, episode := 1, 0
		if pm[1] != "" {
			if pm[1] != id {
				continue
			}
			episode, _ = strconv.Atoi(pm[2])
			if value := parsed.Query().Get("line"); value != "" {
				if parsedLine, err := strconv.Atoi(value); err == nil &&
					parsedLine > 0 {
					line = parsedLine
				}
			}
		} else {
			if pm[3] != id {
				continue
			}
			line, _ = strconv.Atoi(pm[4])
			episode, _ = strconv.Atoi(pm[5])
		}
		resolved := generalResolveMediaURL(pageURL, href)
		if resolved == "" || seenURL[resolved] || episode < 1 {
			continue
		}
		seenURL[resolved] = true
		chunk := body[m[0]:min(len(body), m[0]+400)]
		label := ""
		if end := strings.Index(strings.ToLower(chunk), "</a>"); end >= 0 {
			label = adultClean(chunk[:end])
		}
		links = append(links, link{line, episode, label, resolved})
	}
	if len(links) == 0 {
		total := 0
		for _, pattern := range kuboEpisodeTotalPatterns {
			if m := pattern.FindStringSubmatch(body); len(m) > 1 {
				total, _ = strconv.Atoi(m[1])
				break
			}
		}
		if total > 1 && total <= 5000 {
			chapters := make([]Chapter, 0, total)
			for episode := 1; episode <= total; episode++ {
				address := base + "/play/" + id + "/" +
					strconv.Itoa(episode)
				if !kuboCuidPattern.MatchString(id) {
					address = base + "/play/" + id + "-1-" +
						strconv.Itoa(episode) + ".html"
				}
				chapters = append(chapters, Chapter{
					ID: providerChapterID(sourceKubo, id,
						strconv.Itoa(episode)),
					Source:  sourceKubo,
					Title:   "第" + strconv.Itoa(episode) + "集",
					PageURL: address, Referer: pageURL,
					VideoURL:       "adult-page://" + address,
					CurrentEpisode: rawEpisode(episode),
				})
			}
			return chapters
		}
		return []Chapter{{
			ID: providerChapterID(sourceKubo, id, "1"), Source: sourceKubo,
			Title: "正片", PageURL: pageURL, Referer: base + "/",
			VideoURL: "adult-page://" + pageURL, CurrentEpisode: rawEpisode(1),
		}}
	}
	lines := map[int][]link{}
	var lineOrder []int
	for _, item := range links {
		if _, ok := lines[item.line]; !ok {
			lineOrder = append(lineOrder, item.line)
		}
		lines[item.line] = append(lines[item.line], item)
	}
	sort.Ints(lineOrder)
	for _, line := range lineOrder {
		sort.SliceStable(lines[line], func(i, j int) bool {
			return lines[line][i].episode < lines[line][j].episode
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
	appendChapter := func(item link, variants []string) {
		order := len(chapters) + 1
		title := item.title
		if title == "" || generalNewEpisodeNumber(title) == 0 &&
			len(lines[primary]) > 1 {
			title = "第" + strconv.Itoa(item.episode) + "集"
		}
		if len(lines[primary]) == 1 && len(chapters) == 0 &&
			(title == "" || generalNewEpisodeNumber(title) <= 1) {
			title = "正片"
		}
		playLine := ""
		if len(lineOrder) > 1 {
			playLine = "線路" + strconv.Itoa(item.line)
		}
		chapters = append(chapters, Chapter{
			ID:     providerChapterID(sourceKubo, id, strconv.Itoa(order)),
			Source: sourceKubo, Title: title, PlayLine: playLine,
			PageURL: item.url, Referer: pageURL,
			VideoURL:         "adult-page://" + item.url,
			CurrentEpisode:   rawEpisode(order),
			PlaybackVariants: variants,
		})
		known[item.url] = true
		for _, variant := range variants {
			known[variant] = true
		}
	}
	for _, item := range lines[primary] {
		var variants []string
		for _, line := range lineOrder {
			if line == primary {
				continue
			}
			for _, other := range lines[line] {
				if other.episode == item.episode &&
					other.url != item.url &&
					!containsString(variants, other.url) {
					variants = append(variants, other.url)
					break
				}
			}
		}
		appendChapter(item, variants)
	}
	for _, line := range lineOrder {
		if line == primary {
			continue
		}
		for _, item := range lines[line] {
			if !known[item.url] {
				appendChapter(item, nil)
			}
		}
	}
	return chapters
}

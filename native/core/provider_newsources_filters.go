package core

// 排序與篩選 subcategory groups for XMOREX and sex8zy (Chen
// 2026-12-21): big categories stay chips （最近更新/無碼/素人 and
// 視頻一到五區）, their site subcategories live in the filter
// panel, never in the chip row and never as work cards.
//
// Audit B (2026-12-22) adds the two restricted sources whose
// panel was missing entirely: 123AV 業餘/無碼 subcategories
// (the same site-nav dropdown entries the merged big-category
// catalog already aggregates; picking one loads only that
// subcategory's listing) and rou's site sort （時間/觀看/點贊 =
// order=createdAt/viewCount/likeCount; createdAt is already the
// production 全部 order, the other two keys are from a public
// rou parser — provisional until Chen's device confirms the
// ordering actually changes). 7MMTV gets no group: its genre
// （影片類別） ids per section and maker listing shapes are not
// evidenced completely enough to offer without inventing
// options, so it keeps the generic local sort only.
//
// sex8zy subcategory MacCMS type ids were verified live
// 2026-12-21 against the sex8zy1.com navigation (each zone lists
// exactly these seven; 小說專區 is excluded per Chen). Labels are
// traditionalized for display, ids unchanged.
//
// XMOREX subcategory names/order are Chen's site screenshots
// （素人： SIRO/LUXU/GANA/PRESTIGE PREMIUM/S-CUTE; 無碼： 無碼流出/
// FC2/HEYZO/一本道/Caribbeancom/Caribbeancompr/10musume/
// Pacopacomama/XXX-AV/人妻斬/無碼頑皮4610/無碼頑皮0930). The build
// network is blocked by the site's verification wall (not
// bypassed), so subcategory listing paths are discovered at
// runtime from the site's own navigation anchors on the user's
// network (same approach as 123AV merged categories), with the
// /videos/<slug> shape the known categories use as fallback.
// Slugs for 人妻斬/無碼頑皮4610/無碼頑皮0930 are fallback guesses
// only; the nav-discovered path wins whenever it can be read, and
// a wrong/empty listing fails formally instead of showing junk.

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type newSourceSubcategory struct {
	key     string   // filter option id; also the fallback /videos/<key> slug
	name    string   // display name (site dropdown label)
	aliases []string // normalized nav-text aliases
}

var xmorexAmateurSubcategories = []newSourceSubcategory{
	{"siro", "SIRO", []string{"siro"}},
	{"luxu", "LUXU", []string{"luxu"}},
	{"gana", "GANA", []string{"gana", "200gana"}},
	{"prestige-premium", "PRESTIGE PREMIUM", []string{"prestigepremium", "prestige"}},
	{"s-cute", "S-CUTE", []string{"s-cute", "scute"}},
}

var xmorexUncensoredSubcategories = []newSourceSubcategory{
	{"uncensored-leak", "無碼流出", []string{"無碼流出", "无码流出"}},
	{"fc2", "FC2", []string{"fc2"}},
	{"heyzo", "HEYZO", []string{"heyzo"}},
	{"1pondo", "一本道", []string{"一本道", "1pondo"}},
	{"caribbeancom", "Caribbeancom", []string{"caribbeancom"}},
	{"caribbeancompr", "Caribbeancompr", []string{"caribbeancompr"}},
	{"10musume", "10musume", []string{"10musume"}},
	{"pacopacomama", "Pacopacomama", []string{"pacopacomama"}},
	{"xxx-av", "XXX-AV", []string{"xxx-av", "xxxav"}},
	{"hitozuma-zan", "人妻斬", []string{"人妻斬", "人妻斩"}},
	{"4610", "無碼頑皮4610", []string{"無碼頑皮4610", "无码顽皮4610", "頑皮4610"}},
	{"0930", "無碼頑皮0930", []string{"無碼頑皮0930", "无码顽皮0930", "頑皮0930"}},
}

// sex8zySubcategories: zone type id -> its seven subcategory
// (type id, traditional display name) pairs in site order.
var sex8zySubcategories = map[string][][2]string{
	"1": {
		{"54", "日韓無碼"}, {"55", "國產主播"}, {"57", "日韓精品"},
		{"58", "歐美勁爆"}, {"60", "自拍偷拍"}, {"61", "倫理影片"},
		{"114", "成人黃劇"},
	},
	"69": {
		{"70", "巨乳尤物"}, {"71", "顏射系列"}, {"72", "口交視頻"},
		{"73", "自慰系列"}, {"74", "教師學生"}, {"75", "群P換妻"},
		{"76", "AI換臉"},
	},
	"56": {
		{"62", "中文字幕"}, {"63", "人妻系列"}, {"64", "制服誘惑"},
		{"65", "強姦亂倫"}, {"66", "AV明星"}, {"68", "SM重味"},
		{"78", "AV解說"},
	},
	"79": {
		{"80", "吃瓜黑料"}, {"81", "酒店探花"}, {"82", "直播裸聊"},
		{"83", "反差母狗"}, {"84", "顏值正義"}, {"85", "熟女少婦"},
		{"89", "國產傳媒"},
	},
	"90": {
		{"91", "野戰車震"}, {"92", "SM調教"}, {"93", "家庭亂倫"},
		{"94", "百合女同"}, {"95", "學生空姐"}, {"96", "擼管必看"},
		{"97", "偷情少婦"},
	},
}

func newSourceFilterGroup(id, name string, pairs ...[2]string) catalogFilterGroup {
	options := []catalogFilterOption{{ID: "", Name: "全部"}}
	for _, pair := range pairs {
		options = append(options, catalogFilterOption{ID: pair[0], Name: pair[1]})
	}
	return catalogFilterGroup{ID: id, Name: name, Options: options}
}

func xmorexSubcategoryPairs(subs []newSourceSubcategory) [][2]string {
	pairs := make([][2]string, 0, len(subs))
	for _, sub := range subs {
		pairs = append(pairs, [2]string{sub.key, sub.name})
	}
	return pairs
}

func av123SubcategoryPairs(subs []av123Subcategory) [][2]string {
	pairs := make([][2]string, 0, len(subs))
	for _, sub := range subs {
		pairs = append(pairs, [2]string{sub.slug, sub.name})
	}
	return pairs
}

// newSourceFilterGroups returns the 排序與篩選 groups for one
// category. XMOREX: the selected big category's subcategories
// （最近更新 offers both groups, since it is the landing catalog).
// sex8zy: the selected zone's seven subcategories; 全部 offers
// every zone's group so a subcategory can be picked directly.
// 123AV: 業餘/無碼 subcategories under their big category, both
// under 全部； other chips offer none, so a panel pick can never
// be silently ignored by a catalog it does not apply to.
// rou: the site sort on every chip （全部 and each tag listing
// take the same order parameter).
func newSourceFilterGroups(source, category string) []catalogFilterGroup {
	switch canonicalProviderSource(source) {
	case sourceShise:
		// Mains' subcategory groups in Chen's order; a
		// main chip offers only its own group, 全部 every
		// group (provider_shise.go).
		return shiseFilterGroups(category)
	case sourceAV123:
		amateur := newSourceFilterGroup("amateur-sub", "業餘子分類",
			av123SubcategoryPairs(av123AmateurSubcategories)...)
		uncensored := newSourceFilterGroup("uncensored-sub", "無碼子分類",
			av123SubcategoryPairs(av123UncensoredSubcategories)...)
		switch normalizeAV123Category(category) {
		case "amateur":
			return []catalogFilterGroup{amateur}
		case "uncensored":
			return []catalogFilterGroup{uncensored}
		case "":
			return []catalogFilterGroup{amateur, uncensored}
		}
		return nil
	case sourceRou:
		// Site sort tabs 時間/觀看/點贊 (order=createdAt/
		// viewCount/likeCount): 排序與篩選 options, never
		// chips. 時間 is the default order （全部 already
		// loads order=createdAt in production).
		return []catalogFilterGroup{
			{ID: "sort", Name: "排序", Options: []catalogFilterOption{
				{ID: "", Name: "時間"},
				{ID: "viewCount", Name: "觀看"},
				{ID: "likeCount", Name: "點贊"},
			}},
		}
	case sourceXMOREX:
		amateur := newSourceFilterGroup("amateur-sub", "素人子分類",
			xmorexSubcategoryPairs(xmorexAmateurSubcategories)...)
		uncensored := newSourceFilterGroup("uncensored-sub", "無碼子分類",
			xmorexSubcategoryPairs(xmorexUncensoredSubcategories)...)
		// Site sort tabs on every listing （最近更新 is the
		// default order; 正在觀看/最多觀看/最受歡迎/最長 are
		// ?o=bw|mv|tf|lg, verified 2026-12-21): 排序與篩選
		// options, never chips. 全部 = 最近更新 default.
		sortGroup := catalogFilterGroup{ID: "sort", Name: "排序", Options: []catalogFilterOption{
			{ID: "", Name: "最近更新"},
			{ID: "bw", Name: "正在觀看"},
			{ID: "mv", Name: "最多觀看"},
			{ID: "tf", Name: "最受歡迎"},
			{ID: "lg", Name: "最長"},
		}}
		switch normalizeXMOREXCategory(category) {
		case "amateur":
			return []catalogFilterGroup{sortGroup, amateur}
		case "uncensored":
			return []catalogFilterGroup{sortGroup, uncensored}
		default:
			return []catalogFilterGroup{sortGroup, uncensored, amateur}
		}
	case sourceSex8zy:
		zone := normalizeSex8zyCategory(category)
		if subs, ok := sex8zySubcategories[zone]; ok {
			return []catalogFilterGroup{
				newSourceFilterGroup("sub-"+zone, "子分類", subs...),
			}
		}
		groups := []catalogFilterGroup{}
		for _, item := range newSourceCategories(sourceSex8zy) {
			groups = append(groups, newSourceFilterGroup(
				"sub-"+item.ID, item.Name+"子分類",
				sex8zySubcategories[item.ID]...))
		}
		return groups
	}
	return nil
}

// validNewSourceFilters accepts only selections the panel itself
// offers for some category of the source; anything else never
// reaches a URL.
func validNewSourceFilters(source string, filters map[string]string) bool {
	if len(filters) > 4 {
		return false
	}
	if len(filters) == 0 {
		return true
	}
	if canonicalProviderSource(source) == sourceShise {
		// Panel options are Chen's seed list (provider_shise.go):
		// a seed pick must belong to its own main group. A
		// segment-shaped pick stored by an older build is still
		// accepted in a seed group so it loads its own listing,
		// unless it is a known main or excluded AI segment;
		// legacy generic and removed-main group picks
		// (sub-2..sub-5 from the six-main build) are accepted
		// but ignored instead of erroring with no panel group
		// left to clear them from.
		for key, value := range filters {
			value = strings.TrimSpace(value)
			if key == "sub" || key == "sub-2" || key == "sub-3" ||
				key == "sub-4" || key == "sub-5" {
				if value != "" && !validShiseSegment(value) {
					return false
				}
				continue
			}
			mainIndex := -1
			for index := range shiseSeedSubcategories {
				if key == "sub-"+strconv.Itoa(index) &&
					len(shiseSeedSubcategories[index]) > 0 {
					mainIndex = index
				}
			}
			if mainIndex < 0 {
				return false
			}
			if value == "" {
				continue
			}
			if _, ok := shiseSeedName(mainIndex, value); ok {
				continue
			}
			if !validShiseSegment(value) ||
				shiseKnownNonSubcategory(value) {
				return false
			}
		}
		return true
	}
	allowed := map[string]map[string]bool{}
	categories := []string{""}
	for _, item := range newSourceCategories(source) {
		categories = append(categories, item.ID)
	}
	for _, category := range categories {
		for _, group := range newSourceFilterGroups(source, category) {
			values := allowed[group.ID]
			if values == nil {
				values = map[string]bool{}
				allowed[group.ID] = values
			}
			for _, option := range group.Options {
				values[option.ID] = true
			}
		}
	}
	if len(allowed) == 0 {
		return false
	}
	for key, value := range filters {
		if !allowed[key][value] {
			return false
		}
	}
	return true
}

// xmorexSubcategorySelection returns the picked subcategory key
// for the selected big category ("" when none). A stale selection
// from the other big category never hijacks this catalog: 素人
// only applies its own subcategories, 無碼 only its own, and
// 最近更新 (the landing catalog) either.
func xmorexSubcategorySelection(category string, filters map[string]string) string {
	switch normalizeXMOREXCategory(category) {
	case "amateur":
		return strings.TrimSpace(filters["amateur-sub"])
	case "uncensored":
		return strings.TrimSpace(filters["uncensored-sub"])
	default:
		if value := strings.TrimSpace(filters["uncensored-sub"]); value != "" {
			return value
		}
		return strings.TrimSpace(filters["amateur-sub"])
	}
}

func xmorexSubcategoryByKey(key string) (newSourceSubcategory, bool) {
	for _, subs := range [][]newSourceSubcategory{
		xmorexAmateurSubcategories, xmorexUncensoredSubcategories,
	} {
		for _, sub := range subs {
			if sub.key == key {
				return sub, true
			}
		}
	}
	return newSourceSubcategory{}, false
}

// sex8zySubcategorySelection returns the picked subcategory type
// id for the selected zone ("" when none). A stale selection from
// another zone never hijacks this zone's catalog; under 全部 any
// zone's subcategory may be picked directly.
func sex8zySubcategorySelection(category string, filters map[string]string) string {
	zone := normalizeSex8zyCategory(category)
	if _, ok := sex8zySubcategories[zone]; ok {
		return strings.TrimSpace(filters["sub-"+zone])
	}
	for _, zone := range []string{"1", "69", "56", "79", "90"} {
		if value := strings.TrimSpace(filters["sub-"+zone]); value != "" {
			return value
		}
	}
	return ""
}

// parseXMOREXNavSubcategories extracts subcategory listing paths
// from site navigation HTML: an anchor whose visible text is a
// known subcategory name contributes its same-site listing path.
// Detail pages (/video/<id>), external hosts and the homepage are
// never accepted.
func parseXMOREXNavSubcategories(body string) map[string]string {
	byAlias := map[string]string{}
	for _, subs := range [][]newSourceSubcategory{
		xmorexAmateurSubcategories, xmorexUncensoredSubcategories,
	} {
		for _, sub := range subs {
			for _, alias := range sub.aliases {
				byAlias[av123NavKey(alias)] = sub.key
			}
		}
	}
	found := map[string]string{}
	for _, m := range av123AnchorPattern.FindAllStringSubmatch(body, -1) {
		href := strings.TrimSpace(adultAttribute("<a "+m[1]+">", "href"))
		text := av123NavKey(adultClean(av123TagStripPattern.ReplaceAllString(m[2], " ")))
		key, ok := byAlias[text]
		if !ok || found[key] != "" {
			continue
		}
		parsed, err := url.Parse(href)
		if err != nil || parsed.User != nil {
			continue
		}
		if parsed.Host != "" {
			host := strings.ToLower(parsed.Hostname())
			if host != "xmorex.com" && !strings.HasSuffix(host, ".xmorex.com") {
				continue
			}
		}
		path := parsed.Path
		if path == "" || path == "/" || strings.HasPrefix(path, "/video/") {
			continue
		}
		segments := strings.FieldsFunc(path, func(r rune) bool { return r == '/' })
		if len(segments) == 0 || len(segments) > 3 {
			continue
		}
		found[key] = path
	}
	return found
}

var (
	xmorexNavMu      sync.Mutex
	xmorexNavPaths   map[string]string
	xmorexNavFetched time.Time
)

// xmorexSubcategoryPath resolves a subcategory key to its listing
// path: the site navigation's own path when it could be read
// (cached 30m), otherwise the /videos/<slug> shape the known
// XMOREX categories use.
func (d *Downloader) xmorexSubcategoryPath(ctx context.Context, key string) string {
	xmorexNavMu.Lock()
	cached, fetched := xmorexNavPaths, xmorexNavFetched
	xmorexNavMu.Unlock()
	if cached == nil || time.Since(fetched) > 30*time.Minute {
		if body, _, err := d.fetchNewSourceText(ctx, sourceXMOREX,
			xmorexBaseURL+"/", xmorexBaseURL+"/"); err == nil {
			if parsed := parseXMOREXNavSubcategories(body); len(parsed) > 0 {
				cached = parsed
				xmorexNavMu.Lock()
				xmorexNavPaths, xmorexNavFetched = parsed, time.Now()
				xmorexNavMu.Unlock()
			}
		}
	}
	if path := cached[key]; path != "" {
		return path
	}
	return "/videos/" + key
}

// xmorexSortSelection returns the validated site sort value
// ("" = 最近更新 default order).
func xmorexSortSelection(filters map[string]string) string {
	switch strings.TrimSpace(filters["sort"]) {
	case "bw", "mv", "tf", "lg":
		return strings.TrimSpace(filters["sort"])
	}
	return ""
}

// av123SubcategorySelection returns the picked 123AV subcategory
// (parent big category, slug) for the selected chip. A stale
// selection from the other big category never hijacks this
// catalog: 業餘 only applies its own subcategories, 無碼 only
// its own, and 全部 either. Chips without a group （熱門/最近加入/
// 有碼/無碼洩露） apply none.
func av123SubcategorySelection(category string, filters map[string]string) (string, string) {
	switch normalizeAV123Category(category) {
	case "amateur":
		return "amateur", strings.TrimSpace(filters["amateur-sub"])
	case "uncensored":
		return "uncensored", strings.TrimSpace(filters["uncensored-sub"])
	case "":
		if value := strings.TrimSpace(filters["amateur-sub"]); value != "" {
			return "amateur", value
		}
		return "uncensored", strings.TrimSpace(filters["uncensored-sub"])
	}
	return "", ""
}

// parseAV123NavSubcategoryPaths extracts one listing path per
// subcategory slug from site navigation HTML (anchor text = the
// subcategory name), with the same acceptance rules as the
// merged-catalog nav parse: same-site /tw/… listings only,
// never /tw/v/ detail pages or external hosts.
func parseAV123NavSubcategoryPaths(body string) map[string]string {
	byKey := map[string]string{}
	for _, subs := range [][]av123Subcategory{
		av123AmateurSubcategories, av123UncensoredSubcategories,
	} {
		for _, sub := range subs {
			for _, key := range sub.keys {
				byKey[key] = sub.slug
			}
		}
	}
	found := map[string]string{}
	for _, m := range av123AnchorPattern.FindAllStringSubmatch(body, -1) {
		href := strings.TrimSpace(adultAttribute("<a "+m[1]+">", "href"))
		text := av123NavKey(adultClean(av123TagStripPattern.ReplaceAllString(m[2], " ")))
		slug, ok := byKey[text]
		if !ok || found[slug] != "" {
			continue
		}
		parsed, err := url.Parse(href)
		if err != nil || (parsed.Host != "" && parsed.Host != "123av.com") ||
			!strings.HasPrefix(parsed.Path, "/tw/") ||
			strings.HasPrefix(parsed.Path, "/tw/v/") ||
			parsed.Path == "/tw" || parsed.Path == "/tw/" {
			continue
		}
		found[slug] = parsed.Path
	}
	return found
}

var (
	av123SubNavMu      sync.Mutex
	av123SubNavPaths   map[string]string
	av123SubNavFetched time.Time
)

// av123SubcategoryPath resolves a picked subcategory slug to its
// listing path: the site navigation's own path when it could be
// read (cached 30m), otherwise the /tw/tags/<slug> shape the
// merged catalog's fallback already uses.
func (d *Downloader) av123SubcategoryPath(ctx context.Context, slug string) string {
	av123SubNavMu.Lock()
	cached, fetched := av123SubNavPaths, av123SubNavFetched
	av123SubNavMu.Unlock()
	if cached == nil || time.Since(fetched) > 30*time.Minute {
		if body, _, err := d.fetchNewSourceText(ctx, sourceAV123,
			av123BaseURL+"/tw", av123BaseURL+"/tw"); err == nil {
			if parsed := parseAV123NavSubcategoryPaths(body); len(parsed) > 0 {
				cached = parsed
				av123SubNavMu.Lock()
				av123SubNavPaths, av123SubNavFetched = parsed, time.Now()
				av123SubNavMu.Unlock()
			}
		}
	}
	if path := cached[slug]; path != "" {
		return path
	}
	return "/tw/tags/" + slug
}

// rouSortSelection returns the validated site sort order value
// ("" = 時間， the createdAt default order).
func rouSortSelection(filters map[string]string) string {
	switch strings.TrimSpace(filters["sort"]) {
	case "viewCount", "likeCount":
		return strings.TrimSpace(filters["sort"])
	}
	return ""
}

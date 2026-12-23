package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	htmlnet "golang.org/x/net/html"
)

const (
	missAVBaseURL  = "https://missav.live"
	adultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	adultAnchorPattern = regexp.MustCompile("(?is)<a\\b([^>]*)>(.*?)</a>")
	adultImagePattern  = regexp.MustCompile("(?is)<img\\b[^>]*>")
	adultMetaPattern   = regexp.MustCompile("(?is)<meta\\b[^>]*>")
	adultTagPattern    = regexp.MustCompile("(?is)<[^>]+>")
	adultM3U8Pattern   = regexp.MustCompile("(?i)https?://[^\"'<>\\s]+\\.m3u8(?:\\?[^\"'<>\\s]*)?")
	adultMissAVMediaPattern = regexp.MustCompile("(?i)https?://surrit\\.com/[0-9a-f-]{36}/playlist\\.m3u8(?:\\?[^\\\"'<>\\s]*)?")
	adultPackerPattern = regexp.MustCompile("(?s)eval\\(function\\(p,a,c,k,e,(?:d|r)\\)\\{.*?\\}\\('((?:[^'\\\\]|\\\\.)*)',\\s*(\\d+),\\s*(\\d+),\\s*'((?:[^'\\\\]|\\\\.)*)'\\.split\\('\\|'\\)")
	adultWordPattern   = regexp.MustCompile("\\b([0-9a-zA-Z_]+)\\b")
	adultCSSImagePattern = regexp.MustCompile("(?i)url\\(([^)]+)\\)")
	adultMissAVGenrePath = regexp.MustCompile("(?i)/(?:dm[0-9]+/)?cn/genres/([^/?#]+)/?$")
	adultSlugPattern   = regexp.MustCompile("(?i)^[a-z0-9][a-z0-9._-]{0,127}$")
)

func adultSourceName(source string) string {
	if canonicalProviderSource(source) == sourceMissAV { return "MissAV" }
	return extraAdultSourceName(source)
}

func adultProviderBaseURL(source string) string {
	if canonicalProviderSource(source) == sourceMissAV { return missAVBaseURL }
	return extraAdultBaseURL(source)
}

// MissAV chips are only 中文字幕/最近更新/新作上市 (Chen
// 2026-12-22). 今日/本週/本月熱門 and 無碼流出 no longer chip;
// 無碼流出 moved into the 無碼影片 panel group below, and a
// stored hot/leak chip selection maps onto 最近更新 in the UI
// (the routes stay loadable here for compatibility).
func adultProviderCategories(source string) []nativeCategory {
	if canonicalProviderSource(source) != sourceMissAV {
		return extraAdultCategoriesFor(source)
	}
	return []nativeCategory{
		{ID: "chinese-subtitle", Name: "中文字幕"},
		{ID: "new", Name: "最近更新"},
		{ID: "release", Name: "新作上市"},
	}
}

// MissAV 無碼影片/亞洲AV/素人 subcategories for 排序與篩選
// (Chen 2026-12-22): names/order/slugs harvested from the site
// navigation (zh labels; /cn/<slug> routes, e.g. /cn/fc2,
// /cn/klive 韓國直播, /cn/clive 中國直播), cross-checked
// against a public parser's provider rows. The build network
// is verification-walled, so the listing contents themselves
// are device-pending, but no name or slug is invented.
type missAVSubcategoryGroup struct {
	key     string
	name    string
	options []nativeCategory
}

var missAVSubcategoryGroups = []missAVSubcategoryGroup{
	{"uncensored-sub", "無碼影片", []nativeCategory{
		{ID: "uncensored-leak", Name: "無碼流出"},
		{ID: "fc2", Name: "FC2"},
		{ID: "heyzo", Name: "HEYZO"},
		{ID: "tokyohot", Name: "東京熱"},
		{ID: "1pondo", Name: "一本道"},
		{ID: "caribbeancom", Name: "Caribbeancom"},
		{ID: "caribbeancompr", Name: "Caribbeancompr"},
		{ID: "10musume", Name: "10musume"},
		{ID: "pacopacomama", Name: "pacopacomama"},
		{ID: "gachinco", Name: "Gachinco"},
		{ID: "xxxav", Name: "XXX-AV"},
		{ID: "marriedslash", Name: "人妻斬"},
		{ID: "naughty4610", Name: "頑皮 4610"},
		{ID: "naughty0930", Name: "頑皮 0930"},
	}},
	{"asian-sub", "亞洲AV", []nativeCategory{
		{ID: "madou", Name: "麻豆傳媒"},
		{ID: "twav", Name: "TWAV"},
		{ID: "furuke", Name: "Furuke"},
		{ID: "klive", Name: "韓國直播"},
		{ID: "clive", Name: "中國直播"},
	}},
	{"amateur-sub", "素人", []nativeCategory{
		{ID: "siro", Name: "SIRO"},
		{ID: "luxu", Name: "LUXU"},
		{ID: "gana", Name: "GANA"},
		{ID: "maan", Name: "PRESTIGE PREMIUM"},
		{ID: "scute", Name: "S-CUTE"},
		{ID: "ara", Name: "ARA"},
	}},
}

func missAVSubcategoryGroupFor(key string) (missAVSubcategoryGroup, bool) {
	for _, group := range missAVSubcategoryGroups {
		if group.key == key {
			return group, true
		}
	}
	return missAVSubcategoryGroup{}, false
}

func missAVSubcategorySlug(slug string) bool {
	for _, group := range missAVSubcategoryGroups {
		for _, option := range group.options {
			if option.ID == slug {
				return true
			}
		}
	}
	return false
}

func validAdultProviderCategory(source, category string) bool {
	source = canonicalProviderSource(source)
	if source != sourceMissAV { return extraAdultValidCategory(source, category) }
	return category == "" || adultSlugPattern.MatchString(category)
}

func adultDetailURL(source, sourceID string) string {
	base := adultProviderBaseURL(source)
	sourceID = strings.TrimSpace(sourceID)
	if base == "" || canonicalProviderSource(source) != sourceMissAV ||
		!adultSlugPattern.MatchString(sourceID) {
		return ""
	}
	if adultMissAVMainSection(sourceID) || sourceID == "new" ||
		adultMissAVNonWorkSlug(sourceID) { return "" }
	return base + "/cn/" + url.PathEscape(sourceID)
}

func adultCategoryURL(source, category string) (string, error) {
	base := adultProviderBaseURL(source)
	if base == "" || canonicalProviderSource(source) != sourceMissAV ||
		!validAdultProviderCategory(source, category) {
		return "", errors.New("片源分類無效")
	}
	if category == "" || category == "new" { return base + "/cn/new", nil }
	if adultMissAVMainSection(category) {
		// Main sections live at /cn/<slug> (site nav links are
		// /dmNNN/cn/<slug>, e.g. monthly-hot and
		// uncensored-leak); only genre slugs live under
		// /cn/genres/. Routing chinese-subtitle/uncensored-leak
		// under genres left those catalogs empty on Chen's
		// device (#2993, 2026-12-22).
		return base + "/cn/" + url.PathEscape(category), nil
	}
	return base + "/cn/genres/" + url.PathEscape(category), nil
}

// adultMissAVMainSection reports whether a category ID routes
// at /cn/<slug>: the three chips, the retired hot sections
// (legacy selections stay loadable), and the 無碼影片/亞洲AV/
// 素人 panel subcategories. Only genre slugs live under
// /cn/genres/. These slugs are also navigation, never works.
func adultMissAVMainSection(category string) bool {
	switch category {
	case "today-hot", "weekly-hot", "monthly-hot", "chinese-subtitle",
		"release":
		return true
	}
	return missAVSubcategorySlug(category)
}

// MissAV account/promo routes share the /cn/<slug> work shape:
// the header's 升級 VIP link parsed as a posterless 共1集 card
// and opened a detail page titled 升級 VIP over the site promo
// text (Chen 2026-12-23 screenshot), and the account menu's
// 我的影片收藏 link carded the same way (Chen 2026-12-23). A
// membership-upgrade or my-collection slug or label is never a
// work, in the catalog, in a cached catalog, or on the detail
// page. Exact matches only, so a real title merely containing
// VIP or 我的影片收藏 survives.
func adultMissAVNonWorkSlug(slug string) bool {
	slug = strings.ReplaceAll(
		strings.ToLower(strings.TrimSpace(slug)), "_", "-")
	switch slug {
	case "vip", "upgrade", "upgrade-vip", "vip-upgrade",
		"premium", "membership", "member-upgrade",
		"upgrade-membership", "subscribe", "subscription",
		"favorite", "favorites", "favourite", "favourites",
		"my-favorite", "my-favorites", "my-favourite",
		"my-favourites", "favorite-videos", "favourite-videos",
		"collection", "collections", "my-collection",
		"video-collection", "bookmark", "bookmarks",
		"my-bookmarks", "saved-videos":
		return true
	}
	return false
}

func adultMissAVNonWorkTitle(title string) bool {
	normalized := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '-', '_', '·', '・', '|', '｜', ':', '：',
			'【', '】', '[', ']', '(', ')', '（', '）', '《', '》',
			'<', '>':
			return -1
		}
		return r
	}, strings.ToLower(adultClean(title)))
	switch normalized {
	case "升級vip", "升级vip", "upgradevip", "vip升級", "vip升级",
		"升級會員", "升级会员", "會員升級", "会员升级",
		"升級premium", "升级premium",
		"我的影片收藏", "我的视频收藏", "影片收藏", "视频收藏",
		"我的收藏", "myfavorites", "myfavourites",
		"myvideocollection", "mycollection", "videocollection":
		return true
	}
	return false
}

// adultCategoryURLs lists the routes to try for one catalog load,
// primary first. A main section whose bare route answers with an
// empty shell (or an error) retries its /cn/genres/ shape once, so
// a site-side route flip cannot leave a chip catalog blank while
// the other shape serves cards (#2993 monthly-hot). Genre picks
// and search keep their single evidenced route.
func adultCategoryURLs(source, category string) ([]string, error) {
	primary, err := adultCategoryURL(source, category)
	if err != nil {
		return nil, err
	}
	switch category {
	case "today-hot", "weekly-hot", "monthly-hot", "chinese-subtitle",
		"release", "uncensored-leak":
	default:
		// Genre picks and panel subcategories keep their single
		// evidenced route; a /cn/genres/ retry could serve a
		// different catalog under the same slug.
		return []string{primary}, nil
	}
	return []string{primary,
		adultProviderBaseURL(source) + "/cn/genres/" + url.PathEscape(category)}, nil
}

func adultAttribute(tag, wanted string) string {
	pattern := regexp.MustCompile("(?is)\\b" + regexp.QuoteMeta(wanted) + "\\s*=\\s*['\\\"]([^'\\\"]*)['\\\"]")
	match := pattern.FindStringSubmatch(tag)
	if len(match) < 2 {
		return ""
	}
	return html.UnescapeString(strings.TrimSpace(match[1]))
}

func adultClean(value string) string {
	value = adultTagPattern.ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	return strings.Join(strings.Fields(value), " ")
}

func adultSafeURL(base, raw, source string) string {
	raw = html.UnescapeString(strings.TrimSpace(strings.ReplaceAll(raw, "\\/", "/")))
	if raw == "" {
		return ""
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return ""
	}
	reference, err := url.Parse(raw)
	if err != nil || reference.User != nil {
		return ""
	}
	resolved := baseURL.ResolveReference(reference)
	if resolved.Scheme != "https" || resolved.User != nil || resolved.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(resolved.Hostname())
	switch canonicalProviderSource(source) {
	case sourceMissAV:
		if host != "missav.ai" && host != "www.missav.ai" && host != "missav.ws" && host != "www.missav.ws" && host != "missav.live" && host != "www.missav.live" && host != "missav123.com" && host != "www.missav123.com" { return "" }
	case sourceSupJav:
		if host != "supjav.blog" && !strings.HasSuffix(host, ".supjav.blog") &&
			host != "supjav.com" && !strings.HasSuffix(host, ".supjav.com") &&
			host != "lk1.supremejav.com" &&
			host != "playrandom.click" && !strings.HasSuffix(host, ".playrandom.click") {
			return ""
		}
	case sourcePPP:
		if host != "ppp.porn" && !strings.HasSuffix(host, ".ppp.porn") && host != "cdnlab.live" && !strings.HasSuffix(host, ".cdnlab.live") { return "" }
	case sourceMadou:
		if host != "madou.club" && !strings.HasSuffix(host, ".madou.club") { return "" }
	default:
		return ""
	}
	return resolved.String()
}

func adultSafeImageURL(base, raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(strings.ReplaceAll(raw, "\\/", "/")))
	baseURL, err := url.Parse(base)
	if err != nil || raw == "" {
		return ""
	}
	reference, err := url.Parse(raw)
	if err != nil || reference.User != nil {
		return ""
	}
	resolved := baseURL.ResolveReference(reference)
	if resolved.User != nil || !isProviderHTTPMediaURL(resolved.String()) {
		return ""
	}
	return resolved.String()
}

func adultImageCandidates(fragment, base, source string) []string {
	document, err := htmlnet.Parse(strings.NewReader(fragment))
	if err != nil {
		return nil
	}
	return adultNodeImages(document, base, source)
}

func adultMetaValue(body, wanted string) string {
	// Stop at the matching tag: FindAllString scanned the whole
	// page first, so every meta lookup (og:title, description,
	// og:image, ...) cost a full-body regex pass even when the
	// tag sat in the head (slow detail pages, Chen 2026-12-21).
	for offset := 0; offset < len(body); {
		loc := adultMetaPattern.FindStringIndex(body[offset:])
		if loc == nil {
			break
		}
		tag := body[offset+loc[0] : offset+loc[1]]
		offset += loc[1]
		name := adultAttribute(tag, "property")
		if name == "" {
			name = adultAttribute(tag, "name")
		}
		if strings.EqualFold(name, wanted) {
			return adultAttribute(tag, "content")
		}
	}
	return ""
}

// adultMetaValues reads several meta values in one pass over
// the page's meta tags, stopping once every wanted name is
// found. Detail parsing previously rescanned the body once per
// name (description, og:description, og:image, twitter:image,
// image) — five full passes when a template omitted them
// (slow detail pages, Chen 2026-12-21).
func adultMetaValues(body string, wanted ...string) map[string]string {
	values := make(map[string]string, len(wanted))
	remaining := make(map[string]bool, len(wanted))
	for _, name := range wanted {
		remaining[strings.ToLower(name)] = true
	}
	for offset := 0; offset < len(body) && len(remaining) > 0; {
		loc := adultMetaPattern.FindStringIndex(body[offset:])
		if loc == nil {
			break
		}
		tag := body[offset+loc[0] : offset+loc[1]]
		offset += loc[1]
		name := adultAttribute(tag, "property")
		if name == "" {
			name = adultAttribute(tag, "name")
		}
		key := strings.ToLower(name)
		if remaining[key] {
			values[key] = adultAttribute(tag, "content")
			delete(remaining, key)
		}
	}
	return values
}

func adultHTMLClass(node *htmlnet.Node, wanted string) bool {
	if node == nil || node.Type != htmlnet.ElementNode {
		return false
	}
	for _, className := range strings.Fields(providerHTMLAttr(node, "class")) {
		if className == wanted {
			return true
		}
	}
	return false
}

func adultHTMLWalk(node *htmlnet.Node, visit func(*htmlnet.Node)) {
	if node == nil {
		return
	}
	visit(node)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		adultHTMLWalk(child, visit)
	}
}

func adultHTMLFirst(node *htmlnet.Node, match func(*htmlnet.Node) bool) *htmlnet.Node {
	var found *htmlnet.Node
	adultHTMLWalk(node, func(candidate *htmlnet.Node) {
		if found == nil && match(candidate) {
			found = candidate
		}
	})
	return found
}

func adultMissAVDMPathPrefix(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(value, "dm") || len(value) <= 2 {
		return false
	}
	for _, character := range value[2:] {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func adultSourceIDFromHref(raw, base, source string) (string, string) {
	address := adultSafeURL(base, raw, source)
	if address == "" {
		return "", ""
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return "", ""
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	var slug string
	switch {
	case len(segments) == 2 && strings.EqualFold(segments[0], "cn"):
		slug = segments[1]
	case len(segments) == 3 && adultMissAVDMPathPrefix(segments[0]) &&
		strings.EqualFold(segments[1], "cn"):
		slug = segments[2]
	default:
		return "", ""
	}
	if !adultSlugPattern.MatchString(slug) {
		return "", ""
	}
	// Main-section slugs are navigation, never works: without this
	// the chinese-subtitle/uncensored-leak nav anchors (which carry
	// flag/section images) could parse as bogus cards.
	if adultMissAVMainSection(strings.ToLower(slug)) ||
		adultMissAVNonWorkSlug(slug) {
		return "", ""
	}
	switch strings.ToLower(slug) {
	case "genres", "search", "new", "videos", "actresses", "makers":
		return "", ""
	}
	return slug, address
}

func adultHTMLCardNodes(document *htmlnet.Node, source string) []*htmlnet.Node {
	var cards []*htmlnet.Node
	seen := map[*htmlnet.Node]bool{}
	adultHTMLWalk(document, func(node *htmlnet.Node) {
		if source == sourceMissAV && node.Type == htmlnet.ElementNode &&
			node.Data == "div" && adultHTMLClass(node, "thumbnail") && adultHTMLClass(node, "group") &&
			!seen[node] {
			seen[node] = true
			cards = append(cards, node)
		}
	})
	return cards
}

// adultNodeHasImage reports whether a node carries any poster-ish
// element, regardless of cover scoring. Ranking-style rows
// (monthly-hot) use small wide thumbs that cover scoring rejects
// (height < 96); requiring a *scored* image there dropped every
// card and left the catalog empty (#2993). Scoring still picks
// the cover; presence only gates candidate discovery.
func adultNodeHasImage(node *htmlnet.Node) bool {
	found := false
	adultHTMLWalk(node, func(candidate *htmlnet.Node) {
		if found || candidate.Type != htmlnet.ElementNode {
			return
		}
		switch candidate.Data {
		case "img", "video":
			found = true
			return
		}
		for _, attr := range []string{
			"data-original", "data-src", "data-lazy-src", "data-image",
			"data-background-image", "data-bg",
		} {
			if providerHTMLAttr(candidate, attr) != "" {
				found = true
				return
			}
		}
		if style := providerHTMLAttr(candidate, "style"); style != "" &&
			adultCSSImagePattern.MatchString(style) {
			found = true
		}
	})
	return found
}

// adultMissAVCardCandidates keeps the known selector first, then discovers
// cards from exact detail links when the site's wrapper classes change.
// Every fallback candidate must contain an image, so navigation and genre
// links cannot be mistaken for video cards.
func adultMissAVCardCandidates(document *htmlnet.Node, base string) []*htmlnet.Node {
	cards := adultHTMLCardNodes(document, sourceMissAV)
	seen := make(map[*htmlnet.Node]bool, len(cards))
	for _, card := range cards {
		seen[card] = true
	}
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	}) {
		if slug, _ := adultSourceIDFromHref(providerHTMLAttr(anchor, "href"), base, sourceMissAV); slug == "" {
			continue
		}
		candidate := anchor
		for parent := anchor.Parent; parent != nil; parent = parent.Parent {
			if parent.Type != htmlnet.ElementNode {
				continue
			}
			switch parent.Data {
			case "div", "article", "li":
				if adultNodeHasImage(parent) {
					candidate = parent
					break
				}
			}
			if candidate != anchor {
				break
			}
		}
		if !adultNodeHasImage(candidate) || seen[candidate] {
			continue
		}
		seen[candidate] = true
		cards = append(cards, candidate)
	}
	return cards
}

func adultImageSrcsetCandidates(raw string) []string {
	var result []string
	for _, entry := range strings.Split(raw, ",") {
		fields := strings.Fields(strings.TrimSpace(entry))
		if len(fields) == 0 || strings.HasPrefix(strings.ToLower(fields[0]), "data:") {
			continue
		}
		result = append(result, strings.Trim(fields[0], "\\\"'"))
	}
	return result
}

type adultImageChoice struct {
	address string
	score   int
}

var adultImageDimensionPattern = regexp.MustCompile(`^[^0-9]*([0-9]{1,5})`)

func adultImageDimension(value string) int {
	match := adultImageDimensionPattern.FindStringSubmatch(strings.TrimSpace(value))
	if len(match) != 2 {
		return 0
	}
	number, _ := strconv.Atoi(match[1])
	return number
}

func adultImageCandidateScore(address string, width, height int, context string) int {
	parsed, err := url.Parse(address)
	if err != nil {
		return -1
	}
	pathValue := strings.ToLower(parsed.EscapedPath())
	for _, marker := range []string{
		"flag", "country", "language", "logo", "avatar", "placeholder",
		"default-cover", "default_cover", "no-image", "no_image", "noimage",
		"empty", "loading", "sprite", "favicon", "/icons/", "/icon/",
	} {
		if strings.Contains(pathValue, marker) {
			return -1
		}
	}
	if strings.HasSuffix(pathValue, ".svg") {
		return -1
	}
	context = strings.ToLower(context)
	for _, marker := range []string{
		"flag", "country", "language", "logo", "avatar", "placeholder",
		"default-cover", "default_cover", "no-image", "no_image", "noimage",
		"empty", "loading", "sprite", "favicon", "icon", "badge",
	} {
		if strings.Contains(context, marker) {
			return -1
		}
	}
	score := 0
	for _, marker := range []string{"poster", "cover", "thumbnail", "thumb", "video-image", "video_cover"} {
		if strings.Contains(context, marker) {
			score += 12
			break
		}
	}
	if width > 0 && height > 0 {
		if width < 72 || height < 96 {
			return -1
		}
		if height >= width {
			score += 8
		} else if width*10 > height*14 {
			score -= 4
		}
	}
	return score
}

func adultAppendImageChoice(choices *[]adultImageChoice, base, raw, context string, width, height int) {
	address := adultSafeImageURL(base, raw)
	if address == "" {
		return
	}
	score := adultImageCandidateScore(address, width, height, context)
	if score < 0 {
		return
	}
	for index := range *choices {
		if (*choices)[index].address == address {
			if score > (*choices)[index].score {
				(*choices)[index].score = score
			}
			return
		}
	}
	*choices = append(*choices, adultImageChoice{address: address, score: score})
}

func adultImageChoicesToURLs(choices []adultImageChoice) []string {
	sort.SliceStable(choices, func(left, right int) bool {
		return choices[left].score > choices[right].score
	})
	result := make([]string, 0, len(choices))
	for _, choice := range choices {
		result = append(result, choice.address)
	}
	return result
}

func adultNodeImages(card *htmlnet.Node, base, source string) []string {
	var choices []adultImageChoice
	adultHTMLWalk(card, func(node *htmlnet.Node) {
		if node.Type != htmlnet.ElementNode {
			return
		}
		contextParts := []string{
			providerHTMLAttr(node, "class"),
			providerHTMLAttr(node, "id"),
			providerHTMLAttr(node, "alt"),
			providerHTMLAttr(node, "title"),
		}
		for parent, depth := node.Parent, 0; parent != nil && depth < 3; parent, depth = parent.Parent, depth+1 {
			contextParts = append(contextParts, providerHTMLAttr(parent, "class"), providerHTMLAttr(parent, "id"))
		}
		context := strings.Join(contextParts, " ")
		width := adultImageDimension(providerHTMLAttr(node, "width"))
		height := adultImageDimension(providerHTMLAttr(node, "height"))
		attrs := []string{
			"data-original", "data-src", "data-lazy-src", "data-lazyload",
			"data-srcset", "srcset", "data-image", "data-url",
			"data-background-image", "data-bg", "src",
		}
		for _, attr := range attrs {
			raw := providerHTMLAttr(node, attr)
			if raw == "" {
				continue
			}
			values := []string{raw}
			if strings.Contains(attr, "srcset") {
				values = adultImageSrcsetCandidates(raw)
			}
			for _, candidate := range values {
				adultAppendImageChoice(&choices, base, candidate, context, width, height)
			}
		}
		if style := providerHTMLAttr(node, "style"); style != "" {
			for _, match := range adultCSSImagePattern.FindAllStringSubmatch(style, -1) {
				if len(match) > 1 {
					raw := strings.Trim(strings.TrimSpace(match[1]), "\\\"'")
					adultAppendImageChoice(&choices, base, raw, context, width, height)
				}
			}
		}
	})
	return adultImageChoicesToURLs(choices)
}


func adultImageAlt(card *htmlnet.Node) string {
	var alt string
	adultHTMLWalk(card, func(node *htmlnet.Node) {
		if alt == "" && node.Type == htmlnet.ElementNode && node.Data == "img" {
			alt = strings.TrimSpace(providerHTMLAttr(node, "alt"))
		}
	})
	return alt
}

// adultLanguageLabels are the language-switcher labels MissAV
// renders beside flag images. A card whose title nodes are missing
// or empty used to fall through to the first image alt / anchor
// text and surface one of these as the work title (Chen device
// report: 片名出現「簡體中文」). They are never a title, alone or
// as a badge glued to one. Longest first so 簡體中文 wins over 中文.
var adultLanguageLabels = []string{
	"簡體中文", "繁體中文", "简体中文", "繁体中文",
	"繁體字幕", "簡體字幕", "繁体字幕", "简体字幕", "中文字幕",
	"tiếng việt", "bahasa indonesia", "bahasa melayu",
	"português", "español", "français", "deutsch", "italiano",
	"русский", "ภาษาไทย", "한국어", "日本語", "english",
	"繁體", "簡體", "繁体", "简体", "中文",
}

// adultTitleCandidate cleans one title candidate and rejects
// language labels masquerading as a title: an exact label (with
// or without badge punctuation) yields "", and a label badge
// glued to a real title by a separator is stripped. A plain space
// only separates CJK labels — "English Teacher …" keeps its first
// word, while "簡體中文 <title>" from concatenated anchor text
// loses the badge.
func adultTitleCandidate(value string) string {
	value = adultClean(value)
	for value != "" {
		trimmed := strings.Trim(value, " \t【】[]()（）<>《》|｜:：·•-–—/\\")
		changed := trimmed != value
		value = trimmed
		lower := strings.ToLower(value)
		matched := false
		for _, label := range adultLanguageLabels {
			if lower == label {
				return ""
			}
			if rest, ok := adultStripLanguageBadge(value, lower, label); ok {
				value = rest
				matched = true
				break
			}
		}
		if !matched && !changed {
			return value
		}
	}
	return ""
}

// adultStripLanguageBadge removes one leading or trailing
// language label when a separator proves it is a badge rather
// than part of the title text.
func adultStripLanguageBadge(value, lower, label string) (string, bool) {
	cjk := len([]rune(label)) == len(label)/3 && label != "english"
	isSeparator := func(r rune) bool {
		switch r {
		case '|', '｜', ':', '：', '·', '•', '-', '–', '—', '/', '\\',
			'【', '】', '[', ']', '(', ')', '（', '）', '<', '>', '《', '》', ',':
			return true
		case ' ':
			return cjk
		}
		return false
	}
	if strings.HasPrefix(lower, label) {
		rest := value[len(label):]
		restRunes := []rune(rest)
		// A separator, or another glued-on language label,
		// proves this label is a badge, not title text.
		glued := false
		for _, other := range adultLanguageLabels {
			if strings.HasPrefix(strings.ToLower(rest), other) {
				glued = true
				break
			}
		}
		if len(restRunes) > 1 && (isSeparator(restRunes[0]) || glued) {
			if cleaned := strings.Trim(rest, " \t【】[]()（）<>《》|｜:：·•-–—/\\"); cleaned != "" {
				return cleaned, true
			}
		}
	}
	if strings.HasSuffix(lower, label) {
		head := value[:len(value)-len(label)]
		headRunes := []rune(head)
		glued := false
		for _, other := range adultLanguageLabels {
			if strings.HasSuffix(strings.ToLower(head), other) {
				glued = true
				break
			}
		}
		if len(headRunes) > 1 && (isSeparator(headRunes[len(headRunes)-1]) || glued) {
			if cleaned := strings.Trim(head, " \t【】[]()（）<>《》|｜:：·•-–—/\\"); cleaned != "" {
				return cleaned, true
			}
		}
	}
	return "", false
}

// adultMissAVCardTitle picks the first real title from the card's
// candidates in the parser's established priority — my-2 title
// node, anchor title/aria-label, headings, same-work anchor
// title/text, image alt/title, anchor text — skipping empty and
// language-label candidates instead of letting one overwrite or
// impersonate the title. The slug is the last resort.
func adultMissAVCardTitle(card, anchor *htmlnet.Node, slug, base string) string {
	// Candidates are tried as each priority tier is collected, so
	// the common my-2 hit never walks the rest of the card.
	pick := func(candidates ...string) string {
		for _, candidate := range candidates {
			if title := adultTitleCandidate(candidate); title != "" {
				return title
			}
		}
		return ""
	}
	for _, node := range providerHTMLNodes(card, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && adultHTMLClass(node, "my-2")
	}) {
		if title := pick(providerHTMLText(node)); title != "" {
			return title
		}
	}
	if title := pick(providerHTMLAttr(anchor, "title"),
		providerHTMLAttr(anchor, "aria-label")); title != "" {
		return title
	}
	for _, headingTag := range []string{"h2", "h3", "h4"} {
		for _, node := range providerHTMLNodes(card, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == headingTag
		}) {
			if title := pick(providerHTMLText(node)); title != "" {
				return title
			}
		}
	}
	// The poster anchor and the title anchor share the work slug;
	// the title anchor's text is the real title when the poster
	// anchor only carries a language badge overlay.
	for _, node := range providerHTMLNodes(card, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	}) {
		if nodeSlug, _ := adultSourceIDFromHref(providerHTMLAttr(node, "href"), base, sourceMissAV); nodeSlug != slug {
			continue
		}
		if title := pick(providerHTMLAttr(node, "title"),
			providerHTMLAttr(node, "aria-label"),
			providerHTMLText(node)); title != "" {
			return title
		}
	}
	var imageTitle string
	adultHTMLWalk(card, func(node *htmlnet.Node) {
		if imageTitle == "" && node.Type == htmlnet.ElementNode && node.Data == "img" {
			imageTitle = pick(providerHTMLAttr(node, "alt"),
				providerHTMLAttr(node, "title"))
		}
	})
	if imageTitle != "" {
		return imageTitle
	}
	if title := pick(providerHTMLText(anchor)); title != "" {
		return title
	}
	return slug
}

func adultVideoPoster(body, base string) string {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return ""
	}
	for _, node := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "video"
	}) {
		if raw := providerHTMLAttr(node, "data-poster"); raw != "" {
			return adultSafeImageURL(base, raw)
		}
	}
	return ""
}

func adultParseCards(body, base, source string) []Drama {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var items []Drama
	seen := map[string]bool{}
	cards := adultHTMLCardNodes(document, source)
	if source == sourceMissAV {
		cards = adultMissAVCardCandidates(document, base)
	}
	for _, card := range cards {
		var anchor *htmlnet.Node
		var slug string
		if card.Type == htmlnet.ElementNode && card.Data == "a" {
			slug, _ = adultSourceIDFromHref(providerHTMLAttr(card, "href"), base, source)
			if slug != "" {
				anchor = card
			}
		}
		if anchor == nil {
			for _, candidate := range providerHTMLNodes(card, func(node *htmlnet.Node) bool {
				return node.Type == htmlnet.ElementNode && node.Data == "a"
			}) {
				candidateSlug, _ := adultSourceIDFromHref(providerHTMLAttr(candidate, "href"), base, source)
				if candidateSlug != "" {
					anchor, slug = candidate, candidateSlug
					break
				}
			}
		}
		if anchor == nil || seen[slug] {
			continue
		}
		title := providerHTMLAttr(anchor, "title")
		if title == "" {
			title = providerHTMLAttr(anchor, "aria-label")
		}
		if source == sourceMissAV {
			title = adultMissAVCardTitle(card, anchor, slug, base)
		} else if title == "" {
			title = providerHTMLText(anchor)
			if title == "" {
				title = providerHTMLText(card)
			}
		}
		title = adultClean(title)
		if title == "" {
			continue
		}
		// The 升級 VIP / 我的影片收藏 account links can ride an
		// unlisted slug shape; the exact label still proves the
		// card is not a work.
		if source == sourceMissAV && adultMissAVNonWorkTitle(title) {
			continue
		}
		covers := adultNodeImages(card, base, source)
		cover := ""
		var coverCandidates []string
		if len(covers) > 0 {
			cover = covers[0]
			coverCandidates = append([]string(nil), covers[1:]...)
		}
		seen[slug] = true
		items = append(items, Drama{
			ID: providerDramaID(source, slug), Source: source, SourceID: slug,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover, CoverCandidates: coverCandidates,
			ChannelName: adultSourceName(source), CategoryName: adultSourceName(source),
			TotalEpisode: 1, EpisodeCount: 1,
		})
		// Match the upstream MissAV module's 500-card page limit.
		// A 100-card cap silently drops valid entries from larger pages.
		if len(items) >= 500 {
			break
		}
	}
	return items
}

func adultParseMissAVCategories(body, base string) []nativeCategory {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	categories := make([]nativeCategory, 0, 32)
	positions := map[string]int{}
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	}) {
		address := adultSafeURL(base, providerHTMLAttr(anchor, "href"), sourceMissAV)
		parsed, parseErr := url.Parse(address)
		if parseErr != nil || address == "" {
			continue
		}
		match := adultMissAVGenrePath.FindStringSubmatch(parsed.Path)
		if len(match) < 2 {
			continue
		}
		slug, unescapeErr := url.PathUnescape(match[1])
		if unescapeErr != nil || !adultSlugPattern.MatchString(slug) {
			continue
		}
		name := strings.TrimSpace(providerHTMLText(anchor))
		if name == "" || len([]rune(name)) > 48 {
			continue
		}
		if index, exists := positions[slug]; exists {
			if len([]rune(name)) < len([]rune(categories[index].Name)) {
				categories[index].Name = name
			}
			continue
		}
		positions[slug] = len(categories)
		categories = append(categories, nativeCategory{ID: slug, Name: name})
		if len(categories) >= 200 {
			break
		}
	}
	return categories
}

func (d *Downloader) fetchAdultCategories(ctx context.Context, source string) ([]nativeCategory, error) {
	source = canonicalProviderSource(source)
	if source != sourceMissAV { return parseExtraAdultCategories(source), nil }
	base := adultProviderBaseURL(source)
	requestContext := context.WithValue(ctx, providerTextUserAgentKey{}, adultUserAgent)
	referer := base + "/cn/"
	body, err := d.fetchProviderText(requestContext, base+"/cn/genres", referer)
	if err != nil {
		return nil, fmt.Errorf("MissAV 分類讀取失敗：%w", err)
	}
	categories := adultParseMissAVCategories(body, base)
	if len(categories) == 0 {
		return nil, errors.New("MissAV 尚未提供可辨識的分類")
	}
	return categories, nil
}

// adultHasMorePages follows MissAV's published pagination links (?page=N).
// Do not infer this from the number of parsed cards: valid pages can contain
// fewer than 20 cards, and markup changes must not silently stop pagination.
func adultHasMorePages(body string, page int) bool {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return false
	}
	maxPage := 0
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	}) {
		href := strings.TrimSpace(providerHTMLAttr(anchor, "href"))
		if href == "" {
			continue
		}
		parsed, parseErr := url.Parse(href)
		if parseErr != nil {
			continue
		}
		query := parsed.Query()
		pageValue := firstNonEmpty(query.Get("page"), query.Get("p"))
		pageNumber, parseErr := strconv.Atoi(pageValue)
		if parseErr == nil && pageNumber > maxPage {
			maxPage = pageNumber
		}
	}
	return maxPage > page
}

func adultCatalogHasMorePages(body string, page, parsedItemCount int) bool {
	// Prefer the site's explicit paginator. A full page is a safe fallback for
	// page variants that omit paginator links; one final empty request simply
	// closes the list instead of hiding later videos.
	return adultHasMorePages(body, page) || parsedItemCount >= 20
}

func (d *Downloader) fetchAdultCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama, bool, error) {
	return d.fetchAdultCatalogFiltered(ctx, source, page, category, query, nil)
}

// fetchAdultCatalogFiltered applies the 排序與篩選 selection: a
// MissAV genre / ppp category / madou studio pick replaces the
// chip category for this load (the site serves one listing).
func (d *Downloader) fetchAdultCatalogFiltered(ctx context.Context, source string, page int, category, query string, filters map[string]string) ([]Drama, bool, error) {
	source = canonicalProviderSource(source)
	if query == "" {
		category = restrictedFilterSelection(source, category, filters)
	}
	if source != sourceMissAV { return d.fetchExtraAdultCatalog(ctx, source, page, category, query) }
	if page < 1 || page > 100000 {
		return nil, false, errors.New("目錄頁碼無效")
	}
	base := adultProviderBaseURL(source)
	var addresses []string
	if strings.TrimSpace(query) != "" {
		if len(query) > 256 {
			return nil, false, errors.New("搜尋關鍵字過長")
		}
		addresses = []string{base + "/cn/search/" + url.PathEscape(strings.TrimSpace(query))}
	} else {
		var err error
		addresses, err = adultCategoryURLs(source, category)
		if err != nil {
			return nil, false, err
		}
	}
	requestContext := context.WithValue(ctx, providerTextUserAgentKey{}, adultUserAgent)
	referer := base + "/cn/"
	var lastErr error
	for _, address := range addresses {
		if page > 1 {
			parsed, err := url.Parse(address)
			if err != nil {
				return nil, false, err
			}
			q := parsed.Query()
			q.Set("page", strconv.Itoa(page))
			parsed.RawQuery = q.Encode()
			address = parsed.String()
		}
		body, err := d.fetchProviderText(requestContext, address, referer)
		if err != nil {
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			lastErr = fmt.Errorf("%s 目錄讀取失敗：%w", adultSourceName(source), err)
			continue
		}
		items := adultParseCards(body, base, source)
		if len(items) == 0 && len(addresses) > 1 {
			// Empty shell on the primary shape: try the
			// alternate route before declaring the catalog
			// empty (#2993 monthly-hot/chinese-subtitle/
			// uncensored-leak showed no cards).
			continue
		}
		return items, adultCatalogHasMorePages(body, page, len(items)), nil
	}
	if lastErr != nil {
		return nil, false, lastErr
	}
	return nil, false, nil
}

func adultEncodeBase(value, base int) string {
	if value == 0 {
		return "0"
	}
	var result []byte
	for value > 0 {
		digit := value % base
		switch {
		case digit > 35:
			result = append(result, byte(digit+29))
		case digit < 10:
			result = append(result, byte('0'+digit))
		default:
			result = append(result, byte('a'+digit-10))
		}
		value /= base
	}
	for left, right := 0, len(result)-1; left < right; left, right = left+1, right-1 {
		result[left], result[right] = result[right], result[left]
	}
	return string(result)
}

func adultUnpackPacker(script string) string {
	match := adultPackerPattern.FindStringSubmatch(script)
	if len(match) != 5 {
		return ""
	}
	packed := strings.ReplaceAll(match[1], "\\'", "'")
	packed = strings.ReplaceAll(packed, "\\/", "/")
	packed = strings.ReplaceAll(packed, "\\\\", "\\")
	base, err1 := strconv.Atoi(match[2])
	count, err2 := strconv.Atoi(match[3])
	if err1 != nil || err2 != nil || base < 2 || base > 62 || count < 0 || count > 200000 {
		return ""
	}
	keys := strings.Split(match[4], "|")
	lookup := make(map[string]string, count)
	for index := 0; index < count; index++ {
		key := adultEncodeBase(index, base)
		if index < len(keys) && keys[index] != "" {
			lookup[key] = keys[index]
		} else {
			lookup[key] = key
		}
	}
	return adultWordPattern.ReplaceAllStringFunc(packed, func(word string) string {
		sub := adultWordPattern.FindStringSubmatch(word)
		if len(sub) == 2 {
			if value, ok := lookup[sub[1]]; ok {
				return value
			}
		}
		return word
	})
}

func adultResolvePlaybackURL(baseAddress, raw string) string {
	raw = html.UnescapeString(strings.TrimSpace(strings.ReplaceAll(raw, "\\/", "/")))
	if raw == "" {
		return ""
	}
	reference, err := url.Parse(raw)
	if err != nil || reference.User != nil {
		return ""
	}
	var resolved *url.URL
	if strings.TrimSpace(baseAddress) == "" {
		resolved = reference
	} else {
		base, parseErr := url.Parse(baseAddress)
		if parseErr != nil || base == nil {
			return ""
		}
		resolved = base.ResolveReference(reference)
	}
	if resolved.Scheme != "https" || resolved.User != nil || resolved.Hostname() == "" {
		return ""
	}
	return resolved.String()
}

// adultFindMissAVMedia mirrors the upstream MissAV module's media selector:
// unpack Packer scripts and prefer the site's current Surrit playlist URL.
// Keep the generic HLS parser as a fallback for older player responses.
func adultFindMissAVMedia(body, pageURL string) string {
	body = strings.ReplaceAll(body, "\\/", "/")
	scriptPattern := regexp.MustCompile("(?is)<script\\b[^>]*>(.*?)</script\\s*>")
	for _, match := range scriptPattern.FindAllStringSubmatch(body, -1) {
		if len(match) < 2 {
			continue
		}
		content := match[1]
		if strings.Contains(content, "eval(function") {
			content = adultUnpackPacker(content)
		}
		if found := adultMissAVMediaPattern.FindString(content); found != "" {
			found = strings.TrimRight(found, ".,;:)]}")
			if resolved := adultResolvePlaybackURL(pageURL, found); resolved != "" {
				return resolved
			}
		}
	}
	if found := adultMissAVMediaPattern.FindString(body); found != "" {
		found = strings.TrimRight(found, ".,;:)]}")
		if resolved := adultResolvePlaybackURL(pageURL, found); resolved != "" {
			return resolved
		}
	}
	return adultFindM3U8(body, pageURL)
}

func adultM3U8FromText(body, pageURL string) string {
	body = strings.ReplaceAll(body, "\\/", "/")
	for _, match := range adultM3U8Pattern.FindAllString(body, -1) {
		candidate := strings.TrimRight(match, ".,;:)]}")
		resolved := adultResolvePlaybackURL(pageURL, candidate)
		if resolved != "" {
			return resolved
		}
	}
	return ""
}

func adultFindM3U8(body string, pageURLs ...string) string {
	pageURL := ""
	if len(pageURLs) > 0 {
		pageURL = pageURLs[0]
	}
	body = strings.ReplaceAll(body, "\\/", "/")
	if match := adultM3U8FromText(body, pageURL); match != "" {
		return match
	}
	scriptPattern := regexp.MustCompile("(?is)<script\\b[^>]*>(.*?)</script>")
	for _, script := range scriptPattern.FindAllStringSubmatch(body, -1) {
		if len(script) < 2 {
			continue
		}
		content := script[1]
		if strings.Contains(content, "eval(function") {
			content = adultUnpackPacker(content)
		}
		if content == "" {
			continue
		}
		sourcePattern := regexp.MustCompile("(?is)\\bsource\\s*[:=]\\s*['\\\"]?((?:https?:)?//[^'\\\"\\s;]+|/[^'\\\"\\s;]+)")
		if source := sourcePattern.FindStringSubmatch(content); len(source) > 1 {
			candidate := adultResolvePlaybackURL(pageURL, source[1])
			if candidate != "" && strings.Contains(strings.ToLower(candidate), ".m3u8") {
				return candidate
			}
		}
		if match := adultM3U8FromText(content, pageURL); match != "" {
			return match
		}
	}
	return ""
}

func (d *Downloader) fetchAdultDetail(ctx context.Context, source, sourceID string) (Drama, []Chapter, error) {
	source = canonicalProviderSource(source)
	if source != sourceMissAV { return d.fetchExtraAdultDetail(ctx, source, sourceID) }
	pageURL := adultDetailURL(source, sourceID)
	if pageURL == "" {
		return Drama{}, nil, errors.New("作品識別碼無效")
	}
	base := adultProviderBaseURL(source)
	requestContext := context.WithValue(ctx, providerTextUserAgentKey{}, adultUserAgent)
	referer := base + "/"
	if source == sourceMissAV {
		referer = base + "/cn/"
	}
	body, err := d.fetchProviderText(requestContext, pageURL, referer)
	if err != nil {
		return Drama{}, nil, fmt.Errorf("%s 作品詳情讀取失敗：%w", adultSourceName(source), err)
	}
	title := adultTitleCandidate(adultMetaValue(body, "og:title"))
	if title == "" {
		if match := regexp.MustCompile("(?is)<h1\\b[^>]*>(.*?)</h1>").FindStringSubmatch(body); len(match) > 1 {
			title = adultTitleCandidate(match[1])
		}
	}
	if title == "" {
		return Drama{}, nil, fmt.Errorf("%s 詳情頁缺少作品標題", adultSourceName(source))
	}
	// A saved/favorite 升級 VIP / 我的影片收藏 row must not
	// reopen as a work detail however its slug was shaped
	// (Chen 2026-12-23).
	if adultMissAVNonWorkTitle(title) {
		return Drama{}, nil, errors.New("作品識別碼無效")
	}
	covers := adultImageCandidates(body, base, source)
	// Prefer an actual video poster when available, but keep metadata images as
	// fallbacks: some pages expose generic language flags or site artwork in og:image.
	if source == sourceMissAV {
		if cover := adultVideoPoster(body, base); cover != "" &&
			adultImageCandidateScore(cover, 0, 0, "") >= 0 {
			covers = append(covers, cover)
		}
	}
	for _, key := range []string{"og:image", "twitter:image"} {
		if raw := adultMetaValue(body, key); raw != "" {
			if cover := adultSafeImageURL(base, raw); cover != "" &&
				adultImageCandidateScore(cover, 0, 0, "") >= 0 {
				covers = append(covers, cover)
			}
		}
	}
	unique := make([]string, 0, len(covers))
	seen := map[string]bool{}
	for _, cover := range covers {
		if cover != "" && !seen[cover] {
			seen[cover] = true
			unique = append(unique, cover)
		}
	}
	cover := ""
	if len(unique) > 0 {
		cover = unique[0]
	}
	description := adultClean(adultMetaValue(body, "description"))
	drama := Drama{
		ID: providerDramaID(source, sourceID), Source: source, SourceID: sourceID,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(description, 12000), Intro: truncate(description, 12000),
		Cover: cover, CoverURL: cover, CoverCandidates: append([]string(nil), unique[1:]...),
		ChannelName: adultSourceName(source), CategoryName: adultSourceName(source),
		TotalEpisode: 1, EpisodeCount: 1,
	}
	chapterReferer := base + "/"
	if source == sourceMissAV {
		chapterReferer = base + "/cn/"
	}
	chapter := Chapter{
		ID: providerChapterID(source, sourceID, pageURL),
		Source: source, Title: "第1集",
		PageURL: pageURL, Referer: chapterReferer,
		VideoURL: "adult-page://" + pageURL,
		CurrentEpisode: json.RawMessage("1"),
	}
	return drama, []Chapter{chapter}, nil
}

func (d *Downloader) resolveAdultMedia(ctx context.Context, task Task) (providerMedia, error) {
	source, sourceID, valid := splitProviderDramaID(task.DramaID)
	if valid && source != sourceMissAV { return d.resolveExtraAdultMedia(ctx, task) }
	if !valid || source != sourceMissAV || adultMissAVNonWorkSlug(sourceID) {
		return providerMedia{}, errors.New("進階片源作品資訊無效，請重新整理")
	}
	prefix := providerChapterID(source, sourceID, "")
	if !strings.HasPrefix(task.Chapter.ID, prefix) {
		return providerMedia{}, errors.New("進階片源分集資訊無效，請重新整理")
	}
	pageURL := task.Chapter.PageURL
	if pageURL == "" {
		pageURL = strings.TrimPrefix(task.Chapter.ID, prefix)
	}
	base := adultProviderBaseURL(source)
	if adultSafeURL(base, pageURL, source) == "" {
		return providerMedia{}, errors.New("進階片源播放頁網址無效")
	}
	pageResponses := &playbackResponseURLs{}
	requestContext := context.WithValue(ctx, playbackResponseURLsKey{}, pageResponses)
	requestContext = context.WithValue(requestContext, providerTextUserAgentKey{}, adultUserAgent)
	pageReferer := base + "/"
	if source == sourceMissAV {
		pageReferer = base + "/cn/"
	}
	body, err := d.fetchProviderText(requestContext, pageURL, pageReferer)
	if err != nil {
		return providerMedia{}, fmt.Errorf("%s 播放頁讀取失敗：%w", adultSourceName(source), err)
	}
	if actual, ok := pageResponses.values.Load(pageURL); ok {
		if finalURL, valid := actual.(string); valid && finalURL != "" {
			pageURL = finalURL
		}
	}

	mediaURL := adultFindMissAVMedia(body, pageURL)
	if mediaURL == "" || !isProviderHTTPMediaURL(mediaURL) {
		return providerMedia{}, fmt.Errorf("%s 目前沒有可用的 HLS 播放網址；站方可能要求驗證、封鎖請求或已變更播放器", adultSourceName(source))
	}
	credentials := &providerMediaCredentials{referer: pageURL, userAgent: adultUserAgent}
	media := providerMedia{
		URL: mediaURL, Referer: pageURL, credentials: credentials,
		StandardHTTP: runtime.GOOS == "android",
	}
	parsed, _ := url.Parse(mediaURL)
	if parsed != nil && strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") {
		return d.prepareWebProviderMedia(ctx, media, source, adultSourceName(source))
	}
	return media, nil
}

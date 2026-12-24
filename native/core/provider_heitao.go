package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const (
	heitaoBaseURL   = "https://heitaodj.com"
	heitaoUserAgent = "Mozilla/5.0 (Linux; Android 13; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"
	heitaoAgeCookie = "heitao_age_confirmed=1"
)

var (
	reHeitaoEpisodeHref   = regexp.MustCompile(`(?i)/index\.php/vod/play/id/(\d+)/sid/(\d+)/nid/(\d+)\.html`)
	reHeitaoPlayerRoute   = regexp.MustCompile(`(?i)/index\.php/vod/player/id/\d+/nid/(\d+)/sid/(\d+)\.html`)
	reHeitaoPlayerRouteID = regexp.MustCompile(`(?i)/index\.php/vod/player/id/(\d+)/nid/(\d+)/sid/(\d+)\.html`)
	reHeitaoEpisodeCount  = regexp.MustCompile(`^(\d+)集$`)
	reHeitaoSearchPage    = regexp.MustCompile(`(?i)/vod/search/page/(\d+)/wd/`)
)

type heitaoSeriesMeta struct {
	Type        any    `json:"@type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Image       any    `json:"image"`
}

type heitaoPlayerEntry struct {
	URL     string `json:"url"`
	Encrypt any    `json:"encrypt"`
}

func heitaoPageContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, providerTextCookieKey{}, heitaoAgeCookie)
}

func validHeitaoCategory(category string) bool {
	if category == "" {
		return true
	}
	return len(category) <= 6 && webProviderNumericID.MatchString(category)
}

func heitaoScriptText(node *html.Node) string {
	var builder strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode {
			builder.WriteString(child.Data)
		}
	}
	return strings.TrimSpace(builder.String())
}

func heitaoHasSeriesType(value any) bool {
	matches := func(raw string) bool {
		raw = strings.TrimSpace(strings.ToLower(raw))
		return raw == "tvseries" || strings.HasSuffix(raw, "/tvseries") || strings.HasSuffix(raw, "#tvseries")
	}
	switch typed := value.(type) {
	case string:
		return matches(typed)
	case []any:
		for _, item := range typed {
			if value, ok := item.(string); ok && matches(value) {
				return true
			}
		}
	}
	return false
}

func heitaoSeriesMetadata(document *html.Node) heitaoSeriesMeta {
	for _, script := range providerHTMLNodes(document, func(node *html.Node) bool {
		return node.Type == html.ElementNode && node.Data == "script" &&
			strings.Contains(strings.ToLower(providerHTMLAttr(node, "type")), "ld+json")
	}) {
		text := heitaoScriptText(script)
		if text == "" {
			continue
		}

		var list []heitaoSeriesMeta
		if json.Unmarshal([]byte(text), &list) == nil {
			for _, item := range list {
				if heitaoHasSeriesType(item.Type) {
					return item
				}
			}
			continue
		}

		var single heitaoSeriesMeta
		if json.Unmarshal([]byte(text), &single) == nil && heitaoHasSeriesType(single.Type) {
			return single
		}

		// Some sites wrap the series object in a Schema.org @graph array.
		var graph struct {
			Graph []heitaoSeriesMeta `json:"@graph"`
		}
		if json.Unmarshal([]byte(text), &graph) == nil {
			for _, item := range graph.Graph {
				if heitaoHasSeriesType(item.Type) {
					return item
				}
			}
		}
	}
	return heitaoSeriesMeta{}
}

func heitaoMetaDescription(document *html.Node) string {
	// Prefer Open Graph, then standard and Twitter description tags.
	for _, wanted := range []string{"og:description", "description", "twitter:description"} {
		for _, node := range providerHTMLNodes(document, func(node *html.Node) bool {
			return node.Type == html.ElementNode && node.Data == "meta"
		}) {
			name := strings.ToLower(strings.TrimSpace(firstNonEmpty(
				providerHTMLAttr(node, "property"),
				providerHTMLAttr(node, "name"),
			)))
			if name != wanted {
				continue
			}
			if description := providerHTMLPlainText(providerHTMLAttr(node, "content")); description != "" {
				return description
			}
		}
	}
	return ""
}

func heitaoSynopsis(document *html.Node, metadata heitaoSeriesMeta) string {
	candidates := []string{
		providerHTMLPlainText(fmt.Sprint(metadata.Description)),
		heitaoMetaDescription(document),
	}
	// Older pages sometimes put the synopsis in a visible detail block rather
	// than JSON-LD or a meta tag. Limit fallbacks to common detail containers.
	for _, className := range []string{
		"module-info-content",
		"detail-content",
		"detail-desc",
		"vod_content",
		"desc",
	} {
		if block := providerHTMLFirstClass(document, className); block != nil {
			candidates = append(candidates, providerHTMLText(block))
		}
	}
	for _, candidate := range candidates {
		if description := providerHTMLPlainText(candidate); description != "" {
			return truncate(description, 12000)
		}
	}
	return ""
}

func heitaoCategoryName(document *html.Node) string {
	for _, node := range providerHTMLNodes(document, func(node *html.Node) bool { return node.Data == "li" }) {
		text := strings.TrimSpace(providerHTMLText(node))
		if strings.HasPrefix(text, "分类：") {
			if name := strings.TrimSpace(strings.TrimPrefix(text, "分类：")); name != "" {
				return name
			}
		}
	}
	return ""
}

func heitaoTags(document *html.Node) []string {
	block := providerHTMLFirstClass(document, "detail-tags")
	if block == nil {
		return nil
	}
	var tags []string
	seen := map[string]bool{}
	for _, anchor := range providerHTMLNodes(block, func(node *html.Node) bool { return node.Data == "a" }) {
		value := strings.TrimSpace(providerHTMLText(anchor))
		if value == "" || len([]rune(value)) > 48 || seen[value] {
			continue
		}
		seen[value] = true
		tags = append(tags, value)
		if len(tags) >= 32 {
			break
		}
	}
	return tags
}

func heitaoEpisodeCount(remark string) int {
	match := reHeitaoEpisodeCount.FindStringSubmatch(strings.TrimSpace(remark))
	if len(match) < 2 {
		return 0
	}
	value, err := strconv.Atoi(match[1])
	if err != nil || value < 1 || value > 100000 {
		return 0
	}
	return value
}

func (d *Downloader) fetchHeitaoCategories(ctx context.Context) ([]nativeCategory, error) {
	site := d.providerBaseURL(sourceHeitao)
	document, pageURL, err := d.fetchProviderPage(heitaoPageContext(ctx), site+"/", site+"/", heitaoUserAgent)
	if err != nil {
		return nil, err
	}
	var categories []nativeCategory
	seen := map[string]bool{}
	for _, anchor := range providerHTMLNodes(document, func(node *html.Node) bool { return node.Data == "a" }) {
		action, values, valid := dsdRouteParameters(pageURL, providerHTMLAttr(anchor, "href"))
		id, name := values["id"], strings.TrimSpace(providerHTMLText(anchor))
		if !valid || action != "type" || !validHeitaoCategory(id) || id == "" || seen[id] || name == "" || len([]rune(name)) > 48 {
			continue
		}
		seen[id] = true
		categories = append(categories, nativeCategory{ID: id, Name: name})
		if len(categories) >= 32 {
			break
		}
	}
	if len(categories) == 0 {
		return nil, errors.New("黑桃未提供有效的內容分類")
	}
	return categories, nil
}

func heitaoImageCoverAddresses(image *html.Node, pageURL string) []string {
	if image == nil {
		return nil
	}
	var addresses []string
	for _, attribute := range []string{
		"src", "data-src", "data-original", "data-lazy-src",
		"data-original-src", "data-url", "data-echo", "data-lazyload",
		"data-lazy", "data-ks-lazyload", "data-image", "data-poster",
		"data-srcset", "srcset",
	} {
		value := strings.TrimSpace(providerHTMLAttr(image, attribute))
		if value == "" {
			continue
		}
		if strings.Contains(attribute, "srcset") {
			for _, candidate := range strings.Split(value, ",") {
				fields := strings.Fields(strings.TrimSpace(candidate))
				if len(fields) == 0 {
					continue
				}
				addresses = append(addresses, providerCoverAddresses(fields[0], pageURL)...)
			}
			continue
		}
		addresses = append(addresses, providerCoverAddresses(value, pageURL)...)
	}
	return nativeUniqueCoverAddresses(addresses...)
}

func parseHeitaoCards(document *html.Node, pageURL string) []Drama {
	items := []Drama{}
	seen := map[string]bool{}
	for _, card := range providerHTMLNodes(document, func(node *html.Node) bool {
		return node.Data == "a" && providerHTMLClass(node, "thumb")
	}) {
		action, values, valid := dsdRouteParameters(pageURL, providerHTMLAttr(card, "href"))
		id := values["id"]
		if !valid || action != "detail" || !webProviderNumericID.MatchString(id) || seen[id] {
			continue
		}
		title := strings.TrimSpace(providerHTMLAttr(card, "title"))
		for _, image := range providerHTMLNodes(card, func(node *html.Node) bool { return node.Data == "img" }) {
			if title == "" {
				title = strings.TrimSpace(providerHTMLAttr(image, "alt"))
			}
			if title != "" {
				break
			}
		}
		if title == "" {
			title = strings.TrimSpace(providerHTMLText(card))
		}
		if title == "" {
			continue
		}
		seen[id] = true
		var coverAddresses []string
		for _, image := range providerHTMLNodes(card, func(node *html.Node) bool { return node.Data == "img" }) {
			coverAddresses = append(coverAddresses, heitaoImageCoverAddresses(image, pageURL)...)
		}
		coverAddresses = nativeUniqueCoverAddresses(coverAddresses...)
		cover := firstNonEmpty(coverAddresses...)
		var coverCandidates []string
		if len(coverAddresses) > 1 {
			coverCandidates = append(coverCandidates, coverAddresses[1:]...)
		}
		remark := ""
		if label := providerHTMLFirstClass(card, "label"); label != nil {
			remark = truncate(providerHTMLText(label), 64)
		}
		drama := Drama{
			ID: providerDramaID(sourceHeitao, id), Source: sourceHeitao, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover, CoverCandidates: coverCandidates,
			ChannelName: "黑桃", CategoryName: "短剧", Remark: remark, Badge: remark,
		}
		if count := heitaoEpisodeCount(remark); count > 0 {
			drama.EpisodeCount, drama.TotalEpisode = count, count
		}
		items = append(items, drama)
		if len(items) >= 500 {
			break
		}
	}
	return items
}

func heitaoPageCount(document *html.Node, pageURL, category, query string, page int) int {
	pages := page
	for _, anchor := range providerHTMLNodes(document, func(node *html.Node) bool { return node.Data == "a" }) {
		href, value := providerHTMLAttr(anchor, "href"), ""
		if query != "" {
			if match := reHeitaoSearchPage.FindStringSubmatch(href); len(match) == 2 {
				value = match[1]
			}
		} else if action, values, valid := dsdRouteParameters(pageURL, href); valid && (action == "show" || action == "type") && values["id"] == category {
			value = values["page"]
		}
		if number, err := strconv.Atoi(value); err == nil && number > pages && number < 100000 {
			pages = number
		}
	}
	return pages
}

func heitaoCatalogAddress(site string, page int, category, query string) string {
	if query != "" {
		escaped := url.PathEscape(query)
		if page <= 1 {
			return site + "/index.php/vod/search/wd/" + escaped + ".html"
		}
		return fmt.Sprintf("%s/index.php/vod/search/page/%d/wd/%s.html", site, page, escaped)
	}
	show := site + "/index.php/vod/show"
	if category != "" {
		show += "/id/" + category
	}
	if page <= 1 {
		return show + ".html"
	}
	return fmt.Sprintf("%s/page/%d.html", show, page)
}

func (d *Downloader) fetchHeitaoCatalogPage(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	query = strings.TrimSpace(query)
	if page < 1 || page > 100000 || len(query) > 256 || !validHeitaoCategory(category) {
		return nil, false, errors.New("黑桃目錄查詢參數無效")
	}
	site := d.providerBaseURL(sourceHeitao)
	address := heitaoCatalogAddress(site, page, category, query)
	document, pageURL, err := d.fetchProviderPage(heitaoPageContext(ctx), address, site+"/", heitaoUserAgent)
	if err != nil {
		return nil, false, err
	}
	items := parseHeitaoCards(document, pageURL)
	pages := heitaoPageCount(document, pageURL, category, query, page)
	return items, pages > page, nil
}

func heitaoChapters(document *html.Node, site, sourceID string) []Chapter {
	type heitaoEpisode struct {
		sid   int
		nid   int
		title string
	}
	groups := map[int][]heitaoEpisode{}
	seen := map[string]bool{}
	for _, anchor := range providerHTMLNodes(document, func(node *html.Node) bool { return node.Data == "a" }) {
		match := reHeitaoEpisodeHref.FindStringSubmatch(providerHTMLAttr(anchor, "href"))
		if len(match) < 4 || match[1] != sourceID {
			continue
		}
		sid, sidErr := strconv.Atoi(match[2])
		nid, nidErr := strconv.Atoi(match[3])
		if sidErr != nil || nidErr != nil || sid < 1 || nid < 1 {
			continue
		}
		key := fmt.Sprintf("%d:%d", sid, nid)
		if seen[key] {
			continue
		}
		seen[key] = true
		title := strings.TrimSpace(providerHTMLText(anchor))
		if title == "" {
			title = fmt.Sprintf("第 %d 集", nid)
		}
		groups[sid] = append(groups[sid], heitaoEpisode{sid: sid, nid: nid, title: title})
	}
	var best []heitaoEpisode
	bestSid := 0
	for sid, items := range groups {
		if len(items) > len(best) || (len(items) == len(best) && sid < bestSid) {
			best, bestSid = items, sid
		}
	}
	// The most complete line is canonical; every other line's
	// same-nid route rides as an automatic-switch variant, so
	// a dead canonical line falls to the next line instead of
	// failing the episode (Chen 2026-12-24: 失效線路自動跳過
	// 換線、全失效正式失敗）. Lines never become extra episodes
	// and there is no manual line picker.
	otherSids := make([]int, 0, len(groups))
	for sid := range groups {
		if sid != bestSid {
			otherSids = append(otherSids, sid)
		}
	}
	sort.Ints(otherSids)
	chapters := make([]Chapter, 0, len(best))
	for _, item := range best {
		key := fmt.Sprintf("%d:%d", item.sid, item.nid)
		var variants []string
		for _, sid := range otherSids {
			for _, other := range groups[sid] {
				if other.nid == item.nid {
					variants = append(variants, fmt.Sprintf(
						"%s/index.php/vod/player/id/%s/nid/%d/sid/%d.html",
						site, sourceID, other.nid, other.sid))
					break
				}
			}
		}
		chapters = append(chapters, Chapter{
			ID:               providerChapterID(sourceHeitao, sourceID, key),
			Source:           sourceHeitao,
			Title:            truncate(item.title, 128),
			CurrentEpisode:   rawEpisode(item.nid),
			VideoURL:         "heitao-player://" + key,
			PageURL:          fmt.Sprintf("%s/index.php/vod/player/id/%s/nid/%d/sid/%d.html", site, sourceID, item.nid, item.sid),
			Referer:          site + "/",
			PlaybackVariants: variants,
		})
	}
	sortProviderChapters(chapters)
	return chapters
}

func (d *Downloader) fetchHeitaoDetail(ctx context.Context, sourceID string) (Drama, []Chapter, error) {
	if !webProviderNumericID.MatchString(sourceID) {
		return Drama{}, nil, errors.New("黑桃影片 ID 無效")
	}
	site := d.providerBaseURL(sourceHeitao)
	address := site + "/index.php/vod/detail/id/" + sourceID + ".html"
	document, pageURL, err := d.fetchProviderPage(heitaoPageContext(ctx), address, site+"/", heitaoUserAgent)
	if err != nil {
		return Drama{}, nil, err
	}
	meta := heitaoSeriesMetadata(document)
	name := strings.TrimSpace(meta.Name)
	if name == "" {
		if heading := providerHTMLFirstClass(document, "title"); heading != nil {
			name = strings.TrimSpace(providerHTMLText(heading))
		}
	}
	if name == "" {
		return Drama{}, nil, errors.New("黑桃詳情缺少劇名")
	}
	chapters := heitaoChapters(document, site, sourceID)
	if len(chapters) == 0 {
		return Drama{}, nil, errors.New("黑桃该剧暂无可播放分集")
	}
	coverAddresses := providerCoverAddresses(meta.Image, pageURL)
	if block := providerHTMLFirstClass(document, "albumDetailImg"); block != nil {
		for _, image := range providerHTMLNodes(block, func(node *html.Node) bool { return node.Data == "img" }) {
			coverAddresses = append(coverAddresses, heitaoImageCoverAddresses(image, pageURL)...)
		}
	}
	coverAddresses = nativeUniqueCoverAddresses(coverAddresses...)
	cover := firstNonEmpty(coverAddresses...)
	var coverCandidates []string
	if len(coverAddresses) > 1 {
		coverCandidates = append(coverCandidates, coverAddresses[1:]...)
	}
	description := heitaoSynopsis(document, meta)
	drama := Drama{
		ID: providerDramaID(sourceHeitao, sourceID), Source: sourceHeitao, SourceID: sourceID,
		Title: truncate(name, 512), Name: truncate(name, 512),
		Desc: description, Intro: description,
		Cover: cover, CoverURL: cover, CoverCandidates: coverCandidates, ChannelName: "黑桃",
		CategoryName: firstNonEmpty(heitaoCategoryName(document), "短剧"),
		Tags:         heitaoTags(document),
		TotalEpisode: len(chapters), EpisodeCount: len(chapters),
	}
	return drama, chapters, nil
}

func heitaoExactTitleKey(value string) string {
	value = strings.NewReplacer("　", " ", "（", "(", "）", ")").Replace(value)
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func heitaoExactCatalogID(items []Drama, title string) (string, bool) {
	wanted := heitaoExactTitleKey(title)
	if wanted == "" {
		return "", false
	}
	found := ""
	for _, item := range items {
		if heitaoExactTitleKey(item.DisplayTitle()) != wanted {
			continue
		}
		id := strings.TrimSpace(item.SourceID)
		if id == "" {
			_, id, _ = splitProviderDramaID(item.ID)
		}
		if !webProviderNumericID.MatchString(id) {
			continue
		}
		if found != "" && found != id {
			return "", false
		}
		found = id
	}
	return found, found != ""
}

func (d *Downloader) fetchHeitaoDetailWithFallback(
	ctx context.Context,
	stableSourceID string,
	lookupSourceID string,
	title string,
) (Drama, []Chapter, error) {
	stableSourceID = strings.TrimSpace(stableSourceID)
	lookupSourceID = firstNonEmpty(strings.TrimSpace(lookupSourceID), stableSourceID)
	raw, chapters, originalErr := d.fetchHeitaoDetail(ctx, lookupSourceID)
	if originalErr == nil {
		raw.ID = providerDramaID(sourceHeitao, stableSourceID)
		raw.Source = sourceHeitao
		raw.SourceID = lookupSourceID
		if lookupSourceID != stableSourceID {
			rekeyHeitaoChapters(chapters, lookupSourceID, stableSourceID)
		}
		return raw, chapters, nil
	}
	// Only repair a stale detail ID on a real 404. Other failures (timeouts,
	// access challenges, server errors) must remain visible.
	if ctx.Err() != nil ||
		!strings.Contains(strings.ToUpper(originalErr.Error()), "HTTP 404") ||
		!webProviderNumericID.MatchString(stableSourceID) ||
		strings.TrimSpace(title) == "" {
		return Drama{}, nil, originalErr
	}

	searchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var exactID string
	for page := 1; page <= 3; page++ {
		items, more, searchErr := d.fetchHeitaoCatalogPage(searchCtx, page, "", title)
		if searchErr != nil {
			return Drama{}, nil, originalErr
		}
		candidateID, unique := heitaoExactCatalogID(items, title)
		if unique {
			if exactID != "" && exactID != candidateID {
				return Drama{}, nil, originalErr
			}
			exactID = candidateID
		}
		if !more || len(items) == 0 {
			break
		}
	}
	if exactID == "" || exactID == lookupSourceID {
		return Drama{}, nil, originalErr
	}

	fresh, freshChapters, freshErr := d.fetchHeitaoDetail(searchCtx, exactID)
	if freshErr != nil {
		return Drama{}, nil, fmt.Errorf("%w；已找到同名新資料，但新詳情仍不可用：%v", originalErr, freshErr)
	}
	fresh.ID = providerDramaID(sourceHeitao, stableSourceID)
	fresh.Source = sourceHeitao
	fresh.SourceID = exactID
	rekeyHeitaoChapters(freshChapters, exactID, stableSourceID)
	return fresh, freshChapters, nil
}

func rekeyHeitaoChapters(chapters []Chapter, fromSourceID, stableSourceID string) {
	fromPrefix := providerChapterID(sourceHeitao, fromSourceID, "")
	toPrefix := providerChapterID(sourceHeitao, stableSourceID, "")
	for index := range chapters {
		if strings.HasPrefix(chapters[index].ID, fromPrefix) {
			chapters[index].ID = toPrefix + strings.TrimPrefix(chapters[index].ID, fromPrefix)
		}
	}
}

func heitaoPlayerRouteParts(raw, expectedSite string) (string, int, int, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return "", 0, 0, false
	}
	expected, err := url.Parse(expectedSite)
	if err != nil || !strings.EqualFold(parsed.Hostname(), expected.Hostname()) {
		return "", 0, 0, false
	}
	match := reHeitaoPlayerRouteID.FindStringSubmatch(parsed.Path)
	if len(match) != 4 || !webProviderNumericID.MatchString(match[1]) {
		return "", 0, 0, false
	}
	nid, nidErr := strconv.Atoi(match[2])
	sid, sidErr := strconv.Atoi(match[3])
	if nidErr != nil || sidErr != nil || nid < 1 || sid < 1 {
		return "", 0, 0, false
	}
	return match[1], sid, nid, true
}

func heitaoSeparateEpisode(key string) (int, int, bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	sid, sidErr := strconv.Atoi(parts[0])
	nid, nidErr := strconv.Atoi(parts[1])
	if sidErr != nil || nidErr != nil || sid < 1 || nid < 1 {
		return 0, 0, false
	}
	return sid, nid, true
}

func heitaoPlayerID(raw string) (int, int, bool) {
	match := reHeitaoPlayerRoute.FindStringSubmatch(raw)
	if len(match) < 3 {
		return 0, 0, false
	}
	nid, nidErr := strconv.Atoi(match[1])
	sid, sidErr := strconv.Atoi(match[2])
	if nidErr != nil || sidErr != nil || sid < 1 || nid < 1 {
		return 0, 0, false
	}
	return sid, nid, true
}

func heitaoReadPlayerConfig(body string) (heitaoPlayerEntry, error) {
	var entry heitaoPlayerEntry
	index := strings.Index(body, "player_aaaa")
	if index < 0 {
		if strings.Contains(body, "pw-gate") || strings.Contains(body, "data-pw-quota-vip") {
			return entry, errors.New("黑桃此內容為會員專享，無法播放")
		}
		return entry, errors.New("黑桃播放器未提供設定")
	}
	text := body[index:]
	open := strings.Index(text, "{")
	if open < 0 {
		return entry, errors.New("黑桃播放器設定無效")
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
		return entry, errors.New("黑桃播放器配置不完整")
	}
	if err := json.Unmarshal([]byte(text[open:end+1]), &entry); err != nil {
		return entry, fmt.Errorf("黑桃播放器設定解析失敗：%w", err)
	}
	if strings.TrimSpace(entry.URL) == "" {
		return entry, errors.New("黑桃此集目前沒有可用的播放網址")
	}
	return entry, nil
}

func heitaoDecryptMediaURL(raw string, encrypt int) (string, error) {
	raw = strings.TrimSpace(raw)
	switch encrypt {
	case 0:
		return raw, nil
	case 1:
		unescaped, err := url.PathUnescape(raw)
		if err != nil {
			return "", errors.New("黑桃播放網址解碼失敗")
		}
		return unescaped, nil
	case 2:
		decoded, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(raw)
		}
		if err != nil {
			return "", errors.New("黑桃播放網址解碼失敗")
		}
		unescaped, err := url.PathUnescape(string(decoded))
		if err != nil {
			return "", errors.New("黑桃播放網址解碼失敗")
		}
		return unescaped, nil
	default:
		return "", errors.New("黑桃播放網址使用的加密方式目前不受支援")
	}
}

func (d *Downloader) resolveHeitaoMedia(ctx context.Context, task Task) (providerMedia, error) {
	source, sourceID, valid := splitProviderDramaID(task.DramaID)
	prefix := providerChapterID(sourceHeitao, sourceID, "")
	if !valid || source != sourceHeitao || !webProviderNumericID.MatchString(sourceID) || !strings.HasPrefix(task.Chapter.ID, prefix) {
		return providerMedia{}, errors.New("黑桃播放集數資訊無效，請重新整理詳情")
	}
	site := d.providerBaseURL(sourceHeitao)
	actualSourceID := sourceID
	sid, nid, ok := heitaoSeparateEpisode(strings.TrimPrefix(task.Chapter.ID, prefix))
	if pageSourceID, pageSID, pageNID, found := heitaoPlayerRouteParts(task.Chapter.PageURL, site); found {
		actualSourceID, sid, nid, ok = pageSourceID, pageSID, pageNID, true
	} else if !ok {
		sid, nid, ok = heitaoPlayerID(task.Chapter.PageURL)
	}
	if !ok {
		return providerMedia{}, errors.New("黑桃播放集數資訊無效，請重新整理詳情")
	}
	// Same-episode lines in order: the canonical line first,
	// then each variant line the detail carried. A line whose
	// player page/config/stream is dead is skipped; only when
	// every line fails does the episode fail formally.
	type heitaoLine struct{ sid, nid int }
	lines := []heitaoLine{{sid, nid}}
	seenLine := map[heitaoLine]bool{{sid, nid}: true}
	for _, variant := range task.Chapter.PlaybackVariants {
		_, address := generalNewVariantParts(variant)
		variantID, variantSID, variantNID, found :=
			heitaoPlayerRouteParts(address, site)
		if !found || variantID != actualSourceID ||
			variantNID != nid {
			continue
		}
		line := heitaoLine{variantSID, variantNID}
		if !seenLine[line] {
			seenLine[line] = true
			lines = append(lines, line)
		}
	}
	pageContext := context.WithValue(ctx, providerTextUserAgentKey{}, heitaoUserAgent)
	pageContext = context.WithValue(pageContext, providerTextCookieKey{}, heitaoAgeCookie)
	var candidates []providerMedia
	var lastErr error
	for _, line := range lines {
		playerURL := fmt.Sprintf("%s/index.php/vod/player/id/%s/nid/%d/sid/%d.html", site, actualSourceID, line.nid, line.sid)
		playURL := fmt.Sprintf("%s/index.php/vod/play/id/%s/sid/%d/nid/%d.html", site, actualSourceID, line.sid, line.nid)
		body, err := d.fetchProviderText(pageContext, playerURL, playURL)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return providerMedia{}, ctx.Err()
			}
			continue
		}
		entry, err := heitaoReadPlayerConfig(body)
		if err != nil {
			lastErr = err
			continue
		}
		encrypt := 0
		switch value := entry.Encrypt.(type) {
		case float64:
			encrypt = int(value)
		case string:
			encrypt, _ = strconv.Atoi(strings.TrimSpace(value))
		case bool:
			if value {
				encrypt = 1
			}
		}
		address, err := heitaoDecryptMediaURL(entry.URL, encrypt)
		if err != nil {
			lastErr = err
			continue
		}
		address = resolveProviderURL(playerURL, address)
		if !isProviderHTTPMediaURL(address) {
			lastErr = errors.New("黑桃播放網址無效")
			continue
		}
		candidates = append(candidates, providerMedia{
			URL: address, Referer: site + "/",
			Label: fmt.Sprintf("線路%d", line.sid),
		})
	}
	if len(candidates) == 0 {
		if lastErr == nil {
			lastErr = errors.New("黑桃沒有可用的播放線路")
		}
		return providerMedia{}, lastErr
	}
	media := candidates[0]
	media.Variants = candidates[1:]
	return d.prepareWebProviderMediaWithFallback(ctx, media, sourceHeitao, "黑桃")
}

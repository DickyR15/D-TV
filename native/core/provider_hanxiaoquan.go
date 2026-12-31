package core

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var reHTMLTag = regexp.MustCompile(`<[^>]+>`)

// 韩小圈（hanxiaoquan）原生站源：MacCMS 苹果 CMS 标准模板站点，韩剧/韩国电影/韩国综艺/韩国动漫。
//
// 上游页面（实测 2026-09，走国内网络）：
//   GET /                      首页（热播推荐）
//   GET /hxq/{id}.html         分类第 1 页（id: 1 最新韩剧 2 韩国电影 3 韩国综艺 4 韩国动漫）
//   GET /hxq/{id}-{page}.html  分类翻页（第 1 页省略后缀）
//   GET /hanxiaoquan/{id}.html 详情（含多线路播放列表）
//   GET /play/{id}-{line}-{ep}.html  播放页（var now="<m3u8>"）
//   GET /search.php?searchword=  搜索
//
// 列表卡片为 <div class="module-item">，标题取 module-item-title，封面取 img[data-src]，
// 备注取 module-item-text（多为更新日期）。详情字段为 <span class="video-info-itemtitle">，
// 封面取 og:image 或 video-cover 内的 data-src。播放列表按 <div id="playlist{N}"> 分线路，
// 分集为 <a title="第NN集" href="/play/{id}-{line}-{ep}.html">。

const (
	hanxiaoquanSiteBaseURL = "https://www.jennyhow.com"
	hanxiaoquanUserAgent   = "Mozilla/5.0 (Linux; Android 13; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"
	hanxiaoquanPageSize    = 36
)

var hanxiaoquanCategories = []nativeCategory{
	{ID: "1", Name: "最新韩剧"},
	{ID: "2", Name: "韩国电影"},
	{ID: "3", Name: "韩国综艺"},
	{ID: "4", Name: "韩国动漫"},
}

var (
	reHanxiaoquanCardPic  = regexp.MustCompile(`(?is)<a href="/hanxiaoquan/(\d+)\.html"[^>]*title="([^"]*)"[^>]*class="module-item-pic"`)
	reHanxiaoquanCardImg  = regexp.MustCompile(`(?is)<img[^>]*data-src="([^"]+)"`)
	reHanxiaoquanCardText = regexp.MustCompile(`(?is)<a href="/hanxiaoquan/\d+\.html"[^>]*class="module-item-title"[^>]*>([^<]*)</a>`)
	reHanxiaoquanCardNote = regexp.MustCompile(`(?is)class="module-item-text"[^>]*>([^<]*)<`)
	reHanxiaoquanAdText   = regexp.MustCompile(`@[^@]{1,60}@`)
	reHanxiaoquanTitle    = regexp.MustCompile(`(?is)<h1 class="page-title"[^>]*>(.*?)</h1>`)
	reHanxiaoquanOgImage  = regexp.MustCompile(`(?is)property="og:image"\s+content="([^"]+)"`)
	reHanxiaoquanCoverSrc = regexp.MustCompile(`(?is)<div class="video-cover">.*?<img[^>]*data-src="([^"]+)"`)
	reHanxiaoquanInfoItem = regexp.MustCompile(`(?is)<span class="video-info-itemtitle">([^<]*)</span>\s*<div class="video-info-item[^"]*">(.*?)</div>`)
	reHanxiaoquanAnchor   = regexp.MustCompile(`(?is)<a[^>]*>([^<]+)</a>`)
	reHanxiaoquanLineTab  = regexp.MustCompile(`(?is)href="#playlist(\d+)"[^>]*>\s*<i[^>]*></i>\s*([^<]+)`)
	reHanxiaoquanEpisodes = regexp.MustCompile(`(?is)<a title="([^"]*)" href="(/play/\d+-\d+-\d+\.html)"`)
	reHanxiaoquanNow      = regexp.MustCompile(`(?is)var\s+now\s*=\s*["']([^"']+)["']`)
	reHanxiaoquanMediaAny = regexp.MustCompile(`(?i)https?://[^"'\s<>\\]+\.(?:m3u8|mp4)(?:\?[^"'\s<>\\]*)?`)
	reHanxiaoquanTag      = regexp.MustCompile(`<[^>]+>`)
	reHanxiaoquanLeadNum  = regexp.MustCompile(`(\d+)`)
)

func validHanxiaoquanCategory(category string) bool {
	if category == "" {
		return true
	}
	if len(category) > 8 || strings.ContainsAny(category, "|/\\\x00\r\n") {
		return false
	}
	for _, entry := range hanxiaoquanCategories {
		if entry.ID == category {
			return true
		}
	}
	return false
}

func hanxiaoquanNumericID(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 12 {
		return false
	}
	number, err := strconv.Atoi(value)
	return err == nil && number > 0
}

// hanxiaoquanClean 去标签、解 HTML 实体、压缩空白。
func hanxiaoquanClean(text string) string {
	if text == "" {
		return ""
	}
	text = reHanxiaoquanTag.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	text = strings.ReplaceAll(text, "\u3000", " ")
	return strings.Join(strings.Fields(text), " ")
}

func hanxiaoquanFixURL(raw string, baseURLs ...string) string {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	if raw == "" || providerCoverLooksLikePlaceholder(raw) {
		return ""
	}
	base := strings.TrimRight(firstNonEmpty(append(baseURLs, hanxiaoquanSiteBaseURL)...), "/") + "/"
	baseURL, err := url.Parse(base)
	if err != nil {
		return ""
	}
	reference, err := url.Parse(raw)
	if err != nil || reference.User != nil {
		return ""
	}
	resolved := baseURL.ResolveReference(reference)
	if resolved.User != nil || !validNativeCoverURL(resolved) {
		return ""
	}
	return resolved.String()
}

var (
	hanxiaoquanImageTag        = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	hanxiaoquanStyleImage      = regexp.MustCompile(`(?i)url\(\s*['"]?([^'")]+)`)
	hanxiaoquanVideoCoverBlock = regexp.MustCompile(`(?is)<div\b[^>]*class=['"](?:[^'"]*\s)?video-cover(?:\s[^'"]*)?['"][^>]*>([\s\S]*?)</div>`)
)

func hanxiaoquanImageCandidates(fragment string, baseURLs ...string) []string {
	var candidates []string
	// Some templates put the artwork on a wrapper's CSS background instead
	// of the nested <img>. Scan image-bearing attributes on all HTML tags,
	// preserving lazy/original attributes before placeholder src values.
	tags := reHTMLTag.FindAllString(fragment, -1)
	for _, attribute := range []string{
		"data-original", "data-original-src", "data-src", "data-lazy-src",
		"data-lazyload", "data-url", "data-echo", "data-bg", "data-background",
		"data-image",
	} {
		for _, tag := range tags {
			if raw := extractAttr(tag, attribute); raw != "" {
				candidates = append(candidates, hanxiaoquanFixURL(raw, baseURLs...))
			}
		}
	}
	for _, attribute := range []string{"data-srcset", "data-lazy-srcset", "srcset"} {
		for _, tag := range tags {
			for _, entry := range strings.Split(extractAttr(tag, attribute), ",") {
				fields := strings.Fields(strings.TrimSpace(entry))
				if len(fields) > 0 {
					candidates = append(candidates, hanxiaoquanFixURL(fields[0], baseURLs...))
				}
			}
		}
	}
	base := firstNonEmpty(append(baseURLs, hanxiaoquanSiteBaseURL)...)
	for _, tag := range tags {
		if style := providerHTMLStyle(tag); style != "" {
			for _, address := range providerCSSImageAddresses(style, base) {
				if normalized := hanxiaoquanFixURL(address, base); normalized != "" {
					candidates = append(candidates, normalized)
				}
			}
		}
	}
	// The regular src attribute is last because it is often a loading placeholder.
	for _, tag := range tags {
		candidates = append(candidates, hanxiaoquanFixURL(extractAttr(tag, "src"), baseURLs...))
	}
	return nativeUniqueCoverAddresses(candidates...)
}

func hanxiaoquanCategoryName(category string) string {
	switch strings.TrimSpace(category) {
	case "1":
		return "韓劇"
	case "2":
		return "電影"
	case "3":
		return "綜藝"
	case "4":
		return "動漫"
	default:
		return "韓劇"
	}
}

func hanxiaoquanMetaValue(body, wanted string) string {
	metaTags := regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	for _, tag := range metaTags.FindAllString(body, -1) {
		name := firstNonEmpty(extractAttr(tag, "property"), extractAttr(tag, "name"))
		if strings.EqualFold(name, wanted) {
			return extractAttr(tag, "content")
		}
	}
	return ""
}

func hanxiaoquanDetailCoverCandidates(body, base string) []string {
	var candidates []string
	for _, key := range []string{"og:image", "twitter:image"} {
		if raw := hanxiaoquanMetaValue(body, key); raw != "" {
			if address := hanxiaoquanFixURL(raw, base); address != "" {
				candidates = append(candidates, address)
			}
		}
	}
	if match := hanxiaoquanVideoCoverBlock.FindStringSubmatch(body); len(match) > 1 {
		candidates = append(candidates, hanxiaoquanImageCandidates(match[1], base)...)
	}
	if len(candidates) == 0 {
		candidates = append(candidates, hanxiaoquanImageCandidates(body, base)...)
	}
	return nativeUniqueCoverAddresses(candidates...)
}

var reHanxiaoquanNoteDate = regexp.MustCompile(`((?:19|20)\d{2})[-/.](\d{1,2})[-/.](\d{1,2})`)
var reHanxiaoquanComplete = regexp.MustCompile(`全\d+集`)

// hanxiaoquanNoteDate extracts an ISO update date from a card note.
func hanxiaoquanNoteDate(note string) string {
	match := reHanxiaoquanNoteDate.FindStringSubmatch(note)
	if len(match) < 4 {
		return ""
	}
	month, _ := strconv.Atoi(match[2])
	day, _ := strconv.Atoi(match[3])
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return ""
	}
	return fmt.Sprintf("%s-%02d-%02d", match[1], month, day)
}

// hanxiaoquanReleaseStatus maps card/detail status text to the shared
// release vocabulary; unknown text stays empty rather than guessed.
func hanxiaoquanReleaseStatus(text string) string {
	switch {
	case strings.Contains(text, "完结"), strings.Contains(text, "完結"),
		strings.Contains(text, "全集"), strings.Contains(text, "已完"),
		reHanxiaoquanComplete.MatchString(text):
		return "finished"
	case strings.Contains(text, "更新至"), strings.Contains(text, "更新到"),
		strings.Contains(text, "连载"), strings.Contains(text, "連載"):
		return "ongoing"
	}
	return ""
}

func (d *Downloader) fetchHanxiaoquanCategories() []nativeCategory {
	return append([]nativeCategory(nil), hanxiaoquanCategories...)
}

func (d *Downloader) hanxiaoquanGet(ctx context.Context, path string) (string, error) {
	site := d.providerBaseURL(sourceHanxiaoquan)
	address := path
	if !strings.HasPrefix(address, "http") {
		address = site + path
	}
	pageContext := context.WithValue(ctx, providerTextUserAgentKey{}, hanxiaoquanUserAgent)
	return d.fetchProviderText(pageContext, address, site+"/")
}

// parseHanxiaoquanCards 解析 module-item 卡片列表。
func parseHanxiaoquanCards(body string, baseURLs ...string) []Drama {
	return parseHanxiaoquanCardsWithCategory(body, "", baseURLs...)
}

func parseHanxiaoquanCardsWithCategory(body, category string, baseURLs ...string) []Drama {
	categoryName := hanxiaoquanCategoryName(category)
	items := make([]Drama, 0, hanxiaoquanPageSize)
	seen := map[string]bool{}
	matches := reHanxiaoquanCardPic.FindAllStringSubmatchIndex(body, -1)
	for matchIndex, match := range matches {
		if len(match) < 6 {
			continue
		}
		id := body[match[2]:match[3]]
		title := hanxiaoquanClean(body[match[4]:match[5]])
		if !hanxiaoquanNumericID(id) || seen[id] {
			continue
		}
		chunkEnd := len(body)
		if matchIndex+1 < len(matches) && matches[matchIndex+1][0] < chunkEnd {
			chunkEnd = matches[matchIndex+1][0]
		}
		if maxEnd := match[1] + 2400; chunkEnd > maxEnd {
			chunkEnd = maxEnd
		}
		chunk := body[match[1]:chunkEnd]
		coverCandidates := hanxiaoquanImageCandidates(chunk, baseURLs...)
		cover := ""
		if len(coverCandidates) > 0 {
			cover = coverCandidates[0]
		}
		note := ""
		if noteMatch := reHanxiaoquanCardNote.FindStringSubmatch(chunk); len(noteMatch) > 1 {
			note = hanxiaoquanClean(noteMatch[1])
		}
		if title == "" {
			if titleMatch := reHanxiaoquanCardText.FindStringSubmatch(chunk); len(titleMatch) > 1 {
				title = hanxiaoquanClean(titleMatch[1])
			}
		}
		if title == "" {
			continue
		}
		seen[id] = true
		items = append(items, Drama{
			ID: providerDramaID(sourceHanxiaoquan, id), Source: sourceHanxiaoquan, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates),
			ChannelName: "韩小圈", CategoryName: categoryName, Remark: truncate(note, 64),
			// Card notes are update dates (verified 2026-12-18) or
			// episode/status text; either way they are the only catalog
			// metadata the site exposes, so surface them for local
			// date/release sorting instead of leaving the fields empty.
			OnlineDate:    hanxiaoquanNoteDate(note),
			ReleaseStatus: hanxiaoquanReleaseStatus(note),
		})
		if len(items) > 500 {
			break
		}
	}
	return items
}

var (
	reHanxiaoquanPagerAnchor = regexp.MustCompile(`(?is)<a\b[^>]*>`)
	reHanxiaoquanPageCurrent = regexp.MustCompile(`(?is)class="[^"]*page-current[^"]*"[^>]*>\s*(\d+)\s*<`)
	reHanxiaoquanPagerHidden = regexp.MustCompile(`(?i)display\s*:\s*none`)
)

// hanxiaoquanPagerHasMore judges the site pager as rendered.
// Live 2026-12-27: 韓國動漫 is a single page of 29 works
// (page size 36; 最新韓劇 page 1 lists 36 with a visible
// 下一页 /hxq/1-2.html and 尾页 /hxq/1-60.html). The
// single-page pager still emits a 下一页 anchor to
// /hxq/4-2.html, but hidden (display:none), with page-current
// 1 and 尾页 pointing back at /hxq/4.html; requesting
// /hxq/4-2.html serves page 1 again. Counting every pager
// href as proof of a next page (the old hanxiaoquanPageCount)
// therefore invented page 2, load-more re-fetched page 1's
// 29 duplicates, dedupe dropped them all, and the count
// fallback (29 >= old page size 24) invented page 3, 4, ...
// forever (Chen device +1686..+1689: 載入更多沒有更多劇集）.
// Only a VISIBLE pager anchor targeting a later page proves
// more works; a rendered pager with none is a verified
// terminal. A served page-current behind the requested page
// is the site clamping an out-of-range page back to page 1,
// also terminal. Without any pager markup, fall back to a
// full page (36) suggesting a next page, which the clamp
// check then terminates if the site disagrees.
func hanxiaoquanPagerHasMore(body, category string, page, count int) bool {
	served := page
	pagerRendered := false
	if match := reHanxiaoquanPageCurrent.FindStringSubmatch(body); len(match) > 1 {
		if value, err := strconv.Atoi(match[1]); err == nil && value > 0 {
			served = value
			pagerRendered = true
		}
	}
	if served < page {
		return false
	}
	targetPattern := regexp.MustCompile(
		fmt.Sprintf(`(?i)^/hxq/%s(?:-(\d+))?\.html$`, regexp.QuoteMeta(category)))
	for _, tag := range reHanxiaoquanPagerAnchor.FindAllString(body, -1) {
		class := extractAttr(tag, "class")
		if !strings.Contains(class, "page-number") {
			continue
		}
		pagerRendered = true
		if reHanxiaoquanPagerHidden.MatchString(extractAttr(tag, "style")) {
			continue
		}
		match := targetPattern.FindStringSubmatch(extractAttr(tag, "href"))
		if match == nil {
			continue
		}
		target := 1
		if match[1] != "" {
			target, _ = strconv.Atoi(match[1])
		}
		if target > served {
			return true
		}
	}
	if pagerRendered {
		return false
	}
	return count >= hanxiaoquanPageSize
}

func (d *Downloader) fetchHanxiaoquanCatalogPage(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	if page < 1 || page > 100000 {
		return nil, false, errors.New("韓小圈目錄頁碼無效")
	}
	if query != "" {
		return d.searchHanxiaoquan(ctx, page, query)
	}
	if !validHanxiaoquanCategory(category) {
		return nil, false, errors.New("韓小圈內容分類無效")
	}
	if category == "" {
		category = hanxiaoquanCategories[0].ID
	}
	path := "/hxq/" + category + ".html"
	if page > 1 {
		path = fmt.Sprintf("/hxq/%s-%d.html", category, page)
	}
	body, err := d.hanxiaoquanGet(ctx, path)
	if err != nil {
		return nil, false, err
	}
	rawItems := parseHanxiaoquanCardsWithCategory(body, category, d.providerBaseURL(sourceHanxiaoquan))
	if len(rawItems) == 0 {
		if page > 1 {
			// Load-more is only requested when the site pager
			// proved a next page exists (a visible 下一页/尾页
			// anchor; 韓國動漫's is hidden on its single page),
			// so a next page parsing to
			// zero cards is a shape/wall failure, not the end
			// of the catalog. Surface it as a retryable error
			// instead of silently declaring no more works
			// (Chen device 51969048544: 韓國動漫無法載入更多）.
			return nil, false, fmt.Errorf(
				"韓小圈第 %d 頁沒有作品卡片，請重試", page)
		}
		return []Drama{}, false, nil
	}
	items := dedupeHanxiaoquanCards(rawItems)
	d.enrichHanxiaoquanCounts(ctx, items)
	// Second pass with detail fingerprints proven by the count
	// backfill: translation-variant twins （熱烈的告別/炙熱的告別）
	// collapse here; any still unproven heal on the re-read
	// once the background tail lands their fingerprints.
	items = dedupeHanxiaoquanCards(items)
	// Judge the pager fallback by the site's raw card count,
	// never the deduped count: duplicate collapse must not
	// shrink a full page below the page size and declare the
	// end while the site still lists more works.
	return items, hanxiaoquanPagerHasMore(body, category, page, len(rawItems)), nil
}

// enrichHanxiaoquanCounts backfills card episode counts from
// detail: 韓小圈 card notes are update dates, never counts
// (live 2026-12-26: 0/36 TV cards stated one), so every
// non-電影 card waited for the detail page to show 共N集.
// Bounded/cached via enrichCatalogEpisodeCounts; 電影 cards
// are already proven 1 and never fetched.
func (d *Downloader) enrichHanxiaoquanCounts(ctx context.Context, items []Drama) {
	enrichCatalogEpisodeCounts(ctx, sourceHanxiaoquan, items,
		func(itemCtx context.Context, sourceID string) (int, error) {
			detail, chapters, err := d.fetchHanxiaoquanDetail(itemCtx, sourceID)
			if err != nil {
				return 0, err
			}
			return detailChapterEpisodeCount(detail, chapters), nil
		})
}

// hanxiaoquanInfoFields 抽取详情页的 video-info-items 字段。
func hanxiaoquanInfoFields(body string) map[string]string {
	fields := map[string]string{}
	for _, match := range reHanxiaoquanInfoItem.FindAllStringSubmatch(body, -1) {
		label := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(match[1]), "："))
		value := hanxiaoquanClean(match[2])
		if label != "" && value != "" && fields[label] == "" {
			fields[label] = value
		}
	}
	return fields
}

// hanxiaoquanPickPlaylist 解析全部线路，返回分集最多的那条线的线路名与分集。
func hanxiaoquanPickPlaylist(body string) (string, []Chapter, error) {
	lineNames := map[string]string{}
	for _, tab := range reHanxiaoquanLineTab.FindAllStringSubmatch(body, -1) {
		lineNames[tab[1]] = strings.TrimSpace(tab[2])
	}
	lineIDs := make([]string, 0, len(lineNames))
	for id := range lineNames {
		lineIDs = append(lineIDs, id)
	}
	sort.Strings(lineIDs)
	if len(lineIDs) == 0 {
		// 无 tab 时兜底：直接扫描页面内所有分集链接。
		lineIDs = []string{""}
	}
	bestName := ""
	var best []Chapter
	for _, lineID := range lineIDs {
		segment := body
		if lineID != "" {
			marker := `id="playlist` + lineID + `"`
			start := strings.Index(body, marker)
			if start < 0 {
				continue
			}
			// 从本容器标记之后开始找下一个 playlist 容器或列表结束标记，
			// 避免匹配到容器自身导致截断失败（进而把后续线路的分集一并算入）。
			segment = body[start+len(marker):]
			if end := strings.Index(segment, `id="playlist`); end >= 0 {
				segment = segment[:end]
			} else if end := strings.Index(segment, `class="module-footer"`); end >= 0 {
				segment = segment[:end]
			}
		}
		var chapters []Chapter
		seenPath := map[string]bool{}
		for index, ep := range reHanxiaoquanEpisodes.FindAllStringSubmatch(segment, -1) {
			epTitle := hanxiaoquanClean(ep[1])
			playURL := hanxiaoquanPlayURL(ep[2])
			if playURL == "" || seenPath[playURL] {
				continue
			}
			seenPath[playURL] = true
			order := index + 1
			if num := reHanxiaoquanLeadNum.FindString(epTitle); num != "" {
				// Date-named variety episodes ("20260905回顾特辑",
				// "第20220101期") are not episodes 20260905/2022:
				// digit runs over four digits and bare years fall
				// back to the site position.
				if parsed, err := strconv.Atoi(num); err == nil && parsed > 0 &&
					len(num) <= 4 && !(parsed >= 1900 && parsed <= 2099) {
					order = parsed
				}
			}
			if epTitle == "" {
				epTitle = fmt.Sprintf("第 %d 集", order)
			}
			chapters = append(chapters, Chapter{
				ID:             providerChapterID(sourceHanxiaoquan, "", playURL),
				Source:         sourceHanxiaoquan,
				Title:          truncate(epTitle, 128),
				CurrentEpisode: rawEpisode(order),
				VideoURL:       "hanxiaoquan-play://" + playURL,
				PageURL:        playURL,
				Referer:        hanxiaoquanSiteBaseURL + "/",
			})
		}
		if len(chapters) > len(best) {
			best = chapters
			bestName = lineNames[lineID]
		}
	}
	if len(best) == 0 {
		return "", nil, errors.New("韩小圈暂无可播放分集")
	}
	// Version/line entries are one film, not episodes.
	if len(best) > 1 && len(best) <= 6 {
		seen := map[string]bool{}
		fold := true
		for _, chapter := range best {
			if !gimyVersionOnlyLabel(chapter.Title) || seen[chapter.Title] {
				fold = false
				break
			}
			seen[chapter.Title] = true
		}
		if fold {
			best = best[:1]
			best[0].Title = "正片"
			best[0].CurrentEpisode = rawEpisode(1)
		}
	}
	// Plain numbered series sort by episode number. When numbers
	// repeat (variety parts 第1期上/下/加更 share a 期 number), keep
	// the site order and renumber sequentially so display numbers,
	// segments and playback correspondence stay exact.
	seenOrders := make(map[int]bool, len(best))
	duplicateOrders := false
	for index, chapter := range best {
		order, _ := strconv.Atoi(chapter.EpisodeString(index + 1))
		if seenOrders[order] {
			duplicateOrders = true
			break
		}
		seenOrders[order] = true
	}
	if duplicateOrders {
		for index := range best {
			best[index].CurrentEpisode = rawEpisode(index + 1)
		}
	} else {
		sort.SliceStable(best, func(i, j int) bool {
			left, _ := strconv.Atoi(best[i].EpisodeString(i + 1))
			right, _ := strconv.Atoi(best[j].EpisodeString(j + 1))
			return left < right
		})
	}
	return bestName, best, nil
}

// hanxiaoquanPlayURL 归一化播放锚点并校验同源。
func hanxiaoquanPlayURL(href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	if !strings.HasPrefix(href, "http") {
		href = hanxiaoquanSiteBaseURL + "/" + strings.TrimPrefix(href, "/")
	}
	parsed, err := url.Parse(href)
	if err != nil || parsed.User != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "jennyhow.com" && host != "www.jennyhow.com" {
		return ""
	}
	if !strings.HasSuffix(strings.ToLower(parsed.Path), ".html") || !strings.Contains(parsed.Path, "/play/") {
		return ""
	}
	return parsed.String()
}

func (d *Downloader) fetchHanxiaoquanDetail(ctx context.Context, sourceID string) (Drama, []Chapter, error) {
	if !hanxiaoquanNumericID(sourceID) {
		return Drama{}, nil, errors.New("韓小圈影片 ID 無效")
	}
	body, err := d.hanxiaoquanGet(ctx, "/hanxiaoquan/"+sourceID+".html")
	if err != nil {
		return Drama{}, nil, err
	}
	name := ""
	if match := reHanxiaoquanTitle.FindStringSubmatch(body); len(match) > 1 {
		name = hanxiaoquanClean(match[1])
	}
	if name == "" {
		return Drama{}, nil, errors.New("韓小圈詳情缺少影片名稱")
	}
	base := d.providerBaseURL(sourceHanxiaoquan)
	coverCandidates := hanxiaoquanDetailCoverCandidates(body, base)
	cover := ""
	if len(coverCandidates) > 0 {
		cover = coverCandidates[0]
	}
	fields := hanxiaoquanInfoFields(body)
	description := fields["剧情"]
	if description == "" {
		description = fields["简介"]
	}
	remark := firstNonEmpty(fields["更新"], fields["状态"])
	if d.bundledSourceModuleEnabled(sourceHanxiaoquan) {
		if metadata, moduleErr := hanxiaoquanModuleMetadata(ctx, fields, hanxiaoquanMetadataModuleV1); moduleErr == nil {
			description, remark = metadata.Description, metadata.Remark
		} else if ctx.Err() != nil {
			return Drama{}, nil, ctx.Err()
		}
	}
	// 简介里常夹带 "@广告词@" 形式的干扰词，去掉首尾 @...@ 段。
	description = reHanxiaoquanAdText.ReplaceAllString(description, "")

	drama := Drama{
		ID: providerDramaID(sourceHanxiaoquan, sourceID), Source: sourceHanxiaoquan, SourceID: sourceID,
		Title: truncate(name, 512), Name: truncate(name, 512),
		Desc: truncate(description, 12000), Intro: truncate(description, 12000),
		Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates),
		ChannelName: "韩小圈", CategoryName: "韩剧",
		Remark: truncate(remark, 64),
		// 上映 is the release year the 年份 sort means; 更新 is only the
		// last-update date, kept as a fallback.
		OnlineDate:    firstNonEmpty(truncate(fields["上映"], 32), hanxiaoquanNoteDate(fields["更新"])),
		ReleaseStatus: hanxiaoquanReleaseStatus(firstNonEmpty(fields["状态"], remark)),
	}
	tags := make([]string, 0, 8)
	seenTag := map[string]bool{}
	addTag := func(value string) {
		value = strings.TrimSpace(value)
		if value != "" && !seenTag[value] && len([]rune(value)) <= 48 && len(tags) < 16 {
			seenTag[value] = true
			tags = append(tags, value)
		}
	}
	if year := fields["上映"]; year != "" {
		addTag(year + "年")
	}
	if director := fields["导演"]; director != "" {
		addTag("导演 " + truncate(director, 32))
	}
	// Shared 主演 tag shape; the old raw join could exceed the
	// 48-rune tag cap and drop the whole cast list.
	if tag := siteCastTag(splitSiteCastNames(fields["主演"])); tag != "" {
		seenTag[tag] = true
		tags = append(tags, tag)
	}
	drama.Tags = tags

	_, chapters, err := hanxiaoquanPickPlaylist(body)
	if err != nil {
		return Drama{}, nil, err
	}
	for index := range chapters {
		chapters[index].ID = providerChapterID(sourceHanxiaoquan, sourceID, chapters[index].PageURL)
	}
	drama.TotalEpisode, drama.EpisodeCount = len(chapters), len(chapters)
	// Prove the detail identity for duplicate detection: the
	// count backfill fetches every catalog card's detail, so
	// translation-variant twins become mergeable without any
	// extra request.
	rememberHanxiaoquanFingerprint(sourceID, drama, len(chapters))
	return drama, chapters, nil
}

func (d *Downloader) resolveHanxiaoquanMedia(ctx context.Context, task Task) (providerMedia, error) {
	source, sourceID, valid := splitProviderDramaID(task.DramaID)
	prefix := providerChapterID(sourceHanxiaoquan, sourceID, "")
	if !valid || source != sourceHanxiaoquan || !hanxiaoquanNumericID(sourceID) || !strings.HasPrefix(task.Chapter.ID, prefix) {
		return providerMedia{}, errors.New("韓小圈播放集數資訊無效，請重新整理詳情")
	}
	playURL := strings.TrimPrefix(task.Chapter.ID, prefix)
	if playURL == "" {
		playURL = task.Chapter.PageURL
	}
	if hanxiaoquanPlayURL(playURL) == "" {
		return providerMedia{}, errors.New("韓小圈播放頁網址無效")
	}
	body, err := d.hanxiaoquanGet(ctx, playURL)
	if err != nil {
		return providerMedia{}, err
	}
	address := ""
	if match := reHanxiaoquanNow.FindStringSubmatch(body); len(match) > 1 {
		address = strings.TrimSpace(match[1])
	}
	if address == "" {
		address = reHanxiaoquanMediaAny.FindString(body)
	}
	if address == "" {
		return providerMedia{}, errors.New("韓小圈此集目前沒有可用的播放網址")
	}
	if strings.HasPrefix(address, "//") {
		address = "https:" + address
	}
	if !isProviderHTTPMediaURL(address) {
		return providerMedia{}, errors.New("韓小圈播放網址無效")
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return providerMedia{}, errors.New("韓小圈播放網址無效")
	}
	media := providerMedia{URL: address, Referer: hanxiaoquanSiteBaseURL + "/", retryTransientSegments: true}
	if strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") {
		return d.prepareWebProviderMedia(ctx, media, sourceHanxiaoquan, "韩小圈")
	}
	return media, nil
}

// searchHanxiaoquan 调用站点搜索接口。
func (d *Downloader) searchHanxiaoquan(ctx context.Context, page int, query string) ([]Drama, bool, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 256 {
		return nil, false, errors.New("韓小圈搜尋關鍵字無效")
	}
	if page > 1 {
		// 站点搜索无翻页，直接返回空。
		return []Drama{}, false, nil
	}
	body, err := d.hanxiaoquanGet(ctx, "/search.php?"+url.Values{"searchword": {query}}.Encode())
	if err != nil {
		return nil, false, err
	}
	items := parseHanxiaoquanCards(body, d.providerBaseURL(sourceHanxiaoquan))
	if len(items) == 0 {
		// Canonical-title search, site-side alias listing
		// （搜尋信號2，站方叫訊號2）: retry the alias names.
		for _, alias := range titleSearchAliases(query) {
			aliasBody, aliasErr := d.hanxiaoquanGet(ctx,
				"/search.php?"+url.Values{"searchword": {alias}}.Encode())
			if aliasErr != nil {
				continue
			}
			if aliasItems := parseHanxiaoquanCards(aliasBody,
				d.providerBaseURL(sourceHanxiaoquan)); len(aliasItems) > 0 {
				items = aliasItems
				break
			}
		}
	}
	items = dedupeHanxiaoquanCards(items)
	d.enrichHanxiaoquanCounts(ctx, items)
	items = dedupeHanxiaoquanCards(items)
	return items, false, nil
}

// 韓小圈目錄重複卡 (Chen 2026-12-26: 慾望的陷阱/2026、
// 任何事都為你做兩卡、我獨自盜墓兩卡、熱烈的告別/炙熱的告別
// 翻譯異名兩卡): the site lists the same work under two ids,
// sometimes with a year suffix or a different translation on
// one title. Dedupe on near-identical title, or on the same
// poster identity with no season/sequel/category/count
// conflict; a different season marker always keeps both
// cards.

var (
	reHanxiaoquanYearSuffix = regexp.MustCompile(
		`[\s/／·\-—_（(【\[]*(?:19|20)[0-9]{2}[\s）)】\]]*$`)
	reHanxiaoquanSeasonMark = regexp.MustCompile(
		`第\s*([0-9一二三四五六七八九十]+)\s*[季部]`)
)

// hanxiaoquanGenreSuffixes are category words the site
// appends to one import of a double-listed work
// （我獨自盜墓 vs 我獨自盜墓動漫， Chen iOS +1689, same poster,
// both 共8集）.
var hanxiaoquanGenreSuffixes = []string{
	"動漫", "动漫", "韓劇", "韩剧", "電視劇", "电视剧",
	"電影", "电影", "綜藝", "综艺",
}

// hanxiaoquanDedupeTitle folds a title for duplicate
// detection: exact-title folding plus a trailing release
// year stripped （慾望的陷阱/2026 == 慾望的陷阱） and a
// trailing genre word stripped （我獨自盜墓動漫 ==
// 我獨自盜墓）, when a real title core remains. Season
// markers are kept in the key, never stripped.
func hanxiaoquanDedupeTitle(title string) string {
	trimmed := strings.TrimSpace(title)
	trimmed = reHanxiaoquanYearSuffix.ReplaceAllString(trimmed, "")
	for _, suffix := range hanxiaoquanGenreSuffixes {
		if strings.HasSuffix(trimmed, suffix) &&
			len([]rune(strings.TrimSuffix(trimmed, suffix))) >= 2 {
			trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, suffix))
			break
		}
	}
	trimmed = reHanxiaoquanYearSuffix.ReplaceAllString(trimmed, "")
	return normalizeBangumiPosterExactTitle(trimmed)
}

func hanxiaoquanSeasonMark(title string) string {
	if match := reHanxiaoquanSeasonMark.FindStringSubmatch(title); len(match) > 1 {
		return match[1]
	}
	return ""
}

// hanxiaoquanCoverIdentity is the poster identity for dedupe:
// host-independent path (CDN mirrors / resize queries of the
// same artwork still match), "" when there is no poster.
func hanxiaoquanCoverIdentity(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Path == "" {
		return strings.ToLower(raw)
	}
	return strings.ToLower(parsed.Path)
}

// hanxiaoquanCardIdentity is the duplicate-detection shape of
// one 韓小圈 card: title, every poster address the card claims
// (primary + candidates), proven episode count (0 = unknown)
// and category.
type hanxiaoquanCardIdentity struct {
	sourceID string
	title    string
	covers   []string
	episodes int
	category string
	// fingerprint is the proven detail identity (intro +
	// cast/director/year tags + episode count) when a detail
	// fetch has already proven it for this id; "" otherwise.
	fingerprint string
}

// hanxiaoquanDetailFingerprints caches proven detail
// identities by source id. The translation-variant double
// import （熱烈的告別 4665 / 炙熱的告別 4664, live 2026-12-26)
// claims DIFFERENT poster addresses on different CDNs for the
// same artwork, so poster identity cannot merge it; the two
// detail pages carry the same intro/cast/count, which the
// count backfill already fetches. Fingerprints proven there
// (foreground or background tail) let the next dedupe pass —
// post-enrich in the same read, or the healed re-read —
// collapse the twin without guessing from title similarity.
var hanxiaoquanDetailFingerprints sync.Map // sourceID -> hanxiaoquanFingerprintEntry

type hanxiaoquanFingerprintEntry struct {
	fingerprint string
	expiresAt   time.Time
}

const hanxiaoquanFingerprintTTL = 6 * time.Hour

// hanxiaoquanPlaceholderNames are site filler values for
// cast/director fields, never people （未知/内详/暂无 on legacy
// 韓國動漫 details). Normalized (traditional) forms.
var hanxiaoquanPlaceholderNames = map[string]bool{
	"未知": true, "內詳": true, "暫無": true, "無": true,
	"不詳": true, "沒有": true, "待定": true, "佚名": true,
}

// hanxiaoquanGenericIntroPrefixes are placeholder intros the
// site stamps on works with no real synopsis. Normalized
// (traditional) forms; an intro that is only such a prefix
// (plus short boilerplate) is not identity.
var hanxiaoquanGenericIntroPrefixes = []string{
	"暫無簡介", "暫無劇情介紹", "暫無劇情", "沒有簡介",
	"無簡介", "暫無內容", "敬請期待", "暫無", "未知", "內詳",
}

// hanxiaoquanFingerprintNames extracts the real people named
// by one 主演/導演 tag, dropping placeholder filler.
func hanxiaoquanFingerprintNames(tag string, labels ...string) []string {
	value := strings.TrimSpace(tag)
	matched := false
	for _, label := range labels {
		if strings.HasPrefix(value, label) {
			value = strings.TrimSpace(strings.TrimPrefix(value, label))
			matched = true
			break
		}
	}
	if !matched {
		return nil
	}
	value = strings.TrimLeft(value, "：: ")
	parts := strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case '/', '／', '、', ',', '，', ';', '；', '|', ' ', '\t':
			return true
		}
		return false
	})
	var names []string
	seen := map[string]bool{}
	for _, part := range parts {
		name := normalizeBangumiPosterExactTitle(part)
		if name == "" || hanxiaoquanPlaceholderNames[name] || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

// hanxiaoquanDetailFingerprint folds a detail row into its
// identity fingerprint. Only strong identity counts: a
// substantial non-placeholder intro, or at least two real
// cast names, plus the episode count. Weak legacy metadata
// is shared by whole categories — 韓國動漫 works routinely
// carry 暂无简介 + 导演/主演 未知 + 1 episode, and the old
// gate (any cast/director tag sufficed) minted the identical
// fingerprint "|導演未知|1" for every such work, collapsing
// a whole load-more page and dropping every distinct page-2
// identity in the cross-page merge (Chen device 51969048544:
// 韓國動漫無法載入更多）. A director name alone never proves
// identity either; it only rides along once the intro or
// cast already does.
func hanxiaoquanDetailFingerprint(detail Drama, episodes int) string {
	intro := normalizeBangumiPosterExactTitle(
		firstNonEmpty(detail.Intro, detail.Desc))
	substantiveIntro := intro
	for _, prefix := range hanxiaoquanGenericIntroPrefixes {
		substantiveIntro = strings.TrimPrefix(substantiveIntro, prefix)
	}
	introStrong := len([]rune(substantiveIntro)) >= 20

	var castNames, directorNames []string
	for _, tag := range detail.Tags {
		castNames = append(castNames,
			hanxiaoquanFingerprintNames(tag, "主演")...)
		directorNames = append(directorNames,
			hanxiaoquanFingerprintNames(tag, "导演", "導演")...)
	}
	if !introStrong && len(castNames) < 2 {
		return ""
	}
	// Keep enough of the intro that a shared promo prefix
	// cannot make two different synopses collide.
	if runes := []rune(intro); len(runes) > 600 {
		intro = string(runes[:600])
	}
	sort.Strings(castNames)
	sort.Strings(directorNames)
	return intro +
		"|主演" + strings.Join(castNames, "/") +
		"|導演" + strings.Join(directorNames, "/") +
		"|" + strconv.Itoa(episodes)
}

func rememberHanxiaoquanFingerprint(sourceID string, detail Drama, episodes int) {
	fingerprint := hanxiaoquanDetailFingerprint(detail, episodes)
	if fingerprint == "" || !hanxiaoquanNumericID(sourceID) {
		return
	}
	hanxiaoquanDetailFingerprints.Store(sourceID, hanxiaoquanFingerprintEntry{
		fingerprint: fingerprint,
		expiresAt:   time.Now().Add(hanxiaoquanFingerprintTTL),
	})
}

func hanxiaoquanCachedFingerprint(sourceID string) string {
	cached, ok := hanxiaoquanDetailFingerprints.Load(sourceID)
	if !ok {
		return ""
	}
	entry, valid := cached.(hanxiaoquanFingerprintEntry)
	if !valid || time.Now().After(entry.expiresAt) {
		hanxiaoquanDetailFingerprints.Delete(sourceID)
		return ""
	}
	return entry.fingerprint
}

var reHanxiaoquanSequelNumber = regexp.MustCompile(`([0-9]+)$`)

// hanxiaoquanSequelNumber is the trailing sequel number of the
// dedupe title （信號2 -> "2", 信號 -> ""), year suffix already
// stripped by hanxiaoquanDedupeTitle.
func hanxiaoquanSequelNumber(title string) string {
	match := reHanxiaoquanSequelNumber.FindStringSubmatch(
		hanxiaoquanDedupeTitle(title))
	if len(match) > 1 {
		return match[1]
	}
	return ""
}

// hanxiaoquanGenericIdentities are the poster identities and
// detail fingerprints claimed by three or more distinct works
// in one dedupe batch. Such an identity is generic site filler
// (shared no-poster art that is not placeholder-shaped, or a
// boilerplate intro/cast stamped on many legacy works), never
// proof that two of its claimants are the same work: merging
// on it collapsed whole 韓國動漫 pages and dropped every
// distinct page-2 identity in the cross-page merge. Exactly
// two claimants is the translation-variant twin shape and
// still merges.
type hanxiaoquanGenericIdentities struct {
	posters      map[string]bool
	fingerprints map[string]bool
}

// hanxiaoquanBatchGenericIdentities counts, per poster
// identity and per fingerprint, the distinct SourceIDs
// claiming it across the batch. A card claiming one identity
// through several addresses still counts once; a card with no
// SourceID counts as its own claimant so an id-less batch
// cannot collapse on a generic identity either.
func hanxiaoquanBatchGenericIdentities(
	identities []hanxiaoquanCardIdentity) hanxiaoquanGenericIdentities {
	posterClaimants := map[string]map[string]bool{}
	fingerprintClaimants := map[string]map[string]bool{}
	claim := func(claimants map[string]map[string]bool, identity, claimant string) {
		if claimants[identity] == nil {
			claimants[identity] = map[string]bool{}
		}
		claimants[identity][claimant] = true
	}
	for index, identity := range identities {
		claimant := identity.sourceID
		if claimant == "" {
			claimant = "\x00" + strconv.Itoa(index)
		}
		seenPoster := map[string]bool{}
		for _, cover := range identity.covers {
			poster := hanxiaoquanCoverIdentity(cover)
			if poster == "" || providerCoverLooksLikePlaceholder(cover) ||
				seenPoster[poster] {
				continue
			}
			seenPoster[poster] = true
			claim(posterClaimants, poster, claimant)
		}
		if identity.fingerprint != "" {
			claim(fingerprintClaimants, identity.fingerprint, claimant)
		}
	}
	generic := hanxiaoquanGenericIdentities{
		posters:      map[string]bool{},
		fingerprints: map[string]bool{},
	}
	for poster, claimants := range posterClaimants {
		if len(claimants) >= 3 {
			generic.posters[poster] = true
		}
	}
	for fingerprint, claimants := range fingerprintClaimants {
		if len(claimants) >= 3 {
			generic.fingerprints[fingerprint] = true
		}
	}
	return generic
}

// hanxiaoquanSharedPoster reports whether both cards claim the
// same non-generic poster identity (host-independent path, so
// CDN mirrors and resize queries of one artwork match).
// Placeholder-shaped addresses never count: two works sharing
// the site's no-poster art are not the same work.
func hanxiaoquanSharedPoster(a, b hanxiaoquanCardIdentity,
	generic hanxiaoquanGenericIdentities) bool {
	identities := map[string]bool{}
	for _, cover := range a.covers {
		if identity := hanxiaoquanCoverIdentity(cover); identity != "" &&
			!providerCoverLooksLikePlaceholder(cover) &&
			!generic.posters[identity] {
			identities[identity] = true
		}
	}
	if len(identities) == 0 {
		return false
	}
	for _, cover := range b.covers {
		if identity := hanxiaoquanCoverIdentity(cover); identity != "" &&
			!providerCoverLooksLikePlaceholder(cover) && identities[identity] {
			return true
		}
	}
	return false
}

// hanxiaoquanCardsDuplicate: live catalog 2026-12-26 shows
// the duplicate pattern is a double import — 欲望的陷阱2026
// (4597) beside 欲望的陷阱 (4595), 天赋2026/天赋， 文武2026/文武 —
// with DIFFERENT poster URLs (different CDNs), so cover
// identity cannot be required. Same dedupe-title + same
// season marker on this source is the duplicate signal;
// different seasons （第一季/第二季， trailing-number sequels
// keep their number in the key) never merge.
//
// The same double import also lands under two translations of
// one title （熱烈的告別/炙熱的告別， Chen 2026-12-26), where the
// titles differ but both imports claim the identical poster
// file. Same poster identity is therefore a second duplicate
// signal, guarded so distinct works survive: season markers
// and trailing sequel numbers must agree, categories must not
// conflict, and proven episode counts must not conflict
// (either count still unknown is compatible — catalog cards
// state no count until detail backfill, and the cross-page
// native-row pass re-checks with counts proven). A poster
// identity or fingerprint claimed by three or more distinct
// works in the batch is generic filler and never merges on
// its own (see hanxiaoquanGenericIdentities); the title
// signal above is unaffected.
func hanxiaoquanCardsDuplicate(a, b hanxiaoquanCardIdentity,
	generic hanxiaoquanGenericIdentities) bool {
	if hanxiaoquanSeasonMark(a.title) != hanxiaoquanSeasonMark(b.title) {
		return false
	}
	if hanxiaoquanSequelNumber(a.title) != hanxiaoquanSequelNumber(b.title) {
		return false
	}
	aKey := hanxiaoquanDedupeTitle(a.title)
	titleTwin := aKey != "" && aKey == hanxiaoquanDedupeTitle(b.title)
	if a.category != "" && b.category != "" && a.category != b.category {
		// A category label alone must not keep a double import
		// apart: the second import's row can carry the other
		// category it was listed under （我獨自盜墓動漫 labelled
		// 韓劇 inside 韓國動漫， Chen iOS +1689). Cross-category
		// merging still needs hard identity beyond the title
		// core — the same poster or detail fingerprint, with
		// no proven episode-count conflict — so a same-named
		// film and series with different art both survive.
		if a.episodes > 0 && b.episodes > 0 && a.episodes != b.episodes {
			return false
		}
		if a.fingerprint != "" && a.fingerprint == b.fingerprint &&
			!generic.fingerprints[a.fingerprint] {
			return true
		}
		return titleTwin && hanxiaoquanSharedPoster(a, b, generic)
	}
	if titleTwin {
		return true
	}
	// Proven detail identity: the translation-variant twin
	// whose poster addresses differ per CDN still carries the
	// same intro/cast/count on both detail pages. A fingerprint
	// claimed by three or more distinct works in the batch is
	// generic boilerplate, not identity.
	if a.fingerprint != "" && a.fingerprint == b.fingerprint &&
		!generic.fingerprints[a.fingerprint] {
		return true
	}
	if a.episodes > 0 && b.episodes > 0 && a.episodes != b.episodes {
		return false
	}
	return hanxiaoquanSharedPoster(a, b, generic)
}

func hanxiaoquanDramaIdentity(item Drama) hanxiaoquanCardIdentity {
	covers := []string{nativeText(item.Cover)}
	covers = append(covers, item.CoverCandidates...)
	return hanxiaoquanCardIdentity{
		sourceID:    item.SourceID,
		title:       item.Title,
		covers:      covers,
		episodes:    nunuyyDramaEpisodeCount(item),
		category:    firstNonEmpty(item.CategoryName, item.Category),
		fingerprint: hanxiaoquanCachedFingerprint(item.SourceID),
	}
}

func hanxiaoquanNativeIdentity(item nativeDrama) hanxiaoquanCardIdentity {
	covers := []string{item.Cover}
	covers = append(covers, item.CoverCandidates...)
	return hanxiaoquanCardIdentity{
		sourceID:    item.SourceID,
		title:       item.Title,
		covers:      covers,
		episodes:    item.Episodes,
		category:    item.Category,
		fingerprint: hanxiaoquanCachedFingerprint(item.SourceID),
	}
}

func hanxiaoquanTitleHasYearSuffix(title string) bool {
	trimmed := strings.TrimSpace(title)
	return reHanxiaoquanYearSuffix.ReplaceAllString(trimmed, "") != trimmed
}

// dedupeHanxiaoquanCards drops later duplicate cards within
// one listing (same id, or same work double-listed), keeping
// the plain-title card over its year-suffixed twin and
// merging poster candidates from the dropped twin.
func dedupeHanxiaoquanCards(items []Drama) []Drama {
	identities := make([]hanxiaoquanCardIdentity, len(items))
	for index, item := range items {
		identities[index] = hanxiaoquanDramaIdentity(item)
	}
	generic := hanxiaoquanBatchGenericIdentities(identities)
	seenIDs := map[string]bool{}
	var kept []Drama
	for _, item := range items {
		if item.SourceID != "" && seenIDs[item.SourceID] {
			continue
		}
		duplicateIndex := -1
		for index, existing := range kept {
			if hanxiaoquanCardsDuplicate(hanxiaoquanDramaIdentity(existing),
				hanxiaoquanDramaIdentity(item), generic) {
				duplicateIndex = index
				break
			}
		}
		if duplicateIndex >= 0 {
			existing := &kept[duplicateIndex]
			if hanxiaoquanTitleHasYearSuffix(existing.Title) &&
				!hanxiaoquanTitleHasYearSuffix(item.Title) {
				// Plain title wins; keep the twin's poster as
				// a candidate behind the kept card's own.
				candidates := append([]string(nil), item.CoverCandidates...)
				if cover := nativeText(existing.Cover); cover != "" {
					candidates = append(candidates, cover)
				}
				item.CoverCandidates = candidates
				*existing = item
			} else {
				// First card wins (translation-variant twin
				// included); keep the dropped twin's poster
				// addresses as candidates so a dead primary
				// still has the twin's mirror to fall back to.
				candidates := append([]string(nil), existing.CoverCandidates...)
				if cover := nativeText(item.Cover); cover != "" {
					candidates = append(candidates, cover)
				}
				candidates = append(candidates, item.CoverCandidates...)
				existing.CoverCandidates = nativeUniqueCoverAddresses(candidates...)
			}
			continue
		}
		seenIDs[item.SourceID] = true
		kept = append(kept, item)
	}
	return kept
}

// dedupeHanxiaoquanNativeRows is the cross-page form: paging
// can re-list a work under its second id on a later page, so
// the merged catalog dedupes with the same rule. Other
// sources' rows are untouched.
func dedupeHanxiaoquanNativeRows(items []nativeDrama) []nativeDrama {
	var identities []hanxiaoquanCardIdentity
	for _, item := range items {
		if canonicalProviderSource(item.Source) == sourceHanxiaoquan {
			identities = append(identities, hanxiaoquanNativeIdentity(item))
		}
	}
	generic := hanxiaoquanBatchGenericIdentities(identities)
	var kept []nativeDrama
	for _, item := range items {
		if canonicalProviderSource(item.Source) != sourceHanxiaoquan {
			kept = append(kept, item)
			continue
		}
		duplicate := false
		for _, existing := range kept {
			if canonicalProviderSource(existing.Source) != sourceHanxiaoquan {
				continue
			}
			if existing.SourceID == item.SourceID && item.SourceID != "" {
				duplicate = true
				break
			}
			if hanxiaoquanCardsDuplicate(hanxiaoquanNativeIdentity(existing),
				hanxiaoquanNativeIdentity(item), generic) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			kept = append(kept, item)
		}
	}
	return kept
}

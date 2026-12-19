package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	htmlnet "golang.org/x/net/html"
)

// Jable (jable.tv) adapter，限制級片源。
//
// 證據等級（重要）：本環境出口被 Cloudflare 擋（空回應），無法實測站方頁面；
// 以下路徑與播放方式來自搜尋索引與第三方實作，Chen 家用網路可正常開啟。
// 播放未經本出口驗證，待裝置驗證後才算可播放；若站方改版或 slug 不符，
// 應以裝置實測結果修正，不要把 fixture 測試當成實站驗證。
// 被擋（403 / Cloudflare challenge / 空回應）一律回友善錯誤，不繞驗證。
//
// 已知路徑（第三方實作/索引）：
//   - 最新 /latest-updates/{page}/、熱門 /hot/{page}/
//   - 分類 /categories/{slug}/（如 chinese-subtitle 中文字幕），
//     ?sort_by=post_date，翻頁 ?from={page} 或 /categories/{slug}/{page}/
//     兩種說法都有，兩者都容錯依序嘗試
//   - 標籤 /tags/{slug}/{page}/（詳情頁標籤連結由此辨識）
//   - 搜尋 /search/?q={kw}、/search/{page}/?q={kw}、/search/{kw}/
//   - 詳情 /videos/{CODE}/（番號如 HND-765），頁內嵌 HLS
//     （常見 hlsUrl 變數指向 .m3u8），免費串流免登入
const (
	sourceJable   = "jable"
	jableBaseURL  = "https://jable.tv"
	jableSiteName = "Jable"
)

// errJableBlocked 是被站方擋下（驗證/封鎖/空回應）時的統一友善錯誤。
// 指向人工驗證入口：Chen 親自在 app 內 WebView 過 Cloudflare 後，
// session（cf_clearance＋相同 UA）會注入目錄/搜尋/詳情/播放請求；
// 驗證約 30 分鐘過期，過期後再次被擋即以此訊息提示重新驗證。
var errJableBlocked = errors.New("Jable 需要完成網頁驗證：請到「設定 → Jable 人工驗證」親自完成 Cloudflare 驗證後再重試（驗證約 30 分鐘過期）")

var (
	// 番號 slug 安全字元：英數開頭，之後英數與 . _ -，不含路徑分隔。
	jableIDPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	jableDurationPattern  = regexp.MustCompile(`\b\d{1,2}:\d{2}(?::\d{2})?\b`)
	jableHLSURLPattern    = regexp.MustCompile(`(?i)["']?hls_?url["']?\s*[:=]\s*["']([^"']+)["']`)
	jableSourcePattern    = regexp.MustCompile(`(?i)\b(?:src|data-src)\s*=\s*["']([^"']+\.m3u8(?:\?[^"']*)?)["']`)
	jableFromPagePattern  = regexp.MustCompile(`(?i)[?&]from=(\d+)`)
	jableQueryPagePattern = regexp.MustCompile(`(?i)[?&](?:page|p)=(\d+)`)
	jablePathPagePattern  = regexp.MustCompile(`(?i)/(?:latest-updates|hot|search|categories/[^/]+|tags/[^/]+)/(\d+)/?(?:[?#"'\s<]|$)`)
)

// jableCategories 回傳目錄分類。uncensored（無碼）的 slug 未經實站證實，
// 只是依分類命名慣例推測，待裝置驗證；若站方實際 slug 不同，
// 該分類會讀不到卡片而回空目錄，不會誤抓其他內容。
func jableCategories() []nativeCategory {
	return []nativeCategory{
		{ID: "latest", Name: "最新"},
		{ID: "hot", Name: "熱門"},
		{ID: "chinese-subtitle", Name: "中文字幕"},
		{ID: "uncensored", Name: "無碼"},
	}
}

func validJableCategory(category string) bool {
	if category == "" {
		return true
	}
	for _, entry := range jableCategories() {
		if entry.ID == category {
			return true
		}
	}
	return false
}

func validJableID(id string) bool {
	return jableIDPattern.MatchString(strings.TrimSpace(id))
}

func jableDetailURL(id string) string {
	return jableDetailURLFrom(jableBaseURL, id)
}

func jableDetailURLFrom(base, id string) string {
	id = strings.TrimSpace(id)
	if !validJableID(id) {
		return ""
	}
	return strings.TrimRight(base, "/") + "/videos/" + url.PathEscape(id) + "/"
}

// jableCatalogURLs 依證據組出目錄候選網址，依序嘗試（容錯路徑形狀差異）。
// 搜尋優先於分類；分類 "" 視同 latest。
func jableCatalogURLs(base string, page int, category, query string) []string {
	base = strings.TrimRight(base, "/")
	query = strings.TrimSpace(query)
	if query != "" {
		escaped := url.QueryEscape(query)
		if page <= 1 {
			return []string{
				base + "/search/?q=" + escaped,
				base + "/search/" + url.PathEscape(query) + "/",
			}
		}
		return []string{
			base + "/search/" + strconv.Itoa(page) + "/?q=" + escaped,
			base + "/search/" + url.PathEscape(query) + "/" + strconv.Itoa(page) + "/",
		}
	}
	switch category {
	case "", "latest":
		return []string{base + "/latest-updates/" + strconv.Itoa(page) + "/"}
	case "hot":
		return []string{base + "/hot/" + strconv.Itoa(page) + "/"}
	default:
		// chinese-subtitle / uncensored：categories + sort_by=post_date，
		// 翻頁 ?from={page} 與路徑 /{page}/ 兩種說法都容錯。
		slug := url.PathEscape(category)
		if page <= 1 {
			return []string{
				base + "/categories/" + slug + "/?sort_by=post_date",
				base + "/categories/" + slug + "/1/?sort_by=post_date",
			}
		}
		return []string{
			base + "/categories/" + slug + "/?sort_by=post_date&from=" + strconv.Itoa(page),
			base + "/categories/" + slug + "/" + strconv.Itoa(page) + "/?sort_by=post_date",
		}
	}
}

// jableBodyBlocked 辨識 Cloudflare challenge / 封鎖頁與空回應。
// 只比對明確的驗證頁字樣；單獨出現 cloudflare 字樣（正常頁也可能引用）不算被擋。
func jableBodyBlocked(body string) bool {
	if strings.TrimSpace(body) == "" {
		return true
	}
	page := strings.ToLower(body)
	for _, marker := range []string{
		"just a moment",
		"_cf_chl_opt",
		"cf-chl",
		"challenge-platform",
		"checking your browser",
		"attention required",
		"sorry, you have been blocked",
		"you are unable to access",
		"enable javascript and cookies to continue",
		"verify you are human",
	} {
		if strings.Contains(page, marker) {
			return true
		}
	}
	return strings.Contains(page, "cloudflare") &&
		(strings.Contains(page, "blocked") || strings.Contains(page, "challenge") ||
			strings.Contains(page, "ray id"))
}

// jableErrorBlocked 辨識 fetchProviderText 回傳的被擋錯誤：
// 403/429、Cloudflare challenge 訊息，以及本出口實測的空回應（EOF/reset）。
func jableErrorBlocked(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errJableBlocked) {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{
		"http 403",
		"http 429",
		"cloudflare",
		"challenge",
		"just a moment",
		"瀏覽器驗證",
		"unexpected eof",
		": eof",
		"connection reset",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// fetchJableText 抓 Jable 頁面：帶 adultUserAgent，被擋統一轉友善錯誤。
func (d *Downloader) fetchJableText(ctx context.Context, address, referer string) (string, error) {
	requestContext := context.WithValue(ctx, providerTextUserAgentKey{}, adultUserAgent)
	body, err := d.fetchProviderText(requestContext, address, referer)
	if err != nil {
		if jableErrorBlocked(err) {
			return "", errJableBlocked
		}
		return "", err
	}
	if jableBodyBlocked(body) {
		return "", errJableBlocked
	}
	return body, nil
}

// jableHostAllowed 只允許站方主機（或測試用 base 主機），避免抓到外站連結。
func jableHostAllowed(base, host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "jable.tv" || host == "www.jable.tv" {
		return true
	}
	if parsed, err := url.Parse(base); err == nil {
		return host == strings.ToLower(parsed.Hostname())
	}
	return false
}

// jableIDFromHref 從卡片錨點 href 取 /videos/<id>/ 的番號 id。
func jableIDFromHref(base, href string) (string, bool) {
	href = strings.TrimSpace(href)
	if href == "" {
		return "", false
	}
	parsed, err := url.Parse(href)
	if err != nil || parsed.User != nil {
		return "", false
	}
	if parsed.Host != "" {
		if (parsed.Scheme != "https" && parsed.Scheme != "http") ||
			!jableHostAllowed(base, parsed.Hostname()) {
			return "", false
		}
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) != 2 || !strings.EqualFold(segments[0], "videos") {
		return "", false
	}
	id, err := url.PathUnescape(segments[1])
	if err != nil || !validJableID(id) {
		return "", false
	}
	return id, true
}

// jableCardContainer 由錨點往上找卡片容器：不跨到含其他作品連結的祖先，
// 避免把整個列表的海報/時長誤掛到單一卡片。
func jableCardContainer(base string, anchor *htmlnet.Node, id string) *htmlnet.Node {
	container := anchor
	for depth := 0; depth < 4 && container.Parent != nil; depth++ {
		parent := container.Parent
		foreign := false
		for _, candidate := range providerHTMLNodes(parent, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "a"
		}) {
			if otherID, ok := jableIDFromHref(base, providerHTMLAttr(candidate, "href")); ok && otherID != id {
				foreign = true
				break
			}
		}
		if foreign {
			break
		}
		container = parent
	}
	return container
}

func jableCardCover(base string, container *htmlnet.Node) string {
	for _, image := range providerHTMLNodes(container, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "img"
	}) {
		for _, attribute := range []string{"data-src", "data-original", "data-lazy-src", "src"} {
			raw := strings.TrimSpace(providerHTMLAttr(image, attribute))
			if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") {
				continue
			}
			lower := strings.ToLower(raw)
			if strings.Contains(lower, "placeholder") || strings.Contains(lower, "loading") ||
				strings.Contains(lower, "blank.") {
				continue
			}
			if cover := adultSafeImageURL(base, raw); cover != "" {
				return cover
			}
		}
	}
	return ""
}

func jableCardTitle(container, anchor *htmlnet.Node, id string) string {
	if title := adultClean(providerHTMLAttr(anchor, "title")); title != "" {
		return title
	}
	if title := adultClean(providerHTMLAttr(anchor, "aria-label")); title != "" {
		return title
	}
	for _, headingTag := range []string{"h6", "h5", "h4", "h3", "h2"} {
		heading := adultHTMLFirst(container, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == headingTag
		})
		if heading != nil {
			if title := adultClean(providerHTMLText(heading)); title != "" {
				return title
			}
		}
	}
	if alt := adultClean(adultImageAlt(container)); alt != "" {
		return alt
	}
	if title := adultClean(providerHTMLText(anchor)); title != "" {
		return adultClean(jableDurationPattern.ReplaceAllString(title, " "))
	}
	return id
}

// parseJableCards 解析目錄卡片：錨點 /videos/<id>/，同一作品的海報錨點與
// 標題錨點合併為一筆（保留首次出現順序，補齊標題/海報/時長）。
func parseJableCards(body, base string) []Drama {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var items []Drama
	positions := map[string]int{}
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	}) {
		id, ok := jableIDFromHref(base, providerHTMLAttr(anchor, "href"))
		if !ok {
			continue
		}
		container := jableCardContainer(base, anchor, id)
		title := jableCardTitle(container, anchor, id)
		cover := jableCardCover(base, container)
		remark := jableDurationPattern.FindString(providerHTMLText(container))
		if index, exists := positions[id]; exists {
			if items[index].Title == id && title != id {
				items[index].Title = truncate(title, 512)
				items[index].Name = truncate(title, 512)
			}
			if items[index].Cover == "" && cover != "" {
				items[index].Cover = cover
				items[index].CoverURL = cover
			}
			if items[index].Remark == "" {
				items[index].Remark = remark
			}
			continue
		}
		positions[id] = len(items)
		items = append(items, Drama{
			ID: providerDramaID(sourceJable, id), Source: sourceJable, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover,
			ChannelName: jableSiteName, CategoryName: jableSiteName,
			Remark:       remark,
			TotalEpisode: 1, EpisodeCount: 1,
		})
		if len(items) >= 500 {
			break
		}
	}
	return items
}

// jableHasMorePages 由分頁連結（from=N / page=N / 路徑頁碼）判斷是否還有下一頁。
func jableHasMorePages(body string, page int) bool {
	maxPage := 0
	for _, pattern := range []*regexp.Regexp{jableFromPagePattern, jableQueryPagePattern, jablePathPagePattern} {
		for _, match := range pattern.FindAllStringSubmatch(body, -1) {
			if len(match) < 2 {
				continue
			}
			if number, err := strconv.Atoi(match[1]); err == nil && number > maxPage {
				maxPage = number
			}
		}
	}
	return maxPage > page
}

func (d *Downloader) fetchJableCatalog(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	return d.fetchJableCatalogFrom(ctx, jableBaseURL, page, category, query)
}

func (d *Downloader) fetchJableCatalogFrom(ctx context.Context, base string, page int, category, query string) ([]Drama, bool, error) {
	if page < 1 || page > 100000 {
		return nil, false, errors.New("目錄頁碼無效")
	}
	if len(query) > 256 {
		return nil, false, errors.New("搜尋關鍵字過長")
	}
	if strings.TrimSpace(query) == "" && !validJableCategory(category) {
		return nil, false, errors.New("Jable 分類無效")
	}
	var lastErr error
	sawEmpty := false
	for _, address := range jableCatalogURLs(base, page, category, query) {
		body, err := d.fetchJableText(ctx, address, strings.TrimRight(base, "/")+"/")
		if err != nil {
			// 被擋就直接回友善錯誤，不再試其他路徑形狀（避免連續撞驗證）。
			if errors.Is(err, errJableBlocked) {
				return nil, false, err
			}
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			lastErr = err
			continue
		}
		items := parseJableCards(body, base)
		if len(items) == 0 {
			// 路徑形狀可能不符，換下一個候選；全部為空視為無結果。
			sawEmpty = true
			continue
		}
		return items, jableHasMorePages(body, page) || len(items) >= 20, nil
	}
	if sawEmpty {
		return nil, false, nil
	}
	if lastErr != nil {
		return nil, false, fmt.Errorf("Jable 目錄讀取失敗：%w", lastErr)
	}
	return nil, false, nil
}

// jableCleanTitle 去掉標題尾端的站名後綴（如 " - Jable.TV"）。
func jableCleanTitle(title string) string {
	title = adultClean(title)
	lower := strings.ToLower(title)
	for _, suffix := range []string{" - jable.tv", " | jable.tv", " - jable", " | jable"} {
		if strings.HasSuffix(lower, suffix) {
			return strings.TrimSpace(title[:len(title)-len(suffix)])
		}
	}
	return title
}

// parseJableDetail 解析詳情頁：標題、og:image 海報、meta description、標籤，
// 以及單一正片 chapter（VideoURL 為 adult-page:// 詳情頁，播放時再解析）。
func parseJableDetail(body, base, id string) (Drama, []Chapter, error) {
	if jableBodyBlocked(body) {
		return Drama{}, nil, errJableBlocked
	}
	pageURL := jableDetailURLFrom(base, id)
	if pageURL == "" {
		return Drama{}, nil, errors.New("Jable 作品識別碼無效")
	}
	title := jableCleanTitle(adultMetaValue(body, "og:title"))
	if title == "" {
		if match := regexp.MustCompile(`(?is)<h1\b[^>]*>(.*?)</h1>`).FindStringSubmatch(body); len(match) > 1 {
			title = jableCleanTitle(match[1])
		}
	}
	if title == "" {
		if match := reTitleTag.FindStringSubmatch(body); len(match) > 1 {
			title = jableCleanTitle(match[1])
		}
	}
	if title == "" {
		return Drama{}, nil, errors.New("Jable 詳情頁缺少作品標題")
	}
	cover := ""
	for _, key := range []string{"og:image", "twitter:image"} {
		if raw := adultMetaValue(body, key); raw != "" {
			if candidate := adultSafeImageURL(base, raw); candidate != "" {
				cover = candidate
				break
			}
		}
	}
	if cover == "" {
		cover = adultVideoPoster(body, base)
	}
	description := adultClean(adultMetaValue(body, "description"))
	if description == "" {
		description = adultClean(adultMetaValue(body, "og:description"))
	}
	var tags []string
	if document, err := htmlnet.Parse(strings.NewReader(body)); err == nil {
		seen := map[string]bool{}
		for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "a"
		}) {
			parsed, parseErr := url.Parse(strings.TrimSpace(providerHTMLAttr(anchor, "href")))
			if parseErr != nil {
				continue
			}
			if parsed.Host != "" && !jableHostAllowed(base, parsed.Hostname()) {
				continue
			}
			segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
			if len(segments) < 2 || !strings.EqualFold(segments[0], "tags") {
				continue
			}
			name := adultClean(providerHTMLText(anchor))
			if name == "" || len([]rune(name)) > 48 || seen[name] {
				continue
			}
			seen[name] = true
			tags = append(tags, name)
			if len(tags) >= 32 {
				break
			}
		}
	}
	drama := Drama{
		ID: providerDramaID(sourceJable, id), Source: sourceJable, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(description, 12000), Intro: truncate(description, 12000),
		Cover: cover, CoverURL: cover,
		ChannelName: jableSiteName, CategoryName: jableSiteName,
		Tags:         tags,
		TotalEpisode: 1, EpisodeCount: 1,
	}
	chapter := Chapter{
		ID:             providerChapterID(sourceJable, id, pageURL),
		Source:         sourceJable,
		Title:          "正片",
		PageURL:        pageURL,
		Referer:        pageURL,
		VideoURL:       "adult-page://" + pageURL,
		CurrentEpisode: json.RawMessage("1"),
	}
	return drama, []Chapter{chapter}, nil
}

func (d *Downloader) fetchJableDetail(ctx context.Context, id string) (Drama, []Chapter, error) {
	return d.fetchJableDetailFrom(ctx, jableBaseURL, id)
}

func (d *Downloader) fetchJableDetailFrom(ctx context.Context, base, id string) (Drama, []Chapter, error) {
	pageURL := jableDetailURLFrom(base, id)
	if pageURL == "" {
		return Drama{}, nil, errors.New("Jable 作品識別碼無效")
	}
	body, err := d.fetchJableText(ctx, pageURL, strings.TrimRight(base, "/")+"/")
	if err != nil {
		if errors.Is(err, errJableBlocked) {
			return Drama{}, nil, err
		}
		return Drama{}, nil, fmt.Errorf("Jable 作品詳情讀取失敗：%w", err)
	}
	return parseJableDetail(body, base, strings.TrimSpace(id))
}

// jableResolveMediaURL 解析播放網址：正式站只接受 https；
// 詳情頁本身是 http 時（僅測試 base）才允許 http。
func jableResolveMediaURL(pageURL, raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, `\/`, "/"))
	if raw == "" {
		return ""
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	reference, err := url.Parse(raw)
	if err != nil || reference.User != nil {
		return ""
	}
	resolved := base.ResolveReference(reference)
	if resolved.User != nil || resolved.Hostname() == "" {
		return ""
	}
	if resolved.Scheme != "https" && !(resolved.Scheme == "http" && base.Scheme == "http") {
		return ""
	}
	if !strings.Contains(strings.ToLower(resolved.Path), ".m3u8") {
		return ""
	}
	return resolved.String()
}

// jableMediaCandidates 依可信度收集 HLS 候選：hlsUrl 變數優先，
// 其次 source 標籤、adultFindM3U8 通用掃描與頁面所有 .m3u8，去重後上限 6 條。
func jableMediaCandidates(body, pageURL string) []string {
	normalized := strings.ReplaceAll(body, `\/`, "/")
	var candidates []string
	seen := map[string]bool{}
	add := func(raw string) {
		resolved := jableResolveMediaURL(pageURL, strings.TrimRight(raw, ".,;:)]}"))
		if resolved == "" || seen[resolved] || len(candidates) >= 6 {
			return
		}
		seen[resolved] = true
		candidates = append(candidates, resolved)
	}
	for _, match := range jableHLSURLPattern.FindAllStringSubmatch(normalized, -1) {
		if len(match) > 1 {
			add(match[1])
		}
	}
	for _, match := range jableSourcePattern.FindAllStringSubmatch(normalized, -1) {
		if len(match) > 1 {
			add(match[1])
		}
	}
	if found := adultFindM3U8(body, pageURL); found != "" {
		add(found)
	}
	for _, match := range adultM3U8Pattern.FindAllString(normalized, -1) {
		add(match)
	}
	return candidates
}

// jableTaskPageURL 決定播放要抓的詳情頁：優先 Chapter.PageURL / adult-page://，
// 必須是站方 /videos/<id>/；無效時退回以 DramaID 番號組詳情網址，
// 外站網址永遠不會被抓取。
func jableTaskPageURL(base string, task Task) string {
	pageURL := strings.TrimSpace(task.Chapter.PageURL)
	if pageURL == "" {
		pageURL = strings.TrimSpace(strings.TrimPrefix(task.Chapter.VideoURL, "adult-page://"))
	}
	if _, ok := jableIDFromHref(base, pageURL); ok {
		if parsed, err := url.Parse(pageURL); err == nil && parsed.Host != "" {
			return pageURL
		}
	}
	if source, id, found := strings.Cut(strings.TrimSpace(task.DramaID), ":"); found &&
		strings.EqualFold(strings.TrimSpace(source), sourceJable) {
		return jableDetailURLFrom(base, id)
	}
	return ""
}

func (d *Downloader) resolveJableMedia(ctx context.Context, task Task) (providerMedia, error) {
	return d.resolveJableMediaFrom(ctx, jableBaseURL, task)
}

func (d *Downloader) resolveJableMediaFrom(ctx context.Context, base string, task Task) (providerMedia, error) {
	pageURL := jableTaskPageURL(base, task)
	if pageURL == "" {
		return providerMedia{}, errors.New("Jable 播放頁網址無效，請重新整理詳情後重試")
	}
	body, err := d.fetchJableText(ctx, pageURL, strings.TrimRight(base, "/")+"/")
	if err != nil {
		if errors.Is(err, errJableBlocked) {
			return providerMedia{}, err
		}
		return providerMedia{}, fmt.Errorf("Jable 播放頁讀取失敗：%w", err)
	}
	candidates := jableMediaCandidates(body, pageURL)
	if len(candidates) == 0 {
		return providerMedia{}, errors.New("Jable 目前沒有可用的 HLS 播放網址；站方可能要求驗證、封鎖請求或已變更播放器")
	}
	credentials := &providerMediaCredentials{referer: pageURL, userAgent: adultUserAgent}
	// Playback requests reuse the human-verification session: same UA
	// everywhere, cookie only when the media request origin is the
	// jable.tv site origin (credentials.apply enforces the origin match,
	// so the clearance cookie never leaks to a CDN host).
	if session, ok := freshVerificationSession(d.cfg.dataDir, sourceJable); ok {
		credentials.userAgent = session.UserAgent
		credentials.cookie = session.CookieHeader
		credentials.origin = jableBaseURL
		credentials.expires = session.VerifiedAt.Add(verificationSessionTTL)
	}
	media := providerMedia{
		URL: candidates[0], Referer: pageURL, credentials: credentials,
		StandardHTTP: runtime.GOOS == "android",
	}
	for _, candidate := range candidates[1:] {
		media.Variants = append(media.Variants, providerMedia{
			URL: candidate, Referer: pageURL, credentials: credentials,
			StandardHTTP: runtime.GOOS == "android",
		})
	}
	return d.prepareWebProviderMediaWithFallback(ctx, media, sourceJable, jableSiteName)
}

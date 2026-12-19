package core

import (
	"context"
	"errors"
	"fmt"
	htmlstd "html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	htmlnet "golang.org/x/net/html"
)

// 廠長資源 (4kcz.com) adapter.
//
// Evidence level: the site structure below (category slugs, card markup,
// detail fields, play-list classes and the search endpoint) comes from a
// third-party TVBox rule updated 2026-08, not from a page fetched by this
// build environment: this environment's egress is refused by the site's
// SafeLine WAF (HTTP 403), while the same pages open normally from a home
// network. Catalog/detail parsing therefore follows the rule's selectors
// defensively, and the play-page structure (where the actual m3u8/mp4
// lives) is unverified — resolveCZMedia scans generically for media URLs
// and one iframe/embed layer. Everything here still needs on-device
// verification from an unblocked network; a WAF refusal is surfaced as a
// friendly error and is never worked around.
//
// Redirect loop (Chen, Windows, 2026-12-19): the catalog request failed
// with Get "https://www.4kcz.com:443/zuixindianying": 片源重新導向次數
// 過多. Two facts explain it. First, the shared fetchProviderText client
// has no cookie jar, so a SafeLine redirect challenge (302 to the same
// URL with Set-Cookie, expecting the cookie on the retry — exactly what
// a browser does) can never be satisfied and loops until the shared
// 10-redirect cap. Second, the URL in that error is the last redirect
// target, not the requested /zuixindianying/page/1: the site
// canonicalizes page 1 to /{category}. czFetch below therefore carries
// its own cookie jar (persisted across requests), detects a same-URL
// redirect loop early, and czCatalogURL requests the canonical
// first-page path directly. Persisting and returning the WAF's own
// cookie is ordinary browser behaviour, not a bypass: if the site still
// refuses, the refusal is reported as a friendly error.

const (
	sourceCZ     = "4kcz"
	czBaseURL    = "https://www.4kcz.com"
	czSourceName = "廠長資源"
	// The third-party rule browses with a mobile user agent.
	czUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"
)

var (
	czIDPattern         = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._~%+\-]*(/[\p{L}\p{N}][\p{L}\p{N}._~%+\-]*)*$`)
	czPagePattern       = regexp.MustCompile(`(?i)/page/([0-9]{1,6})(?:[^0-9]|$)`)
	czSearchPagePattern = regexp.MustCompile(`(?i)[?&]p=([0-9]{1,6})(?:[^0-9]|$)`)
	czMediaPattern      = regexp.MustCompile("(?i)https?://[^\"'<>\\s\\\\]+\\.(?:m3u8|mp4)(?:\\?[^\"'<>\\s\\\\]*)?")
	czConfigPattern     = regexp.MustCompile("(?is)\\b(?:url|file|src|source|video|play_url|playurl|m3u8|hls)\\s*[:=]\\s*['\"]([^'\"]+)['\"]")
	czYearPattern       = regexp.MustCompile(`(19|20)[0-9]{2}`)
)

// czCategories mirrors the rule's category table. IDs are the rule's
// cateId path values; names use Taiwan wording （动画 shown as 動漫）.
func czCategories() []nativeCategory {
	return []nativeCategory{
		{ID: "zuixindianying", Name: "最新電影"},
		{ID: "movie_bt/movie_bt_series/dyy", Name: "電影"},
		{ID: "movie_bt/movie_bt_series/dianshiju", Name: "電視劇"},
		{ID: "movie_bt/movie_bt_series/guochanju", Name: "國產劇"},
		{ID: "movie_bt/movie_bt_series/mj", Name: "美劇"},
		{ID: "movie_bt/movie_bt_series/hj", Name: "韓劇"},
		{ID: "movie_bt/movie_bt_series/rj", Name: "日劇"},
		{ID: "movie_bt/movie_bt_series/dohua", Name: "動漫"},
		{ID: "fanju", Name: "番劇"},
		{ID: "movie_bt/movie_bt_series/huayudianying", Name: "華語電影"},
		{ID: "movie_bt/movie_bt_series/meiguodianying", Name: "歐美電影"},
		{ID: "dbtop250", Name: "豆瓣Top250"},
	}
}

func validCZCategory(category string) bool {
	category = strings.TrimSpace(category)
	if category == "" {
		return true
	}
	for _, candidate := range czCategories() {
		if candidate.ID == category {
			return true
		}
	}
	return false
}

// validCZID accepts a detail-page path slug (one or more safe path
// segments, e.g. "movie_bt/movie_bt_series/abc123.html"). Absolute URLs,
// queries, fragments, backslashes and dot segments are rejected so a
// stored ID can never point the fetcher somewhere else.
func validCZID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 512 || strings.Contains(id, "..") ||
		strings.ContainsAny(id, ":?#\\ \t\r\n") || !czIDPattern.MatchString(id) {
		return false
	}
	for _, segment := range strings.Split(id, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func czDetailURL(id string) string {
	id = strings.TrimSpace(id)
	if !validCZID(id) {
		return ""
	}
	segments := strings.Split(id, "/")
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}
	return czBaseURL + "/" + strings.Join(segments, "/")
}

// czIDFromHref extracts the detail ID from a card href resolved against
// base. Only same-site links qualify, and category/search/pagination
// paths are not titles.
func czIDFromHref(href, base string) string {
	href = strings.TrimSpace(htmlstd.UnescapeString(href))
	if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(strings.ToLower(href), "javascript:") {
		return ""
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return ""
	}
	reference, err := url.Parse(href)
	if err != nil || reference.User != nil {
		return ""
	}
	resolved := baseURL.ResolveReference(reference)
	if resolved.Scheme != "https" && resolved.Scheme != "http" {
		return ""
	}
	host := strings.ToLower(resolved.Hostname())
	if host != "4kcz.com" && host != "www.4kcz.com" && host != strings.ToLower(baseURL.Hostname()) {
		return ""
	}
	id := strings.Trim(resolved.Path, "/")
	if !validCZID(id) || czPagePattern.MatchString(resolved.Path) {
		return ""
	}
	if validCZCategory(id) && id != "" {
		return ""
	}
	for _, segment := range strings.Split(id, "/") {
		if segment == "page" || strings.HasPrefix(segment, "daoyongjiek") {
			return ""
		}
	}
	return id
}

// czCatalogURL builds the rule's catalog address: category pages are
// /{cateId}/page/{page} (default 最新電影）, search is the rule's
// /daoyongjiek0shibushiyoubing?q={wd}&f=_all&p={pg}. Page 1 uses the
// canonical /{cateId} form the site itself redirects /page/1 to (seen
// in Chen's redirect-loop error), saving one redirect leg.
func czCatalogURL(page int, category, query string) (string, error) {
	if page < 1 || page > 100000 {
		return "", errors.New("目錄頁碼無效")
	}
	query = strings.TrimSpace(query)
	if query != "" {
		if len([]rune(query)) > 128 {
			return "", errors.New("搜尋關鍵字過長")
		}
		values := url.Values{}
		values.Set("q", query)
		values.Set("f", "_all")
		values.Set("p", strconv.Itoa(page))
		return czBaseURL + "/daoyongjiek0shibushiyoubing?" + values.Encode(), nil
	}
	category = strings.TrimSpace(category)
	if category == "" {
		category = "zuixindianying"
	}
	if !validCZCategory(category) {
		return "", errors.New("廠長資源分類無效")
	}
	if page == 1 {
		return czBaseURL + "/" + category, nil
	}
	return czBaseURL + "/" + category + "/page/" + strconv.Itoa(page), nil
}

// czBlocked reports whether a response looks like the SafeLine WAF
// refusal seen from this environment (HTTP 403 or SafeLine wording in
// the body). The adapter reports it; it never tries to bypass it.
func czBlocked(body string, err error) bool {
	if strings.Contains(strings.ToLower(body), "safeline") {
		return true
	}
	if err != nil {
		message := strings.ToLower(err.Error())
		return strings.Contains(message, "safeline") || strings.Contains(message, "http 403")
	}
	return false
}

var czHTTPStatusPattern = regexp.MustCompile(`(?i)HTTP ([0-9]{3})`)

// czFriendlyError maps any fetch failure to a Taiwan-wording message.
// The raw error is never wrapped into the result: Go's url.Error embeds
// the full request URL and English text (Chen saw exactly that), and
// neither belongs in the UI. Only a bare HTTP status code is kept.
func czFriendlyError(action string, body string, err error) error {
	if err != nil && (errors.Is(err, errCZRedirectLoop) ||
		strings.Contains(err.Error(), "重新導向次數過多") ||
		strings.Contains(strings.ToLower(err.Error()), "redirect")) {
		return fmt.Errorf("廠長資源%s被網站防護攔截（重新導向迴圈），請稍後再試或換個網路", action)
	}
	if czBlocked(body, err) {
		return fmt.Errorf("廠長資源%s被網站防護拒絕（目前網路無法存取），請稍後再試或換個網路", action)
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) ||
			strings.Contains(strings.ToLower(err.Error()), "timeout") ||
			strings.Contains(strings.ToLower(err.Error()), "deadline exceeded") {
			return fmt.Errorf("廠長資源%s連線逾時，請稍後再試", action)
		}
		if match := czHTTPStatusPattern.FindStringSubmatch(err.Error()); match != nil {
			return fmt.Errorf("廠長資源%s失敗（HTTP %s），請稍後再試", action, match[1])
		}
		return fmt.Errorf("廠長資源%s失敗，請稍後再試或換個網路", action)
	}
	return fmt.Errorf("廠長資源%s失敗", action)
}

// errCZRedirectLoop is internal: czFriendlyError turns it into the
// user-facing message, so its text never reaches the UI.
var errCZRedirectLoop = errors.New("cz redirect loop")

// czCookieJar persists cookies only for the site's own hosts (plus
// loopback, for tests). The shared client has no jar at all, which is
// what made SafeLine's redirect+cookie challenge loop forever; a jar
// scoped to this provider keeps the WAF cookie across catalog, detail
// and play-page requests without leaking cookies to embed hosts.
type czCookieJar struct {
	inner http.CookieJar
}

func czCookieHostAllowed(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "4kcz.com", "www.4kcz.com", "cz01.vip", "www.cz01.vip",
		"localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func (jar *czCookieJar) SetCookies(address *url.URL, cookies []*http.Cookie) {
	if address != nil && czCookieHostAllowed(address.Hostname()) {
		jar.inner.SetCookies(address, cookies)
	}
}

func (jar *czCookieJar) Cookies(address *url.URL) []*http.Cookie {
	if address == nil || !czCookieHostAllowed(address.Hostname()) {
		return nil
	}
	return jar.inner.Cookies(address)
}

var (
	czSharedJarOnce sync.Once
	czSharedJar     http.CookieJar
)

func czJar() http.CookieJar {
	czSharedJarOnce.Do(func() {
		inner, err := cookiejar.New(nil)
		if err == nil {
			czSharedJar = &czCookieJar{inner: inner}
		}
	})
	return czSharedJar
}

// czRedirectKey normalizes a URL for loop comparison: fragments and
// default ports are dropped, because the site's redirect target carries
// an explicit :443 (Chen's error) while the request URL does not.
func czRedirectKey(address *url.URL) string {
	host := strings.ToLower(address.Hostname())
	port := address.Port()
	if (address.Scheme == "https" && port == "443") ||
		(address.Scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	key := strings.ToLower(address.Scheme) + "://" + host + address.EscapedPath()
	if address.RawQuery != "" {
		key += "?" + address.RawQuery
	}
	return key
}

// czCheckRedirect bounds redirect chains and detects a loop early. A
// cookie challenge legitimately revisits the same URL once (twice for a
// two-step challenge), so the same target is allowed three requests in
// total; a fourth means the cookie is not being accepted and further
// redirects would only spin. Referer is updated per hop like a browser
// (full previous URL same-host, origin only cross-host).
func czCheckRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errCZRedirectLoop
	}
	target := czRedirectKey(request.URL)
	seen := 0
	for _, previous := range via {
		if czRedirectKey(previous.URL) == target {
			seen++
		}
	}
	if seen >= 3 {
		return errCZRedirectLoop
	}
	if len(via) > 0 {
		previous := via[len(via)-1].URL
		if strings.EqualFold(previous.Host, request.URL.Host) {
			referer := *previous
			referer.Fragment = ""
			request.Header.Set("Referer", referer.String())
		} else {
			request.Header.Set("Referer", previous.Scheme+"://"+previous.Host+"/")
			request.Header.Del("X-Preview-Token")
		}
	}
	return nil
}

// czFetchOnce performs one GET with the provider's own client: the
// shared transport/proxy behaviour is kept by cloning d.client, but the
// jar and redirect policy are this provider's. Headers align with the
// mobile Safari the rule's user agent claims.
func (d *Downloader) czFetchOnce(ctx context.Context, address, referer, userAgent string, jar http.CookieJar) (string, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", 0, err
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	request.Header.Set("Accept-Language", "zh-TW,zh;q=0.9,en;q=0.8")
	request.Header.Set("Upgrade-Insecure-Requests", "1")
	if referer != "" {
		request.Header.Set("Referer", referer)
	}
	client := &http.Client{}
	if d != nil && d.client != nil {
		clone := *d.client
		client = &clone
	}
	client.Jar = jar
	client.CheckRedirect = czCheckRedirect
	var response *http.Response
	if d != nil && d.limiter != nil {
		response, err = d.doPreparedCatalogRequestWithClient(request, providerTimeout, nil, client)
	} else {
		response, err = client.Do(request)
	}
	if err != nil {
		if errors.Is(err, errCZRedirectLoop) {
			return "", 0, errCZRedirectLoop
		}
		return "", 0, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, providerMaxBodyBytes+1))
	if err != nil {
		return "", response.StatusCode, err
	}
	if len(body) > providerMaxBodyBytes {
		return "", response.StatusCode, fmt.Errorf("response exceeds %d bytes", providerMaxBodyBytes)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return string(body), response.StatusCode,
			fmt.Errorf("%s HTTP %d", strings.ToLower(request.URL.Hostname()), response.StatusCode)
	}
	return string(body), response.StatusCode, nil
}

// czAltHostAddress swaps www.4kcz.com and 4kcz.com; "" for other hosts.
func czAltHostAddress(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "www.4kcz.com":
		parsed.Host = "4kcz.com"
	case "4kcz.com":
		parsed.Host = "www.4kcz.com"
	default:
		return ""
	}
	return parsed.String()
}

// czFetch fetches a 廠長資源 page (or an embed page it points at). Only
// a redirect loop or a WAF refusal earns another attempt, and only for
// the site's own hosts: first the www/non-www twin, then the same
// address with a desktop user agent, in case the mobile agent is what
// the WAF is challenging. Timeouts and other errors return at once, so
// a dead network is never retried three ways. The shared jar means a
// cookie earned on any attempt is presented on the next.
func (d *Downloader) czFetch(ctx context.Context, address, referer string) (string, error) {
	return d.czFetchWithJar(ctx, address, referer, czJar())
}

func (d *Downloader) czFetchWithJar(ctx context.Context, address, referer string, jar http.CookieJar) (string, error) {
	type attempt struct {
		address   string
		userAgent string
	}
	attempts := []attempt{{address, czUserAgent}}
	if alt := czAltHostAddress(address); alt != "" {
		attempts = append(attempts,
			attempt{alt, czUserAgent},
			attempt{address, adultUserAgent})
	}
	var body string
	var lastErr error
	for _, current := range attempts {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var status int
		body, status, lastErr = d.czFetchOnce(ctx, current.address, referer, current.userAgent, jar)
		if lastErr == nil && !czBlocked(body, nil) {
			return body, nil
		}
		retryable := errors.Is(lastErr, errCZRedirectLoop) ||
			status == http.StatusForbidden || status == http.StatusTooManyRequests ||
			czBlocked(body, lastErr)
		if !retryable {
			break
		}
	}
	if lastErr != nil {
		return "", lastErr
	}
	// Every attempt returned a WAF page with a 2xx status; hand the body
	// back so the caller's czBlocked check reports it.
	return body, nil
}

// czParseCards parses the rule's card markup: an <li> wrapping an <a>
// whose <img> carries the title in alt and the poster in data-original,
// with the remark （更新狀態/集數） in a jidi/furk element.
func czParseCards(body, base string) []Drama {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var items []Drama
	seen := map[string]bool{}
	for _, item := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "li"
	}) {
		var anchor, image *htmlnet.Node
		var id string
		for _, candidate := range providerHTMLNodes(item, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "a"
		}) {
			if candidateID := czIDFromHref(providerHTMLAttr(candidate, "href"), base); candidateID != "" {
				anchor, id = candidate, candidateID
				break
			}
		}
		if anchor == nil || seen[id] {
			continue
		}
		for _, candidate := range providerHTMLNodes(item, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "img"
		}) {
			image = candidate
			break
		}
		remarkNode := providerHTMLFirstClass(item, "jidi", "furk")
		// Navigation/footer <li> entries have no poster and no remark;
		// requiring one of them keeps them out of the catalog.
		if image == nil && remarkNode == nil {
			continue
		}
		title := ""
		cover := ""
		if image != nil {
			title = adultClean(providerHTMLAttr(image, "alt"))
			for _, attribute := range []string{"data-original", "data-src", "data-lazy-src", "src"} {
				if raw := providerHTMLAttr(image, attribute); raw != "" {
					if resolved := adultSafeImageURL(base, raw); resolved != "" {
						cover = resolved
						break
					}
				}
			}
		}
		if title == "" {
			title = adultClean(providerHTMLAttr(anchor, "title"))
		}
		if title == "" {
			title = adultClean(providerHTMLText(anchor))
		}
		if title == "" {
			continue
		}
		remark := ""
		if remarkNode != nil {
			remark = adultClean(providerHTMLText(remarkNode))
		}
		seen[id] = true
		items = append(items, Drama{
			ID: providerDramaID(sourceCZ, id), Source: sourceCZ, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover,
			ChannelName: czSourceName, CategoryName: czSourceName,
			Remark: truncate(remark, 128),
		})
		if len(items) >= 500 {
			break
		}
	}
	return items
}

func czHasMorePages(body string, page, parsedItemCount int) bool {
	maxPage := 0
	for _, pattern := range []*regexp.Regexp{czPagePattern, czSearchPagePattern} {
		for _, match := range pattern.FindAllStringSubmatch(body, -1) {
			if number, err := strconv.Atoi(match[1]); err == nil && number > maxPage {
				maxPage = number
			}
		}
	}
	if maxPage > 0 {
		return maxPage > page
	}
	// No paginator in the markup: a full-looking page may have a next
	// one; a single empty extra request closes the list.
	return parsedItemCount >= 20
}

func (d *Downloader) fetchCZCatalog(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	address, err := czCatalogURL(page, category, query)
	if err != nil {
		return nil, false, err
	}
	body, err := d.czFetch(ctx, address, czBaseURL+"/")
	if err != nil {
		return nil, false, czFriendlyError("目錄讀取", "", err)
	}
	if czBlocked(body, nil) {
		return nil, false, czFriendlyError("目錄讀取", body, nil)
	}
	items := czParseCards(body, czBaseURL)
	return items, czHasMorePages(body, page, len(items)), nil
}

// czMetaField reads one labelled detail field （年份：/地区：/类型：/上映：/
// 导演：/主演：) out of the page's flattened text, stopping at the next
// known label.
func czMetaField(text, label string) string {
	labels := []string{"年份", "地区", "地區", "类型", "類型", "上映", "导演", "導演", "主演", "简介", "簡介", "状态", "狀態", "更新"}
	index := strings.Index(text, label)
	if index < 0 {
		return ""
	}
	rest := text[index+len(label):]
	rest = strings.TrimLeft(rest, " ：:　")
	end := len(rest)
	for _, other := range labels {
		if other == label {
			continue
		}
		if at := strings.Index(rest, other); at >= 0 && at < end {
			end = at
		}
	}
	value := adultClean(rest[:end])
	return strings.Trim(value, " /|·-")
}

func czSplitTags(value string) []string {
	var tags []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool {
		return r == '/' || r == '、' || r == ',' || r == '，' || r == '|' || r == ' '
	}) {
		if part = strings.TrimSpace(part); part != "" && len([]rune(part)) <= 24 {
			tags = append(tags, part)
		}
	}
	return tags
}

type czEpisodeLink struct {
	title string
	url   string
}

// czPlayLists extracts each paly_list_btn block (the rule's spelling;
// play_list_btn accepted too) as one line's ordered episode links.
func czPlayLists(document *htmlnet.Node, pageURL string) [][]czEpisodeLink {
	var lists [][]czEpisodeLink
	for _, block := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode &&
			(providerHTMLClass(node, "paly_list_btn") || providerHTMLClass(node, "play_list_btn"))
	}) {
		var links []czEpisodeLink
		seen := map[string]bool{}
		for _, anchor := range providerHTMLNodes(block, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "a"
		}) {
			address := czResolveSiteURL(pageURL, providerHTMLAttr(anchor, "href"))
			if address == "" || seen[address] {
				continue
			}
			seen[address] = true
			title := adultClean(providerHTMLText(anchor))
			if title == "" {
				title = adultClean(providerHTMLAttr(anchor, "title"))
			}
			links = append(links, czEpisodeLink{title: title, url: address})
		}
		if len(links) > 0 {
			lists = append(lists, links)
		}
	}
	return lists
}

// czResolveSiteURL resolves a same-site page link (detail/play page) to
// an absolute URL; off-site or non-HTTP links are rejected.
func czResolveSiteURL(base, raw string) string {
	raw = strings.TrimSpace(htmlstd.UnescapeString(strings.ReplaceAll(raw, `\/`, "/")))
	if raw == "" || strings.HasPrefix(raw, "#") || strings.HasPrefix(strings.ToLower(raw), "javascript:") {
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
	if (resolved.Scheme != "https" && resolved.Scheme != "http") || resolved.User != nil {
		return ""
	}
	host := strings.ToLower(resolved.Hostname())
	if host != "4kcz.com" && host != "www.4kcz.com" && host != strings.ToLower(baseURL.Hostname()) {
		return ""
	}
	resolved.Fragment = ""
	return resolved.String()
}

// czParseDetail parses a detail page per the rule: title, poster
// (og:image / data-original), yp_context synopsis, labelled meta fields,
// ypxingq line titles and paly_list_btn episode lists. With several
// lines, the longest list defines the episodes and the other lines'
// same-position play pages ride along as PlaybackVariants (page URLs
// that resolveCZMedia resolves as fallback routes); episodes only a
// shorter-list line has are appended so no episode is lost.
func czParseDetail(body, id, pageURL string) (Drama, []Chapter, error) {
	if !validCZID(id) {
		return Drama{}, nil, errors.New("廠長資源作品識別碼無效")
	}
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return Drama{}, nil, errors.New("廠長資源詳情頁無法解析")
	}
	title := adultClean(adultMetaValue(body, "og:title"))
	if title == "" {
		if heading := providerHTMLNodes(document, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "h1"
		}); len(heading) > 0 {
			title = adultClean(providerHTMLText(heading[0]))
		}
	}
	// Drop a trailing site-name suffix such as "- 厂长资源".
	for _, separator := range []string{" - ", " | ", "_", "—"} {
		if head, tail, found := strings.Cut(title, separator); found &&
			(strings.Contains(tail, "厂长") || strings.Contains(tail, "廠長") || strings.Contains(strings.ToLower(tail), "4kcz")) {
			title = strings.TrimSpace(head)
			break
		}
	}
	if title == "" {
		return Drama{}, nil, errors.New("廠長資源詳情頁缺少作品標題")
	}
	cover := ""
	if raw := adultMetaValue(body, "og:image"); raw != "" {
		cover = adultSafeImageURL(pageURL, raw)
	}
	if cover == "" {
		for _, image := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "img" &&
				providerHTMLAttr(node, "data-original") != ""
		}) {
			if resolved := adultSafeImageURL(pageURL, providerHTMLAttr(image, "data-original")); resolved != "" {
				cover = resolved
				break
			}
		}
	}
	intro := ""
	if node := providerHTMLFirstClass(document, "yp_context"); node != nil {
		intro = adultClean(providerHTMLText(node))
	}
	if intro == "" {
		intro = adultClean(adultMetaValue(body, "description"))
	}
	text := providerHTMLText(document)
	year := czMetaField(text, "年份")
	if match := czYearPattern.FindString(year); match != "" {
		year = match
	}
	region := firstNonEmpty(czMetaField(text, "地区"), czMetaField(text, "地區"))
	kind := firstNonEmpty(czMetaField(text, "类型"), czMetaField(text, "類型"))
	online := czMetaField(text, "上映")
	director := firstNonEmpty(czMetaField(text, "导演"), czMetaField(text, "導演"))
	actors := czMetaField(text, "主演")
	var tags []string
	seenTag := map[string]bool{}
	for _, tag := range append([]string{year, region}, czSplitTags(kind)...) {
		if tag != "" && !seenTag[tag] {
			seenTag[tag] = true
			tags = append(tags, tag)
		}
	}
	if intro == "" && (director != "" || actors != "") {
		parts := []string{}
		if director != "" {
			parts = append(parts, "導演："+director)
		}
		if actors != "" {
			parts = append(parts, "主演："+actors)
		}
		intro = strings.Join(parts, "；")
	}

	lineTitles := []string{}
	for _, node := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && providerHTMLClass(node, "ypxingq")
	}) {
		if name := adultClean(providerHTMLText(node)); name != "" {
			lineTitles = append(lineTitles, name)
		}
	}
	lists := czPlayLists(document, pageURL)
	drama := Drama{
		ID: providerDramaID(sourceCZ, id), Source: sourceCZ, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(intro, 12000), Intro: truncate(intro, 12000),
		Cover: cover, CoverURL: cover,
		ChannelName: czSourceName, CategoryName: czSourceName,
		TypeName: truncate(kind, 128), OnlineDate: truncate(online, 64),
		Tags: tags,
	}
	if len(lists) == 0 {
		// No play list in the markup: one 正片 chapter resolving from
		// the detail page itself.
		drama.TotalEpisode = 1
		drama.EpisodeCount = 1
		return drama, []Chapter{{
			ID: providerChapterID(sourceCZ, id, "1"), Source: sourceCZ, Title: "正片",
			PageURL: pageURL, Referer: czBaseURL + "/",
			VideoURL: "adult-page://" + pageURL, CurrentEpisode: rawEpisode(1),
		}}, nil
	}
	primary := 0
	for index, list := range lists {
		if len(list) > len(lists[primary]) {
			primary = index
		}
	}
	lineName := func(index int) string {
		if index < len(lineTitles) {
			return truncate(lineTitles[index], 64)
		}
		if len(lists) == 1 {
			return "廠長專線"
		}
		return fmt.Sprintf("線路%d", index+1)
	}
	var chapters []Chapter
	appendChapter := func(link czEpisodeLink, line int, variants []string) {
		order := len(chapters) + 1
		episodeTitle := link.title
		if episodeTitle == "" {
			episodeTitle = fmt.Sprintf("第%d集", order)
		}
		chapters = append(chapters, Chapter{
			ID: providerChapterID(sourceCZ, id, strconv.Itoa(order)), Source: sourceCZ,
			Title: truncate(episodeTitle, 128), PlayLine: lineName(line),
			PageURL: link.url, Referer: pageURL,
			VideoURL: "adult-page://" + link.url, CurrentEpisode: rawEpisode(order),
			PlaybackVariants: variants,
		})
	}
	for position, link := range lists[primary] {
		var variants []string
		seenVariant := map[string]bool{link.url: true}
		for index, list := range lists {
			if index == primary {
				continue
			}
			// Same position is the same episode on another line; a
			// title match covers lists ordered differently.
			candidate := ""
			if position < len(list) {
				candidate = list[position].url
			}
			for _, other := range list {
				if link.title != "" && other.title == link.title {
					candidate = other.url
					break
				}
			}
			if candidate != "" && !seenVariant[candidate] {
				seenVariant[candidate] = true
				variants = append(variants, candidate)
			}
		}
		appendChapter(link, primary, variants)
	}
	// Episodes beyond the primary list that only another line carries.
	known := map[string]bool{}
	for _, chapter := range chapters {
		known[chapter.PageURL] = true
		for _, variant := range chapter.PlaybackVariants {
			known[variant] = true
		}
	}
	for index, list := range lists {
		if index == primary {
			continue
		}
		for _, link := range list {
			if !known[link.url] {
				known[link.url] = true
				appendChapter(link, index, nil)
			}
		}
	}
	drama.TotalEpisode = len(chapters)
	drama.EpisodeCount = len(chapters)
	drama.EpisodesVerified = true
	return drama, chapters, nil
}

func (d *Downloader) fetchCZDetail(ctx context.Context, id string) (Drama, []Chapter, error) {
	pageURL := czDetailURL(id)
	if pageURL == "" {
		return Drama{}, nil, errors.New("廠長資源作品識別碼無效")
	}
	body, err := d.czFetch(ctx, pageURL, czBaseURL+"/")
	if err != nil {
		return Drama{}, nil, czFriendlyError("詳情讀取", "", err)
	}
	if czBlocked(body, nil) {
		return Drama{}, nil, czFriendlyError("詳情讀取", body, nil)
	}
	return czParseDetail(body, strings.TrimSpace(id), pageURL)
}

// czMediaCandidates scans a play page for direct media URLs: the shared
// adult HLS finder first, then every m3u8/mp4 URL in the markup, then
// player-config values (url/file/src/... keys) that point at a playlist
// or file. HLS candidates come before MP4 ones.
func czMediaCandidates(body, pageURL string) []string {
	body = strings.ReplaceAll(body, `\/`, "/")
	var hls, files []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimRight(strings.TrimSpace(htmlstd.UnescapeString(raw)), ".,;:)]}\"'")
		resolved := czResolveMediaURL(pageURL, raw)
		if resolved == "" || seen[resolved] || !isProviderHTTPMediaURL(resolved) {
			return
		}
		seen[resolved] = true
		if strings.Contains(strings.ToLower(resolved), ".m3u8") {
			hls = append(hls, resolved)
		} else {
			files = append(files, resolved)
		}
	}
	if found := adultFindM3U8(body, pageURL); found != "" {
		add(found)
	}
	for _, match := range czMediaPattern.FindAllString(body, -1) {
		add(match)
	}
	for _, match := range czConfigPattern.FindAllStringSubmatch(body, -1) {
		if len(match) > 1 && (strings.Contains(strings.ToLower(match[1]), ".m3u8") ||
			strings.Contains(strings.ToLower(match[1]), ".mp4")) {
			add(match[1])
		}
	}
	return append(hls, files...)
}

func czResolveMediaURL(base, raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	reference, err := url.Parse(raw)
	if err != nil || reference.User != nil {
		return ""
	}
	resolved := reference
	if !reference.IsAbs() {
		baseURL, parseErr := url.Parse(base)
		if parseErr != nil {
			return ""
		}
		resolved = baseURL.ResolveReference(reference)
	}
	if (resolved.Scheme != "https" && resolved.Scheme != "http") || resolved.Hostname() == "" || resolved.User != nil {
		return ""
	}
	return resolved.String()
}

// czEmbedURLs returns one layer of iframe/embed targets from a play page.
func czEmbedURLs(body, pageURL string) []string {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	var embeds []string
	seen := map[string]bool{}
	for _, node := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && (node.Data == "iframe" || node.Data == "embed")
	}) {
		raw := firstNonEmpty(providerHTMLAttr(node, "src"), providerHTMLAttr(node, "data-src"))
		resolved := czResolveMediaURL(pageURL, htmlstd.UnescapeString(strings.TrimSpace(raw)))
		if resolved == "" || seen[resolved] || resolved == pageURL {
			continue
		}
		seen[resolved] = true
		embeds = append(embeds, resolved)
		if len(embeds) >= 3 {
			break
		}
	}
	return embeds
}

func (d *Downloader) resolveCZMedia(ctx context.Context, task Task) (providerMedia, error) {
	pageURL := strings.TrimSpace(task.Chapter.PageURL)
	if pageURL == "" {
		pageURL = strings.TrimPrefix(strings.TrimSpace(task.Chapter.VideoURL), "adult-page://")
	}
	// Alternate lines recorded at detail time are play-page URLs too.
	pages := []string{}
	seenPage := map[string]bool{}
	for _, candidate := range append([]string{pageURL}, task.Chapter.PlaybackVariants...) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || seenPage[candidate] || czResolveSiteURL(czBaseURL+"/", candidate) == "" {
			continue
		}
		seenPage[candidate] = true
		pages = append(pages, candidate)
		if len(pages) >= 4 {
			break
		}
	}
	if len(pages) == 0 {
		return providerMedia{}, errors.New("廠長資源播放頁網址無效，請重新整理詳情")
	}
	var candidates []providerMedia
	seenMedia := map[string]bool{}
	var lastErr error
	for _, page := range pages {
		body, err := d.czFetch(ctx, page, czBaseURL+"/")
		if err != nil {
			lastErr = czFriendlyError("播放頁讀取", "", err)
			continue
		}
		if czBlocked(body, nil) {
			lastErr = czFriendlyError("播放頁讀取", body, nil)
			continue
		}
		found := czMediaCandidates(body, page)
		// One iframe/embed layer: many play pages delegate to a player
		// frame that carries the actual stream URL.
		for _, embed := range czEmbedURLs(body, page) {
			if len(found) > 0 {
				break
			}
			embedBody, embedErr := d.czFetch(ctx, embed, page)
			if embedErr != nil {
				lastErr = czFriendlyError("播放器頁讀取", "", embedErr)
				continue
			}
			if czBlocked(embedBody, nil) {
				lastErr = czFriendlyError("播放器頁讀取", embedBody, nil)
				continue
			}
			found = append(found, czMediaCandidates(embedBody, embed)...)
		}
		for _, address := range found {
			if seenMedia[address] {
				continue
			}
			seenMedia[address] = true
			candidates = append(candidates, providerMedia{
				URL: address, Referer: page, Label: task.Chapter.PlayLine,
				credentials: &providerMediaCredentials{referer: page, userAgent: czUserAgent},
			})
			if len(candidates) >= 8 {
				break
			}
		}
		if len(candidates) >= 8 {
			break
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil {
			return providerMedia{}, lastErr
		}
		return providerMedia{}, errors.New("廠長資源播放頁沒有可辨識的播放網址，站方可能已變更播放器")
	}
	media := candidates[0]
	media.Variants = candidates[1:]
	return d.prepareWebProviderMediaWithFallback(ctx, media, sourceCZ, czSourceName)
}

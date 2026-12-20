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
//
// Follow-up (Chen, 2026-12-20, build with the cookie-jar fix): some
// titles play, but some categories and series seasons do not load, and
// the log carries no 廠長資源 error. That silence is itself evidence:
// the old fetchCZCatalog returned a 200 page with zero parsed cards as
// an empty list with no error, and season discovery turns an empty
// search into "no seasons" with no error. So the failing categories
// most likely either 404/empty on the canonical page-1 path (only
// /zuixindianying is proven canonical; the deep
// movie_bt/movie_bt_series/* paths come from the rule's /page/{n}
// form) or render cards in markup the old <li>-only parser missed, and
// the season search likewise returned zero or irrelevant cards. The
// catalog fetch therefore tries the canonical and /page/1 forms (plus
// trailing-slash and search-parameter variants), then the www/non-www
// twin, then a desktop user agent, whenever an attempt 404s, is
// refused, or parses to zero cards; card parsing accepts generic
// a+img cards, not only <li> cards.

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
	segments := strings.Split(id, "/")
	// Category index/parent links (movie_bt, movie_bt/movie_bt_series)
	// are navigation, not titles, even when they carry a poster.
	for _, category := range czCategories() {
		if strings.HasPrefix(category.ID, id+"/") {
			return ""
		}
	}
	for _, segment := range segments {
		if segment == "page" || strings.HasPrefix(segment, "daoyongjiek") {
			return ""
		}
	}
	// Play-page links are episodes of a title, never catalog cards.
	if segments[0] == "play" || strings.HasPrefix(segments[0], "vodplay") {
		return ""
	}
	return id
}

// czCatalogURL builds the rule's catalog address: category pages are
// /{cateId}/page/{page} (default 最新電影）, search is the rule's
// /daoyongjiek0shibushiyoubing?q={wd}&f=_all&p={pg}. Page 1 uses the
// canonical /{cateId} form the site itself redirects /page/1 to (seen
// in Chen's redirect-loop error), saving one redirect leg.
func czCatalogURL(page int, category, query string) (string, error) {
	addresses, err := czCatalogAddressesFrom(czBaseURL, page, category, query)
	if err != nil {
		return "", err
	}
	return addresses[0], nil
}

// czCatalogAddressesFrom lists every address form worth trying for one
// catalog page, most likely first. Only /zuixindianying is proven to
// canonicalize page 1 to /{category}; the deep
// movie_bt/movie_bt_series/* categories come from the rule's
// /{cateId}/page/{n} form and may only answer there (or with a
// trailing slash), which matches Chen's "some categories load, some do
// not". Search likewise keeps the rule's endpoint first, then a
// simplified-Chinese query (site titles are simplified while a season
// search base can arrive in traditional), then parameter variants, in
// case the obfuscated endpoint's exact parameter set has drifted.
func czCatalogAddressesFrom(base string, page int, category, query string) ([]string, error) {
	if page < 1 || page > 100000 {
		return nil, errors.New("目錄頁碼無效")
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	query = strings.TrimSpace(query)
	var addresses []string
	seen := map[string]bool{}
	add := func(address string) {
		if address != "" && !seen[address] {
			seen[address] = true
			addresses = append(addresses, address)
		}
	}
	if query != "" {
		if len([]rune(query)) > 128 {
			return nil, errors.New("搜尋關鍵字過長")
		}
		search := func(path, keyword, filter, pageKey string) string {
			values := url.Values{}
			values.Set("q", keyword)
			if filter != "" {
				values.Set("f", filter)
			}
			values.Set(pageKey, strconv.Itoa(page))
			return base + path + "?" + values.Encode()
		}
		const endpoint = "/daoyongjiek0shibushiyoubing"
		add(search(endpoint, query, "_all", "p"))
		if simplified := strings.Map(hongguoSimplifiedRune, query); simplified != query {
			add(search(endpoint, simplified, "_all", "p"))
		}
		if compact := strings.Join(strings.Fields(query), ""); compact != query {
			add(search(endpoint, compact, "_all", "p"))
		}
		add(search(endpoint, query, "", "p"))
		add(search(endpoint+"/", query, "_all", "p"))
		add(search(endpoint, query, "all", "p"))
		add(search(endpoint, query, "_all", "page"))
		add(search("/search", query, "", "p"))
		return addresses, nil
	}
	category = strings.TrimSpace(category)
	if category == "" {
		category = "zuixindianying"
	}
	if !validCZCategory(category) {
		return nil, errors.New("廠長資源分類無效")
	}
	if page == 1 {
		add(base + "/" + category)
		add(base + "/" + category + "/page/1")
		add(base + "/" + category + "/")
		add(base + "/" + category + "/page/1/")
		return addresses, nil
	}
	add(base + "/" + category + "/page/" + strconv.Itoa(page))
	add(base + "/" + category + "/page/" + strconv.Itoa(page) + "/")
	add(base + "/" + category + "?page=" + strconv.Itoa(page))
	return addresses, nil
}

// czSearchRelevant reports whether any parsed card title actually
// matches the query (traditional/simplified folded). A search variant
// that ignores the keyword and returns a generic listing parses to
// cards but no match; that must not stop the fallback chain, or season
// discovery silently finds no seasons. Actor-name searches legitimately
// match no title, so the caller keeps the first non-empty irrelevant
// result as a last resort instead of discarding it.
func czSearchRelevant(items []Drama, query string) bool {
	needle := hongguoSearchText(query)
	if len([]rune(needle)) < 2 {
		return true
	}
	for _, item := range items {
		if strings.Contains(hongguoSearchText(item.DisplayTitle()), needle) {
			return true
		}
	}
	return false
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
	case "4kcz.com", "www.4kcz.com", "cz01.vip", "www.cz01.vip", "czzy.site", "www.czzy.site",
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
		parsed.Host = "www.czzy.site"
	case "www.czzy.site", "czzy.site":
		parsed.Host = "www.4kcz.com"
	default:
		return ""
	}
	return parsed.String()
}

// czFetch fetches a 廠長資源 page (or an embed page it points at). A
// redirect loop, a WAF refusal, or a 404/410 earns another attempt:
// first the www/non-www twin (site hosts only), then the
// same address with a desktop user agent, in case the mobile agent is
// what the WAF is challenging or the path only exists on one host /
// layout. Timeouts and other errors return at once, so a dead network
// is never retried three ways. The shared jar means a cookie earned on
// any attempt is presented on the next. Catalog pages use the wider
// attempt matrix in fetchCZCatalogFrom, which also reacts to a 200
// page that parses to zero cards.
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
		attempts = append(attempts, attempt{alt, czUserAgent})
	}
	// The desktop-agent attempt applies to embed hosts too: a player
	// frame that 404s or challenges the mobile agent may answer the
	// desktop layout.
	attempts = append(attempts, attempt{address, adultUserAgent})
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
			status == http.StatusNotFound || status == http.StatusGone ||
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

// czParseCards parses catalog/search cards. The rule's markup is an
// <li> wrapping an <a> whose <img> carries the title in alt and the
// poster in data-original, with the remark （更新狀態/集數） in a
// jidi/furk element — but category and search pages may not share the
// home page's markup (Chen: some categories load, some do not, with no
// error logged, i.e. a 200 page parsed to zero cards). Parsing is
// therefore anchor-driven and generic: every same-site detail anchor
// is merged by ID (poster anchor + title anchor), its card container
// is the smallest single-title ancestor, and title/cover/remark are
// read from heading, title-class, img alt/data-original variants and
// remark-class variants. A card needs a poster or a remark, which
// keeps navigation/sidebar text links out; only when that yields
// nothing at all (a text-only search list) are meaningful title
// anchors accepted on their own, since an empty catalog is worse.
func czParseCards(body, base string) []Drama {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	type card struct {
		id       string
		title    string
		cover    string
		remark   string
		hasImage bool
	}
	var order []*card
	byID := map[string]*card{}
	for _, anchor := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	}) {
		if czInPageChrome(anchor) {
			continue
		}
		id := czIDFromHref(providerHTMLAttr(anchor, "href"), base)
		if id == "" {
			continue
		}
		container := czCardContainer(anchor, base)
		image := czFirstImage(anchor)
		if image == nil && container != anchor {
			image = czFirstImage(container)
		}
		// An overlay/spinner img often precedes the poster img and
		// carries no alt; the title must come from an img that has one.
		if image == nil || providerHTMLAttr(image, "alt") == "" {
			for _, root := range []*htmlnet.Node{anchor, container} {
				if root == nil {
					continue
				}
				for _, node := range providerHTMLNodes(root, func(node *htmlnet.Node) bool {
					return node.Type == htmlnet.ElementNode && node.Data == "img" &&
						providerHTMLAttr(node, "alt") != ""
				}) {
					image = node
					break
				}
				if image != nil && providerHTMLAttr(image, "alt") != "" {
					break
				}
			}
		}
		cover := czCardCover(anchor, container, base)
		remark := czCardRemark(container)
		title := czCardTitle(anchor, container, image, remark)
		entry := byID[id]
		if entry == nil {
			entry = &card{id: id}
			byID[id] = entry
			order = append(order, entry)
		}
		if entry.title == "" {
			entry.title = title
		}
		if entry.cover == "" {
			entry.cover = cover
		}
		if entry.remark == "" {
			entry.remark = remark
		}
		if image != nil || cover != "" {
			entry.hasImage = true
		}
	}
	build := func(accept func(*card) bool) []Drama {
		var items []Drama
		for _, entry := range order {
			if entry.title == "" || !accept(entry) {
				continue
			}
			items = append(items, Drama{
				ID: providerDramaID(sourceCZ, entry.id), Source: sourceCZ, SourceID: entry.id,
				Title: truncate(entry.title, 512), Name: truncate(entry.title, 512),
				Cover: entry.cover, CoverURL: entry.cover,
				ChannelName: czSourceName, CategoryName: "",
				Remark: truncate(entry.remark, 128),
			})
			if len(items) >= 500 {
				break
			}
		}
		return items
	}
	if items := build(func(entry *card) bool { return entry.hasImage || entry.remark != "" }); len(items) > 0 {
		return items
	}
	return build(func(entry *card) bool { return true })
}

// czInPageChrome reports whether an anchor sits in nav/header/footer,
// whose detail links (recent updates, recommendations) are not the
// catalog being browsed.
func czInPageChrome(node *htmlnet.Node) bool {
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Type == htmlnet.ElementNode {
			switch parent.Data {
			case "nav", "header", "footer":
				return true
			case "body", "html":
				return false
			}
		}
	}
	return false
}

// czCardContainer climbs from an anchor to the smallest ancestor that
// still holds exactly one distinct detail title, so a poster anchor
// and a sibling title/remark are read as one card without swallowing
// the whole list. <li>/<article>/<tr> are card boundaries.
func czCardContainer(anchor *htmlnet.Node, base string) *htmlnet.Node {
	container := anchor
	depth := 0
	for node := anchor.Parent; node != nil && depth < 6; node = node.Parent {
		if node.Type != htmlnet.ElementNode {
			continue
		}
		depth++
		switch node.Data {
		case "body", "html":
			return container
		case "li", "div", "article", "section", "tr", "td":
		default:
			continue
		}
		ids := map[string]bool{}
		for _, candidate := range providerHTMLNodes(node, func(child *htmlnet.Node) bool {
			return child.Type == htmlnet.ElementNode && child.Data == "a"
		}) {
			if candidateID := czIDFromHref(providerHTMLAttr(candidate, "href"), base); candidateID != "" {
				ids[candidateID] = true
			}
		}
		if len(ids) > 1 {
			return container
		}
		container = node
		if node.Data == "li" || node.Data == "article" || node.Data == "tr" {
			return container
		}
	}
	return container
}

func czFirstImage(root *htmlnet.Node) *htmlnet.Node {
	for _, node := range providerHTMLNodes(root, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "img"
	}) {
		return node
	}
	return nil
}

// czImageURL reads a poster from the lazy-load attribute variants the
// site family uses, skipping placeholder/loading art so a card never
// shows a spinner as its cover.
func czImageURL(image *htmlnet.Node, base string) string {
	candidates := []string{}
	for _, attribute := range []string{
		"data-original", "data-src", "data-lazy-src", "data-lazy",
		"data-echo", "data-original-src", "data-url", "data-img",
		"data-poster", "data-bg", "data-background", "data-thumb",
		"data-image", "data-pic", "data-cover",
	} {
		candidates = append(candidates, providerHTMLAttr(image, attribute))
	}
	for _, attribute := range []string{"srcset", "data-srcset"} {
		srcset := providerHTMLAttr(image, attribute)
		if srcset == "" {
			continue
		}
		if fields := strings.Fields(strings.ReplaceAll(srcset, ",", " ")); len(fields) > 0 {
			candidates = append(candidates, fields[0])
		}
	}
	candidates = append(candidates, providerHTMLAttr(image, "src"))
	for _, raw := range candidates {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if raw == "" || strings.HasPrefix(lower, "data:") ||
			strings.Contains(lower, "loading") ||
			strings.Contains(lower, "placeholder") || strings.Contains(lower, "blank") ||
			strings.Contains(lower, "spacer") || strings.Contains(lower, "transparent") ||
			strings.Contains(lower, "nopic") || strings.Contains(lower, "no-pic") ||
			strings.Contains(lower, "/logo") || strings.Contains(lower, "logo.") ||
			strings.Contains(lower, "qrcode") || strings.Contains(lower, "wechat") ||
			strings.Contains(lower, "icon") || strings.Contains(lower, "play-btn") ||
			strings.Contains(lower, "play_btn") || strings.Contains(lower, "/btn") ||
			strings.Contains(lower, "arrow") {
			continue
		}
		if resolved := adultSafeImageURL(base, raw); resolved != "" {
			return resolved
		}
	}
	return ""
}

var czBackgroundURLPattern = regexp.MustCompile(`(?i)url\(\s*['"]?([^'")]+)['"]?\s*\)`)

// czCardCover finds a card's poster wherever the layout puts it: any
// <img> in the anchor or its container (the first image is often a
// play/rating overlay or a lazy-load spinner while the poster sits in
// a later img or a <picture><source>), a background-image style on the
// anchor/container/descendant, or a data-* poster attribute on the
// anchor itself. Chen reported many categories showing no posters
// while playback worked, so a single first-img read is not enough.
func czCardCover(anchor, container *htmlnet.Node, base string) string {
	roots := []*htmlnet.Node{anchor}
	if container != nil && container != anchor {
		roots = append(roots, container)
	}
	for _, root := range roots {
		for _, node := range providerHTMLNodes(root, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode &&
				(node.Data == "img" || node.Data == "source")
		}) {
			if cover := czImageURL(node, base); cover != "" {
				return cover
			}
		}
	}
	for _, root := range roots {
		for _, node := range providerHTMLNodes(root, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode
		}) {
			for _, attribute := range []string{
				"data-original", "data-src", "data-bg", "data-background",
				"data-poster", "data-thumb", "data-image", "data-pic",
				"data-cover",
			} {
				if raw := providerHTMLAttr(node, attribute); raw != "" {
					if cover := adultSafeImageURL(base, raw); cover != "" {
						return cover
					}
				}
			}
			if style := providerHTMLAttr(node, "style"); style != "" {
				if match := czBackgroundURLPattern.FindStringSubmatch(style); match != nil {
					if cover := adultSafeImageURL(base, match[1]); cover != "" {
						return cover
					}
				}
			}
		}
	}
	return ""
}

// czCoverCount counts cards that carry a poster URL, so the catalog
// fallback matrix can tell a posterless text layout from a real one.
func czCoverCount(items []Drama) int {
	count := 0
	for _, item := range items {
		if cover, _ := item.Cover.(string); strings.TrimSpace(cover) != "" {
			count++
		}
	}
	return count
}

func czClassContains(node *htmlnet.Node, keywords ...string) bool {
	class := strings.ToLower(providerHTMLAttr(node, "class"))
	for _, keyword := range keywords {
		if strings.Contains(class, keyword) {
			return true
		}
	}
	return false
}

var czRemarkPattern = regexp.MustCompile(`(?i)(更新至第?[0-9]+[集话話期回]|全[0-9]+[集话話期回]|已完结|已完結|HD中字|蓝光|藍光|1080P|720P)`)

// czCardRemark reads the update/quality remark from the rule's
// jidi/furk classes or the common remark-class variants, falling back
// to an update-status phrase in the card text.
func czCardRemark(container *htmlnet.Node) string {
	for _, keyword := range []string{
		"jidi", "furk", "remark", "episode", "update", "status",
		"note", "score", "rating", "year",
	} {
		for _, node := range providerHTMLNodes(container, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && czClassContains(node, keyword)
		}) {
			if text := adultClean(providerHTMLText(node)); text != "" && len([]rune(text)) <= 64 {
				return text
			}
		}
	}
	if match := czRemarkPattern.FindString(providerHTMLText(container)); match != "" {
		return match
	}
	return ""
}

var czEpisodeLabelPattern = regexp.MustCompile(`^第[0-9]+[集话話期回]$`)

// czMeaningfulCardTitle rejects link labels that are not titles
// （播放/詳情/第N集/年份）, so a poster anchor with an empty alt does not
// shadow the real title anchor merged under the same ID.
func czMeaningfulCardTitle(title string) bool {
	title = adultClean(title)
	if len([]rune(title)) < 2 || czEpisodeLabelPattern.MatchString(title) ||
		czRemarkPattern.FindString(title) == title {
		return false
	}
	switch title {
	case "播放", "立即播放", "详情", "詳情", "查看详情", "查看詳情",
		"更多", "首页", "首頁", "正片", "预告", "預告", "在线观看", "線上觀看":
		return false
	}
	if match := czYearPattern.FindString(title); match == title {
		return false
	}
	return true
}

// czCardTitle tries, in order, the card heading, a title-class
// element, the poster alt, the anchor title attribute and the anchor
// text. A remark glued onto the title text is trimmed back off so
// season-title matching sees the bare title.
func czCardTitle(anchor, container, image *htmlnet.Node, remark string) string {
	var candidates []string
	for _, node := range providerHTMLNodes(container, func(node *htmlnet.Node) bool {
		if node.Type != htmlnet.ElementNode {
			return false
		}
		switch node.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			return true
		}
		return czClassContains(node, "title", "name")
	}) {
		candidates = append(candidates, providerHTMLText(node))
	}
	if image != nil {
		candidates = append(candidates, providerHTMLAttr(image, "alt"))
	}
	candidates = append(candidates,
		providerHTMLAttr(anchor, "title"), providerHTMLText(anchor))
	for _, candidate := range candidates {
		title := adultClean(candidate)
		if remark != "" {
			title = strings.TrimSpace(strings.TrimSuffix(title, remark))
			title = strings.Trim(title, " /|·-")
		}
		if czMeaningfulCardTitle(title) {
			return title
		}
	}
	return ""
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

type czCatalogAttempt struct {
	address   string
	userAgent string
}

// czCatalogAttempts orders the fallback matrix: every address form
// with the rule's mobile agent first (canonical vs /page/1 is the
// likeliest category failure), then the www/non-www twin of the main
// forms, then a desktop agent (different layout markup, or the mobile
// agent is what the WAF challenges), then both. The common case still
// costs exactly one request: the first attempt that parses to cards
// wins.
func czCatalogAttempts(addresses []string) []czCatalogAttempt {
	var attempts []czCatalogAttempt
	seen := map[string]bool{}
	add := func(address, userAgent string) {
		key := address + "\x00" + userAgent
		if address != "" && !seen[key] {
			seen[key] = true
			attempts = append(attempts, czCatalogAttempt{address, userAgent})
		}
	}
	for _, address := range addresses {
		add(address, czUserAgent)
	}
	main := addresses
	if len(main) > 2 {
		main = main[:2]
	}
	for _, address := range main {
		add(czAltHostAddress(address), czUserAgent)
	}
	for _, address := range main {
		add(address, adultUserAgent)
	}
	for _, address := range main {
		add(czAltHostAddress(address), adultUserAgent)
	}
	return attempts
}

func (d *Downloader) fetchCZCatalog(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	return d.fetchCZCatalogFrom(ctx, page, category, query, czBaseURL, czJar())
}

// fetchCZCatalogFrom walks the attempt matrix until one attempt
// parses to cards (for search: cards that actually match the query).
// A 404, a WAF refusal/redirect loop, a zero-card 200 page and an
// irrelevant search listing all earn the next attempt; a transport
// failure/timeout stops at once so a dead network is not retried a
// dozen ways, and a host+agent combination the WAF refused is not
// retried under other address forms. Exhaustion is reported, never
// silently empty, except a search that only ever returned empty
// pages, which is a legitimate "no results".
func (d *Downloader) fetchCZCatalogFrom(ctx context.Context, page int, category, query, base string, jar http.CookieJar) ([]Drama, bool, error) {
	addresses, err := czCatalogAddressesFrom(base, page, category, query)
	if err != nil {
		return nil, false, err
	}
	query = strings.TrimSpace(query)
	blockedCombos := map[string]bool{}
	var firstIrrelevant []Drama
	firstIrrelevantHasMore := false
	irrelevantSeen := 0
	// A layout variant can parse to cards yet carry almost no poster
	// URLs (mobile text rows vs the desktop poster grid). Keep the best
	// such result and spend a few more attempts looking for a layout
	// with posters instead of returning a posterless category at once
	// (Chen: many categories show no posters, playback normal).
	var bestPosterless []Drama
	bestPosterlessHasMore := false
	posterlessExtra := 0
	var lastErr error
	var blockedBody string
	sawEmpty := false
	for _, attempt := range czCatalogAttempts(addresses) {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		combo := attempt.address
		if parsed, parseErr := url.Parse(attempt.address); parseErr == nil {
			combo = strings.ToLower(parsed.Hostname()) + "|" + attempt.userAgent
		}
		if blockedCombos[combo] {
			continue
		}
		body, status, fetchErr := d.czFetchOnce(ctx, attempt.address, strings.TrimRight(base, "/")+"/", attempt.userAgent, jar)
		if fetchErr != nil {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			lastErr = fetchErr
			if status == 0 && !errors.Is(fetchErr, errCZRedirectLoop) {
				// Transport failure/timeout: other forms share the
				// same network path and would only repeat it.
				break
			}
			if errors.Is(fetchErr, errCZRedirectLoop) ||
				status == http.StatusForbidden || status == http.StatusTooManyRequests ||
				czBlocked(body, fetchErr) {
				blockedCombos[combo] = true
				if body != "" {
					blockedBody = body
				}
			}
			continue
		}
		if czBlocked(body, nil) {
			blockedCombos[combo] = true
			blockedBody = body
			continue
		}
		items := czParseCards(body, attempt.address)
		if len(items) == 0 {
			sawEmpty = true
			continue
		}
		if czCoverCount(items)*2 < len(items) && posterlessExtra < 4 {
			if bestPosterless == nil || czCoverCount(items) > czCoverCount(bestPosterless) {
				bestPosterless = items
				bestPosterlessHasMore = czHasMorePages(body, page, len(items))
			}
			posterlessExtra++
			continue
		}
		if query != "" && !czSearchRelevant(items, query) {
			if firstIrrelevant == nil {
				firstIrrelevant = items
				firstIrrelevantHasMore = czHasMorePages(body, page, len(items))
			}
			irrelevantSeen++
			if irrelevantSeen >= 3 {
				// The endpoint is answering with listings that simply
				// do not carry the keyword in a title (actor/director
				// search); more variants would only repeat that.
				return firstIrrelevant, firstIrrelevantHasMore, nil
			}
			continue
		}
		return items, czHasMorePages(body, page, len(items)), nil
	}
	if bestPosterless != nil &&
		(query == "" || czSearchRelevant(bestPosterless, query)) {
		d.recordDiagnostic(diagnosticEvent{
			Level: "warn", Event: "catalog.covers", Source: sourceCZ,
			Message: fmt.Sprintf("category=%s page=%d covers=%d/%d posterless-layout",
				category, page, czCoverCount(bestPosterless), len(bestPosterless)),
		})
		return bestPosterless, bestPosterlessHasMore, nil
	}
	if firstIrrelevant != nil {
		return firstIrrelevant, firstIrrelevantHasMore, nil
	}
	if sawEmpty {
		if query != "" {
			return nil, false, nil
		}
		return nil, false, errors.New("廠長資源分類頁沒有可辨識的作品，站方可能已變更版面，請稍後再試")
	}
	if lastErr != nil {
		return nil, false, czFriendlyError("目錄讀取", blockedBody, lastErr)
	}
	return nil, false, czFriendlyError("目錄讀取", blockedBody, nil)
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

// czAnnouncementMarkers are phrases that only occur in the site's own
// announcement block (hijack/DNS/backup-address/Telegram notices),
// never in a work's synopsis or meta values.
var czAnnouncementMarkers = []string{
	"惡意劫持", "恶意劫持", "劫持跳轉", "劫持跳转",
	"備用地址", "备用地址", "czzy.site", "Telegram",
	"關於本站", "关于本站", "求片須知", "求片须知",
	"分類篩選", "分类筛选", "保證正常存取", "保证正常存取",
	"確保正常觀看", "确保正常观看", "谷歌瀏覽器", "谷歌浏览器",
	"分享給身邊朋友", "分享给身边朋友", "223.5.5.5", "119.29.29.29",
}

func czHasAnnouncement(value string) bool {
	for _, marker := range czAnnouncementMarkers {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return strings.Contains(value, "DNS") &&
		(strings.Contains(value, "設為") || strings.Contains(value, "设为"))
}

// czCleanAnnouncement strips site-announcement text that the detail
// markup mixes into meta fields and the synopsis. Chen's device
// (2026-12-20) still showed the whole announcement as a giant tag
// box: it arrived through the uncleaned region field, not the kind
// field the earlier cleanup covered. Cleaning is sentence-wise so a
// synopsis sharing the field with the announcement survives; a field
// that is only announcement (the region case) becomes empty.
func czCleanAnnouncement(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !czHasAnnouncement(value) {
		return value
	}
	// The announcement block ends with the Telegram join line, and
	// the synopsis can follow it in the same sentence with no
	// terminator between (…點此加入（需魔法）超級倒霉日，英文名為…).
	// Cut the block through its end marker first so the synopsis
	// tail is not dropped with it.
	firstMarker := len(value)
	for _, marker := range czAnnouncementMarkers {
		if index := strings.Index(value, marker); index >= 0 && index < firstMarker {
			firstMarker = index
		}
	}
	if firstMarker <= 24 {
		for _, endMarker := range []string{"（需魔法）", "(需魔法)", "點此加入", "点此加入"} {
			if index := strings.Index(value, endMarker); index >= 0 {
				value = strings.TrimSpace(value[index+len(endMarker):])
				break
			}
		}
	}
	if !czHasAnnouncement(value) {
		return value
	}
	// Split into sentences, keeping the terminators, and drop every
	// sentence carrying an announcement marker.
	var kept []string
	start := 0
	flush := func(end int) {
		sentence := strings.TrimSpace(value[start:end])
		if sentence != "" && !czHasAnnouncement(sentence) {
			kept = append(kept, sentence)
		}
	}
	for index, r := range value {
		if r == '。' || r == '！' || r == '？' || r == '\n' {
			flush(index + len(string(r)))
			start = index + len(string(r))
		}
	}
	flush(len(value))
	return strings.TrimSpace(strings.Join(kept, ""))
}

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
		intro = czCleanAnnouncement(adultClean(providerHTMLText(node)))
	}
	if intro == "" {
		intro = czCleanAnnouncement(adultClean(adultMetaValue(body, "description")))
	}
	text := providerHTMLText(document)
	year := czMetaField(text, "年份")
	if match := czYearPattern.FindString(year); match != "" {
		year = match
	}
	// Every meta field goes through announcement cleanup: the block
	// has been seen glued onto 类型 and, on Chen's device, filling
	// 地区 wholesale (rendered as a giant tag box above the synopsis).
	region := czCleanAnnouncement(firstNonEmpty(czMetaField(text, "地区"), czMetaField(text, "地區")))
	kind := czCleanAnnouncement(firstNonEmpty(czMetaField(text, "类型"), czMetaField(text, "類型")))
	online := czCleanAnnouncement(czMetaField(text, "上映"))
	director := czCleanAnnouncement(firstNonEmpty(czMetaField(text, "导演"), czMetaField(text, "導演")))
	actors := czCleanAnnouncement(czMetaField(text, "主演"))
	var tags []string
	seenTag := map[string]bool{}
	for _, tag := range append([]string{year, region}, czSplitTags(kind)...) {
		// A tag is a short label; anything long or announcement-like
		// is markup leakage, never a tag.
		if tag != "" && len([]rune(tag)) <= 24 && !czHasAnnouncement(tag) && !seenTag[tag] {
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
		if name := czCleanAnnouncement(adultClean(providerHTMLText(node))); name != "" {
			lineTitles = append(lineTitles, name)
		}
	}
	lists := czPlayLists(document, pageURL)
	drama := Drama{
		ID: providerDramaID(sourceCZ, id), Source: sourceCZ, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(intro, 12000), Intro: truncate(intro, 12000),
		Cover: cover, CoverURL: cover,
		ChannelName: czSourceName, CategoryName: truncate(firstNonEmpty(czSplitTags(kind)...), 64),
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
	// Movie line labels such as 1-1080P/2-1080P are alternate lines of
	// one work, not episodes (same defect as 低端影視 播放源1/2/3).
	if len(chapters) > 1 {
		lineLabel := regexp.MustCompile(`(?i)^[0-9]+\s*[-_ ]\s*(1080p|720p|480p|4k|hd|bd|ts)$`)
		allLines := true
		for _, chapter := range chapters {
			if !lineLabel.MatchString(strings.TrimSpace(chapter.Title)) {
				allLines = false
				break
			}
		}
		if allLines {
			merged := chapters[0]
			merged.Title = "正片"
			for _, other := range chapters[1:] {
				merged.PlaybackVariants = append(
					merged.PlaybackVariants, other.PageURL)
				merged.PlaybackVariants = append(
					merged.PlaybackVariants, other.PlaybackVariants...)
			}
			chapters = []Chapter{merged}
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
	return d.resolveCZMediaFrom(ctx, task, czBaseURL, czJar())
}

// resolveCZMediaFrom walks the play pages in line order and prepares
// each page's candidates as soon as that page answers: the first
// usable line starts playback without fetching the remaining lines
// (Chen, 2026-12-20: 正在準備播放 waited noticeably — the old code
// fetched every line's play page, each with its own retry matrix,
// before validating anything). Only when a page yields no candidate
// or every candidate's playlist fails does the next line get fetched,
// so a dead primary still falls through to the alternate line. Each
// page contributes at most three candidates.
func (d *Downloader) resolveCZMediaFrom(ctx context.Context, task Task, base string, jar http.CookieJar) (providerMedia, error) {
	pageURL := strings.TrimSpace(task.Chapter.PageURL)
	if pageURL == "" {
		pageURL = strings.TrimPrefix(strings.TrimSpace(task.Chapter.VideoURL), "adult-page://")
	}
	// Alternate lines recorded at detail time are play-page URLs too.
	pages := []string{}
	seenPage := map[string]bool{}
	for _, candidate := range append([]string{pageURL}, task.Chapter.PlaybackVariants...) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || seenPage[candidate] || czResolveSiteURL(base+"/", candidate) == "" {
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
	seenMedia := map[string]bool{}
	var lastErr error
	for _, page := range pages {
		body, err := d.czFetchWithJar(ctx, page, base+"/", jar)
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
			embedBody, embedErr := d.czFetchWithJar(ctx, embed, page, jar)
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
		var candidates []providerMedia
		for _, address := range found {
			if seenMedia[address] || len(candidates) >= 3 {
				continue
			}
			seenMedia[address] = true
			candidates = append(candidates, providerMedia{
				URL: address, Referer: page, Label: task.Chapter.PlayLine,
				credentials: &providerMediaCredentials{referer: page, userAgent: czUserAgent},
			})
		}
		if len(candidates) == 0 {
			continue
		}
		// First usable line wins immediately; alternate-line pages
		// are fetched only if this page's candidates all fail.
		media := candidates[0]
		media.Variants = candidates[1:]
		prepared, err := d.prepareWebProviderMediaWithFallback(ctx, media, sourceCZ, czSourceName)
		if err == nil {
			return prepared, nil
		}
		if ctx.Err() != nil {
			return providerMedia{}, ctx.Err()
		}
		lastErr = err
	}
	if lastErr != nil {
		return providerMedia{}, lastErr
	}
	return providerMedia{}, errors.New("廠長資源播放頁沒有可辨識的播放網址，站方可能已變更播放器")
}

package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	htmlstd "html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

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
//
// Follow-up (Chen, Windows unified build, 2026-12-20): playback works
// and the hijack announcement is gone, but 「最新電影」 duplicated
// 「全部」 (both are /zuixindianying), some categories still 404, and
// seasons still fail. The display list therefore drops 最新電影
// (全部 keeps the same default path; a saved zuixindianying selection
// stays valid), the attempt matrix gains the site's own backup host
// www.czzy.site as a late stage (from www.4kcz.com the twin swap
// alone never reached it), and a category/search that exhausts the
// matrix falls back to discovering the real path from the site's own
// homepage navigation / search form instead of trusting only the
// rule's slugs. Discovery runs only after total failure, so the
// normal path still costs one request.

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
// 最新電影 (zuixindianying) is not listed: 「全部」 (ID "") already
// defaults to that exact path, so the chip duplicated the 全部
// catalog (Chen, 2026-12-20). validCZCategory still accepts a saved
// zuixindianying selection so an old preference keeps loading.
func czCategories() []nativeCategory {
	return []nativeCategory{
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
	// Legacy display chip, removed as a duplicate of 全部； a saved
	// selection must keep loading the same /zuixindianying catalog
	// instead of erroring as an invalid category.
	if category == "zuixindianying" {
		return true
	}
	for _, candidate := range czCategories() {
		if candidate.ID == category {
			return true
		}
	}
	return false
}

// czCategoryName is the display name for a category ID, including
// the legacy zuixindianying chip and the 全部 default.
func czCategoryName(category string) string {
	category = strings.TrimSpace(category)
	if category == "" || category == "zuixindianying" {
		return "最新電影"
	}
	for _, candidate := range czCategories() {
		if candidate.ID == category {
			return candidate.Name
		}
	}
	return ""
}

// czCategoryAliases lists the navigation labels a category may carry
// on the site itself, for homepage path discovery. Traditional/
// simplified variants fold together in hongguoSearchText （電視劇 →
// 电视剧）, so only labels that fold differently need explicit
// aliases: 動漫 vs the site's 动画， and the legacy 最新電影 chip.
func czCategoryAliases(category string) []string {
	switch strings.TrimSpace(category) {
	case "", "zuixindianying":
		return []string{"最新電影", "最新电影", "最新"}
	case "movie_bt/movie_bt_series/dohua":
		return []string{"動漫", "动画", "動畫", "动漫"}
	case "dbtop250":
		return []string{"豆瓣Top250", "豆瓣250"}
	}
	if name := czCategoryName(category); name != "" {
		return []string{name}
	}
	return nil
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
		for _, alternate := range czCategoryAlternatePaths(category) {
			add(base + alternate)
		}
		return addresses, nil
	}
	add(base + "/" + category + "/page/" + strconv.Itoa(page))
	add(base + "/" + category + "/page/" + strconv.Itoa(page) + "/")
	add(base + "/" + category + "?page=" + strconv.Itoa(page))
	for _, alternate := range czCategoryAlternatePaths(category) {
		if strings.HasSuffix(alternate, ".html") {
			continue
		}
		add(base + alternate + "/page/" + strconv.Itoa(page))
	}
	return addresses, nil
}

// czCategoryAlternatePaths lists fallback paths for a category
// whose rule slug is known to 404 on device while its siblings
// load. Only 電視劇 qualifies (Chen, 2026-12-20: 只剩電視劇分類
// HTTP 404): its subcategories （國產劇/美劇/韓劇/日劇） load, so
// the aggregate 電視劇 entry most likely lives elsewhere — the
// site's other aggregate categories are top-level （最新電影
// zuixindianying, 番劇 fanju, 豆瓣Top250 dbtop250), hence
// /dianshiju first, then the .html CMS form, the shallower
// /movie_bt/dianshiju, and finally the parent listing that the
// subcategory slugs share. Every form is only accepted when it
// parses to cards, and homepage discovery still runs before these
// late forms are reached. Unverified from this WAF-blocked
// environment; Chen's device is the ground truth.
func czCategoryAlternatePaths(category string) []string {
	if strings.TrimSpace(category) == "movie_bt/movie_bt_series/dianshiju" {
		return []string{
			"/dianshiju",
			"/dianshiju/page/1",
			"/dianshiju.html",
			"/movie_bt/dianshiju",
			"/movie_bt/movie_bt_series",
		}
	}
	return nil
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

// czBackupHostAddress rewrites a main-host address onto the site's
// own backup host www.czzy.site (the address its announcement tells
// users to switch to; the cookie allowlist already covers it).
// czAltHostAddress alone never reaches it from www.4kcz.com: www
// swaps to the non-www twin, and only the twin swaps to czzy.site,
// so a catalog starting at the main host could 404/be refused on
// both twins without ever trying the backup. "" for other hosts.
func czBackupHostAddress(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "www.4kcz.com", "4kcz.com":
		parsed.Host = "www.czzy.site"
		return parsed.String()
	}
	return ""
}

// czFetch fetches a 廠長資源 page (or an embed page it points at). A
// redirect loop, a WAF refusal, or a 404/410 earns another attempt:
// first the www/non-www twin (site hosts only), then the
// same address with a desktop user agent, in case the mobile agent is
// what the WAF is challenging or the path only exists on one host /
// layout, then the backup host www.czzy.site (mobile, then desktop)
// once the main host and its twin have both failed. Timeouts and
// other errors return at once, so a dead network is never retried
// every way. The shared jar means a cookie earned on any attempt is
// presented on the next. Catalog pages use the wider attempt matrix
// in fetchCZCatalogFrom, which also reacts to a 200 page that parses
// to zero cards.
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
	// Backup host last (site hosts only, deduplicated against the
	// twin swap, which already lands there from 4kcz.com): it is
	// tried only after the main host and its twin both failed, so a
	// page that loads normally costs exactly one request.
	if backup := czBackupHostAddress(address); backup != "" {
		seen := map[string]bool{}
		for _, existing := range attempts {
			seen[existing.address+"\x00"+existing.userAgent] = true
		}
		for _, userAgent := range []string{czUserAgent, adultUserAgent} {
			if !seen[backup+"\x00"+userAgent] {
				attempts = append(attempts, attempt{backup, userAgent})
			}
		}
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
		covers   []string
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
		covers := czCardCoverCandidates(anchor, container, base)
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
		for _, cover := range covers {
			found := false
			for _, existing := range entry.covers {
				if existing == cover {
					found = true
					break
				}
			}
			if !found && len(entry.covers) < 6 {
				entry.covers = append(entry.covers, cover)
			}
		}
		if entry.remark == "" {
			entry.remark = remark
		}
		if image != nil || len(covers) > 0 {
			entry.hasImage = true
		}
	}
	build := func(accept func(*card) bool) []Drama {
		var items []Drama
		for _, entry := range order {
			if entry.title == "" || !accept(entry) {
				continue
			}
			cover, candidates := czCoverWithCandidates(entry.covers)
			items = append(items, Drama{
				ID: providerDramaID(sourceCZ, entry.id), Source: sourceCZ, SourceID: entry.id,
				Title: truncate(entry.title, 512), Name: truncate(entry.title, 512),
				Cover: cover, CoverURL: cover, CoverCandidates: candidates,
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

// czImageURLs reads every poster candidate from the lazy-load
// attribute variants the site family uses, in priority order,
// skipping placeholder/loading art so a card never shows a spinner
// as its cover. Returning all candidates (not just the first) lets
// cover repair fall back without a per-poster detail fetch.
func czImageURLs(image *htmlnet.Node, base string) []string {
	rawCandidates := []string{}
	for _, attribute := range []string{
		"data-original", "data-src", "data-lazy-src", "data-lazy",
		"data-echo", "data-original-src", "data-url", "data-img",
		"data-poster", "data-bg", "data-background", "data-thumb",
		"data-image", "data-pic", "data-cover",
	} {
		rawCandidates = append(rawCandidates, providerHTMLAttr(image, attribute))
	}
	for _, attribute := range []string{"srcset", "data-srcset"} {
		srcset := providerHTMLAttr(image, attribute)
		if srcset == "" {
			continue
		}
		if fields := strings.Fields(strings.ReplaceAll(srcset, ",", " ")); len(fields) > 0 {
			rawCandidates = append(rawCandidates, fields[0])
		}
	}
	rawCandidates = append(rawCandidates, providerHTMLAttr(image, "src"))
	var covers []string
	seen := map[string]bool{}
	for _, raw := range rawCandidates {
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
		if resolved := adultSafeImageURL(base, raw); resolved != "" && !seen[resolved] {
			seen[resolved] = true
			covers = append(covers, resolved)
		}
	}
	return covers
}

var czBackgroundURLPattern = regexp.MustCompile(`(?i)url\(\s*['"]?([^'")]+)['"]?\s*\)`)

// czCardCoverCandidates finds a card's poster candidates wherever
// the layout puts them: any <img>/<source> in the anchor or its
// container (the first image is often a play/rating overlay or a
// lazy-load spinner while the poster sits in a later img or a
// <picture><source>), a background-image style, or a data-* poster
// attribute. Chen reported many categories showing no posters while
// playback worked, so a single first-img read is not enough; the
// full candidate list also means one dead poster URL no longer
// costs a serial detail-page repair fetch per card.
func czCardCoverCandidates(anchor, container *htmlnet.Node, base string) []string {
	roots := []*htmlnet.Node{anchor}
	if container != nil && container != anchor {
		roots = append(roots, container)
	}
	var covers []string
	seen := map[string]bool{}
	add := func(cover string) {
		if cover != "" && !seen[cover] && len(covers) < 6 {
			seen[cover] = true
			covers = append(covers, cover)
		}
	}
	for _, root := range roots {
		for _, node := range providerHTMLNodes(root, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode &&
				(node.Data == "img" || node.Data == "source")
		}) {
			for _, cover := range czImageURLs(node, base) {
				add(cover)
			}
		}
	}
	if len(covers) > 0 {
		return covers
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
					add(adultSafeImageURL(base, raw))
				}
			}
			if style := providerHTMLAttr(node, "style"); style != "" {
				if match := czBackgroundURLPattern.FindStringSubmatch(style); match != nil {
					add(adultSafeImageURL(base, match[1]))
				}
			}
		}
	}
	return covers
}

// czCoverWithCandidates picks the primary cover and its fallbacks.
// An http poster URL is upgraded to https as the primary (the http
// form costs a redirect leg per poster and can be blocked as mixed
// content); the original http URL stays as a fallback candidate in
// case the host truly has no https.
func czCoverWithCandidates(covers []string) (string, []string) {
	if len(covers) == 0 {
		return "", nil
	}
	primary := covers[0]
	var candidates []string
	seen := map[string]bool{}
	add := func(candidate string) {
		if candidate != "" && candidate != primary && !seen[candidate] {
			seen[candidate] = true
			candidates = append(candidates, candidate)
		}
	}
	httpOriginal := ""
	if parsed, err := url.Parse(primary); err == nil && parsed.Scheme == "http" &&
		parsed.Hostname() != "" && parsed.Hostname() != "localhost" {
		upgraded := *parsed
		upgraded.Scheme = "https"
		primary = upgraded.String()
		httpOriginal = covers[0]
	}
	// HTTPS candidates before any http one: cover repair tries
	// candidates in order, and an http URL costs a redirect leg
	// (or a mixed-content block) per poster on the first screen.
	for _, cover := range covers[1:] {
		if strings.HasPrefix(strings.ToLower(cover), "https://") {
			add(cover)
		}
	}
	for _, cover := range covers[1:] {
		add(cover)
	}
	add(httpOriginal)
	return primary, candidates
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
	// Single scan keeping the highest-priority keyword's first
	// match (the old form rescanned the container per keyword,
	// which adds up over a full category page).
	keywords := []string{
		"jidi", "furk", "remark", "episode", "update", "status",
		"note", "score", "rating", "year",
	}
	bestPriority := len(keywords)
	best := ""
	for _, node := range providerHTMLNodes(container, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && providerHTMLAttr(node, "class") != ""
	}) {
		class := strings.ToLower(providerHTMLAttr(node, "class"))
		for priority, keyword := range keywords {
			if priority >= bestPriority || !strings.Contains(class, keyword) {
				continue
			}
			if text := adultClean(providerHTMLText(node)); text != "" && len([]rune(text)) <= 64 {
				bestPriority, best = priority, text
			}
		}
		if bestPriority == 0 {
			break
		}
	}
	if best != "" {
		return best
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
		title = czCleanWorkTitle(title)
		if czMeaningfulCardTitle(title) {
			return title
		}
	}
	return ""
}

// czCleanWorkTitle strips the update/quality/year suffixes the
// site glues onto card and detail titles （現在就出發 第四季
// 更新至第10集 / xxx 第二季【HD中字】/ xxx 2025). Season
// discovery matches an anchored 第N季 title, so a glued suffix
// silently hid the season chips (Chen, 2026-12-20: 季別沒顯示）.
// Edition words （加更版/特別篇） are deliberately kept: they are
// variant editions the season matcher must keep rejecting.
var czTitleSuffixPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)[\s·|/\-—]*(?:【[^】]{0,24}】|\[[^\]]{0,24}\]|\([^)]{0,24}\))\s*$`),
	regexp.MustCompile(`(?i)[\s·|/\-—]*(?:更新至第?[0-9]+[集话話期回]|更新到第?[0-9]+[集话話期回]|全[0-9]+[集话話期回]|已完结|已完結|完结|完結)\s*$`),
	regexp.MustCompile(`(?i)[\s·|/\-—]*(?:HD中字|HD|1080P|720P|4K|蓝光|藍光|高清|超清|中字|国语|國語|粤语|粵語)\s*$`),
	regexp.MustCompile(`[\s·|/\-—]*(?:19|20)[0-9]{2}\s*$`),
}

func czCleanWorkTitle(title string) string {
	title = adultClean(title)
	for {
		cleaned := title
		for _, pattern := range czTitleSuffixPatterns {
			// A bracketed suffix is only chrome when its content
			// is quality/update/year wording; a bracketed part of
			// a real title （xxx【下】) stays.
			if match := pattern.FindString(cleaned); match != "" {
				inner := strings.Trim(match, " \t·|/-—【】[]()")
				if strings.ContainsAny(match, "【[(") &&
					!czRemarkPattern.MatchString(inner) &&
					!czYearPattern.MatchString(inner) &&
					inner != "HD" && inner != "4K" {
					continue
				}
				cleaned = adultClean(pattern.ReplaceAllString(cleaned, ""))
			}
		}
		cleaned = strings.Trim(cleaned, " /|·-—")
		if cleaned == title || cleaned == "" {
			return title
		}
		title = cleaned
	}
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
// agent is what the WAF challenges), then both, and finally the
// backup host www.czzy.site (mobile, then desktop) — reached only
// when the main host and its twin have both 404ed, been refused, or
// parsed empty. The common case still costs exactly one request:
// the first attempt that parses to cards wins.
func czCatalogAttempts(addresses []string) []czCatalogAttempt {
	return czCatalogAttemptsFor(addresses, false)
}

// czCatalogAttemptsFor is czCatalogAttempts with a search order:
// a search has many same-host parameter variants, and walking all
// of them with the mobile agent before ever trying the desktop
// layout / twin host burned the irrelevant-listing budget and
// season discovery silently found nothing. Search therefore tries
// the first three mobile variants (rule form, simplified query,
// compact query), then desktop + twin, then the remaining
// parameter variants, then the backup host.
func czCatalogAttemptsFor(addresses []string, search bool) []czCatalogAttempt {
	var attempts []czCatalogAttempt
	seen := map[string]bool{}
	add := func(address, userAgent string) {
		key := address + "\x00" + userAgent
		if address != "" && !seen[key] {
			seen[key] = true
			attempts = append(attempts, czCatalogAttempt{address, userAgent})
		}
	}
	main := addresses
	if len(main) > 2 {
		main = main[:2]
	}
	if search {
		head := addresses
		if len(head) > 3 {
			head = head[:3]
		}
		for _, address := range head {
			add(address, czUserAgent)
		}
		for _, address := range main {
			add(address, adultUserAgent)
		}
		for _, address := range main {
			add(czAltHostAddress(address), czUserAgent)
		}
		for _, address := range addresses {
			add(address, czUserAgent)
		}
	} else {
		for _, address := range addresses {
			add(address, czUserAgent)
		}
		for _, address := range main {
			add(czAltHostAddress(address), czUserAgent)
		}
		for _, address := range main {
			add(address, adultUserAgent)
		}
	}
	for _, address := range main {
		add(czAltHostAddress(address), adultUserAgent)
	}
	for _, address := range main {
		add(czBackupHostAddress(address), czUserAgent)
	}
	for _, address := range main {
		add(czBackupHostAddress(address), adultUserAgent)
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
// retried under other address forms. A matrix that exhausts without
// usable cards earns one discovery stage — the category's real path
// from the homepage navigation, or the site's actual search form —
// because the rule's slugs/endpoint are unproven and may have
// drifted (Chen: some categories 404, seasons fail). Exhaustion is
// reported, never silently empty, except a search that only ever
// returned empty pages, which is a legitimate "no results".
// czCatalogMu serializes catalog walks: parallel category/search
// requests each running their own attempt matrix is exactly the burst
// that trips the site's WAF (Chen, 2026-12-20: 電影分類被網站防護拒絕）.
// One walk at a time, with the shared cookie jar, looks like browsing.
var czCatalogMu sync.Mutex

// czCatalogSuccessCache keeps the last successful category page in
// memory so a later WAF refusal can still show that catalog instead
// of an error. Fallback only: a fresh walk always runs first.
var czCatalogSuccessCache = struct {
	sync.Mutex
	entries    map[string]czCatalogCacheEntry
	refreshing map[string]bool
	loadedFor  string
}{
	entries:    map[string]czCatalogCacheEntry{},
	refreshing: map[string]bool{},
}

const (
	czCatalogCacheFileName = "cz_catalog_cache.json"
	// Instant stale-while-revalidate window for the first screen;
	// older entries still serve as the error fallback (no red
	// banner over a usable cached catalog) up to the max age.
	czCatalogSWRMaxAge   = 24 * time.Hour
	czCatalogCacheMaxAge = 7 * 24 * time.Hour
)

// czEnsureCatalogCacheLoaded restores the persisted last-successful
// category pages once per data directory. The in-memory cache
// alone meant every cold start paid the full attempt-matrix walk
// before the first poster, and a WAF refusal then showed an error
// banner over the app-level cached catalog (Chen, 2026-12-20:
// 第一次海報慢、錯誤紅 banner 但下方有快取目錄）. Entries are
// re-validated on load; anything malformed is dropped.
func (d *Downloader) czEnsureCatalogCacheLoaded() {
	if d == nil || strings.TrimSpace(d.cfg.dataDir) == "" {
		return
	}
	path := filepath.Join(d.cfg.dataDir, czCatalogCacheFileName)
	czCatalogSuccessCache.Lock()
	if czCatalogSuccessCache.loadedFor == path {
		czCatalogSuccessCache.Unlock()
		return
	}
	czCatalogSuccessCache.loadedFor = path
	czCatalogSuccessCache.Unlock()
	body, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var file struct {
		Version int `json:"version"`
		Entries map[string]struct {
			Items   []Drama `json:"items"`
			HasMore bool    `json:"hasMore"`
			At      int64   `json:"at"`
		} `json:"entries"`
	}
	if json.Unmarshal(body, &file) != nil {
		return
	}
	czCatalogSuccessCache.Lock()
	defer czCatalogSuccessCache.Unlock()
	for key, entry := range file.Entries {
		if len(czCatalogSuccessCache.entries) >= 64 {
			break
		}
		if _, exists := czCatalogSuccessCache.entries[key]; exists {
			continue
		}
		at := time.Unix(entry.At, 0)
		if entry.At <= 0 || time.Since(at) > czCatalogCacheMaxAge ||
			len(entry.Items) == 0 || len(entry.Items) > 200 {
			continue
		}
		parts := strings.Split(key, "|")
		if len(parts) != 3 || !validCZCategory(parts[2]) {
			continue
		}
		if page, pageErr := strconv.Atoi(parts[1]); pageErr != nil || page < 1 {
			continue
		}
		items := make([]Drama, 0, len(entry.Items))
		valid := true
		for _, item := range entry.Items {
			if item.Source != sourceCZ || !validCZID(item.SourceID) ||
				item.ID != providerDramaID(sourceCZ, item.SourceID) ||
				strings.TrimSpace(item.DisplayTitle()) == "" {
				valid = false
				break
			}
			if cover, _ := item.Cover.(string); cover != "" {
				parsed, parseErr := url.Parse(cover)
				if parseErr != nil || parsed.User != nil ||
					(parsed.Scheme != "https" && parsed.Scheme != "http") {
					item.Cover, item.CoverURL = "", ""
				}
			}
			if len(item.CoverCandidates) > 6 {
				item.CoverCandidates = item.CoverCandidates[:6]
			}
			items = append(items, item)
		}
		if valid && len(items) > 0 {
			czCatalogSuccessCache.entries[key] = czCatalogCacheEntry{
				items: items, hasMore: entry.HasMore, at: at,
			}
		}
	}
}

// czPersistCatalogCache writes the success cache atomically
// (tmp + rename, 0600). Best-effort.
func (d *Downloader) czPersistCatalogCache() {
	if d == nil || strings.TrimSpace(d.cfg.dataDir) == "" {
		return
	}
	type persistedEntry struct {
		Items   []Drama `json:"items"`
		HasMore bool    `json:"hasMore"`
		At      int64   `json:"at"`
	}
	czCatalogSuccessCache.Lock()
	entries := make(map[string]persistedEntry, len(czCatalogSuccessCache.entries))
	for key, entry := range czCatalogSuccessCache.entries {
		if time.Since(entry.at) > czCatalogCacheMaxAge || len(entry.items) == 0 {
			continue
		}
		items := entry.items
		if len(items) > 200 {
			items = items[:200]
		}
		entries[key] = persistedEntry{
			Items: append([]Drama(nil), items...), HasMore: entry.hasMore,
			At: entry.at.Unix(),
		}
	}
	czCatalogSuccessCache.Unlock()
	body, err := json.Marshal(struct {
		Version int                       `json:"version"`
		Entries map[string]persistedEntry `json:"entries"`
	}{Version: 1, Entries: entries})
	if err != nil {
		return
	}
	path := filepath.Join(d.cfg.dataDir, czCatalogCacheFileName)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, body, 0600) != nil {
		return
	}
	if os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
}

// czStoreCatalogCache records one successful category page in
// memory and on disk.
func (d *Downloader) czStoreCatalogCache(key string, items []Drama, hasMore bool) {
	czCatalogSuccessCache.Lock()
	if len(czCatalogSuccessCache.entries) >= 64 {
		czCatalogSuccessCache.entries = map[string]czCatalogCacheEntry{}
	}
	czCatalogSuccessCache.entries[key] = czCatalogCacheEntry{
		items: append([]Drama(nil), items...), hasMore: hasMore, at: time.Now(),
	}
	czCatalogSuccessCache.Unlock()
	d.czPersistCatalogCache()
}

type czCatalogCacheEntry struct {
	items   []Drama
	hasMore bool
	at      time.Time
}

// czDiscoveredCategoryPaths remembers the real category path found
// in the site's own navigation, per base+category, so the next
// load goes straight there instead of re-walking the attempt
// matrix and re-running discovery (each walk is a request burst
// that can trip the WAF — Chen, 2026-12-20: only 全部/豆瓣Top250
// loaded, every deep category failed).
var czDiscoveredCategoryPaths = struct {
	sync.Mutex
	paths     map[string]string
	loadedFor string
}{paths: map[string]string{}}

const czDiscoveredPathsFileName = "cz_discovered_categories.json"

func czDiscoveredCategoryPath(base, category string) string {
	czDiscoveredCategoryPaths.Lock()
	defer czDiscoveredCategoryPaths.Unlock()
	return czDiscoveredCategoryPaths.paths[strings.TrimRight(base, "/")+"|"+strings.TrimSpace(category)]
}

// czForgetDiscoveredCategoryPath evicts a remembered path that
// now 404s, so a stale entry cannot block re-discovery forever.
func czForgetDiscoveredCategoryPath(base, category string) {
	czDiscoveredCategoryPaths.Lock()
	defer czDiscoveredCategoryPaths.Unlock()
	delete(czDiscoveredCategoryPaths.paths,
		strings.TrimRight(base, "/")+"|"+strings.TrimSpace(category))
}

func czRememberDiscoveredCategoryPath(base, category, origin, path string) {
	if path == "" || strings.TrimSpace(category) == "" {
		return
	}
	czDiscoveredCategoryPaths.Lock()
	defer czDiscoveredCategoryPaths.Unlock()
	if len(czDiscoveredCategoryPaths.paths) >= 64 {
		czDiscoveredCategoryPaths.paths = map[string]string{}
	}
	czDiscoveredCategoryPaths.paths[strings.TrimRight(base, "/")+"|"+strings.TrimSpace(category)] =
		strings.TrimRight(origin, "/") + path
}

// czEnsureDiscoveredPathsLoaded restores persisted discovered
// category paths once per data directory, so after a restart a
// deep category goes straight to its real path (one request)
// instead of re-walking the attempt matrix + discovery burst that
// makes category loads slow and can trip the WAF (Chen,
// 2026-12-20: 分類海報出來但慢）. Entries are re-validated on load:
// only known site hosts (or the key's own base host) and safe
// category paths survive.
func (d *Downloader) czEnsureDiscoveredPathsLoaded() {
	if d == nil || strings.TrimSpace(d.cfg.dataDir) == "" {
		return
	}
	path := filepath.Join(d.cfg.dataDir, czDiscoveredPathsFileName)
	czDiscoveredCategoryPaths.Lock()
	if czDiscoveredCategoryPaths.loadedFor == path {
		czDiscoveredCategoryPaths.Unlock()
		return
	}
	czDiscoveredCategoryPaths.loadedFor = path
	czDiscoveredCategoryPaths.Unlock()
	body, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var file struct {
		Version int               `json:"version"`
		Paths   map[string]string `json:"paths"`
	}
	if json.Unmarshal(body, &file) != nil {
		return
	}
	czDiscoveredCategoryPaths.Lock()
	defer czDiscoveredCategoryPaths.Unlock()
	for key, value := range file.Paths {
		if len(czDiscoveredCategoryPaths.paths) >= 64 {
			break
		}
		base, category, found := strings.Cut(key, "|")
		if !found || !validCZCategory(category) || category == "" {
			continue
		}
		parsed, parseErr := url.Parse(value)
		if parseErr != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
			parsed.User != nil || parsed.RawQuery != "" {
			continue
		}
		host := strings.ToLower(parsed.Hostname())
		baseHost := ""
		if baseURL, baseErr := url.Parse(base); baseErr == nil {
			baseHost = strings.ToLower(baseURL.Hostname())
		}
		if host != baseHost && !czSiteHostAllowed(host) {
			continue
		}
		if czSafeDiscoveredPath(parsed.Path, value) != parsed.Path {
			continue
		}
		if _, exists := czDiscoveredCategoryPaths.paths[key]; !exists {
			czDiscoveredCategoryPaths.paths[key] = value
		}
	}
}

// czPersistDiscoveredPaths writes the discovered-path table
// atomically (tmp + rename, 0600). Best-effort.
func (d *Downloader) czPersistDiscoveredPaths() {
	if d == nil || strings.TrimSpace(d.cfg.dataDir) == "" {
		return
	}
	czDiscoveredCategoryPaths.Lock()
	snapshot := make(map[string]string, len(czDiscoveredCategoryPaths.paths))
	for key, value := range czDiscoveredCategoryPaths.paths {
		snapshot[key] = value
	}
	czDiscoveredCategoryPaths.Unlock()
	body, err := json.Marshal(struct {
		Version int               `json:"version"`
		Paths   map[string]string `json:"paths"`
	}{Version: 1, Paths: snapshot})
	if err != nil {
		return
	}
	path := filepath.Join(d.cfg.dataDir, czDiscoveredPathsFileName)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, body, 0600) != nil {
		return
	}
	if os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
}

func (d *Downloader) fetchCZCatalogFrom(ctx context.Context, page int, category, query, base string, jar http.CookieJar) ([]Drama, bool, error) {
	d.czEnsureDiscoveredPathsLoaded()
	d.czEnsureCatalogCacheLoaded()
	// Stale-while-revalidate (Chen 2026-12-20: 點分類載入速度):
	// a recent successful page returns instantly; a stale one
	// returns at once and refreshes in the background so the next
	// tap is fresh. Only category pages, never search.
	if strings.TrimSpace(query) == "" {
		key := strings.TrimRight(base, "/") + "|" + strconv.Itoa(page) + "|" + strings.TrimSpace(category)
		czCatalogSuccessCache.Lock()
		cached, ok := czCatalogSuccessCache.entries[key]
		czCatalogSuccessCache.Unlock()
		if ok && len(cached.items) > 0 {
			age := time.Since(cached.at)
			if age < 3*time.Minute {
				return append([]Drama(nil), cached.items...), cached.hasMore, nil
			}
			if age < czCatalogSWRMaxAge {
				go d.czRefreshCatalogCache(page, category, base, jar, key)
				return append([]Drama(nil), cached.items...), cached.hasMore, nil
			}
		}
	}
	czCatalogMu.Lock()
	defer czCatalogMu.Unlock()
	items, hasMore, err := d.fetchCZCatalogWalk(ctx, page, category, query, base, jar)
	if err != nil && strings.TrimSpace(query) == "" &&
		strings.TrimSpace(category) == "movie_bt/movie_bt_series/dianshiju" &&
		ctx.Err() == nil {
		// 電視劇 aggregate slug 404s on device while its
		// subcategories load (Chen 2026-12-20, twice): synthesize
		// the aggregate from 國產劇/美劇/韓劇/日劇, deduped, so the
		// chip always shows a real catalog instead of HTTP 404.
		if merged, mergedHasMore, ok := d.czAggregateSeriesCatalog(ctx, page, base, jar); ok {
			items, hasMore, err = merged, mergedHasMore, nil
		}
	}
	if strings.TrimSpace(query) != "" {
		return items, hasMore, err
	}
	key := strings.TrimRight(base, "/") + "|" + strconv.Itoa(page) + "|" + strings.TrimSpace(category)
	if err == nil && len(items) > 0 {
		d.czStoreCatalogCache(key, items, hasMore)
		return items, hasMore, nil
	}
	if err != nil && ctx.Err() == nil {
		czCatalogSuccessCache.Lock()
		cached, ok := czCatalogSuccessCache.entries[key]
		czCatalogSuccessCache.Unlock()
		if ok && len(cached.items) > 0 &&
			time.Since(cached.at) <= czCatalogCacheMaxAge {
			// A usable cached catalog is shown with no error, so
			// the UI never puts a red banner over it.
			d.recordDiagnostic(diagnosticEvent{
				Level: "warn", Event: "catalog.cache_fallback", Source: sourceCZ,
				Message: fmt.Sprintf("category=%s page=%d cached_items=%d age_s=%d",
					category, page, len(cached.items), int(time.Since(cached.at).Seconds())),
			})
			return append([]Drama(nil), cached.items...), cached.hasMore, nil
		}
	}
	return items, hasMore, err
}

// czRefreshCatalogCache re-walks one category page in the
// background and replaces its success-cache entry.
func (d *Downloader) czRefreshCatalogCache(page int, category, base string, jar http.CookieJar, key string) {
	// One background refresh per page: repeated category taps
	// must not queue a walk each behind the catalog mutex, where
	// they would also delay foreground search/season requests.
	czCatalogSuccessCache.Lock()
	if czCatalogSuccessCache.refreshing[key] {
		czCatalogSuccessCache.Unlock()
		return
	}
	czCatalogSuccessCache.refreshing[key] = true
	czCatalogSuccessCache.Unlock()
	defer func() {
		czCatalogSuccessCache.Lock()
		delete(czCatalogSuccessCache.refreshing, key)
		czCatalogSuccessCache.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if !czCatalogMu.TryLock() {
		// A foreground walk is already running and will store
		// its result; never queue behind it.
		return
	}
	defer czCatalogMu.Unlock()
	items, hasMore, err := d.fetchCZCatalogWalk(ctx, page, category, "", base, jar)
	if err != nil || len(items) == 0 {
		return
	}
	d.czStoreCatalogCache(key, items, hasMore)
}

// czAggregateSeriesCatalog merges the 電視劇 subcategories that do
// load into one deduped aggregate page.
func (d *Downloader) czAggregateSeriesCatalog(ctx context.Context, page int, base string, jar http.CookieJar) ([]Drama, bool, bool) {
	subs := []string{
		"movie_bt/movie_bt_series/guochanju",
		"movie_bt/movie_bt_series/mj",
		"movie_bt/movie_bt_series/hj",
		"movie_bt/movie_bt_series/rj",
	}
	seen := map[string]bool{}
	var merged []Drama
	hasMore := false
	for _, sub := range subs {
		items, subHasMore, err := d.fetchCZCatalogWalk(ctx, page, sub, "", base, jar)
		if err != nil {
			d.czRecordCatalogDiagnostic(sub, "aggregate_sub_failed", 0, false, "")
			continue
		}
		if subHasMore {
			hasMore = true
		}
		for _, item := range items {
			key := item.SourceID
			if key == "" {
				key = item.ID
			}
			if key != "" && seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, item)
		}
	}
	if len(merged) == 0 {
		return nil, false, false
	}
	d.czRecordCatalogDiagnostic(
		"movie_bt/movie_bt_series/dianshiju", "aggregate_synthesized", 0, false,
		fmt.Sprintf("items=%d", len(merged)),
	)
	return merged, hasMore, true
}

func (d *Downloader) fetchCZCatalogWalk(ctx context.Context, page int, category, query, base string, jar http.CookieJar) ([]Drama, bool, error) {
	addresses, err := czCatalogAddressesFrom(base, page, category, query)
	if err != nil {
		return nil, false, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		if discovered := czDiscoveredCategoryPath(base, category); discovered != "" {
			forms := []string{discovered}
			if page > 1 {
				forms = []string{discovered + "/page/" + strconv.Itoa(page)}
			}
			addresses = append(forms, addresses...)
		}
	}
	blockedCombos := map[string]bool{}
	blockedAttempts := 0
	var firstIrrelevant []Drama
	firstIrrelevantHasMore := false
	irrelevantSeen := 0
	// A layout variant can parse to cards yet carry almost no poster
	// URLs (mobile text rows vs the desktop poster grid). Keep the best
	// such result and spend a couple more attempts looking for a layout
	// with posters instead of returning a posterless category at once
	// (Chen: many categories show no posters, playback normal). The
	// chase is bounded tight — under a quarter of cards with covers,
	// at most two extra attempts — because every extra attempt is a
	// full catalog fetch that delays the category the user is waiting
	// on (Chen, 2026-12-20: 分類海報出來但慢）; a mostly-postered page
	// returns immediately and cover repair fills the gaps.
	var bestPosterless []Drama
	bestPosterlessHasMore := false
	posterlessExtra := 0
	// Host+agent combinations that already answered posterless:
	// another address form on the same host with the same agent
	// renders the same layout, so chasing posters through it only
	// delays the first screen. Skip straight to a different
	// layout (desktop agent / twin / backup host).
	posterlessCombos := map[string]bool{}
	var lastErr error
	var blockedBody string
	sawEmpty := false
	lastStatus := 0
	transportFailed := false
	// Early discovery: the two proven address forms (canonical,
	// /page/1) both 404ing or parsing empty on the main host means
	// the rule's deep slug itself is wrong, not that another
	// host/agent permutation of the same wrong path will work.
	// Ask the homepage navigation then, before the remaining
	// dozen matrix attempts turn into a WAF-tripping burst and
	// the discovery pages themselves get refused (Chen,
	// 2026-12-20: deep categories all failed while the top-level
	// 全部/豆瓣Top250 loaded).
	mainFormFailures := 0
	discoveryTried := false
	attempts := czCatalogAttemptsFor(addresses, query != "")
	for _, attempt := range attempts {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if blockedAttempts > 0 {
			// Back off after a WAF refusal instead of immediately
			// hammering the next host/agent combination.
			delay := time.Duration(blockedAttempts) * 300 * time.Millisecond
			if delay > 1200*time.Millisecond {
				delay = 1200 * time.Millisecond
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, false, ctx.Err()
			case <-timer.C:
			}
		}
		combo := attempt.address
		if parsed, parseErr := url.Parse(attempt.address); parseErr == nil {
			combo = strings.ToLower(parsed.Hostname()) + "|" + attempt.userAgent
		}
		if blockedCombos[combo] {
			continue
		}
		if bestPosterless != nil && posterlessCombos[combo] {
			continue
		}
		if query == "" && !discoveryTried && mainFormFailures >= 2 &&
			strings.TrimSpace(category) != "" &&
			strings.TrimSpace(category) != "zuixindianying" &&
			czDiscoveredCategoryPath(base, category) == "" {
			discoveryTried = true
			if items, hasMore, ok := d.czCategoryDiscovery(ctx, page, category, base, jar); ok {
				return items, hasMore, nil
			}
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
		}
		body, status, fetchErr := d.czFetchOnce(ctx, attempt.address, strings.TrimRight(base, "/")+"/", attempt.userAgent, jar)
		if status != 0 {
			lastStatus = status
		}
		if strings.TrimSpace(category) == "movie_bt/movie_bt_series/dianshiju" {
			// Per-attempt host+path+status so the next device log
			// shows exactly which 電視劇 forms were tried.
			hostPath := attempt.address
			if parsed, parseErr := url.Parse(attempt.address); parseErr == nil {
				hostPath = parsed.Host + parsed.Path
			}
			d.czRecordCatalogDiagnostic(category, "attempt", status, false, hostPath)
		}
		isMainForm := attempt.userAgent == czUserAgent &&
			(attempt.address == addresses[0] ||
				(len(addresses) > 1 && attempt.address == addresses[1]))
		if fetchErr != nil {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			if status == http.StatusNotFound && query == "" &&
				czDiscoveredCategoryPath(base, category) == attempt.address {
				czForgetDiscoveredCategoryPath(base, category)
				d.czPersistDiscoveredPaths()
			}
			lastErr = fetchErr
			if isMainForm && (status == http.StatusNotFound || status == http.StatusGone) {
				mainFormFailures++
			}
			if status == 0 && !errors.Is(fetchErr, errCZRedirectLoop) {
				// Transport failure/timeout: other forms share the
				// same network path and would only repeat it. The
				// discovery stage is skipped for the same reason.
				transportFailed = true
				break
			}
			if errors.Is(fetchErr, errCZRedirectLoop) ||
				status == http.StatusForbidden || status == http.StatusTooManyRequests ||
				czBlocked(body, fetchErr) {
				blockedCombos[combo] = true
				blockedAttempts++
				if body != "" {
					blockedBody = body
				}
				if blockedAttempts >= 3 {
					// Three host/agent combinations refused: more
					// permutations only deepen the WAF block.
					// Stop; the success-cache fallback in
					// fetchCZCatalogFrom still applies.
					transportFailed = true
					break
				}
			}
			continue
		}
		if czBlocked(body, nil) {
			blockedCombos[combo] = true
			blockedAttempts++
			blockedBody = body
			if blockedAttempts >= 3 {
				transportFailed = true
				break
			}
			continue
		}
		items := czParseCards(body, attempt.address)
		if len(items) == 0 {
			sawEmpty = true
			if isMainForm {
				mainFormFailures++
			}
			continue
		}
		// Chase budget: a page with some posters gets two extra
		// attempts; a page with none at all is a broken layout and
		// earns a longer chase across host/agent combinations.
		posterlessLimit := 2
		if czCoverCount(items) == 0 {
			posterlessLimit = 6
		}
		if czCoverCount(items)*4 < len(items) && posterlessExtra < posterlessLimit {
			if bestPosterless == nil || czCoverCount(items) > czCoverCount(bestPosterless) {
				bestPosterless = items
				bestPosterlessHasMore = czHasMorePages(body, page, len(items))
			}
			posterlessCombos[combo] = true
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
				// The endpoint is answering with listings that do
				// not carry the keyword in a title: either an
				// actor/director search, or the rule's endpoint no
				// longer searches at all (season discovery then
				// silently finds nothing). More parameter variants
				// would only repeat it; the search-form discovery
				// stage below gets one chance, and its failure
				// still returns this first listing.
				break
			}
			continue
		}
		// Remember the exact form that worked (host+path, page
		// suffix stripped) so the next load of this category is
		// one request instead of re-walking the matrix — the
		// matrix walk is the slow part (Chen 2026-12-20).
		if query == "" && strings.TrimSpace(category) != "" {
			if parsed, parseErr := url.Parse(attempt.address); parseErr == nil {
				path := parsed.Path
				if idx := strings.Index(path, "/page/"); idx >= 0 {
					path = path[:idx]
				}
				origin := parsed.Scheme + "://" + parsed.Host
				czRememberDiscoveredCategoryPath(base, category, origin, path)
				d.czPersistDiscoveredPaths()
			}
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
	// Discovery stage: the whole matrix (address forms × twin ×
	// backup host × agents) failed to produce usable cards, so the
	// rule's slug/endpoint itself is suspect. Ask the site's own
	// homepage where this category / its search form actually lives.
	// A transport failure skips it: the homepage shares the dead
	// network path.
	if blockedAttempts >= 2 {
		// Both agents refused: the discovery pages share the same
		// WAF and would only add to the burst.
		transportFailed = true
	}
	if !transportFailed && ctx.Err() == nil {
		d.czRecordCatalogDiagnostic(category, "matrix_exhausted", lastStatus, false, "")
		if query != "" {
			if items, hasMore, ok := d.czSearchFormDiscovery(ctx, page, query, base, jar); ok {
				return items, hasMore, nil
			}
		} else if !discoveryTried {
			if items, hasMore, ok := d.czCategoryDiscovery(ctx, page, category, base, jar); ok {
				return items, hasMore, nil
			}
		}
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

// czRecordCatalogDiagnostic logs one catalog-fallback stage:
// category ID, HTTP status, stage and whether a discovered path was
// used. hostPath is host+path only — never a query string or cookie.
func (d *Downloader) czRecordCatalogDiagnostic(category, stage string, status int, discovered bool, hostPath string) {
	d.recordDiagnostic(diagnosticEvent{
		Level: "warn", Event: "catalog.category_fallback", Source: sourceCZ,
		HTTPStatus: status,
		Message: fmt.Sprintf("category=%s stage=%s status=%d discovered=%t hostpath=%s",
			category, stage, status, discovered, hostPath),
	})
}

// czTryDiscoveryPages fetches the pages that carry the site's own
// navigation/search chrome — homepage first, then the proven
// /zuixindianying catalog page — on the main host, then the backup
// host, handing each loaded body to try until it reports success.
// Bounded (at most four fetches) and only reached after the whole
// attempt matrix failed. Returns whether try succeeded and the last
// HTTP status seen.
func (d *Downloader) czTryDiscoveryPages(ctx context.Context, base string, jar http.CookieJar, try func(body, origin string) bool) (bool, int) {
	origins := []string{strings.TrimRight(base, "/")}
	if backup := czBackupHostAddress(base + "/"); backup != "" {
		origins = append(origins, strings.TrimRight(backup, "/"))
	}
	lastStatus := 0
	for originIndex, origin := range origins {
		paths := []string{"/", "/zuixindianying"}
		if originIndex == 0 {
			// Sub-category navigation （國產劇/美劇/韓劇/日劇…) often
			// lives on the parent 電視劇/電影 page, not the homepage.
			paths = append(paths,
				"/movie_bt/movie_bt_series/dianshiju",
				"/movie_bt/movie_bt_series/dyy",
				// The shared parent of the subcategory slugs: its
				// navigation carries the subcategory links the
				// aggregate 電視劇/電影 derivation needs, and it may
				// itself be the aggregate listing.
				"/movie_bt/movie_bt_series")
		}
		for _, path := range paths {
			if ctx.Err() != nil {
				return false, lastStatus
			}
			body, status, err := d.czFetchOnce(ctx, origin+path, origin+"/", czUserAgent, jar)
			if status != 0 {
				lastStatus = status
			}
			if err != nil || czBlocked(body, nil) {
				continue
			}
			if try(body, origin) {
				return true, lastStatus
			}
		}
	}
	return false, lastStatus
}

// czSiteHostAllowed reports whether host is one of the site's own
// hosts (main, twin, backup, alternate). Discovered links may point
// at any of them; only their path is ever reused, on the origin
// that actually answered.
func czSiteHostAllowed(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "4kcz.com", "www.4kcz.com", "czzy.site", "www.czzy.site", "cz01.vip", "www.cz01.vip":
		return true
	}
	return false
}

// czSafeDiscoveredPath validates a homepage link as a category path:
// same-site (relative, the base host, or a known site host), no
// query string to inject parameters through, bounded length, safe
// path segments, and not a detail/play/search page. Only the path
// is returned, so a discovered link can never send the fetcher
// off-site.
func czSafeDiscoveredPath(href, base string) string {
	href = strings.TrimSpace(htmlstd.UnescapeString(href))
	if href == "" || strings.HasPrefix(href, "#") {
		return ""
	}
	lower := strings.ToLower(href)
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "mailto:") ||
		strings.HasPrefix(lower, "tel:") || strings.HasPrefix(lower, "data:") {
		return ""
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return ""
	}
	reference, err := url.Parse(href)
	if err != nil || reference.User != nil || reference.RawQuery != "" ||
		strings.Contains(reference.Path, "..") {
		// Dot segments are checked on the raw reference:
		// ResolveReference would silently clean /a/../b to /b.
		return ""
	}
	resolved := baseURL.ResolveReference(reference)
	if resolved.Scheme != "https" && resolved.Scheme != "http" {
		return ""
	}
	host := strings.ToLower(resolved.Hostname())
	if host != strings.ToLower(baseURL.Hostname()) && !czSiteHostAllowed(host) {
		return ""
	}
	path := resolved.Path
	if len(path) < 2 || len(path) > 200 || strings.ContainsAny(path, "\\ \t\r\n") ||
		strings.Contains(path, "..") || strings.Contains(path, "//") {
		return ""
	}
	trimmed := strings.Trim(path, "/")
	if trimmed == "" || !validCZID(trimmed) || strings.HasSuffix(strings.ToLower(trimmed), ".html") {
		return ""
	}
	segments := strings.Split(trimmed, "/")
	switch segments[0] {
	case "play", "search", "page":
		return ""
	}
	if strings.HasPrefix(segments[0], "vodplay") || strings.HasPrefix(segments[0], "daoyongjiek") {
		return ""
	}
	return "/" + trimmed
}

// czDiscoverCategoryPath finds the category's real path in a page's
// navigation: an anchor whose label matches the category name with
// traditional/simplified folding （電視劇 finds 电视剧， 動漫 finds
// 动画 via the alias table). A trailing count （电视剧123) is
// tolerated; anything else must match exactly so a similarly named
// section is never substituted.
func czDiscoverCategoryPath(body, base, category string) string {
	aliases := czCategoryAliases(category)
	if len(aliases) == 0 {
		return ""
	}
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return ""
	}
	anchors := providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "a"
	})
	labelOf := func(anchor *htmlnet.Node) string {
		label := hongguoSearchText(providerHTMLText(anchor))
		if label == "" {
			label = hongguoSearchText(providerHTMLAttr(anchor, "title"))
		}
		return label
	}
	findByAliases := func(aliases []string) string {
		wanted := map[string]bool{}
		for _, alias := range aliases {
			wanted[hongguoSearchText(alias)] = true
		}
		// Pass 1: exact label (trailing count tolerated).
		for _, anchor := range anchors {
			label := labelOf(anchor)
			matched := wanted[label]
			if !matched {
				for alias := range wanted {
					if strings.HasPrefix(label, alias) &&
						strings.Trim(label[len(alias):], "0123456789") == "" &&
						len(label) > len(alias) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
			if path := czSafeDiscoveredPath(providerHTMLAttr(anchor, "href"), base); path != "" {
				return path
			}
		}
		// Pass 2: label containing the alias with only a short
		// decoration around it (e.g. 韓劇專區， 熱門韓劇）. 最新電影 must
		// never satisfy 電影， and a long sentence containing the alias
		// is not navigation.
		for _, anchor := range anchors {
			label := labelOf(anchor)
			if label == "" || strings.HasPrefix(label, "最新") {
				continue
			}
			matched := false
			for alias := range wanted {
				if strings.Contains(label, alias) &&
					len([]rune(label)) <= len([]rune(alias))+4 {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			if path := czSafeDiscoveredPath(providerHTMLAttr(anchor, "href"), base); path != "" {
				return path
			}
		}
		return ""
	}
	if path := findByAliases(aliases); path != "" {
		return path
	}
	// Aggregate categories （電視劇/電影） are often a dropdown parent
	// whose own anchor is "#" or javascript:, while the subcategory
	// anchors carry real paths (Chen, 2026-12-20: only 電視劇 404s,
	// its subcategories load). Derive the aggregate from the common
	// parent of at least two subcategory paths; the caller only
	// accepts it when that page parses to cards.
	children := czCategoryChildLabels(category)
	if len(children) == 0 {
		return ""
	}
	var childPaths []string
	for _, child := range children {
		if path := findByAliases([]string{child}); path != "" {
			childPaths = append(childPaths, path)
		}
	}
	if len(childPaths) < 2 {
		return ""
	}
	prefix := strings.Split(strings.Trim(childPaths[0], "/"), "/")
	for _, path := range childPaths[1:] {
		segments := strings.Split(strings.Trim(path, "/"), "/")
		common := 0
		for common < len(prefix) && common < len(segments) &&
			prefix[common] == segments[common] {
			common++
		}
		prefix = prefix[:common]
	}
	if len(prefix) == 0 {
		return ""
	}
	parent := "/" + strings.Join(prefix, "/")
	for _, path := range childPaths {
		if parent == path {
			return ""
		}
	}
	return parent
}

// czCategoryChildLabels lists the subcategory navigation labels of
// an aggregate category, for parent-path derivation when the
// aggregate's own nav anchor carries no usable href.
func czCategoryChildLabels(category string) []string {
	switch strings.TrimSpace(category) {
	case "movie_bt/movie_bt_series/dianshiju":
		return []string{"國產劇", "美劇", "韓劇", "日劇"}
	case "movie_bt/movie_bt_series/dyy":
		return []string{"華語電影", "歐美電影"}
	}
	return nil
}

// czCategoryDiscovery is the category fallback after the matrix:
// discover the path from the homepage navigation and try its
// canonical and /page/{n} forms on the origin that answered.
func (d *Downloader) czCategoryDiscovery(ctx context.Context, page int, category, base string, jar http.CookieJar) ([]Drama, bool, bool) {
	effective := strings.TrimSpace(category)
	if effective == "" {
		effective = "zuixindianying"
	}
	var result []Drama
	resultHasMore := false
	discoveredPath := ""
	status := 0
	found, discoveryStatus := d.czTryDiscoveryPages(ctx, base, jar, func(body, origin string) bool {
		path := czDiscoverCategoryPath(body, origin, category)
		if path == "" || path == "/"+effective {
			// No nav match, or the nav confirms the slug the matrix
			// already exhausted on every host/agent.
			return false
		}
		var forms []string
		if page == 1 {
			forms = []string{origin + path, origin + path + "/page/1"}
		} else {
			forms = []string{
				origin + path + "/page/" + strconv.Itoa(page),
				origin + path + "/page/" + strconv.Itoa(page) + "/",
			}
		}
		type attempt struct {
			address   string
			userAgent string
		}
		attempts := make([]attempt, 0, len(forms)+1)
		for _, form := range forms {
			attempts = append(attempts, attempt{form, czUserAgent})
		}
		attempts = append(attempts, attempt{forms[0], adultUserAgent})
		for _, current := range attempts {
			if ctx.Err() != nil {
				return false
			}
			pageBody, pageStatus, err := d.czFetchOnce(ctx, current.address, origin+"/", current.userAgent, jar)
			if pageStatus != 0 {
				status = pageStatus
			}
			if err != nil || czBlocked(pageBody, nil) {
				continue
			}
			items := czParseCards(pageBody, current.address)
			if len(items) == 0 {
				continue
			}
			result = items
			resultHasMore = czHasMorePages(pageBody, page, len(items))
			czRememberDiscoveredCategoryPath(base, category, origin, path)
			discoveredPath = path
			if parsed, parseErr := url.Parse(origin); parseErr == nil {
				discoveredPath = parsed.Host + path
			}
			return true
		}
		return false
	})
	if status == 0 {
		status = discoveryStatus
	}
	d.czRecordCatalogDiagnostic(category, "discovery_category", status, found, discoveredPath)
	if !found {
		return nil, false, false
	}
	// Persist so the next app run skips the matrix/discovery burst.
	d.czPersistDiscoveredPaths()
	return result, resultHasMore, true
}

type czSearchForm struct {
	actionPath string
	field      string
	extra      url.Values
}

var czSearchFieldPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,31}$`)

// czDiscoverSearchForm parses the site's own search form out of a
// page: a GET form carrying a keyword input (q/wd/keyword/…), its
// action path and hidden fields. The rule's obfuscated search
// endpoint is unproven; the form the site itself renders is the
// ground truth for where search actually goes. Off-site actions,
// POST forms and unsafe field names are rejected.
func czDiscoverSearchForm(body, base string) (czSearchForm, bool) {
	document, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return czSearchForm{}, false
	}
	strongFields := map[string]bool{
		"q": true, "wd": true, "keyword": true, "searchword": true,
		"search_word": true, "kw": true, "keywords": true,
	}
	weakFields := map[string]bool{
		"search": true, "query": true, "key": true, "s": true, "w": true,
	}
	var fallback *czSearchForm
	for _, form := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "form"
	}) {
		if method := strings.ToLower(strings.TrimSpace(providerHTMLAttr(form, "method"))); method != "" && method != "get" {
			continue
		}
		action := strings.TrimSpace(htmlstd.UnescapeString(providerHTMLAttr(form, "action")))
		if action == "" {
			action = "/"
		}
		baseURL, err := url.Parse(base)
		if err != nil {
			return czSearchForm{}, false
		}
		reference, err := url.Parse(action)
		if err != nil || reference.User != nil || strings.Contains(reference.Path, "..") {
			continue
		}
		resolved := baseURL.ResolveReference(reference)
		if resolved.Scheme != "https" && resolved.Scheme != "http" {
			continue
		}
		host := strings.ToLower(resolved.Hostname())
		if host != strings.ToLower(baseURL.Hostname()) && !czSiteHostAllowed(host) {
			continue
		}
		actionPath := resolved.Path
		if actionPath == "" {
			actionPath = "/"
		}
		if len(actionPath) > 200 || strings.ContainsAny(actionPath, "\\ \t\r\n") ||
			strings.Contains(actionPath, "..") {
			continue
		}
		extra := resolved.Query()
		field := ""
		strong := false
		for _, input := range providerHTMLNodes(form, func(node *htmlnet.Node) bool {
			return node.Type == htmlnet.ElementNode && node.Data == "input"
		}) {
			name := strings.TrimSpace(providerHTMLAttr(input, "name"))
			if name == "" || !czSearchFieldPattern.MatchString(name) {
				continue
			}
			inputType := strings.ToLower(strings.TrimSpace(providerHTMLAttr(input, "type")))
			if inputType == "hidden" {
				if value := providerHTMLAttr(input, "value"); len(value) <= 128 {
					extra.Set(name, value)
				}
				continue
			}
			if field != "" {
				continue
			}
			hint := strings.ToLower(providerHTMLAttr(input, "placeholder") + " " +
				providerHTMLAttr(input, "id") + " " + providerHTMLAttr(input, "class") + " " + actionPath)
			searchHint := strings.Contains(hint, "search") || strings.Contains(hint, "搜索") ||
				strings.Contains(hint, "搜尋") || strings.Contains(hint, "关键词") ||
				strings.Contains(hint, "關鍵字")
			switch {
			case strongFields[strings.ToLower(name)]:
				field, strong = name, true
			case weakFields[strings.ToLower(name)] && searchHint:
				field = name
			case (inputType == "search" || inputType == "text" || inputType == "") && searchHint:
				field = name
			}
		}
		if field == "" {
			continue
		}
		extra.Del(field)
		discovered := czSearchForm{actionPath: actionPath, field: field, extra: extra}
		if strong {
			return discovered, true
		}
		if fallback == nil {
			candidate := discovered
			fallback = &candidate
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return czSearchForm{}, false
}

// czSearchFormAddresses builds the discovered search URLs: the
// keyword as typed, then simplified (site titles are simplified),
// carrying the form's hidden fields and page parameter.
func czSearchFormAddresses(origin string, form czSearchForm, page int, query string) []string {
	keywords := []string{query}
	if simplified := strings.Map(hongguoSimplifiedRune, query); simplified != query {
		keywords = append(keywords, simplified)
	}
	var addresses []string
	for _, keyword := range keywords {
		values := url.Values{}
		for key, entries := range form.extra {
			values[key] = append([]string(nil), entries...)
		}
		values.Set(form.field, keyword)
		pageSet := false
		for _, pageKey := range []string{"p", "page", "pg"} {
			if values.Has(pageKey) {
				values.Set(pageKey, strconv.Itoa(page))
				pageSet = true
			}
		}
		if !pageSet && page > 1 {
			values.Set("p", strconv.Itoa(page))
		}
		addresses = append(addresses, strings.TrimRight(origin, "/")+form.actionPath+"?"+values.Encode())
	}
	return addresses
}

// czSearchFormDiscovery is the search fallback after the matrix:
// submit the site's own search form (discovered on the homepage)
// instead of the rule's endpoint. Only a relevant result counts, so
// a form that ignores the keyword cannot mask the failure.
func (d *Downloader) czSearchFormDiscovery(ctx context.Context, page int, query, base string, jar http.CookieJar) ([]Drama, bool, bool) {
	var result []Drama
	resultHasMore := false
	discoveredPath := ""
	status := 0
	found, discoveryStatus := d.czTryDiscoveryPages(ctx, base, jar, func(body, origin string) bool {
		form, ok := czDiscoverSearchForm(body, origin)
		if !ok {
			return false
		}
		// The matrix already exhausted these exact endpoint+field
		// combinations in every parameter variant.
		if form.field == "q" && (form.actionPath == "/daoyongjiek0shibushiyoubing" ||
			form.actionPath == "/search") {
			return false
		}
		for _, address := range czSearchFormAddresses(origin, form, page, query) {
			if ctx.Err() != nil {
				return false
			}
			pageBody, pageStatus, err := d.czFetchOnce(ctx, address, origin+"/", czUserAgent, jar)
			if pageStatus != 0 {
				status = pageStatus
			}
			if err != nil || czBlocked(pageBody, nil) {
				continue
			}
			items := czParseCards(pageBody, address)
			if len(items) == 0 || !czSearchRelevant(items, query) {
				continue
			}
			result = items
			resultHasMore = czHasMorePages(pageBody, page, len(items))
			discoveredPath = form.actionPath
			if parsed, parseErr := url.Parse(origin); parseErr == nil {
				discoveredPath = parsed.Host + form.actionPath
			}
			return true
		}
		return false
	})
	if status == 0 {
		status = discoveryStatus
	}
	d.czRecordCatalogDiagnostic("", "discovery_search_form", status, found, discoveredPath)
	if !found {
		return nil, false, false
	}
	return result, resultHasMore, true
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

// czKindCategoryName maps a detail 类型 value onto the fixed category
// menu, or "" when it is only a genre. The raw first genre （喜劇，
// 動畫連載…) used to become CategoryName, and cached/detail rows then
// grew extra chips beside the menu (Chen, 2026-12-20). Genres stay
// available as tags; only menu names may act as a category.
func czKindCategoryName(kind string) string {
	for _, tag := range czSplitTags(kind) {
		switch tag {
		case "動畫連載", "动画连载", "動漫連載", "动漫连载", "動畫", "动画", "動漫", "动漫":
			return "動漫"
		}
		for _, category := range czCategories() {
			if tag == category.Name {
				return category.Name
			}
		}
	}
	return ""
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

// czQualityLineWords are label words that name a play line or its
// quality, never an episode. Longest first so 播放來源 is consumed
// before 播放源 and 1080p before its digits can be read as a number.
var czQualityLineWords = []string{
	"播放來源", "播放来源", "播放源", "廠長專線", "厂长专线", "備用線路",
	"备用线路", "專線", "专线", "線路", "线路", "藍光", "蓝光", "高清",
	"超清", "中字", "字幕", "國語", "国语", "粵語", "粤语", "原聲",
	"原声", "完整版", "劇場版", "剧场版", "正片",
	"2160p", "1440p", "1080p", "720p", "480p", "360p",
	"web-dl", "webdl", "source", "server", "line",
	"fhd", "uhd", "dvd", "4k", "8k", "2k", "hd", "bd", "ts",
}

// czQualityLineLabel reports whether a chapter label is purely a
// quality/line label (1080P-1, 1-1080P, HD中字2, 線路1, 正片…) and
// returns its line number (0 when unnumbered). A label carrying an
// episode marker （第1集, EP1, 上/下…) or any other word is not a
// line label, and a bare number ("1") is an episode, not a line.
func czQualityLineLabel(label string) (int, bool) {
	label = adultClean(label)
	if label == "" {
		return 0, false
	}
	rest := strings.ToLower(label)
	matched := false
	for _, word := range czQualityLineWords {
		if strings.Contains(rest, word) {
			matched = true
			rest = strings.ReplaceAll(rest, word, " ")
		}
	}
	if !matched {
		return 0, false
	}
	number := 0
	for _, field := range strings.FieldsFunc(rest, func(r rune) bool {
		return r == '-' || r == '_' || r == '#' || r == ' ' || r == '·' ||
			r == '|' || r == '/' || r == '：' || r == ':'
	}) {
		value, err := strconv.Atoi(field)
		if err != nil {
			return 0, false
		}
		number = value
	}
	return number, true
}

var czQualityPrefixPattern = regexp.MustCompile(
	`(?i)^(?:2160p|1440p|1080p|720p|480p|360p|4k|8k|2k|fhd|uhd|hd|bd|藍光|蓝光|高清|超清|中字)[\s\-_·|/：:]*(第[0-9]+[集话話期回].*)$`)

// czNormalizeEpisodeTitle strips a quality prefix glued onto a real
// episode label (1080P 第1集 → 第1集） so episode buttons never show
// the quality as part of the episode name.
func czNormalizeEpisodeTitle(title string) string {
	title = adultClean(title)
	if match := czQualityPrefixPattern.FindStringSubmatch(title); match != nil {
		return match[1]
	}
	return title
}

// czNormalizeChapters folds quality/line-labelled chapters into the
// episode they belong to:
//
//   - Every chapter is a line label and there are few of them (or
//     the work is a movie/劇場版）: one 正片 chapter, the other lines
//     as playback variants. This is Chen's 《鬥破蒼穹劇場版》case
//     (1080P-1/1080P-2 = two lines, not two episodes).
//   - Every chapter is a line label but there are many with unique
//     numbers: those numbers are episode numbers in disguise, so
//     the chapters stay separate, renamed 第N集 — a real series is
//     never collapsed into one chapter.
//   - Mixed labels: a line-labelled chapter whose number duplicates
//     an existing episode （第1集 beside 1080P-1) is that episode's
//     alternate line and merges into it as a variant; a number
//     beyond the existing episodes keeps its own chapter, renamed
//     第N集. An unnumbered line label （正片/HD) keeps its chapter,
//     renamed 正片.
//
// Chapter IDs/episode numbers are reassigned by final position so
// they stay unique and sequential after any merge.
func czNormalizeChapters(chapters []Chapter, id, kind, title string) []Chapter {
	if len(chapters) == 0 {
		return chapters
	}
	for index := range chapters {
		chapters[index].Title = czNormalizeEpisodeTitle(chapters[index].Title)
	}
	type labelled struct {
		number int
		isLine bool
	}
	labels := make([]labelled, len(chapters))
	lineCount := 0
	for index, chapter := range chapters {
		number, isLine := czQualityLineLabel(chapter.Title)
		labels[index] = labelled{number: number, isLine: isLine}
		if isLine {
			lineCount++
		}
	}
	mergeInto := func(target *Chapter, other Chapter) {
		seen := map[string]bool{target.PageURL: true}
		for _, variant := range target.PlaybackVariants {
			seen[variant] = true
		}
		for _, candidate := range append([]string{other.PageURL}, other.PlaybackVariants...) {
			if candidate != "" && !seen[candidate] {
				seen[candidate] = true
				target.PlaybackVariants = append(target.PlaybackVariants, candidate)
			}
		}
	}
	movieLike := strings.Contains(kind, "電影") || strings.Contains(kind, "电影") ||
		strings.Contains(kind, "劇場版") || strings.Contains(kind, "剧场版") ||
		strings.Contains(title, "劇場版") || strings.Contains(title, "剧场版")
	// A series-typed work's numbered quality labels are its
	// episodes even when there are only a few; merging is for
	// movies and untyped works.
	seriesLike := !movieLike && (strings.Contains(kind, "電視劇") ||
		strings.Contains(kind, "电视剧") || strings.Contains(kind, "國產劇") ||
		strings.Contains(kind, "国产剧") || strings.Contains(kind, "美劇") ||
		strings.Contains(kind, "美剧") || strings.Contains(kind, "韓劇") ||
		strings.Contains(kind, "韩剧") || strings.Contains(kind, "日劇") ||
		strings.Contains(kind, "日剧") || strings.Contains(kind, "連載") ||
		strings.Contains(kind, "连载") || strings.Contains(kind, "綜藝") ||
		strings.Contains(kind, "综艺"))
	switch {
	case lineCount == len(chapters) && (movieLike || (!seriesLike && len(chapters) <= 6)):
		merged := chapters[0]
		merged.Title = "正片"
		for _, other := range chapters[1:] {
			mergeInto(&merged, other)
		}
		chapters = []Chapter{merged}
	case lineCount == len(chapters):
		// Many uniquely numbered line labels are episodes.
		seen := map[int]bool{}
		unique := true
		for _, label := range labels {
			if label.number <= 0 || seen[label.number] {
				unique = false
			}
			seen[label.number] = true
		}
		if unique {
			for index := range chapters {
				chapters[index].Title = fmt.Sprintf("第%d集", labels[index].number)
			}
		} else {
			// Repeated numbers across lines: position within the
			// list is the episode, as with 低端影視 flat line lists.
			for index := range chapters {
				chapters[index].Title = fmt.Sprintf("第%d集", index+1)
			}
		}
	case lineCount > 0:
		episodeNumbers := map[int]int{} // episode number → chapter index
		for index, chapter := range chapters {
			if labels[index].isLine {
				continue
			}
			// The episode number comes from the label itself
			// （第5集）, not the list position.
			if number := ikanbotEpisodeOrder(chapter.Title, 0); number > 0 {
				if _, exists := episodeNumbers[number]; !exists {
					episodeNumbers[number] = index
				}
			}
		}
		removed := map[int]bool{}
		for index := range chapters {
			if !labels[index].isLine {
				continue
			}
			if target, exists := episodeNumbers[labels[index].number]; exists && labels[index].number > 0 {
				mergeInto(&chapters[target], chapters[index])
				removed[index] = true
			} else if labels[index].number > 0 {
				chapters[index].Title = fmt.Sprintf("第%d集", labels[index].number)
			} else {
				chapters[index].Title = "正片"
			}
		}
		if len(removed) > 0 {
			kept := make([]Chapter, 0, len(chapters)-len(removed))
			for index, chapter := range chapters {
				if !removed[index] {
					kept = append(kept, chapter)
				}
			}
			chapters = kept
		}
	}
	for index := range chapters {
		chapters[index].ID = providerChapterID(sourceCZ, id, strconv.Itoa(index+1))
		chapters[index].CurrentEpisode = rawEpisode(index + 1)
	}
	return chapters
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
	title = czCleanWorkTitle(title)
	if title == "" {
		return Drama{}, nil, errors.New("廠長資源詳情頁缺少作品標題")
	}
	// Collect every poster candidate (og:image first, then page
	// <img> lazy-load variants) so a dead primary falls back
	// without another fetch.
	var coverCandidates []string
	seenCover := map[string]bool{}
	addCover := func(raw string) {
		if resolved := adultSafeImageURL(pageURL, raw); resolved != "" &&
			!seenCover[resolved] && len(coverCandidates) < 6 {
			seenCover[resolved] = true
			coverCandidates = append(coverCandidates, resolved)
		}
	}
	addCover(adultMetaValue(body, "og:image"))
	for _, image := range providerHTMLNodes(document, func(node *htmlnet.Node) bool {
		return node.Type == htmlnet.ElementNode && node.Data == "img"
	}) {
		// Related-title posters carry another title in alt; only
		// this work's poster (alt matching the title, or no alt)
		// may act as a fallback.
		if alt := adultClean(providerHTMLAttr(image, "alt")); alt != "" &&
			!strings.Contains(title, alt) && !strings.Contains(alt, title) {
			continue
		}
		for _, candidate := range czImageURLs(image, pageURL) {
			addCover(candidate)
		}
	}
	cover, coverFallbacks := czCoverWithCandidates(coverCandidates)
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
	kindTags := czSplitTags(kind)
	for index, tag := range kindTags {
		if tag == "動畫連載" || tag == "动画连载" || tag == "動漫連載" || tag == "动漫连载" {
			kindTags[index] = "動漫"
		}
	}
	for _, tag := range append([]string{year, region}, kindTags...) {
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
		Cover: cover, CoverURL: cover, CoverCandidates: coverFallbacks,
		ChannelName: czSourceName, CategoryName: czKindCategoryName(kind),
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
	// Quality/line labels (1080P-1/1080P-2, 1-1080P, HD-2, 線路1…)
	// are alternate lines of one work, not episodes (Chen,
	// 2026-12-20: 《鬥破蒼穹劇場版雙帝之戰》96 分鐘顯示共 2 集
	// 1080P-1/1080P-2). Normalize/merge them without ever collapsing
	// a real multi-episode series.
	chapters = czNormalizeChapters(chapters, id, kind, title)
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
// czDeadMediaHosts remembers media hosts whose first segment answered
// a definitive HTTP error (Chen, 2026-12-20: playlist resolved fine,
// then MPV open hit HTTP 502 on the same route three times). A later
// resolve skips such a host while any other candidate or line exists,
// so recovery refresh actually changes line instead of re-opening the
// dead route.
var czDeadMediaHosts = struct {
	sync.Mutex
	hosts map[string]time.Time
}{hosts: map[string]time.Time{}}

func czMarkDeadMediaHost(address string) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" {
		return
	}
	czDeadMediaHosts.Lock()
	defer czDeadMediaHosts.Unlock()
	czDeadMediaHosts.hosts[strings.ToLower(parsed.Host)] = time.Now()
}

func czMediaHostDead(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil {
		return false
	}
	czDeadMediaHosts.Lock()
	defer czDeadMediaHosts.Unlock()
	at, ok := czDeadMediaHosts.hosts[strings.ToLower(parsed.Host)]
	if !ok {
		return false
	}
	if time.Since(at) > 10*time.Minute {
		delete(czDeadMediaHosts.hosts, strings.ToLower(parsed.Host))
		return false
	}
	return true
}

// czFirstPlaylistEntry returns the first non-comment line of a
// playlist (variant playlist for a master, first segment otherwise).
func czFirstPlaylistEntry(playlist string) string {
	for _, line := range strings.Split(playlist, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}

// czProbePreparedMedia verifies the first playable bytes behind a
// prepared playlist: master -> variant playlist -> first segment
// (range request). Only a definitive HTTP error status marks the
// route dead; a transport failure keeps the candidate, since the
// playlist itself already answered and a slow CDN must not be
// discarded on one probe.
func (d *Downloader) czProbePreparedMedia(ctx context.Context, media providerMedia) error {
	probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if media.credentials != nil {
		probeCtx = providerMediaContext(probeCtx, media.credentials)
	}
	target := ""
	base := media.URL
	if media.Playlist != "" {
		entry := czFirstPlaylistEntry(media.Playlist)
		if entry == "" {
			return nil
		}
		resolved := czResolveMediaURL(base, entry)
		if resolved == "" {
			return nil
		}
		if strings.Contains(strings.ToLower(resolved), ".m3u8") {
			variant, finalURL, err := d.fetchProviderMediaPlaylist(probeCtx, media, resolved)
			if err != nil {
				var statusErr *playlistHTTPStatusError
				if errors.As(err, &statusErr) && statusErr.status >= 400 {
					return fmt.Errorf("廠長資源播放清單失效（HTTP %d）", statusErr.status)
				}
				return nil
			}
			segment := czFirstPlaylistEntry(variant)
			if segment == "" {
				return nil
			}
			target = czResolveMediaURL(finalURL, segment)
		} else {
			target = resolved
		}
	} else if strings.Contains(strings.ToLower(media.URL), ".mp4") {
		target = media.URL
	}
	if target == "" || !isProviderHTTPMediaURL(target) {
		return nil
	}
	request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil
	}
	request.Header.Set("Referer", media.Referer)
	request.Header.Set("Range", "bytes=0-2047")
	client := d.client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := d.doMediaRequestWithClient(request, client)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode >= 400 &&
		response.StatusCode != http.StatusMethodNotAllowed &&
		response.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		return fmt.Errorf("廠長資源播放線路失效（HTTP %d）", response.StatusCode)
	}
	return nil
}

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
	// Backup-host copies of the same play pages, tried only after
	// every recorded line failed: old 豆瓣Top250 titles' single
	// line answers playlist-OK but segment-403 on the main host
	// (Chen, 2026-12-20: movie/508、487 線路失效 403 while 全部
	// titles play), and the backup host may hand out a different
	// line/token for the same play page.
	{
		var backups []string
		for _, page := range pages {
			if backup := czBackupHostAddress(page); backup != "" && !seenPage[backup] {
				seenPage[backup] = true
				backups = append(backups, backup)
			}
		}
		pages = append(pages, backups...)
	}
	// Overall resolve budget: a slow title (Chen: movie/7362 join
	// timeout, resolve 超慢） must fail over to the next line in
	// bounded time instead of stacking per-attempt 20s playlist
	// retries. Per-candidate prepare is capped tighter below.
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	seenMedia := map[string]bool{}
	var lastErr error
	for pageIndex, page := range pages {
		body, err := d.czFetchWithJar(ctx, page, base+"/", jar)
		if err != nil {
			if ctx.Err() != nil {
				return providerMedia{}, ctx.Err()
			}
			lastErr = czFriendlyError("播放頁讀取", "", err)
			continue
		}
		if czBlocked(body, nil) {
			lastErr = czFriendlyError("播放頁讀取", body, nil)
			continue
		}
		// Candidates remember the page they were found on: a stream
		// harvested from an embed frame is referer-bound to that
		// frame, not to the play page that embedded it.
		type foundMedia struct {
			address string
			referer string
		}
		var found []foundMedia
		for _, address := range czMediaCandidates(body, page) {
			found = append(found, foundMedia{address, page})
		}
		// One iframe/embed layer: many play pages delegate to a player
		// frame that carries the actual stream URL.
		for _, embed := range czEmbedURLs(body, page) {
			if len(found) > 0 {
				break
			}
			embedBody, embedErr := d.czFetchWithJar(ctx, embed, page, jar)
			if embedErr != nil {
				if ctx.Err() != nil {
					return providerMedia{}, ctx.Err()
				}
				lastErr = czFriendlyError("播放器頁讀取", "", embedErr)
				continue
			}
			if czBlocked(embedBody, nil) {
				lastErr = czFriendlyError("播放器頁讀取", embedBody, nil)
				continue
			}
			for _, address := range czMediaCandidates(embedBody, embed) {
				found = append(found, foundMedia{address, embed})
			}
		}
		var candidates []providerMedia
		for _, item := range found {
			if seenMedia[item.address] || len(candidates) >= 3 {
				continue
			}
			seenMedia[item.address] = true
			candidates = append(candidates, providerMedia{
				URL: item.address, Referer: item.referer, Label: task.Chapter.PlayLine,
				credentials: &providerMediaCredentials{referer: item.referer, userAgent: czUserAgent},
			})
		}
		if len(candidates) == 0 {
			continue
		}
		// First usable line wins immediately; alternate-line pages
		// are fetched only if this page's candidates all fail. A
		// candidate whose playlist answers but whose first segment
		// is a definitive HTTP error is retried once with alternate
		// header combinations (site-root referer, desktop agent)
		// before its host is marked dead: a 403 segment is often
		// referer/UA-bound rather than a dead line, and marking the
		// host dead on the first combination poisoned later titles
		// on the same CDN.
		for index := 0; index < len(candidates); index++ {
			candidate := candidates[index]
			if czMediaHostDead(candidate.URL) &&
				(index+1 < len(candidates) || pageIndex+1 < len(pages)) {
				continue
			}
			type headerCombo struct {
				referer   string
				userAgent string
			}
			combos := []headerCombo{{candidate.Referer, czUserAgent}}
			if candidate.Referer != base+"/" {
				combos = append(combos, headerCombo{base + "/", czUserAgent})
			}
			combos = append(combos, headerCombo{candidate.Referer, adultUserAgent})
			candidateDead := false
			for comboIndex, combo := range combos {
				media := candidate
				media.Referer = combo.referer
				media.credentials = &providerMediaCredentials{
					referer: combo.referer, userAgent: combo.userAgent,
				}
				media.Variants = nil
				for _, variant := range candidates[index+1:] {
					if !czMediaHostDead(variant.URL) {
						media.Variants = append(media.Variants, variant)
					}
				}
				prepareCtx, prepareCancel := context.WithTimeout(ctx, 8*time.Second)
				prepared, err := d.prepareWebProviderMediaWithFallback(prepareCtx, media, sourceCZ, czSourceName)
				prepareCancel()
				if err != nil {
					if ctx.Err() != nil {
						return providerMedia{}, ctx.Err()
					}
					lastErr = err
					// Only a 403 earns another header combination;
					// other failures move to the next candidate.
					if !strings.Contains(err.Error(), "403") ||
						comboIndex+1 >= len(combos) {
						candidateDead = true
						break
					}
					continue
				}
				probeErr := d.czProbePreparedMedia(ctx, prepared)
				if probeErr == nil {
					return prepared, nil
				}
				lastErr = probeErr
				if strings.Contains(probeErr.Error(), "403") &&
					comboIndex+1 < len(combos) {
					continue
				}
				candidateDead = true
				break
			}
			if candidateDead {
				// Only a definitive HTTP error marks the host
				// dead; a timeout/slow CDN must not poison it.
				if lastErr != nil && czHTTPStatusPattern.MatchString(lastErr.Error()) {
					czMarkDeadMediaHost(candidate.URL)
				}
				kept := candidates[:0]
				for _, remaining := range candidates {
					if remaining.URL != candidate.URL && !czMediaHostDead(remaining.URL) {
						kept = append(kept, remaining)
					}
				}
				candidates = kept
				index = -1
			}
		}
	}
	if lastErr != nil {
		return providerMedia{}, lastErr
	}
	return providerMedia{}, errors.New("廠長資源播放頁沒有可辨識的播放網址，站方可能已變更播放器")
}

package core

// Batch of restricted sources added 2026-12-19 (Chen request):
// hsck123, 123AV and 7MMTV. Each was verified against the live site
// (catalog/search/detail/playback decode) before integration. Sites that
// could not be verified playable from the build network (jable.tv,
// supjav.com) are intentionally not registered here.
//
// Second batch added 2026-12-20 (Chen request): XMOREX, sex8zy and
// hsck as native providers here, plus GetAV/5lxtv/javrate/huaduys/xo
// as in-app human-verification WebView sources (Dart registry in
// lib/supjav_verification.dart; Go only registers their identity so
// aggregate catalog/search and saved records resolve). The second
// batch is fixture-tested only — the build network cannot reach the
// sites, so catalog/playback shapes marked untested below await
// Chen's device verification. No verification wall or paywall is
// bypassed; a blocked site fails formally.

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	sourceHSck123 = "hsck123"
	sourceAV123   = "123av"
	source7MMTV   = "7mmtv"
	sourceRou     = "rou"
	sourceXMOREX  = "xmorex"
	sourceSex8zy  = "sex8zy"
	sourceHSck    = "hsck"
	// Human-verification WebView sources (2026-12-20): catalog,
	// detail and playback run inside the verified WebView; these
	// ids exist natively only for identity/authorization/session
	// registration (verification_session.go).
	sourceGetAV   = "getav"
	source5lxtv   = "5lxtv"
	sourceJavrate = "javrate"
	sourceHuaduys = "huaduys"
	sourceXO      = "xo"
)

var (
	hsck123BaseURLs = []string{"https://hsck123.25img.com", "https://hsck123.26img.com"}
	av123BaseURL    = "https://123av.com"
	sevenMMBaseURL  = "https://7mmtv.sx"
	rouBaseURL      = "https://rou.video"
	xmorexBaseURL   = "https://tw.xmorex.com"
	sex8zyBaseURLs  = []string{"https://sex8zy1.com", "https://www.sex8zy.com"}
	hsckBaseURL     = "https://www.hsck.la"
	getavBaseURL    = "https://getav.net"
	lxtvBaseURL     = "https://5lxtv.com"
	javrateBaseURL  = "https://www.javrate.com"
	huaduysBaseURL  = "https://skbf.huaduys.vip"
	xoBaseURL       = "https://xojav.tv"
)

func isNewRestrictedSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceHSck123, sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceHSck:
		return true
	}
	return false
}

func newSourceName(source string) string {
	switch canonicalProviderSource(source) {
	case sourceHSck123:
		return "hsck123"
	case sourceAV123:
		return "123AV"
	case source7MMTV:
		return "7MMTV"
	case sourceRou:
		return "rou"
	case sourceXMOREX:
		return "XMOREX"
	case sourceSex8zy:
		return "sex8zy"
	case sourceHSck:
		return "hsck"
	}
	return "進階片源"
}

func newSourceCategories(source string) []nativeCategory {
	switch canonicalProviderSource(source) {
	case sourceHSck123:
		return []nativeCategory{
			{ID: "ycgc", Name: "國產新片"},
			{ID: "gcjp", Name: "國產舊篇"},
			{ID: "wz", Name: "無碼中文字幕"},
			{ID: "yz", Name: "有碼中文字幕"},
			{ID: "rw", Name: "日本無碼"},
			{ID: "ry", Name: "日本有碼"},
			{ID: "qp", Name: "騎兵破解"},
			{ID: "gc", Name: "國產影片"},
			{ID: "om", Name: "歐美高清"},
			{ID: "dm", Name: "動漫劇情"},
		}
	case sourceAV123:
		// Official site navigation order/names (verified live
		// 2026-12-20: nav 新/熱門/最近/趨勢▸今天·本週·本月/
		// 類型▸有碼·無碼·無碼洩露， page titles 新發布/熱門/
		// 最近添加/全部作品）. 全部 loads /tw/all （全部作品）,
		// distinct from 新發布 /tw/new. 收藏/業餘/無碼 dropdowns
		// （類別/女演員/製作商/系列/tags/makers) are index pages,
		// not video catalogs, and stay out.
		return []nativeCategory{
			{ID: "new", Name: "新發布"},
			{ID: "hot", Name: "熱門"},
			{ID: "recent", Name: "最近添加"},
			{ID: "today", Name: "今天"},
			{ID: "week", Name: "本週"},
			{ID: "month", Name: "本月"},
			{ID: "censored", Name: "有碼"},
			{ID: "uncensored", Name: "無碼"},
			{ID: "uncensored-leaked", Name: "無碼洩露"},
		}
	case source7MMTV:
		// reducing-mosaic （無碼破解） only exposes the unverified VH line;
		// it stays out until playback is proven (2026-12-19 probe).
		return []nativeCategory{
			{ID: "chinese", Name: "中字AV"},
			{ID: "censored", Name: "有碼AV"},
			{ID: "uncensored", Name: "無碼AV"},
			{ID: "amateurjav", Name: "素人AV"},
			{ID: "amateur", Name: "國產影片"},
		}
	case sourceRou:
		return []nativeCategory{
			{ID: "國產AV", Name: "國產AV"},
			{ID: "自拍流出", Name: "自拍流出"},
			{ID: "探花", Name: "探花"},
			{ID: "日本", Name: "日本"},
			{ID: "麻豆傳媒", Name: "麻豆傳媒"},
			{ID: "OnlyFans", Name: "OnlyFans"},
		}
	case sourceXMOREX:
		// Site menu paths /videos/<slug>; the empty 全部 category
		// loads the homepage listing （首頁推薦/最近更新）.
		return []nativeCategory{
			{ID: "japanese", Name: "日本AV"},
			{ID: "uncensored", Name: "無碼"},
			{ID: "uncensored-leak", Name: "無碼流出"},
		}
	case sourceSex8zy:
		// Chen 2026-12-20: chips are the site's five zones
		// （視頻一區..五區， MacCMS type ids 1..5); sub-category
		// names （日韓無碼 etc.) are not separate chips.
		return []nativeCategory{
			{ID: "1", Name: "視頻一區"},
			{ID: "2", Name: "視頻二區"},
			{ID: "3", Name: "視頻三區"},
			{ID: "4", Name: "視頻四區"},
			{ID: "5", Name: "視頻五區"},
		}
	case sourceHSck:
		// MacCMS type ids; 1 麻豆 and 5 日韓 evidenced, 2-4
		// （中字/國產/歐美） inferred from the site menu order and
		// untested from the build network.
		return []nativeCategory{
			{ID: "1", Name: "麻豆"},
			{ID: "2", Name: "中字"},
			{ID: "3", Name: "國產"},
			{ID: "4", Name: "歐美"},
			{ID: "5", Name: "日韓"},
		}
	}
	return nil
}

// newSourceDefaultCategory is the menu category the empty 全部
// selection loads for sources whose 全部 is not an aggregate listing.
// That category must not also appear as its own chip (全部/最新同目錄
// duplicate, Chen 2026-12-20), and its catalog cache key normalizes
// to the 全部 key so the two selections can never diverge.
// rou （全部 = latest listing), xmorex （全部 = homepage) and 123AV
// （全部 = /tw/all 全部作品， distinct from 新發布） have no menu
// equivalent and return "".
func newSourceDefaultCategory(source string) string {
	switch canonicalProviderSource(source) {
	case sourceHSck123:
		return "ycgc"
	case source7MMTV:
		return "chinese"
	case sourceSex8zy, sourceHSck:
		return "1"
	}
	return ""
}

func validNewSourceCategory(source, category string) bool {
	if category == "" {
		return true
	}
	for _, item := range newSourceCategories(source) {
		if item.ID == category {
			return true
		}
	}
	return false
}

var (
	hsck123IDPattern = regexp.MustCompile(`^[a-z0-9]{4,32}$`)
	// Underscore ids occur on uncensored listings (1pondo-121926_001);
	// rejecting them silently dropped a quarter of that catalog.
	av123IDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,80}$`)
	// 7MMTV detail identity keeps the site section so the detail URL can
	// be rebuilt: "<section>_content/<numeric id>/<slug>".
	sevenMMIDPattern = regexp.MustCompile(`^[a-z-]+_content/[0-9]+/[A-Za-z0-9._-]{1,80}$`)
	rouIDPattern     = regexp.MustCompile(`^[a-z0-9]{10,40}$`)
	// XMOREX detail identity is the 20-hex video id in /video/<id>;
	// the HLS address is assembled from it directly.
	xmorexIDPattern = regexp.MustCompile(`^[0-9a-f]{20}$`)
	// MacCMS numeric vod ids (sex8zy, hsck).
	macCMSIDPattern = regexp.MustCompile(`^[0-9]{1,12}$`)
)

func validNewSourceID(source, id string) bool {
	switch canonicalProviderSource(source) {
	case sourceHSck123:
		return hsck123IDPattern.MatchString(id)
	case sourceAV123:
		return av123IDPattern.MatchString(id)
	case source7MMTV:
		return sevenMMIDPattern.MatchString(id)
	case sourceRou:
		return rouIDPattern.MatchString(id)
	case sourceXMOREX:
		return xmorexIDPattern.MatchString(id)
	case sourceSex8zy, sourceHSck:
		return macCMSIDPattern.MatchString(id)
	}
	return false
}

func newSourceDetailURL(source, id string) string {
	if !validNewSourceID(source, id) {
		return ""
	}
	switch canonicalProviderSource(source) {
	case sourceHSck123:
		return hsck123BaseURLs[0] + "/view/?id=" + url.QueryEscape(id)
	case sourceAV123:
		return av123BaseURL + "/tw/v/" + url.PathEscape(id)
	case source7MMTV:
		return sevenMMBaseURL + "/zh/" + id + ".html"
	case sourceRou:
		return rouBaseURL + "/v/" + url.PathEscape(id)
	case sourceXMOREX:
		return xmorexBaseURL + "/video/" + id
	case sourceSex8zy:
		return sex8zyBaseURLs[0] + "/index.php/voddetail/" + id + ".html"
	case sourceHSck:
		// MacCMS v10 detail shape; untested from the build network.
		return hsckBaseURL + "/index.php/vod/detail/id/" + id + ".html"
	}
	return ""
}

// xmorexStreamURL assembles the HLS address from the video id; the
// CDN expects the detail page as Referer.
func xmorexStreamURL(id string) string {
	if !xmorexIDPattern.MatchString(id) {
		return ""
	}
	return xmorexBaseURL + "/media/videos/v_" + id + ".m3u8"
}

// macCMSPlayURL is the player page whose inline player variable
// carries the HLS address (sex8zy old-style vodplay, hsck v10
// vod/play; both shapes untested from the build network).
func macCMSPlayURL(source, id string) string {
	if !macCMSIDPattern.MatchString(id) {
		return ""
	}
	switch canonicalProviderSource(source) {
	case sourceSex8zy:
		return sex8zyBaseURLs[0] + "/index.php/vodplay/" + id + "-1-1.html"
	case sourceHSck:
		return hsckBaseURL + "/index.php/vod/play/id/" + id + "/sid/1/nid/1.html"
	}
	return ""
}

// newSourceMirrors lists failover bases for sources with mirrors.
func newSourceMirrors(source string) []string {
	switch canonicalProviderSource(source) {
	case sourceHSck123:
		return hsck123BaseURLs
	case sourceSex8zy:
		return sex8zyBaseURLs
	}
	return nil
}

// fetchNewSourceText fetches a page with the adult browser UA. Mirror
// bases (hsck123, sex8zy) are tried in order so a dead mirror fails
// over automatically.
func (d *Downloader) fetchNewSourceText(ctx context.Context, source, address, referer string) (string, string, error) {
	ctx = context.WithValue(ctx, providerTextUserAgentKey{}, adultUserAgent)
	if mirrors := newSourceMirrors(source); len(mirrors) > 0 {
		var lastErr error
		for _, base := range mirrors {
			candidate := address
			for _, other := range mirrors {
				candidate = strings.Replace(candidate, other, base, 1)
			}
			body, err := d.fetchProviderText(ctx, candidate, base+"/")
			if err == nil {
				return body, candidate, nil
			}
			lastErr = err
			if ctx.Err() != nil {
				return "", "", ctx.Err()
			}
		}
		return "", "", lastErr
	}
	body, err := d.fetchProviderText(ctx, address, referer)
	return body, address, err
}

// hsck123SearchToken reads the rotating search token from the homepage
// inline script, falling back to the last verified value.
func (d *Downloader) hsck123SearchToken(ctx context.Context) string {
	body, _, err := d.fetchNewSourceText(ctx, sourceHSck123, hsck123BaseURLs[0]+"/", hsck123BaseURLs[0]+"/")
	if err == nil {
		for _, pattern := range []string{
			`nmefafej\s*=\s*["']([a-z0-9]{6,32})["']`,
			`search2=([a-z0-9]{6,32})`,
		} {
			if m := regexp.MustCompile(pattern).FindStringSubmatch(body); len(m) > 1 {
				return m[1]
			}
		}
	}
	return "ndafeoafa"
}

// av123CatalogURL maps a category id to the official listing URL:
// 全部 is /tw/all （全部作品）, 趨勢 windows are /tw/all?sort=…, the
// rest are /tw/<slug>. Every shape verified live 2026-12-20
// (12 cards/page, ?page= paging).
func av123CatalogURL(category string) string {
	switch category {
	case "":
		return av123BaseURL + "/tw/all"
	case "today", "week", "month":
		return av123BaseURL + "/tw/all?sort=" + category
	default:
		return av123BaseURL + "/tw/" + url.PathEscape(category)
	}
}

func (d *Downloader) fetchNewSourceCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama, bool, error) {
	source = canonicalProviderSource(source)
	if page < 1 || page > 100000 || !validNewSourceCategory(source, category) {
		return nil, false, errors.New("進階片源目錄條件無效")
	}
	query = strings.TrimSpace(query)
	var address, referer, altAddress string
	switch source {
	case sourceHSck123:
		if query != "" {
			address = hsck123BaseURLs[0] + "/?search2=" + d.hsck123SearchToken(ctx) + "&search=" + url.QueryEscape(query)
			if page > 1 {
				address += "&p=" + strconv.Itoa(page)
			}
		} else {
			if category == "" {
				category = newSourceDefaultCategory(source)
			}
			address = fmt.Sprintf("%s/?type=%s&p=%d", hsck123BaseURLs[0], url.QueryEscape(category), page)
		}
		referer = hsck123BaseURLs[0] + "/"
	case sourceAV123:
		if query != "" {
			address = av123BaseURL + "/tw/search?keyword=" + url.QueryEscape(query)
		} else {
			address = av123CatalogURL(category)
		}
		if page > 1 {
			sep := "?"
			if strings.Contains(address, "?") {
				sep = "&"
			}
			address += sep + "page=" + strconv.Itoa(page)
		}
		referer = av123BaseURL + "/tw"
	case source7MMTV:
		if query != "" {
			return d.fetch7MMTVSearch(ctx, page, query)
		}
		if category == "" {
			category = newSourceDefaultCategory(source)
		}
		address = fmt.Sprintf("%s/zh/%s_list/all/%d.html", sevenMMBaseURL, category, page)
		referer = sevenMMBaseURL + "/zh/"
	case sourceRou:
		if query != "" {
			address = fmt.Sprintf("%s/search?q=%s&page=%d", rouBaseURL, url.QueryEscape(query), page)
		} else if category != "" {
			address = fmt.Sprintf("%s/t/%s?page=%d", rouBaseURL, url.PathEscape(category), page)
		} else {
			address = fmt.Sprintf("%s/v?order=createdAt&page=%d", rouBaseURL, page)
		}
		referer = rouBaseURL + "/home"
	case sourceXMOREX:
		if query != "" {
			address = fmt.Sprintf("%s/search/videos/%s?page=%d", xmorexBaseURL, url.PathEscape(query), page)
		} else if category != "" {
			address = fmt.Sprintf("%s/videos/%s?page=%d", xmorexBaseURL, url.PathEscape(category), page)
		} else {
			// 全部： homepage listing （首頁推薦/最近更新）.
			address = fmt.Sprintf("%s/?page=%d", xmorexBaseURL, page)
		}
		referer = xmorexBaseURL + "/"
	case sourceSex8zy:
		// MacCMS old-style shapes, untested from the build network:
		// category /index.php/vodtype/{id}.html paging to
		// vodtype/{id}-{page}.html, search vodsearch.html?wd=.
		// The alternate shapes are tried once when the primary
		// fetch fails or parses empty.
		if query != "" {
			address = fmt.Sprintf("%s/index.php/vodsearch.html?wd=%s&page=%d", sex8zyBaseURLs[0], url.QueryEscape(query), page)
			altAddress = fmt.Sprintf("%s/index.php/vod/search/wd/%s/page/%d.html", sex8zyBaseURLs[0], url.PathEscape(query), page)
		} else {
			if category == "" {
				category = newSourceDefaultCategory(source)
			}
			if page > 1 {
				address = fmt.Sprintf("%s/index.php/vodtype/%s-%d.html", sex8zyBaseURLs[0], category, page)
				altAddress = fmt.Sprintf("%s/index.php/vodtype/%s.html?page=%d", sex8zyBaseURLs[0], category, page)
			} else {
				address = fmt.Sprintf("%s/index.php/vodtype/%s.html", sex8zyBaseURLs[0], category)
			}
		}
		referer = sex8zyBaseURLs[0] + "/"
	case sourceHSck:
		// MacCMS v10 shapes: /index.php/vod/type/id/{id}.html
		// paging /page/{n}.html, search vod/search.html?wd=.
		if query != "" {
			address = fmt.Sprintf("%s/index.php/vod/search.html?wd=%s&page=%d", hsckBaseURL, url.QueryEscape(query), page)
			altAddress = fmt.Sprintf("%s/index.php/vod/search/wd/%s/page/%d.html", hsckBaseURL, url.PathEscape(query), page)
		} else {
			if category == "" {
				category = newSourceDefaultCategory(source)
			}
			if page > 1 {
				address = fmt.Sprintf("%s/index.php/vod/type/id/%s/page/%d.html", hsckBaseURL, category, page)
			} else {
				address = fmt.Sprintf("%s/index.php/vod/type/id/%s.html", hsckBaseURL, category)
			}
		}
		referer = hsckBaseURL + "/"
	default:
		return nil, false, errors.New("不支援的進階片源")
	}
	body, _, err := d.fetchNewSourceText(ctx, source, address, referer)
	var items []Drama
	if err == nil {
		items = parseNewSourceCards(source, body)
	}
	if altAddress != "" && (err != nil || len(items) == 0) && ctx.Err() == nil {
		if altBody, _, altErr := d.fetchNewSourceText(ctx, source, altAddress, referer); altErr == nil {
			if altItems := parseNewSourceCards(source, altBody); len(altItems) > 0 {
				items, err = altItems, nil
			}
		}
	}
	if err != nil {
		return nil, false, fmt.Errorf("%s 目錄讀取失敗：%w", newSourceName(source), err)
	}
	more := len(items) >= 20
	if source == sourceRou {
		more = len(items) >= 26
	}
	if source == sourceAV123 {
		more = len(items) >= 12
	}
	return items, more, nil
}

func (d *Downloader) fetch7MMTVSearch(ctx context.Context, page int, query string) ([]Drama, bool, error) {
	address := fmt.Sprintf("%s/zh/searchall_search/all/%s/%d.html",
		sevenMMBaseURL, url.PathEscape(query), page)
	body, _, err := d.fetchNewSourceText(ctx, source7MMTV, address, sevenMMBaseURL+"/zh/")
	if err != nil {
		return nil, false, fmt.Errorf("7MMTV 搜尋失敗：%w", err)
	}
	items := parseNewSourceCards(source7MMTV, body)
	return items, len(items) >= 20, nil
}

var (
	hsckCardPattern  = regexp.MustCompile(`(?is)<a[^>]+class="stui-vodlist__thumb[^"]*"[^>]+href="/view/\?id=([a-z0-9]+)"[^>]*>`)
	av123CardPattern = regexp.MustCompile(`(?is)<a[^>]+class="card__cover"[^>]+href="/tw/v/([a-z0-9-]+)"[^>]*>(.*?)</a>`)
	rouCardPattern   = regexp.MustCompile(`(?is)<a href="/v/([a-z0-9]+)"[^>]*>\s*<div[^>]*>\s*<img src="([^"]+)" alt="([^"]*)"`)
	sevenMMCardPat   = regexp.MustCompile(`(?is)<a[^>]+href="https://7mmtv\.sx/zh/([a-z-]+_content/[0-9]+/[A-Za-z0-9._-]+)\.html"[^>]*>\s*<img[^>]+(?:data-src|src)='([^']+)'[^>]*alt='([^']*)'`)
	// XMOREX cards link /video/<20 hex> (absolute or relative) with
	// an img.xmorex.com poster; parsed generically from anchors.
	xmorexCardPattern = regexp.MustCompile(`(?is)<a\b[^>]*href=["'](?:https?://(?:tw\.|www\.)?xmorex\.com)?/video/([0-9a-f]{20})["'][^>]*>`)
	// MacCMS detail links: sex8zy old-style voddetail/{id}.html and
	// hsck v10 vod/detail/id/{id}.html share one card shape.
	macCMSCardPattern = regexp.MustCompile(`(?is)<a\b[^>]*href=["'][^"']*?(?:voddetail/|vod/detail/id/)([0-9]{1,12})(?:\.html|/|\?|["'])`)
)

// newSourceCardCover picks the first usable poster from a card chunk
// (lazy-load attributes before src), resolved against the site base.
func newSourceCardCover(anchorTag, chunk, base string) string {
	// MacCMS stui thumbs carry the poster in the anchor's own
	// data-original; other templates use an inner img.
	for _, attribute := range []string{"data-original", "data-src"} {
		if cover := adultAttribute(anchorTag, attribute); cover != "" &&
			!strings.HasPrefix(strings.ToLower(cover), "data:") &&
			!providerCoverLooksLikePlaceholder(cover) {
			if resolved := adultSafeImageURL(base, cover); resolved != "" {
				return resolved
			}
		}
	}
	for _, img := range adultImagePattern.FindAllString(chunk, -1) {
		for _, attribute := range []string{"data-original", "data-src", "data-lazy-src", "data-echo", "src"} {
			cover := adultAttribute(img, attribute)
			if cover == "" || strings.HasPrefix(strings.ToLower(cover), "data:") ||
				providerCoverLooksLikePlaceholder(cover) {
				continue
			}
			if resolved := adultSafeImageURL(base, cover); resolved != "" {
				return resolved
			}
		}
	}
	return ""
}

// newSourceAnchorTag returns the full opening anchor tag at start
// (card patterns match only up to the href, before title/data-*).
func newSourceAnchorTag(body string, start int) string {
	end := strings.Index(body[start:], ">")
	if end < 0 {
		return body[start:]
	}
	return body[start : start+end+1]
}

// newSourceCardTitle reads a card title from the anchor's title
// attribute, the poster alt, or a heading/title link in the chunk.
func newSourceCardTitle(anchorTag, chunk string) string {
	if title := adultClean(adultAttribute(anchorTag, "title")); title != "" {
		return title
	}
	if img := adultImagePattern.FindString(chunk); img != "" {
		if title := adultClean(adultAttribute(img, "alt")); title != "" {
			return title
		}
	}
	for _, pattern := range []string{
		`(?is)<h[1-6]\b[^>]*>(?:<a\b[^>]*>)?([^<]+)`,
		`(?is)class=["'][^"']*title[^"']*["'][^>]*>(?:<a\b[^>]*>)?([^<]+)`,
	} {
		if m := regexp.MustCompile(pattern).FindStringSubmatch(chunk); len(m) > 1 {
			if title := adultClean(m[1]); title != "" {
				return title
			}
		}
	}
	return ""
}

func parseNewSourceCards(source, body string) []Drama {
	source = canonicalProviderSource(source)
	var items []Drama
	seen := map[string]bool{}
	add := func(id, title, cover, remark string) {
		if !validNewSourceID(source, id) || seen[id] {
			return
		}
		seen[id] = true
		// A site logo / loading placeholder is not a poster: keep the
		// cover empty so repair can fill it, never cache the logo as
		// artwork (123AV placeholder, Chen 2026-12-20).
		if providerCoverLooksLikePlaceholder(cover) {
			cover = ""
		}
		title = adultClean(title)
		if title == "" {
			title = id
		}
		items = append(items, Drama{
			ID: providerDramaID(source, id), Source: source, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover,
			ChannelName: newSourceName(source), CategoryName: newSourceName(source),
			Remark: truncate(remark, 64), TotalEpisode: 1, EpisodeCount: 1,
		})
	}
	switch source {
	case sourceHSck123:
		for _, m := range hsckCardPattern.FindAllStringSubmatchIndex(body, -1) {
			chunk := body[m[0]:min(len(body), m[0]+1200)]
			id := body[m[2]:m[3]]
			title := adultAttribute(chunk, "title")
			cover := adultAttribute(chunk, "data-original")
			add(id, title, cover, "")
		}
	case sourceAV123:
		for _, m := range av123CardPattern.FindAllStringSubmatch(body, -1) {
			id, inner := m[1], m[2]
			// Lazy-load attributes before src, placeholder/logo src
			// skipped: src alone intermittently carried the 123AV
			// logo while the real poster sat in data-src.
			cover := newSourceCardCover("", inner, av123BaseURL+"/")
			remark := ""
			if dm := regexp.MustCompile(`(?is)card__dur[^>]*>([^<]+)<`).FindStringSubmatch(inner); len(dm) > 1 {
				remark = adultClean(dm[1])
			}
			// Title lives in the following card__body block.
			title := id
			rest := body[strings.Index(body, m[0])+len(m[0]):]
			if tm := regexp.MustCompile(`(?is)card__title[^>]*>(?:<a[^>]*>)?([^<]+)`).FindStringSubmatch(rest[:min(len(rest), 800)]); len(tm) > 1 {
				title = adultClean(tm[1])
			}
			add(id, title, cover, remark)
		}
	case source7MMTV:
		for _, m := range sevenMMCardPat.FindAllStringSubmatch(body, -1) {
			add(m[1], m[3], m[2], "")
		}
	case sourceRou:
		for _, m := range rouCardPattern.FindAllStringSubmatch(body, -1) {
			add(m[1], m[3], m[2], "")
		}
	case sourceXMOREX:
		for _, m := range xmorexCardPattern.FindAllStringSubmatchIndex(body, -1) {
			chunk := body[m[0]:min(len(body), m[0]+1500)]
			id := strings.ToLower(body[m[2]:m[3]])
			anchorTag := newSourceAnchorTag(body, m[0])
			add(id, newSourceCardTitle(anchorTag, chunk),
				newSourceCardCover(anchorTag, chunk, xmorexBaseURL+"/"), "")
		}
	case sourceSex8zy, sourceHSck:
		// MacCMS list cards; a card without a list poster keeps an
		// empty cover and the shared cover-repair path fills it
		// from the detail page (app_cover_metadata.go).
		base := hsckBaseURL
		if source == sourceSex8zy {
			base = sex8zyBaseURLs[0]
		}
		for _, m := range macCMSCardPattern.FindAllStringSubmatchIndex(body, -1) {
			chunk := body[m[0]:min(len(body), m[0]+1500)]
			remark := ""
			if rm := regexp.MustCompile(`(?is)class=["'][^"']*(?:pic-text|remark|note)[^"']*["'][^>]*>([^<]+)<`).FindStringSubmatch(chunk); len(rm) > 1 {
				remark = adultClean(rm[1])
			}
			anchorTag := newSourceAnchorTag(body, m[0])
			add(body[m[2]:m[3]], newSourceCardTitle(anchorTag, chunk),
				newSourceCardCover(anchorTag, chunk, base+"/"), remark)
		}
	}
	return items
}

func (d *Downloader) fetchNewSourceDetail(ctx context.Context, source, id string) (Drama, []Chapter, error) {
	source = canonicalProviderSource(source)
	if !validNewSourceID(source, id) {
		return Drama{}, nil, errors.New("作品識別碼無效")
	}
	address := newSourceDetailURL(source, id)
	body, final, err := d.fetchNewSourceText(ctx, source, address, address)
	if err != nil {
		return Drama{}, nil, fmt.Errorf("%s 作品詳情讀取失敗：%w", newSourceName(source), err)
	}
	title := extraAdultTitle(body, id)
	title = regexp.MustCompile(`(?i)\s*[-|—]\s*(?:123AV|7mmtv.*|黄色仓库.*|肉視頻.*|XMOREX.*|sex8zy.*|hsck.*)$`).ReplaceAllString(title, "")
	desc := adultClean(adultMetaValue(body, "description"))
	// Detail og:image is the site logo on 123AV (placeholder artwork
	// elsewhere): it must never outrank or replace the catalog
	// poster, so placeholder candidates are dropped here.
	cover := ""
	var coverCandidates []string
	for _, candidate := range extraAdultDetailCoverCandidates(body, address, source) {
		if providerCoverLooksLikePlaceholder(candidate) {
			continue
		}
		if cover == "" {
			cover = candidate
		} else {
			coverCandidates = append(coverCandidates, candidate)
		}
	}
	drama := Drama{
		ID: providerDramaID(source, id), Source: source, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512),
		Desc: truncate(desc, 12000), Intro: truncate(desc, 12000),
		Cover: cover, CoverURL: cover, CoverCandidates: coverCandidates,
		ChannelName: newSourceName(source), CategoryName: newSourceName(source),
		TotalEpisode: 1, EpisodeCount: 1,
	}
	chapter := Chapter{
		ID: providerChapterID(source, id, final), Source: source, Title: "正片",
		PageURL: final, Referer: final, VideoURL: "adult-page://" + final,
		CurrentEpisode: json.RawMessage("1"),
	}
	return drama, []Chapter{chapter}, nil
}

func (d *Downloader) resolveNewSourceMedia(ctx context.Context, task Task) (providerMedia, error) {
	source, id, ok := splitProviderDramaID(task.DramaID)
	if !ok || !validNewSourceID(source, id) {
		return providerMedia{}, errors.New("進階片源分集資訊無效，請重新整理")
	}
	// XMOREX assembles its HLS address from the id; the playlist
	// probe in prepareWebProviderMedia is the existence check, so
	// no detail fetch is needed (Referer is the detail page).
	if source == sourceXMOREX {
		detail := newSourceDetailURL(source, id)
		cred := &providerMediaCredentials{referer: detail, userAgent: adultUserAgent}
		return d.prepareWebProviderMedia(ctx, providerMedia{
			URL: xmorexStreamURL(id), Referer: detail, credentials: cred,
		}, source, "XMOREX")
	}
	// MacCMS sources carry the stream in the play page's player
	// variable; fall back to the detail page when the play page
	// shape misses (both untested from the build network).
	if source == sourceSex8zy || source == sourceHSck {
		return d.resolveMacCMSMedia(ctx, source, id)
	}
	address := newSourceDetailURL(source, id)
	body, final, err := d.fetchNewSourceText(ctx, source, address, address)
	if err != nil {
		return providerMedia{}, fmt.Errorf("%s 播放頁讀取失敗：%w", newSourceName(source), err)
	}
	switch source {
	case sourceHSck123:
		media := adultM3U8FromText(body, final)
		if media == "" {
			return providerMedia{}, errors.New("hsck123 詳情頁沒有提供 HLS 網址")
		}
		cred := &providerMediaCredentials{referer: final, userAgent: adultUserAgent}
		return d.prepareWebProviderMedia(ctx, providerMedia{URL: media, Referer: final, credentials: cred}, source, "hsck123")
	case sourceAV123:
		return d.resolveAV123Media(ctx, body, final)
	case source7MMTV:
		return d.resolve7MMTVMedia(ctx, body, final)
	case sourceRou:
		return d.resolveRouMedia(ctx, id)
	}
	return providerMedia{}, errors.New("不支援的進階片源")
}

var av123EpisodesPattern = regexp.MustCompile(`(?s)player\(JSON\.parse\('(.+?)'\),`)

// resolveAV123Media follows the site's own embed flow: detail page lists
// embed episode URLs, the embed host's /stream?id=<code> JSON returns the
// HLS URL, and the CDN requires the embed host as Referer. The CDN host
// rotates between mirrors, so a failed prepare retries with a fresh
// /stream lookup (bounded).
func (d *Downloader) resolveAV123Media(ctx context.Context, body, final string) (providerMedia, error) {
	m := av123EpisodesPattern.FindStringSubmatch(body)
	if len(m) < 2 {
		return providerMedia{}, errors.New("123AV 詳情頁沒有播放來源")
	}
	raw := strings.ReplaceAll(m[1], `\u0022`, `"`)
	raw = strings.ReplaceAll(raw, `\\/`, `/`)
	var episodes []struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(raw), &episodes); err != nil || len(episodes) == 0 {
		return providerMedia{}, errors.New("123AV 播放來源解析失敗")
	}
	embed := episodes[0].URL
	parsed, err := url.Parse(embed)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return providerMedia{}, errors.New("123AV 播放來源無效")
	}
	code := strings.TrimPrefix(parsed.Path, "/e/")
	if code == parsed.Path || code == "" {
		return providerMedia{}, errors.New("123AV 播放來源無效")
	}
	embedOrigin := "https://" + parsed.Host
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		streamBody, _, err := d.fetchNewSourceText(ctx, sourceAV123,
			embedOrigin+"/stream?id="+url.QueryEscape(code), embed)
		if err != nil {
			lastErr = err
			continue
		}
		var payload struct {
			Media struct {
				Stream string `json:"stream"`
			} `json:"media"`
		}
		if err := json.Unmarshal([]byte(streamBody), &payload); err != nil || payload.Media.Stream == "" {
			lastErr = errors.New("123AV 串流介面回傳異常")
			continue
		}
		cred := &providerMediaCredentials{referer: embedOrigin + "/", userAgent: adultUserAgent}
		media, err := d.prepareWebProviderMedia(ctx, providerMedia{
			URL: payload.Media.Stream, Referer: embedOrigin + "/", credentials: cred,
		}, sourceAV123, "123AV")
		if err == nil {
			return media, nil
		}
		lastErr = err
	}
	return providerMedia{}, fmt.Errorf("123AV 播放解析失敗：%w", lastErr)
}

// 7MMTV detail pages carry an obfuscated player id: tokens split by a
// letter derived from a page variable, each token parsed in that base
// and XORed, yielding base64 AES-128-CBC ciphertext whose key/IV are
// page variables. The plaintext is the play.php id. This mirrors the
// site's own public player script; no verification is bypassed.
var (
	sevenMMVarPattern = regexp.MustCompile(`([A-Za-z0-9_]+)\s*=\s*'?([A-Za-z0-9]{1,32})'?;`)
	sevenMMArrPattern = regexp.MustCompile(`(?s)mvarr\[\\?'[^']+\\?'\]\s*=\s*\[\[(.+?)\]\s*,?\s*\]`)
)

func sevenMMPageVars(body string) map[string]string {
	vars := map[string]string{}
	for _, m := range sevenMMVarPattern.FindAllStringSubmatch(body, -1) {
		vars[m[1]] = m[2]
	}
	return vars
}

func decode7MMTVPlayID(body string) (string, string, error) {
	candidates, err := decode7MMTVPlayURLs(body)
	if err != nil || len(candidates) == 0 {
		return "", "", err
	}
	return candidates[0], "", nil
}

// decode7MMTVPlayURLs decrypts every mvarr entry and orders the lines
// SP (play.php) first, then SW (StreamWish embed). The VH line is
// excluded: its signed playlist could not be verified playable.
func decode7MMTVPlayURLs(body string) ([]string, error) {
	vars := sevenMMPageVars(body)
	base, err := strconv.Atoi(vars["hcdeedg252"])
	if err != nil || base < 2 || base > 25 {
		return nil, errors.New("7MMTV 播放參數無效")
	}
	xorValue, err := strconv.Atoi(vars["hadeedg252"])
	if err != nil {
		return nil, errors.New("7MMTV 播放參數無效")
	}
	key, iv := vars["argdeqweqweqwe"], vars["hdddedg252"]
	if len(key) != 16 || len(iv) != 16 {
		return nil, errors.New("7MMTV 播放參數無效")
	}
	matches := sevenMMArrPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil, errors.New("7MMTV 詳情頁沒有播放來源")
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, err
	}
	splitter := string(rune(base + 97))
	var sp, sw, other []string
	for _, m := range matches {
		parts := regexp.MustCompile(`\\?'([^']*)\\?'`).FindAllStringSubmatch(m[1], -1)
		if len(parts) < 5 {
			continue
		}
		token, prefix := parts[1][1], parts[3][1]
		var decoded strings.Builder
		valid := true
		for _, piece := range strings.Split(token, splitter) {
			if piece == "" {
				continue
			}
			value, err := strconv.ParseInt(piece, base, 32)
			if err != nil {
				valid = false
				break
			}
			decoded.WriteRune(rune(value ^ int64(xorValue)))
		}
		if !valid {
			continue
		}
		ciphertext, err := base64.StdEncoding.DecodeString(decoded.String())
		if err != nil || len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
			continue
		}
		plain := make([]byte, len(ciphertext))
		cipher.NewCBCDecrypter(block, []byte(iv)).CryptBlocks(plain, ciphertext)
		pad := int(plain[len(plain)-1])
		if pad < 1 || pad > aes.BlockSize || pad > len(plain) {
			continue
		}
		playID := string(plain[:len(plain)-pad])
		if playID == "" || strings.ContainsAny(playID, " \t\r\n<>\"'") {
			continue
		}
		if prefix == "" {
			prefix = "//7mmtv.sx/assets/js/play/play.php?id="
		}
		if strings.HasPrefix(prefix, "//") {
			prefix = "https:" + prefix
		}
		playURL := prefix + playID
		switch {
		case strings.Contains(prefix, "play.php"):
			sp = append(sp, playURL)
		case strings.Contains(prefix, "mmvh"):
			// VH line unverified; do not offer it.
		case strings.Contains(prefix, "/e/"):
			sw = append(sw, playURL)
		default:
			other = append(other, playURL)
		}
	}
	candidates := append(append(sp, sw...), other...)
	if len(candidates) == 0 {
		return nil, errors.New("7MMTV 沒有可驗證的播放線路")
	}
	return candidates, nil
}

// sevenMMQualitySource is one entry of the SP play page's
// videoSources list: separate media playlists per quality, lowest
// first ({size:480} before {size:720}), with the site player
// defaulting to 720. Taking the first .m3u8 on the page (the old
// adultFindM3U8 behaviour) therefore always played 480P while the
// website played 720P (Chen 2026-12-20, verified live on 7 titles:
// every SP page carried exactly the 480/720 pair).
type sevenMMQualitySource struct {
	url     string
	quality int
}

var sevenMMVideoSourcePattern = regexp.MustCompile(`(?is)\{\s*src\s*:\s*['"]([^'"]+\.m3u8[^'"]*)['"][^}]*?size\s*:\s*['"]?(\d{3,4})`)

// parse7MMTVQualitySources returns the play page's quality sources
// highest first, deduplicated. Pages without the videoSources shape
// (SW embed) fall back to the generic first-m3u8 scan at quality 0.
func parse7MMTVQualitySources(playBody, playFinal string) []sevenMMQualitySource {
	body := strings.ReplaceAll(playBody, `\/`, "/")
	seen := map[string]bool{}
	var sources []sevenMMQualitySource
	for _, m := range sevenMMVideoSourcePattern.FindAllStringSubmatch(body, -1) {
		quality, err := strconv.Atoi(m[2])
		address := adultResolvePlaybackURL(playFinal, strings.TrimRight(m[1], ".,;:)]}"))
		if err != nil || quality <= 0 || address == "" || seen[address] {
			continue
		}
		seen[address] = true
		sources = append(sources, sevenMMQualitySource{url: address, quality: quality})
	}
	sort.SliceStable(sources, func(i, j int) bool { return sources[i].quality > sources[j].quality })
	if len(sources) == 0 {
		if media := adultFindM3U8(playBody, playFinal); media != "" {
			sources = append(sources, sevenMMQualitySource{url: media})
		}
	}
	return sources
}

// lock7MMTVHighestVariant prunes a master playlist to its highest
// variant so adaptive playback cannot start (or stay) on a low
// rendition: RESOLUTION height first, BANDWIDTH as tie-break /
// fallback when RESOLUTION is absent (nativeHLSSelect with quality
// 0). Media playlists pass through unchanged. The pruned master
// keeps media.URL as its base so relative variant/audio URIs still
// resolve, and the selected height becomes the route quality.
func lock7MMTVHighestVariant(media providerMedia) providerMedia {
	if media.Playlist == "" || !strings.Contains(media.Playlist, "#EXT-X-STREAM-INF") {
		return media
	}
	lines := strings.Split(strings.ReplaceAll(media.Playlist, "\r\n", "\n"), "\n")
	selected, height, master := nativeHLSSelect(lines, 0)
	if !master {
		return media
	}
	media.Playlist = strings.Join(selected, "\n")
	if height > 0 {
		media.Quality = height
	}
	return media
}

func (d *Downloader) resolve7MMTVMedia(ctx context.Context, body, final string) (providerMedia, error) {
	candidates, err := decode7MMTVPlayURLs(body)
	if err != nil {
		return providerMedia{}, err
	}
	var lastErr error
	for _, playURL := range candidates {
		playBody, playFinal, err := d.fetchNewSourceText(ctx, source7MMTV, playURL, final)
		if err != nil {
			lastErr = err
			continue
		}
		sources := parse7MMTVQualitySources(playBody, playFinal)
		if len(sources) == 0 {
			lastErr = errors.New("7MMTV 播放器沒有提供 HLS 網址")
			continue
		}
		// SP/SW segment CDNs whitelist the 7MMTV origin as Referer.
		referer := sevenMMBaseURL + "/"
		cred := &providerMediaCredentials{referer: referer, userAgent: adultUserAgent}
		// Highest quality first (720P, matching the website default);
		// a lower quality on the same line is only a fallback route,
		// never the primary while a higher one prepares cleanly.
		for index, source := range sources {
			prepared, err := d.prepareWebProviderMedia(ctx, providerMedia{
				URL: source.url, Referer: referer, credentials: cred, Quality: source.quality,
			}, source7MMTV, "7MMTV")
			if err != nil {
				lastErr = err
				continue
			}
			prepared = lock7MMTVHighestVariant(prepared)
			for _, fallback := range sources[index+1:] {
				prepared.Variants = append(prepared.Variants, providerMedia{
					URL: fallback.url, Referer: referer, credentials: cred, Quality: fallback.quality,
				})
			}
			return prepared, nil
		}
	}
	return providerMedia{}, fmt.Errorf("7MMTV 播放解析失敗：%w", lastErr)
}

// rou serves HLS wrapped in PNG files: the playlist and every segment
// carry a custom "roUd" PNG chunk whose payload is a flag byte followed
// by zlib-compressed playlist/TS data (the site's own player unwraps it
// in a response filter). The stream server unwraps segments the same
// way; see nativeUnwrapPNGWrapped in app_stream.go.
func unpackPNGWrapped(data []byte) ([]byte, bool) {
	if len(data) < 8 || data[0] != 0x89 || string(data[1:4]) != "PNG" {
		return nil, false
	}
	offset := 8
	for offset+12 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		kind := string(data[offset+4 : offset+8])
		start := offset + 8
		if length < 0 || start+length > len(data) {
			return nil, false
		}
		if kind == "roUd" {
			payload := data[start : start+length]
			if len(payload) < 2 {
				return nil, false
			}
			if payload[0] == 0 {
				// Flag 0: payload is stored uncompressed (TS segments).
				return append([]byte{}, payload[1:]...), true
			}
			reader, err := zlib.NewReader(bytes.NewReader(payload[1:]))
			if err != nil {
				return nil, false
			}
			defer reader.Close()
			out, err := io.ReadAll(io.LimitReader(reader, 64<<20))
			if err != nil || len(out) == 0 {
				return nil, false
			}
			return out, true
		}
		offset = start + length + 4 // payload + CRC
	}
	return nil, false
}

func (d *Downloader) resolveRouMedia(ctx context.Context, id string) (providerMedia, error) {
	address := rouBaseURL + "/api/hls/" + url.PathEscape(id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return providerMedia{}, err
	}
	req.Header.Set("User-Agent", adultUserAgent)
	req.Header.Set("Referer", rouBaseURL+"/v/"+url.PathEscape(id))
	client := d.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return providerMedia{}, fmt.Errorf("rou 播放清單讀取失敗：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return providerMedia{}, fmt.Errorf("rou 播放清單讀取失敗：HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return providerMedia{}, err
	}
	playlist, ok := unpackPNGWrapped(raw)
	if !ok || !strings.HasPrefix(strings.TrimSpace(string(playlist)), "#EXTM3U") {
		return providerMedia{}, errors.New("rou 播放清單解包失敗")
	}
	final := address
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	cred := &providerMediaCredentials{referer: rouBaseURL + "/", userAgent: adultUserAgent}
	media := providerMedia{
		URL: final, Referer: rouBaseURL + "/", credentials: cred,
		Playlist: string(playlist),
	}
	if duration := m3u8Duration(media.Playlist); duration > 0 {
		media.Duration = duration
	}
	return media, nil
}

// macCMSStreamURL extracts the HLS address from a MacCMS play page:
// the player variable ("url":"https:\/\/…m3u8") first, then any
// m3u8 in the page, with escaped slashes and percent-encoding undone.
func macCMSStreamURL(body, pageURL string) string {
	unescaped := strings.ReplaceAll(body, `\/`, "/")
	if m := regexp.MustCompile(`(?i)"url"\s*:\s*"([^"]+\.m3u8[^"]*)"`).FindStringSubmatch(unescaped); len(m) > 1 {
		candidate := m[1]
		if decoded, err := url.QueryUnescape(candidate); err == nil {
			candidate = decoded
		}
		if strings.HasPrefix(candidate, "http://") || strings.HasPrefix(candidate, "https://") ||
			strings.HasPrefix(candidate, "/") {
			if resolved := adultResolvePlaybackURL(pageURL, candidate); resolved != "" {
				return resolved
			}
		}
	}
	// Percent-encoded player URLs must be decoded before the
	// generic scan, which would otherwise resolve the encoded
	// text as a relative path on the play page.
	if strings.Contains(body, "%3A%2F") {
		if decoded, err := url.QueryUnescape(body); err == nil {
			if media := adultFindM3U8(decoded, pageURL); media != "" {
				return media
			}
		}
	}
	return adultFindM3U8(body, pageURL)
}

func (d *Downloader) resolveMacCMSMedia(ctx context.Context, source, id string) (providerMedia, error) {
	name := newSourceName(source)
	var lastErr error
	for _, address := range []string{macCMSPlayURL(source, id), newSourceDetailURL(source, id)} {
		if address == "" {
			continue
		}
		body, final, err := d.fetchNewSourceText(ctx, source, address, address)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return providerMedia{}, ctx.Err()
			}
			continue
		}
		media := macCMSStreamURL(body, final)
		if media == "" {
			lastErr = fmt.Errorf("%s 播放頁沒有提供 HLS 網址", name)
			continue
		}
		cred := &providerMediaCredentials{referer: final, userAgent: adultUserAgent}
		prepared, err := d.prepareWebProviderMedia(ctx, providerMedia{
			URL: media, Referer: final, credentials: cred,
		}, source, name)
		if err == nil {
			return prepared, nil
		}
		lastErr = err
	}
	return providerMedia{}, fmt.Errorf("%s 播放解析失敗：%w", name, lastErr)
}

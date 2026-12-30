package core

// Batch of restricted sources added 2026-12-19 (Chen request):
// 123AV and 7MMTV (hsck123 deleted outright 2026-12-20 and
// hsck deleted outright 2026-12-21; only their retired
// identities remain, see retiredCatalogSource). Each was
// verified against the live site
// (catalog/search/detail/playback decode) before integration. Sites that
// could not be verified playable from the build network (jable.tv)
// are intentionally not registered here.
//
// Second batch added 2026-12-20 (Chen request): XMOREX and sex8zy
// as native providers here, plus GetAV/5lxtv/javrate/huaduys/xo
// as in-app human-verification WebView sources (Dart registry in
// lib/human_verification.dart; Go only registers their identity so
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
	"sync"
	"time"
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
	av123BaseURL   = "https://123av.com"
	sevenMMBaseURL = "https://7mmtv.sx"
	rouBaseURL     = "https://rou.video"
	xmorexBaseURL  = "https://tw.xmorex.com"
	sex8zyBaseURLs = []string{"https://sex8zy1.com", "https://www.sex8zy.com"}
	getavBaseURL   = "https://getav.net"
	lxtvBaseURL    = "https://5lxtv.com"
	javrateBaseURL = "https://www.javrate.com"
	// huaduys .org mirrors sit on different CDN edges (DoH
	// 2026-12-22: www/rb1 192.238.178.169, rb/long/rb3
	// 23.145.136.178, ww/rb2 23.145.136.179; bare huaduys.org
	// has no A record). Chen #2985: www answered
	// ERR_SSL_PROTOCOL_ERROR on device, so rb seeds first
	// (cluntop/tvbox + zzq1234567890/tvbox1 MIT host lists)
	// and native probes rotate on transport/TLS failure.
	// Certificate errors are never ignored, TLS never
	// downgraded: a bad mirror is skipped, not trusted.
	huaduysBaseURLs = []string{
		"https://rb.huaduys.org",
		"https://www.huaduys.org",
		"https://long.huaduys.org",
		"https://ww.huaduys.org",
		"https://rb1.huaduys.org",
		"https://rb2.huaduys.org",
		"https://rb3.huaduys.org",
	}
	huaduysBaseURL = huaduysBaseURLs[0]
	xoBaseURL      = "https://xojav.tv"
)

func isNewRestrictedSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceShise:
		return true
	}
	return false
}

func newSourceName(source string) string {
	switch canonicalProviderSource(source) {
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
	case sourceShise:
		return "shise"
	}
	return "進階片源"
}

func newSourceCategories(source string) []nativeCategory {
	switch canonicalProviderSource(source) {
	case sourceAV123:
		// Chen 2026-12-20 (site screenshots): no 趨勢 chip (its
		// 今天/本週/本月 windows go with it), 最近添加 renamed to
		// the site's 最近加入， and 業餘/無碼 are big categories
		// whose site-nav subcategories merge into one catalog
		// (av123MergedCatalogPaths) instead of a chip per
		// subcategory. 全部 loads /tw/all （全部作品）, distinct
		// from 熱門 /tw/hot and 最近加入 /tw/recent. 新發布 was
		// deleted 2026-12-21 (Chen); old selections normalize to
		// 全部 (normalizeAV123Category).
		return []nativeCategory{
			{ID: "hot", Name: "熱門"},
			{ID: "recent", Name: "最近加入"},
			{ID: "amateur", Name: "業餘"},
			{ID: "censored", Name: "有碼"},
			{ID: "uncensored", Name: "無碼"},
			{ID: "uncensored-leaked", Name: "無碼洩露"},
		}
	case source7MMTV:
		// Chen 2026-12-21 site-nav order: 無碼破解/中字AV/有碼AV/
		// 素人AV/無碼AV/國產影片 (slugs verified live 2026-12-21
		// against /zh/ nav: reducing-mosaic/chinese/censored/
		// amateurjav/uncensored/amateur). reducing-mosaic detail
		// pages now carry the SP play.php line like every other
		// section (verified live 2026-12-21), so 無碼破解 plays
		// through the same highest-quality (720P) path; the VH
		// line stays excluded. 全部 aggregates all six instead of
		// aliasing 中字AV, so 中字AV keeps its own chip.
		return []nativeCategory{
			{ID: "reducing-mosaic", Name: "無碼破解"},
			{ID: "chinese", Name: "中字AV"},
			{ID: "censored", Name: "有碼AV"},
			{ID: "amateurjav", Name: "素人AV"},
			{ID: "uncensored", Name: "無碼AV"},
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
		// Chen 2026-12-21: top level is only 最近更新/無碼/素人.
		// 無碼流出 was deleted as a top chip and moved into the
		// 無碼 subcategories in 排序與篩選 (with FC2/HEYZO/一本道/
		// …), and 素人 subcategories (SIRO/LUXU/GANA/PRESTIGE
		// PREMIUM/S-CUTE) likewise — see newSourceFilterGroups.
		// 最近更新 loads /videos/japanese (the 日本AV listing in
		// its default 最近更新 sort, verified 2026-12-20) under
		// its own non-empty id so the UI shows it instead of a
		// duplicate 全部 chip; 無碼 is /videos/uncensored and
		// 素人 is /videos/amateur.
		return []nativeCategory{
			{ID: "recent", Name: "最近更新"},
			{ID: "uncensored", Name: "無碼"},
			{ID: "amateur", Name: "素人"},
		}
	case sourceSex8zy:
		// Site nav verified live 2026-12-20 (sex8zy1.com 杏吧資源站）:
		// the five zones are MacCMS parent types 1/69/56/79/90, NOT
		// 1..5 (types 2-5 are empty shells, which is why 二區..五區
		// chips loaded nothing). Each zone listing already merges
		// its seven subcategories （一區： 日韓無碼/國產主播/日韓精品/
		// 歐美勁爆/自拍偷拍/倫理影片/成人黃劇 etc.; subcategory type
		// ids verified live 2026-12-21, see sex8zySubcategories).
		// Subcategories are not chips: they live in 排序與篩選
		// (Chen 2026-12-21), 小說專區 excluded. 全部 aggregates
		// all five zones;
		// it is not 一區 alone.
		return []nativeCategory{
			{ID: "1", Name: "視頻一區"},
			{ID: "69", Name: "視頻二區"},
			{ID: "56", Name: "視頻三區"},
			{ID: "79", Name: "視頻四區"},
			{ID: "90", Name: "視頻五區"},
		}
	}
	return nil
}

// newSourceDefaultCategory is the menu category the empty 全部
// selection loads for sources whose 全部 is not an aggregate listing.
// That category must not also appear as its own chip (全部/最新同目錄
// duplicate, Chen 2026-12-20), and its catalog cache key normalizes
// to the 全部 key so the two selections can never diverge.
// Every current source returns "": rou （全部 = latest listing),
// 123AV （全部 = /tw/all 全部作品）, 7MMTV/sex8zy （全部
// aggregates every category) and xmorex (no 全部 chip at all,
// 最近更新 is a real category) have no menu equivalent.
func newSourceDefaultCategory(source string) string {
	// No source aliases 全部 to a menu category any more: 7MMTV
	// 全部 aggregates its six categories (Chen 2026-12-21, so
	// 中字AV keeps its own chip), like sex8zy/hsck.
	return ""
}

// normalizeSex8zyCategory maps the retired 1..5 zone ids (types
// 2-5 never existed as zones) and zone display names to the real
// MacCMS parent type ids, so an old stored selection or cache key
// lands on the zone the user actually picked.
func normalizeSex8zyCategory(category string) string {
	switch strings.TrimSpace(category) {
	case "2", "視頻二區", "视频二区":
		return "69"
	case "3", "視頻三區", "视频三区":
		return "56"
	case "4", "視頻四區", "视频四区":
		return "79"
	case "5", "視頻五區", "视频五区":
		return "90"
	case "視頻一區", "视频一区":
		return "1"
	}
	return category
}

// normalizeXMOREXCategory maps retired chips and display names to
// current category ids: 日本AV/全部/empty (the old default
// catalog) land on 最近更新 (recent), and the deleted top-level
// 無碼流出 chip lands on its parent 無碼 (it survives only as a
// 排序與篩選 subcategory). Subcategory display names likewise
// normalize to their parent so an old cache/selection can never
// resurrect them as chips.
func normalizeXMOREXCategory(category string) string {
	switch strings.TrimSpace(category) {
	case "", "japanese", "日本AV", "日本", "最近更新", "全部", "recent":
		return "recent"
	case "uncensored-leak", "無碼流出", "無碼",
		"FC2", "HEYZO", "一本道", "Caribbeancom", "Caribbeancompr",
		"10musume", "Pacopacomama", "XXX-AV", "人妻斬",
		"無碼頑皮4610", "無碼頑皮0930":
		return "uncensored"
	case "素人", "SIRO", "LUXU", "GANA", "PRESTIGE PREMIUM", "S-CUTE":
		return "amateur"
	}
	return category
}

// normalizeAV123Category maps retired 123AV selections to their
// current equivalent so an old stored selection or cache key can
// never resurrect a removed chip: 趨勢 and its 今天/本週/本月
// windows and 新發布 (new) downgrade to 全部， and the old
// 最近添加 name resolves to 最近加入 (recent).
func normalizeAV123Category(category string) string {
	switch strings.TrimSpace(category) {
	case "today", "week", "month", "trend", "trending", "new",
		"趨勢", "今天", "本週", "本月", "最新", "新發布", "123AV", "123av":
		// 趨勢 windows deleted 2026-12-20, 新發布 deleted
		// 2026-12-21 (Chen): old selections land on 全部.
		return ""
	case "最近添加", "最近加入":
		return "recent"
	case "熱門":
		return "hot"
	case "業餘":
		return "amateur"
	case "有碼":
		return "censored"
	case "無碼":
		return "uncensored"
	case "無碼洩露":
		return "uncensored-leaked"
	}
	return category
}

// normalize7MMTVCategory maps category display names to their
// section slugs so an old stored selection or cache key lands on
// the same catalog as the current chip.
func normalize7MMTVCategory(category string) string {
	switch strings.TrimSpace(category) {
	case "無碼破解":
		return "reducing-mosaic"
	case "中字AV":
		return "chinese"
	case "有碼AV":
		return "censored"
	case "素人AV":
		return "amateurjav"
	case "無碼AV":
		return "uncensored"
	case "國產影片":
		return "amateur"
	}
	return category
}

func validNewSourceCategory(source, category string) bool {
	if category == "" {
		return true
	}
	if canonicalProviderSource(source) == sourceShise {
		// shise categories are read from the site navigation at
		// runtime (provider_shise.go); validity is the segment
		// shape or a provisional seed main id, never a
		// hardcoded segment list.
		return validShiseCategory(category)
	}
	if canonicalProviderSource(source) == sourceAV123 {
		// Legacy ids stay valid only as input to normalization;
		// they are not menu categories and fetch maps them to 全部.
		category = normalizeAV123Category(category)
		if category == "" {
			return true
		}
	}
	// Legacy sex8zy zone ids stay valid only as input
	// to normalization; fetch maps them to the real type ids.
	switch canonicalProviderSource(source) {
	case source7MMTV:
		category = normalize7MMTVCategory(category)
	case sourceSex8zy:
		category = normalizeSex8zyCategory(category)
	case sourceXMOREX:
		category = normalizeXMOREXCategory(category)
	}
	for _, item := range newSourceCategories(source) {
		if item.ID == category {
			return true
		}
	}
	return false
}

var (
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
	// MacCMS numeric vod ids (sex8zy).
	macCMSIDPattern = regexp.MustCompile(`^[0-9]{1,12}$`)
	// 5lxtv work slug in /videos/<slug> (detail episodes only;
	// catalog/playback stay in the verified WebView).
	lxtvIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,159}$`)
)

func validNewSourceID(source, id string) bool {
	switch canonicalProviderSource(source) {
	case sourceAV123:
		return av123IDPattern.MatchString(id)
	case source7MMTV:
		return sevenMMIDPattern.MatchString(id)
	case sourceRou:
		return rouIDPattern.MatchString(id)
	case sourceXMOREX:
		return xmorexIDPattern.MatchString(id)
	case sourceSex8zy:
		return macCMSIDPattern.MatchString(id)
	case sourceShise:
		return shiseIDPattern.MatchString(id)
	case source5lxtv:
		return lxtvIDPattern.MatchString(id)
	}
	return false
}

func newSourceDetailURL(source, id string) string {
	if !validNewSourceID(source, id) {
		return ""
	}
	switch canonicalProviderSource(source) {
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
	case sourceShise:
		return shiseBaseURL + "/video/id-" + id + ".html"
	case source5lxtv:
		return lxtvBaseURL + "/videos/" + id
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
// carries the HLS address (sex8zy old-style vodplay).
func macCMSPlayURL(source, id string) string {
	if !macCMSIDPattern.MatchString(id) {
		return ""
	}
	switch canonicalProviderSource(source) {
	case sourceSex8zy:
		return sex8zyBaseURLs[0] + "/index.php/vodplay/" + id + "-1-1.html"
	}
	return ""
}

// newSourceMirrors lists failover bases for sources with mirrors.
func newSourceMirrors(source string) []string {
	switch canonicalProviderSource(source) {
	case sourceSex8zy:
		return sex8zyBaseURLs
	}
	return nil
}

// fetchNewSourceText fetches a page with the adult browser UA. Mirror
// bases (sex8zy) are tried in order so a dead mirror fails
// over automatically.
func (d *Downloader) fetchNewSourceText(ctx context.Context, source, address, referer string) (string, string, error) {
	ctx = context.WithValue(ctx, providerTextUserAgentKey{}, adultUserAgent)
	if mirrors := newSourceMirrors(source); len(mirrors) > 0 {
		// Health-ordered like chaoliu/黃果AI: a slow-but-successful
		// first mirror must not pin every page behind it, and one
		// bounded attempt per mirror (not retries x 12s on the
		// first) keeps failover real-time (Chen 2026-12-30).
		ordered := d.orderProviderEndpoints(source, "site", mirrors)
		var lastErr error
		for _, base := range ordered {
			candidate := address
			for _, other := range mirrors {
				candidate = strings.Replace(candidate, other, base, 1)
			}
			attemptCtx := context.WithValue(ctx, providerTextAttemptsKey{}, 1)
			attemptCtx = context.WithValue(attemptCtx, providerTextTimeoutKey{}, 6*time.Second)
			started := time.Now()
			body, err := d.fetchProviderText(attemptCtx, candidate, base+"/")
			d.recordProviderEndpoint(source, "site", base, time.Since(started), err)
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

// av123CatalogURL maps a category id to the official listing URL:
// 全部 is /tw/all （全部作品）, the rest are /tw/<slug> (12
// cards/page, ?page= paging; shapes verified live 2026-12-20).
// Retired 趨勢 windows normalize to 全部 before reaching here.
func av123CatalogURL(category string) string {
	category = normalizeAV123Category(category)
	if category == "" {
		return av123BaseURL + "/tw/all"
	}
	return av123BaseURL + "/tw/" + url.PathEscape(category)
}

// 123AV 業餘/無碼 big categories (Chen 2026-12-20): the site nav
// dropdowns list subcategories (tag listings under /tw/tags/<slug>)
// and the plain /tw/uncensored listing does not contain them all,
// so each big category merges every subcategory listing into one
// catalog. Subcategory paths are read from the site navigation
// when reachable (anchor text = subcategory name, href = its
// listing); the known list below is the fallback and is noted as
// such — slugs siro/luxu/gana/ara are evidenced by the site's tag
// pages (200GANA's tag slug is gana), the rest follow the same
// /tw/tags/<name> shape and await Chen's device confirmation.
type av123Subcategory struct {
	name string   // nav display name
	slug string   // fallback /tw/tags/<slug>
	keys []string // normalized nav-text aliases
}

var av123AmateurSubcategories = []av123Subcategory{
	{"SIRO", "siro", []string{"siro"}},
	{"LUXU", "luxu", []string{"luxu"}},
	{"200GANA", "gana", []string{"200gana", "gana"}},
	{"PRESTIGE", "prestige", []string{"prestige"}},
	{"ORECO", "oreco", []string{"oreco"}},
	{"S-CUTE", "s-cute", []string{"s-cute", "scute"}},
	{"ARA", "ara", []string{"ara"}},
	{"390JAC", "390jac", []string{"390jac"}},
}

var av123UncensoredSubcategories = []av123Subcategory{
	{"FC2", "fc2", []string{"fc2"}},
	{"HEYZO", "heyzo", []string{"heyzo"}},
	{"1pondo", "1pondo", []string{"1pondo"}},
	{"Caribbeancom", "caribbeancom", []string{"caribbeancom"}},
	{"10musume", "10musume", []string{"10musume"}},
	{"Pacopacomama", "pacopacomama", []string{"pacopacomama"}},
	{"Tokyo Hot", "tokyohot", []string{"tokyohot", "tokyo-hot"}},
	{"XXX-AV", "xxx-av", []string{"xxx-av", "xxxav"}},
}

func av123Subcategories(category string) []av123Subcategory {
	switch category {
	case "amateur":
		return av123AmateurSubcategories
	case "uncensored":
		return av123UncensoredSubcategories
	}
	return nil
}

var av123AnchorPattern = regexp.MustCompile(`(?is)<a\b([^>]*)>(.*?)</a>`)
var av123TagStripPattern = regexp.MustCompile(`(?s)<[^>]*>`)

func av123NavKey(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), ""))
}

// parseAV123NavSubcategories extracts subcategory listing paths
// from site navigation HTML: an anchor whose visible text is a
// known subcategory name (or the 業餘/無碼 dropdown header itself)
// contributes its /tw/… listing path. Only same-site listing paths
// are accepted (never /tw/v/ detail pages or external hosts).
func parseAV123NavSubcategories(body string) map[string][]string {
	byKey := map[string]string{} // nav key -> big category
	for _, sub := range av123AmateurSubcategories {
		for _, key := range sub.keys {
			byKey[key] = "amateur"
		}
	}
	for _, sub := range av123UncensoredSubcategories {
		for _, key := range sub.keys {
			byKey[key] = "uncensored"
		}
	}
	found := map[string][]string{}
	seen := map[string]bool{}
	for _, m := range av123AnchorPattern.FindAllStringSubmatch(body, -1) {
		href := strings.TrimSpace(adultAttribute("<a "+m[1]+">", "href"))
		text := av123NavKey(adultClean(av123TagStripPattern.ReplaceAllString(m[2], " ")))
		category, ok := byKey[text]
		if !ok {
			switch text {
			case "業餘":
				category = "amateur"
			case "無碼":
				category = "uncensored"
			default:
				continue
			}
		}
		parsed, err := url.Parse(href)
		if err != nil || (parsed.Host != "" && parsed.Host != "123av.com") ||
			!strings.HasPrefix(parsed.Path, "/tw/") ||
			strings.HasPrefix(parsed.Path, "/tw/v/") ||
			parsed.Path == "/tw" || parsed.Path == "/tw/" {
			continue
		}
		path := parsed.Path
		if seen[category+"|"+path] {
			continue
		}
		seen[category+"|"+path] = true
		found[category] = append(found[category], path)
	}
	return found
}

var (
	av123NavMu      sync.Mutex
	av123NavPaths   map[string][]string
	av123NavFetched time.Time
)

// av123MergedCatalogPaths returns every listing path merged into a
// big category: nav-discovered paths when the navigation could be
// read (cached 30m), otherwise the known subcategory tag paths.
// 無碼 always also merges the plain /tw/uncensored listing so
// titles outside every named subcategory are not lost.
func (d *Downloader) av123MergedCatalogPaths(ctx context.Context, category string) []string {
	subs := av123Subcategories(category)
	if len(subs) == 0 {
		return nil
	}
	av123NavMu.Lock()
	cached, fetched := av123NavPaths, av123NavFetched
	av123NavMu.Unlock()
	if cached == nil || time.Since(fetched) > 30*time.Minute {
		if body, _, err := d.fetchNewSourceText(ctx, sourceAV123,
			av123BaseURL+"/tw", av123BaseURL+"/tw"); err == nil {
			if parsed := parseAV123NavSubcategories(body); len(parsed) > 0 {
				cached = parsed
				av123NavMu.Lock()
				av123NavPaths, av123NavFetched = parsed, time.Now()
				av123NavMu.Unlock()
			}
		}
	}
	paths := append([]string{}, cached[category]...)
	// Nav is authoritative only when it actually lists most
	// subcategories; a partial read (renamed labels, trimmed
	// mobile nav) falls back to the known list per missing name.
	if len(paths) < len(subs)/2 {
		paths = paths[:0]
		for _, sub := range subs {
			paths = append(paths, "/tw/tags/"+sub.slug)
		}
	}
	if category == "uncensored" {
		hasBase := false
		for _, path := range paths {
			if path == "/tw/uncensored" {
				hasBase = true
			}
		}
		if !hasBase {
			paths = append([]string{"/tw/uncensored"}, paths...)
		}
	}
	return paths
}

// mergeAV123CatalogPages interleaves one page from every merged
// listing (round-robin, so no subcategory monopolizes page 1),
// deduplicates by source id, and reports more while any listing
// returned a full page — paging therefore walks every subcategory
// to its end (complete union, duplicates collapsed).
func mergeAV123CatalogPages(pages [][]Drama) ([]Drama, bool) {
	seen := map[string]bool{}
	var items []Drama
	more := false
	longest := 0
	for _, pageItems := range pages {
		if len(pageItems) >= 12 {
			more = true
		}
		if len(pageItems) > longest {
			longest = len(pageItems)
		}
	}
	for index := 0; index < longest; index++ {
		for _, pageItems := range pages {
			if index >= len(pageItems) {
				continue
			}
			item := pageItems[index]
			if seen[item.SourceID] {
				continue
			}
			seen[item.SourceID] = true
			items = append(items, item)
		}
	}
	return items, more
}

// fetchAV123MergedCatalog loads one merged page of 業餘/無碼:
// page N of every subcategory listing in parallel (bounded),
// merged and deduplicated. A single failing subcategory does not
// sink the big category; all failing is a formal error.
func (d *Downloader) fetchAV123MergedCatalog(ctx context.Context, page int, category string) ([]Drama, bool, error) {
	paths := d.av123MergedCatalogPaths(ctx, category)
	if len(paths) == 0 {
		return nil, false, errors.New("123AV 分類目錄條件無效")
	}
	pages := make([][]Drama, len(paths))
	errs := make([]error, len(paths))
	slots := make(chan struct{}, 4)
	var group sync.WaitGroup
	for index, path := range paths {
		group.Add(1)
		go func(index int, path string) {
			defer group.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				errs[index] = ctx.Err()
				return
			}
			address := av123BaseURL + path
			if page > 1 {
				address += "?page=" + strconv.Itoa(page)
			}
			body, _, err := d.fetchNewSourceText(ctx, sourceAV123, address, av123BaseURL+"/tw")
			if err != nil {
				errs[index] = err
				return
			}
			pages[index] = parseNewSourceCards(sourceAV123, body)
		}(index, path)
	}
	group.Wait()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	items, more := mergeAV123CatalogPages(pages)
	if len(items) == 0 {
		for _, err := range errs {
			if err != nil {
				return nil, false, fmt.Errorf("123AV 目錄讀取失敗：%w", err)
			}
		}
		return nil, false, nil
	}
	// A failed subcategory may still have later pages; keep paging
	// so its titles are not silently truncated.
	for _, err := range errs {
		if err != nil {
			more = true
		}
	}
	return items, more, nil
}

func (d *Downloader) fetchNewSourceCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama, bool, error) {
	return d.fetchNewSourceCatalogFiltered(ctx, source, page, category, query, nil)
}

// fetchNewSourceCatalogFiltered additionally applies the 排序與篩選
// subcategory/sort selection (XMOREX/sex8zy Chen 2026-12-21,
// 123AV/rou audit B 2026-12-22). A
// picked subcategory loads its own listing instead of the big
// category's; selections are validated against the panel's own
// options before any URL is built.
func (d *Downloader) fetchNewSourceCatalogFiltered(ctx context.Context, source string, page int, category, query string, filters map[string]string) ([]Drama, bool, error) {
	source = canonicalProviderSource(source)
	if page < 1 || page > 100000 || !validNewSourceCategory(source, category) ||
		!validNewSourceFilters(source, filters) {
		return nil, false, errors.New("進階片源目錄條件無效")
	}
	query = strings.TrimSpace(query)
	var address, referer, altAddress string
	switch source {
	case sourceAV123:
		category = normalizeAV123Category(category)
		if query == "" {
			if _, sub := av123SubcategorySelection(category, filters); sub != "" {
				// 排序與篩選 subcategory （業餘/無碼 dropdowns,
				// audit B 2026-12-22): only that subcategory's
				// own listing, resolved from the site
				// navigation when readable, instead of the
				// merged big-category catalog.
				address = av123BaseURL + d.av123SubcategoryPath(ctx, sub)
				if page > 1 {
					address += "?page=" + strconv.Itoa(page)
				}
				referer = av123BaseURL + "/tw"
				break
			}
		}
		if query == "" && len(av123Subcategories(category)) > 0 {
			// 業餘/無碼 big categories merge their subcategory
			// listings; there is no single complete listing URL.
			return d.fetchAV123MergedCatalog(ctx, page, category)
		}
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
		category = normalize7MMTVCategory(category)
		if category == "" {
			// 全部 aggregates all six categories (Chen
			// 2026-12-21); it no longer aliases 中字AV, which
			// keeps its own chip in the site-nav order.
			return d.fetch7MMTVAllCatalog(ctx, page)
		}
		address = fmt.Sprintf("%s/zh/%s_list/all/%d.html", sevenMMBaseURL, category, page)
		referer = sevenMMBaseURL + "/zh/"
	case sourceRou:
		// Site sort （時間/觀看/點贊， audit B 2026-12-22) rides
		// the same order parameter on the 全部 listing and on
		// each tag listing; search keeps the site default.
		order := rouSortSelection(filters)
		if order == "" {
			order = "createdAt"
		}
		if query != "" {
			address = fmt.Sprintf("%s/search?q=%s&page=%d", rouBaseURL, url.QueryEscape(query), page)
		} else if category != "" {
			address = fmt.Sprintf("%s/t/%s?order=%s&page=%d", rouBaseURL, url.PathEscape(category), order, page)
		} else {
			address = fmt.Sprintf("%s/v?order=%s&page=%d", rouBaseURL, order, page)
		}
		referer = rouBaseURL + "/home"
	case sourceXMOREX:
		category = normalizeXMOREXCategory(category)
		if query != "" {
			address = fmt.Sprintf("%s/search/videos/%s?page=%d", xmorexBaseURL, url.PathEscape(query), page)
		} else if sub := xmorexSubcategorySelection(category, filters); sub != "" {
			// 排序與篩選 subcategory （素人/無碼 dropdowns, Chen
			// 2026-12-21): its own listing, resolved from the
			// site navigation when readable.
			address = fmt.Sprintf("%s%s?page=%d", xmorexBaseURL,
				d.xmorexSubcategoryPath(ctx, sub), page)
		} else if category == "recent" {
			// 最近更新： the /videos/japanese listing in its
			// default 最近更新 sort — the homepage 最近更新
			// section's 更多 target.
			address = fmt.Sprintf("%s/videos/japanese?page=%d", xmorexBaseURL, page)
		} else {
			address = fmt.Sprintf("%s/videos/%s?page=%d", xmorexBaseURL, url.PathEscape(category), page)
		}
		if sort := xmorexSortSelection(filters); sort != "" && query == "" {
			// Site sort tabs （最近更新 default / 正在觀看 o=bw /
			// 最多觀看 o=mv / 最受歡迎 o=tf / 最長 o=lg, verified
			// 2026-12-21) belong to 排序與篩選, never chips.
			address += "&o=" + sort
		}
		referer = xmorexBaseURL + "/"
	case sourceSex8zy:
		// MacCMS old-style shapes, verified live 2026-12-20:
		// category /index.php/vodtype/{id}.html paging to
		// vodtype/{id}-{page}.html (40/page), search
		// vodsearch.html?wd= (40/page). The alternate shapes are
		// tried once when the primary fetch fails or parses empty.
		// 全部 (empty category) aggregates all five zones.
		category = normalizeSex8zyCategory(category)
		if query == "" {
			if sub := sex8zySubcategorySelection(category, filters); sub != "" {
				// 排序與篩選 subcategory (Chen 2026-12-21): load
				// that subcategory's own MacCMS type listing
				// instead of the whole zone / 全部 aggregate.
				category = sub
			}
		}
		if query == "" && category == "" {
			return d.fetchMacCMSAllCatalog(ctx, source, page)
		}
		if query != "" {
			address = fmt.Sprintf("%s/index.php/vodsearch.html?wd=%s&page=%d", sex8zyBaseURLs[0], url.QueryEscape(query), page)
			altAddress = fmt.Sprintf("%s/index.php/vod/search/wd/%s/page/%d.html", sex8zyBaseURLs[0], url.PathEscape(query), page)
		} else {
			if page > 1 {
				address = fmt.Sprintf("%s/index.php/vodtype/%s-%d.html", sex8zyBaseURLs[0], category, page)
				altAddress = fmt.Sprintf("%s/index.php/vodtype/%s.html?page=%d", sex8zyBaseURLs[0], category, page)
			} else {
				address = fmt.Sprintf("%s/index.php/vodtype/%s.html", sex8zyBaseURLs[0], category)
			}
		}
		referer = sex8zyBaseURLs[0] + "/"
	case sourceShise:
		// Six main categories (provider_shise.go): 全部 is
		// the /videos root listing, a chip is its segment
		// listing, a 排序與篩選 subcategory pick loads its own
		// segment listing, and search is the site's keyword
		// listing.
		segment := category
		if cachedShiseMenu().excluded[segment] {
			// A stored AI視頻 selection from an older build
			// downgrades to 全部; the section is not offered.
			segment = ""
		}
		if query == "" {
			// A seed subcategory pick loads its harvested
			// same-name listing; an unharvested path fails
			// formally instead of loading the parent catalog.
			sub, err := d.resolveShiseSubcategory(ctx, segment, filters)
			if err != nil {
				return nil, false, err
			}
			if sub != "" {
				segment = sub
			} else {
				// A provisional seed main chip resolves to its
				// harvested segment or fails formally naming
				// the category; real segments pass through.
				resolved, err := d.resolveShiseMainCategory(ctx, segment)
				if err != nil {
					return nil, false, err
				}
				segment = resolved
			}
		}
		address = shiseCatalogURL(segment, page, query)
		referer = shiseBaseURL + "/"
	default:
		return nil, false, errors.New("不支援的進階片源")
	}
	body, _, err := d.fetchNewSourceText(ctx, source, address, referer)
	var items []Drama
	if err == nil {
		items = parseNewSourceCards(source, body)
		if source == sourceShise && query == "" {
			// The navigation rides on every listing page, so
			// the panel groups restore even when the chips
			// came from the persisted menu. Search pages are
			// skipped: their tag links are not menu order.
			harvestShiseSubcategories(body, category)
		}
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
	if len(items) == 0 && page == 1 && query == "" {
		// An empty first catalog page is a failure, not a complete
		// empty catalog: returning it as success let the runtime
		// cache/report it as 「片源尚未提供劇集」 with no cause
		// (rou SPA relaunch, 2026-12-20). A formal error is never
		// cached as a complete catalog. Empty search results and
		// empty later pages stay legitimate empty results.
		return nil, false, newSourceEmptyCatalogError(source, body)
	}
	// Poster-parse diagnostic (counts + image hosts only, never a
	// full URL): separates "no poster address harvested" from
	// "poster host rejected the download" (cover_failed) in the
	// log Chen sends back (XMOREX blank posters, 2026-12-21).
	if len(items) > 0 {
		withCover := 0
		hosts := map[string]bool{}
		for _, item := range items {
			if cover, ok := item.Cover.(string); ok && cover != "" {
				withCover++
				if parsed, err := url.Parse(cover); err == nil {
					hosts[strings.ToLower(parsed.Hostname())] = true
				}
			}
		}
		hostList := make([]string, 0, len(hosts))
		for host := range hosts {
			hostList = append(hostList, host)
		}
		sort.Strings(hostList)
		message := fmt.Sprintf("items=%d withCover=%d hosts=%s",
			len(items), withCover, strings.Join(hostList, ","))
		if source == sourceXMOREX {
			// Duplicate-identity discriminator (#2985): after
			// binding, primaries sharing one canonical identity
			// must be zero; dupIdentities>0 means a variant
			// spelling escaped canonicalisation, emptyCover>0
			// with dupIdentities=0 means strict provenance
			// dropped unprovable artwork for detail repair.
			identities := map[string]int{}
			for _, item := range items {
				if cover, ok := item.Cover.(string); ok && cover != "" {
					identities[xmorexCoverIdentity(cover)]++
				}
				for _, candidate := range item.CoverCandidates {
					identities["cand:"+xmorexCoverIdentity(candidate)]++
				}
			}
			dupPrimaries, maxShared := 0, 0
			for identity, count := range identities {
				if strings.HasPrefix(identity, "cand:") {
					continue
				}
				if count > 1 {
					dupPrimaries++
				}
				if count > maxShared {
					maxShared = count
				}
			}
			message += fmt.Sprintf(
				" category=%s page=%d emptyCover=%d dupIdentities=%d maxShared=%d",
				category, page, len(items)-withCover, dupPrimaries, maxShared)
		}
		d.recordDiagnostic(diagnosticEvent{
			Level: "info", Event: "catalog.covers", Source: source,
			Message: message,
		})
	}
	more := len(items) >= 20
	switch {
	case source == sourceRou:
		more = len(items) >= 26
	case source == sourceAV123:
		more = len(items) >= 12
	case source == sourceSex8zy:
		more = len(items) >= 40
	case source == sourceShise:
		more = shiseHasMore(body, len(items))
	case source == sourceXMOREX:
		// Listing pages carry 12 cards (verified 2026-12-21:
		// /videos/japanese, /uncensored, /amateur all 12/page,
		// page 2 distinct). Count alone must not end paging:
		// one dropped/ad-replaced card made 11 < 12 and the
		// catalog read as quantity-incomplete with no 載入更多
		// (Chen 2026-12-21). The site's own pagination links
		// decide when present; count is only the fallback.
		more = xmorexHasMore(body, page, len(items))
	}
	return items, more, nil
}

// newSourceEmptyCatalogError distinguishes why a first catalog
// page parsed to zero items, in Taiwan wording, so the user sees
// the real cause instead of a generic empty-library message.
func newSourceEmptyCatalogError(source, body string) error {
	name := newSourceName(source)
	lower := strings.ToLower(body)
	switch {
	case strings.Contains(lower, "_cf_chl_opt") ||
		strings.Contains(lower, "just a moment") ||
		strings.Contains(lower, "captcha") ||
		strings.Contains(body, "人機驗證") || strings.Contains(body, "人机验证"):
		return fmt.Errorf("%s 要求瀏覽器驗證，目前無法載入目錄，請稍後重新整理", name)
	case len(body) < 2048:
		return fmt.Errorf("%s 目前沒有回傳目錄內容，請稍後重新整理", name)
	default:
		return fmt.Errorf("%s 目錄格式可能已變更，暫時無法解析，請稍後重新整理", name)
	}
}

// fetchMacCMSAllCatalog is the 全部 catalog for sex8zy: page N
// of every zone merged round-robin and deduplicated, so
// 全部 is the complete union and paging walks every category to
// its end. One failing category does not sink 全部； all failing
// (or all empty) is a formal error, never a cached empty catalog.
func (d *Downloader) fetchMacCMSAllCatalog(ctx context.Context, source string, page int) ([]Drama, bool, error) {
	categories := newSourceCategories(source)
	pages := make([][]Drama, len(categories))
	errs := make([]error, len(categories))
	var group sync.WaitGroup
	for index, category := range categories {
		group.Add(1)
		go func(index int, categoryID string) {
			defer group.Done()
			items, _, err := d.fetchNewSourceCatalog(ctx, source, page, categoryID, "")
			pages[index], errs[index] = items, err
		}(index, category.ID)
	}
	group.Wait()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	items, _ := mergeAV123CatalogPages(pages)
	more := false
	for _, pageItems := range pages {
		if len(pageItems) >= 40 {
			more = true
		}
	}
	if len(items) == 0 {
		for _, err := range errs {
			if err != nil {
				return nil, false, err
			}
		}
		if page > 1 {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("%s 目前沒有可顯示的作品，請稍後重新整理", newSourceName(source))
	}
	// A failed category may still have later pages; keep paging so
	// its titles are not silently truncated.
	for _, err := range errs {
		if err != nil {
			more = true
		}
	}
	return items, more, nil
}

// fetch7MMTVAllCatalog is the 全部 catalog: page N of every one of
// the six categories merged round-robin and deduplicated, so 全部
// is the complete union and 中字AV keeps its own chip (Chen
// 2026-12-21). One failing category does not sink 全部； all
// failing (or all empty on page 1) is a formal error, never a
// cached empty catalog.
func (d *Downloader) fetch7MMTVAllCatalog(ctx context.Context, page int) ([]Drama, bool, error) {
	categories := newSourceCategories(source7MMTV)
	pages := make([][]Drama, len(categories))
	errs := make([]error, len(categories))
	var group sync.WaitGroup
	for index, category := range categories {
		group.Add(1)
		go func(index int, categoryID string) {
			defer group.Done()
			items, _, err := d.fetchNewSourceCatalog(ctx, source7MMTV, page, categoryID, "")
			pages[index], errs[index] = items, err
		}(index, category.ID)
	}
	group.Wait()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	items, _ := mergeAV123CatalogPages(pages)
	more := false
	for _, pageItems := range pages {
		if len(pageItems) >= 20 {
			more = true
		}
	}
	if len(items) == 0 {
		for _, err := range errs {
			if err != nil {
				return nil, false, err
			}
		}
		if page > 1 {
			return nil, false, nil
		}
		return nil, false, errors.New("7MMTV 目前沒有可顯示的作品，請稍後重新整理")
	}
	for _, err := range errs {
		if err != nil {
			more = true
		}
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
	// Underscore ids (1pondo-121926_001, pacopacomama-121526_100)
	// are common on 無碼 listings; excluding "_" dropped those
	// cards entirely and made the 無碼 catalog look incomplete.
	av123CardPattern = regexp.MustCompile(`(?is)<a[^>]+class="card__cover"[^>]+href="/tw/v/([a-z0-9_-]+)"[^>]*>(.*?)</a>`)
	rouCardPattern   = regexp.MustCompile(`(?is)<a href="/v/([a-z0-9]+)"[^>]*>\s*<div[^>]*>\s*<img src="([^"]+)" alt="([^"]*)"`)
	// rou relaunched as a SPA (TanStack SSR, verified live
	// 2026-12-20): listing pages carry no card HTML at all, the
	// videos live in the embedded $R stream as JS objects.
	// Catalog/detail shape: {id:"…",vid:null,name:"…",tags:…,
	// duration:…,coverImageUrl:"…"}; search shape is alphabetical:
	// {createdAt:…,duration:…,groupId:"…",id:"…",isEpisode:!1,
	// likeCount:…,name:"…",…,coverImageUrl:"…"}. The cover is the
	// first coverImageUrl after the name within the same object.
	rouEmbeddedPattern       = regexp.MustCompile(`\{id:"([a-z0-9]{10,40})",vid:(?:null|"[^"]*"),name:"((?:[^"\\]|\\.)*)"`)
	rouSearchEmbeddedPattern = regexp.MustCompile(`duration:([0-9]+(?:\.[0-9]+)?),groupId:"[a-z0-9]+",id:"([a-z0-9]{10,40})",isEpisode:!(?:0|1),likeCount:[0-9]+,name:"((?:[^"\\]|\\.)*)"`)
	rouCoverPattern          = regexp.MustCompile(`coverImageUrl:"([^"]+)"`)
	rouDurationPattern       = regexp.MustCompile(`duration:([0-9]+(?:\.[0-9]+)?)`)
	sevenMMCardPat           = regexp.MustCompile(`(?is)<a[^>]+href="https://7mmtv\.sx/zh/([a-z-]+_content/[0-9]+/[A-Za-z0-9._-]+)\.html"[^>]*>\s*<img[^>]+(?:data-src|src)='([^']+)'[^>]*alt='([^']*)'`)
	// XMOREX cards link /video/<20 hex> (absolute or relative) with
	// an img.xmorex.com poster; parsed generically from anchors.
	xmorexCardPattern = regexp.MustCompile(`(?is)<a\b[^>]*href=["'](?:https?:)?//(?:tw\.|www\.)?xmorex\.com/video/([0-9a-fA-F]{20})(?:[./][^"']*)?["'][^>]*>|<a\b[^>]*href=["']/video/([0-9a-fA-F]{20})(?:[./][^"']*)?["'][^>]*>`)
	// MacCMS detail links: sex8zy old-style voddetail/{id}.html
	// (the vod/detail/id and vod/play/id alternatives are the
	// generic MacCMS v10 shapes other templates use).
	macCMSCardPattern = regexp.MustCompile(`(?is)<a\b[^>]*href=["'][^"']*?(?:voddetail/|vod/detail/id/|vod/play/id/)([0-9]{1,12})(?:\.html|/|\?|["'])`)
)

// newSourceCardCover picks the first usable poster from a card
// chunk (lazy-load attributes before src), resolved against the
// site base. XMOREX posters were all invisible on Chen's device
// (2026-12-21) while titles loaded: the old scan only read
// img data-original/data-src/data-lazy-src/data-echo/src, so a
// poster carried only in srcset, a <picture><source>, a video
// poster attribute, a data-poster/data-cover attribute, or a CSS
// background-image was dropped and the card stayed blank. All of
// those shapes are read now, placeholder/logo artwork still
// excluded, and the shared adult image scorer is the fallback.
func newSourceCardCover(anchorTag, chunk, base string) string {
	covers := newSourceCardCovers(anchorTag, chunk, base)
	if len(covers) == 0 {
		return ""
	}
	return covers[0]
}

var newSourceScriptImagePattern = regexp.MustCompile(
	`(?i)(?:https?:)?//[^\s"'<>()\\]+\.(?:jpg|jpeg|png|webp|avif)(?:\?[^\s"'<>()\\]*)?`,
)

// newSourceCardCovers collects every usable poster address in a
// card chunk in priority order, deduplicated: the first is the
// card cover, the rest ride along as cover candidates so the
// shared cover loader can fall through when the first address is
// hotlink-rejected (XMOREX/GetAV/huaduys blank posters,
// 2026-12-21 — a single harvested address was a single point of
// failure). Script/JSON-embedded image addresses (escaped-slash
// form included) are scanned last, before the scored fallback.
func newSourceCardCovers(anchorTag, chunk, base string) []string {
	var covers []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") ||
			providerCoverLooksLikePlaceholder(raw) {
			return
		}
		if cover := adultSafeImageURL(base, raw); cover != "" && !seen[cover] {
			seen[cover] = true
			covers = append(covers, cover)
		}
	}
	// MacCMS stui thumbs carry the poster in the anchor's own
	// data-original; other templates use an inner img.
	for _, attribute := range []string{
		"data-original", "data-src", "data-poster", "data-cover",
		"data-thumb", "data-image", "data-lazy-src", "data-lazy",
	} {
		add(adultAttribute(anchorTag, attribute))
	}
	add(newSourceStyleCover(anchorTag))
	// img and picture>source tags, lazy attributes and srcset
	// entries before src.
	for _, tag := range newSourceImageTagPattern.FindAllString(chunk, -1) {
		for _, attribute := range []string{
			"data-original", "data-src", "data-lazy-src", "data-lazyload",
			"data-lazy", "data-echo", "data-poster", "data-cover",
			"data-thumb", "data-image", "poster",
		} {
			add(adultAttribute(tag, attribute))
		}
		for _, attribute := range []string{"data-srcset", "srcset"} {
			for _, candidate := range adultImageSrcsetCandidates(adultAttribute(tag, attribute)) {
				add(candidate)
			}
		}
		add(adultAttribute(tag, "src"))
		add(newSourceStyleCover(tag))
	}
	// Poster attributes / CSS backgrounds on non-img elements in
	// the card (thumb divs).
	for _, attribute := range []string{"data-poster", "data-cover", "data-thumb", "data-background-image", "data-bg", "data-original", "data-src"} {
		for _, m := range regexp.MustCompile(`(?is)\b`+attribute+`\s*=\s*["']([^"']+)["']`).FindAllStringSubmatch(chunk, -1) {
			if len(m) > 1 {
				add(m[1])
			}
		}
	}
	for _, m := range adultCSSImagePattern.FindAllStringSubmatch(chunk, -1) {
		if len(m) > 1 {
			add(strings.Trim(strings.TrimSpace(m[1]), `\"'`))
		}
	}
	// Image addresses embedded in script/JSON text of the card
	// (player/thumb config), escaped slashes unescaped first.
	flat := strings.NewReplacer(`\/`, "/", `\u002f`, "/", `\u002F`, "/").Replace(chunk)
	for _, candidate := range newSourceScriptImagePattern.FindAllString(flat, -1) {
		add(candidate)
	}
	for _, candidate := range adultImageCandidates(chunk, base, "") {
		add(candidate)
	}
	if len(covers) > 8 {
		covers = covers[:8]
	}
	return covers
}

var newSourceImageTagPattern = regexp.MustCompile(`(?is)<(?:img|source|video)\b[^>]*>`)

// newSourceStyleCover extracts a CSS background-image url() from a
// tag's style attribute.
func newSourceStyleCover(tag string) string {
	style := adultAttribute(tag, "style")
	if style == "" {
		return ""
	}
	if m := adultCSSImagePattern.FindStringSubmatch(style); len(m) > 1 {
		return strings.Trim(strings.TrimSpace(m[1]), `\"'`)
	}
	return ""
}

// newSourceCardChunk bounds a card's markup at the next card's
// anchor (or 2500 bytes), so poster/title scans can never steal a
// neighbouring card's artwork while still covering templates
// whose img sits well after the anchor opens.
func newSourceCardChunk(body string, matches [][]int, index int) string {
	start := matches[index][0]
	end := min(len(body), start+2500)
	if index+1 < len(matches) && matches[index+1][0] > start && matches[index+1][0] < end {
		end = matches[index+1][0]
	}
	return body[start:end]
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

type rouEmbeddedCard struct {
	id, title, cover, remark string
}

// unescapeJSString undoes JS string escapes in the rou SSR stream
// (\uXXXX, \", \\, \/); unparseable input returns as-is.
func unescapeJSString(value string) string {
	value = strings.ReplaceAll(value, `\/`, "/")
	if unquoted, err := strconv.Unquote(`"` + value + `"`); err == nil {
		return unquoted
	}
	return value
}

func rouDurationRemark(seconds string) string {
	value, err := strconv.ParseFloat(seconds, 64)
	if err != nil || value <= 0 {
		return ""
	}
	total := int(value)
	if total >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", total/3600, total%3600/60, total%60)
	}
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

// parseRouEmbeddedCards reads the videos embedded in rou's SSR
// stream (catalog, category, search and detail related lists all
// use it). The cover/duration are read from the same object: the
// first coverImageUrl after the name, bounded so a following
// video's fields can never be attributed to this one.
func parseRouEmbeddedCards(body string) []rouEmbeddedCard {
	var cards []rouEmbeddedCard
	seen := map[string]bool{}
	appendCard := func(id, rawTitle, remark string, from int) {
		if seen[id] || !rouIDPattern.MatchString(id) {
			return
		}
		seen[id] = true
		cover := ""
		if m := rouCoverPattern.FindStringSubmatch(body[from:min(len(body), from+1600)]); len(m) > 1 {
			cover = unescapeJSString(m[1])
		}
		cards = append(cards, rouEmbeddedCard{
			id: id, title: unescapeJSString(rawTitle),
			cover: cover, remark: remark,
		})
	}
	for _, m := range rouEmbeddedPattern.FindAllStringSubmatchIndex(body, -1) {
		remark := ""
		if dm := rouDurationPattern.FindStringSubmatch(body[m[1]:min(len(body), m[1]+800)]); len(dm) > 1 {
			remark = rouDurationRemark(dm[1])
		}
		appendCard(body[m[2]:m[3]], body[m[4]:m[5]], remark, m[1])
	}
	for _, m := range rouSearchEmbeddedPattern.FindAllStringSubmatchIndex(body, -1) {
		appendCard(body[m[4]:m[5]], body[m[6]:m[7]],
			rouDurationRemark(body[m[2]:m[3]]), m[1])
	}
	return cards
}

func parseNewSourceCards(source, body string) []Drama {
	source = canonicalProviderSource(source)
	var items []Drama
	seen := map[string]int{}
	// addWithCovers keeps every harvested poster address: the
	// first is the cover, the rest are candidates the cover
	// loader falls through to on a hotlink rejection. A card
	// usually links twice (poster anchor + title anchor); the
	// second occurrence merges its poster addresses/title into
	// the first instead of being discarded — the poster markup
	// often sits beside only one of the two anchors.
	addWithCovers := func(id, title string, covers []string, remark string) {
		if !validNewSourceID(source, id) {
			return
		}
		// A site logo / loading placeholder is not a poster: keep
		// it out entirely so repair can fill the cover, never
		// cache the logo as artwork (123AV, Chen 2026-12-20).
		var usable []string
		for _, cover := range covers {
			if cover != "" && !providerCoverLooksLikePlaceholder(cover) {
				usable = append(usable, cover)
			}
		}
		if index, duplicate := seen[id]; duplicate {
			item := &items[index]
			merged := []string{}
			if existing, ok := item.Cover.(string); ok && existing != "" {
				merged = append(merged, existing)
			}
			merged = append(merged, item.CoverCandidates...)
			for _, cover := range usable {
				found := false
				for _, have := range merged {
					if have == cover {
						found = true
						break
					}
				}
				if !found {
					merged = append(merged, cover)
				}
			}
			if len(merged) > 0 {
				item.Cover = merged[0]
				item.CoverURL = merged[0]
				item.CoverCandidates = nativeCoverBackupAddresses(merged)
			}
			if cleaned := adultClean(title); cleaned != "" &&
				(item.Title == id || item.Title == "") {
				item.Title = truncate(cleaned, 512)
				item.Name = truncate(cleaned, 512)
			}
			return
		}
		seen[id] = len(items)
		cover := ""
		var candidates []string
		if len(usable) > 0 {
			cover = usable[0]
			candidates = nativeCoverBackupAddresses(usable)
		}
		title = adultClean(title)
		if title == "" {
			title = id
		}
		items = append(items, Drama{
			ID: providerDramaID(source, id), Source: source, SourceID: id,
			Title: truncate(title, 512), Name: truncate(title, 512),
			Cover: cover, CoverURL: cover, CoverCandidates: candidates,
			ChannelName: newSourceName(source), CategoryName: newSourceName(source),
			Remark: truncate(remark, 64), TotalEpisode: 1, EpisodeCount: 1,
		})
	}
	add := func(id, title, cover, remark string) {
		addWithCovers(id, title, []string{cover}, remark)
	}
	// XMOREX poster provenance: identities harvested inside a
	// work's own anchor element, which outrank chunk-fallback
	// harvests when two cards claim one poster identity.
	xmorexBound := map[string]map[string]bool{}
	switch source {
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
		for _, card := range parseRouEmbeddedCards(body) {
			add(card.id, card.title, card.cover, card.remark)
		}
		// Pre-SPA card HTML, kept as a fallback shape.
		for _, m := range rouCardPattern.FindAllStringSubmatch(body, -1) {
			add(m[1], m[3], m[2], "")
		}
	case sourceXMOREX:
		// Recommendation rails (You May Also Like / Today's
		// Popular / 相關影片…) are not catalog rows: their cards
		// polluted the grid and, when a rail repeated a grid
		// work, merged a second poster variant into that card
		// （無碼海報重複， Chen 2026-12-22). Sections are cut by
		// heading structure only — no guessed class names —
		// and the cut is abandoned when it would swallow the
		// grid itself (see xmorexCatalogBody).
		body = xmorexCatalogBody(body)
		matches := xmorexCardPattern.FindAllStringSubmatchIndex(body, -1)
		covered := map[string]bool{}
		for index, m := range matches {
			chunk := newSourceCardChunk(body, matches, index)
			rawID := ""
			if m[2] >= 0 {
				rawID = body[m[2]:m[3]]
			} else if len(m) > 5 && m[4] >= 0 {
				rawID = body[m[4]:m[5]]
			}
			id := strings.ToLower(rawID)
			anchorTag := newSourceAnchorTag(body, m[0])
			// Harvest inside the anchor element first: the
			// chunk runs to the next card's anchor, so a title
			// anchor's chunk reaches into the following card's
			// pre-anchor markup and steals its poster as a
			// fallback candidate. The wider chunk is only a
			// fallback for templates whose img sits outside
			// the anchor, and a repeat anchor (poster + title)
			// never re-harvests once the work has a cover.
			inner := chunk
			if end := strings.Index(strings.ToLower(chunk), "</a>"); end >= 0 {
				inner = chunk[:end+len("</a>")]
			}
			// Strict per-card provenance （寧缺勿錯圖， Chen
			// #2985 still mismatched/duplicated): only artwork
			// inside this work's own anchor element may become
			// its poster. The old chunk fallback harvested from
			// the anchor to the next card's anchor, so a template
			// whose img sits outside (before) the anchor stole
			// the NEXT card's pre-anchor img — every such card
			// shifted one poster, identities stayed unique, and
			// identity binding could not see it. A card with no
			// inside-anchor artwork stays empty for detail-page
			// repair (og:image bound to the work) / placeholder,
			// never a neighbour's poster. Title likewise comes
			// from the anchor element only: the chunk title scan
			// could pick the next card's heading when it precedes
			// its anchor, mismatching title against poster.
			var covers []string
			if !covered[id] {
				covers = xmorexCatalogCovers(
					newSourceCardCovers(anchorTag, inner, xmorexBaseURL+"/"))
				if len(covers) > 0 {
					covered[id] = true
					bound := xmorexBound[id]
					if bound == nil {
						bound = map[string]bool{}
						xmorexBound[id] = bound
					}
					for _, cover := range covers {
						bound[xmorexCoverIdentity(cover)] = true
					}
				}
			}
			title := newSourceCardTitle(anchorTag, inner)
			if title == "" {
				// Title-anchor text itself (no title attribute /
				// alt / heading): the anchor's own text is bound
				// to this work; duration/badge text is not a title.
				if text := adultClean(inner); text != "" &&
					!xmorexDurationTextPattern.MatchString(text) {
					title = text
				}
			}
			addWithCovers(id, title, covers, "")
		}
	case sourceShise:
		for _, card := range parseShiseCards(body) {
			addWithCovers(card.id, card.title, card.covers, card.remark)
		}
	case sourceSex8zy:
		// MacCMS list cards; a card without a list poster keeps an
		// empty cover and the shared cover-repair path fills it
		// from the detail page (app_cover_metadata.go).
		base := sex8zyBaseURLs[0]
		matches := macCMSCardPattern.FindAllStringSubmatchIndex(body, -1)
		for index, m := range matches {
			chunk := newSourceCardChunk(body, matches, index)
			remark := ""
			if rm := regexp.MustCompile(`(?is)class=["'][^"']*(?:pic-text|remark|note)[^"']*["'][^>]*>([^<]+)<`).FindStringSubmatch(chunk); len(rm) > 1 {
				remark = adultClean(rm[1])
			}
			anchorTag := newSourceAnchorTag(body, m[0])
			addWithCovers(body[m[2]:m[3]], newSourceCardTitle(anchorTag, chunk),
				newSourceCardCovers(anchorTag, chunk, base+"/"), remark)
		}
	}
	if source == sourceXMOREX {
		items = xmorexBindCovers(items, xmorexBound)
	}
	return items
}

var xmorexPageLinkPattern = regexp.MustCompile(`(?i)[?&]page=(\d+)`)

// xmorexHasMore: the listing's own pagination (largest ?page=N
// link) is authoritative; without pagination markup a full
// 12-card page means more, and a short page is the end.
func xmorexHasMore(body string, page, itemCount int) bool {
	maxPage := 0
	for _, m := range xmorexPageLinkPattern.FindAllStringSubmatch(body, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n > maxPage {
			maxPage = n
		}
	}
	if maxPage > 0 {
		return page < maxPage
	}
	return itemCount >= 12
}

var xmorexThumbPattern = regexp.MustCompile(`(?i)/media/videos/tmb[0-9]*/[0-9]+/[^/?#]+\.(?:jpg|jpeg|png|webp|avif)(?:[?#]|$)`)

var (
	// Thumbnail-directory shapes: tmbN/<id>/, thumb(s)/<id>/,
	// preview(s)/<id>/, poster(s)/<id>/ and the tmb-less
	// media/videos/<id>/ variant are one artwork per numeric id,
	// whatever host shard, resize prefix, filename or extension
	// spells it.
	xmorexThumbIDPattern      = regexp.MustCompile(`(?i)/(?:tmb[0-9]*|thumbs?|thumbnails?|previews?|posters?|covers?)/([0-9]+)/[^/?#]+\.(?:jpg|jpeg|png|webp|avif)(?:[?#]|$)`)
	xmorexMediaVideoIDPattern = regexp.MustCompile(`(?i)/media/videos/([0-9]+)/[^/?#]+\.(?:jpg|jpeg|png|webp|avif)(?:[?#]|$)`)
	// Filename-carried thumb id: thumb_211020.jpg, poster-211020.webp.
	xmorexThumbFilePattern = regexp.MustCompile(`(?i)/(?:tmb|thumb|thumbnail|poster|preview|cover)[-_]?([0-9]+)\.(?:jpg|jpeg|png|webp|avif)(?:[?#]|$)`)
	// Resize/transform path segments in every spelling the image
	// CDN uses: w_330, w330h440, 330x440, fit-in, crop_330x440,
	// q_80, f_webp, thumb_330 (#2986: a variant segment the
	// canonicaliser missed let one ad creative survive as a
	// whole row of primaries under different addresses).
	xmorexResizeSegmentPattern = regexp.MustCompile(`(?i)^(?:[wh]_[0-9]+(?:,?[wh]_[0-9]+)?|[wh][0-9]+(?:[wh][0-9]+)?|[0-9]+x[0-9]+|thumb(?:nail)?[_-]?[0-9]+|resize[_-]?[0-9]+|fit-in|crop(?:[_-][0-9]+(?:x[0-9]+)?)?|q[_-]?[0-9]+|f[_-](?:jpg|jpeg|png|webp|avif)|quality[_-]?[0-9]+)$`)
	// Filename suffixes that only spell a variant of one artwork:
	// size, named size, quality/version stamps and hash stamps.
	xmorexSizeSuffixPattern = regexp.MustCompile(`(?i)(?:[-_](?:\d+x\d+|[wh]\d+|small|medium|large|thumb(?:nail)?|poster|preview|orig(?:inal)?|hd|sd|q\d+|v\d+|[0-9a-f]{8,}))+$`)
	// A path segment that is only a rotating token (uuid / long
	// hex): ad CDNs spell the same creative under a fresh token
	// per card, so the token cannot be part of the identity.
	xmorexTokenSegmentPattern = regexp.MustCompile(`(?i)^(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{20,})$`)
	xmorexDurationTextPattern = regexp.MustCompile(`^[0-9]{1,3}:[0-9]{2}(:[0-9]{2})?$`)
)

// xmorexBoundCovers keeps only provably-bound artwork from an
// inside-anchor harvest: when the site's own thumbnail shape is
// present, every non-thumbnail image in the anchor (ad, avatar,
// badge, lazy-load placeholder) is dropped so it can never become
// the primary or a fallthrough candidate. Without a thumbnail
// shape the inside-anchor images keep their provenance as-is.
func xmorexBoundCovers(covers []string) []string {
	hasThumb := false
	for _, cover := range covers {
		if strings.HasPrefix(xmorexCoverIdentity(cover), "tmb:") {
			hasThumb = true
			break
		}
	}
	if !hasThumb {
		return covers
	}
	kept := covers[:0]
	for _, cover := range covers {
		if strings.HasPrefix(xmorexCoverIdentity(cover), "tmb:") {
			kept = append(kept, cover)
		}
	}
	return kept
}

// xmorexCatalogCovers is the catalog-anchor rule, stricter than
// the detail rule above: only the site's own thumbnail shape
// (tmb identity) may become a card poster. #2986: a whole 無碼
// row showed one ad creative under different FC2 titles — the
// ad/sidebar image sat inside each card anchor while the real
// thumb did not, and xmorexBoundCovers kept the non-thumb image
// whenever no thumb was present in that anchor. A card with no
// thumbnail-shape artwork stays empty for detail og:image
// repair （寧缺勿錯圖）, never an ad/avatar/badge image.
func xmorexCatalogCovers(covers []string) []string {
	var kept []string
	for _, cover := range covers {
		if strings.HasPrefix(xmorexCoverIdentity(cover), "tmb:") {
			kept = append(kept, cover)
		}
	}
	return kept
}

// xmorexCoverIdentity is the canonical poster identity two
// addresses share when they are the same artwork: the site's
// thumbnail number (bucket tmbN, resize prefix, host shard,
// filename, extension and query variants of one thumb are one
// poster), otherwise the address with scheme, query, resize
// segment, size suffix, extension and host-shard digits stripped.
// Exact-string comparison let variant spellings of one poster
// survive as two cards' primaries （無碼海報重複 still on Chen's
// device in #2979/#2985 after the exact-string bind).
func xmorexCoverIdentity(cover string) string {
	cover = strings.TrimSpace(cover)
	for _, pattern := range []*regexp.Regexp{
		xmorexThumbIDPattern, xmorexMediaVideoIDPattern, xmorexThumbFilePattern,
	} {
		if m := pattern.FindStringSubmatch(cover); len(m) > 1 {
			return "tmb:" + m[1]
		}
	}
	parsed, err := url.Parse(cover)
	if err != nil || parsed.Host == "" {
		return strings.ToLower(cover)
	}
	path := parsed.Path
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	segments := []string{}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || xmorexResizeSegmentPattern.MatchString(segment) {
			continue
		}
		if xmorexTokenSegmentPattern.MatchString(segment) {
			continue
		}
		segments = append(segments, segment)
	}
	if len(segments) > 0 {
		last := segments[len(segments)-1]
		if dot := strings.LastIndex(last, "."); dot > 0 {
			last = last[:dot]
		}
		segments[len(segments)-1] = xmorexSizeSuffixPattern.ReplaceAllString(last, "")
	}
	// Host is not part of the identity at all: shards
	// (img1/img2/cdn3) and rotating ad-CDN hosts serve the same
	// artwork under one path, and host-scoped identity let the
	// same creative claim several cards (#2986). Two genuinely
	// different posters sharing one path on different hosts are
	// rejected together instead （寧缺勿錯圖）.
	identity := "/" + strings.ToLower(strings.Join(segments, "/"))
	// Query-named images (optimizer/proxy/site-hosted local
	// covers: one extensionless endpoint path, the image
	// named in the query) are distinct posters per naming
	// value; ignoring the query read a whole GetAV 無碼 grid
	// as one shared creative and rejected every poster. A
	// file-path cover names itself in the path — its query
	// is signing/sizing/tracking only. Signing/sizing/
	// cache-busting parameters are never identity, so
	// variants of one file still collide. Mirrors
	// verificationBindSharedCovers.
	if regexp.MustCompile(`(?i)\.(jpe?g|png|webp|avif|gif)$`).MatchString(path) {
		return identity
	}
	nonNaming := map[string]bool{
		"token": true, "sign": true, "signature": true,
		"expires": true, "expire": true, "exp": true, "auth": true,
		"w": true, "h": true, "width": true, "height": true,
		"q": true, "quality": true, "format": true, "fm": true,
		"fit": true, "crop": true, "auto": true, "dpr": true,
		"resize": true, "t": true, "ts": true, "time": true,
		"timestamp": true, "cb": true, "cache": true,
		"rand": true, "random": true, "v": true, "ver": true,
		"version": true,
	}
	var naming []string
	for name, values := range parsed.Query() {
		lower := strings.ToLower(name)
		if nonNaming[lower] {
			continue
		}
		for _, value := range values {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				naming = append(naming, lower+"="+strings.ToLower(trimmed))
			}
		}
	}
	if len(naming) > 0 {
		sort.Strings(naming)
		identity += "?" + strings.Join(naming, "&")
	}
	return identity
}

// xmorexBindCovers enforces per-card poster identity on one
// listing page （無碼海報重複， Chen 2026-12-21/22). Identity is
// canonical (xmorexCoverIdentity), not the exact address, and
// binding is two-pass: every card's primary claims its identity
// first, then any cover — primary or fallback candidate —
// whose identity another card claimed is dropped, so a stolen
// candidate can never surface as a duplicate when the primary
// load fails, in either harvest direction. A card left with no
// unclaimed cover stays empty for detail repair / placeholder
// rather than showing a neighbour's poster. The site's own tmb
// thumbnail shape outranks any other harvested image.
func xmorexBindCovers(items []Drama, bound map[string]map[string]bool) []Drama {
	lists := make([][]string, len(items))
	for index := range items {
		item := &items[index]
		covers := []string{}
		if cover, ok := item.Cover.(string); ok && cover != "" {
			covers = append(covers, cover)
		}
		covers = append(covers, item.CoverCandidates...)
		sort.SliceStable(covers, func(i, j int) bool {
			return xmorexThumbPattern.MatchString(covers[i]) &&
				!xmorexThumbPattern.MatchString(covers[j])
		})
		seen := map[string]bool{}
		for _, cover := range covers {
			identity := xmorexCoverIdentity(cover)
			if cover == "" || seen[identity] {
				continue
			}
			seen[identity] = true
			lists[index] = append(lists[index], cover)
		}
	}
	// Batch rejection (#2986 整排同一張廣告圖）: an identity that
	// is the primary of two or more distinct cards is shared
	// artwork (ad/sidebar/placeholder bound to many cards), not
	// one card's poster — reject it for every card, including
	// the first, and let each card promote its next cover or
	// stay empty for detail og:image repair. Candidate-only
	// sharing is not batch-rejected: a stolen candidate is
	// pruned in pass 2 while its true owner keeps the poster.
	primaryOwners := map[string]map[string]bool{}
	for index := range items {
		if len(lists[index]) == 0 {
			continue
		}
		identity := xmorexCoverIdentity(lists[index][0])
		owners := primaryOwners[identity]
		if owners == nil {
			owners = map[string]bool{}
			primaryOwners[identity] = owners
		}
		owners[items[index].SourceID] = true
	}
	for index := range items {
		kept := lists[index][:0]
		for _, cover := range lists[index] {
			if len(primaryOwners[xmorexCoverIdentity(cover)]) > 1 {
				continue
			}
			kept = append(kept, cover)
		}
		lists[index] = kept
	}
	// Pass 1: primaries claim identity. A cover harvested
	// inside its own work's anchor (bound) claims before any
	// chunk-fallback harvest, so a card that stole a
	// neighbour's poster into its chunk cannot win that
	// identity by appearing earlier; within each tier the
	// first card wins and a conflicting card promotes its
	// next unclaimed cover or stays empty.
	claimed := map[string]string{}
	primary := make([]string, len(items))
	claim := func(boundOnly bool) {
		for index := range items {
			if primary[index] != "" {
				continue
			}
			for _, cover := range lists[index] {
				identity := xmorexCoverIdentity(cover)
				if boundOnly && !bound[items[index].SourceID][identity] {
					continue
				}
				if owner, taken := claimed[identity]; taken &&
					owner != items[index].SourceID {
					continue
				}
				claimed[identity] = items[index].SourceID
				primary[index] = cover
				break
			}
		}
	}
	claim(true)
	claim(false)
	// Pass 2: candidates claimed by another card's final
	// primary are removed, so the cover loader's fallthrough
	// can only reach artwork no neighbour displays.
	for index := range items {
		item := &items[index]
		if primary[index] == "" {
			item.Cover, item.CoverURL, item.CoverCandidates = "", "", nil
			continue
		}
		usable := []string{primary[index]}
		for _, cover := range lists[index] {
			if cover == primary[index] {
				continue
			}
			if owner, taken := claimed[xmorexCoverIdentity(cover)]; taken &&
				owner != item.SourceID {
				continue
			}
			usable = append(usable, cover)
		}
		item.Cover, item.CoverURL = usable[0], usable[0]
		item.CoverCandidates = nativeCoverBackupAddresses(usable)
	}
	return items
}

var xmorexHeadingPattern = regexp.MustCompile(`(?is)<h[1-6]\b[^>]*>(.*?)</h[1-6]\s*>`)

// Recommendation-rail headings, matched on heading text only.
// Structural evidence (a heading element carrying one of these
// labels) is required before any section is cut; no class name
// is guessed.
var xmorexRecommendationHeadings = []string{
	"you may also like", "today's popular", "todays popular",
	"related videos", "related video", "recommended videos",
	"recommended for you", "popular videos",
	"你可能也喜歡", "您可能也喜歡", "猜你喜歡", "為你推薦",
	"相關影片", "相關視頻", "推薦影片", "推薦視頻",
	"今日熱門", "熱門推薦", "熱門影片", "熱門視頻",
	"最新影片", "最新視頻", "隨機影片", "相關推薦",
	// Ranking rails (5lxtv, Chen #2993): ranking works are
	// other categories' titles and their posters must never
	// enter this catalog/detail repair.
	"熱門排行", "人氣排行", "觀看排行", "排行榜", "排行",
	"popular now", "trending now", "most viewed",
	"ranking", "leaderboard", "top viewed",
}

func xmorexIsRecommendationHeading(text string) bool {
	text = strings.ToLower(adultClean(text))
	for _, label := range xmorexRecommendationHeadings {
		if strings.Contains(text, label) {
			return true
		}
	}
	return false
}

// xmorexStripRecommendationSections removes each recommendation
// rail: from its heading to the next heading of any level (or
// end of body). Content before the first heading and sections
// under other headings are kept, so a rail sitting before the
// grid in DOM order is cut without touching the grid.
func xmorexStripRecommendationSections(body string) string {
	headings := xmorexHeadingPattern.FindAllStringSubmatchIndex(body, -1)
	if len(headings) == 0 {
		return body
	}
	var kept strings.Builder
	cursor := 0
	for index, heading := range headings {
		sectionEnd := len(body)
		if index+1 < len(headings) {
			sectionEnd = headings[index+1][0]
		}
		if !xmorexIsRecommendationHeading(body[heading[2]:heading[3]]) {
			continue
		}
		if heading[0] > cursor {
			kept.WriteString(body[cursor:heading[0]])
		}
		cursor = sectionEnd
	}
	if cursor == 0 {
		return body
	}
	kept.WriteString(body[cursor:])
	return kept.String()
}

// xmorexCatalogBody applies the recommendation cut to a listing
// page, abandoning it when the cut would swallow the grid: a
// rail section running into a heading-less grid would otherwise
// truncate the catalog to the few cards before the rail. A
// full page keeps at least half its cards after a correct cut
// (12 grid cards vs a smaller rail); when in doubt the
// complete catalog wins and poster identity binding still
// prevents duplicate artwork.
var xmorexAsidePattern = regexp.MustCompile(`(?is)<(aside|footer)\b[^>]*>.*?</(aside|footer)\s*>`)

// xmorexStripAsideSections removes sidebar/footer regions by
// HTML structure (aside is a sidebar by definition, not a
// guessed class name): rail cards there carry no heading for
// the heading cut to find, and their posters polluted the grid
// / detail repair. The catalog guard in xmorexCatalogBody still
// abandons the cut if it would swallow the grid.
func xmorexStripAsideSections(body string) string {
	return xmorexAsidePattern.ReplaceAllString(body, "")
}

func xmorexCatalogBody(body string) string {
	stripped := xmorexStripAsideSections(xmorexStripRecommendationSections(body))
	if stripped == body {
		return body
	}
	before := len(xmorexCardPattern.FindAllStringIndex(body, -1))
	after := len(xmorexCardPattern.FindAllStringIndex(stripped, -1))
	if after == 0 || (before >= 12 && after*2 < before) {
		return body
	}
	return stripped
}

// boundDetailCoverCandidates returns only artwork bound to
// the work's own detail page: og:image / twitter:image /
// video poster (from the rail-stripped body). The scored
// whole-page image fallback is never consulted, so ranking/
// related rail posters cannot become this work's cover or
// candidates （寧缺勿錯圖，一卡一圖）.
func boundDetailCoverCandidates(body, coverBody, address string) []string {
	var candidates []string
	for _, key := range []string{"og:image", "twitter:image"} {
		if raw := adultMetaValue(body, key); raw != "" {
			if addr := adultSafeImageURL(address, raw); addr != "" {
				candidates = append(candidates, addr)
			}
		}
	}
	if addr := adultVideoPoster(coverBody, address); addr != "" {
		candidates = append(candidates, addr)
	}
	return nativeUniqueCoverAddresses(candidates...)
}

// xmorexDetailCoverCandidates is the bound rule plus the
// XMOREX thumbnail-shape filter when present.
func xmorexDetailCoverCandidates(body, coverBody, address string) []string {
	return xmorexBoundCovers(boundDetailCoverCandidates(body, coverBody, address))
}

// sex8zyDetailCoverCandidates is the bound rule plus the
// MacCMS detail poster's own thumb anchor: an anchor naming
// this work's voddetail/vodplay id carrying data-original (the
// same shape the catalog card binds by id), or an <img> inside
// such an anchor. The scored whole-page fallback harvested
// rail artwork / an unloadable address, and as a strict
// poster-bound source the fresh detail cover then replaced the
// catalog poster with a placeholder (Chen 2026-12-23: 目錄海報
// 正常，進詳情頁海報消失）. A related-work thumb names a
// different id and never binds （寧缺勿錯圖）.
func sex8zyDetailCoverCandidates(body, address, id string) []string {
	candidates := boundDetailCoverCandidates(body, body, address)
	anchorPattern := regexp.MustCompile(
		`(?is)<a\b([^>]*)>(.*?)</a>`)
	for _, match := range anchorPattern.FindAllStringSubmatch(body, -1) {
		href := adultAttribute("<a "+match[1]+">", "href")
		if !strings.Contains(href, "voddetail/"+id+".html") &&
			!strings.Contains(href, "vodplay/"+id+"-") {
			continue
		}
		for _, attr := range []string{"data-original", "data-src", "data-lazy-src"} {
			if raw := adultAttribute("<a "+match[1]+">", attr); raw != "" {
				if addr := adultSafeImageURL(address, raw); addr != "" {
					candidates = append(candidates, addr)
				}
			}
		}
		if img := regexp.MustCompile(`(?is)<img\b[^>]*>`).FindString(match[2]); img != "" {
			for _, attr := range []string{"data-original", "data-src", "data-lazy-src", "src"} {
				if raw := adultAttribute(img, attr); raw != "" {
					if addr := adultSafeImageURL(address, raw); addr != "" {
						candidates = append(candidates, addr)
					}
					break
				}
			}
		}
	}
	return nativeUniqueCoverAddresses(candidates...)
}

// cleanNewSourceDescription strips site-promo tails from a
// detail description (Chen 2026-12-23 sex8zy: 簡介含「杏吧資源
// 站-永久域名:www.sex8zy.com」): a trailing segment naming a
// resource station / permanent-or-latest domain / official site
// address is advertising, not the work's intro. Only the tail
// segment after a separator is cut, so a real intro mentioning
// such words mid-text survives.
var newSourcePromoTailPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)[\s_\-—|/]+(?:[^\s_\-—|/]{0,16}(?:資源站|资源站|永久域名|最新域名|備用域名|备用域名|官方域名|官方網站|官方网站|官網|官网)[^\n]*)$`),
	regexp.MustCompile(`(?i)[\s_\-—|/]+(?:https?://)?(?:www\.)?[a-z0-9-]+\.(?:com|net|org|tv|cc|me|io|xyz|top|vip)(?:/[^\s]*)?\s*$`),
}

// Site-promo sentences (Chen 2026-12-23 123AV detail: 「在
// 123AV 高畫質線上觀看 JAV 與日本 AV，數千部影片每日更新，
// 無需註冊即可免費觀看。立即開始線上播放。」) are the site's
// meta-description boilerplate, not the work's intro. A
// sentence carrying two or more promo phrases is dropped;
// a real intro sentence survives untouched.
var newSourcePromoPhrases = []string{
	"線上觀看", "在线观看", "每日更新", "無需註冊", "无需注册",
	"免費觀看", "免费观看", "立即開始", "立即开始", "線上播放",
	"在线播放", "高畫質線上", "高清在线", "數千部影片", "数千部影片",
	"永久域名", "最新域名", "資源站", "资源站", "精心挑選",
	"精心挑选", "看到飽", "看到饱", "免費看", "免费看", "免費看到",
	"無限免費", "无限免费", "高畫質影片", "高清视频", "免費影片", "免费视频",
	"免費線上", "免费在线",
}

var newSourcePromoPrefixPattern = regexp.MustCompile(
	`^[^\s，。！？!?]{1,12}(?:社|站|網|网|影視|影视|傳媒|传媒)\s*[-—|]\s*`)

func cleanNewSourceDescription(desc string) string {
	cleaned := strings.TrimSpace(desc)
	// Site-name prefix (Chen 2026-12-23 madou: 簡介「麻豆社-」
	// 前綴）: a leading <site>社/站/網- segment is branding,
	// not the work's intro.
	cleaned = newSourcePromoPrefixPattern.ReplaceAllString(cleaned, "")
	for _, pattern := range newSourcePromoTailPatterns {
		cleaned = strings.TrimSpace(pattern.ReplaceAllString(cleaned, ""))
	}
	if cleaned != "" {
		var kept []string
		for _, sentence := range regexp.MustCompile(`[^。！？!?]+[。！？!?]?`).FindAllString(cleaned, -1) {
			hits := 0
			for _, phrase := range newSourcePromoPhrases {
				if strings.Contains(sentence, phrase) {
					hits++
				}
			}
			if hits < 2 {
				kept = append(kept, sentence)
			}
		}
		cleaned = strings.TrimSpace(strings.Join(kept, ""))
	}
	return strings.Trim(cleaned, " \t\r\n_-—|/")
}

// parse5lxtvEpisodeChapters reads the detail page's own
// episode selector (verified live 2026-12-23: #aio-chips
// anchors title=第N集 href=/videos/<slug>, plus the EPS array
// {n,h} for the same segment). Chen 2026-12-23: H動漫共3集
// card opened a 1-episode detail — the folded episode refs
// never reached the detail repository, and the local detail
// kept a single episode. Chapters bind only when one of them
// is this work's own slug; ranking/related cards (no 第N集
// title in the chips) never become episodes.
//
// Shape tolerance (Chen 2026-12-24, detail still 1 episode):
// EPS entries may reorder fields, quote keys/values with
// single or double quotes (or none), use uppercase field
// names and uppercase/longer slugs; chips anchors may put
// title before href and title episodes 第N集/話/回. An EPS
// segment yielding fewer than 2 episodes or not containing
// this work's slug no longer suppresses the chips — both
// evidences union, binding is judged on the union.
func parse5lxtvEpisodeChapters(body, address, id string) []Chapter {
	byNumber := map[int]string{}
	add := func(number int, rawPath string) {
		if number < 1 || number > 2000 {
			return
		}
		path := strings.TrimSpace(strings.ReplaceAll(rawPath, `\/`, "/"))
		if parsed, err := url.Parse(path); err == nil && parsed.Host != "" {
			path = parsed.Path
		}
		path = strings.TrimSuffix(path, "/")
		slug := strings.TrimPrefix(path, "/videos/")
		if slug == path || !lxtvIDPattern.MatchString(slug) {
			return
		}
		if _, exists := byNumber[number]; !exists {
			byNumber[number] = "/videos/" + slug
		}
	}
	bound := func() bool {
		for _, path := range byNumber {
			if path == "/videos/"+id {
				return true
			}
		}
		return false
	}
	// The EPS array is the selector's own data (exact segment).
	epsPattern := regexp.MustCompile(
		`(?is)\bvar\s+EPS\s*=\s*\[(.*?)\]\s*(?:,|;|</script>)`)
	if match := epsPattern.FindStringSubmatch(body); len(match) > 1 {
		field := func(object, name string) string {
			pattern := regexp.MustCompile(
				`(?i)(?:^|[{,])\s*["']?` + name +
					`["']?\s*:\s*(?:"([^"]*)"|'([^']*)'|([0-9]+))`)
			m := pattern.FindStringSubmatch(object)
			if len(m) < 4 {
				return ""
			}
			for _, value := range m[1:] {
				if value != "" {
					return value
				}
			}
			return ""
		}
		for _, object := range regexp.MustCompile(`\{[^{}]*\}`).
			FindAllString(match[1], -1) {
			number, err := strconv.Atoi(strings.TrimSpace(field(object, "n")))
			if err != nil {
				continue
			}
			path := field(object, "h")
			if path == "" {
				if slug := field(object, "s"); slug != "" {
					path = "/videos/" + slug
				}
			}
			add(number, path)
		}
	}
	// Chips union whenever EPS alone is short or unbound,
	// scoped to their container so related cards elsewhere
	// never become episodes.
	if len(byNumber) < 2 || !bound() {
		chipsBody := ""
		if loc := regexp.MustCompile(
			`(?is)\bid\s*=\s*["']aio-chips["']`).FindStringIndex(body); loc != nil {
			chipsBody = body[loc[0]:]
			if end := regexp.MustCompile(
				`(?is)\bid\s*=\s*["']aio-epsheet["']`).
				FindStringIndex(chipsBody); end != nil {
				chipsBody = chipsBody[:end[0]]
			}
		}
		titlePattern := regexp.MustCompile(`^第\s*([0-9]{1,4})\s*[集話话回]`)
		for _, tag := range regexp.MustCompile(`(?is)<a\b[^>]*>`).
			FindAllString(chipsBody, -1) {
			title := titlePattern.FindStringSubmatch(adultAttribute(tag, "title"))
			if len(title) < 2 {
				continue
			}
			number, err := strconv.Atoi(title[1])
			if err == nil {
				add(number, adultAttribute(tag, "href"))
			}
		}
	}
	if !bound() || len(byNumber) < 2 {
		return nil
	}
	numbers := make([]int, 0, len(byNumber))
	for number := range byNumber {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)
	chapters := make([]Chapter, 0, len(numbers))
	for _, number := range numbers {
		pageURL := lxtvBaseURL + byNumber[number]
		chapters = append(chapters, Chapter{
			ID:     providerChapterID(source5lxtv, id, pageURL),
			Source: source5lxtv, Title: fmt.Sprintf("第%d集", number),
			PageURL: pageURL, Referer: pageURL,
			VideoURL:       "adult-page://" + pageURL,
			CurrentEpisode: json.RawMessage(strconv.Itoa(number)),
		})
	}
	return chapters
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
	title = regexp.MustCompile(`(?i)\s*[-|—]\s*(?:123AV|7mmtv.*|黄色仓库.*|肉視頻.*|XMOREX.*|sex8zy.*|shise.*|視色.*|视色.*)$`).ReplaceAllString(title, "")
	desc := cleanNewSourceDescription(adultClean(adultMetaValue(body, "description")))
	// Detail og:image is the site logo on 123AV (placeholder artwork
	// elsewhere): it must never outrank or replace the catalog
	// poster, so placeholder candidates are dropped here.
	// XMOREX cover repair additionally scans only the
	// pre-recommendation region: the scored whole-page fallback
	// could pick the same rail poster on every detail page and
	// refill many cards with one shared image （無碼海報重複）.
	coverBody := body
	if source == sourceXMOREX || source == source5lxtv || source == sourceShise {
		coverBody = xmorexStripAsideSections(xmorexStripRecommendationSections(body))
	}
	cover := ""
	var coverCandidates []string
	detailCandidates := extraAdultDetailCoverCandidates(coverBody, address, source)
	if source == sourceXMOREX {
		// Strict provenance （寧缺勿錯圖， #2985): only artwork
		// bound to this work's detail page — og:image /
		// twitter:image / video poster. The scored whole-page
		// image fallback harvested rail/sidebar posters (no
		// heading for the cut to find) and refill many cards
		// with one shared image when the primary load failed.
		detailCandidates = xmorexDetailCoverCandidates(body, coverBody, address)
	}
	if source == sourceSex8zy {
		// Bound artwork only, including the id-bound MacCMS
		// thumb poster (see sex8zyDetailCoverCandidates).
		detailCandidates = sex8zyDetailCoverCandidates(body, address, id)
	}
	if source == source5lxtv || source == sourceShise {
		// shise likewise: bound artwork only (og:image /
		// twitter:image / own video poster), never a related
		// rail poster as this work's cover.
		// 5lxtv ranking rail (Chen #2993): the whole-page
		// fallback harvested ranking posters as this work's
		// cover candidates （多張海報）, and a failed primary
		// resurfaced another work's poster. Bound artwork
		// only — og:image / twitter:image / own video poster
		// from the rail-stripped body; episodes stay the
		// single bound chapter below, ranking works never
		// become episodes.
		detailCandidates = boundDetailCoverCandidates(body, coverBody, address)
	}
	for _, candidate := range detailCandidates {
		if providerCoverLooksLikePlaceholder(candidate) {
			continue
		}
		if cover == "" {
			cover = candidate
		} else {
			coverCandidates = append(coverCandidates, candidate)
		}
	}
	if source == sourceRou {
		// The detail page's embedded video object is authoritative
		// for title/poster; related videos share the page, so only
		// the entry whose id matches this work may override.
		for _, card := range parseRouEmbeddedCards(body) {
			if card.id != id {
				continue
			}
			if card.title != "" {
				title = card.title
			}
			if card.cover != "" && !providerCoverLooksLikePlaceholder(card.cover) {
				cover = card.cover
			}
			break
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
	if source == source5lxtv {
		if chapters := parse5lxtvEpisodeChapters(body, address, id); len(chapters) > 1 {
			drama.TotalEpisode = len(chapters)
			drama.EpisodeCount = len(chapters)
			return drama, chapters, nil
		}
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
	// shape misses.
	if source == sourceSex8zy {
		return d.resolveMacCMSMedia(ctx, source, id)
	}
	// rou's playlist endpoint needs only the id; fetching the SPA
	// detail page first (and discarding it) was a pure failure
	// point between a working catalog and playback (Chen
	// 2026-12-21: catalog normal, playback failed, and the
	// exported log held no resolve event at all). Resolve
	// directly and record the outcome in the native diagnostic
	// log (error type/counts only, never a URL or token) so the
	// next export actually shows where rou resolution stopped.
	if source == sourceRou {
		media, err := d.resolveRouMedia(ctx, id)
		if err != nil {
			d.recordDiagnostic(diagnosticEvent{
				Level:   "warn",
				Event:   "playback.resolve",
				Source:  source,
				Message: "result=fail error_type=" + nativeStreamError(err),
			})
			return providerMedia{}, err
		}
		segments := 0
		for _, line := range strings.Split(media.Playlist, "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				segments++
			}
		}
		d.recordDiagnostic(diagnosticEvent{
			Level:  "info",
			Event:  "playback.resolve",
			Source: source,
			Message: fmt.Sprintf("result=ok segments=%d duration_s=%.0f",
				segments, media.Duration.Seconds()),
		})
		return media, nil
	}
	if source == sourceShise {
		return d.resolveShiseMedia(ctx, id)
	}
	address := newSourceDetailURL(source, id)
	body, final, err := d.fetchNewSourceText(ctx, source, address, address)
	if err != nil {
		return providerMedia{}, fmt.Errorf("%s 播放頁讀取失敗：%w", newSourceName(source), err)
	}
	switch source {
	case sourceAV123:
		return d.resolveAV123Media(ctx, body, final)
	case source7MMTV:
		return d.resolve7MMTVMedia(ctx, body, final)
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
	// Bounded retry on transient failures only (network error,
	// 429/5xx): the playlist endpoint is a single point of
	// failure and one dropped request previously ended playback
	// before any stream session existed (Chen 2026-12-21).
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return providerMedia{}, ctx.Err()
			case <-time.After(time.Duration(attempt) * 400 * time.Millisecond):
			}
		}
		media, retryable, err := d.resolveRouMediaOnce(ctx, id)
		if err == nil {
			return media, nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			break
		}
	}
	return providerMedia{}, lastErr
}

func (d *Downloader) resolveRouMediaOnce(ctx context.Context, id string) (providerMedia, bool, error) {
	address := rouBaseURL + "/api/hls/" + url.PathEscape(id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return providerMedia{}, false, err
	}
	req.Header.Set("User-Agent", adultUserAgent)
	req.Header.Set("Referer", rouBaseURL+"/v/"+url.PathEscape(id))
	client := d.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return providerMedia{}, true, fmt.Errorf("rou 播放清單讀取失敗：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		retryable := resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode >= http.StatusInternalServerError
		return providerMedia{}, retryable, fmt.Errorf("rou 播放清單讀取失敗：HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return providerMedia{}, true, err
	}
	playlist, ok := unpackPNGWrapped(raw)
	if !ok || !strings.HasPrefix(strings.TrimSpace(string(playlist)), "#EXTM3U") {
		return providerMedia{}, false, errors.New("rou 播放清單解包失敗")
	}
	// A playlist with no segment lines can never play; fail
	// formally here instead of handing the player an empty list.
	hasSegment := false
	for _, line := range strings.Split(string(playlist), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			hasSegment = true
			break
		}
	}
	if !hasSegment {
		return providerMedia{}, false, errors.New("rou 播放清單沒有媒體片段")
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
	return media, false, nil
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

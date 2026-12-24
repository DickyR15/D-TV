package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

type nativeCategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Only these two AI categories remain upstream; ai-huanlian/ai-mogai were
// taken offline (HTTP 410) and must not be requested or aggregated.
// 黃果原創 is the site's /original/ section (detail breadcrumb,
// verified 2026-12-24); it is not a category slug upstream
// (/api/videos/category/original answers 分类不存在） but the
// is_original=1 filter over both categories, which the catalog
// fetch applies for this chip.
var nativeAICategories = []nativeCategory{
	{ID: "ai-duanju", Name: "AI 短剧"},
	{ID: "ai-manju", Name: "AI 漫剧"},
	{ID: "original", Name: "黃果原創"},
}

const huangguoAIOriginalCategory = "original"

// Retired providers stay recognizable for saved records (identity and
// provider code are retained, mirroring the cloudfront legacy pattern in
// the UI), but no new catalog/category/detail requests are served: the
// upstream content is paywalled (heitao), behind browser verification
// (supjav) — neither of which may be bypassed — or the site no longer
// answers at all (guipian shell pages; jisuzhuiju completes TLS then
// returns an empty reply on multiple networks, so playback cannot be
// verified and the source is deleted rather than shipped broken), or
// Chen directed deletion instead of further repair (ddys/4kcz,
// 2026-12-20), or the source was merged into another entry and
// deleted outright with no mirror fallback (hsck123 2026-12-20
// and hsck 2026-12-21; their provider code is gone, only
// identity remains), or deleted outright instead of further
// repair （蛋蛋魔法 2026-12-20; 好片嚴選 and SA影視 2026-12-21;
// SA影視 playback/posters have no legitimate path — .bnc posters
// are undecodable and playback rides an obfuscated API that is
// not touched), deleted outright for slowness （劇場TV
// 2026-12-21, Chen), or deleted outright as a whole site
// (123Kubo 2026-12-22, Chen; provider and verification entry
// gone, no mirror fallback), or deleted outright with no
// entry point left (91porna 2026-12-22, Chen; provider code
// gone, only identity remains).
func retiredCatalogSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceHeitao, sourceGuipian, sourceJisu, sourceDDYS, sourceCZ, sourceHSck123, sourceHSck, sourceDDMF, sourceHaopian, sourceSA, sourceJuchangTV, sourceKubo, source91Porna:
		return true
	}
	return false
}

func retiredSourceError(source string) error {
	name := map[string]string{sourceHeitao: "黑桃", sourceSupJav: "SupJav", sourceGuipian: "鬼片", sourceJisu: "極速追劇", sourceDDYS: "低端影視", sourceCZ: "廠長資源", sourceHSck123: "hsck123", sourceHSck: "hsck", sourceDDMF: "蛋蛋魔法", sourceHaopian: "好片嚴選", sourceSA: "SA影視", sourceJuchangTV: "劇場TV", sourceKubo: "123Kubo", source91Porna: "91porna"}[canonicalProviderSource(source)]
	if name == "" {
		name = "此片源"
	}
	return fmt.Errorf("%s已停止提供新目錄，僅保留舊紀錄相容性", name)
}

func nativeCatalogKey(source, category string) string {
	source = canonicalProviderSource(source)
	category = strings.TrimSpace(category)
	if source == sourceAV123 {
		// Retired 趨勢 windows / old 最近添加 name share the
		// current catalog's cache entry; the old keys (and their
		// rows) are never read back as a chip or selection.
		category = normalizeAV123Category(category)
	}
	// Retired sex8zy zone ids (2-5) share the real type id's
	// cache entry, so an old selection reads and writes the same
	// catalog as the current chip. Note the pre-merge sex8zy
	// 全部 cache (key = source) held only 一區 rows; it expires
	// by TTL and the aggregate refills it, never the other way
	// around.
	if isGeneralNewSource(source) {
		// Legacy category ids share the semantic id's cache entry.
		category = generalNewNormalizeCategory(source, category)
	}
	switch source {
	case source7MMTV:
		// Display names share the section slug's cache entry.
		// The pre-2026-12-21 全部 key held only 中字AV rows; the
		// aggregate refills it, never the other way around.
		category = normalize7MMTVCategory(category)
	case sourceSex8zy:
		category = normalizeSex8zyCategory(category)
	case sourceXMOREX:
		// Retired 日本AV/全部/empty selections and the deleted
		// 無碼流出 top chip share their current catalog's cache
		// entry （最近更新/無碼）; old rows under retired keys are
		// never read back.
		category = normalizeXMOREXCategory(category)
	}
	// 全部 and the source's default menu category are the same
	// catalog when a source aliases them: one cache entry, so
	// posters and rows can never diverge between the selections.
	if category != "" && category == newSourceDefaultCategory(source) {
		category = ""
	}
	// Older restricted sources alias their default section the same
	// way （全部 and the section chip are one catalog, one cache
	// entry): MissAV/ppp 最近更新/最新上架 (new), chaoliu 中文字幕.
	switch source {
	case sourceJinguo:
		// 推薦 is the default listing; 全部/empty and the chip
		// share one cache entry.
		if category == jinguoRecommendCategory {
			category = ""
		}
	case sourceMissAV, sourcePPP:
		if category == "new" {
			category = ""
		}
	case sourceChaoliu:
		if category == "chinese" {
			category = ""
		}
	}
	if category != "" {
		return source + "|" + category
	}
	return source
}

func validNativeCategory(source, category string) bool {
	if retiredCatalogSource(source) {
		return false
	}
	if category == "" {
		return true
	}
	if len(category) > 128 || strings.ContainsAny(category, "|\\\x00\r\n") {
		return false
	}
	if strings.Contains(category, "/") {
		return false
	}
	switch source {
	case sourceHongguo:
		for _, genre := range hongguoAppGenres {
			if category == genre.key {
				return true
			}
		}
	case sourceHuangguoAI:
		for _, entry := range nativeAICategories {
			if category == entry.ID {
				return true
			}
		}
	case sourceHuangguoVideo:
		id, err := strconv.Atoi(category)
		return err == nil && id > 0
	case sourceCloudFront:
		return strings.TrimSpace(category) == category
	case sourceHuangju:
		return category == huangjuNewestCategory || validHuangjuID(category) && !strings.HasPrefix(category, "@")
	case sourceYeguo:
		return validYeguoCategory(category)
	case sourceJinguo:
		return validJinguoCategory(category)
	case sourceDSD:
		return webProviderNumericID.MatchString(category)
	case sourceDuoduo:
		return category == "1" || category == "2" || category == "3" || category == "4"
	case sourceHanxiaoquan:
		return validHanxiaoquanCategory(category)
	case sourceFourKVM, sourceKKYS, sourceXYKK:
		return validManifestCategory(source, category)
	case sourceIkanBot:
		return validIkanbotCategory(category)
	case sourcePPNix, sourceGimyAI, sourceMaple:
		return validGeneralNewCategory(source, category)
	case sourceJable:
		return validJableCategory(category)
	case sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceShise:
		return validNewSourceCategory(source, category)
	case sourceMissAV, sourceSupJav, sourcePPP, sourceMadou:
		return validAdultProviderCategory(source, category)
	case sourceChaoliu:
		return validChaoliuCategory(category)
	}
	return false
}

func (engine *nativeEngine) nativeCategories(ctx context.Context, source string, force bool) ([]nativeCategory, error) {
	source = canonicalProviderSource(source)
	if retiredCatalogSource(source) {
		return nil, retiredSourceError(source)
	}
	all := []nativeCategory{{Name: "全部"}}
	switch source {
	case sourceHongguo:
		for _, genre := range hongguoAppGenres {
			all = append(all, nativeCategory{ID: genre.key, Name: genre.name})
		}
		return all, nil
	case sourceHuangguoAI:
		return append(all, nativeAICategories...), nil
	case sourceHuangdou:
		return all, nil
	case sourceIkanBot:
		return append(all, ikanbotCategories...), nil
	case sourcePPNix, sourceGimyAI, sourceMaple:
		return append(all, generalNewCategories(source)...), nil
	case sourceJable:
		return append(all, jableCategories()...), nil
	case sourceFourKVM, sourceKKYS, sourceXYKK:
		categories, err := engine.downloader.manifestCategories(ctx, source)
		if err != nil {
			// Offline preset mirror keeps the category chips usable.
			if preset, ok := pureCorePresetByID(source); ok {
				return append(all, preset.Categories...), nil
			}
			return nil, err
		}
		return append(all, categories...), nil
	case sourceXMOREX:
		// No 全部 chip (Chen 2026-12-21): top level is only
		// 最近更新/無碼/素人， subcategories in 排序與篩選.
		return newSourceCategories(source), nil
	case sourceAV123, source7MMTV, sourceRou, sourceSex8zy:
		// Drop the default category from the menu when 全部
		// already loads it, so its chip only duplicated 全部.
		// (No current source aliases 全部; 7MMTV 全部 aggregates
		// and 中字AV keeps its chip, Chen 2026-12-21.)
		defaultCategory := newSourceDefaultCategory(source)
		for _, category := range newSourceCategories(source) {
			if category.ID != defaultCategory {
				all = append(all, category)
			}
		}
		return all, nil
	case sourceSupJav:
		return append(all, parseExtraAdultCategories(source)...), nil
	case sourcePPP:
		// Chen #2993 chips in his order; no 全部 chip (it
		// duplicated 最新上架 /new/). 主題與衣著 subcategories
		// live in 排序與篩選.
		return pppChipCategories(), nil
	case sourceMadou:
		// Chen #2993: 全部 （首頁改名）/麻豆傳媒/麻豆番外篇/
		// 麻豆花絮 chip; the other 原創/企劃 studio listings
		// live in 排序與篩選, never 31 chips.
		return madouChipCategories(), nil
	case sourceChaoliu:
		// No 全部 chip: it duplicated 中文字幕, the default
		// section. Chips are the site sections in order.
		return append([]nativeCategory{}, chaoliuCategories...), nil
	case sourceMissAV:
		// Main sections chip; the dynamic genre list (up to
		// 200) is 排序與篩選 類型, never chips. No 全部 chip:
		// it duplicated 最近更新 (/cn/new).
		return adultProviderCategories(sourceMissAV), nil
	case sourceYeguo:
		// The site's video_filter dimensions are panel
		// groups, not flattened chips; 全部 is the
		// unfiltered explore catalog.
		return all, nil
	case sourceJinguo:
		// Chips are 推薦/熱度 plus the site's top-navigation
		// sections; no 全部 chip (推薦 is the default
		// listing) and the filter-config tag groups live in
		// 排序與篩選.
		return engine.downloader.fetchJinguoCategories(ctx)
	case sourceHuangju:
		// Chips stay 全部 only (audit 2026-12-24): the
		// site's 劇場推薦/最新/熱門 are sorts in the panel and
		// its 442 categories are the panel 類型 group, never
		// chips. Returning before the cache read also stops
		// an older build's cached category menu resurrecting.
		return all, nil
	}
	engine.mu.Lock()
	cached := append([]nativeCategory{}, engine.categoryOptions[source]...)
	engine.mu.Unlock()
	// shise cached menu: sanitize to 全部 plus the six mains
	// (Chen's five real paths always; 日本AV's recorded
	// segment, seed id only while unrecorded — a partial
	// harvest persisted only 全部+日本AV on Chen's device
	// and the old code served it forever). Only a menu with
	// every main's real segment is served from cache; an
	// incomplete one falls through to a fresh navigation
	// harvest, and the sanitized six remain the display
	// fallback if that harvest fails.
	var shiseCachedFallback []nativeCategory
	if source == sourceShise && len(cached) > 0 {
		shiseCachedFallback = sanitizeShiseCategories(cached)
		rememberShiseMainSegments(shiseCachedFallback)
		if !force && shiseCategoriesComplete(shiseCachedFallback) {
			return shiseCachedFallback, nil
		}
	}
	if len(cached) > 1 && !force && source != sourceShise {
		return cached, nil
	}
	d := engine.downloader
	var err error
	switch source {
	case sourceCloudFront:
		var tabs legacyTabList
		err = d.fetchAPI(ctx, "/api/app/playlet-tab/all", nil, &tabs)
		for _, tab := range tabs {
			if validNativeCategory(source, tab.ID) && tab.ID != "" && tab.Name != "" {
				all = append(all, nativeCategory{ID: tab.ID, Name: tab.Name})
			}
		}
	case sourceHuangguoVideo:
		address := d.providerBaseURL(source) + "/videos"
		var body string
		body, err = d.fetchProviderText(ctx, address, d.providerBaseURL(source)+"/")
		if err == nil {
			all = append(all, parseHuangguoVideoCategories(body)...)
		}
	case sourceDSD:
		var categories []nativeCategory
		categories, err = d.fetchDSDCategories(ctx, force)
		if err == nil {
			all = append(all, categories...)
		}
	case sourceDuoduo:
		var categories []nativeCategory
		categories, err = d.fetchDuoduoCategories(ctx)
		if err == nil {
			all = append(all, categories...)
		}
	case sourceHanxiaoquan:
		all = append(all, d.fetchHanxiaoquanCategories()...)
	case sourceShise:
		// Chips are the six main categories in Chen's order
		// with site-read segments, seed id while a segment is
		// still unharvested (provider_shise.go); 全部
		// (prepended above) is the /videos root listing.
		var categories []nativeCategory
		categories, err = d.fetchShiseCategories(ctx)
		if err == nil {
			all = append(all, categories...)
		}
	default:
		return nil, errors.New("請選擇有效的片源")
	}
	if err != nil {
		// shise: the six chips still display from the
		// sanitized cache (seed ids resolve on load); only a
		// first-ever harvest failure is a formal error.
		if source == sourceShise && len(shiseCachedFallback) > 0 {
			return shiseCachedFallback, nil
		}
		return nil, err
	}
	if len(all) == 1 && source != sourceShise {
		// shise always returns its six mains (seed-filled); a
		// nav with no video entry at all already failed
		// formally in fetchShiseCategories.
		return nil, errors.New("站源暂未返回内容分类，请稍后重试")
	}
	engine.mu.Lock()
	if engine.categoryOptions == nil {
		engine.categoryOptions = map[string][]nativeCategory{}
	}
	engine.categoryOptions[source] = all
	engine.writeCatalogDiskLocked()
	engine.mu.Unlock()
	return all, nil
}

var categoryAnchorPattern = regexp.MustCompile(`(?is)<a\b([^>]*)>(.*?)</a>`)
var categoryTextPattern = regexp.MustCompile(`(?s)<[^>]*>`)

func parseHuangguoVideoCategories(body string) []nativeCategory {
	var categories []nativeCategory
	seen := map[string]bool{}
	for _, match := range categoryAnchorPattern.FindAllStringSubmatch(body, -1) {
		href := html.UnescapeString(extractAttr("<a "+match[1]+">", "href"))
		address, err := url.Parse(href)
		// External anchors must never become chips: only the
		// site's own /videos category links count.
		if err != nil || address.Host != "" && strings.ToLower(address.Hostname()) != "huangguo.video" && !strings.HasSuffix(strings.ToLower(address.Hostname()), ".huangguo.video") ||
			address.Path != "" && strings.TrimRight(address.Path, "/") != "/videos" {
			continue
		}
		id := address.Query().Get("category")
		name := strings.TrimSpace(html.UnescapeString(categoryTextPattern.ReplaceAllString(match[2], "")))
		if !validNativeCategory(sourceHuangguoVideo, id) || id == "" || seen[id] || name == "" || len([]rune(name)) > 24 {
			continue
		}
		seen[id] = true
		categories = append(categories, nativeCategory{ID: id, Name: name})
	}
	return categories
}

func (d *Downloader) fetchHuangguoAICatalogPage(ctx context.Context, page int, category string) ([]Drama, bool, error) {
	return d.fetchHuangguoAICatalogPageFiltered(ctx, page, category, nil)
}

// fetchHuangguoAICatalogPageFiltered applies the panel 排序
// selection (hot default / new, both verified against the site
// API 2026-12-24: sort=new returns newest first). The tag
// dimension is deliberately not offered: /api/tags exists but
// its listing route /api/videos/tag/<slug> returns empty items
// for known tags and category tag parameters answer HTTP 400,
// so a tag panel would only load an empty catalog.
func (d *Downloader) fetchHuangguoAICatalogPageFiltered(ctx context.Context, page int, category string, filters map[string]string) ([]Drama, bool, error) {
	sort := "hot"
	if filters["sort"] == "new" {
		sort = "new"
	}
	original := category == huangguoAIOriginalCategory
	categories := nativeAICategories[:2]
	if category != "" && !original {
		found := false
		for _, entry := range categories {
			if entry.ID == category {
				categories = []nativeCategory{entry}
				found = true
				break
			}
		}
		if !found {
			// Includes the retired ai-huanlian/ai-mogai categories: formal
			// offline error instead of silently aggregating the rest.
			return nil, false, fmt.Errorf("%w：黃果 AI 分類 %s 已下線", errProviderContentGone, category)
		}
	}
	type categoryResult struct {
		items []Drama
		err   error
	}
	results := make([]categoryResult, len(categories))
	slots := make(chan struct{}, 2)
	var group sync.WaitGroup
	for index, entry := range categories {
		group.Add(1)
		go func(index int, entry nativeCategory) {
			defer group.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				results[index].err = ctx.Err()
				return
			}
			path := fmt.Sprintf("/api/videos/category/%s?sort=%s&page=%d&size=24", url.PathEscape(entry.ID), sort, page)
			name := entry.Name
			if original {
				path += "&is_original=1"
				name = "黃果原創"
			}
			var body json.RawMessage
			err := d.huangguoAIAPI(ctx, path, &body)
			if err == nil {
				results[index].items = parseHuangguoAIJSONCards(body, d.providerBaseURL(sourceHuangguoAI)+"/", name)
			}
			if err != nil {
				results[index].err = fmt.Errorf("%s: %w", entry.Name, err)
			}
		}(index, entry)
	}
	group.Wait()
	var items []Drama
	var failures []error
	more := false
	for _, result := range results {
		items = append(items, result.items...)
		more = more || len(result.items) >= 24 || result.err != nil
		if result.err != nil {
			failures = append(failures, result.err)
		}
	}
	return items, more, errors.Join(failures...)
}

package core

import (
	"context"
	"errors"
	"html"
	"net/url"
	"strings"
	"unicode"
)

// Restricted-source sort/filter panel groups (Chen 2026-12-22: every
// 限制級 source, including the older advanced sources and the
// restricted short-drama sources, gets the same chip/panel audit as
// the new restricted sources). Main categories chip; subcategories,
// type/region and sort live in 排序與篩選 and selecting one really
// reloads the catalog through nativeCatalog's filter routing.
//
// Evidence grades: group shapes below come from the providers' own
// evidenced routes/parsers (provisional site taxonomy), not from a
// fresh site-navigation confirmation, except 帝果's homepage
// sections. Nothing here invents a parameter the provider code does
// not already evidence, except 帝果's MacCMS show/by sort route,
// which its pagination parser already accepts.

func isRestrictedFilterSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceMissAV, sourcePPP, sourceMadou, sourceDSD, sourceYeguo, sourceHuangju,
		sourceJinguo, sourceHuangguoAI, sourceHuangguoVideo:
		return true
	}
	return false
}

func restrictedFilterGroup(id, name string, pairs ...[2]string) catalogFilterGroup {
	options := []catalogFilterOption{{ID: "", Name: "全部"}}
	for _, pair := range pairs {
		options = append(options, catalogFilterOption{ID: pair[0], Name: pair[1]})
	}
	return catalogFilterGroup{ID: id, Name: name, Options: options}
}

func restrictedCategoryPairs(categories []nativeCategory) [][2]string {
	pairs := make([][2]string, 0, len(categories))
	for _, category := range categories {
		pairs = append(pairs, [2]string{category.ID, category.Name})
	}
	return pairs
}

// pppChipCategories are Chen's #2993 chips in his order
// （最新上架/熱門排行/中國AV/日本片商/素人自拍/中國/台灣/日本/
// 東南亞/韓國/香港）; the registry carries them first.
func pppChipCategories() []nativeCategory {
	return append([]nativeCategory(nil), extraAdultCategoriesFor(sourcePPP)[:11]...)
}

// pppFilterCategories are the 主題與衣著 subcategories Chen put
// in 排序與篩選 (#2993): the registry listings that are not
// chips. Only 角色扮演/直播主/第一人稱 are evidenced listings;
// further 衣著 items are not invented without site evidence
// (provisional taxonomy, device check owed). One panel group
// because the site serves one listing at a time.
func pppFilterCategories() []nativeCategory {
	chips := map[string]bool{}
	for _, category := range pppChipCategories() {
		chips[category.ID] = true
	}
	var categories []nativeCategory
	for _, category := range extraAdultCategoriesFor(sourcePPP) {
		if chips[category.ID] {
			continue
		}
		categories = append(categories, category)
	}
	return categories
}

// madouChipCategories are Chen's #2993 chips: 全部 (the homepage
// catalog, renamed from 首頁） plus 麻豆傳媒/麻豆番外篇/麻豆花絮.
// The other 原創/企劃 studio listings live in 排序與篩選.
func madouChipCategories() []nativeCategory {
	categories := []nativeCategory{{Name: "全部"}}
	return append(categories, extraAdultCategoriesFor(sourceMadou)[:3]...)
}

func madouFilterCategories() []nativeCategory {
	return append([]nativeCategory(nil), extraAdultCategoriesFor(sourceMadou)[3:]...)
}

// restrictedFilterGroups returns the panel groups for one source.
// MissAV genres and 野果 filter fields are fetched from the site
// (dynamic, long lists collapse in the panel); the rest are the
// provider registries' evidenced listings.
func (engine *nativeEngine) restrictedFilterGroups(ctx context.Context, source string) ([]catalogFilterGroup, error) {
	switch canonicalProviderSource(source) {
	case sourceMissAV:
		// Chen 2026-12-22: 無碼影片/亞洲AV/素人 subcategories
		// live in the panel (static, harvested from the site
		// nav); picking one loads its /cn/<slug> listing.
		groups := make([]catalogFilterGroup, 0, len(missAVSubcategoryGroups)+1)
		for _, group := range missAVSubcategoryGroups {
			groups = append(groups, restrictedFilterGroup(group.key, group.name,
				restrictedCategoryPairs(group.options)...))
		}
		// The dynamic 類型 genre list stays as its own group,
		// but a genre-fetch failure must not hold the static
		// subcategory groups hostage.
		if genres, err := engine.missAVGenres(ctx); err == nil {
			// Chips and panel subcategories must not be offered
			// a second time as genres.
			var pairs [][2]string
			for _, genre := range genres {
				if adultMissAVMainSection(genre.ID) || genre.ID == "new" {
					continue
				}
				pairs = append(pairs, [2]string{genre.ID, genre.Name})
			}
			if len(pairs) > 0 {
				groups = append(groups, restrictedFilterGroup("genre", "類型", pairs...))
			}
		}
		return groups, nil
	case sourcePPP:
		return []catalogFilterGroup{
			restrictedFilterGroup("category", "主題與衣著", restrictedCategoryPairs(pppFilterCategories())...),
		}, nil
	case sourceMadou:
		return []catalogFilterGroup{
			restrictedFilterGroup("studio", "原創／企劃", restrictedCategoryPairs(madouFilterCategories())...),
		}, nil
	case sourceDSD:
		return []catalogFilterGroup{{
			ID:   "sort",
			Name: "排序",
			Options: []catalogFilterOption{
				{ID: "", Name: "預設"},
				{ID: "time", Name: "最新"},
				{ID: "hits", Name: "熱門"},
				{ID: "score", Name: "評分"},
			},
		}}, nil
	case sourceYeguo:
		return engine.downloader.fetchYeguoFilterGroups(ctx)
	case sourceJinguo:
		return engine.downloader.fetchJinguoFilterGroups(ctx)
	case sourceHuangguoAI:
		// Remote sort only; the tag listing route is verified
		// empty upstream (see fetchHuangguoAICatalogPageFiltered).
		return []catalogFilterGroup{{
			ID:   "sort",
			Name: "排序",
			Options: []catalogFilterOption{
				{ID: "", Name: "熱門"},
				{ID: "new", Name: "最新"},
			},
		}}, nil
	case sourceHuangguoVideo:
		// Sort/Tags are harvested from the site's own /videos
		// links — no parameter is invented. The site is
		// 403-walled from the build network, so this is
		// device-pending; a harvest failure returns the error
		// and the panel keeps its local sort sheet.
		if engine.downloader == nil {
			return nil, errors.New("黃果影片分類讀取失敗")
		}
		return engine.downloader.fetchHuangguoVideoFilterGroups(ctx)
	case sourceHuangju:
		groups := []catalogFilterGroup{{
			ID:   "sort",
			Name: "排序",
			Options: []catalogFilterOption{
				{ID: "", Name: "熱門"},
				{ID: "new", Name: "最新"},
			},
		}}
		// 類型 from /categories (442 rows live): panel group,
		// never 442 chips. A categories failure must not hold
		// the sort group hostage.
		if engine.downloader != nil {
			if options, err := engine.downloader.fetchHuangjuCategoryOptions(ctx); err == nil && len(options) > 0 {
				groups = append(groups, catalogFilterGroup{
					ID:      "category",
					Name:    "類型",
					Options: append([]catalogFilterOption{{ID: "", Name: "全部"}}, options...),
				})
			}
		}
		return groups, nil
	}
	return nil, errors.New("請選擇有效的片源")
}

// huangguoVideoFilterKeys are the only query keys harvested
// from 黃果影片 /videos links into the panel. Anything else on
// the page (tracking, pagination, category chips) never
// becomes a filter, and no key/value is invented: options are
// exactly the site's own links. Device-pending — the site is
// 403-walled from the build network (audit 2026-12-24).
var huangguoVideoFilterKeys = []struct{ key, name string }{
	{"sort", "排序"}, {"order", "排序"}, {"tag", "標籤"}, {"tags", "標籤"},
}

func validHuangguoVideoFilter(key, value string) bool {
	known := false
	for _, entry := range huangguoVideoFilterKeys {
		if entry.key == key {
			known = true
		}
	}
	if !known || value == "" || len(value) > 64 || strings.TrimSpace(value) != value {
		return false
	}
	return !strings.ContainsAny(value, "/\\:?#%|\"<>") &&
		strings.IndexFunc(value, unicode.IsControl) < 0
}

func (d *Downloader) fetchHuangguoVideoFilterGroups(ctx context.Context) ([]catalogFilterGroup, error) {
	address := d.providerBaseURL(sourceHuangguoVideo) + "/videos"
	body, err := d.fetchProviderText(ctx, address, d.providerBaseURL(sourceHuangguoVideo)+"/")
	if err != nil {
		return nil, err
	}
	return parseHuangguoVideoFilterGroups(body), nil
}

func parseHuangguoVideoFilterGroups(body string) []catalogFilterGroup {
	options := map[string][]catalogFilterOption{}
	seen := map[string]bool{}
	for _, match := range categoryAnchorPattern.FindAllStringSubmatch(body, -1) {
		href := html.UnescapeString(extractAttr("<a "+match[1]+">", "href"))
		address, err := url.Parse(href)
		if err != nil || address.Host != "" &&
			strings.ToLower(address.Hostname()) != "huangguo.video" &&
			!strings.HasSuffix(strings.ToLower(address.Hostname()), ".huangguo.video") ||
			strings.TrimRight(address.Path, "/") != "/videos" {
			continue
		}
		name := strings.TrimSpace(html.UnescapeString(categoryTextPattern.ReplaceAllString(match[2], "")))
		if name == "" || len([]rune(name)) > 24 {
			continue
		}
		for _, entry := range huangguoVideoFilterKeys {
			value := address.Query().Get(entry.key)
			if !validHuangguoVideoFilter(entry.key, value) || seen[entry.key+"\x00"+value] {
				continue
			}
			seen[entry.key+"\x00"+value] = true
			if len(options[entry.key]) < 300 {
				options[entry.key] = append(options[entry.key], catalogFilterOption{ID: value, Name: name})
			}
		}
	}
	var groups []catalogFilterGroup
	for _, entry := range huangguoVideoFilterKeys {
		if len(options[entry.key]) == 0 {
			continue
		}
		groups = append(groups, catalogFilterGroup{
			ID:      entry.key,
			Name:    entry.name,
			Options: append([]catalogFilterOption{{ID: "", Name: "全部"}}, options[entry.key]...),
		})
	}
	return groups
}

// missAVGenres caches the dynamic genre list beside (never inside)
// the chip menu cache, so panel fetches cannot resurrect genre
// chips.
func (engine *nativeEngine) missAVGenres(ctx context.Context) ([]nativeCategory, error) {
	const cacheKey = sourceMissAV + "|genres"
	engine.mu.Lock()
	cached := append([]nativeCategory{}, engine.categoryOptions[cacheKey]...)
	engine.mu.Unlock()
	if len(cached) > 0 {
		return cached, nil
	}
	if engine.downloader == nil {
		return nil, errors.New("MissAV 分類讀取失敗")
	}
	genres, err := engine.downloader.fetchAdultCategories(ctx, sourceMissAV)
	if err != nil {
		return nil, err
	}
	engine.mu.Lock()
	if engine.categoryOptions == nil {
		engine.categoryOptions = map[string][]nativeCategory{}
	}
	engine.categoryOptions[cacheKey] = genres
	engine.mu.Unlock()
	return genres, nil
}

// validRestrictedFilters accepts only selections the panel itself
// offers (dynamic groups validate by shape: MissAV genre slugs,
// 野果 field values); anything else never reaches a URL.
func validRestrictedFilters(source string, filters map[string]string) bool {
	if len(filters) > 8 {
		return false
	}
	for key, value := range filters {
		if value == "" {
			continue
		}
		switch canonicalProviderSource(source) {
		case sourceMissAV:
			if group, ok := missAVSubcategoryGroupFor(key); ok {
				// Panel subcategory pick: only the options the
				// group itself offers.
				found := false
				for _, option := range group.options {
					if option.ID == value {
						found = true
						break
					}
				}
				if !found {
					return false
				}
				continue
			}
			if key != "genre" || !adultSlugPattern.MatchString(value) ||
				value == "chinese-subtitle" || value == "new" ||
				value == "today-hot" || value == "weekly-hot" ||
				value == "monthly-hot" || value == "release" {
				return false
			}
			// A legacy genre pick naming a panel subcategory
			// slug stays valid: it routes to the same
			// /cn/<slug> listing the panel now offers.
		case sourcePPP:
			if key != "category" || value == "new" || value == "popular" {
				return false
			}
			// Panel picks, plus legacy panel picks that are
			// chips since #2993 （中國/日本/…): a stored
			// selection must keep loading its listing, not
			// dead-end on 篩選選項無效.
			if !extraAdultValidCategory(sourcePPP, value) {
				return false
			}
		case sourceMadou:
			if key != "studio" || !extraAdultValidCategory(sourceMadou, value) || value == "0" {
				return false
			}
		case sourceDSD:
			if key != "sort" || value != "time" && value != "hits" && value != "score" {
				return false
			}
		case sourceYeguo:
			if !validYeguoCategory(key + ":" + value) {
				return false
			}
		case sourceJinguo:
			// Panel groups/options are the site's numeric
			// filter-config group and tag ids.
			if !webProviderNumericID.MatchString(key) ||
				!webProviderNumericID.MatchString(value) {
				return false
			}
		case sourceHuangguoAI:
			if key != "sort" || value != "new" {
				return false
			}
		case sourceHuangguoVideo:
			if !validHuangguoVideoFilter(key, value) {
				return false
			}
		case sourceHuangju:
			switch key {
			case "sort":
				if value != "new" {
					return false
				}
			case "category":
				if !validHuangjuID(value) || strings.HasPrefix(value, "@") ||
					strings.ContainsAny(value, " \t") {
					return false
				}
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

// restrictedFilterSelection folds a panel selection into the
// category the catalog fetch should load, for sources whose panel
// picks one of the site's listings (MissAV genre, ppp category,
// madou studio). The chip category stays the fallback.
func restrictedFilterSelection(source, category string, filters map[string]string) string {
	switch canonicalProviderSource(source) {
	case sourceMissAV:
		// Subcategory groups and 類型 are mutually exclusive
		// listings (the UI clears siblings on pick); a stored
		// multi-pick resolves deterministically in panel order.
		for _, group := range missAVSubcategoryGroups {
			if selected := strings.TrimSpace(filters[group.key]); selected != "" {
				return selected
			}
		}
		if genre := strings.TrimSpace(filters["genre"]); genre != "" {
			return genre
		}
	case sourcePPP:
		if selected := strings.TrimSpace(filters["category"]); selected != "" {
			return selected
		}
	case sourceMadou:
		if studio := strings.TrimSpace(filters["studio"]); studio != "" {
			return studio
		}
	}
	return category
}

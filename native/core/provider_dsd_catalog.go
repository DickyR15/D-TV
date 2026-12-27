package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

const (
	dsdBaseURL   = "https://www.dsd.com.se"
	dsdUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var dsdBackgroundURL = regexp.MustCompile(`(?i)url\(\s*["']?([^"')]+)`)

type dsdPageLimit struct {
	pages     int
	updatedAt time.Time
}

type dsdCatalogState struct {
	mu         sync.Mutex
	categories []nativeCategory
	updatedAt  time.Time
	limits     map[string]dsdPageLimit
}

func dsdRouteParameters(pageURL, reference string) (string, map[string]string, bool) {
	page, err := url.Parse(pageURL)
	if err != nil || reference == "" {
		return "", nil, false
	}
	address, err := url.Parse(reference)
	if err != nil {
		return "", nil, false
	}
	address = page.ResolveReference(address)
	if address.User != nil || providerMediaOrigin(address) != providerMediaOrigin(page) {
		return "", nil, false
	}
	path := strings.TrimPrefix(address.Path, "/index.php")
	parts := strings.Split(strings.Trim(strings.TrimSuffix(path, ".html"), "/"), "/")
	if len(parts) < 2 || parts[0] != "vod" || len(parts)%2 != 0 {
		return "", nil, false
	}
	switch parts[1] {
	case "type", "show", "search", "play", "detail":
	default:
		return "", nil, false
	}
	parameters := map[string]string{}
	for index := 2; index+1 < len(parts); index += 2 {
		parameters[parts[index]] = parts[index+1]
	}
	for key, values := range address.Query() {
		if len(values) == 1 && parameters[key] == "" {
			parameters[key] = values[0]
		}
	}
	return parts[1], parameters, true
}

func parseDSDCategories(document *html.Node, pageURL string) ([]nativeCategory, error) {
	var categories []nativeCategory
	seen := map[string]bool{}
	for _, anchor := range providerHTMLNodes(document, func(node *html.Node) bool { return node.Data == "a" }) {
		action, values, valid := dsdRouteParameters(pageURL, providerHTMLAttr(anchor, "href"))
		id, name := values["id"], providerHTMLText(anchor)
		if !valid || action != "type" || !webProviderNumericID.MatchString(id) || seen[id] || name == "" || len([]rune(name)) > 48 {
			continue
		}
		seen[id] = true
		categories = append(categories, nativeCategory{ID: id, Name: name})
	}
	if len(categories) == 0 || len(categories) > 32 {
		return nil, errors.New("帝果未提供有效的內容分類")
	}
	return categories, nil
}

func (d *Downloader) fetchDSDCategories(ctx context.Context, force bool) ([]nativeCategory, error) {
	state := &d.dsdCatalog
	state.mu.Lock()
	if len(state.categories) > 0 && !force && time.Since(state.updatedAt) < time.Hour {
		categories := append([]nativeCategory(nil), state.categories...)
		state.mu.Unlock()
		return categories, nil
	}
	state.mu.Unlock()
	site := d.providerBaseURL(sourceDSD)
	document, address, err := d.fetchProviderPage(ctx, site+"/", site+"/", dsdUserAgent)
	if err != nil {
		return nil, err
	}
	categories, err := parseDSDCategories(document, address)
	if err != nil {
		return nil, err
	}
	state.mu.Lock()
	state.categories, state.updatedAt = append([]nativeCategory(nil), categories...), time.Now()
	if force {
		state.limits = nil
	}
	state.mu.Unlock()
	return categories, nil
}

func dsdCardCoverCandidates(card *html.Node, pageURL string) []string {
	if card == nil {
		return nil
	}
	var addresses []string
	images := providerHTMLNodes(card, func(node *html.Node) bool {
		return node.Type == html.ElementNode && node.Data == "img"
	})
	for _, image := range images {
		for _, attribute := range []string{
			"data-original", "data-src", "data-lazy-src", "data-lazyload",
			"data-image", "data-url", "data-poster",
		} {
			addresses = append(addresses, providerCoverAddresses(providerHTMLAttr(image, attribute), pageURL)...)
		}
		for _, attribute := range []string{"data-srcset", "data-lazy-srcset", "srcset"} {
			for _, candidate := range strings.Split(providerHTMLAttr(image, attribute), ",") {
				fields := strings.Fields(strings.TrimSpace(candidate))
				if len(fields) > 0 {
					addresses = append(addresses, providerCoverAddresses(fields[0], pageURL)...)
				}
			}
		}
	}
	for _, node := range providerHTMLNodes(card, func(node *html.Node) bool {
		return node == card || providerHTMLClass(node, "img-bg") ||
			providerHTMLClass(node, "surface-img") || providerHTMLClass(node, "openVip") ||
			providerHTMLClass(node, "video-before-ad")
	}) {
		if match := dsdBackgroundURL.FindStringSubmatch(providerHTMLAttr(node, "style")); len(match) > 1 {
			addresses = append(addresses, providerCoverAddresses(strings.TrimSpace(match[1]), pageURL)...)
		}
	}
	for _, image := range images {
		raw := providerHTMLAttr(image, "src")
		if strings.HasPrefix(raw, "/video") || strings.Contains(raw, "/upload") {
			addresses = append(addresses, providerCoverAddresses(raw, pageURL)...)
		}
	}
	for _, video := range providerHTMLNodes(card, func(node *html.Node) bool {
		return node.Type == html.ElementNode && node.Data == "video"
	}) {
		addresses = append(addresses,
			providerCoverAddresses(firstNonEmpty(providerHTMLAttr(video, "poster"), providerHTMLAttr(video, "data-poster")), pageURL)...)
	}
	return nativeUniqueCoverAddresses(addresses...)
}

func dsdCardCover(card *html.Node, pageURL string) string {
	return firstNonEmpty(dsdCardCoverCandidates(card, pageURL)...)
}
func parseDSDCards(document *html.Node, pageURL, category string) ([]Drama, error) {
	items := []Drama{}
	seen := map[string]bool{}
	for _, card := range providerHTMLNodes(document, func(node *html.Node) bool {
		return node.Data == "a" && (providerHTMLClass(node, "video-item") || providerHTMLClass(node, "video-surface"))
	}) {
		action, values, valid := dsdRouteParameters(pageURL, providerHTMLAttr(card, "href"))
		id := values["id"]
		if !valid || action != "play" && action != "detail" || !webProviderNumericID.MatchString(id) || seen[id] {
			continue
		}
		title := firstNonEmpty(providerHTMLText(providerHTMLFirstClass(card, "video-desc", "surface-title", "video-title", "title")), providerHTMLAttr(card, "title"))
		if title == "" {
			for _, image := range providerHTMLNodes(card, func(node *html.Node) bool { return node.Data == "img" }) {
				if title = strings.TrimSpace(providerHTMLAttr(image, "alt")); title != "" {
					break
				}
			}
		}
		if title == "" {
			return nil, errors.New("帝果目錄缺少影片名稱")
		}
		seen[id] = true
		coverCandidates := dsdCardCoverCandidates(card, pageURL)
		cover := firstNonEmpty(coverCandidates...)
		views := strings.TrimSuffix(providerHTMLText(providerHTMLFirstClass(card, "video-item-tag-hits", "counts")), "次")
		drama := Drama{ID: providerDramaID(sourceDSD, id), Source: sourceDSD, SourceID: id,
			Title: truncate(title, 1024), Name: truncate(title, 1024), Cover: cover, CoverURL: cover,
			CoverCandidates: nativeCoverBackupAddresses(coverCandidates),
			CategoryName:    firstNonEmpty(category, "影片"), ChannelName: "帝果", Views: views}
		if duration := strings.TrimSpace(providerHTMLText(providerHTMLFirstClass(card, "video-item-tag-duration"))); durationBadgePattern.MatchString(duration) {
			// Site cards badge runtime, never a count; the detail
			// backfill below replaces it with 共N集 when it lands.
			drama.Badge = duration
		}
		if providerHTMLFirstClass(card, "video-item-tag-is-vip", "vip-tag") != nil {
			vip := true
			drama.VIP = &vip
		}
		items = append(items, drama)
		if len(items) > 500 {
			return nil, errors.New("帝果目錄項目過多")
		}
	}
	return items, nil
}

func dsdPagination(document *html.Node, pageURL, category, query string, page int) (int, error) {
	pagination := providerHTMLFirstClass(document, "el-pagination", "pagination", "mac_pages")
	if pagination == nil {
		if page != 1 {
			return 0, errors.New("帝果未提供要求的頁碼，請重試")
		}
		return 1, nil
	}
	activePage := 0
	for _, node := range providerHTMLNodes(pagination, func(node *html.Node) bool {
		return providerHTMLClass(node, "active") && providerHTMLClass(node, "number") || providerHTMLClass(node, "page-current")
	}) {
		if current, valid := webProviderInteger(providerHTMLText(node), 1000000); valid {
			activePage = current
			break
		}
	}
	if activePage != page {
		return 0, errors.New("帝果回傳的頁碼與要求不符")
	}
	pages := page
	for _, anchor := range providerHTMLNodes(pagination, func(node *html.Node) bool { return node.Data == "a" }) {
		action, parameters, valid := dsdRouteParameters(pageURL, providerHTMLAttr(anchor, "href"))
		if !valid {
			continue
		}
		if query != "" {
			if action != "search" || parameters["wd"] != query {
				continue
			}
		} else if (action != "type" && action != "show") || parameters["id"] != category {
			continue
		}
		if value, valid := webProviderInteger(parameters["page"], 1000000); valid {
			pages = max(pages, value)
		}
	}
	return pages, nil
}

func (d *Downloader) dsdPageLimit(category string) (int, bool) {
	state := &d.dsdCatalog
	state.mu.Lock()
	defer state.mu.Unlock()
	limit, found := state.limits[category]
	return limit.pages, found && time.Since(limit.updatedAt) < 15*time.Minute
}

// fetchDSDPage loads one category page; sortBy is the panel 排序
// selection (MacCMS show/by route: time/hits/score), empty for the
// default type listing.
func (d *Downloader) fetchDSDPage(ctx context.Context, page int, category nativeCategory, query string) ([]Drama, bool, error) {
	return d.fetchDSDPageSorted(ctx, page, category, query, "")
}

func (d *Downloader) fetchDSDPageSorted(ctx context.Context, page int, category nativeCategory, query, sortBy string) ([]Drama, bool, error) {
	limitKey := category.ID + "|" + sortBy
	if query == "" && page > 1 {
		limit, known := d.dsdPageLimit(limitKey)
		if !known {
			if _, _, err := d.fetchDSDPageSorted(ctx, 1, category, "", sortBy); err != nil {
				return nil, false, err
			}
			limit, known = d.dsdPageLimit(limitKey)
		}
		if known && page > limit {
			return []Drama{}, false, nil
		}
	}
	site := d.providerBaseURL(sourceDSD)
	address := fmt.Sprintf("%s/index.php/vod/type/id/%s/page/%d.html", site, category.ID, page)
	if sortBy != "" {
		address = fmt.Sprintf("%s/index.php/vod/show/id/%s/by/%s/page/%d.html", site, category.ID, sortBy, page)
	}
	if query != "" {
		address = site + "/index.php/vod/search.html?" + url.Values{"wd": {query}, "page": {strconv.Itoa(page)}}.Encode()
	}
	document, address, err := d.fetchProviderPage(ctx, address, site+"/", dsdUserAgent)
	if err != nil {
		return nil, false, err
	}
	items, err := parseDSDCards(document, address, category.Name)
	if err != nil {
		return nil, false, err
	}
	enrichCatalogEpisodeCounts(ctx, sourceDSD, items, func(itemCtx context.Context, sourceID string) (int, error) {
		detail, chapters, err := d.fetchDSDDetail(itemCtx, sourceID)
		if err != nil {
			return 0, err
		}
		if count := nunuyyDramaEpisodeCount(detail); count > len(chapters) {
			return count, nil
		}
		return len(chapters), nil
	})
	if len(items) == 0 && providerHTMLFirstClass(document, "video-contaner", "nvyou-wrap", "van-list", "search-page", "lists") == nil {
		return nil, false, errors.New("帝果未提供內容清單，頁面可能已變更")
	}
	pages, err := dsdPagination(document, address, category.ID, query, page)
	if err != nil {
		return nil, false, err
	}
	if len(items) == 0 && pages > page {
		return nil, false, errors.New("帝果未提供預期的影片項目，請重試")
	}
	if query == "" {
		state := &d.dsdCatalog
		state.mu.Lock()
		if state.limits == nil {
			state.limits = map[string]dsdPageLimit{}
		}
		state.limits[limitKey] = dsdPageLimit{pages: pages, updatedAt: time.Now()}
		state.mu.Unlock()
	}
	return items, pages > page, nil
}

func (d *Downloader) fetchDSDCatalogPage(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	return d.fetchDSDCatalogPageFiltered(ctx, page, category, query, nil)
}

func (d *Downloader) fetchDSDCatalogPageFiltered(ctx context.Context, page int, category, query string, filters map[string]string) ([]Drama, bool, error) {
	sortBy := ""
	if query == "" {
		switch filters["sort"] {
		case "time", "hits", "score":
			sortBy = filters["sort"]
		}
	}
	if page < 1 || page > 1000000 || len(query) > 1024 || category != "" && !webProviderNumericID.MatchString(category) {
		return nil, false, errors.New("帝果目錄查詢參數無效")
	}
	if query != "" {
		return d.fetchDSDPage(ctx, page, nativeCategory{}, query)
	}
	categories, err := d.fetchDSDCategories(ctx, false)
	if err != nil {
		return nil, false, err
	}
	if category != "" {
		for _, item := range categories {
			if item.ID == category {
				return d.fetchDSDPageSorted(ctx, page, item, "", sortBy)
			}
		}
		return nil, false, errors.New("帝果分類已變更，請重新整理分類")
	}
	type result struct {
		items []Drama
		more  bool
		err   error
	}
	results := make([]result, len(categories))
	slots := make(chan struct{}, 2)
	var group sync.WaitGroup
	for index, category := range categories {
		group.Add(1)
		go func(index int, category nativeCategory) {
			defer group.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				results[index].err = ctx.Err()
				return
			}
			results[index].items, results[index].more, results[index].err = d.fetchDSDPageSorted(ctx, page, category, "", sortBy)
		}(index, category)
	}
	group.Wait()
	items := []Drama{}
	seen := map[string]bool{}
	var failures []error
	hasMore, count := false, 0
	for index, result := range results {
		hasMore = hasMore || result.more || result.err != nil
		count = max(count, len(result.items))
		if result.err != nil {
			failures = append(failures, fmt.Errorf("%s：%w", categories[index].Name, result.err))
		}
	}
	for index := 0; index < count; index++ {
		for _, result := range results {
			if index < len(result.items) && !seen[result.items[index].ID] {
				item := result.items[index]
				seen[item.ID] = true
				items = append(items, item)
			}
		}
	}
	return items, hasMore, errors.Join(failures...)
}

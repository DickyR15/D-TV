package core

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"duanjuapp/native/jsworker"
)

// Bundled Manifest API 1 preset sources (kkys / fourkvm). The JS
// modules replace the former native adapters under the same source id and
// display name, are imported into pure_core/sources on first launch and
// force-enabled with no management UI, exactly like Hongguo. The host only
// grants approved-domain fetch, a bounded cache and pure utilities; module
// replies are re-validated before they become Drama/Chapter/providerMedia.

const (
	sourceFourKVM  = "fourkvm"
	sourceKKYS     = "kkys"
	sourceJisu     = "jisuzhuiju"
	sourceXYKK     = "xykk"
	sourceNunuyy   = "nunuyy"
	fourkvmBaseURL = "https://www.4kvm.net"
	kkysBaseURL    = "https://www.kkys25.com"
	xykkBaseURL    = "https://gitube.tv"
	nunuyyBaseURL  = "https://nnyy.in"
	// guipian retired 2026-12-17: site serves empty shell pages.
	guipianBaseURL = "https://guipianwu.com"
	// jisuzhuiju retired 2026-12-18: TLS completes, then empty reply /
	// no HTTP response on multiple networks; playback unverifiable.
	jisuBaseURL = "https://www.jisuzhuiju.com"
	// ddys/4kcz retired 2026-12-20 at Chen's direction (deleted, not
	// repaired further); identity/base URL retained only so saved
	// favorites/history resolve to the formal retired error.
	sourceDDYS  = "ddys"
	ddysBaseURL = "https://ddys.io"
	sourceCZ    = "4kcz"
	czBaseURL   = "https://www.4kcz.com"
)

func isManifestPresetSource(source string) bool {
	switch source {
	case sourceKKYS, sourceFourKVM, sourceXYKK, sourceNunuyy:
		return true
	}
	return false
}

func manifestSourceName(source string) string {
	switch source {
	case sourceFourKVM:
		return "4K影視"
	case sourceKKYS:
		return "可可影視"
	case sourceXYKK:
		return "劇兔"
	case sourceNunuyy:
		return "努努影院"
	}
	return source
}

func manifestSiteHost(source, host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	switch source {
	case sourceFourKVM:
		return host == "4kvm.net" || host == "www.4kvm.net"
	case sourceKKYS:
		switch host {
		case "kkys01.com", "www.kkys01.com", "kkys20.com", "www.kkys20.com", "kkys24.com", "www.kkys24.com",
			"kkys25.com", "www.kkys25.com", "kkys26.com", "www.kkys26.com":
			return true
		}
	case sourceXYKK:
		return host == "gitube.tv" || host == "www.gitube.tv" ||
			host == "xykk.tv" || host == "www.xykk.tv"
	case sourceNunuyy:
		return host == "nnyy.in" || host == "www.nnyy.in"
	}
	return false
}

// Process-wide module cache (search tokens, userlink, filter groups). Keys
// are namespaced by source inside the jsworker host; values never persist.
type manifestModuleCache struct {
	mu      sync.Mutex
	entries map[string]manifestModuleCacheEntry
}

type manifestModuleCacheEntry struct {
	value   string
	expires time.Time
}

var sharedManifestModuleCache = &manifestModuleCache{
	entries: map[string]manifestModuleCacheEntry{},
}

func (c *manifestModuleCache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || time.Now().After(entry.expires) {
		delete(c.entries, key)
		return "", false
	}
	return entry.value, true
}

func (c *manifestModuleCache) Set(key, value string, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= 256 {
		for existing, entry := range c.entries {
			if time.Now().After(entry.expires) {
				delete(c.entries, existing)
			}
		}
		if len(c.entries) >= 256 {
			return
		}
	}
	c.entries[key] = manifestModuleCacheEntry{value: value, expires: time.Now().Add(ttl)}
}

// invokeManifestPreset executes one manifest preset export through the same
// integrity/trust gate as the Hongguo preset, then returns the decoded reply.
func (d *Downloader) invokeManifestPreset(ctx context.Context, source, method string, args []any) (map[string]any, error) {
	var transport http.RoundTripper
	if d != nil && d.client != nil {
		transport = d.client.Transport
	}
	root := ""
	if d != nil {
		root = d.cfg.dataDir
	}
	reply, err := invokePureCoreModuleWithTransport(ctx, root, source, method, args, transport)
	if err != nil {
		formal := formalManifestError(source, err)
		// Catalog/detail failures must land in the diagnostic log
		// (source + method + formal error only, never URLs): a
		// blank-catalog report whose log held no catalog line
		// left the cause unprovable (小鴨看看 domain move,
		// Chen 2026-12-30).
		if d != nil {
			d.recordDiagnostic(diagnosticEvent{
				Level: "warn", Event: "catalog.manifest_error",
				Source:  source,
				Message: "method=" + method + " error=" + formal.Error(),
			})
		}
		return nil, formal
	}
	return reply, nil
}

// formalManifestError turns a module/host failure into user-facing copy:
// source display name instead of the module's internal name, Traditional
// Chinese for the modules' known messages, no JS stack frames (stripped in
// jsworker.moduleError) and no internal fetch codes. The CF_CHALLENGE coded
// error keeps its code so the UI can offer in-app verification.
func formalManifestError(source string, err error) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	if strings.Contains(text, "CF_CHALLENGE") {
		return err
	}
	name := manifestSourceName(source)
	switch {
	case strings.Contains(text, "DTV_FETCH_TIMEOUT"):
		return errors.New(name + "連線逾時，請稍後重試")
	case strings.Contains(text, "DTV_FETCH_DNS"):
		return errors.New(name + "目前網路無法解析站點位址，請切換網路後重試")
	case strings.Contains(text, "DTV_FETCH_"):
		return errors.New(name + "站點連線失敗，請稍後重試")
	}
	replacer := strings.NewReplacer(
		"KKYS", name, "4k影视", name, "4K影视", name, "4k影視", name,
		"没有分类", "分類無效，請重新整理分類",
		"没有找到这一部影片", "找不到這部影片",
		"这一部影片暂无可播放的线路", "這部影片暫無可播放線路",
		"这一部影片", "這部影片",
		"这一集缺少播放页地址", "這一集缺少播放頁位址",
		"这一集", "這一集",
		"播放页没有返回播放地址", "播放頁未回傳播放位址",
		"播放接口返回了异常内容", "播放介面回傳異常內容",
		"播放地址解析失败", "播放位址解析失敗",
		"没有返回可播放的清晰度", "未回傳可播放的清晰度",
		"缺少这一集的播放参数", "缺少這一集的播放參數",
		"人机验证", "人機驗證",
		"站点要求", "站點要求",
		"请完成", "請完成",
		"后重试", "後重試",
	)
	text = replacer.Replace(text)
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Replace(text, name+" ", name, 1)
	if text == "" {
		text = name + "暫時無法載入，請稍後重試"
	}
	return errors.New(text)
}

// normalizeManifestCategory cleans a module-supplied category label
// before it reaches the catalog cache or library: the anime category
// reads 動漫 (detail tags can carry 動畫/动画), the removed 影集 label
// maps to the source's series category, and free-form junk
// （影視/未分類） becomes empty instead of a chip.
func normalizeManifestCategory(source, category string) string {
	compact := strings.Join(strings.Fields(category), "")
	switch compact {
	case "動畫", "动画", "動漫", "动漫":
		return "動漫"
	case "影視", "影视", "未分類", "未分类":
		return ""
	case "影集":
		if source == sourceKKYS {
			return "連續劇"
		}
		if source == sourceFourKVM || source == sourceXYKK || source == sourceNunuyy {
			return "電視劇"
		}
	}
	return category
}

func manifestReplyItems(reply map[string]any, source string) []Drama {
	rows, _ := reply["items"].([]any)
	items := make([]Drama, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		body, err := json.Marshal(row)
		if err != nil {
			continue
		}
		var drama Drama
		if json.Unmarshal(body, &drama) != nil {
			continue
		}
		// Identity is host-owned: never trust a module-supplied source.
		sourceID := strings.TrimSpace(drama.SourceID)
		if sourceID == "" {
			if _, id, valid := splitProviderDramaID(drama.ID); valid {
				sourceID = id
			}
		}
		if sourceID == "" || drama.DisplayTitle() == "短剧" && strings.TrimSpace(drama.Title) == "" && strings.TrimSpace(drama.Name) == "" {
			continue
		}
		drama.ID = providerDramaID(source, sourceID)
		drama.Source = source
		drama.SourceID = sourceID
		drama.CategoryName = normalizeManifestCategory(source, drama.CategoryName)
		drama.Category = normalizeManifestCategory(source, drama.Category)
		if seen[drama.ID] {
			continue
		}
		seen[drama.ID] = true
		items = append(items, drama)
	}
	return items
}

// manifestFilterKeys is the per-source allowlist of filter group ids the
// host forwards to the module (kkys: sort/type/area/lang/year; fourkvm:
// areas/types/years/tags/sort — both verified against the live sites
// 2026-12-18). Anything else is rejected before it reaches the module.
func manifestFilterKeys(source string) map[string]bool {
	switch source {
	case sourceKKYS:
		return map[string]bool{"sort": true, "type": true, "area": true, "lang": true, "year": true}
	case sourceFourKVM:
		return map[string]bool{"areas": true, "types": true, "years": true, "tags": true, "sort": true}
	case sourceXYKK:
		return map[string]bool{"area": true, "sort": true, "year": true}
	case sourceNunuyy:
		return map[string]bool{"sort": true, "genre": true, "country": true, "year": true}
	}
	return nil
}

// validManifestFilters bounds a user filter selection: allowlisted keys,
// short values without separators that could break cache keys or URLs.
func validManifestFilters(source string, filters map[string]string) bool {
	keys := manifestFilterKeys(source)
	if keys == nil {
		return len(filters) == 0
	}
	if len(filters) > len(keys) {
		return false
	}
	for key, value := range filters {
		if !keys[key] || len(value) > 64 ||
			strings.ContainsAny(value, "|/\\\x00\r\n") {
			return false
		}
	}
	return true
}

func manifestFilterArg(filters map[string]string) any {
	active := map[string]any{}
	for key, value := range filters {
		if strings.TrimSpace(value) != "" {
			active[key] = value
		}
	}
	if len(active) == 0 {
		return nil
	}
	return active
}

func (d *Downloader) fetchManifestCatalogPage(ctx context.Context, source string, page int, category string, filters map[string]string) ([]Drama, bool, error) {
	reply, err := d.invokeManifestPreset(ctx, source, "catalogPage",
		[]any{page, category, manifestFilterArg(filters)})
	if err != nil {
		return nil, false, err
	}
	items := manifestReplyItems(reply, source)
	hasMore, _ := reply["hasMore"].(bool)
	return items, hasMore && len(items) > 0, nil
}

func (d *Downloader) fetchManifestCatalog(ctx context.Context, source string, page int, category, query string, filters map[string]string) ([]Drama, bool, error) {
	items, hasMore, err := d.fetchManifestCatalogRaw(ctx, source, page, category, query, filters)
	if skip, _ := ctx.Value(catalogCountSkipKey{}).(bool); err == nil && !skip &&
		source == sourceNunuyy && len(items) > 0 {
		d.enrichNunuyyCatalogCounts(ctx, items)
	}
	if err == nil && (source == sourceKKYS || source == sourceXYKK) && len(items) > 0 {
		// 可可/小鴨 remarks mix stated counts （全N集/更新至第N集）
		// with 已完結/HD中字/date-期 remarks that state none
		// (live 2026-12-26); backfill only the unknowns from
		// detail, bounded and cached. 電影/正片 cards are
		// already proven 1 and never fetched.
		enrichCatalogEpisodeCounts(ctx, source, items,
			func(itemCtx context.Context, sourceID string) (int, error) {
				detail, chapters, err := d.fetchManifestDetail(itemCtx, source, sourceID)
				if err != nil {
					return 0, err
				}
				return detailChapterEpisodeCount(detail, chapters), nil
			})
	}
	return items, hasMore, err
}

// 努努影院目錄卡沒有集數欄位（站方列表只有年份／地區，2026-12-26
// 真站核實四分類皆無集數文字）：電影固定 1 集，其餘分類原本留空、
// 海報卡不顯示共N集，點進詳情才有集數（Chen 2026-12-26）。目錄
// 回傳前以詳情集數補齊（並行有界、結果快取），失敗的作品維持
// 未知不捏造，目錄本身不因補齊失敗而失敗。補齊同時把詳情海報
// （/nnimg/）併入候選，目錄縮圖（/nnimg2/）是佔位圖時可換圖。
type nunuyyCountEntry struct {
	count     int
	cover     string
	expiresAt time.Time
}

var nunuyyCountCache sync.Map // sourceID -> nunuyyCountEntry

const (
	nunuyyCountCacheTTL   = 6 * time.Hour
	nunuyyEnrichWorkers   = 3
	nunuyyEnrichItemLimit = 12 * time.Second
)

func nunuyyDramaEpisodeCount(drama Drama) int {
	count := 0
	for _, value := range []any{drama.TotalEpisode, drama.EpisodeCount, drama.Episodes} {
		switch typed := value.(type) {
		case float64:
			if int(typed) > count {
				count = int(typed)
			}
		case int:
			if typed > count {
				count = typed
			}
		case string:
			if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil && parsed > count {
				count = parsed
			}
		}
	}
	return count
}

// enrichNunuyyCatalogCounts mirrors enrichCatalogEpisodeCounts:
// cache hits apply instantly, the listing waits at most
// catalogCountForegroundBudget, and the rest finish in the
// background into the count caches + persisted catalog rows
// (the old form held the catalog read for a full 8s whenever
// details were slow, and counts proven after the budget were
// lost with the read). Detail posters still merge into the
// cover candidates for counts proven inside the budget.
func (d *Downloader) enrichNunuyyCatalogCounts(ctx context.Context, items []Drama) {
	var pendingIndexes []int
	for index := range items {
		item := &items[index]
		if nunuyyDramaEpisodeCount(*item) > 0 || item.SourceID == "" {
			continue
		}
		if cached, ok := nunuyyCountCache.Load(item.SourceID); ok {
			if hit, valid := cached.(nunuyyCountEntry); valid &&
				time.Now().Before(hit.expiresAt) && hit.count > 0 {
				item.TotalEpisode, item.EpisodeCount = hit.count, hit.count
				if hit.cover != "" {
					item.CoverCandidates = nativeUniqueCoverAddresses(
						append(item.CoverCandidates, hit.cover)...)
				}
				continue
			}
			nunuyyCountCache.Delete(item.SourceID)
		}
		if count := cachedCatalogEpisodeCount(sourceNunuyy, item.SourceID); count > 0 {
			item.TotalEpisode, item.EpisodeCount = count, count
			continue
		}
		if catalogCountAttemptFailed(sourceNunuyy, item.SourceID) {
			continue
		}
		if len(pendingIndexes) >= catalogCountMaxPerPage {
			continue
		}
		if _, running := catalogCountInFlight.LoadOrStore(
			catalogCountKey(sourceNunuyy, item.SourceID), struct{}{}); running {
			continue
		}
		pendingIndexes = append(pendingIndexes, index)
	}
	if len(pendingIndexes) == 0 {
		return
	}
	type countResult struct {
		index int
		count int
		cover string
	}
	workCtx, workCancel := context.WithTimeout(
		context.Background(), 45*time.Second)
	workCtx = context.WithValue(workCtx, catalogCountFetchKey{}, true)
	results := make(chan countResult, len(pendingIndexes))
	jobs := make(chan int)
	var group sync.WaitGroup
	workers := nunuyyEnrichWorkers
	if workers > len(pendingIndexes) {
		workers = len(pendingIndexes)
	}
	for w := 0; w < workers; w++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				sourceID := items[index].SourceID
				itemCtx, cancel := context.WithTimeout(workCtx, nunuyyEnrichItemLimit)
				detail, chapters, err := d.fetchManifestDetail(itemCtx, sourceNunuyy, sourceID)
				if err != nil && strings.Contains(err.Error(), "HTTP 429") {
					// Rate-limited detail burst (Chen log
					// 2026-12-30): one delayed retry instead of
					// marking the count failed for the page.
					select {
					case <-time.After(2 * time.Second):
					case <-workCtx.Done():
					}
					detail, chapters, err = d.fetchManifestDetail(itemCtx, sourceNunuyy, sourceID)
				}
				cancel()
				catalogCountInFlight.Delete(catalogCountKey(sourceNunuyy, sourceID))
				if err != nil || len(chapters) == 0 {
					markCatalogCountFailed(sourceNunuyy, sourceID)
					continue
				}
				cover := ""
				for _, address := range nativeCoverAddressesFromDrama(detail) {
					cover = address
					break
				}
				nunuyyCountCache.Store(sourceID, nunuyyCountEntry{
					count: len(chapters), cover: cover,
					expiresAt: time.Now().Add(nunuyyCountCacheTTL),
				})
				rememberCatalogEpisodeCount(sourceNunuyy, sourceID, len(chapters))
				results <- countResult{index: index, count: len(chapters), cover: cover}
			}
		}()
	}
	go func() {
		for position, index := range pendingIndexes {
			select {
			case jobs <- index:
			case <-workCtx.Done():
				for _, rest := range pendingIndexes[position:] {
					catalogCountInFlight.Delete(
						catalogCountKey(sourceNunuyy, items[rest].SourceID))
				}
				close(jobs)
				group.Wait()
				close(results)
				return
			}
		}
		close(jobs)
		group.Wait()
		close(results)
	}()
	finishBackground := func() {
		go func() {
			for range results {
			}
			workCancel()
			persistProvenCatalogCounts(sourceNunuyy)
		}()
	}
	budget := time.NewTimer(catalogCountForegroundBudget)
	defer budget.Stop()
	remaining := len(pendingIndexes)
	for remaining > 0 {
		select {
		case result, open := <-results:
			if !open {
				workCancel()
				persistProvenCatalogCounts(sourceNunuyy)
				return
			}
			remaining--
			item := &items[result.index]
			item.TotalEpisode, item.EpisodeCount = result.count, result.count
			if result.cover != "" {
				item.CoverCandidates = nativeUniqueCoverAddresses(
					append(item.CoverCandidates, result.cover)...)
			}
		case <-budget.C:
			finishBackground()
			return
		case <-ctx.Done():
			finishBackground()
			return
		}
	}
	workCancel()
	persistProvenCatalogCounts(sourceNunuyy)
}

func (d *Downloader) fetchManifestCatalogRaw(ctx context.Context, source string, page int, category, query string, filters map[string]string) ([]Drama, bool, error) {
	if page < 1 {
		page = 1
	}
	if strings.TrimSpace(query) != "" {
		reply, err := d.invokeManifestPreset(ctx, source, "search", []any{page, query, nil})
		if err != nil {
			return nil, false, err
		}
		items := manifestReplyItems(reply, source)
		hasMore, _ := reply["hasMore"].(bool)
		return items, hasMore && len(items) > 0, nil
	}
	if category != "" {
		return d.fetchManifestCatalogPage(ctx, source, page, category, filters)
	}
	// 全部: aggregate every preset category at the same page (kkys has no
	// empty-category listing and fourkvm's home feed cannot page or take
	// filters). Partial failures surface as a warning alongside the items
	// that did load; only a total failure is an error.
	preset, ok := pureCorePresetByID(source)
	if !ok || len(preset.Categories) == 0 {
		return nil, false, errors.New(manifestSourceName(source) + "分類無效，請重新整理分類")
	}
	type result struct {
		items   []Drama
		hasMore bool
		err     error
	}
	results := make([]result, len(preset.Categories))
	slots := make(chan struct{}, 5)
	var group sync.WaitGroup
	for index, entry := range preset.Categories {
		group.Add(1)
		go func(index int, categoryID string) {
			defer group.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				results[index].err = ctx.Err()
				return
			}
			items, hasMore, err := d.fetchManifestCatalogPage(ctx, source, page, categoryID, filters)
			results[index] = result{items: items, hasMore: hasMore, err: err}
		}(index, entry.ID)
	}
	group.Wait()
	var items []Drama
	seen := map[string]bool{}
	hasMore := false
	var failures []error
	for _, entry := range results {
		if entry.err != nil {
			failures = append(failures, entry.err)
			continue
		}
		hasMore = hasMore || entry.hasMore
		for _, item := range entry.items {
			if seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			items = append(items, item)
		}
	}
	if len(items) == 0 && len(failures) > 0 {
		return nil, false, failures[0]
	}
	return items, hasMore && len(items) > 0, errors.Join(failures...)
}

type catalogFilterOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type catalogFilterGroup struct {
	ID      string                `json:"id"`
	Name    string                `json:"name"`
	Options []catalogFilterOption `json:"options"`
}

// manifestFilters asks the module for the filter groups it actually offers
// for a category. 全部 ("") uses the first preset category's groups: the
// option values (genre/area/language/year names for kkys, dimension ids
// for fourkvm) apply across the aggregated categories. Module replies are
// re-validated and bounded before they reach the UI.
// manifestFilters caches filter groups per source+category. A
// sort-only reply means the module's site fetch failed transiently
// (every manifest preset offers more groups when its page loads); it
// is returned as-is without an immediate retry — retrying at once
// only doubles the load on a site that just failed, notably
// a struggling site — and cached briefly so reopening
// the filter sheet does not hammer the site, while a full reply is
// cached longer.
type manifestFiltersCacheEntry struct {
	groups  []catalogFilterGroup
	expires time.Time
}

var manifestFiltersCache sync.Map // source|category -> manifestFiltersCacheEntry

const (
	manifestFiltersCacheTTL      = 30 * time.Minute
	manifestFiltersDegradedTTL   = time.Minute
	manifestFiltersCacheMaxItems = 64
)

func (d *Downloader) manifestFilters(ctx context.Context, source, category string) ([]catalogFilterGroup, error) {
	key := source + "|" + category
	if cached, ok := manifestFiltersCache.Load(key); ok {
		entry := cached.(manifestFiltersCacheEntry)
		if time.Now().Before(entry.expires) {
			return append([]catalogFilterGroup(nil), entry.groups...), nil
		}
		manifestFiltersCache.Delete(key)
	}
	groups, err := d.manifestFiltersOnce(ctx, source, category)
	if err != nil {
		return groups, err
	}
	ttl := manifestFiltersCacheTTL
	if len(groups) <= 1 {
		ttl = manifestFiltersDegradedTTL
	}
	count := 0
	manifestFiltersCache.Range(func(_, _ any) bool { count++; return true })
	if count < manifestFiltersCacheMaxItems {
		manifestFiltersCache.Store(key, manifestFiltersCacheEntry{
			groups:  append([]catalogFilterGroup(nil), groups...),
			expires: time.Now().Add(ttl),
		})
	}
	return groups, nil
}

func (d *Downloader) manifestFiltersOnce(ctx context.Context, source, category string) ([]catalogFilterGroup, error) {
	if category == "" {
		if preset, ok := pureCorePresetByID(source); ok && len(preset.Categories) > 0 {
			category = preset.Categories[0].ID
		}
	}
	reply, err := d.invokeManifestPreset(ctx, source, "filters", []any{category})
	if err != nil {
		return nil, err
	}
	keys := manifestFilterKeys(source)
	rows, _ := reply["items"].([]any)
	groups := make([]catalogFilterGroup, 0, len(rows))
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok || len(groups) >= 8 {
			continue
		}
		id, _ := row["id"].(string)
		name, _ := row["name"].(string)
		if !keys[id] || strings.TrimSpace(name) == "" {
			continue
		}
		optionRows, _ := row["options"].([]any)
		options := make([]catalogFilterOption, 0, len(optionRows))
		seen := map[string]bool{}
		for _, rawOption := range optionRows {
			option, ok := rawOption.(map[string]any)
			if !ok || len(options) >= 128 {
				continue
			}
			optionID, _ := option["id"].(string)
			optionName, _ := option["name"].(string)
			if seen[optionID] || strings.TrimSpace(optionName) == "" ||
				len(optionID) > 64 || strings.ContainsAny(optionID, "|/\\\x00\r\n") {
				continue
			}
			seen[optionID] = true
			options = append(options, catalogFilterOption{
				ID: optionID, Name: truncate(strings.TrimSpace(optionName), 32),
			})
		}
		if len(options) > 1 {
			groups = append(groups, catalogFilterGroup{
				ID: id, Name: truncate(strings.TrimSpace(name), 32), Options: options,
			})
		}
	}
	return groups, nil
}

// manifestSiteCastTag reads the preset detail contract's optional
// cast list ([{name: …}] or bare strings) into the shared 主演 tag.
func manifestSiteCastTag(rawDrama map[string]any) string {
	rows, _ := rawDrama["cast"].([]any)
	var names []string
	for _, row := range rows {
		switch typed := row.(type) {
		case map[string]any:
			// Candidate 努努影院 lists directors in the same cast
			// array with role 导演； only actors belong in 主演.
			if role, _ := typed["role"].(string); role == "导演" ||
				role == "導演" || role == "director" {
				continue
			}
			if name, _ := typed["name"].(string); name != "" {
				names = append(names, name)
			} else if name, _ := typed["actor"].(string); name != "" {
				names = append(names, name)
			}
		case string:
			names = append(names, typed)
		}
	}
	return siteCastTag(names)
}

func (d *Downloader) fetchManifestDetail(ctx context.Context, source, sourceID string) (Drama, []Chapter, error) {
	reply, err := d.invokeManifestPreset(ctx, source, "detail", []any{sourceID})
	if err != nil {
		return Drama{}, nil, err
	}
	rawDrama, _ := reply["drama"].(map[string]any)
	body, _ := json.Marshal(rawDrama)
	var drama Drama
	_ = json.Unmarshal(body, &drama)
	drama.ID = providerDramaID(source, sourceID)
	drama.Source = source
	drama.SourceID = sourceID
	// The preset detail contract carries site 主演 names in
	// drama.cast （可可 演員列 / 4K 資訊格主演 / 小鴨 detail__cast-line),
	// but Drama has no cast field, so the names were dropped on
	// unmarshal and the site-cast fallback never saw them (Chen
	// 2026-12-21 逐站主演檢查）. Fold them into the shared 主演 tag
	// unless the module already supplied one.
	if tag := manifestSiteCastTag(rawDrama); tag != "" {
		hasCastTag := false
		for _, existing := range drama.Tags {
			if strings.HasPrefix(strings.TrimSpace(existing), "主演") {
				hasCastTag = true
				break
			}
		}
		if !hasCastTag {
			drama.Tags = append(drama.Tags, tag)
		}
	}
	drama.CategoryName = normalizeManifestCategory(source, drama.CategoryName)
	drama.Category = normalizeManifestCategory(source, drama.Category)
	if drama.ChannelName == "" {
		drama.ChannelName = manifestSourceName(source)
	}
	rows, _ := reply["chapters"].([]any)
	chapters := make([]Chapter, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			continue
		}
		var chapter Chapter
		if json.Unmarshal(encoded, &chapter) != nil || strings.TrimSpace(chapter.ID) == "" {
			continue
		}
		if seen[chapter.ID] {
			continue
		}
		seen[chapter.ID] = true
		chapter.Source = source
		if chapter.Referer == "" {
			chapter.Referer = d.providerBaseURL(source) + "/"
		}
		chapters = append(chapters, chapter)
	}
	if len(chapters) == 0 {
		return drama, nil, errors.New(manifestSourceName(source) + "暫無可播放分集")
	}
	return drama, chapters, nil
}

// manifestMediaURL validates a module-returned media address: HTTPS public
// host only, no credentials/fragment. Media CDN hosts are site-chosen and
// cannot be allowlisted ahead of time, so the check is structural.
func manifestMediaURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || strings.ToLower(parsed.Scheme) != "https" ||
		parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return "", false
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") {
		return "", false
	}
	return parsed.String(), true
}

func manifestProviderMedia(reply map[string]any, source string) (providerMedia, error) {
	convert := func(row map[string]any) (providerMedia, bool) {
		rawURL, _ := row["url"].(string)
		address, ok := manifestMediaURL(rawURL)
		if !ok {
			return providerMedia{}, false
		}
		media := providerMedia{URL: address}
		if referer, _ := row["referer"].(string); referer != "" {
			if parsed, err := url.Parse(referer); err == nil &&
				strings.ToLower(parsed.Scheme) == "https" && parsed.Hostname() != "" &&
				parsed.User == nil {
				media.Referer = parsed.String()
			}
		}
		if quality, ok := verifiedPlanNumber(row["quality"]); ok &&
			quality > 0 && quality <= 10000 && quality == float64(int(quality)) {
			media.Quality = int(quality)
		}
		if label, _ := row["label"].(string); label != "" {
			media.Label = truncate(strings.Join(strings.Fields(label), " "), 32)
		}
		return media, true
	}
	// The primary row is not privileged: modules list every line in
	// variants (primary included), so an invalid primary address must
	// promote the first valid variant instead of failing the episode.
	rows := []map[string]any{reply}
	if variants, ok := reply["variants"].([]any); ok {
		for _, raw := range variants {
			if row, ok := raw.(map[string]any); ok {
				rows = append(rows, row)
			}
		}
	}
	var media providerMedia
	seen := map[string]bool{}
	for _, row := range rows {
		candidate, ok := convert(row)
		if !ok || seen[candidate.URL] {
			continue
		}
		seen[candidate.URL] = true
		if media.URL == "" {
			media = candidate
			continue
		}
		if len(media.Variants) >= 16 {
			break
		}
		media.Variants = append(media.Variants, candidate)
	}
	if media.URL == "" {
		return providerMedia{}, errors.New(manifestSourceName(source) + "播放地址無效")
	}
	return media, nil
}

func (d *Downloader) resolveManifestMedia(ctx context.Context, task Task) (providerMedia, error) {
	source := canonicalProviderSource(task.Chapter.Source)
	if !isManifestPresetSource(source) {
		source = sourceFromDramaID(task.DramaID)
	}
	if !isManifestPresetSource(source) {
		return providerMedia{}, errors.New("片源資訊無效，請重新整理詳情")
	}
	chapter := map[string]any{
		"id": task.Chapter.ID, "title": task.Chapter.Title,
		"pageUrl": task.Chapter.PageURL, "referer": task.Chapter.Referer,
		"source": source,
	}
	// Folded version lines （努努影院電影 HD中字／其他摺成 1 集正片）
	// ride as playbackVariants; dropping them here left resolveMedia
	// with only the primary slug, so a dead primary version could
	// not auto-switch to the folded lines.
	if len(task.Chapter.PlaybackVariants) > 0 {
		variants := make([]any, 0, len(task.Chapter.PlaybackVariants))
		for _, variant := range task.Chapter.PlaybackVariants {
			variants = append(variants, variant)
		}
		chapter["playbackVariants"] = variants
	}
	if task.Chapter.PlayLine != "" {
		chapter["playLine"] = task.Chapter.PlayLine
	}
	reply, err := d.invokeManifestPreset(ctx, source, "resolveMedia", []any{
		map[string]any{"dramaId": task.DramaID, "chapter": chapter},
	})
	if err != nil {
		return providerMedia{}, err
	}
	media, err := manifestProviderMedia(reply, source)
	if err != nil {
		return providerMedia{}, err
	}
	if source == sourceFourKVM {
		// 4KVM segment CDN returns 403 when any Referer is sent
		// (verified 2026-12-17); playlist and segments load without it.
		media.Referer = ""
		for i := range media.Variants {
			media.Variants[i].Referer = ""
		}
	} else if media.Referer == "" {
		media.Referer = d.providerBaseURL(source) + "/"
	}
	// Same web-media preparation as the former native adapters: prefetch
	// and validate the HLS playlist, fall back across variant routes, and
	// record duration. A dead primary line (e.g. kkys 403) must not block
	// a working variant.
	return d.prepareWebProviderMediaWithFallback(ctx, media, source, manifestSourceName(source))
}

var manifestCategoriesCache sync.Map // source -> []nativeCategory

func (d *Downloader) manifestCategories(ctx context.Context, source string) ([]nativeCategory, error) {
	if cached, ok := manifestCategoriesCache.Load(source); ok {
		return append([]nativeCategory(nil), cached.([]nativeCategory)...), nil
	}
	reply, err := d.invokeManifestPreset(ctx, source, "categories", []any{})
	if err != nil {
		return nil, err
	}
	// categories() returns a bare array, wrapped by the invoker reply shape.
	rows, _ := reply["items"].([]any)
	categories := make([]nativeCategory, 0, len(rows))
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, _ := row["id"].(string)
		name, _ := row["name"].(string)
		// Only preset-mirror categories are offered: a removed category
		// (fourkvm 綜藝) stays gone even if an older installed module
		// still lists it, and display names follow the mirror (動漫).
		mirror, valid := manifestMirrorCategory(source, id)
		if name == "" || id == "home" || !valid {
			continue
		}
		categories = append(categories, nativeCategory{ID: id, Name: mirror.Name})
	}
	if len(categories) == 0 {
		return nil, errors.New(manifestSourceName(source) + "分類暫時無法載入")
	}
	manifestCategoriesCache.Store(source, categories)
	return append([]nativeCategory(nil), categories...), nil
}

func manifestMirrorCategory(source, category string) (nativeCategory, bool) {
	preset, ok := pureCorePresetByID(source)
	if !ok {
		return nativeCategory{}, false
	}
	for _, entry := range preset.Categories {
		if entry.ID == category {
			return entry, true
		}
	}
	return nativeCategory{}, false
}

func validManifestCategory(source, category string) bool {
	if category == "" {
		return true
	}
	_, ok := manifestMirrorCategory(source, category)
	return ok
}

var _ = jsworker.ScriptLimit

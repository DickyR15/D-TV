package core

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"
)

const nativeCatalogTTL = 15 * time.Minute

// Expired category snapshots are eviction candidates only when disk pressure requires it.
// Active catalogs, failed/partial snapshots, base aggregates and deep pagination are retained.
const nativeCatalogRetention = 30 * 24 * time.Hour

type nativeCatalogState struct {
	UpdatedAt time.Time `json:"updatedAt"`
	Page      int       `json:"page"`
	HasMore   bool      `json:"hasMore"`
	Warning   string    `json:"warning,omitempty"`
}

type nativeCatalogDisk struct {
	Version         int                                  `json:"version"`
	Catalogs        map[string][]nativeDrama             `json:"catalogs"`
	States          map[string]nativeCatalogState        `json:"states"`
	Categories      map[string][]nativeCategory          `json:"categories,omitempty"`
	HongguoApp      *hongguoCatalogState                 `json:"hongguoApp,omitempty"`
	Recommendations map[string]nativeRecommendationState `json:"recommendations,omitempty"`
}

func (engine *nativeEngine) loadCatalogCache() {
	file, err := os.Open(filepath.Join(engine.directory, "catalogs.json"))
	if err != nil {
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, nativeCatalogMaxBytes+1))
	if err != nil || len(body) > nativeCatalogMaxBytes {
		return
	}
	var disk nativeCatalogDisk
	if json.Unmarshal(body, &disk) == nil && (disk.Version == 2 || disk.Version == 3) {
		if disk.Catalogs != nil {
			engine.catalogs = disk.Catalogs
			for _, items := range engine.catalogs {
				for index := range items {
					items[index] = migrateNativeDrama(items[index])
				}
			}
		}
		if disk.States != nil {
			engine.catalogStates = disk.States
		}
		engine.categoryOptions = disk.Categories
		engine.recommendations = make(map[string]nativeRecommendationState)
		for genre, state := range disk.Recommendations {
			if genre == state.Query.Genre && state.Query.validate() == nil && state.Page > 0 {
				engine.recommendations[genre] = state
			}
		}
		engine.hongguoCatalog = cloneHongguoCatalogState(disk.HongguoApp)
		if engine.downloader != nil {
			engine.downloader.restoreHongguoCatalog(disk.HongguoApp)
			if disk.HongguoApp != nil {
				engine.hongguoCatalog = engine.downloader.hongguoCatalogSnapshot()
			}
		}
		return
	}
	var legacy map[string][]nativeDrama
	if json.Unmarshal(body, &legacy) == nil && legacy != nil {
		engine.catalogs = legacy
		for _, items := range engine.catalogs {
			for index := range items {
				items[index] = migrateNativeDrama(items[index])
			}
		}
	}
}

func migrateNativeDrama(drama nativeDrama) nativeDrama {
	// Repair old catalog snapshots that stored source/sourceId separately or
	// left ID as a raw provider ID. Cached tiles must receive the same canonical
	// identity as freshly normalized catalog rows, otherwise DramaCover skips
	// the poster request permanently.
	if source, sourceID, valid := splitProviderDramaID(drama.ID); valid {
		drama.ID, drama.Source = providerDramaID(source, sourceID), source
		// Heitao may retire an old catalogue ID while preserving the same
		// title under a replacement provider ID. Keep that resolved SourceID
		// alias while retaining the original canonical app ID.
		if source != sourceHeitao || !webProviderNumericID.MatchString(strings.TrimSpace(drama.SourceID)) {
			drama.SourceID = sourceID
		}
	} else {
		source := canonicalProviderSource(drama.Source)
		sourceID := strings.TrimSpace(drama.SourceID)
		if sourceID == "" {
			sourceID = strings.TrimSpace(drama.ID)
		}
		if isHuangguoProviderSource(source) && sourceID != "" {
			drama.ID, drama.Source, drama.SourceID = providerDramaID(source, sourceID), source, sourceID
		}
	}
	if drama.Source == sourceDuoduo && (drama.Category == "影視" || drama.Category == "影视") {
		drama.Category = ""
	}
	if drama.MetadataSchema == 0 && drama.Source == sourceHuangdou && drama.VIP != nil && !*drama.VIP {
		drama.VIP = nil
	}
	drama.MetadataSchema = 1
	return drama
}

func (engine *nativeEngine) nativeCached(source string) nativeCatalogResult {
	source = canonicalProviderSource(source)
	engine.mu.Lock()
	defer engine.mu.Unlock()
	items := append([]nativeDrama{}, engine.catalogs[source]...)
	for index := range items {
		items[index].Cover = repairLegacyCoverURL(items[index])
	}
	state, found := engine.catalogStates[source]
	age := time.Since(state.UpdatedAt)
	result := nativeCatalogResult{
		Items: items, Page: max(1, state.Page), HasMore: !found || state.HasMore,
		Fresh:   len(items) > 0 && state.Warning == "" && !state.UpdatedAt.IsZero() && age >= 0 && age < nativeCatalogTTL,
		Warning: state.Warning,
	}
	if engine.catalogSaveError != nil {
		result.Warning = joinNativeWarnings(result.Warning, engine.catalogSaveError.Error())
		result.saveError = engine.catalogSaveError
		result.Fresh, result.HasMore = false, true
	}
	return result
}

func (engine *nativeEngine) nativeCachedPreview(source string) nativeCatalogResult {
	source = canonicalProviderSource(source)
	engine.mu.Lock()
	defer engine.mu.Unlock()

	all := engine.catalogs[source]
	limit := 30
	if engine.downloader != nil && engine.downloader.cfg.PageSize > 0 {
		limit = engine.downloader.cfg.PageSize
	}
	count := min(len(all), limit)
	items := append([]nativeDrama{}, all[:count]...)
	for index := range items {
		items[index].Cover = repairLegacyCoverURL(items[index])
	}

	state, found := engine.catalogStates[source]
	age := time.Since(state.UpdatedAt)
	result := nativeCatalogResult{
		Items: items,
		Page:  max(1, state.Page),
		// This is an initial paint-only snapshot, not a complete catalog. Disable
		// pagination briefly; nativeCached() supplies the real state immediately
		// after the full cache has been read.
		HasMore: false,
		Fresh: len(all) > 0 && state.Warning == "" && !state.UpdatedAt.IsZero() &&
			age >= 0 && age < nativeCatalogTTL,
		Warning: state.Warning,
	}
	if engine.catalogSaveError != nil {
		result.Warning = joinNativeWarnings(result.Warning, engine.catalogSaveError.Error())
		result.saveError = engine.catalogSaveError
		result.Fresh = false
	}
	if !found && len(all) == 0 {
		result.Fresh = false
	}
	return result
}

func mergeNativeCatalog(first, second []nativeDrama) []nativeDrama {
	items := append([]nativeDrama{}, first...)
	indices := make(map[string]int, len(items))
	for index, item := range items {
		indices[item.ID] = index
	}
	for _, item := range second {
		if index, found := indices[item.ID]; found {
			items[index] = mergeNativeDrama(items[index], item)
		} else {
			indices[item.ID] = len(items)
			items = append(items, item)
		}
	}
	// XMOREX poster binding was per listing page only: a poster
	// identity claimed on page 1 could reappear as another
	// card's primary/candidate on page 2 (or in the base
	// aggregate splice) and display duplicated after load-more
	// (#2985). Re-bind across the merged catalog.
	xmorexBindNativeCovers(items)
	return items
}

// xmorexBindNativeCovers enforces one canonical poster identity
// per XMOREX card across a merged catalog (pages / aggregate):
// the first card claiming an identity keeps it, a later card
// promotes its next unclaimed candidate or stays empty for
// detail repair, and candidates claimed by another card are
// pruned. Non-XMOREX rows are untouched.
func xmorexBindNativeCovers(items []nativeDrama) {
	// Batch rejection (#2986): an identity that is the primary
	// of two or more distinct XMOREX cards is shared ad/sidebar
	// artwork — reject it for every card, first included, so a
	// merged catalog / load-more page can never re-display the
	// whole row of one creative. Each card promotes its next
	// unshared candidate or stays empty for detail repair.
	primaryOwners := map[string]map[string]bool{}
	lists := make([][]string, len(items))
	for index := range items {
		item := &items[index]
		if canonicalProviderSource(item.Source) != sourceXMOREX {
			continue
		}
		for _, cover := range append([]string{item.Cover}, item.CoverCandidates...) {
			if cover == "" || providerCoverLooksLikePlaceholder(cover) {
				continue
			}
			lists[index] = append(lists[index], cover)
		}
		if len(lists[index]) > 0 {
			identity := xmorexCoverIdentity(lists[index][0])
			owners := primaryOwners[identity]
			if owners == nil {
				owners = map[string]bool{}
				primaryOwners[identity] = owners
			}
			owners[item.ID] = true
		}
	}
	for index := range items {
		if canonicalProviderSource(items[index].Source) != sourceXMOREX {
			continue
		}
		kept := lists[index][:0]
		for _, cover := range lists[index] {
			if len(primaryOwners[xmorexCoverIdentity(cover)]) > 1 {
				continue
			}
			kept = append(kept, cover)
		}
		lists[index] = kept
		if len(kept) == 0 {
			items[index].Cover, items[index].CoverCandidates = "", nil
		} else {
			items[index].Cover = kept[0]
			items[index].CoverCandidates = nil
			if len(kept) > 1 {
				items[index].CoverCandidates = kept[1:]
			}
		}
	}
	claimed := map[string]string{}
	primary := make([]string, len(items))
	for index := range items {
		item := &items[index]
		if canonicalProviderSource(item.Source) != sourceXMOREX {
			continue
		}
		for _, cover := range append([]string{item.Cover}, item.CoverCandidates...) {
			if cover == "" || providerCoverLooksLikePlaceholder(cover) {
				continue
			}
			identity := xmorexCoverIdentity(cover)
			if owner, taken := claimed[identity]; taken && owner != item.ID {
				continue
			}
			claimed[identity] = item.ID
			primary[index] = cover
			break
		}
	}
	for index := range items {
		item := &items[index]
		if canonicalProviderSource(item.Source) != sourceXMOREX {
			continue
		}
		if primary[index] == "" {
			item.Cover, item.CoverCandidates = "", nil
			continue
		}
		var candidates []string
		for _, cover := range item.CoverCandidates {
			if cover == "" || cover == primary[index] {
				continue
			}
			if owner, taken := claimed[xmorexCoverIdentity(cover)]; taken &&
				owner != item.ID {
				continue
			}
			candidates = append(candidates, cover)
		}
		item.Cover = primary[index]
		item.CoverCandidates = candidates
	}
}

func mergeNativeDrama(previous, fresh nativeDrama) nativeDrama {
	previous, fresh = migrateNativeDrama(previous), migrateNativeDrama(fresh)
	if previous.ID != "" && fresh.ID != previous.ID {
		return fresh
	}
	if fresh.Source == "" {
		fresh.Source = previous.Source
	}
	if fresh.SourceID == "" {
		fresh.SourceID = previous.SourceID
	}
	if fresh.Source == sourceHeitao && previous.Source == sourceHeitao {
		_, stableSourceID, valid := splitProviderDramaID(fresh.ID)
		previousProviderID := strings.TrimSpace(previous.SourceID)
		if valid && webProviderNumericID.MatchString(previousProviderID) &&
			previousProviderID != stableSourceID && fresh.SourceID == stableSourceID {
			// A later catalogue snapshot may still contain the retired ID.
			// Keep the already verified replacement until another detail lookup
			// provides a new, different provider ID.
			fresh.SourceID = previousProviderID
		}
	}
	if fresh.DoubanID == "" {
		fresh.DoubanID = previous.DoubanID
	}
	if fresh.IMDbID == "" {
		fresh.IMDbID = previous.IMDbID
	}
	if fresh.Title == "" || fresh.Title == "短剧" {
		fresh.Title = previous.Title
	} else if fresh.Title == "片名取得失敗" || fresh.Title == "片名获取失败" {
		if previous.Title != "" && previous.Title != "短剧" &&
			previous.Title != "片名取得失敗" && previous.Title != "片名获取失败" {
			fresh.Title = previous.Title
		}
	}
	if fresh.Description == "" {
		fresh.Description = previous.Description
	}
	// XMOREX/GetAV/5lxtv: the fresh row's cover is
	// authoritative and the previous cover/candidates never
	// resurrect (#2985/#2993, mirroring the Dart merge). An
	// empty fresh cover is poster binding deliberately dropping
	// unprovable/shared artwork; refilling it from the persisted
	// catalog cache (pre-fix wrong/shared posters) undid the
	// bind on every refresh, and appending the old cover as a
	// candidate let it resurface on primary load failure.
	strictCover := func(source string) bool {
		switch canonicalProviderSource(source) {
		case sourceXMOREX, sourceGetAV, source5lxtv:
			return true
		}
		return false
	}
	xmorexAuthoritative := strictCover(fresh.Source) ||
		strictCover(previous.Source)
	if !xmorexAuthoritative {
		// A placeholder/logo cover (lazy-load src, og:image
		// artwork) never overwrites a real poster, mirroring
		// the Dart merge.
		if providerCoverLooksLikePlaceholder(fresh.Cover) &&
			!providerCoverLooksLikePlaceholder(previous.Cover) {
			fresh.Cover = previous.Cover
		}
		if fresh.Cover == "" {
			fresh.Cover = previous.Cover
		}
	}
	candidateAddresses := append([]string{}, fresh.CoverCandidates...)
	if !xmorexAuthoritative {
		if previous.Cover != "" && previous.Cover != fresh.Cover &&
			!providerCoverLooksLikePlaceholder(previous.Cover) {
			candidateAddresses = append(candidateAddresses, previous.Cover)
		}
		candidateAddresses = append(candidateAddresses, previous.CoverCandidates...)
	}
	fresh.CoverCandidates = nil
	for _, address := range nativeUniqueCoverAddresses(candidateAddresses...) {
		if address != fresh.Cover && !providerCoverLooksLikePlaceholder(address) {
			fresh.CoverCandidates = append(fresh.CoverCandidates, address)
		}
	}
	if !xmorexAuthoritative {
		if fresh.FallbackCover == "" {
			fresh.FallbackCover = previous.FallbackCover
		}
		if fresh.ProviderFallbackCover == "" {
			fresh.ProviderFallbackCover = previous.ProviderFallbackCover
		}
	}
	// XMOREX (#2986): persisted fallback/provider-fallback
	// artwork is exactly where the shared ad creative survived
	// the catalog bind — load() served the cached fallback file
	// before the fresh primary. Previous fallbacks never carry
	// over; detail og:image repair re-derives bound artwork.
	if fresh.Category == "" || nativeGenericCategory(fresh.Category) && previous.Category != "" && !nativeGenericCategory(previous.Category) {
		fresh.Category = previous.Category
	}
	if fresh.Episodes == 0 {
		fresh.Episodes = previous.Episodes
	}
	if fresh.VIP == nil {
		fresh.VIP = previous.VIP
	}
	if fresh.Heat == "" {
		fresh.Heat = previous.Heat
	}
	if fresh.Views == "" {
		fresh.Views = previous.Views
	}
	if fresh.Score == "" {
		fresh.Score = previous.Score
	}
	if fresh.OnlineDate == "" {
		fresh.OnlineDate = previous.OnlineDate
	}
	if len(fresh.Tags) == 0 {
		fresh.Tags = previous.Tags
	}
	if fresh.ReleaseStatus == "" || fresh.ReleaseStatus == "unknown" {
		fresh.ReleaseStatus = previous.ReleaseStatus
	}
	if fresh.Badge == "" {
		fresh.Badge = previous.Badge
	}
	return fresh
}

func nativeGenericCategory(category string) bool {
	switch category {
	case "短剧", "真人剧", "漫剧", "AI剧", "AI 剧", "AI短剧", "AI 短剧", "AI漫剧", "AI 漫剧":
		return true
	}
	return false
}

// gimyLastCatalog returns the last complete gimyai listing for
// display after a failed update (Chen #2993): items exactly as
// last saved (never spliced with the failed fetch), not fresh,
// retryable (HasMore), with the failure as its warning. False
// when no complete listing was ever saved.
func (engine *nativeEngine) gimyLastCatalog(cacheKey, warning string) (nativeCatalogResult, bool) {
	cached := engine.nativeCached(cacheKey)
	if len(cached.Items) == 0 {
		return nativeCatalogResult{}, false
	}
	cached.Warning = joinNativeWarnings(warning, "暫時顯示上次內容，可重試")
	if cached.saveError != nil {
		cached.Warning = joinNativeWarnings(cached.Warning, cached.saveError.Error())
	}
	cached.Fresh = false
	cached.HasMore = true
	return cached, true
}

func (engine *nativeEngine) saveCatalogCache(source string, result *nativeCatalogResult) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	previous := engine.catalogs[source]
	state := engine.catalogStates[source]
	// gimyai chips are remote site listings: a page-1 refresh is the
	// complete current listing, so stale rows from earlier loads
	// (or other chips, via the base aggregate below) must not be
	// spliced back in — that produced duplicate titles with
	// mismatched posters/categories (Chen 2026-12-22). Same-id rows
	// still merge metadata; pagination restarts from the fresh page.
	baseSource, _, _ := strings.Cut(source, "|")
	// XMOREX chips （最近更新/無碼/素人） are likewise remote site
	// listings: splicing previous rows back into a page-1
	// refresh reintroduced stale rows carrying pre-fix
	// wrong/shared posters beside the fresh bound ones (#2985).
	remoteListing := baseSource == sourceGimyAI || baseSource == sourceXMOREX
	// gimyai update failure (Chen #2993): a warning result is an
	// incomplete fetch (partial/empty items beside an error), not
	// a new catalog. It must neither splice into nor discard the
	// last complete listing — the previous catalog stays exactly
	// as it was, the warning rides for display/retry, and only a
	// complete successful fetch below replaces it wholesale.
	// An empty page-1 result is likewise never a complete
	// listing while a previous one exists.
	if baseSource == sourceGimyAI && len(previous) > 0 &&
		(result.Warning != "" || (result.Page == 1 && len(result.Items) == 0)) {
		if result.Warning == "" {
			result.Warning = "目錄更新失敗，暫時顯示上次內容，可重試"
		}
		result.Items = append([]nativeDrama{}, previous...)
		result.Page = max(1, state.Page)
		result.HasMore = true
		result.Fresh = false
		state.HasMore = true
		state.Warning = result.Warning
		engine.catalogStates[source] = state
		err := engine.writeCatalogDiskLocked(source)
		result.saveError = err
		if err != nil {
			result.Warning = joinNativeWarnings(result.Warning, err.Error())
		}
		return err
	}
	var items []nativeDrama
	if result.Page == 1 {
		items = result.Items
		if len(previous) > 0 {
			old := make(map[string]nativeDrama, len(previous))
			for _, item := range previous {
				old[item.ID] = item
			}
			for index, item := range items {
				items[index] = mergeNativeDrama(old[item.ID], item)
			}
			if !remoteListing {
				fresh := make(map[string]bool, len(items))
				for _, item := range items {
					fresh[item.ID] = true
				}
				for _, item := range previous {
					if !fresh[item.ID] {
						items = append(items, item)
					}
				}
				result.Page = max(1, state.Page)
				if source != sourceHongguo && state.Page > 1 {
					result.HasMore = state.HasMore
				}
			}
			result.Items = items
		}
	} else {
		items = mergeNativeCatalog(previous, result.Items)
		if result.Page < state.Page {
			result.Page, result.HasMore = state.Page, state.HasMore
		}
	}
	xmorexBindNativeCovers(items)
	engine.catalogs[source] = items
	if result.hongguo != nil {
		engine.hongguoCatalog = cloneHongguoCatalogState(result.hongguo)
	}
	if result.Warning != "" {
		result.Page = max(1, state.Page)
		result.HasMore = true
	}
	state.Page, state.HasMore = result.Page, result.HasMore
	state.Warning = result.Warning
	if result.Warning == "" {
		state.UpdatedAt = time.Now()
		result.Fresh = true
	}
	engine.catalogStates[source] = state
	// Remote-listing sources keep 全部 as the site home aggregate
	// only; merging chip rows into it spliced category copies
	// (same title, other poster/category) into the aggregate.
	// XMOREX base aggregate still merges chip rows (no 全部 chip,
	// but aggregate/search read the base catalog); the merged
	// catalog is identity-bound in mergeNativeCatalog, and
	// same-id rows take the fresh authoritative cover.
	if base, _, categorized := strings.Cut(source, "|"); categorized &&
		(!remoteListing || baseSource == sourceXMOREX) {
		engine.catalogs[base] = mergeNativeCatalog(engine.catalogs[base], items)
	}
	err := engine.writeCatalogDiskLocked(source)
	result.saveError = err
	if err != nil {
		result.Warning = joinNativeWarnings(result.Warning, err.Error())
		result.Fresh, result.HasMore = false, true
	}
	return err
}

func (engine *nativeEngine) writeCatalogDiskLocked(protectedSources ...string) error {
	// Work against shallow map copies so a failed disk write never evicts data
	// from the live in-memory catalog. Catalog item slices are read-only here.
	catalogs := make(map[string][]nativeDrama, len(engine.catalogs))
	for source, items := range engine.catalogs {
		catalogs[source] = items
	}
	states := make(map[string]nativeCatalogState, len(engine.catalogStates))
	for source, state := range engine.catalogStates {
		states[source] = state
	}
	disk := nativeCatalogDisk{
		Version: 3, Catalogs: catalogs, States: states,
		Categories: engine.categoryOptions, HongguoApp: engine.hongguoCatalog,
		Recommendations: engine.recommendations,
	}
	body, err := json.Marshal(disk)
	pruned := false
	if err == nil && len(body) > nativeCatalogMaxBytes {
		protected := make(map[string]bool, len(protectedSources))
		for _, source := range protectedSources {
			protected[source] = true
		}
		cutoff := time.Now().Add(-nativeCatalogRetention)
		var candidates []string
		for source := range catalogs {
			// Base aggregates are the durable combined library. Only evict a
			// category-specific snapshot when it is known to be old and complete.
			if protected[source] || !strings.Contains(source, "|") {
				continue
			}
			state, found := states[source]
			if !found || state.UpdatedAt.IsZero() || !state.UpdatedAt.Before(cutoff) ||
				state.Warning != "" || state.Page > 500 {
				continue
			}
			candidates = append(candidates, source)
		}
		sort.Slice(candidates, func(i, j int) bool {
			return states[candidates[i]].UpdatedAt.Before(states[candidates[j]].UpdatedAt)
		})
		for _, source := range candidates {
			delete(catalogs, source)
			delete(states, source)
			pruned = true
			body, err = json.Marshal(disk)
			if err != nil || len(body) <= nativeCatalogMaxBytes {
				break
			}
		}
		if err == nil && len(body) > nativeCatalogMaxBytes {
			err = errNativeCatalogLimit
		}
	}
	if err == nil {
		err = writeNativeCacheFile(filepath.Join(engine.directory, "catalogs.json"), body)
	}
	if err == nil && pruned {
		// Publish the eviction only after the replacement file is durable.
		engine.catalogs, engine.catalogStates = catalogs, states
	}
	engine.catalogSaveError = nativeSaveError("剧库", err)
	if err == nil {
		engine.finishCatalogSaveLocked()
	} else {
		engine.markCatalogSavePendingLocked()
	}
	return engine.catalogSaveError
}

func writeNativeCacheFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".cache-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, writeErr := temporary.Write(data)
	if writeErr == nil {
		writeErr = temporary.Sync()
	}
	closeErr := temporary.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temporary.Name(), path)
}

func (engine *nativeEngine) saveDetailMetadata(drama nativeDrama) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	changed := false
	for _, items := range engine.catalogs {
		for index := range items {
			if items[index].ID != drama.ID {
				continue
			}
			merged := mergeNativeDrama(items[index], drama)
			// Detail lookups happen on every poster open. Do not synchronously
			// rewrite (and fsync) the whole catalogs.json when nothing changed.
			if reflect.DeepEqual(items[index], merged) {
				continue
			}
			items[index] = merged
			changed = true
		}
	}
	if changed {
		return engine.writeCatalogDiskLocked()
	}
	return nil
}

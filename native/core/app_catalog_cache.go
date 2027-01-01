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

// nativeCatalogCacheEpoch stamps every persisted catalog/cover
// cache generation. Chen 2026-12-22 asked whether restricted /
// browser-imported sources read an old cache and show wrong
// posters: catalogs.json carried only a format version (2/3,
// plus a legacy bare map), so rows bound by an older parser
// (wrong poster under a title, cross-category copies, shared
// rail artwork) survived every upgrade and mergeNativeDrama
// refilled fresh rows from them. Bumping this epoch drops the
// persisted catalogs, category menus, cover-repair addresses
// and cover image files of the audited sources exactly once;
// favorites/history (user data, separate store) are untouched,
// and Jable — device-verified normal — is excluded from every
// purge/key change so its path is byte-identical.
// Epoch 2 (Chen gimyai poster->wrong-work report): rows bound
// before the card/detail identity check could carry one work's
// title/poster under another work's id even after epoch 1;
// purge the audited sources once more.
// Epoch 3 (Chen 2027-01-01 chaoliu duplicated posters still
// showing after the imgstream2/1v.jpg fix): rows and cover
// files bound to the site logo by older builds survived the
// upgrade in the persisted catalog/cover caches; purge the
// audited sources once more so every card rebinds fresh.
// Epoch 4 (Chen 2027-01-01 chaoliu detail 300MIUM-390 and
// many works still showing the ring): detail/catalog
// candidates could still bind the logo before the candidate
// filter and large-image pixel check; purge once more so no
// pre-filter binding survives.
const nativeCatalogCacheEpoch = 4

// nativePosterBoundSource: adult restricted sources plus
// gimyai, whose poster spliced across works in cache merges
// (Chen: 《快樂老家第二季》 poster opened another work) — its
// fresh cover is authoritative and shared artwork is rejected
// exactly like the adult rule. Jable stays excluded.
func nativePosterBoundSource(source string) bool {
	return nativeAdultPosterSource(source) ||
		canonicalProviderSource(source) == sourceGimyAI
}

// nativeAdultPosterSource reports restricted adult sources
// whose poster must be bound to the current card only (the
// XMOREX/GetAV/5lxtv strict rule, generalized 2026-12-22):
// a persisted fallback/repair/candidate address from an older
// build or another category must never answer for the fresh
// row. Jable is deliberately absent (verified normal, audit
// only).
func nativeAdultPosterSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceMissAV, sourcePPP, sourceMadou, sourceChaoliu,
		source7MMTV, sourceAV123, sourceRou,
		sourceXMOREX, sourceSex8zy, sourceGetAV, source5lxtv,
		sourceJavrate, sourceHuaduys, sourceXO, sourceShise:
		return true
	}
	return false
}

// nativeCacheEpochPurgeSource reports sources whose persisted
// catalog/cover caches are dropped when the epoch advances:
// every restricted source except Jable, plus the
// browser-imported / new general sources (ppnix, gimyai,
// maple) whose parsers changed repeatedly in 1.0.12.
func nativeCacheEpochPurgeSource(source string) bool {
	if nativeAdultPosterSource(source) {
		return true
	}
	switch canonicalProviderSource(source) {
	case sourceHuangju, sourceYeguo, sourceJinguo, sourceDSD,
		sourceHuangguoVideo, sourceHuangguoAI,
		sourcePPNix, sourceGimyAI, sourceMaple:
		return true
	}
	return false
}

// nativeRemoteListingSource reports sources whose chips are
// remote site listings (the gimyai/XMOREX rule, generalized):
// a page-1 refresh is the complete current listing, so stale
// rows from earlier loads or other chips must not be spliced
// back in, categorized rows must not merge into the base
// aggregate, and a failed/partial update keeps the last
// complete listing exactly as saved. The restricted
// short-drama sources keep their accumulating library
// semantics; Jable is excluded (verified normal).
func nativeRemoteListingSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceGimyAI, sourceXMOREX, sourceMissAV, sourcePPP,
		sourceMadou, sourceChaoliu, source7MMTV,
		sourceAV123, sourceRou, sourceSex8zy, sourcePPNix,
		sourceMaple, sourceShise:
		return true
	}
	return false
}

// Expired category snapshots are eviction candidates only when disk pressure requires it.
// Active catalogs, failed/partial snapshots, base aggregates and deep pagination are retained.
const nativeCatalogRetention = 30 * 24 * time.Hour

type nativeCatalogState struct {
	UpdatedAt time.Time `json:"updatedAt"`
	Page      int       `json:"page"`
	HasMore   bool      `json:"hasMore"`
	Warning   string    `json:"warning,omitempty"`
	// CountsIncomplete: a backfill source's catalog still has
	// cards with no proven episode count (background tail
	// running or detail attempts failing). It is a partial
	// result and must not be served/reused as fresh, or counts
	// proven later never reach the cards (Chen ppnix device
	// 51960192617: 集數進詳情才顯示、切源回來又消失）.
	CountsIncomplete bool `json:"countsIncomplete,omitempty"`
	// PagerVerified: the terminal page (Page>1, HasMore=false)
	// was landed by a build that merges its items into the
	// catalog, so the terminal state is proven exhausted.
	// States persisted by older builds carry no flag: a
	// terminal Page=2 state from them is indistinguishable
	// from the 韓小圈韓國動漫 poison (a dedupe-collapsed page 2
	// persisted Page=2/HasMore=false while its works never
	// landed), so it must revalidate against the fresh page-1
	// pager instead of being served fresh / inherited.
	PagerVerified bool `json:"pagerVerified,omitempty"`
}

// terminalPagerNeedsRevalidation reports a persisted terminal
// pager that no current build proved: Page=2 is exactly the
// collapsed-next-page shape, and serving it fresh for the
// catalog TTL suppressed the page-1 fetch whose save would
// heal it (Chen +1688: 韓國動漫 still showed no more works
// on first open). Remote-listing sources replace their
// listing on page 1 and never inherit a terminal pager, and
// hongguo keeps its own cursor semantics; both are exempt.
func terminalPagerNeedsRevalidation(key string, state nativeCatalogState) bool {
	if state.Page != 2 || state.HasMore || state.PagerVerified {
		return false
	}
	base, _, _ := strings.Cut(key, "|")
	base = canonicalProviderSource(base)
	return base != sourceHongguo && !nativeRemoteListingSource(base)
}

type nativeCatalogDisk struct {
	Version         int                                  `json:"version"`
	Epoch           int                                  `json:"epoch,omitempty"`
	Catalogs        map[string][]nativeDrama             `json:"catalogs"`
	States          map[string]nativeCatalogState        `json:"states"`
	Categories      map[string][]nativeCategory          `json:"categories,omitempty"`
	HongguoApp      *hongguoCatalogState                 `json:"hongguoApp,omitempty"`
	Recommendations map[string]nativeRecommendationState `json:"recommendations,omitempty"`
}

// purgeStaleEpochCatalogs drops persisted catalogs, states and
// category menus of audited sources written before the current
// cache epoch. Keys are `source` or `source|category`; the
// base source decides. Other sources (hongguo, general,
// Jable) keep their caches untouched.
func (engine *nativeEngine) purgeStaleEpochCatalogs() {
	for key := range engine.catalogs {
		base, _, _ := strings.Cut(key, "|")
		if nativeCacheEpochPurgeSource(base) {
			delete(engine.catalogs, key)
		}
	}
	for key := range engine.catalogStates {
		base, _, _ := strings.Cut(key, "|")
		if nativeCacheEpochPurgeSource(base) {
			delete(engine.catalogStates, key)
		}
	}
	for key := range engine.categoryOptions {
		if nativeCacheEpochPurgeSource(key) {
			delete(engine.categoryOptions, key)
		}
	}
}

// dropUnknownSourceCatalogs removes persisted catalogs, states
// and category menus whose base source this build no longer
// knows (a removed source keeps no retired identity, so its
// rebuildable cache must not linger or resurface). Retired
// sources that keep an identity for old records are known
// provider sources and keep their caches.
func (engine *nativeEngine) dropUnknownSourceCatalogs() {
	for key := range engine.catalogs {
		base, _, _ := strings.Cut(key, "|")
		if !isHuangguoProviderSource(base) {
			delete(engine.catalogs, key)
		}
	}
	for key := range engine.catalogStates {
		base, _, _ := strings.Cut(key, "|")
		if !isHuangguoProviderSource(base) {
			delete(engine.catalogStates, key)
		}
	}
	for key := range engine.categoryOptions {
		if !isHuangguoProviderSource(key) {
			delete(engine.categoryOptions, key)
		}
	}
}

// dropMissAVNonWorkRows removes the 升級 VIP / 我的影片收藏
// account-link cards an older parser persisted (Chen
// 2026-12-23): the parse/detail guards stop new rows, but a
// cached catalog must not keep showing the fake work until its
// next refresh. MissAV rows only; favorites/history are user
// data and untouched (the detail guard refuses to reopen the
// account page as a work).
func (engine *nativeEngine) dropMissAVNonWorkRows() {
	for key, items := range engine.catalogs {
		base, _, _ := strings.Cut(key, "|")
		if canonicalProviderSource(base) != sourceMissAV {
			continue
		}
		kept := items[:0]
		for _, item := range items {
			if adultMissAVNonWorkSlug(item.SourceID) ||
				adultMissAVNonWorkTitle(item.Title) {
				continue
			}
			kept = append(kept, item)
		}
		engine.catalogs[key] = kept
	}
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
			engine.dropMissAVNonWorkRows()
		}
		if disk.States != nil {
			engine.catalogStates = disk.States
		}
		engine.categoryOptions = disk.Categories
		engine.dropUnknownSourceCatalogs()
		if disk.Epoch < nativeCatalogCacheEpoch {
			engine.purgeStaleEpochCatalogs()
		}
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
		engine.dropMissAVNonWorkRows()
		engine.dropUnknownSourceCatalogs()
		// The legacy bare-map format predates every epoch.
		engine.purgeStaleEpochCatalogs()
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
	// Cached rows froze the pre-badge-fix pair (episodes>0 with a
	// masking 4k/完結/VIP badge, or episodes=0 with the count
	// only inside the badge text); re-resolve on load so an
	// upgrade self-heals without dropping posters.
	if drama.Episodes <= 0 {
		if count := cachedCatalogEpisodeCount(drama.Source, drama.SourceID); count > 0 {
			drama.Episodes = count
			drama.EpisodesVerified = true
		}
	}
	drama.Episodes, drama.Badge = resolveCatalogEpisodeBadge(
		drama.Source, drama.Category, "", drama.Badge, drama.Episodes)
	// Cached rows froze the site alias title （訊號2）; known /
	// detail-proven corrections heal on load.
	applyTitleCorrection(&drama)
	drama.MetadataSchema = 1
	return drama
}

func (engine *nativeEngine) nativeCached(source string) nativeCatalogResult {
	source = canonicalProviderSource(source)
	engine.mu.Lock()
	items := append([]nativeDrama{}, engine.catalogs[source]...)
	for index := range items {
		items[index].Cover = repairLegacyCoverURL(items[index])
	}
	// Rows frozen with episodes=0 by an older build or a partial
	// backfill heal from counts proven this session (detail
	// visits / backfill) instead of waiting out the catalog TTL.
	applyCatalogCountCache(items)
	state, found := engine.catalogStates[source]
	age := time.Since(state.UpdatedAt)
	result := nativeCatalogResult{
		Items: items, Page: max(1, state.Page), HasMore: !found || state.HasMore,
		// Still-unknown counts (after healing from proven ones
		// above) keep the catalog not-fresh: the caller re-reads
		// instead of reusing this partial listing, so a count
		// proven by the background tail or an opened detail
		// shows on return. Once every card is proven the same
		// rows are fresh again without waiting out the TTL.
		Fresh: len(items) > 0 && state.Warning == "" && !state.UpdatedAt.IsZero() && age >= 0 && age < nativeCatalogTTL &&
			!terminalPagerNeedsRevalidation(source, state) &&
			!(catalogCountsBlockFresh(source) && catalogCountsIncomplete(source, items)),
		Warning: state.Warning,
	}
	if engine.catalogSaveError != nil {
		result.Warning = joinNativeWarnings(result.Warning, engine.catalogSaveError.Error())
		result.saveError = engine.catalogSaveError
		result.Fresh, result.HasMore = false, true
	}
	engine.mu.Unlock()
	// 愛看 cached listing paints first; still-unknown counts
	// keep proving in the background (restart-safe: a fresh
	// cached catalog no longer triggers a listing re-read, so
	// this kick is what restarts the heal). Dedup/negative
	// cache inside the backfill prevent fetch storms.
	engine.kickIkanbotCountBackfill(source, items)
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
	applyCatalogCountCache(items)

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
			age >= 0 && age < nativeCatalogTTL &&
			!terminalPagerNeedsRevalidation(source, state) &&
			!(catalogCountsBlockFresh(source) && state.CountsIncomplete),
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
	// Poster binding was per listing page only: a poster
	// identity claimed on page 1 could reappear as another
	// card's primary/candidate on page 2 (or in the base
	// aggregate splice) and display duplicated after load-more
	// (#2985). Re-bind across the merged catalog.
	bindNativeCovers(items)
	// 韓小圈 cross-page duplicate listings (same work, second
	// id on a later page) collapse here; other sources keep
	// every row.
	items = dedupeHanxiaoquanNativeRows(items)
	return items
}

// bindNativeCovers enforces one canonical poster identity
// per adult restricted card across a merged catalog (pages /
// aggregate; XMOREX rule generalized 2026-12-22, Jable
// excluded):
// the first card claiming an identity keeps it, a later card
// promotes its next unclaimed candidate or stays empty for
// detail repair, and candidates claimed by another card are
// pruned. Non-XMOREX rows are untouched.
func bindNativeCovers(items []nativeDrama) {
	// Batch rejection (#2986): an identity that is the primary
	// of two or more distinct cards is shared ad/sidebar
	// artwork — reject it for every card, first included, so a
	// merged catalog / load-more page can never re-display the
	// whole row of one creative. Each card promotes its next
	// unshared candidate or stays empty for detail repair.
	primaryOwners := map[string]map[string]bool{}
	lists := make([][]string, len(items))
	for index := range items {
		item := &items[index]
		if !nativePosterBoundSource(item.Source) {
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
		if !nativePosterBoundSource(items[index].Source) {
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
		if !nativePosterBoundSource(item.Source) {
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
		if !nativePosterBoundSource(item.Source) {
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
	if fresh.OriginalTitle == "" {
		fresh.OriginalTitle = previous.OriginalTitle
	}
	applyTitleCorrection(&fresh)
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
	strictCover := nativePosterBoundSource
	xmorexAuthoritative := strictCover(fresh.Source) ||
		strictCover(previous.Source)
	if xmorexAuthoritative &&
		providerCoverLooksLikePlaceholder(fresh.Cover) &&
		!providerCoverLooksLikePlaceholder(previous.Cover) {
		// A placeholder/logo copy is parser junk, not a
		// binding drop: the same work's real poster survives
		// it (123AV logo). An empty fresh cover still clears.
		fresh.Cover = previous.Cover
	}
	if fresh.Cover == "" && previous.Cover != "" &&
		!providerCoverLooksLikePlaceholder(previous.Cover) &&
		(canonicalProviderSource(fresh.Source) == sourceSex8zy ||
			canonicalProviderSource(previous.Source) == sourceSex8zy ||
			canonicalProviderSource(fresh.Source) == sourceMadou ||
			canonicalProviderSource(previous.Source) == sourceMadou) {
		// sex8zy catalog posters bind by the work id in the
		// thumb anchor itself, so a detail answer with no
		// bound poster is missing metadata, not a binding
		// drop: the catalog poster for this same id survives
		// (Chen 2026-12-23: 目錄海報正常，進詳情頁海報消失）.
		// Other strict sources keep the clearing rule.
		fresh.Cover = previous.Cover
	}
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
		fresh.EpisodesVerified = fresh.EpisodesVerified || previous.EpisodesVerified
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
	// Episodes/badge merge independently above (detail count +
	// catalog status badge); re-resolve so the poster never shows
	// only 4K/完結/VIP while a real count exists (Chen 2026-12-26).
	fresh.Episodes, fresh.Badge = resolveCatalogEpisodeBadge(
		fresh.Source, fresh.Category, "", fresh.Badge, fresh.Episodes)
	if fresh.DurationSec == 0 {
		fresh.DurationSec = previous.DurationSec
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

// gimyLastCatalog returns the last complete remote listing for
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
	// Remote-listing chips (gimyai/XMOREX rule generalized
	// 2026-12-22 to the adult restricted + ppnix/maple
	// listings): a page-1 refresh is the complete current
	// listing, so stale rows from earlier loads (or other
	// chips, via the base aggregate below) must not be spliced
	// back in — that produced duplicate titles with mismatched
	// posters/categories (Chen 2026-12-22) and reintroduced
	// pre-fix wrong/shared posters beside the fresh bound ones
	// (#2985). Same-id rows still merge metadata; pagination
	// restarts from the fresh page.
	baseSource, _, _ := strings.Cut(source, "|")
	remoteListing := nativeRemoteListingSource(baseSource)
	// Update failure (Chen #2993): a warning result is an
	// incomplete fetch (partial/empty items beside an error), not
	// a new catalog. It must neither splice into nor discard the
	// last complete listing — the previous catalog stays exactly
	// as it was, the warning rides for display/retry, and only a
	// complete successful fetch below replaces it wholesale.
	// An empty page-1 result is likewise never a complete
	// listing while a previous one exists.
	if remoteListing && len(previous) > 0 &&
		(result.Warning != "" || (result.Page == 1 && len(result.Items) == 0)) {
		if result.Warning == "" {
			result.Warning = "目錄更新失敗，暫時顯示上次內容，可重試"
		}
		result.Items = append([]nativeDrama{}, previous...)
		// The last complete listing still heals from counts
		// proven since it was saved (detail visits / backfill).
		applyCatalogCountCache(result.Items)
		result.Page = max(1, state.Page)
		result.HasMore = true
		result.Fresh = false
		state.HasMore = true
		state.PagerVerified = false
		state.Warning = result.Warning
		state.CountsIncomplete = catalogCountsIncomplete(baseSource, result.Items)
		engine.catalogStates[source] = state
		err := engine.scheduleCatalogWriteLocked(source)
		result.saveError = err
		if err != nil {
			result.Warning = joinNativeWarnings(result.Warning, err.Error())
		}
		return err
	}
	// pagerVerified tracks whether the terminal state being
	// saved was proven by a landed terminal page (or a fresh
	// pager proving no next page); see nativeCatalogState.
	pagerVerified := state.PagerVerified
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
				beyondFresh := 0
				for _, item := range previous {
					if !fresh[item.ID] {
						items = append(items, item)
						beyondFresh++
					}
				}
				freshHasMore := result.HasMore
				if source == sourceHongguo {
					result.Page = max(1, state.Page)
				} else if state.Page > 1 && !state.HasMore &&
					!state.PagerVerified && freshHasMore &&
					len(fresh) > 0 &&
					(state.Page == 2 || beyondFresh < len(fresh)) {
					// Stored terminal state contradicts the fresh
					// page-1 pager: a pre-fix dedupe-collapsed
					// page 2 persisted Page=2/HasMore=false for
					// 韓小圈韓國動漫， and every page-1 refresh
					// then overwrote the fresh pager's
					// HasMore=true with that terminal state, so
					// the UI never requested page 2 again (Chen
					// device 51969048544/+1686, still failing
					// +1687/+1688). The +1688 heal required the
					// stored catalog to hold only page-1 rows,
					// but this accumulating catalog splices every
					// previous row back in above, so one rotated-
					// off or dedupe-dropped work beyond the fresh
					// page blocked the heal forever and each
					// refresh re-armed the poisoned state. An
					// unverified terminal pager therefore loses
					// to the fresh pager: pagination restarts
					// from page 1 and load-more re-lands the
					// missing page. The cost when the terminal
					// state was legitimately exhausted is one
					// redundant next-page fetch (Page=2), or a
					// re-walk whose stored rows cannot account
					// for the stored depth anyway (beyondFresh
					// fewer than one fresh page). A verified
					// terminal pager, and a deep unverified one
					// whose beyond-page-1 rows do account for
					// its depth, keep the inherited state below.
					// The reverse disagreement (stored
					// HasMore=true, fresh page 1 reports none)
					// also keeps the inherited deep state:
					// several providers cannot prove a next page
					// from page 1 alone, and source updates walk
					// from the stored page.
					result.Page = 1
					pagerVerified = false
				} else if state.Page > 1 {
					result.Page = state.Page
					result.HasMore = state.HasMore
					if baseSource == sourceHanxiaoquan && !freshHasMore {
						// 韓小圈's rendered pager is authoritative
						// (visible 下一页/尾页 anchors only; live
						// 2026-12-27 韓國動漫 is one page of 29 and
						// its 下一页 anchor is display:none). A
						// fresh page 1 reporting no next page
						// therefore ends pagination even when an
						// older build persisted a deep
						// HasMore=true loop state from pressing
						// 載入更多 against the hidden anchor
						// (Chen iOS +1689); keeping the inherited
						// state would resurrect the button forever.
						result.HasMore = false
						pagerVerified = true
					} else if !state.HasMore && !freshHasMore {
						// The fresh pager itself proves there is
						// no next page; the terminal state is
						// verified even if an older build wrote it.
						pagerVerified = true
					}
				} else {
					pagerVerified = false
				}
			}
			result.Items = items
		}
	} else {
		items = mergeNativeCatalog(previous, result.Items)
		if result.Page < state.Page {
			result.Page, result.HasMore = state.Page, state.HasMore
		} else if !result.HasMore && len(result.Items) > 0 &&
			result.Warning == "" {
			// The terminal page landed its works in the merge
			// above; this exhausted state is proven, unlike a
			// pre-fix collapsed page that never landed.
			pagerVerified = true
		} else {
			pagerVerified = false
		}
	}
	bindNativeCovers(items)
	// Proven counts (detail visits / background backfill) land
	// on the stored and returned rows even when this fetch's
	// own backfill round could not prove them again.
	applyCatalogCountCache(items)
	applyCatalogCountCache(result.Items)
	engine.catalogs[source] = items
	if result.hongguo != nil {
		engine.hongguoCatalog = cloneHongguoCatalogState(result.hongguo)
	}
	if result.Warning != "" {
		result.Page = max(1, state.Page)
		result.HasMore = true
		pagerVerified = false
	}
	state.Page, state.HasMore = result.Page, result.HasMore
	state.PagerVerified = pagerVerified &&
		result.Page > 1 && !result.HasMore
	state.Warning = result.Warning
	// A backfill catalog with still-unknown counts is partial:
	// saving it as fresh froze episodes=0 cards in the UI
	// session/cache reuse until the TTL, hiding counts the
	// background tail or an opened detail proved meanwhile
	// (Chen ppnix device 51960192617). Not-fresh makes the
	// next switch-back re-read the healed rows; the listing
	// itself still paints from cache immediately.
	state.CountsIncomplete = catalogCountsIncomplete(baseSource, items)
	if result.Warning == "" {
		state.UpdatedAt = time.Now()
		result.Fresh = !(catalogCountsBlockFresh(baseSource) && state.CountsIncomplete)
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
		applyCatalogCountCache(engine.catalogs[base])
		if baseState, found := engine.catalogStates[base]; found {
			baseState.CountsIncomplete = catalogCountsIncomplete(
				baseSource, engine.catalogs[base])
			engine.catalogStates[base] = baseState
		}
	}
	err := engine.scheduleCatalogWriteLocked(source)
	result.saveError = err
	if err != nil {
		result.Warning = joinNativeWarnings(result.Warning, err.Error())
		result.Fresh, result.HasMore = false, true
	}
	return err
}

// Delayed merged catalog writes (1.0.15 item 6): an
// aggregate/search round saves once per source, and each
// save used to marshal+fsync the whole catalogs.json (up
// to 32 MiB) synchronously before that source could paint.
// Saves now coalesce into one trailing write; direct
// writeCatalogDiskLocked callers (categories, detail
// metadata, recommendations, save retry) flush immediately,
// and a pending write failure surfaces via catalogSaveError
// on cached reads and forces the next save to write
// synchronously. Hongguo stays synchronous: its feed
// cursor must never advance past durable data.
const catalogWriteDelay = 1200 * time.Millisecond

func (engine *nativeEngine) scheduleCatalogWriteLocked(protected string) error {
	base, _, _ := strings.Cut(protected, "|")
	if base == sourceHongguo || engine.catalogSaveError != nil {
		return engine.writeCatalogDiskLocked(protected)
	}
	if engine.catalogWriteProtected == nil {
		engine.catalogWriteProtected = map[string]bool{}
	}
	engine.catalogWriteProtected[protected] = true
	engine.catalogWritePending = true
	if engine.catalogWriteTimer != nil {
		engine.catalogWriteTimer.Stop()
	}
	engine.catalogWriteTimer = time.AfterFunc(catalogWriteDelay, func() {
		engine.mu.Lock()
		defer engine.mu.Unlock()
		if !engine.catalogWritePending || engine.dataDeleted.Load() {
			return
		}
		protected := make([]string, 0, len(engine.catalogWriteProtected))
		for source := range engine.catalogWriteProtected {
			protected = append(protected, source)
		}
		_ = engine.writeCatalogDiskLocked(protected...)
	})
	return nil
}

// flushCatalogWrite forces any coalesced catalog write now
// (important transitions and tests).
func (engine *nativeEngine) flushCatalogWrite() error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if !engine.catalogWritePending && engine.catalogSaveError == nil {
		return nil
	}
	protected := make([]string, 0, len(engine.catalogWriteProtected))
	for source := range engine.catalogWriteProtected {
		protected = append(protected, source)
	}
	return engine.writeCatalogDiskLocked(protected...)
}

func (engine *nativeEngine) cancelCatalogWriteLocked() {
	if engine.catalogWriteTimer != nil {
		engine.catalogWriteTimer.Stop()
		engine.catalogWriteTimer = nil
	}
	engine.catalogWritePending = false
	engine.catalogWriteProtected = nil
}

func (engine *nativeEngine) writeCatalogDiskLocked(protectedSources ...string) error {
	engine.cancelCatalogWriteLocked()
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
		Version: 3, Epoch: nativeCatalogCacheEpoch,
		Catalogs: catalogs, States: states,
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
			if drama.Cover == "" && merged.Cover == "" {
				// A detail answer without a poster is missing
				// metadata, not a binding drop: keep the
				// catalog card's bound poster in every copy.
				merged.Cover = items[index].Cover
				merged.CoverCandidates = items[index].CoverCandidates
			}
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
		// The opened detail may have proven the last unknown
		// count; refresh the partial flags with the same write.
		engine.refreshCountsIncompleteLocked()
		return engine.writeCatalogDiskLocked()
	}
	return nil
}

// refreshCountsIncompleteLocked recomputes every catalog's
// partial-count flag from its current rows. Caller holds mu.
func (engine *nativeEngine) refreshCountsIncompleteLocked() {
	for key, state := range engine.catalogStates {
		base, _, _ := strings.Cut(key, "|")
		incomplete := catalogCountsIncomplete(base, engine.catalogs[key])
		if state.CountsIncomplete != incomplete {
			state.CountsIncomplete = incomplete
			engine.catalogStates[key] = state
		}
	}
}

// persistProvenCatalogCounts writes counts proven by a
// background backfill tail into the stored catalog rows, so
// they survive an app restart instead of living only in the
// in-memory count cache (Chen ppnix device 51960192617:
// proven count 沒持久）. Registered as the backfill persist
// hook by newNativeEngine; runs on the tail's goroutine.
func (engine *nativeEngine) persistProvenCatalogCounts(source string) {
	source = canonicalProviderSource(source)
	engine.mu.Lock()
	defer engine.mu.Unlock()
	changed := false
	for key, items := range engine.catalogs {
		base, _, _ := strings.Cut(key, "|")
		if canonicalProviderSource(base) != source {
			continue
		}
		for index := range items {
			beforeEpisodes, beforeBadge := items[index].Episodes, items[index].Badge
			applyCatalogCountCache(items[index : index+1])
			if items[index].Episodes != beforeEpisodes ||
				items[index].Badge != beforeBadge {
				changed = true
			}
		}
	}
	engine.refreshCountsIncompleteLocked()
	if changed {
		_ = engine.writeCatalogDiskLocked()
	}
}

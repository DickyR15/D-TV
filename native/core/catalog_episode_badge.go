package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Catalog poster episode badges (Chen 2026-12-26: 所有片源外部海報
// 都有顯示集數嗎). Audit found the count often existed only in
// Remark (kkys/xykk/hanxiaoquan/maple), was masked by a status
// badge (jinguo VIP, yeguo 完結/新劇, fourkvm 4k), or was never
// produced on the card at all (ikanbot/dsd). nativeNormalize now
// resolves episodes/badge centrally so every general/short-drama
// source badges the same way; unknown counts stay unknown, never
// fabricated. Adult single-work sources already carry episodes=1
// (duration badge on verification sources) and are untouched.
//
// Chen device round 51935828230 (2026-12-26) still saw partial
// counts on ppnix/韓小圈/多多/愛看/可可/小鴨/楓林網. Live sampling
// the same day: ppnix TV cards mostly carry an empty note (21/24,
// only a few fraction badges), 韓小圈 notes are all update dates
// (0/36), 多多 劇集 rows say 已完結 with no vod_total (18/30),
// 可可/小鴨/楓林網 mix count remarks with 已完結/HD中字/date-期
// remarks that state no count, and 愛看 cards state none at all.
// Those unknowns now backfill from detail (bounded, cached)
// instead of waiting for the user to open the work.

func episodeBadgeSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceHongguo, sourceKKYS, sourceFourKVM, sourceXYKK,
		sourceNunuyy, sourceDuoduo, sourcePPNix, sourceGimyAI,
		sourceMaple, sourceIkanBot, sourceHanxiaoquan, sourceDSD,
		sourceHuangguoVideo, sourceHuangguoAI, sourceHuangju,
		sourceYeguo, sourceJinguo:
		return true
	}
	return false
}

var (
	bareEpisodeRemarkPattern = regexp.MustCompile(`^第\s*([0-9]{1,4})\s*[集話话回]$`)
	durationBadgePattern     = regexp.MustCompile(`^[0-9]{1,3}:[0-9]{2}(:[0-9]{2})?$`)
	// Anchored status forms the gimy patterns miss: 已完結18集 /
	// 18話完結 / 連載至12集 / 裸N集 (short remarks only, so a
	// date or intro sentence never matches).
	extraRemarkCountPatterns = []*regexp.Regexp{
		regexp.MustCompile(`^(?:已完結|已完结|完結|完结|連載至|连载至|更新至|更新到)\s*第?\s*([0-9]{1,4})\s*[集話话期]$`),
		regexp.MustCompile(`^([0-9]{1,4})\s*[集話话期]\s*(?:完結|完结|全)$`),
		regexp.MustCompile(`^([0-9]{1,4})\s*[集話话期]$`),
		// 可可 live shape 第47集已完结 (2026-12-26): the count
		// leads, the status trails.
		regexp.MustCompile(`^第\s*([0-9]{1,4})\s*[集話话期]\s*(?:已完結|已完结|完結|完结)$`),
	}
)

// remarkEpisodeCount reads a stated total/latest count from a card
// remark. A bare 第N集 is the latest episode on maple/kkys-style
// cards, but an episode label on huangguo-video, so it is excluded
// there. Date remarks never match (patterns demand a unit after at
// most 4 digits).
func remarkEpisodeCount(source, remark string) int {
	remark = strings.TrimSpace(remark)
	if remark == "" {
		return 0
	}
	if count := gimyRemarkEpisodes(remark); count > 0 {
		return count
	}
	for _, pattern := range extraRemarkCountPatterns {
		if m := pattern.FindStringSubmatch(remark); len(m) > 1 {
			count, _ := strconv.Atoi(m[1])
			return count
		}
	}
	if canonicalProviderSource(source) != sourceHuangguoVideo {
		if m := bareEpisodeRemarkPattern.FindStringSubmatch(remark); len(m) > 1 {
			count, _ := strconv.Atoi(m[1])
			return count
		}
	}
	return 0
}

// resolveCatalogEpisodeBadge returns the episodes/badge pair the
// poster card displays: count first, a short status suffix kept
// （共N集 · 完結 / · 4k), a redundant VIP badge dropped (the gold
// VIP label already shows), a duration badge dropped once a real
// count exists.
func resolveCatalogEpisodeBadge(source, category, remark, badge string, episodes int) (int, string) {
	badge = strings.TrimSpace(badge)
	if !episodeBadgeSource(source) {
		return episodes, badge
	}
	remark = strings.TrimSpace(remark)
	if episodes <= 0 {
		episodes = remarkEpisodeCount(source, remark)
	}
	if episodes <= 0 {
		// Old cached rows froze the count only inside the badge
		// text （更新至25集 / 35集全） with episodes=0 and no remark
		// retained; read it back so the upgrade self-heals.
		episodes = remarkEpisodeCount(source, badge)
	}
	if episodes <= 0 && (strings.HasPrefix(remark, "正片") ||
		category == "電影" || category == "电影" ||
		category == "熱門電影" || category == "热门电影") {
		// 正片 / a 電影 category card is one work by the site's own
		// labelling, not a fabricated count.
		episodes = 1
	}
	if episodes > 0 {
		switch {
		case badge == "" || badge == fmt.Sprintf("共%d集", episodes):
			return episodes, ""
		case strings.EqualFold(badge, "VIP") || durationBadgePattern.MatchString(badge):
			return episodes, ""
		case remarkEpisodeCount(source, badge) == episodes:
			// 更新至25集 / 35集全 already states this count.
			return episodes, badge
		case remarkEpisodeCount(source, badge) > 0:
			// Stale count badge from an older row: the fresher
			// episode total wins, never display the old number.
			return episodes, ""
		case len([]rune(badge)) <= 8:
			return episodes, fmt.Sprintf("共%d集 · %s", episodes, badge)
		default:
			return episodes, badge
		}
	}
	if badge == "" && remark != "" && len([]rune(remark)) <= 12 &&
		!durationBadgePattern.MatchString(remark) {
		switch remark {
		case "已完結", "完結", "HD", "HD中字", "TC中字", "中字", "已完结", "完结":
			return 0, remark
		}
	}
	return episodes, badge
}

// Bounded detail backfill for sources whose cards carry no count
// at all (ikanbot/dsd, nunuyy precedent): parallel, cached,
// failures keep the count unknown and never fail the catalog.
type catalogCountEntry struct {
	count     int
	expiresAt time.Time
}

var catalogCountCache sync.Map // source|sourceID -> catalogCountEntry

const (
	catalogCountCacheTTL   = 6 * time.Hour
	catalogCountWorkers    = 8
	catalogCountItemLimit  = 10 * time.Second
	catalogCountMaxPerPage = 80
	// A failed detail attempt is not retried for this long, so
	// the not-fresh re-reads below cannot turn into a detail
	// fetch storm for works whose detail page keeps failing.
	// The count stays unknown (never fabricated) and a detail
	// the user opens still proves it immediately.
	catalogCountNegativeTTL = 10 * time.Minute
)

// catalogCountForegroundBudget bounds how long a catalog read
// waits for backfill before returning the listing. Chen device
// 51960192617 (2026-12-26): 愛看機器人切分類目錄載入約 8 秒 —
// the old 8s budget was the load time whenever details were
// slow. The catalog now paints after at most this wait; counts
// proven inside it land on the cards, the rest finish in the
// background into the count cache and the persisted catalog
// rows, and the incomplete catalog is saved not-fresh so
// switching away and back re-reads the healed rows instead of
// reusing the stale listing (ppnix 集數進詳情才顯示、切源回來
// 又消失， same device round). Warm details (~0.3s, 8 workers)
// still complete a page inside the budget.
var catalogCountForegroundBudget = 1200 * time.Millisecond

// catalogCountBudgetFor is the per-source foreground wait.
// 愛看機器人 (Chen device 51969048544, 2026-12-27: 載入更多/
// 切分類再優化): zero — the catalog/load-more paints as soon
// as its own listing arrives, counts proven by the background
// tail land in the count cache + persisted rows and heal the
// cards on the next cached read (switch away and back), never
// holding the listing. Cached counts still apply synchronously
// before dispatch, so a warm page keeps its badges at paint.
func catalogCountBudgetFor(source string) time.Duration {
	if canonicalProviderSource(source) == sourceIkanBot {
		return 0
	}
	return catalogCountForegroundBudget
}

// catalogCountWorkersFor bounds the backfill pool per source.
// 愛看 cards state no count at all, so a full 36-card page is
// 24 detail proofs (page + lines API each); 6 workers bound
// site concurrency (12-wide tails slowed the site itself) while
// the per-item limit, negative cache and host backoff still
// bound the load. Other sources keep the shared pool size.
func catalogCountWorkersFor(source string) int {
	switch canonicalProviderSource(source) {
	case sourceIkanBot:
		return 6
	case sourceNunuyy:
		// 努努 detail backfill at 8-wide drew 429s and
		// deadline-exceeded triples (Chen logs 2026-12-30 /
		// 2027-01-01); 3-wide keeps the site answering.
		return 3
	}
	return catalogCountWorkers
}

// catalogCountInFlight marks detail backfills already running
// (foreground or background tail) so a re-read of a not-fresh
// catalog never spawns a duplicate pool for the same works.
var catalogCountInFlight sync.Map // source|sourceID -> struct{}

// catalogCountNegative records failed backfill attempts:
// source|sourceID -> expiry time.Time.
var catalogCountNegative sync.Map

func catalogCountKey(source, sourceID string) string {
	return canonicalProviderSource(source) + "|" + strings.TrimSpace(sourceID)
}

func catalogCountAttemptFailed(source, sourceID string) bool {
	if cached, ok := catalogCountNegative.Load(catalogCountKey(source, sourceID)); ok {
		if expiry, valid := cached.(time.Time); valid && time.Now().Before(expiry) {
			return true
		}
		catalogCountNegative.Delete(catalogCountKey(source, sourceID))
	}
	return false
}

func markCatalogCountFailed(source, sourceID string) {
	catalogCountNegative.Store(catalogCountKey(source, sourceID),
		time.Now().Add(catalogCountNegativeTTL))
}

// catalogCountPersistHook persists counts a background backfill
// tail proved into the engine's catalog rows (catalogs.json),
// so they survive an app restart instead of living only in the
// in-memory count cache. Registered by newNativeEngine; nil in
// unit tests that never build an engine.
var (
	catalogCountPersistMu   sync.Mutex
	catalogCountPersistHook func(source string)
)

func setCatalogCountPersistHook(hook func(source string)) {
	catalogCountPersistMu.Lock()
	catalogCountPersistHook = hook
	catalogCountPersistMu.Unlock()
}

func persistProvenCatalogCounts(source string) {
	catalogCountPersistMu.Lock()
	hook := catalogCountPersistHook
	catalogCountPersistMu.Unlock()
	if hook != nil {
		hook(canonicalProviderSource(source))
	}
}

// catalogCountBackfillSource reports sources whose catalog read
// backfills unknown counts from detail. Only these catalogs
// are saved not-fresh while counts are still unknown: other
// sources have no backfill coming, so an unknown count there
// must not defeat the catalog TTL / session reuse.
func catalogCountBackfillSource(source string) bool {
	// Catalog cache keys are `source` or `source|category`.
	base, _, _ := strings.Cut(source, "|")
	switch canonicalProviderSource(base) {
	case sourcePPNix, sourceMaple, sourceIkanBot, sourceHanxiaoquan,
		sourceDuoduo, sourceDSD, sourceKKYS, sourceXYKK, sourceNunuyy:
		return true
	}
	return false
}

// catalogCountsBlockFresh reports whether still-unknown counts
// keep a cached catalog not-fresh (forcing a listing re-read to
// heal badges). 愛看機器人 is exempt (Chen 51969048544): its
// listing freshness is the catalog TTL alone, so switching
// category back paints the cached listing instantly with no
// network re-read; counts heal from the count cache on every
// cached read and the background tail / cached-read kick keeps
// proving the rest. Other backfill sources keep the not-fresh
// heal round-trip.
func catalogCountsBlockFresh(source string) bool {
	base, _, _ := strings.Cut(source, "|")
	return catalogCountBackfillSource(source) &&
		canonicalProviderSource(base) != sourceIkanBot
}

// catalogCountsIncomplete reports whether a backfill source's
// catalog still has cards with no proven count. Such a catalog
// is a partial result: it must not be cached or reused as
// fresh, or the counts proven later (background tail, an
// opened detail) never reach the poster cards until the TTL
// expires (Chen ppnix, device 51960192617).
func catalogCountsIncomplete(source string, items []nativeDrama) bool {
	if !catalogCountBackfillSource(source) {
		return false
	}
	for _, item := range items {
		if item.Episodes <= 0 &&
			cachedCatalogEpisodeCount(item.Source, item.SourceID) <= 0 {
			return true
		}
	}
	return false
}

// catalogCountFetchKey marks a detail-backfill request so the
// request limiter gives each document its own gate (maple play
// page precedent) and exempts it from the global cap (ranking
// page precedent). Without it the per-source gate serializes
// every backfill fetch behind one another and an 8-worker pool
// finishes nothing inside the budget — 愛看 backfill measured
// 0/24 in 8s while one warm detail took ~0.3s (2026-12-26).
// Host backoff still applies; the pool bounds the load.
type catalogCountFetchKey struct{}

// catalogCountSkipKey marks an internal catalog read that is not
// a poster listing (series-season discovery search): backfill
// would spend its deadline on cards nobody displays.
type catalogCountSkipKey struct{}

// dramaNumericEpisodeCount reads every numeric count alias a
// producer may set, not only Total/Episode/Episodes.
func dramaNumericEpisodeCount(drama Drama) int {
	count := nunuyyDramaEpisodeCount(drama)
	for _, value := range []any{
		drama.TotalEpisodeSnake, drama.EpisodeCountSnake,
		drama.ChapterCount, drama.ChapterCountSnake, drama.Total,
	} {
		if parsed, err := strconv.Atoi(strings.TrimSpace(nativeText(value))); err == nil && parsed > count {
			count = parsed
		}
	}
	return count
}

// catalogDramaKnownEpisodeCount is the count the card already
// proves without a detail fetch: numeric fields, a count remark
// or badge, 正片, or a 電影 category (one work). Backfill must
// skip these — fetching detail for a 正片/電影 card wastes the
// budget and a version-labelled chapter list could overwrite
// the proven 1 with a line/version count.
func catalogDramaKnownEpisodeCount(item Drama) int {
	episodes, _ := resolveCatalogEpisodeBadge(
		item.Source, nativeDramaCategory(item), item.Remark, item.Badge,
		dramaNumericEpisodeCount(item))
	return episodes
}

func cachedCatalogEpisodeCount(source, sourceID string) int {
	key := canonicalProviderSource(source) + "|" + strings.TrimSpace(sourceID)
	if cached, ok := catalogCountCache.Load(key); ok {
		if hit, valid := cached.(catalogCountEntry); valid &&
			time.Now().Before(hit.expiresAt) && hit.count > 0 {
			return hit.count
		}
		catalogCountCache.Delete(key)
	}
	return 0
}

// rememberCatalogEpisodeCount records a count proven by a detail
// the user actually opened (or by backfill), so returning to the
// catalog heals that card without another fetch.
func rememberCatalogEpisodeCount(source, sourceID string, count int) {
	source = canonicalProviderSource(source)
	sourceID = strings.TrimSpace(sourceID)
	if count <= 0 || sourceID == "" || !episodeBadgeSource(source) {
		return
	}
	catalogCountCache.Store(source+"|"+sourceID, catalogCountEntry{
		count: count, expiresAt: time.Now().Add(catalogCountCacheTTL)})
	catalogCountNegative.Delete(source + "|" + sourceID)
}

// applyCatalogCountCache heals cached catalog rows (episodes=0
// frozen by an older build or a partial backfill) from counts
// already proven this session, and re-resolves the badge pair.
func applyCatalogCountCache(items []nativeDrama) {
	for index := range items {
		item := &items[index]
		if item.Episodes <= 0 {
			if count := cachedCatalogEpisodeCount(item.Source, item.SourceID); count > 0 {
				item.Episodes = count
				item.EpisodesVerified = true
			}
		}
		item.Episodes, item.Badge = resolveCatalogEpisodeBadge(
			item.Source, item.Category, "", item.Badge, item.Episodes)
		applyTitleCorrection(item)
	}
}

var catalogVersionLabelPattern = regexp.MustCompile(
	`(?i)^(hd|other|正片|全集|tc中字|hd中字|hd国语|hd國語|hd粤语|hd粵語|中字|字幕|蓝光|藍光|超清|高清|4k|8k|[0-9]{3,4}p|.*版)$`)

// detailChapterEpisodeCount derives the card count from a detail:
// the stated total or the chapter list, whichever proves more —
// except a chapter list made only of version/quality labels
// (hd/other/國語版/1080P…), which is one work in several
// versions, never that many episodes. Bare language names stay
// episodes (language-split series keep their language episodes).
func detailChapterEpisodeCount(detail Drama, chapters []Chapter) int {
	if len(chapters) > 1 {
		versionsOnly := true
		for _, chapter := range chapters {
			if !catalogVersionLabelPattern.MatchString(strings.TrimSpace(chapter.Title)) {
				versionsOnly = false
				break
			}
		}
		if versionsOnly {
			return 1
		}
	}
	if count := dramaNumericEpisodeCount(detail); count > len(chapters) {
		return count
	}
	return len(chapters)
}

// rememberDetailEpisodeCount records the count a detail page
// just proved, for catalog self-heal. Version-labelled chapter
// lists fold to one work; 愛看 movie details state total 0 with
// language choices as chapters, which is one work; 多多 keeps
// its canonical chapter numbering.
func rememberDetailEpisodeCount(source, sourceID string, raw Drama, chapters []Chapter) {
	if len(chapters) == 0 {
		return
	}
	count := detailChapterEpisodeCount(raw, chapters)
	if source == sourceIkanBot && (dramaNumericEpisodeCount(raw) <= 0 ||
		nativeDramaCategory(raw) == "電影") {
		count = 1
	}
	if source == sourceDuoduo {
		if numbered := duoduoChapterEpisodeCount(chapters); numbered > 0 && count > 1 {
			count = numbered
		}
	}
	rememberCatalogEpisodeCount(source, sourceID, count)
}

func enrichCatalogEpisodeCounts(ctx context.Context, source string, items []Drama,
	detailCount func(ctx context.Context, sourceID string) (int, error)) {
	enrichCatalogEpisodeCountsBudget(ctx, source, items, detailCount,
		catalogCountBudgetFor(source))
}

// enrichCatalogEpisodeCountsBudget is enrichCatalogEpisodeCounts
// with an explicit foreground wait: catalog reads keep their
// short per-source budget (the listing paints first), while the
// catalogEpisodeCounts bridge action — fired after the WebView
// grid already painted — waits bounded for completion so the
// counts it returns can badge the cards on screen.
func enrichCatalogEpisodeCountsBudget(ctx context.Context, source string, items []Drama,
	detailCount func(ctx context.Context, sourceID string) (int, error),
	foregroundBudget time.Duration) {
	if skip, _ := ctx.Value(catalogCountSkipKey{}).(bool); skip {
		return
	}
	source = canonicalProviderSource(source)
	// Cache hits apply instantly and never consume the budget, so
	// a re-read after a partial round spends its wait only on the
	// still-unknown cards (progress accumulates across rounds;
	// the catalog cache merge likewise keeps proven counts).
	// Works already being backfilled by an earlier read's
	// background tail, or whose detail attempt failed recently,
	// are not fetched again here: the catalog stays incomplete
	// (saved not-fresh) and the next re-read heals from the
	// count cache once a count is proven.
	var pendingIndexes []int
	for index := range items {
		item := &items[index]
		if item.SourceID == "" || catalogDramaKnownEpisodeCount(*item) > 0 {
			continue
		}
		if count := cachedCatalogEpisodeCount(source, item.SourceID); count > 0 {
			item.TotalEpisode, item.EpisodeCount, item.Episodes = count, count, count
			continue
		}
		if catalogCountAttemptFailed(source, item.SourceID) {
			continue
		}
		if len(pendingIndexes) >= catalogCountMaxPerPage {
			continue
		}
		if _, running := catalogCountInFlight.LoadOrStore(
			catalogCountKey(source, item.SourceID), struct{}{}); running {
			continue
		}
		pendingIndexes = append(pendingIndexes, index)
	}
	if len(pendingIndexes) == 0 {
		return
	}
	// Foreground budget (catalogCountForegroundBudget): the
	// listing must paint first — 愛看切分類曾被 8s budget 擋滿
	// (Chen device 51960192617). Counts proven inside the budget
	// land on the cards; the rest finish in the background into
	// the count cache and, on completion, the persisted catalog
	// rows, so the next catalog read (switch away and back)
	// heals those cards without the user opening each detail
	// first (ppnix 集數進詳情才顯示、切源回來又消失).
	type countResult struct {
		index int
		count int
	}
	// The background tail gets its own bounded context: the
	// caller's context dies with the catalog read.
	workCtx, workCancel := context.WithTimeout(
		context.Background(), 45*time.Second)
	workCtx = context.WithValue(workCtx, catalogCountFetchKey{}, true)
	// One attempt per detail document: the worker pool is the
	// redundancy, a retrying page must not burn the whole budget.
	workCtx = context.WithValue(workCtx, providerTextAttemptsKey{}, 1)
	results := make(chan countResult, len(pendingIndexes))
	jobs := make(chan int)
	var group sync.WaitGroup
	workers := catalogCountWorkersFor(source)
	if workers > len(pendingIndexes) {
		workers = len(pendingIndexes)
	}
	for w := 0; w < workers; w++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				sourceID := items[index].SourceID
				itemCtx, cancel := context.WithTimeout(workCtx, catalogCountItemLimit)
				count, err := detailCount(itemCtx, sourceID)
				cancel()
				catalogCountInFlight.Delete(catalogCountKey(source, sourceID))
				if err != nil || count <= 0 {
					markCatalogCountFailed(source, sourceID)
					continue
				}
				rememberCatalogEpisodeCount(source, sourceID, count)
				results <- countResult{index: index, count: count}
			}
		}()
	}
	go func() {
		for position, index := range pendingIndexes {
			select {
			case jobs <- index:
			case <-workCtx.Done():
				// Never dispatched: release the in-flight mark
				// without a negative entry, so a later read
				// may retry these works.
				for _, rest := range pendingIndexes[position:] {
					catalogCountInFlight.Delete(
						catalogCountKey(source, items[rest].SourceID))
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
			persistProvenCatalogCounts(source)
		}()
	}
	if foregroundBudget <= 0 {
		// Non-blocking source （愛看）: listing paints now, the
		// tail proves counts into cache/persisted rows.
		finishBackground()
		return
	}
	budget := time.NewTimer(foregroundBudget)
	defer budget.Stop()
	remaining := len(pendingIndexes)
	for remaining > 0 {
		select {
		case result, open := <-results:
			if !open {
				workCancel()
				persistProvenCatalogCounts(source)
				return
			}
			remaining--
			item := &items[result.index]
			item.TotalEpisode, item.EpisodeCount, item.Episodes =
				result.count, result.count, result.count
		case <-budget.C:
			// Background tail: keep draining into the cache
			// (workers already remember each count) without
			// touching the returned rows.
			finishBackground()
			return
		case <-ctx.Done():
			finishBackground()
			return
		}
	}
	workCancel()
	persistProvenCatalogCounts(source)
}

// catalogEpisodeCountsWait bounds the catalogEpisodeCounts bridge
// action. The single-source ppnix grid is the WebView catalog,
// which never runs the native catalog enrich: its cards state a
// count only when the site poster carries the year/fraction
// badge (live sample: 電視劇 15/24 and 電影 24/24 cards are
// year-only), so Dart asks the core to prove the unknown TV
// counts after first paint. Unlike a catalog read this call is
// fire-and-forget behind an already-painted grid, so it waits
// for completion (bounded) instead of the 1200ms foreground
// budget; counts proven after the bound still land in the count
// cache / persisted rows and heal the next catalog read.
var catalogEpisodeCountsWait = 20 * time.Second

var ppnixBoundStreamPattern = regexp.MustCompile(
	`^https://(?:[^/]+\.)?ppnix\.com/info/m3u8/([0-9]{1,12})/[A-Za-z0-9][A-Za-z0-9._-]{0,31}\.m3u8$`)

// ppnixDetailEpisodeCount proves one ppnix TV work's episode
// count from its detail page. Only infoid-bound chapters count
// (the inline player params resolve to
// /info/m3u8/{infoid}/{param}.m3u8 and infoid must equal the
// work id's numeric suffix): a spliced or generic-anchor detail
// that cannot bind its chapters to this work proves nothing and
// fails, so the count stays unknown instead of badging a
// fabricated 共1集 or another work's total. The detail's stated
// totals are cleared before counting — they tally every parsed
// chapter, bound or not.
func (d *Downloader) ppnixDetailEpisodeCount(ctx context.Context, sourceID string) (int, error) {
	numeric := strings.TrimPrefix(sourceID, "tv/")
	if numeric == sourceID || numeric == "" {
		return 0, errors.New("ppnix 集數回填僅支援電視劇作品")
	}
	for _, digit := range numeric {
		if digit < '0' || digit > '9' {
			return 0, errors.New("ppnix 集數回填作品識別碼無效")
		}
	}
	detail, chapters, err := d.fetchGeneralNewDetail(ctx, sourcePPNix, sourceID)
	if err != nil {
		return 0, err
	}
	var bound []Chapter
	for _, chapter := range chapters {
		for _, raw := range []string{chapter.PageURL, chapter.VideoURL} {
			if match := ppnixBoundStreamPattern.FindStringSubmatch(
				strings.TrimSpace(raw)); len(match) > 1 && match[1] == numeric {
				bound = append(bound, chapter)
				break
			}
		}
	}
	if len(bound) == 0 {
		return 0, errors.New("ppnix 詳情沒有綁定此作品的集數")
	}
	detail.TotalEpisode, detail.EpisodeCount, detail.Episodes = 0, 0, 0
	detail.TotalEpisodeSnake, detail.EpisodeCountSnake = nil, nil
	detail.ChapterCount, detail.ChapterCountSnake, detail.Total = nil, nil, nil
	if count := detailChapterEpisodeCount(detail, bound); count > 0 {
		return count, nil
	}
	return 0, errors.New("ppnix 詳情沒有可辨識的集數")
}

// catalogEpisodeCounts proves episode counts for ppnix TV works
// named by core id (tv/<id>) and 愛看機器人 works (numeric id),
// after the catalog's first paint. Movie ids are proven one work by their category and
// are never fetched; invalid ids are skipped, duplicates
// collapse, and one call covers at most catalogCountMaxPerPage
// works. The enrich machinery supplies the worker pool, count
// cache, in-flight marks and negative cache, so a work another
// read is already proving is waited on (bounded) rather than
// fetched twice, and a recently failed detail is not retried.
// Unknown counts are simply absent from the result — never
// fabricated.
func (d *Downloader) catalogEpisodeCounts(ctx context.Context, source string, ids []string) map[string]int {
	counts := map[string]int{}
	source = canonicalProviderSource(source)
	if source != sourcePPNix && source != sourceIkanBot {
		return counts
	}
	seen := map[string]bool{}
	var items []Drama
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		valid := false
		if source == sourcePPNix {
			valid = strings.HasPrefix(id, "tv/") &&
				validGeneralNewID(sourcePPNix, id)
		} else {
			valid = ikanbotNumericID(id)
		}
		if seen[id] || !valid {
			continue
		}
		seen[id] = true
		items = append(items, Drama{
			Source: source, SourceID: id, CategoryName: "電視劇",
		})
		if len(items) >= catalogCountMaxPerPage {
			break
		}
	}
	if len(items) == 0 {
		return counts
	}
	deadline := time.Now().Add(catalogEpisodeCountsWait)
	detailCount := d.ppnixDetailEpisodeCount
	if source == sourceIkanBot {
		detailCount = d.ikanbotDetailEpisodeCount
	}
	enrichCatalogEpisodeCountsBudget(ctx, source, items,
		detailCount, time.Until(deadline))
	collect := func() {
		for _, item := range items {
			if counts[item.SourceID] > 0 {
				continue
			}
			if count := dramaNumericEpisodeCount(item); count > 0 {
				counts[item.SourceID] = count
			} else if count := cachedCatalogEpisodeCount(
				source, item.SourceID); count > 0 {
				counts[item.SourceID] = count
			}
		}
	}
	collect()
	// Works another read's background tail is still proving were
	// skipped by enrich's in-flight marks; wait bounded for
	// those to land in the count cache. A work that leaves
	// in-flight without a cached count failed (negative cache)
	// and stops being waited on.
	for len(counts) < len(items) {
		remaining := time.Until(deadline)
		if remaining <= 0 || ctx.Err() != nil {
			break
		}
		waiting := false
		for _, item := range items {
			if counts[item.SourceID] > 0 {
				continue
			}
			if _, running := catalogCountInFlight.Load(
				catalogCountKey(source, item.SourceID)); running {
				waiting = true
				break
			}
		}
		if !waiting {
			break
		}
		sleep := 100 * time.Millisecond
		if remaining < sleep {
			sleep = remaining
		}
		select {
		case <-time.After(sleep):
		case <-ctx.Done():
			collect()
			return counts
		}
		collect()
	}
	return counts
}

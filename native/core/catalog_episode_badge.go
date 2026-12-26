package core

import (
	"context"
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
)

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
	if skip, _ := ctx.Value(catalogCountSkipKey{}).(bool); skip {
		return
	}
	source = canonicalProviderSource(source)
	// Cache hits apply instantly and never consume the budget, so
	// a refresh after a partial round spends its 8s only on the
	// still-unknown cards (progress accumulates across rounds;
	// the catalog cache merge likewise keeps proven counts).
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
		if len(pendingIndexes) < catalogCountMaxPerPage {
			pendingIndexes = append(pendingIndexes, index)
		}
	}
	if len(pendingIndexes) == 0 {
		return
	}
	// Overall budget: backfill must never hold the catalog read
	// (and its concurrency slot) for a minute while switching
	// sources stacks reads up (Chen 2026-12-26). Counts proven
	// inside the budget land on the cards; the rest finish in
	// the background into the count cache only, so the next
	// catalog read heals those cards without the user having
	// to open each detail first (Chen: ppnix《信號2》集數進
	// 詳情後才顯示 — a slow detail page late in the list lost
	// the 8s race and stayed unknown until visited).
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
	workers := catalogCountWorkers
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
				if err != nil || count <= 0 {
					continue
				}
				rememberCatalogEpisodeCount(source, sourceID, count)
				results <- countResult{index: index, count: count}
			}
		}()
	}
	go func() {
		for _, index := range pendingIndexes {
			select {
			case jobs <- index:
			case <-workCtx.Done():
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
	budget := time.NewTimer(8 * time.Second)
	defer budget.Stop()
	remaining := len(pendingIndexes)
	for remaining > 0 {
		select {
		case result, open := <-results:
			if !open {
				workCancel()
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
			go func() {
				for range results {
				}
				workCancel()
			}()
			return
		case <-ctx.Done():
			go func() {
				for range results {
				}
				workCancel()
			}()
			return
		}
	}
	workCancel()
}

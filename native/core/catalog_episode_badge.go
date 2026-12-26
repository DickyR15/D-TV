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
	if episodes <= 0 && (strings.HasPrefix(remark, "正片") ||
		category == "電影" || category == "电影") {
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

func enrichCatalogEpisodeCounts(ctx context.Context, source string, items []Drama,
	detailCount func(ctx context.Context, sourceID string) (int, error)) {
	// Overall budget: backfill must never hold the catalog read
	// (and its concurrency slot) for a minute while switching
	// sources stacks reads up (Chen 2026-12-26). Partial counts
	// stand; the rest stay unknown.
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	pending := 0
	jobs := make(chan int)
	var group sync.WaitGroup
	workers := catalogCountWorkers
	if workers > len(items) {
		workers = len(items)
	}
	for w := 0; w < workers; w++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				item := &items[index]
				if nunuyyDramaEpisodeCount(*item) > 0 || item.SourceID == "" {
					continue
				}
				key := source + "|" + item.SourceID
				if cached, ok := catalogCountCache.Load(key); ok {
					if hit, valid := cached.(catalogCountEntry); valid &&
						time.Now().Before(hit.expiresAt) && hit.count > 0 {
						item.TotalEpisode, item.EpisodeCount = hit.count, hit.count
						continue
					}
					catalogCountCache.Delete(key)
				}
				itemCtx, cancel := context.WithTimeout(ctx, catalogCountItemLimit)
				count, err := detailCount(itemCtx, item.SourceID)
				cancel()
				if err != nil || count <= 0 {
					continue
				}
				item.TotalEpisode, item.EpisodeCount = count, count
				catalogCountCache.Store(key, catalogCountEntry{
					count: count, expiresAt: time.Now().Add(catalogCountCacheTTL)})
			}
		}()
	}
	for index := range items {
		if nunuyyDramaEpisodeCount(items[index]) > 0 || items[index].SourceID == "" {
			continue
		}
		pending++
		if pending > catalogCountMaxPerPage {
			break
		}
		select {
		case jobs <- index:
		case <-ctx.Done():
			close(jobs)
			group.Wait()
			return
		}
	}
	close(jobs)
	group.Wait()
}

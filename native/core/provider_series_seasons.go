package core

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Generic series-season discovery for general sources without an official
// season endpoint （韓小圈/愛看機器人/4K影視/可可影視/小鴨看看）. Candidates come
// from the source's own title search; a season is accepted only when the
// normalized base title matches exactly (traditional/simplified folded) and
// the title carries an explicit 第N季/部 marker, or is the exact unnumbered
// base title (season 1). Variant editions such as 第四季加更版 are rejected
// by the anchored title pattern. Nothing is fabricated: when the site has
// no other season, the result is empty and the UI shows no selector.

func genericSeriesSeasonSource(source string) bool {
	switch source {
	case sourceHanxiaoquan, sourceIkanBot, sourceFourKVM, sourceKKYS, sourceXYKK, sourceDDYS, sourceCZ, sourcePPNix, sourceSA, sourceDDMF, sourceHaopian, sourceJuchangTV:
		return true
	}
	return false
}

type seriesSeasonSearchFunc func(ctx context.Context, page int, query string) ([]Drama, bool, error)
type seriesSeasonDetailCountFunc func(ctx context.Context, item Drama) (int, error)

func (d *Downloader) seriesSeasonSearch(source string) seriesSeasonSearchFunc {
	return func(ctx context.Context, page int, query string) ([]Drama, bool, error) {
		switch source {
		case sourceHanxiaoquan:
			return d.fetchHanxiaoquanCatalogPage(ctx, page, "", query)
		case sourceIkanBot:
			return d.fetchIkanbotCatalogPage(ctx, page, "", query)
		case sourceDDYS:
			return d.fetchDDYSCatalog(ctx, page, "", query)
		case sourceCZ:
			return d.fetchCZCatalog(ctx, page, "", query)
		case sourcePPNix, sourceSA, sourceDDMF, sourceHaopian, sourceJuchangTV:
			return d.fetchGeneralNewCatalog(ctx, source, page, "", query)
		default:
			return d.fetchManifestCatalog(ctx, source, page, "", query, nil)
		}
	}
}

func (d *Downloader) seriesSeasonDetailCount(source string) seriesSeasonDetailCountFunc {
	return func(ctx context.Context, item Drama) (int, error) {
		var chapters []Chapter
		var err error
		switch source {
		case sourceHanxiaoquan:
			_, chapters, err = d.fetchHanxiaoquanDetail(ctx, item.SourceID)
		case sourceIkanBot:
			_, chapters, err = d.fetchIkanbotDetail(ctx, item.SourceID)
		case sourceDDYS:
			_, chapters, err = d.fetchDDYSDetail(ctx, item.SourceID)
		case sourceCZ:
			_, chapters, err = d.fetchCZDetail(ctx, item.SourceID)
		case sourcePPNix, sourceSA, sourceDDMF, sourceHaopian, sourceJuchangTV:
			_, chapters, err = d.fetchGeneralNewDetail(ctx, source, item.SourceID)
		default:
			_, chapters, err = d.fetchManifestDetail(ctx, source, item.SourceID)
		}
		if err != nil {
			return 0, err
		}
		return len(chapters), nil
	}
}

func (d *Downloader) fetchGenericSeriesSeasons(
	ctx context.Context,
	current nativeDrama,
) ([]nativeDramaSeason, error) {
	source := current.Source
	if !genericSeriesSeasonSource(source) {
		return nil, nil
	}
	// 廠長資源 only: its search endpoint comes from a third-party
	// rule and is unproven, so a search failure degrades to "no
	// seasons" (auxiliary information) instead of surfacing a
	// season error on the detail page (Chen, 2026-12-20: 季別還是
	// 失敗）. Other sources keep returning the search error. A
	// successful multi-season search still returns the seasons.
	degrade := source == sourceCZ || isGeneralNewSource(source)
	var onSearchError func(error)
	if degrade {
		onSearchError = func(err error) {
			status := 0
			if match := czHTTPStatusPattern.FindStringSubmatch(err.Error()); match != nil {
				status, _ = strconv.Atoi(match[1])
			}
			d.recordDiagnostic(diagnosticEvent{
				Level: "warn", Event: "series.seasons", Source: source,
				HTTPStatus: status,
				Message:    fmt.Sprintf("stage=search status=%d degraded=no_seasons", status),
			})
		}
	}
	seasons, err := fetchGenericSeriesSeasonsMode(
		ctx, current, d.seriesSeasonSearch(source), d.seriesSeasonDetailCount(source),
		degrade, onSearchError,
	)
	if degrade {
		// Season chips silently missing is undiagnosable from the
		// device (Chen, 2026-12-20: 季別沒顯示）; record the outcome
		// shape (counts only, no title/URL).
		status := 0
		if err != nil {
			if match := czHTTPStatusPattern.FindStringSubmatch(err.Error()); match != nil {
				status, _ = strconv.Atoi(match[1])
			}
		}
		d.recordDiagnostic(diagnosticEvent{
			Level: "info", Event: "series.seasons", Source: source,
			HTTPStatus: status,
			Message: fmt.Sprintf("stage=result seasons=%d err=%v",
				len(seasons), err != nil),
		})
	}
	return seasons, err
}

func fetchGenericSeriesSeasonsWith(
	ctx context.Context,
	current nativeDrama,
	search seriesSeasonSearchFunc,
	detailCount seriesSeasonDetailCountFunc,
) ([]nativeDramaSeason, error) {
	return fetchGenericSeriesSeasonsMode(ctx, current, search, detailCount, false, nil)
}

// fetchGenericSeriesSeasonsMode is fetchGenericSeriesSeasonsWith
// plus the CZ-only degradation: when degradeSearchError is set, a
// page-1 search failure returns no seasons (and reports through
// onSearchError for diagnostics) instead of an error.
func fetchGenericSeriesSeasonsMode(
	ctx context.Context,
	current nativeDrama,
	search seriesSeasonSearchFunc,
	detailCount seriesSeasonDetailCountFunc,
	degradeSearchError bool,
	onSearchError func(error),
) ([]nativeDramaSeason, error) {
	base := strings.TrimSpace(current.Title)
	currentNumber, unit := 0, ""
	if parsedBase, number, parsedUnit, found := duoduoSeriesTitle(current.Title); found {
		base, currentNumber, unit = parsedBase, number, parsedUnit
	}
	if base == "" {
		return nil, nil
	}
	baseKey := hongguoSearchText(base)
	if baseKey == "" {
		return nil, nil
	}

	searchCtx, cancelSearch := context.WithTimeout(ctx, 30*time.Second)
	defer cancelSearch()
	candidates := map[int][]Drama{}
	seenIDs := map[string]bool{}
	for page := 1; page <= 2; page++ {
		items, more, err := search(searchCtx, page, base)
		if err != nil {
			if page == 1 && len(candidates) == 0 {
				if degradeSearchError {
					if onSearchError != nil {
						onSearchError(err)
					}
					return nil, nil
				}
				return nil, err
			}
			break
		}
		for _, item := range items {
			if item.ID == "" || item.Source != current.Source || seenIDs[item.ID] {
				continue
			}
			seenIDs[item.ID] = true
			title := item.DisplayTitle()
			itemBase, number, itemUnit, hasSeason := duoduoSeriesTitle(title)
			if hasSeason {
				if hongguoSearchText(itemBase) != baseKey {
					continue
				}
				if unit == "" {
					unit = itemUnit
				} else if itemUnit != unit {
					continue
				}
				candidates[number] = append(candidates[number], item)
				continue
			}
			// Exact unnumbered base title is season 1 only when numbered
			// siblings exist; decided after the search completes.
			if hongguoSearchText(title) == baseKey {
				candidates[0] = append(candidates[0], item)
			}
		}
		if !more || len(items) == 0 {
			break
		}
	}
	if unit == "" {
		unit = "季"
	}
	unnumbered := candidates[0]
	delete(candidates, 0)
	if _, hasFirst := candidates[1]; !hasFirst && len(unnumbered) > 0 && len(candidates) > 0 {
		candidates[1] = unnumbered
	}
	// The current drama always represents its own season so the selector's
	// selected state and identity stay exact, even if search missed it or
	// a duplicate record looks more complete.
	if currentNumber > 0 {
		found := false
		for _, item := range candidates[currentNumber] {
			if item.ID == current.ID {
				found = true
			}
		}
		if !found {
			candidates[currentNumber] = append(
				[]Drama{duoduoDramaFromNative(current)}, candidates[currentNumber]...,
			)
		}
	}
	if len(candidates) < 2 {
		return nil, nil
	}

	// Hydrate chapter counts (bounded) to show episode totals and to pick
	// the most complete record when a season has duplicate entries.
	type counted = genericSeasonCounted
	var jobs []counted
	for number, items := range candidates {
		for _, item := range items {
			jobs = append(jobs, counted{number: number, item: item})
		}
	}
	if degradeSearchError {
		// 廠長資源： return the matched seasons immediately.
		// Per-candidate detail hydration is a WAF burst that
		// delayed the answer past the detail page's budget, so
		// the chips never appeared. Duplicate seasons keep the
		// best-scored record; episode counts come from the
		// catalog rows when present.
		best := map[int]counted{}
		for _, job := range jobs {
			existing, found := best[job.number]
			if !found || genericSeasonCandidateBetter(job.item, job.count, existing.item, existing.count, current.ID) {
				best[job.number] = job
			}
		}
		return buildGenericSeasons(current, baseKey, unit, best), nil
	}
	hydrateCtx, cancelHydrate := context.WithTimeout(ctx, 60*time.Second)
	defer cancelHydrate()
	results := make(chan counted, len(jobs))
	var workers sync.WaitGroup
	semaphore := make(chan struct{}, 3)
	for _, job := range jobs {
		workers.Add(1)
		go func(job counted) {
			defer workers.Done()
			select {
			case semaphore <- struct{}{}:
			case <-hydrateCtx.Done():
				results <- job
				return
			}
			defer func() { <-semaphore }()
			itemCtx, cancelItem := context.WithTimeout(hydrateCtx, 25*time.Second)
			count, err := detailCount(itemCtx, job.item)
			cancelItem()
			if err == nil {
				job.count = count
			}
			results <- job
		}(job)
	}
	go func() { workers.Wait(); close(results) }()
	best := map[int]counted{}
	for result := range results {
		existing, found := best[result.number]
		if !found || genericSeasonCandidateBetter(result.item, result.count, existing.item, existing.count, current.ID) {
			best[result.number] = result
		}
	}
	return buildGenericSeasons(current, baseKey, unit, best), nil
}

func buildGenericSeasons(
	current nativeDrama,
	baseKey, unit string,
	best map[int]genericSeasonCounted,
) []nativeDramaSeason {
	if len(best) < 2 {
		return nil
	}
	groupID := current.Source + "-series:" + baseKey + ":" + unit
	numbers := make([]int, 0, len(best))
	for number := range best {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)
	seasons := make([]nativeDramaSeason, 0, len(numbers))
	for _, number := range numbers {
		chosen := best[number]
		item := chosen.item
		native := nativeNormalize(item)
		if chosen.count > 0 {
			native.Episodes = chosen.count
			native.EpisodesVerified = true
		}
		native.SeriesGroupID = groupID
		native.SeriesSeasonNumber = number
		native.SeriesSeasonUnit = unit
		upcoming := duoduoSeasonMarkedUpcoming(item.Remark)
		seasons = append(seasons, nativeDramaSeason{
			Drama:    native,
			Number:   number,
			Label:    fmt.Sprintf("第%d%s", number, unit),
			Subtitle: item.Remark,
			Upcoming: upcoming,
			Playable: !upcoming,
		})
	}
	return seasons
}

type genericSeasonCounted struct {
	number int
	item   Drama
	count  int
}

func genericSeasonCandidateBetter(candidate Drama, candidateCount int, existing Drama, existingCount int, currentID string) bool {
	if candidate.ID == currentID {
		return existing.ID != currentID
	}
	if existing.ID == currentID {
		return false
	}
	if candidateCount != existingCount {
		return candidateCount > existingCount
	}
	return duoduoSeriesCandidateScore(candidate) > duoduoSeriesCandidateScore(existing)
}

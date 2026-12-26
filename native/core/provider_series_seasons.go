package core

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Generic series-season discovery for general sources without an official
// season endpoint （韓小圈/愛看機器人/4K影視/可可影視/小鴨看看/ppnix/
// gimyai劇迷/楓林網）. Candidates come
// from the source's own title search; a season is accepted only when the
// normalized base title matches exactly (traditional/simplified folded) and
// the title carries an explicit 第N季/部 marker, or is the exact unnumbered
// base title (season 1). Variant editions such as 第四季加更版 are rejected
// by the anchored title pattern. Nothing is fabricated: when the site has
// no other season, the result is empty and the UI shows no selector.

func genericSeriesSeasonSource(source string) bool {
	switch source {
	case sourceHanxiaoquan, sourceIkanBot, sourceFourKVM, sourceKKYS, sourceXYKK, sourceNunuyy, sourcePPNix, sourceGimyAI, sourceMaple:
		return true
	}
	return false
}

// genericHTTPStatusPattern extracts an HTTP status from a provider
// error message for season-lookup diagnostics.
var genericHTTPStatusPattern = regexp.MustCompile(`(?i)HTTP ([0-9]{3})`)

type seriesSeasonSearchFunc func(ctx context.Context, page int, query string) ([]Drama, bool, error)
type seriesSeasonDetailCountFunc func(ctx context.Context, item Drama) (int, error)

func (d *Downloader) seriesSeasonSearch(source string) seriesSeasonSearchFunc {
	return func(ctx context.Context, page int, query string) ([]Drama, bool, error) {
		// Discovery search, not a poster listing: season counts
		// hydrate separately below, so no catalog backfill.
		ctx = context.WithValue(ctx, catalogCountSkipKey{}, true)
		switch source {
		case sourceHanxiaoquan:
			return d.fetchHanxiaoquanCatalogPage(ctx, page, "", query)
		case sourceIkanBot:
			return d.fetchIkanbotCatalogPage(ctx, page, "", query)
		case sourcePPNix, sourceGimyAI, sourceMaple:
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
		case sourcePPNix, sourceGimyAI, sourceMaple:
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
	// The 2026-12-20 general batch only: their search endpoints are
	// unproven, so a search failure degrades to "no seasons"
	// (auxiliary information) instead of surfacing a season error
	// on the detail page. Other sources keep returning the search
	// error. A successful multi-season search still returns the
	// seasons.
	degrade := isGeneralNewSource(source)
	var onSearchError func(error)
	if degrade {
		onSearchError = func(err error) {
			status := 0
			if match := genericHTTPStatusPattern.FindStringSubmatch(err.Error()); match != nil {
				status, _ = strconv.Atoi(match[1])
			}
			d.recordDiagnostic(diagnosticEvent{
				Level: "warn", Event: "series.seasons", Source: source,
				HTTPStatus: status,
				Message:    fmt.Sprintf("stage=search status=%d degraded=no_seasons", status),
			})
		}
	}
	// gimyai: the detail page's own poster rails carry sibling
	// season links; seed candidates from there so season chips
	// do not depend solely on the unproven search shape (Chen
	// #2985: 系列季沒出現）. A detail fetch failure only loses
	// the seed, search still runs.
	var detailCandidates []Drama
	if source == sourceGimyAI {
		if _, sourceID, valid := splitProviderDramaID(current.ID); valid {
			detailCtx, cancelDetail := context.WithTimeout(ctx, 20*time.Second)
			body, detailErr := d.fetchGeneralNewText(detailCtx, source,
				generalNewDetailURL(source, sourceID),
				generalNewBaseURL(source)+"/")
			cancelDetail()
			if detailErr == nil {
				detailCandidates = parseGimyDetailSeriesCandidates(body)
			}
			d.recordDiagnostic(diagnosticEvent{
				Level: "info", Event: "series.seasons", Source: source,
				Message: fmt.Sprintf(
					"stage=detail_candidates count=%d err=%v",
					len(detailCandidates), detailErr != nil),
			})
		}
	}
	seasons, err := fetchGenericSeriesSeasonsMode(
		ctx, current, d.seriesSeasonSearch(source), d.seriesSeasonDetailCount(source),
		degrade, onSearchError, detailCandidates...,
	)
	if degrade {
		// Season chips silently missing is undiagnosable from the
		// device; record the outcome shape (counts only, no title/URL).
		status := 0
		if err != nil {
			if match := genericHTTPStatusPattern.FindStringSubmatch(err.Error()); match != nil {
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
// plus search-failure degradation: when degradeSearchError is set, a
// page-1 search failure returns no seasons (and reports through
// onSearchError for diagnostics) instead of an error.
func fetchGenericSeriesSeasonsMode(
	ctx context.Context,
	current nativeDrama,
	search seriesSeasonSearchFunc,
	detailCount seriesSeasonDetailCountFunc,
	degradeSearchError bool,
	onSearchError func(error),
	seedCandidates ...Drama,
) ([]nativeDramaSeason, error) {
	// gimyai titles also carry bare trailing season numbers
	// （拜託了冰箱2）; other sources keep the strict 第N季 reading.
	// A film/short/comic sequel number is not a season chip.
	seriesTitle := duoduoSeriesTitle
	if current.Source == sourceGimyAI &&
		current.Category != "電影" && current.Category != "短劇" &&
		current.Category != "漫劇" {
		seriesTitle = gimySeriesTitle
	}
	// ppnix seasons are separate works titled 「X 第N季」
	// （無間警探 第一季～第四季 tv/9437–9440, 慶餘年 第一/二季，
	// verified live 2026-12-24); the detail page carries no
	// sibling-season rail, so title search is the only route.
	// TV works also carry bare trailing season numbers
	// （喜人奇妙夜/2/3 tv/4061, tv/4062, tv/9495). Bare numbers
	// apply to 電視劇 only: a movie sequel （博物館驚魂夜2) is
	// not a season, and movie candidates never join a TV series.
	ppnixTV := current.Source == sourcePPNix &&
		strings.HasPrefix(current.SourceID, "tv/")
	if ppnixTV {
		seriesTitle = ppnixSeriesTitle
	}
	base := strings.TrimSpace(current.Title)
	if current.Source == sourceGimyAI {
		base = gimyStripTitleSuffix(base)
	}
	currentNumber, unit := 0, ""
	if parsedBase, number, parsedUnit, found := seriesTitle(current.Title); found {
		base, currentNumber, unit = parsedBase, number, parsedUnit
	}
	if base == "" {
		return nil, nil
	}
	baseKey := hongguoSearchText(base)
	if baseKey == "" {
		return nil, nil
	}

	candidates := map[int][]Drama{}
	seenIDs := map[string]bool{}
	classify := func(item Drama) {
		if item.ID == "" || item.Source != current.Source || seenIDs[item.ID] {
			return
		}
		if ppnixTV && !strings.HasPrefix(item.SourceID, "tv/") {
			return
		}
		seenIDs[item.ID] = true
		title := item.DisplayTitle()
		itemBase, number, itemUnit, hasSeason := seriesTitle(title)
		if hasSeason {
			if hongguoSearchText(itemBase) != baseKey {
				return
			}
			if unit == "" {
				unit = itemUnit
			} else if itemUnit != unit {
				return
			}
			candidates[number] = append(candidates[number], item)
			return
		}
		// Exact unnumbered base title is season 1 only when numbered
		// siblings exist; decided after the search completes.
		// gimyai's unnumbered season may carry the language tail
		// （快樂老家粵語 beside 快樂老家第二季粵語）.
		if current.Source == sourceGimyAI {
			title = gimyStripTitleSuffix(title)
		}
		if hongguoSearchText(title) == baseKey {
			candidates[0] = append(candidates[0], item)
		}
	}
	// Detail-page seed candidates (gimyai 同系列/推薦 rails) are
	// classified by the same exact-base rule as search results.
	for _, item := range seedCandidates {
		classify(item)
	}
	searchCtx, cancelSearch := context.WithTimeout(ctx, 30*time.Second)
	defer cancelSearch()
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
			classify(item)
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
	if degradeSearchError && current.Source != sourcePPNix {
		// Degrade mode: return the matched seasons immediately.
		// Per-candidate detail hydration is a request burst that
		// can delay the answer past the detail page's budget, so
		// the chips never appear. Duplicate seasons keep the
		// best-scored record; episode counts come from the
		// catalog rows when present.
		// ppnix is the exception: its catalog cards carry no
		// episode count at all (empty note badge in native HTML,
		// verified live 2026-12-24), so without detail hydration
		// every season chip would be count-less. Search having
		// succeeded natively proves this network is not walled,
		// and hydration stays bounded well inside the UI's 60s
		// background budget; a failed count just stays absent.
		best := map[int]counted{}
		for _, job := range jobs {
			existing, found := best[job.number]
			if !found || genericSeasonCandidateBetter(job.item, job.count, existing.item, existing.count, current.ID) {
				best[job.number] = job
			}
		}
		return buildGenericSeasons(current, baseKey, unit, best), nil
	}
	totalBudget, itemBudget := 60*time.Second, 25*time.Second
	if degradeSearchError {
		// ppnix bounded hydration (see above).
		totalBudget, itemBudget = 15*time.Second, 8*time.Second
	}
	best := hydrateGenericSeasonCounts(
		ctx, jobs, detailCount, current.ID, totalBudget, itemBudget)
	return buildGenericSeasons(current, baseKey, unit, best), nil
}

// hydrateGenericSeasonCounts fills per-candidate chapter counts
// with bounded concurrency and budgets, then picks the most
// complete record per season. A failed or timed-out count leaves
// the candidate count-less instead of failing the season list.
func hydrateGenericSeasonCounts(
	ctx context.Context,
	jobs []genericSeasonCounted,
	detailCount seriesSeasonDetailCountFunc,
	currentID string,
	totalBudget, itemBudget time.Duration,
) map[int]genericSeasonCounted {
	hydrateCtx, cancelHydrate := context.WithTimeout(ctx, totalBudget)
	defer cancelHydrate()
	results := make(chan genericSeasonCounted, len(jobs))
	var workers sync.WaitGroup
	semaphore := make(chan struct{}, 3)
	for _, job := range jobs {
		workers.Add(1)
		go func(job genericSeasonCounted) {
			defer workers.Done()
			select {
			case semaphore <- struct{}{}:
			case <-hydrateCtx.Done():
				results <- job
				return
			}
			defer func() { <-semaphore }()
			itemCtx, cancelItem := context.WithTimeout(hydrateCtx, itemBudget)
			count, err := detailCount(itemCtx, job.item)
			cancelItem()
			if err == nil {
				job.count = count
			}
			results <- job
		}(job)
	}
	go func() { workers.Wait(); close(results) }()
	best := map[int]genericSeasonCounted{}
	for result := range results {
		existing, found := best[result.number]
		if !found || genericSeasonCandidateBetter(result.item, result.count, existing.item, existing.count, currentID) {
			best[result.number] = result
		}
	}
	return best
}

// ppnixSeriesTitle reads ppnix TV season markers: the explicit
// 第N季/部 form plus a bare trailing season digit 2–9
// （喜人奇妙夜2/3, verified live 2026-12-24). Callers restrict it
// to tv/ works and tv/ candidates, so movie sequels never join.
func ppnixSeriesTitle(title string) (base string, number int, unit string, ok bool) {
	if base, number, unit, ok = duoduoSeriesTitle(title); ok {
		return base, number, unit, true
	}
	runes := []rune(strings.TrimSpace(title))
	if len(runes) < 3 {
		return "", 0, "", false
	}
	last := runes[len(runes)-1]
	if last < '2' || last > '9' {
		return "", 0, "", false
	}
	if prev := runes[len(runes)-2]; prev >= '0' && prev <= '9' {
		return "", 0, "", false
	}
	base = strings.TrimSpace(string(runes[:len(runes)-1]))
	if len([]rune(base)) < 2 {
		return "", 0, "", false
	}
	return base, int(last - '0'), "季", true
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

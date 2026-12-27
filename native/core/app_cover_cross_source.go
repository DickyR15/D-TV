package core

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Cross-source exact-title poster fallback (Chen 2026-12-26:
// 努努影院《戀愛方程式》《諸神之戰3》《讓我來告訴你》站方佔位圖、
// 豆瓣預設圖被拒、年份 2030，外部目錄全 miss 後仍片名圖).
//
// Exact title alone is NOT identity — live verification the
// same day proved it twice: 楓林網《諸神之戰3》carries the
// first film's poster for a sequel that was never made, and
// 可可/楓林網《讓我來告訴你》is a different work entirely
// (Gabriel Byrne) from 努努影院's announced Emilia Clarke
// film. A cross-source candidate therefore only supplies its
// poster when its detail page corroborates the same work:
// a shared cast/director name, a substantially identical
// intro, or the same plausible release year with a compatible
// category. Uncorroborated exact-title hits are rejected and
// the card keeps the title-artwork fallback, which is never
// cached as a real poster.
var crossSourcePosterSources = []string{
	sourceDuoduo, sourceIkanBot, sourceKKYS, sourceXYKK,
	sourceNunuyy, sourcePPNix, sourceMaple,
}

const crossSourcePosterBudget = 8 * time.Second

// crossSourcePosterQueries are the search strings for one
// work: catalog title, its simplified form (mainland indexes
// miss the traditional query and vice versa — verified live
// 2026-12-26 on 楓林網/可可）, and the original-language alias
// the detail title appended （讓我來告訴你 Let Me Count The Ways).
func crossSourcePosterQueries(drama nativeDrama) []string {
	var queries []string
	seen := map[string]bool{}
	add := func(query string) {
		query = strings.TrimSpace(query)
		if query == "" || seen[query] || len(queries) >= 3 {
			return
		}
		seen[query] = true
		queries = append(queries, query)
	}
	add(drama.Title)
	add(strings.Map(hongguoSimplifiedRune, drama.Title))
	if alias := strings.TrimSpace(strings.TrimPrefix(
		drama.OriginalTitle, drama.Title)); alias != "" {
		add(alias)
	}
	return queries
}

// posterPeopleNames extracts cast/director names from tags
// （主演：A/B, 导演 X) and description lines （主演：A / B\n导演：X).
func posterPeopleNames(tags []string, description string) map[string]bool {
	names := map[string]bool{}
	add := func(value string) {
		for _, name := range splitSiteCastNames(value) {
			key := normalizeBangumiPosterExactTitle(name)
			if len([]rune(key)) >= 2 {
				names[key] = true
			}
		}
	}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		for _, prefix := range []string{"主演：", "主演:", "主演 ", "导演：", "导演:", "导演 ", "導演：", "導演:", "導演 "} {
			if strings.HasPrefix(tag, prefix) {
				add(strings.TrimPrefix(tag, prefix))
			}
		}
	}
	for _, line := range strings.FieldsFunc(description,
		func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		for _, prefix := range []string{"主演：", "主演:", "导演：", "导演:", "導演：", "導演:"} {
			if strings.HasPrefix(line, prefix) {
				add(strings.TrimPrefix(line, prefix))
			}
		}
	}
	return names
}

// posterIntroSimilarity is the rune-bigram Jaccard similarity
// of two intros after exact-title folding (script/punct
// differences between stations do not lower it).
func posterIntroSimilarity(a, b string) float64 {
	bigrams := func(value string) map[string]bool {
		runes := []rune(normalizeBangumiPosterExactTitle(value))
		set := map[string]bool{}
		for index := 0; index+1 < len(runes); index++ {
			set[string(runes[index:index+2])] = true
		}
		return set
	}
	left, right := bigrams(a), bigrams(b)
	if len(left) < 10 || len(right) < 10 {
		return 0
	}
	shared := 0
	for gram := range left {
		if right[gram] {
			shared++
		}
	}
	union := len(left) + len(right) - shared
	if union == 0 {
		return 0
	}
	return float64(shared) / float64(union)
}

// crossSourcePosterCorroborated reports whether a candidate
// detail row proves the same work as the drama needing a
// poster. Any one strong signal suffices; no signal (or a
// conflicting plausible year) rejects.
func crossSourcePosterCorroborated(drama nativeDrama, candidate Drama) bool {
	normalized := nativeNormalize(candidate)
	sourceYear := posterSourceYear(drama.OnlineDate)
	candidateYear := posterSourceYear(firstNonEmpty(
		candidate.OnlineDate, normalized.OnlineDate))
	if candidateYear == "" {
		for _, tag := range candidate.Tags {
			if year := posterSourceYear(tag); year != "" {
				candidateYear = year
				break
			}
		}
	}
	if sourceYear != "" && candidateYear != "" && sourceYear != candidateYear {
		return false
	}
	people := posterPeopleNames(drama.Tags, drama.Description)
	if len(people) > 0 {
		for name := range posterPeopleNames(candidate.Tags,
			firstNonEmpty(candidate.Intro, candidate.Desc)) {
			if people[name] {
				return true
			}
		}
	}
	if posterIntroSimilarity(drama.Description,
		firstNonEmpty(candidate.Intro, candidate.Desc)) >= 0.5 {
		return true
	}
	// Same plausible year + compatible category: the 2030
	// placeholder year counts as unknown and can never
	// corroborate by itself.
	if sourceYear != "" && sourceYear == candidateYear &&
		nativePosterTypeCompatible(drama,
			crossSourcePosterKind(normalized.Category)) {
		return true
	}
	return false
}

func crossSourcePosterKind(category string) string {
	switch {
	case strings.Contains(category, "電影"), strings.Contains(category, "电影"):
		return "movie"
	case category != "":
		return "tv"
	default:
		return ""
	}
}

func (d *Downloader) crossSourceSearch(
	ctx context.Context, source, query string,
) ([]Drama, error) {
	switch source {
	case sourceDuoduo:
		items, _, err := d.fetchDuoduoCatalogPage(ctx, 1, "", query)
		return items, err
	case sourceIkanBot:
		items, _, err := d.fetchIkanbotCatalogPage(ctx, 1, "", query)
		return items, err
	case sourceKKYS, sourceXYKK, sourceNunuyy:
		items, _, err := d.fetchManifestCatalog(ctx, source, 1, "", query, nil)
		return items, err
	case sourcePPNix, sourceMaple:
		items, _, err := d.fetchGeneralNewCatalog(ctx, source, 1, "", query)
		return items, err
	}
	return nil, errors.New("unsupported cross-source poster source")
}

func (d *Downloader) crossSourceDetail(
	ctx context.Context, source, sourceID string,
) (Drama, error) {
	switch source {
	case sourceDuoduo:
		detail, _, _, _, err := d.fetchDuoduoDetailRow(ctx, sourceID)
		return detail, err
	case sourceIkanBot:
		return d.fetchIkanbotCoverDetail(ctx, sourceID)
	case sourceKKYS, sourceXYKK, sourceNunuyy:
		detail, _, err := d.fetchManifestDetail(ctx, source, sourceID)
		return detail, err
	case sourcePPNix, sourceMaple:
		detail, _, err := d.fetchGeneralNewDetail(ctx, source, sourceID)
		return detail, err
	}
	return Drama{}, errors.New("unsupported cross-source poster source")
}

// crossSourcePosterAddress searches the other general sources
// for the exact title in parallel and returns the first
// corroborated candidate's poster (source priority order).
// Restricted/short-drama sources never query across, and a
// source never corroborates itself.
func (d *Downloader) crossSourcePosterAddress(
	ctx context.Context, drama nativeDrama,
) (string, error) {
	if d == nil || d.client == nil {
		return "", errors.New("跨片源海報搜尋用戶端尚未初始化")
	}
	own := canonicalProviderSource(drama.Source)
	if own == "" {
		own = sourceFromDramaID(drama.ID)
	}
	if !tmdbCastEligibleSource(own) || strings.TrimSpace(drama.Title) == "" {
		return "", nil
	}
	queries := crossSourcePosterQueries(drama)
	searchCtx, cancel := context.WithTimeout(ctx, crossSourcePosterBudget)
	defer cancel()

	type candidate struct {
		priority int
		source   string
		item     Drama
	}
	var mu sync.Mutex
	var candidates []candidate
	var wait sync.WaitGroup
	for priority, source := range crossSourcePosterSources {
		if source == own {
			continue
		}
		wait.Add(1)
		go func(priority int, source string) {
			defer wait.Done()
			for _, query := range queries {
				if searchCtx.Err() != nil {
					return
				}
				items, err := d.crossSourceSearch(searchCtx, source, query)
				if err != nil {
					continue
				}
				found := false
				for _, item := range items {
					if !nativePosterTitleMatches(drama.Title, item.Title) &&
						!nativePosterTitleMatches(
							strings.TrimSpace(strings.TrimPrefix(
								drama.OriginalTitle, drama.Title)),
							item.Title) {
						continue
					}
					cover := nativeText(item.Cover)
					if cover == "" || providerCoverLooksLikePlaceholder(cover) {
						continue
					}
					found = true
					mu.Lock()
					candidates = append(candidates,
						candidate{priority, source, item})
					mu.Unlock()
				}
				if found {
					return
				}
			}
		}(priority, source)
	}
	wait.Wait()
	if len(candidates) == 0 {
		return "", errors.New("跨片源找不到片名完全相符的海報")
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].priority < candidates[j].priority
	})
	// Corroborate in priority order, at most a few detail
	// fetches; an uncorroborated exact-title hit (wrong work,
	// wrong-season art) never supplies its poster.
	checked := 0
	for _, entry := range candidates {
		if checked >= 6 || searchCtx.Err() != nil {
			break
		}
		checked++
		detail, err := d.crossSourceDetail(
			searchCtx, entry.source, entry.item.SourceID)
		if err != nil {
			continue
		}
		if !crossSourcePosterCorroborated(drama, detail) {
			continue
		}
		cover := nativeText(entry.item.Cover)
		if detailCover := nativeText(detail.Cover); detailCover != "" &&
			!providerCoverLooksLikePlaceholder(detailCover) {
			cover = detailCover
		}
		if cover != "" {
			return cover, nil
		}
	}
	return "", errors.New("跨片源同名候選無法證明是同一作品，已略過")
}

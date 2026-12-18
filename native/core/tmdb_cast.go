package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// TMDB cast lookup for the detail page of general (non-Hongguo) sources.
//
// The API credential lives only in this native layer (staged at build
// time, see tmdb_cast_staged.go). It is never passed to JS modules or
// Dart and never logged: request errors are reduced to a status string
// so an api_key query parameter can never leak through an error value.
// Without a staged credential the lookup is fail-closed: no network
// request is made and the detail page omits the cast row.
//
// Attribution (TMDB API terms): the detail page shows the notice
// "This product uses the TMDB API but is not endorsed or certified by
// TMDB." next to the cast row. Cast data is cached in memory only for
// the current process, far below TMDB's six-month cache limit.

const (
	tmdbAPIBase    = "https://api.themoviedb.org/3"
	tmdbImageBase  = "https://image.tmdb.org/t/p/w185"
	tmdbCastLimit  = 12
	tmdbCacheLimit = 128
)

// tmdbAPIBaseOverride lets tests point the client at a local fake.
// Production code never sets it.
var tmdbAPIBaseOverride = ""

type tmdbCastMember struct {
	Name       string `json:"name"`
	Character  string `json:"character,omitempty"`
	ProfileURL string `json:"profileUrl,omitempty"`
}

type tmdbCastResult struct {
	Configured bool             `json:"configured"`
	Status     string           `json:"status"` // unconfigured | ok | no_match | error | ineligible
	Items      []tmdbCastMember `json:"items"`
}

// tmdbCastEligibleSource reports whether a source gets the TMDB cast
// row. Only the general primary sources qualify: Hongguo short dramas
// keep their existing detail page untouched, and restricted/adult
// sources never query TMDB.
func tmdbCastEligibleSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceHanxiaoquan, sourceDuoduo, sourceIkanBot, sourceFourKVM, sourceKKYS, sourceJisu:
		return true
	default:
		return false
	}
}

// tmdbCredential decodes the staged material. An empty or malformed
// value means "not configured" and the lookup stays fail-closed.
func tmdbCredential() string {
	material := strings.TrimSpace(tmdbStagedAPIKeyMaterial)
	if material == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(material)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != material {
		return ""
	}
	key := string(raw)
	if len(key) < 16 || len(key) > 1024 {
		return ""
	}
	for _, r := range key {
		if r <= ' ' || r >= 0x7f || r == '"' || r == '\\' {
			return ""
		}
	}
	return key
}

// tmdbBearerToken reports whether the credential is an API read access
// token (JWT shape) rather than a v3 API key. Tokens travel in the
// Authorization header; v3 keys use the api_key query parameter.
func tmdbBearerToken(key string) bool {
	return strings.Count(key, ".") == 2 && len(key) > 80
}

var tmdbCache = struct {
	sync.Mutex
	entries map[string]tmdbCastResult
}{entries: map[string]tmdbCastResult{}}

func tmdbCacheGet(key string) (tmdbCastResult, bool) {
	tmdbCache.Lock()
	defer tmdbCache.Unlock()
	result, ok := tmdbCache.entries[key]
	return result, ok
}

func tmdbCachePut(key string, result tmdbCastResult) {
	tmdbCache.Lock()
	defer tmdbCache.Unlock()
	if len(tmdbCache.entries) >= tmdbCacheLimit {
		tmdbCache.entries = map[string]tmdbCastResult{}
	}
	tmdbCache.entries[key] = result
}

// nativeTMDBCast resolves the main cast for one drama. It never returns
// an error to the caller: every failure mode degrades to an empty cast
// list so playback and the rest of the detail page are unaffected.
func (engine *nativeEngine) nativeTMDBCast(ctx context.Context, drama nativeDrama) tmdbCastResult {
	empty := func(status string, configured bool) tmdbCastResult {
		return tmdbCastResult{Configured: configured, Status: status, Items: []tmdbCastMember{}}
	}
	if !tmdbCastEligibleSource(drama.Source) {
		return empty("ineligible", tmdbCredential() != "")
	}
	key := tmdbCredential()
	if key == "" {
		return empty("unconfigured", false)
	}
	title := tmdbSearchTitle(drama.Title)
	if title == "" {
		return empty("no_match", true)
	}
	year := tmdbDramaYear(drama)
	cacheKey := canonicalProviderSource(drama.Source) + "|" + drama.ID + "|" + title + "|" + year
	if cached, ok := tmdbCacheGet(cacheKey); ok {
		return cached
	}
	client := tmdbHTTPClient(engine)
	if client == nil {
		return empty("error", true)
	}
	work, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	result := tmdbLookupCast(work, client, key, drama, title, year)
	if result.Status == "ok" || result.Status == "no_match" {
		tmdbCachePut(cacheKey, result)
	}
	return result
}

func tmdbHTTPClient(engine *nativeEngine) *http.Client {
	if engine == nil || engine.downloader == nil || engine.downloader.client == nil {
		return nil
	}
	client := *engine.downloader.client
	client.Timeout = 8 * time.Second
	return &client
}

func tmdbLookupCast(ctx context.Context, client *http.Client, key string, drama nativeDrama, title, year string) tmdbCastResult {
	empty := func(status string) tmdbCastResult {
		return tmdbCastResult{Configured: true, Status: status, Items: []tmdbCastMember{}}
	}
	mediaTypes := tmdbMediaTypeOrder(drama)
	hadError := false
	for _, mediaType := range mediaTypes {
		match, err := tmdbSearchMatch(ctx, client, key, mediaType, title, year)
		if err != nil {
			hadError = true
			continue
		}
		if match == nil {
			continue
		}
		items, err := tmdbCredits(ctx, client, key, mediaType, match.ID)
		if err != nil {
			hadError = true
			continue
		}
		if len(items) == 0 {
			return empty("no_match")
		}
		return tmdbCastResult{Configured: true, Status: "ok", Items: items}
	}
	if hadError {
		return empty("error")
	}
	return empty("no_match")
}

// tmdbMediaTypeOrder decides movie vs tv from the category first, then
// the episode count. The other type is still tried when the preferred
// one has no acceptable match, because source categories are noisy.
func tmdbMediaTypeOrder(drama nativeDrama) []string {
	haystack := strings.ToLower(drama.Category + " " + strings.Join(drama.Tags, " "))
	movieWords := []string{"電影", "电影", "movie", "film"}
	tvWords := []string{"電視劇", "电视剧", "連續劇", "连续剧", "影集", "動漫", "动漫", "動畫", "动画", "綜藝", "综艺", "劇集", "剧集", "tv", "anime"}
	for _, word := range movieWords {
		if strings.Contains(haystack, word) {
			return []string{"movie", "tv"}
		}
	}
	for _, word := range tvWords {
		if strings.Contains(haystack, word) {
			return []string{"tv", "movie"}
		}
	}
	if drama.Episodes > 1 {
		return []string{"tv", "movie"}
	}
	return []string{"movie", "tv"}
}

var (
	tmdbSeasonSuffix = regexp.MustCompile(`(?i)[\s·・:：\-—]*(第\s*[0-9一二三四五六七八九十]+\s*[季部]|season\s*[0-9]+|s[0-9]{1,2})$`)
	tmdbYearBracket  = regexp.MustCompile(`[\s·・:：\-—]*[(\[（\x{3010}]\s*(19|20)[0-9]{2}\s*[)\]）\x{3011}]$`)
)

// tmdbSearchTitle strips season/year decorations that TMDB titles do
// not carry, so "凡人修仙傳 第2季" still searches as the base title.
func tmdbSearchTitle(title string) string {
	value := strings.TrimSpace(title)
	for {
		next := tmdbSeasonSuffix.ReplaceAllString(value, "")
		next = tmdbYearBracket.ReplaceAllString(next, "")
		next = strings.TrimSpace(next)
		if next == value || next == "" {
			break
		}
		value = next
	}
	return value
}

// tmdbDramaYear extracts the release year from the online date, then
// from a year-shaped tag (several sources put "2020" in tags).
func tmdbDramaYear(drama nativeDrama) string {
	if year := bangumiPosterYear(drama.OnlineDate); year != "" {
		return year
	}
	for _, tag := range drama.Tags {
		if year := bangumiPosterYear(tag); year != "" && len(strings.TrimSpace(tag)) <= 6 {
			return year
		}
	}
	return ""
}

// tmdbNormalizeTitle folds a title for comparison: lowercase, no
// spaces or punctuation. Traditional/simplified characters are kept
// as-is; TMDB zh-TW search handles the query side.
func tmdbNormalizeTitle(value string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

type tmdbSearchCandidate struct {
	ID            int
	Title         string
	OriginalTitle string
	Year          string
	Popularity    float64
}

// tmdbCandidateScore rates one search result. An exact normalized
// title match is required unless the year also matches exactly, so a
// same-named different work does not borrow another cast.
func tmdbCandidateScore(candidate tmdbSearchCandidate, title, year string) (int, bool) {
	want := tmdbNormalizeTitle(title)
	exact := false
	partial := false
	for _, name := range []string{candidate.Title, candidate.OriginalTitle} {
		normalized := tmdbNormalizeTitle(name)
		if normalized == "" {
			continue
		}
		if normalized == want {
			exact = true
		} else if strings.Contains(normalized, want) || strings.Contains(want, normalized) {
			partial = true
		}
	}
	yearEqual := year != "" && candidate.Year == year
	yearNear := false
	if year != "" && candidate.Year != "" && !yearEqual {
		wantYear, err1 := strconv.Atoi(year)
		gotYear, err2 := strconv.Atoi(candidate.Year)
		if err1 == nil && err2 == nil {
			diff := wantYear - gotYear
			if diff < 0 {
				diff = -diff
			}
			yearNear = diff == 1
		}
	}
	switch {
	case exact:
		score := 100
		if yearEqual {
			score += 20
		} else if yearNear {
			score += 5
		} else if year != "" && candidate.Year != "" {
			score -= 30
		}
		return score, true
	case partial && yearEqual:
		return 60, true
	default:
		return 0, false
	}
}

func tmdbSearchMatch(ctx context.Context, client *http.Client, key, mediaType, title, year string) (*tmdbSearchCandidate, error) {
	// Search with the year first (the source metadata contract); if the
	// year-filtered search has no acceptable candidate (source years
	// are sometimes upload years), retry unfiltered and let the scorer
	// judge title+year together.
	attempts := []string{year}
	if year != "" {
		attempts = append(attempts, "")
	}
	var lastErr error
	for _, attemptYear := range attempts {
		candidates, err := tmdbSearch(ctx, client, key, mediaType, title, attemptYear)
		if err != nil {
			lastErr = err
			continue
		}
		var best *tmdbSearchCandidate
		bestScore := -1
		for i := range candidates {
			score, ok := tmdbCandidateScore(candidates[i], title, year)
			if !ok {
				continue
			}
			// Popularity only breaks near-ties between acceptable matches.
			weighted := score*1000 + int(candidates[i].Popularity)
			if weighted > bestScore {
				bestScore = weighted
				best = &candidates[i]
			}
		}
		if best != nil {
			return best, nil
		}
	}
	return nil, lastErr
}

func tmdbSearch(ctx context.Context, client *http.Client, key, mediaType, title, year string) ([]tmdbSearchCandidate, error) {
	query := url.Values{}
	query.Set("query", title)
	query.Set("language", "zh-TW")
	query.Set("include_adult", "false")
	query.Set("page", "1")
	if year != "" {
		if mediaType == "movie" {
			query.Set("year", year)
		} else {
			query.Set("first_air_date_year", year)
		}
	}
	var payload struct {
		Results []struct {
			ID            int     `json:"id"`
			Title         string  `json:"title"`
			Name          string  `json:"name"`
			OriginalTitle string  `json:"original_title"`
			OriginalName  string  `json:"original_name"`
			ReleaseDate   string  `json:"release_date"`
			FirstAirDate  string  `json:"first_air_date"`
			Popularity    float64 `json:"popularity"`
		} `json:"results"`
	}
	if err := tmdbGetJSON(ctx, client, key, "/search/"+mediaType, query, &payload); err != nil {
		return nil, err
	}
	candidates := make([]tmdbSearchCandidate, 0, len(payload.Results))
	for _, row := range payload.Results {
		if row.ID <= 0 {
			continue
		}
		name := row.Title
		if name == "" {
			name = row.Name
		}
		original := row.OriginalTitle
		if original == "" {
			original = row.OriginalName
		}
		date := row.ReleaseDate
		if date == "" {
			date = row.FirstAirDate
		}
		candidates = append(candidates, tmdbSearchCandidate{
			ID:            row.ID,
			Title:         name,
			OriginalTitle: original,
			Year:          bangumiPosterYear(date),
			Popularity:    row.Popularity,
		})
	}
	return candidates, nil
}

var tmdbProfilePathPattern = regexp.MustCompile(`^/[A-Za-z0-9._-]+$`)

// tmdbProfileURL builds the avatar URL on the fixed TMDB image CDN
// host. Anything that is not a plain profile path yields no avatar,
// so a hostile or malformed payload cannot point the UI at another
// host (allowlist by construction).
func tmdbProfileURL(profilePath string) string {
	profilePath = strings.TrimSpace(profilePath)
	if !tmdbProfilePathPattern.MatchString(profilePath) {
		return ""
	}
	return tmdbImageBase + profilePath
}

func tmdbCredits(ctx context.Context, client *http.Client, key, mediaType string, id int) ([]tmdbCastMember, error) {
	query := url.Values{}
	query.Set("language", "zh-TW")
	var payload struct {
		Cast []struct {
			ID          int    `json:"id"`
			Name        string `json:"name"`
			Character   string `json:"character"`
			ProfilePath string `json:"profile_path"`
			Order       int    `json:"order"`
		} `json:"cast"`
	}
	path := "/" + mediaType + "/" + strconv.Itoa(id) + "/credits"
	if err := tmdbGetJSON(ctx, client, key, path, query, &payload); err != nil {
		return nil, err
	}
	sort.SliceStable(payload.Cast, func(i, j int) bool {
		return payload.Cast[i].Order < payload.Cast[j].Order
	})
	items := []tmdbCastMember{}
	seen := map[int]bool{}
	for _, row := range payload.Cast {
		name := strings.TrimSpace(row.Name)
		if name == "" || (row.ID > 0 && seen[row.ID]) {
			continue
		}
		seen[row.ID] = true
		items = append(items, tmdbCastMember{
			Name:       name,
			Character:  strings.TrimSpace(row.Character),
			ProfileURL: tmdbProfileURL(row.ProfilePath),
		})
		if len(items) >= tmdbCastLimit {
			break
		}
	}
	return items, nil
}

// tmdbGetJSON performs one TMDB API GET. Errors are deliberately
// generic: the raw transport error would embed the request URL, which
// carries the api_key for v3 credentials.
func tmdbGetJSON(ctx context.Context, client *http.Client, key, path string, query url.Values, target any) error {
	base := tmdbAPIBase
	if tmdbAPIBaseOverride != "" {
		base = tmdbAPIBaseOverride
	}
	if !tmdbBearerToken(key) {
		query.Set("api_key", key)
	}
	endpoint := base + path + "?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errors.New("tmdb request build failed")
	}
	request.Header.Set("Accept", "application/json")
	if tmdbBearerToken(key) {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("tmdb request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("tmdb request rejected")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20+1))
	if err != nil || len(body) > 2<<20 {
		return errors.New("tmdb response unreadable")
	}
	if err := json.Unmarshal(body, target); err != nil {
		return errors.New("tmdb response invalid")
	}
	return nil
}

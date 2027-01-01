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

// cleanCastName strips label punctuation and whitespace clinging to
// the edges of a cast name (Chen 2026-12-21: 楓林網 site cast showed
// ": 郭麒麟" because the 主演 tag's colon rode into the first name).
// Interior characters are untouched. Applied on the TMDB, Douban
// and site-cast paths alike; Dart mirrors it for the immediate
// site-cast row and the retained cast cache.
func cleanCastName(value string) string {
	return strings.Trim(value, " \t\r\n:：;；,，、/／|·•-—_~～")
}

// cleanCastNames cleans and deduplicates site-supplied 主演 names
// before they ride a drama tag.
func cleanCastNames(names []string) []string {
	var cleaned []string
	for _, name := range names {
		if name = cleanCastName(name); name != "" &&
			!containsString(cleaned, name) {
			cleaned = append(cleaned, name)
		}
	}
	return cleaned
}

// siteCastPlaceholderNames are site filler values, never actors
// （未知/內詳 on legacy details, 暫無 on 小鴨看看）.
var siteCastPlaceholderNames = map[string]bool{
	"未知": true, "內詳": true, "内详": true,
	"暫無": true, "暂无": true, "無": true, "无": true,
	"不詳": true, "不详": true,
}

// splitSiteCastNames splits one site 主演 string into names. When
// the site separates names with punctuation (/ ， 、 ;), spaces
// inside a name survive (ppnix foreign casts: "James Stewart /
// Kim Novak" — whitespace splitting shredded them into first/last
// fragments). Only a separator-free string (韓小圈 legacy
// space-separated lists) splits on whitespace.
func splitSiteCastNames(value string) []string {
	value = cleanCastName(value)
	if value == "" {
		return nil
	}
	separator := func(r rune) bool {
		return r == '/' || r == '／' || r == ',' || r == '，' ||
			r == '、' || r == ';' || r == '；' || r == '|'
	}
	parts := strings.FieldsFunc(value, separator)
	if len(parts) <= 1 {
		parts = strings.Fields(value)
	}
	var names []string
	for _, part := range parts {
		name := cleanCastName(part)
		if name == "" || siteCastPlaceholderNames[name] ||
			len([]rune(name)) > 40 ||
			strings.HasPrefix(name, "导演") ||
			strings.HasPrefix(name, "導演") {
			continue
		}
		if !containsString(names, name) {
			names = append(names, name)
		}
		if len(names) >= tmdbCastLimit {
			break
		}
	}
	return names
}

// siteCastTag renders site 主演 names as the one detail tag every
// cast path reads （主演：a/b/c), or "" when the site lists none.
// Providers call this instead of hand-joining so the Dart
// immediate row and the core fallback parse one shape.
func siteCastTag(names []string) string {
	cleaned := cleanCastNames(names)
	var kept []string
	for _, name := range cleaned {
		if siteCastPlaceholderNames[name] || len([]rune(name)) > 40 {
			continue
		}
		kept = append(kept, name)
		if len(kept) >= tmdbCastLimit {
			break
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return "主演：" + strings.Join(kept, "/")
}

type tmdbCastResult struct {
	Configured bool             `json:"configured"`
	Status     string           `json:"status"`           // unconfigured | ok | no_match | error | ineligible
	Source     string           `json:"source,omitempty"` // tmdb | douban
	Items      []tmdbCastMember `json:"items"`
}

// tmdbCastEligibleSource reports whether a source gets the TMDB cast
// row. Only the general primary sources qualify: Hongguo short dramas
// keep their existing detail page untouched, and restricted/adult
// sources never query TMDB.
func tmdbCastEligibleSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceHanxiaoquan, sourceDuoduo, sourceIkanBot, sourceFourKVM, sourceKKYS, sourceXYKK, sourceNunuyy, sourcePPNix, sourceGimyAI, sourceMaple:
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
	title := tmdbSearchTitle(drama.Title)
	if title == "" {
		// No searchable title: TMDB/Douban cannot run, but the
		// site's own 主演 list still can.
		if items := siteActorsCast(drama); len(items) > 0 {
			return tmdbCastResult{Configured: key != "", Status: "ok", Source: "site", Items: items}
		}
		return empty("no_match", key != "")
	}
	year := tmdbDramaYear(drama)
	cacheKey := canonicalProviderSource(drama.Source) + "|" + drama.ID + "|" + title + "|" + year
	if cached, ok := tmdbCacheGet(cacheKey); ok {
		return cached
	}
	client := tmdbHTTPClient(engine)
	if client == nil {
		return empty("error", key != "")
	}
	work, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var result tmdbCastResult
	if key != "" {
		// Alias variants: 《信號2》 has no TMDB/Douban entry
		// under the canonical name (Douban indexes it as
		// 第二个信号), so the cast row stayed empty while
		// neighbouring works showed cast (Chen 2026-12-31).
		// Try the site original title and known aliases,
		// exact-match scoring unchanged per variant.
		for _, variant := range tmdbCastTitleVariants(drama, title) {
			result = tmdbLookupCast(work, client, key, drama, variant, year)
			if result.Status == "ok" && len(result.Items) > 0 {
				break
			}
		}
		if result.Status == "ok" {
			result.Source = "tmdb"
		}
	} else {
		result = empty("unconfigured", false)
	}
	// Douban fallback: Chinese-language titles (short dramas, web
	// dramas) often have thin TMDB coverage, so when TMDB has no
	// match, errors, or returns too few cast members, consult
	// Douban's public mobile endpoints. Only with a configured TMDB
	// credential: without staging the cast row stays fail-closed and
	// no network request is made at all. Any Douban failure
	// (including a login/verification wall) fails closed and the
	// TMDB result stands.
	if key != "" && len(result.Items) < 3 {
		var items []tmdbCastMember
		for _, variant := range tmdbCastTitleVariants(drama, title) {
			if got := doubanLookupCast(work, client, drama, variant, year); len(got) > len(items) {
				items = got
			}
			if len(items) >= 3 {
				break
			}
		}
		if len(items) > len(result.Items) {
			result = tmdbCastResult{
				Configured: key != "",
				Status:     "ok",
				Source:     "douban",
				Items:      items,
			}
		}
	}
	// Last resort: the source detail itself lists 主演 names (韓小圈
	// tags). Show them with initial avatars rather than no cast row
	// (冬季2026: TMDB/Douban have no match, site lists two actors).
	// This path needs no credential and no network, so it also runs
	// in builds without a staged TMDB key (PR test builds, Chen
	// 2026-12-21: 站方主演先顯示）; the formal order stays
	// TMDB → 豆瓣 → 站方 whenever a key is configured.
	if len(result.Items) == 0 {
		if items := siteActorsCast(drama); len(items) > 0 {
			result = tmdbCastResult{Configured: key != "", Status: "ok", Source: "site", Items: items}
		}
	}
	// Never cache an unconfigured site-only answer: a credential
	// staged later in the same process must still reach TMDB.
	if key != "" && (result.Status == "ok" || result.Status == "no_match") {
		tmdbCachePut(cacheKey, result)
	}
	return result
}

// tmdbCastTitleVariants lists search titles in order: the
// canonical title, the site original title, and known aliases
// in both directions (canonical -> aliases, alias -> canonical).
func tmdbCastTitleVariants(drama nativeDrama, title string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(value string) {
		value = tmdbSearchTitle(value)
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	add(title)
	add(drama.OriginalTitle)
	for _, entry := range knownTitleAliases {
		if entry.canonical == title {
			for _, alias := range entry.aliases {
				add(alias)
			}
		}
		for _, alias := range entry.aliases {
			if alias == title {
				add(entry.canonical)
			}
		}
	}
	return out
}

func tmdbHTTPClient(engine *nativeEngine) *http.Client {
	if engine == nil || engine.downloader == nil || engine.downloader.client == nil {
		return nil
	}
	client := *engine.downloader.client
	client.Timeout = 5 * time.Second
	return &client
}

func tmdbLookupCast(ctx context.Context, client *http.Client, key string, drama nativeDrama, title, year string) tmdbCastResult {
	empty := func(status string) tmdbCastResult {
		return tmdbCastResult{Configured: true, Status: status, Items: []tmdbCastMember{}}
	}
	// Search movie and tv in parallel: serial probing doubled the
	// wait whenever the preferred type missed. Preferred type still
	// wins when both match.
	mediaTypes := tmdbMediaTypeOrder(drama)
	type outcome struct {
		index int
		items []tmdbCastMember
		err   bool
	}
	results := make(chan outcome, len(mediaTypes))
	for index, mediaType := range mediaTypes {
		go func(index int, mediaType string) {
			match, err := tmdbSearchMatch(ctx, client, key, mediaType, title, year)
			if err != nil {
				results <- outcome{index: index, err: true}
				return
			}
			if match == nil {
				results <- outcome{index: index}
				return
			}
			items, err := tmdbCredits(ctx, client, key, mediaType, match.ID)
			if err != nil {
				results <- outcome{index: index, err: true}
				return
			}
			results <- outcome{index: index, items: items}
		}(index, mediaType)
	}
	byIndex := make([]outcome, len(mediaTypes))
	for range mediaTypes {
		result := <-results
		byIndex[result.index] = result
	}
	hadError := false
	for _, result := range byIndex {
		if result.err {
			hadError = true
			continue
		}
		if len(result.items) > 0 {
			return tmdbCastResult{Configured: true, Status: "ok", Items: result.items}
		}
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
	tmdbYearSuffix   = regexp.MustCompile(`^(.+?)[\s·・:：\-—]*(19|20)[0-9]{2}$`)
)

// tmdbSearchTitle strips season/year decorations that TMDB titles do
// not carry, so "凡人修仙傳 第2季" still searches as the base title.
func tmdbSearchTitle(title string) string {
	// 面人 in titles (泥面人, Clayface) is the face sense; some
	// sources/conversions render it 麵人 (dough figurine). Search
	// with the correct title, keeping 捏麵人 intact.
	value := strings.TrimSpace(title)
	value = strings.ReplaceAll(value, "捏麵人", "\uE000")
	value = strings.ReplaceAll(value, "麵人", "面人")
	value = strings.ReplaceAll(value, "麪人", "面人")
	value = strings.ReplaceAll(value, "\uE000", "捏麵人")
	for {
		next := tmdbSeasonSuffix.ReplaceAllString(value, "")
		next = tmdbYearBracket.ReplaceAllString(next, "")
		// Source titles often append the year (冬季2026); TMDB and
		// Douban index the bare title (冬季).
		if match := tmdbYearSuffix.FindStringSubmatch(next); match != nil && len([]rune(match[1])) >= 2 {
			next = match[1]
		}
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
	PosterPath    string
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
			PosterPath    string  `json:"poster_path"`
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
			PosterPath:    row.PosterPath,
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

// tmdbCrewCharacter reports whether a TMDB character field is really
// a crew job title rather than a played role.
func tmdbCrewCharacter(character string) bool {
	value := strings.ToLower(strings.TrimSpace(character))
	if value == "" {
		return false
	}
	for _, job := range []string{
		"dialogue coach", "dialect coach", "voice coach", "makeup",
		"hair stylist", "hair designer", "costume", "wardrobe",
		"production assistant", "assistant director", "director",
		"producer", "screenplay", "writer", "editor", "composer",
		"cinematographer", "camera operator", "sound", "gaffer",
		"set decoration", "art direction", "casting", "continuity",
		"script supervisor", "stunt coordinator", "choreographer",
		"导演", "導演", "编剧", "編劇", "制片", "化妆", "化妝",
		"服装", "服裝", "摄影", "攝影", "剪辑", "剪輯",
	} {
		if strings.Contains(value, job) {
			return true
		}
	}
	return false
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
			Department  string `json:"known_for_department"`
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
	seenNames := map[string]bool{}
	for _, row := range payload.Cast {
		name := cleanCastName(row.Name)
		if name == "" || seenNames[name] || (row.ID > 0 && seen[row.ID]) {
			continue
		}
		// TMDB cast rows occasionally carry crew (Dialogue Coach,
		// Makeup Artist, ...) as the character name. The cast row
		// shows actors only.
		if department := strings.TrimSpace(row.Department); department != "" && !strings.EqualFold(department, "Acting") {
			continue
		}
		if tmdbCrewCharacter(row.Character) {
			continue
		}
		seen[row.ID] = true
		seenNames[name] = true
		items = append(items, tmdbCastMember{
			Name:       name,
			Character:  cleanCastName(row.Character),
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

// siteActorsCast parses actor names from source-supplied 主演 metadata
// (tags like "主演 林煐岷 이동건 /" or description text). No network,
// no avatars: the UI shows surname-initial circles.
func siteActorsCast(drama nativeDrama) []tmdbCastMember {
	var raw []string
	for _, tag := range drama.Tags {
		trimmed := strings.TrimSpace(tag)
		for _, prefix := range []string{"主演", "演员", "演員", "明星", "卡司"} {
			if strings.HasPrefix(trimmed, prefix) {
				raw = append(raw, strings.TrimSpace(strings.TrimPrefix(trimmed, prefix)))
			}
		}
	}
	if len(raw) == 0 {
		if match := regexp.MustCompile(`(?:主演|演员|演員|明星|卡司)[：:\s]+([^\n。；;]{2,80})`).FindStringSubmatch(drama.Description); match != nil {
			raw = append(raw, match[1])
		}
	}
	items := []tmdbCastMember{}
	seen := map[string]bool{}
	for _, chunk := range raw {
		for _, name := range splitSiteCastNames(strings.TrimLeft(chunk, "：: ")) {
			if seen[name] || tmdbCrewCharacter(name) {
				continue
			}
			seen[name] = true
			items = append(items, tmdbCastMember{Name: name})
			if len(items) >= tmdbCastLimit {
				return items
			}
		}
	}
	return items
}

// ---- Douban cast fallback ----
//
// Public mobile endpoints only (the same Rexxar API the poster repair
// already uses): subject_suggest for title search and
// /rexxar/api/v2/movie/{id}/celebrities for actors with avatars and
// characters. No login, no verification-wall bypass: a non-200 or
// malformed reply yields no cast and the detail page is unaffected.
// Requests are serialized with a minimum interval and results ride
// the shared in-memory cast cache.

var doubanCastGate = struct {
	sync.Mutex
	last time.Time
}{}

func doubanCastThrottle(ctx context.Context) error {
	doubanCastGate.Lock()
	defer doubanCastGate.Unlock()
	if wait := 600*time.Millisecond - time.Since(doubanCastGate.last); wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	doubanCastGate.last = time.Now()
	return nil
}

func doubanCastGetJSON(ctx context.Context, client *http.Client, address string, target any) error {
	if err := doubanCastThrottle(ctx); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", doubanMobileUserAgent)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Referer", "https://m.douban.com/movie/")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("douban request rejected")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20+1))
	if err != nil || len(body) > 2<<20 {
		return errors.New("douban response unreadable")
	}
	return json.Unmarshal(body, target)
}

// doubanSubjectID resolves the Douban subject for a drama: the
// source-supplied DoubanID when present (Duoduo carries one), else a
// title search scored like the TMDB matcher (exact title, year breaks
// ties) so a same-named different work does not borrow another cast.
func doubanSubjectID(ctx context.Context, client *http.Client, drama nativeDrama, title, year string) string {
	if validDoubanSubjectID(drama.DoubanID) {
		return strings.TrimSpace(drama.DoubanID)
	}
	var rows []struct {
		Title string `json:"title"`
		Year  string `json:"year"`
		ID    string `json:"id"`
	}
	address := "https://movie.douban.com/j/subject_suggest?q=" + url.QueryEscape(title)
	if err := doubanCastGetJSON(ctx, client, address, &rows); err != nil {
		return ""
	}
	// Canonicalize traditional/simplified variants on both sides:
	// source titles are often traditional while Douban titles are
	// simplified, and an exact-byte comparison would never match.
	best, bestScore := "", -1
	for _, row := range rows {
		if !validDoubanSubjectID(row.ID) {
			continue
		}
		score, ok := tmdbCandidateScore(tmdbSearchCandidate{
			Title: hongguoSearchText(row.Title),
			Year:  bangumiPosterYear(row.Year),
		}, hongguoSearchText(title), year)
		if ok && score > bestScore {
			best, bestScore = row.ID, score
		}
	}
	return best
}

var doubanAvatarHostPattern = regexp.MustCompile(`^img\d+\.doubanio\.com$`)

// doubanAvatarURL allowlists Douban's photo CDN hosts; anything else
// yields no avatar and the UI shows the surname-initial circle.
func doubanAvatarURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" ||
		!doubanAvatarHostPattern.MatchString(parsed.Host) ||
		!strings.HasPrefix(parsed.Path, "/view/") {
		return ""
	}
	parsed.RawQuery = ""
	return parsed.String()
}

func doubanLookupCast(ctx context.Context, client *http.Client, drama nativeDrama, title, year string) []tmdbCastMember {
	subjectID := doubanSubjectID(ctx, client, drama, title, year)
	if subjectID == "" {
		return nil
	}
	var payload struct {
		Actors []struct {
			Name      string `json:"name"`
			Character string `json:"character"`
			Avatar    struct {
				Large  string `json:"large"`
				Normal string `json:"normal"`
			} `json:"avatar"`
		} `json:"actors"`
	}
	address := doubanMobileDetailURL + url.PathEscape(subjectID) + "/celebrities"
	if err := doubanCastGetJSON(ctx, client, address, &payload); err != nil {
		return nil
	}
	items := []tmdbCastMember{}
	seen := map[string]bool{}
	for _, row := range payload.Actors {
		name := cleanCastName(row.Name)
		if name == "" || seen[name] {
			continue
		}
		if tmdbCrewCharacter(row.Character) {
			continue
		}
		seen[name] = true
		character := cleanCastName(row.Character)
		character = cleanCastName(strings.TrimPrefix(character, "饰"))
		character = cleanCastName(strings.TrimPrefix(character, "飾"))
		avatar := doubanAvatarURL(row.Avatar.Large)
		if avatar == "" {
			avatar = doubanAvatarURL(row.Avatar.Normal)
		}
		items = append(items, tmdbCastMember{
			Name:       name,
			Character:  character,
			ProfileURL: avatar,
		})
		if len(items) >= tmdbCastLimit {
			break
		}
	}
	return items
}

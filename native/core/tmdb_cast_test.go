package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func tmdbTestKey(t *testing.T, key string) {
	t.Helper()
	previous := tmdbStagedAPIKeyMaterial
	tmdbStagedAPIKeyMaterial = base64.StdEncoding.EncodeToString([]byte(key))
	t.Cleanup(func() { tmdbStagedAPIKeyMaterial = previous })
}

func tmdbTestEngine(client *http.Client) *nativeEngine {
	return &nativeEngine{downloader: &Downloader{client: client}}
}

// Synthetic payloads shaped like the public TMDB v3 documentation
// examples (search results + credits cast with profile_path/order).
func tmdbFakeServer(t *testing.T, calls *atomic.Int32, seen *[]string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var seenMu sync.Mutex
	note := func(v string) { seenMu.Lock(); *seen = append(*seen, v); seenMu.Unlock() }
	mux.HandleFunc("/search/tv", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		note(r.URL.Path + "?" + r.URL.RawQuery)
		if r.URL.Query().Get("api_key") == "" && r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		year := r.URL.Query().Get("first_air_date_year")
		results := []map[string]any{
			{"id": 111, "name": "凡人修仙傳", "original_name": "凡人修仙传", "first_air_date": "2019-01-01", "popularity": 90.0},
			{"id": 222, "name": "凡人修仙傳", "original_name": "凡人修仙传", "first_air_date": "2020-07-25", "popularity": 10.0},
			{"id": 333, "name": "凡人修仙傳外傳", "original_name": "凡人修仙传外传", "first_air_date": "2020-01-01", "popularity": 99.0},
		}
		if year == "2020" {
			results = results[1:]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	})
	mux.HandleFunc("/tv/222/credits", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		note(r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{"cast": []map[string]any{
			{"id": 2, "name": "楊天翔", "character": "韓立", "profile_path": nil, "order": 1},
			{"id": 1, "name": "錢文青", "character": "南宮婉", "profile_path": "/abc123.jpg", "order": 0},
			{"id": 3, "name": "壞路徑", "character": "", "profile_path": "https://evil.example/x.jpg", "order": 2},
			{"id": 1, "name": "錢文青", "character": "重複", "profile_path": "/dup.jpg", "order": 3},
			{"id": 4, "name": "  ", "character": "無名", "profile_path": "/noname.jpg", "order": 4},
		}})
	})
	mux.HandleFunc("/search/movie", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		note(r.URL.Path + "?" + r.URL.RawQuery)
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"id": 555, "title": "測試電影", "original_title": "Test Movie", "release_date": "2023-05-01", "popularity": 5.0},
		}})
	})
	mux.HandleFunc("/movie/555/credits", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		note(r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{"cast": []map[string]any{
			{"id": 9, "name": "Ada Example", "character": "Lead", "profile_path": "/ada.jpg", "order": 0},
		}})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	previous := tmdbAPIBaseOverride
	tmdbAPIBaseOverride = server.URL
	t.Cleanup(func() { tmdbAPIBaseOverride = previous })
	return server
}

func TestTMDBCastNoKeyFailClosedNoNetwork(t *testing.T) {
	previous := tmdbStagedAPIKeyMaterial
	tmdbStagedAPIKeyMaterial = ""
	t.Cleanup(func() { tmdbStagedAPIKeyMaterial = previous })
	var calls atomic.Int32
	engine := tmdbTestEngine(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, fmt.Errorf("must not be called")
	})})
	result := engine.nativeTMDBCast(context.Background(), nativeDrama{
		ID: "fourkvm:1", Source: "fourkvm", Title: "凡人修仙傳", Category: "動漫",
		OnlineDate: "2020", Episodes: 204,
	})
	if result.Configured || result.Status != "unconfigured" || len(result.Items) != 0 {
		t.Fatalf("no-key result = %+v, want unconfigured empty", result)
	}
	if calls.Load() != 0 {
		t.Fatalf("no-key lookup made %d network calls, want 0", calls.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTMDBCastSearchCreditsAndMatching(t *testing.T) {
	tmdbTestKey(t, "synthetic-test-key-0123456789")
	var calls atomic.Int32
	var seen []string
	tmdbFakeServer(t, &calls, &seen)
	engine := tmdbTestEngine(&http.Client{})
	result := engine.nativeTMDBCast(context.Background(), nativeDrama{
		ID: "fourkvm:fanren", Source: "fourkvm", Title: "凡人修仙傳 第2季",
		Category: "動漫", Tags: []string{"2020", "動畫"}, Episodes: 204,
	})
	if result.Status != "ok" || len(result.Items) != 3 {
		t.Fatalf("result = %+v, want ok with 3 deduped cast", result)
	}
	if result.Items[0].Name != "錢文青" ||
		result.Items[0].ProfileURL != "https://image.tmdb.org/t/p/w185/abc123.jpg" {
		t.Fatalf("first cast = %+v, want order-sorted with CDN avatar", result.Items[0])
	}
	if result.Items[1].Name != "楊天翔" || result.Items[1].ProfileURL != "" {
		t.Fatalf("no-photo cast = %+v, want empty avatar for initial fallback", result.Items[1])
	}
	if result.Items[2].ProfileURL != "" {
		t.Fatalf("hostile profile_path leaked as avatar: %+v", result.Items[2])
	}
	joined := strings.Join(seen, "\n")
	if !strings.Contains(joined, "/search/tv") || !strings.Contains(joined, "first_air_date_year=2020") {
		t.Fatalf("search did not use title+year tv endpoint: %s", joined)
	}
	if !strings.Contains(joined, "/tv/222/credits") {
		t.Fatalf("credits did not use year-matched candidate 222: %s", joined)
	}
	// Second lookup is served from the in-memory cache.
	before := calls.Load()
	again := engine.nativeTMDBCast(context.Background(), nativeDrama{
		ID: "fourkvm:fanren", Source: "fourkvm", Title: "凡人修仙傳 第2季",
		Category: "動漫", Tags: []string{"2020", "動畫"}, Episodes: 204,
	})
	if again.Status != "ok" || calls.Load() != before {
		t.Fatalf("cache miss on repeat lookup: %+v calls %d->%d", again, before, calls.Load())
	}
}

func TestTMDBCastMovieCategoryAndBearerToken(t *testing.T) {
	token := "aaaabbbbcccc.ddddeeeeffffgggghhhhiiiijjjjkkkkllllmmmmnnnnoooopppp.qqqqrrrrssssttttuuuu"
	tmdbTestKey(t, token)
	var calls atomic.Int32
	var seen []string
	tmdbFakeServer(t, &calls, &seen)
	engine := tmdbTestEngine(&http.Client{})
	result := engine.nativeTMDBCast(context.Background(), nativeDrama{
		ID: "ikanbot:movie-1", Source: "ikanbot", Title: "測試電影",
		Category: "電影", OnlineDate: "2023-05-01", Episodes: 1,
	})
	if result.Status != "ok" || len(result.Items) != 1 || result.Items[0].Name != "Ada Example" {
		t.Fatalf("movie result = %+v", result)
	}
	joined := strings.Join(seen, "\n")
	if !strings.Contains(joined, "/search/movie") || !strings.Contains(joined, "year=2023") {
		t.Fatalf("movie search missing year param: %s", joined)
	}
	if strings.Contains(joined, token) {
		t.Fatalf("bearer token leaked into request URL: %s", joined)
	}
}

func TestTMDBCastIneligibleSourcesNeverQuery(t *testing.T) {
	tmdbTestKey(t, "synthetic-test-key-0123456789")
	var calls atomic.Int32
	engine := tmdbTestEngine(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, fmt.Errorf("must not be called")
	})})
	for _, source := range []string{"hongguo", "missav", "chaoliu", "huangju", "dsd", ""} {
		result := engine.nativeTMDBCast(context.Background(), nativeDrama{
			ID: source + ":1", Source: source, Title: "測試", Episodes: 10,
		})
		if result.Status != "ineligible" || len(result.Items) != 0 {
			t.Fatalf("source %q result = %+v, want ineligible empty", source, result)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("ineligible sources made %d network calls", calls.Load())
	}
}

func TestTMDBCastErrorDoesNotLeakKey(t *testing.T) {
	key := "synthetic-secret-key-0123456789"
	tmdbTestKey(t, key)
	engine := tmdbTestEngine(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial failed for %s", r.URL.String())
	})})
	previous := tmdbAPIBaseOverride
	tmdbAPIBaseOverride = "https://api.themoviedb.org/3"
	t.Cleanup(func() { tmdbAPIBaseOverride = previous })
	result := engine.nativeTMDBCast(context.Background(), nativeDrama{
		ID: "kkys:err", Source: "kkys", Title: "錯誤測試", Category: "電視劇", Episodes: 40,
	})
	if result.Status != "error" || len(result.Items) != 0 {
		t.Fatalf("error result = %+v", result)
	}
	if strings.Contains(fmt.Sprintf("%+v", result), key) {
		t.Fatalf("result leaked the API key: %+v", result)
	}
}

func TestTMDBMatchingHelpers(t *testing.T) {
	if got := tmdbSearchTitle("凡人修仙傳 第2季"); got != "凡人修仙傳" {
		t.Fatalf("season strip = %q", got)
	}
	// 信號2 cast: canonical name has no TMDB/Douban entry;
	// variants must include the site original and aliases
	// (Douban indexes it as 第二个信号).
	variants := tmdbCastTitleVariants(
		nativeDrama{Title: "信號2", OriginalTitle: "第二個訊號 信號2"},
		"信號2",
	)
	joined := strings.Join(variants, "|")
	for _, want := range []string{"信號2", "第二個訊號 信號2", "第二个信号", "第二個信號"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("cast variants %q missing %q", joined, want)
		}
	}
	if got := tmdbSearchTitle("測試電影 (2023)"); got != "測試電影" {
		t.Fatalf("year strip = %q", got)
	}
	if got := tmdbDramaYear(nativeDrama{Tags: []string{"4k", "2020", "動畫"}}); got != "2020" {
		t.Fatalf("tag year = %q", got)
	}
	if got := tmdbDramaYear(nativeDrama{OnlineDate: "2021-03-04", Tags: []string{"2020"}}); got != "2021" {
		t.Fatalf("online date year = %q", got)
	}
	// Exact title with wrong year still beats partial title with right year,
	// and a partial title without the year is rejected outright.
	exactWrongYear, ok := tmdbCandidateScore(
		tmdbSearchCandidate{Title: "凡人修仙傳", Year: "2019"}, "凡人修仙傳", "2020")
	if !ok {
		t.Fatal("exact title candidate rejected")
	}
	partialRightYear, ok := tmdbCandidateScore(
		tmdbSearchCandidate{Title: "凡人修仙傳外傳", Year: "2020"}, "凡人修仙傳", "2020")
	if !ok || exactWrongYear <= partialRightYear {
		t.Fatalf("scores exact=%d partial=%d", exactWrongYear, partialRightYear)
	}
	if _, ok := tmdbCandidateScore(
		tmdbSearchCandidate{Title: "凡人修仙傳外傳", Year: "2019"}, "凡人修仙傳", "2020"); ok {
		t.Fatal("partial title with wrong year accepted")
	}
	if got := tmdbProfileURL("/ok_1-2.jpg"); got != "https://image.tmdb.org/t/p/w185/ok_1-2.jpg" {
		t.Fatalf("profile url = %q", got)
	}
	for _, bad := range []string{"", "abc.jpg", "//evil.example/x.jpg", "/../x.jpg", "/a b.jpg", "https://image.tmdb.org/t/p/w185/x.jpg"} {
		if got := tmdbProfileURL(bad); got != "" {
			t.Fatalf("profile url for %q = %q, want empty", bad, got)
		}
	}
}

func TestTMDBCastAuthorization(t *testing.T) {
	// Hongguo identity stays fail-closed for native actions; the cast
	// lookup is a general-source feature only.
	if err := nativeAuthorizeInput(nativeInput{
		Action: "tmdbCast",
		Drama:  nativeDrama{ID: "hongguo:100", Source: "hongguo"},
	}); err == nil {
		t.Fatal("hongguo tmdbCast authorized, want rejection")
	}
	if err := nativeAuthorizeInput(nativeInput{
		Action: "tmdbCast",
		Drama:  nativeDrama{ID: "fourkvm:100", Source: "fourkvm"},
	}); err != nil {
		t.Fatalf("fourkvm tmdbCast rejected: %v", err)
	}
}

func TestTMDBFacePersonTitleAndCrewFilter(t *testing.T) {
	if got := tmdbSearchTitle("泥麵人"); got != "泥面人" {
		t.Fatalf("search title = %q, want 泥面人", got)
	}
	if got := tmdbSearchTitle("捏麵人"); got != "捏麵人" {
		t.Fatalf("search title = %q, want 捏麵人", got)
	}
	for _, crew := range []string{"Dialogue Coach", "Makeup Artist", "導演"} {
		if !tmdbCrewCharacter(crew) {
			t.Fatalf("crew character %q not filtered", crew)
		}
	}
	for _, role := range []string{"Matt Hagen", "Caitlyn Corr", "韓立"} {
		if tmdbCrewCharacter(role) {
			t.Fatalf("role %q wrongly filtered", role)
		}
	}
}

func TestSiteActorsFallbackAndYearSuffix(t *testing.T) {
	if got := tmdbSearchTitle("冬季2026"); got != "冬季" {
		t.Fatalf("search title = %q, want 冬季", got)
	}
	items := siteActorsCast(nativeDrama{Tags: []string{"2026年", "导演 李顺音", "主演 林煐岷 이동건 /"}})
	if len(items) != 2 || items[0].Name != "林煐岷" || items[1].Name != "이동건" {
		t.Fatalf("site actors = %+v", items)
	}
}

func TestTMDBCastParallelSearchLatency(t *testing.T) {
	tmdbTestKey(t, "synthetic-test-key-0123456789")
	var calls atomic.Int32
	var seen []string
	tmdbFakeServer(t, &calls, &seen)
	slow := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		time.Sleep(150 * time.Millisecond)
		return http.DefaultTransport.RoundTrip(r)
	})}
	engine := tmdbTestEngine(slow)
	start := time.Now()
	result := engine.nativeTMDBCast(context.Background(), nativeDrama{
		ID: "fourkvm:latency", Source: "fourkvm", Title: "凡人修仙傳",
		Category: "動漫", Tags: []string{"2020"}, Episodes: 204,
	})
	elapsed := time.Since(start)
	t.Logf("parallel cast lookup elapsed=%s calls=%d", elapsed, calls.Load())
	if result.Status != "ok" {
		t.Fatalf("result = %+v", result)
	}
	// Serial movie+tv probing would take >=4 round trips (600ms);
	// parallel search+credits takes 2 (300ms).
	if elapsed > 500*time.Millisecond {
		t.Fatalf("lookup took %s, want parallel (<500ms)", elapsed)
	}
}

// Chen 2026-12-21: 楓林網 site cast showed ": 郭麒麟" — the 主演
// tag colon rode into the first name. Every cast path cleans edge
// punctuation and deduplicates by the cleaned name.
func TestCastNameCleaningAllPaths(t *testing.T) {
	for input, want := range map[string]string{
		": 郭麒麟":         "郭麒麟",
		"：郭麒麟":          "郭麒麟",
		" 金晨 ":          "金晨",
		"晏紫東、":          "晏紫東",
		"-Ada Example-": "Ada Example",
		"Jean-Luc":      "Jean-Luc",
		":":             "",
	} {
		if got := cleanCastName(input); got != want {
			t.Fatalf("cleanCastName(%q) = %q, want %q", input, got, want)
		}
	}
	items := siteActorsCast(nativeDrama{Tags: []string{
		"主演：: 郭麒麟/金晨/郭麒麟/晏紫東、",
	}})
	if len(items) != 3 || items[0].Name != "郭麒麟" ||
		items[1].Name != "金晨" || items[2].Name != "晏紫東" {
		t.Fatalf("site actors = %+v", items)
	}
	items = siteActorsCast(nativeDrama{
		Description: "主演：: 郭麒麟、金晨。劇情簡介",
	})
	if len(items) != 2 || items[0].Name != "郭麒麟" {
		t.Fatalf("description site actors = %+v", items)
	}
	if got := cleanCastNames([]string{": 郭麒麟", "郭麒麟", " 金晨 "}); len(got) != 2 || got[0] != "郭麒麟" {
		t.Fatalf("cleanCastNames = %v", got)
	}
}

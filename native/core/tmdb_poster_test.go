package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Synthetic TMDB search payloads for the poster fallback. The fake
// server answers /search/movie and /search/tv with the given rows.
func tmdbPosterFakeServer(
	t *testing.T,
	movieResults, tvResults []map[string]any,
	calls *atomic.Int32,
) {
	t.Helper()
	mux := http.NewServeMux()
	serve := func(results []map[string]any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.URL.Query().Get("api_key") == "" && r.Header.Get("Authorization") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		}
	}
	mux.HandleFunc("/search/movie", serve(movieResults))
	mux.HandleFunc("/search/tv", serve(tvResults))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	previous := tmdbAPIBaseOverride
	tmdbAPIBaseOverride = server.URL
	t.Cleanup(func() { tmdbAPIBaseOverride = previous })
}

func TestTMDBPosterExactHit(t *testing.T) {
	tmdbTestKey(t, "synthetic-test-key-0123456789")
	var calls atomic.Int32
	tmdbPosterFakeServer(t, []map[string]any{
		{"id": 11, "title": "戀愛方程式外傳", "original_title": "戀愛方程式外傳",
			"release_date": "2026-01-01", "poster_path": "/wrong.jpg"},
		{"id": 12, "title": "戀愛方程式", "original_title": "恋爱方程式",
			"release_date": "2026-02-14", "poster_path": "/exactPoster1.jpg"},
		{"id": 13, "title": "戀愛方程式", "original_title": "戀愛方程式",
			"release_date": "2026-02-14", "poster_path": "https://evil.example/x.jpg"},
	}, nil, &calls)
	downloader := &Downloader{client: &http.Client{}}
	address, err := downloader.tmdbPosterAddress(context.Background(), nativeDrama{
		ID: "nunuyy:love", Source: sourceNunuyy, Title: "戀愛方程式",
		Category: "電影", OnlineDate: "2026", Episodes: 1,
	})
	if err != nil {
		t.Fatalf("tmdbPosterAddress error: %v", err)
	}
	if address != "https://image.tmdb.org/t/p/w500/exactPoster1.jpg" {
		t.Fatalf("address = %q, want exact-title w500 poster", address)
	}
}

func TestTMDBPosterFutureSourceYearUniqueHit(t *testing.T) {
	tmdbTestKey(t, "synthetic-test-key-0123456789")
	futureYear := strconv.Itoa(time.Now().Year() + 4)
	if got := posterSourceYear(futureYear); got != "" {
		t.Fatalf("posterSourceYear(%s) = %q, want unknown", futureYear, got)
	}
	nextYear := strconv.Itoa(time.Now().Year() + 1)
	if got := posterSourceYear(nextYear); got != nextYear {
		t.Fatalf("posterSourceYear(%s) = %q, want kept", nextYear, got)
	}
	var calls atomic.Int32
	tmdbPosterFakeServer(t, []map[string]any{
		{"id": 21, "title": "諸神之戰3", "original_title": "諸神之戰3",
			"release_date": "2026-06-01", "poster_path": "/gods3.jpg"},
	}, nil, &calls)
	downloader := &Downloader{client: &http.Client{}}
	address, err := downloader.tmdbPosterAddress(context.Background(), nativeDrama{
		ID: "nunuyy:gods3", Source: sourceNunuyy, Title: "諸神之戰3",
		Category: "電影", OnlineDate: futureYear, Episodes: 1,
	})
	if err != nil {
		t.Fatalf("future-year unique exact hit rejected: %v", err)
	}
	if address != "https://image.tmdb.org/t/p/w500/gods3.jpg" {
		t.Fatalf("address = %q, want gods3 poster", address)
	}
}

func TestTMDBPosterAmbiguousExactRejectedUnlessYearDisambiguates(t *testing.T) {
	tmdbTestKey(t, "synthetic-test-key-0123456789")
	results := []map[string]any{
		{"id": 31, "title": "同名電影", "original_title": "同名電影",
			"release_date": "2019-01-01", "poster_path": "/old.jpg"},
		{"id": 32, "title": "同名電影", "original_title": "同名電影",
			"release_date": "2024-01-01", "poster_path": "/new.jpg"},
	}
	var calls atomic.Int32
	tmdbPosterFakeServer(t, results, nil, &calls)
	downloader := &Downloader{client: &http.Client{}}

	// Unknown (implausibly future) source year cannot disambiguate
	// two exact matches with different posters.
	futureYear := strconv.Itoa(time.Now().Year() + 4)
	address, err := downloader.tmdbPosterAddress(context.Background(), nativeDrama{
		ID: "nunuyy:same", Source: sourceNunuyy, Title: "同名電影",
		Category: "電影", OnlineDate: futureYear, Episodes: 1,
	})
	if err == nil || address != "" {
		t.Fatalf("ambiguous exact = %q, %v; want rejection", address, err)
	}

	// A plausible source year matching exactly one candidate picks it.
	address, err = downloader.tmdbPosterAddress(context.Background(), nativeDrama{
		ID: "nunuyy:same", Source: sourceNunuyy, Title: "同名電影",
		Category: "電影", OnlineDate: "2024", Episodes: 1,
	})
	if err != nil || address != "https://image.tmdb.org/t/p/w500/new.jpg" {
		t.Fatalf("year-disambiguated = %q, %v; want new.jpg", address, err)
	}
}

func TestTMDBPosterNoCredentialSkipsWithoutNetworkOrError(t *testing.T) {
	previous := tmdbStagedAPIKeyMaterial
	tmdbStagedAPIKeyMaterial = ""
	t.Cleanup(func() { tmdbStagedAPIKeyMaterial = previous })
	var calls atomic.Int32
	downloader := &Downloader{client: &http.Client{Transport: roundTripFunc(
		func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, fmt.Errorf("must not be called for TMDB")
		},
	)}}
	address, err := downloader.tmdbPosterAddress(context.Background(), nativeDrama{
		ID: "nunuyy:love", Source: sourceNunuyy, Title: "戀愛方程式",
		Category: "電影", OnlineDate: "2030", Episodes: 1,
	})
	if address != "" || err != nil {
		t.Fatalf("no-credential = %q, %v; want silent skip", address, err)
	}
	if calls.Load() != 0 {
		t.Fatalf("no-credential lookup made %d network calls, want 0", calls.Load())
	}
}

func TestTMDBPosterIneligibleSourceNeverQueries(t *testing.T) {
	tmdbTestKey(t, "synthetic-test-key-0123456789")
	var calls atomic.Int32
	downloader := &Downloader{client: &http.Client{Transport: roundTripFunc(
		func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, fmt.Errorf("must not be called")
		},
	)}}
	address, err := downloader.tmdbPosterAddress(context.Background(), nativeDrama{
		ID: "hongguo:1", Source: "hongguo", Title: "短劇測試", Episodes: 80,
	})
	if address != "" || err != nil {
		t.Fatalf("ineligible = %q, %v; want silent skip", address, err)
	}
	if calls.Load() != 0 {
		t.Fatalf("ineligible lookup made %d network calls, want 0", calls.Load())
	}
}

func TestTMDBPosterURLAllowlist(t *testing.T) {
	if got := tmdbPosterURL("/abcDEF123_-x.jpg"); got != "https://image.tmdb.org/t/p/w500/abcDEF123_-x.jpg" {
		t.Fatalf("valid poster path = %q", got)
	}
	for _, bad := range []string{
		"", "abc.jpg", "/../secret.jpg", "/a/b.jpg", "/abc.jpg?x=1",
		"https://evil.example/abc.jpg", "//evil.example/abc.jpg",
		"/abc.gif", "/abc", "/ab c.jpg", "/abc.jpg/extra",
	} {
		if got := tmdbPosterURL(bad); got != "" {
			t.Fatalf("tmdbPosterURL(%q) = %q, want rejected", bad, got)
		}
	}
}

// The Douban title search shares the future-year rule: a 2030-style
// source year is unknown and must not block the exact unique hit.
func TestDoubanSuggestedPosterFutureSourceYearUniqueHit(t *testing.T) {
	futureYear := strconv.Itoa(time.Now().Year() + 4)
	body := `[{"id":"1234567","title":"戀愛方程式","type":"movie","year":"2026",` +
		`"img":"https://img1.doubanio.com/view/photo/s_ratio_poster/public/p123.jpg"}]`
	downloader := &Downloader{client: &http.Client{Transport: roundTripFunc(
		func(r *http.Request) (*http.Response, error) {
			if !strings.Contains(r.URL.Host, "douban.com") {
				return nil, fmt.Errorf("unexpected host %s", r.URL.Host)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		},
	)}}
	address, err := downloader.doubanSuggestedPosterAddress(context.Background(), nativeDrama{
		ID: "nunuyy:love", Source: sourceNunuyy, Title: "戀愛方程式",
		Category: "電影", OnlineDate: futureYear, Episodes: 1,
	})
	if err != nil {
		t.Fatalf("douban future-year unique hit rejected: %v", err)
	}
	if address != "https://img1.doubanio.com/view/photo/s_ratio_poster/public/p123.jpg" {
		t.Fatalf("address = %q", address)
	}
}

// Chain order: Bangumi and the Douban title search miss, TMDB hits,
// and TVmaze (later in the chain) is never reached.
func TestExternalPosterChainUsesTMDBBeforeTVMaze(t *testing.T) {
	tmdbTestKey(t, "synthetic-test-key-0123456789")
	var tmdbCalls atomic.Int32
	tmdbPosterFakeServer(t, nil, []map[string]any{
		{"id": 41, "name": "讓我來告訴你", "original_name": "讓我來告訴你",
			"first_air_date": "2026-03-01", "poster_path": "/tellYou.jpg"},
	}, &tmdbCalls)
	var tvmazeCalls atomic.Int32
	downloader := &Downloader{client: &http.Client{Transport: roundTripFunc(
		func(r *http.Request) (*http.Response, error) {
			// The TMDB fake server is reached through the default
			// transport in production shape; here route by host.
			switch {
			case strings.Contains(r.URL.Host, "tvmaze.com"):
				tvmazeCalls.Add(1)
				return nil, fmt.Errorf("TVmaze must not be reached")
			case strings.Contains(r.URL.Host, "bgm.tv"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"data":[]}`)),
					Header:     make(http.Header),
				}, nil
			case strings.Contains(r.URL.Host, "douban.com"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`[]`)),
					Header:     make(http.Header),
				}, nil
			default:
				return http.DefaultTransport.RoundTrip(r)
			}
		},
	)}}
	address, err := downloader.externalPosterAddress(context.Background(), nativeDrama{
		ID: "nunuyy:tell", Source: sourceNunuyy, Title: "讓我來告訴你",
		Category: "電視劇", OnlineDate: "2030", Episodes: 12,
	})
	if err != nil {
		t.Fatalf("externalPosterAddress error: %v", err)
	}
	if address != "https://image.tmdb.org/t/p/w500/tellYou.jpg" {
		t.Fatalf("address = %q, want TMDB poster", address)
	}
	if tvmazeCalls.Load() != 0 {
		t.Fatalf("TVmaze called %d times after TMDB hit", tvmazeCalls.Load())
	}
}

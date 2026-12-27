package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

// ppnixCountsRewriteTransport sends the core's ppnix detail
// requests to the httptest server, path intact.
type ppnixCountsRewriteTransport struct {
	target *url.URL
}

func (transport ppnixCountsRewriteTransport) RoundTrip(
	request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.URL.Scheme = transport.target.Scheme
	clone.URL.Host = transport.target.Host
	clone.Host = ""
	return http.DefaultTransport.RoundTrip(clone)
}

// First-paint ppnix counts (WebView catalog): a TV detail whose
// inline infoid binds to the work proves its count; a spliced
// detail (infoid of another work) proves nothing; movie ids and
// duplicates never spend a request; and the call waits past
// the 1200ms catalog foreground budget for completion.
func TestCatalogEpisodeCountsPPNix(t *testing.T) {
	var mu sync.Mutex
	requests := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			mu.Lock()
			requests[request.URL.Path]++
			mu.Unlock()
			writer.Header().Set("Content-Type", "text/html; charset=utf-8")
			switch request.URL.Path {
			case "/tw/tv/519168701.html":
				_, _ = writer.Write([]byte(
					`<meta property="og:title" content="測試劇集">` +
						`<script>classid=2;classurl='/tv/';infoid=519168701;sub='|tw|';m3u8=['1','2','3']</script>`))
			case "/tw/tv/519168702.html", "/tv/519168702.html":
				// Spliced page: another work's infoid/episodes.
				_, _ = writer.Write([]byte(
					`<meta property="og:title" content="別的作品">` +
						`<script>classid=2;classurl='/tv/';infoid=519168799;sub='|tw|';m3u8=['1','2','3','4','5']</script>`))
			case "/tw/tv/519168704.html":
				// Slower than the 1200ms catalog foreground
				// budget: the bridge action must still wait.
				time.Sleep(1400 * time.Millisecond)
				_, _ = writer.Write([]byte(
					`<meta property="og:title" content="慢速劇集">` +
						`<script>classid=2;classurl='/tv/';infoid=519168704;sub='|tw|';m3u8=['1','2']</script>`))
			default:
				writer.WriteHeader(http.StatusNotFound)
			}
		}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	downloader := &Downloader{
		cfg: Config{dataDir: t.TempDir(), Retries: 1},
		client: &http.Client{Transport: ppnixCountsRewriteTransport{
			target: target}},
		limiter:       newRequestLimiter(3, 0),
		providerHosts: map[string]string{},
	}
	for _, id := range []string{
		"tv/519168701", "tv/519168702", "tv/519168704",
	} {
		catalogCountCache.Delete(catalogCountKey(sourcePPNix, id))
		catalogCountNegative.Delete(catalogCountKey(sourcePPNix, id))
		catalogCountInFlight.Delete(catalogCountKey(sourcePPNix, id))
	}
	requestCount := func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return requests[path]
	}

	counts := downloader.catalogEpisodeCounts(context.Background(),
		sourcePPNix, []string{
			"tv/519168701", "tv/519168701", // duplicate collapses
			"movie/519168703", // proven one work, never fetched
			"tv/519168702",    // infoid mismatch proves nothing
			"bogus", "tw/tv/519168701.html",
		})
	if counts["tv/519168701"] != 3 {
		t.Fatalf("bound TV count = %v, want tv/519168701:3", counts)
	}
	if _, ok := counts["tv/519168702"]; ok {
		t.Fatalf("infoid-mismatched detail proved a count: %v", counts)
	}
	if _, ok := counts["movie/519168703"]; ok {
		t.Fatalf("movie id returned a fetched count: %v", counts)
	}
	if got := requestCount("/tw/tv/519168701.html"); got != 1 {
		t.Fatalf("duplicate id fetched %d times, want 1", got)
	}
	if got := requestCount("/tw/movie/519168703.html"); got != 0 {
		t.Fatalf("movie detail fetched %d times, want 0", got)
	}

	// Proven counts come from the count cache on a repeat ask,
	// with no second detail fetch.
	counts = downloader.catalogEpisodeCounts(context.Background(),
		sourcePPNix, []string{"tv/519168701"})
	if counts["tv/519168701"] != 3 {
		t.Fatalf("cached TV count = %v, want tv/519168701:3", counts)
	}
	if got := requestCount("/tw/tv/519168701.html"); got != 1 {
		t.Fatalf("cached count refetched detail %d times, want 1", got)
	}

	// A detail slower than the catalog foreground budget still
	// lands: this action waits bounded for completion.
	start := time.Now()
	counts = downloader.catalogEpisodeCounts(context.Background(),
		sourcePPNix, []string{"tv/519168704"})
	if counts["tv/519168704"] != 2 {
		t.Fatalf("slow TV count = %v, want tv/519168704:2", counts)
	}
	if elapsed := time.Since(start); elapsed < 1200*time.Millisecond {
		t.Fatalf("slow detail answered in %v, test no longer "+
			"exceeds the foreground budget", elapsed)
	}

	// Other sources never enter the ppnix backfill.
	if counts := downloader.catalogEpisodeCounts(context.Background(),
		sourceGimyAI, []string{"tv/519168701"}); len(counts) != 0 {
		t.Fatalf("non-ppnix source returned counts: %v", counts)
	}
}

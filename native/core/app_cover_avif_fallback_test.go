package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// Synthetic AVIF container header (ftyp/avif brand), enough for
// isAVIFImage; no real AV1 payload is needed for these tests.
var syntheticAVIFBytes = []byte{
	0, 0, 0, 24, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f',
	0, 0, 0, 0, 'm', 'i', 'f', '1', 'a', 'v', 'i', 'f',
	0, 0, 0, 8, 'm', 'd', 'a', 't',
}

// The bundled FFmpeg (min-gpl, no dav1d) cannot software-decode
// AVIF, so same-stem .jpg/.webp siblings must be attempted before
// the .avif address itself, with an Accept excluding image/avif.
func TestNativeCoverAVIFAttemptsPreferFormatSiblings(t *testing.T) {
	drama := nativeDrama{
		ID: "getav:zh-TW/videos/fc2ppv-4111554", Source: sourceGetAV,
		SourceID: "zh-TW/videos/fc2ppv-4111554",
	}
	address := "https://static.worldstatic.com/thumb/abc.avif"
	attempts := nativeCoverAttemptsForDrama(address, &Downloader{}, drama, "https://getav.net/zh-TW/videos/fc2ppv-4111554")
	if len(attempts) < 6 {
		t.Fatalf("attempts = %d, want sibling + matrix attempts", len(attempts))
	}
	if attempts[0].address != "https://static.worldstatic.com/thumb/abc.jpg" ||
		attempts[0].rootRefererRetry ||
		strings.Contains(attempts[0].accept, "image/avif") {
		t.Fatalf("first attempt = %+v, want non-retry .jpg without avif Accept", attempts[0])
	}
	if attempts[1].address != attempts[0].address || !attempts[1].rootRefererRetry {
		t.Fatalf("second attempt = %+v, want .jpg retry variant", attempts[1])
	}
	if attempts[2].address != "https://static.worldstatic.com/thumb/abc.webp" ||
		strings.Contains(attempts[2].accept, "image/avif") {
		t.Fatalf("third attempt = %+v, want .webp without avif Accept", attempts[2])
	}
	if attempts[3].address != attempts[2].address || !attempts[3].rootRefererRetry {
		t.Fatalf("fourth attempt = %+v, want .webp retry variant", attempts[3])
	}
	if attempts[4].address != address {
		t.Fatalf("fifth attempt = %+v, want the .avif address as last resort", attempts[4])
	}

	// Non-AVIF addresses keep the historical first attempt.
	plain := nativeCoverAttemptsForDrama(
		"https://static.worldstatic.com/thumb/abc.jpg", &Downloader{}, drama,
		"https://getav.net/zh-TW/videos/fc2ppv-4111554",
	)
	if plain[0].address != "https://static.worldstatic.com/thumb/abc.jpg" ||
		plain[0].rootRefererRetry || plain[0].accept != "" {
		t.Fatalf("non-avif first attempt changed: %+v", plain[0])
	}
}

type avifFallbackRecorder struct {
	mu      sync.Mutex
	paths   []string
	accepts []string
}

func (r *avifFallbackRecorder) handler(
	serve map[string][]byte,
) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.paths = append(r.paths, req.URL.Path)
		r.accepts = append(r.accepts, req.Header.Get("Accept"))
		r.mu.Unlock()
		data, ok := serve[req.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(data)
	}
}

func loadGetAVCover(t *testing.T, upstream *httptest.Server) string {
	t.Helper()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drama := nativeDrama{
		ID: "getav:zh-TW/videos/fc2ppv-4111554", Source: sourceGetAV,
		SourceID: "zh-TW/videos/fc2ppv-4111554", Title: "x",
		Cover: upstream.URL + "/thumb.avif",
	}
	path, err := engine.covers.loadAddress(context.Background(), drama, false)
	if err != nil || path == "" {
		t.Fatalf("loadAddress path=%q err=%v", path, err)
	}
	return path
}

// A .jpg sibling that exists is downloaded instead of the AVIF
// original, so display never depends on AV1 transcoding.
func TestGetAVAVIFCoverPrefersJPEGSibling(t *testing.T) {
	plain := hardeningCoverPNG(t)
	recorder := &avifFallbackRecorder{}
	upstream := httptest.NewServer(recorder.handler(map[string][]byte{
		"/thumb.jpg":  plain,
		"/thumb.avif": syntheticAVIFBytes,
	}))
	defer upstream.Close()

	path := loadGetAVCover(t, upstream)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if isAVIFImage(data) {
		t.Fatal("cached cover is AVIF, want the .jpg sibling bytes")
	}
	if len(recorder.paths) != 1 || recorder.paths[0] != "/thumb.jpg" {
		t.Fatalf("requests = %v, want only /thumb.jpg", recorder.paths)
	}
	if strings.Contains(recorder.accepts[0], "image/avif") {
		t.Fatalf("jpg attempt Accept = %q, must exclude image/avif", recorder.accepts[0])
	}
}

// No .jpg sibling: the .webp sibling is next, still ahead of AVIF.
func TestGetAVAVIFCoverFallsToWebPSibling(t *testing.T) {
	plain := hardeningCoverPNG(t)
	recorder := &avifFallbackRecorder{}
	upstream := httptest.NewServer(recorder.handler(map[string][]byte{
		"/thumb.webp": plain,
		"/thumb.avif": syntheticAVIFBytes,
	}))
	defer upstream.Close()

	path := loadGetAVCover(t, upstream)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if isAVIFImage(data) {
		t.Fatal("cached cover is AVIF, want the .webp sibling bytes")
	}
	joined := strings.Join(recorder.paths, ",")
	if !strings.HasPrefix(joined, "/thumb.jpg,/thumb.jpg,/thumb.webp") {
		t.Fatalf("requests = %v, want jpg variants then webp", recorder.paths)
	}
	for _, requested := range recorder.paths {
		if requested == "/thumb.avif" {
			t.Fatalf("AVIF address requested despite webp sibling: %v", recorder.paths)
		}
	}
}

// A CDN that negotiates AVIF bytes at the .jpg address anyway must
// not stop the chain; with no usable sibling the AVIF original
// remains the last resort (platforms whose transcode works).
func TestGetAVAVIFNegotiatedBytesKeepWalkingToOriginal(t *testing.T) {
	recorder := &avifFallbackRecorder{}
	upstream := httptest.NewServer(recorder.handler(map[string][]byte{
		"/thumb.jpg":  syntheticAVIFBytes,
		"/thumb.avif": syntheticAVIFBytes,
	}))
	defer upstream.Close()

	path := loadGetAVCover(t, upstream)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !isAVIFImage(data) {
		t.Fatal("cached cover is not AVIF, want last-resort AVIF bytes")
	}
	joined := strings.Join(recorder.paths, ",")
	if !strings.Contains(joined, "/thumb.webp") ||
		!strings.HasSuffix(joined, "/thumb.avif") {
		t.Fatalf("requests = %v, want jpg/webp attempts before avif", recorder.paths)
	}
}

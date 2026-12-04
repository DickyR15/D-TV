package core

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// Review-only source cache. It is not a module discovery directory and is
// never read by the production playback registry or the manual installer.
func hongguoCatPawReviewPath(root string) string {
	return filepath.Join(root, "source-review", "hongguo", "hongguo.js")
}

func downloadHongguoCatPawReview(ctx context.Context, client *http.Client, key ed25519.PublicKey, address, root string) error {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Path != "/v1/modules/hongguo/latest.json" || client == nil {
		return errors.New("invalid review endpoint")
	}
	u.Path = "/v1/modules/hongguo-review/latest.json"
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "D-TV-Source-Review/1")
	safeClient := *client
	safeClient.Jar = nil
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := safeClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("review source unavailable")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, hongguoManifestUpdateLimit+1))
	if err != nil {
		return err
	}
	// Authentication plus a bounded offline category inspection; no
	// network is provided to JS and the active registry is untouched.
	if _, err := verifyHongguoCatPawSourceEnvelope(ctx, body, key); err != nil {
		return err
	}
	var pkg hongguoCatPawSourceEnvelope
	if err := json.Unmarshal(body, &pkg); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path := hongguoCatPawReviewPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return writeNativeCacheFile(path, []byte(pkg.Script))
}

func (engine *nativeEngine) checkHongguoCatPawReview(key ed25519.PublicKey, address string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 5*time.Second}
	level, message := "info", "status=downloaded verified=true active=false"
	if downloadHongguoCatPawReview(ctx, client, key, address, engine.directory) != nil {
		level, message = "warn", "status=unavailable_or_rejected active=false"
		// A missing endpoint, network failure, or rejected package must not
		// prevent offline inspection of an exact previously cached source.
		cacheCtx, cacheCancel := context.WithTimeout(context.Background(), catPawExecutionLimit)
		defer cacheCancel()
		if reviewCachedHongguoCatPaw(cacheCtx, engine.directory) == nil {
			level, message = "info", "status=cache_verified remote_unavailable=true active=false"
		}
	}
	engine.downloader.recordDiagnostic(diagnosticEvent{Level:level, Event:"hongguo.catpaw_source_review", Source:sourceHongguo, Message:message})
}

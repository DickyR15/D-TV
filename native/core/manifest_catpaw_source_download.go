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
	"strconv"
	"time"
)

// Fixed diagnostic codes intentionally do not include response bodies,
// signed content, request URLs, credentials or upstream exception strings.
type catPawReviewDownloadError struct {
	code string
	status int
}

func (e *catPawReviewDownloadError) Error() string {
	if e.status != 0 {
		return e.code + " http_status=" + strconv.Itoa(e.status)
	}
	return e.code
}

func catPawReviewFailure(code string, status int) error {
	return &catPawReviewDownloadError{code: code, status: status}
}

func catPawReviewFailureCode(err error) string {
	var failure *catPawReviewDownloadError
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &failure):
		return failure.Error()
	default:
		return "unknown"
	}
}

// Review-only source cache. It is not a module discovery directory and is
// never read by the production playback registry or the manual installer.
func hongguoCatPawReviewPath(root string) string {
	return filepath.Join(root, "source-review", "hongguo", "hongguo.js")
}

func downloadHongguoCatPawReview(ctx context.Context, client *http.Client, key ed25519.PublicKey, address, root string) error {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Path != "/v1/modules/hongguo/latest.json" || client == nil {
		return catPawReviewFailure("invalid_endpoint", 0)
	}
	u.Path = "/v1/modules/hongguo-review/latest.json"
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return catPawReviewFailure("invalid_request", 0)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "D-TV-Source-Review/1")
	safeClient := *client
	safeClient.Jar = nil
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := safeClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return context.DeadlineExceeded
		}
		return catPawReviewFailure("network_failed", 0)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return catPawReviewFailure("http_rejected", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, hongguoManifestUpdateLimit+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return catPawReviewFailure("response_read_failed", 0)
	}
	if len(body) > hongguoManifestUpdateLimit {
		return catPawReviewFailure("response_too_large", 0)
	}
	// Authentication plus a bounded offline category inspection; no
	// network is provided to JS and the active registry is untouched.
	if _, err := verifyHongguoCatPawSourceEnvelope(ctx, body, key); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return catPawReviewFailure("source_verification_failed", 0)
	}
	var pkg hongguoCatPawSourceEnvelope
	if err := json.Unmarshal(body, &pkg); err != nil {
		return catPawReviewFailure("invalid_envelope", 0)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path := hongguoCatPawReviewPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return catPawReviewFailure("cache_directory_failed", 0)
	}
	if err := writeNativeCacheFile(path, []byte(pkg.Script)); err != nil {
		return catPawReviewFailure("cache_write_failed", 0)
	}
	return nil
}

func (engine *nativeEngine) checkHongguoCatPawReview(key ed25519.PublicKey, address string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 5*time.Second}
	level, message := "info", "status=downloaded verified=true active=false"
	status,reasonCode := "review_verified",""
	if err := downloadHongguoCatPawReview(ctx, client, key, address, engine.directory); err != nil {
		reason := catPawReviewFailureCode(err)
		status,reasonCode = "unavailable_or_rejected",reason
		level, message = "warn", "status=unavailable_or_rejected active=false reason="+reason
		// A missing endpoint, network failure, or rejected package must not
		// prevent offline inspection of an exact previously cached source.
		cacheCtx, cacheCancel := context.WithTimeout(context.Background(), catPawExecutionLimit)
		defer cacheCancel()
		if reviewCachedHongguoCatPaw(cacheCtx, engine.directory) == nil {
			level, message = "info", "status=cache_verified remote_unavailable=true active=false reason="+reason
			status = "review_cache_verified"
		}
	}
	engine.hongguoManifestCloud.updateStatus.setReview(status,reasonCode)
	engine.downloader.recordDiagnostic(diagnosticEvent{Level:level, Event:"hongguo.catpaw_source_review", Source:sourceHongguo, Message:message})
}

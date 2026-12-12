package core

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"strconv"
	"time"
)

type catPawPublicCatalogScriptKey struct{}

type catPawPublicCatalogPendingKey struct{}

type catPawPublicCatalogPending struct {
	root string
	ready <-chan struct{}
}

func (s *hongguoManifestCloudState) beginReviewRefresh() chan struct{} {
	s.readyMu.Lock()
	defer s.readyMu.Unlock()
	s.reviewReady = make(chan struct{})
	return s.reviewReady
}

// Catalog-only startup coordination. Do not block app startup, search,
// playback, or an already cached catalogue on the review download.
func (engine *nativeEngine) catPawPublicCatalogContext(ctx context.Context) context.Context {
	ctx = withCatPawPublicCatalogScript(ctx, engine.directory)
	if ctx.Value(catPawPublicCatalogScriptKey{}) != nil {
		return ctx
	}
	state := &engine.hongguoManifestCloud
	state.readyMu.RLock()
	ready := state.reviewReady
	state.readyMu.RUnlock()
	if ready == nil {
		return ctx
	}
	return context.WithValue(ctx, catPawPublicCatalogPendingKey{}, catPawPublicCatalogPending{root:engine.directory, ready:ready})
}

func awaitCatPawPublicCatalogScript(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if script, _ := ctx.Value(catPawPublicCatalogScriptKey{}).(string); script != "" {
		return script, nil
	}
	pending, ok := ctx.Value(catPawPublicCatalogPendingKey{}).(catPawPublicCatalogPending)
	if !ok || pending.ready == nil {
		return "", errors.New("紅果單檔公開分類尚未驗證")
	}
	// Wait only after the existing public metadata fetch. One bounded wait
	// allows an in-flight first-start download to finish without blocking
	// unrelated operations. The native catalogue remains the fallback.
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-pending.ready:
	case <-timer.C:
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return readPinnedCatPawReview(pending.root)
}


// The downloaded review source is not installed in the executable module
// registry. Only the digest-pinned public catalogue parser may consume a
// bounded, metadata-only snapshot. No provider fetch, account or play host.
func withCatPawPublicCatalogScript(ctx context.Context, root string) context.Context {
	script, err := readPinnedCatPawReview(root)
	if err != nil {
		return ctx
	}
	return context.WithValue(ctx, catPawPublicCatalogScriptKey{}, script)
}

// Recheck exact bytes on every cache read, including offline startup.
func readPinnedCatPawReview(root string) (string, error) {
	path := hongguoCatPawReviewPath(root)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > catPawScriptLimit {
		return "", errors.New("紅果單檔快取不存在或格式無效")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, catPawScriptLimit+1))
	if err != nil || len(body) > catPawScriptLimit || hongguoModuleDigest(string(body)) != hongguoCatPawReviewDigest {
		return "", errors.New("紅果單檔快取 SHA-256 不符")
	}
	return string(body), nil
}

func reviewCachedHongguoCatPaw(ctx context.Context, root string) error {
	script, err := readPinnedCatPawReview(root)
	if err != nil {
		return err
	}
	_, err = reviewOriginalHongguoCatPaw(ctx, script)
	return err
}

func reconcileDownloadedCatPawCatalog(ctx context.Context, route string, rows []Drama) ([]Drama, error) {
	script, err := awaitCatPawPublicCatalogScript(ctx)
	if err != nil {
		return nil, err
	}
	if len(script) == 0 || hongguoModuleDigest(script) != hongguoCatPawReviewDigest {
		return nil, errors.New("紅果單檔公開分類尚未驗證")
	}
	u, err := url.Parse(route)
	if err != nil || u.IsAbs() || u.Host != "" || u.Fragment != "" || u.User != nil || u.Opaque != "" {
		return nil, errors.New("紅果公開分類路徑無效")
	}
	page := 1
	if u.RawQuery != "" {
		values, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(values) != 1 || len(values["page"]) != 1 {
			return nil, errors.New("紅果公開分類分頁無效")
		}
		page, err = strconv.Atoi(values.Get("page"))
		if err != nil || page < 1 || page > 1000 {
			return nil, errors.New("紅果公開分類分頁無效")
		}
	}
	return reviewCatPawPublicSnapshot(ctx, script, u.Path, page, rows)
}

package core

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"strconv"
)

type catPawPublicCatalogScriptKey struct{}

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
	script, _ := ctx.Value(catPawPublicCatalogScriptKey{}).(string)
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

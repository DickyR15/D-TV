package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// Offline source review is deliberately separate from the active module
// registry. A successful review does not authorize playback or publication.
const hongguoCatPawReviewDigest = "d2c739348d5b92830aa3986c2e71346863b3595d671012211a9620a97d72bd08"

func reviewOriginalHongguoCatPaw(ctx context.Context, script string) ([]manifestOfflineCategory, error) {
	sum := sha256.Sum256([]byte(script))
	if hex.EncodeToString(sum[:]) != hongguoCatPawReviewDigest {
		return nil, errors.New("紅果原始 CatPaw JS SHA-256 不符")
	}
	return inspectCatPawOfflineCategories(ctx, script)
}

// The source is unchanged. Only home(false) is invoked through the reviewed
// no-network adapter; account exports are not exposed to the application.
// The three returned categories must match the native source identifiers.
func inspectCatPawOfflineCategories(ctx context.Context, script string) ([]manifestOfflineCategory, error) {
	raw, err := callReviewedCatPaw(ctx, script, "home", []any{false}, nil)
	if err != nil {
		return nil, err
	}
	type categoryRow struct {
		ID   string `json:"type_id"`
		Name string `json:"type_name"`
	}
	var result struct {
		Class   []categoryRow `json:"class"`
		Classes []categoryRow `json:"classes"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil || (result.Class != nil && result.Classes != nil) {
		return nil, errors.New("紅果 CatPaw 分類格式不相容")
	}
	if result.Class == nil {
		result.Class = result.Classes
	}
	if len(result.Class) != 3 {
		return nil, errors.New("紅果 CatPaw 分類格式不相容")
	}
	allowed := map[string]manifestOfflineCategory{
		"real-drama": {ID: "short_play", Name: "真人劇"},
		"comic-drama": {ID: "comic_series", Name: "漫劇"},
		"ai-drama": {ID: "ai_series", Name: "AI 劇"},
	}
	categories := make([]manifestOfflineCategory, 0, len(result.Class))
	for _, row := range result.Class {
		item, ok := allowed[row.ID]
		if !ok || row.Name == "" || len(row.Name) > 128 {
			return nil, errors.New("紅果 CatPaw 分類識別無效")
		}
		delete(allowed, row.ID)
		categories = append(categories, item)
	}
	return categories, nil
}

 // Inventory the pinned source without invoking any provider export. This is
 // not proof that an exported method works, nor a playback capability grant.
 func reviewOriginalHongguoCatPawExports(ctx context.Context, script string) (map[string]bool, error) {
  sum := sha256.Sum256([]byte(script))
  if hex.EncodeToString(sum[:]) != hongguoCatPawReviewDigest {
   return nil, errors.New("紅果原始 CatPaw JS SHA-256 不符")
  }
  return inspectCatPawOfflineExports(ctx, script)
 }

 func inspectCatPawOfflineExports(ctx context.Context, script string) (map[string]bool, error) {
  raw, err := callReviewedCatPaw(ctx, script, "__reviewExports", nil, nil)
  if err != nil {
   return nil, err
  }
  var inventory map[string]bool
  if json.Unmarshal([]byte(raw), &inventory) != nil || len(inventory) != 18 {
   return nil, errors.New("紅果 CatPaw 介面盤點格式無效")
  }
  return inventory, nil
 }

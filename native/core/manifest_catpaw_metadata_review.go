package core

import (
	"encoding/json"
	"errors"
	"strings"
)

// CatPaw data results use vod_* fields rather than Manifest API 1's Drama
// and Chapter objects. Reconcile only display metadata with the existing
// native snapshot. Never adopt URLs, episode counts, or access flags.
type catPawReviewRow struct {
	ID string `json:"vod_id"`
	Name string `json:"vod_name"`
	Content string `json:"vod_content"`
}

func catPawReviewRows(raw json.RawMessage) ([]catPawReviewRow, error) {
	var envelope struct {
		List []catPawReviewRow `json:"list"`
	}
	if len(raw) == 0 || len(raw) > catPawResultLimit || json.Unmarshal(raw, &envelope) != nil || envelope.List == nil || len(envelope.List) > 500 {
		return nil, errors.New("紅果 CatPaw 劇集資料格式無效")
	}
	seen := map[string]bool{}
	for _, row := range envelope.List {
		if hongguoExactID(row.ID) == "" || seen[row.ID] || strings.TrimSpace(row.Name) == "" || len(row.Name) > 512 || len(row.Content) > 8192 {
			return nil, errors.New("紅果 CatPaw 劇集識別無效")
		}
		seen[row.ID] = true
	}
	return envelope.List, nil
}

func reconcileCatPawReviewSearch(raw json.RawMessage, native []Drama) ([]Drama, error) {
	rows, err := catPawReviewRows(raw)
	if err != nil || len(rows) != len(native) {
		return nil, errors.New("紅果 CatPaw 搜尋清單不符")
	}
	out := append([]Drama(nil), native...)
	for i, row := range rows {
		if !manifestV1DramaValid(native[i]) || row.ID != native[i].SourceID || strings.TrimSpace(row.Name) != strings.TrimSpace(native[i].DisplayTitle()) {
			return nil, errors.New("紅果 CatPaw 搜尋劇集識別不符")
		}
		if out[i].Desc == "" {
			out[i].Desc = row.Content
		}
	}
	return out, nil
}

func reconcileCatPawReviewDetail(raw json.RawMessage, native Drama, chapters []Chapter) (manifestV1Detail, error) {
	rows, err := reconcileCatPawReviewSearch(raw, []Drama{native})
	if err != nil || len(rows) != 1 || !hongguoChaptersValid(native.SourceID, chapters) {
		return manifestV1Detail{}, errors.New("紅果 CatPaw 詳情與原生分集不符")
	}
	return manifestV1Detail{Drama: rows[0], Chapters: append([]Chapter(nil), chapters...)}, nil
}

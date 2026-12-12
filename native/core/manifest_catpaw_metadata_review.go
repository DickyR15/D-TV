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
	byID := make(map[string]catPawReviewRow, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	out := append([]Drama{}, native...)
	for i, item := range native {
		row, ok := byID[item.SourceID]
		if !ok || !manifestV1DramaValid(item) || strings.TrimSpace(row.Name) != strings.TrimSpace(item.DisplayTitle()) {
			return nil, errors.New("紅果 CatPaw 搜尋劇集識別不符")
		}
		delete(byID, item.SourceID)
		if out[i].Desc == "" {
			out[i].Desc = row.Content
		}
	}
	return out, nil
}

// Match CatPaw's three documented detail envelope shapes (vod, list,
// direct object). Reject ambiguous envelopes instead of guessing which
// record represents the selected episode. All native access fields remain
// untouched by this display-only normalization.
func normalizeCatPawReviewDetail(raw json.RawMessage) (json.RawMessage, error) {
	fail := errors.New("紅果 CatPaw 詳情資料格式無效")
	var fields map[string]json.RawMessage
	if len(raw) == 0 || len(raw) > catPawResultLimit || json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, fail
	}
	row, vod := fields["vod"]
	list, listed := fields["list"]
	_, direct := fields["vod_id"]
	if (vod && listed) || (direct && (vod || listed)) {
		return nil, fail
	}
	if listed {
		var rows []json.RawMessage
		if json.Unmarshal(list, &rows) != nil || len(rows) != 1 {
			return nil, fail
		}
		row = rows[0]
	} else if !vod {
		row = raw
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(row, &object) != nil || object == nil {
		return nil, fail
	}
	return json.Marshal(map[string]any{"list": []json.RawMessage{row}})
}

func reconcileCatPawReviewDetail(raw json.RawMessage, native Drama, chapters []Chapter) (manifestV1Detail, error) {
	normalized, err := normalizeCatPawReviewDetail(raw)
	if err != nil {
		return manifestV1Detail{}, err
	}
	rows, err := reconcileCatPawReviewSearch(normalized, []Drama{native})
	if err != nil || len(rows) != 1 || !hongguoChaptersValid(native.SourceID, chapters) {
		return manifestV1Detail{}, errors.New("紅果 CatPaw 詳情與原生分集不符")
	}
	return manifestV1Detail{Drama: rows[0], Chapters: append([]Chapter(nil), chapters...)}, nil
}

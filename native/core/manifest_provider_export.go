package core

import (
	"encoding/json"
	"errors"
)

// Manifest API 1 Provider export contract, adapted from the CommonJS
// call boundary in Xanerix/guoapp native/core/module_script.go
// (6cf9e52934dfb268c85ab70bfafd95d4d8245f3b, GPL-3.0).
// Each caller installs only its own host capabilities before invocation;
// this layer neither grants network access nor authorizes media.
func (r *manifestV1Runtime) callProviderExport(method string, encoded []byte) (json.RawMessage, error) {
	var arity, limit int
	switch method {
	case "categories":
		arity, limit = 1, 16<<10
	case "validCategory":
		arity, limit = 1, 5
	case "catalogPage", "search", "rankingPage":
		arity, limit = 2, 512<<10
	case "detail":
		arity, limit = 1, 512<<10
	case "resolveMedia":
		arity, limit = 1, 32<<10
	case "play":
		arity, limit = 3, 32<<10
	default:
		return nil, errors.New("不支援的 Provider 匯出函式")
	}
	var args []json.RawMessage
	if len(encoded) > 16<<10 || json.Unmarshal(encoded, &args) != nil || len(args) != arity {
		return nil, errors.New("Provider 呼叫參數無效")
	}
	if method == "validCategory" {
		var category string
		if len(args[0]) == 0 || args[0][0] != '"' || json.Unmarshal(args[0], &category) != nil || len(category) > 256 {
			return nil, errors.New("分類驗證參數無效")
		}
	}
	value, err := r.callExport(method, encoded)
	if err != nil {
		return nil, err
	}
	raw := []byte(value.String())
	if len(raw) == 0 || len(raw) > limit || !json.Valid(raw) || string(raw) == "null" {
		return nil, errors.New("Provider 回傳資料無效或超出大小限制")
	}
	if method == "validCategory" && string(raw) != "true" && string(raw) != "false" {
		return nil, errors.New("分類驗證必須回傳布林值")
	}
	return json.RawMessage(raw), nil
}

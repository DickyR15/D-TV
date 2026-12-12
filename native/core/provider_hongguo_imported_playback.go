package core

import (
	"encoding/json"
	"errors"
)

// The imported script selects an existing official public candidate only.
// Native authorization, transport headers and metadata remain authoritative.
func hongguoImportedPublicChoice(approved providerMedia, selected string) (providerMedia, error) {
	// A visible public HTML MP4 has no variants; its primary route is still
	// eligible. Validate every selected candidate with the same clear-media
	// contract as the manifest host.
	return manifestV1SelectApprovedMedia(mustManifestURL(selected), approved)
}

// CatPaw play uses {parse:0,url,header}, unlike Manifest API 1. This
// adapter handles the return envelope only, never executes imported code,
// requests media, uses JS headers, or grants access. approved must have
// been independently verified for the exact requested episode by the caller.
func hongguoImportedPublicPlayResult(raw []byte, approved providerMedia) (providerMedia, error) {
	if len(raw) == 0 || len(raw) > 32<<10 {
		return providerMedia{}, errors.New("紅果 CatPaw 播放結果大小無效")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return providerMedia{}, errors.New("紅果 CatPaw 播放結果格式無效")
	}
	for field := range fields {
		switch field {
		case "parse", "url", "header", "error":
		default:
			return providerMedia{}, errors.New("紅果 CatPaw 播放結果含未授權欄位")
		}
	}
	var response struct {
		Parse *int   `json:"parse"`
		URL   string `json:"url"`
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &response) != nil || response.Parse == nil ||
		*response.Parse != 0 || response.Error != "" || len(response.URL) > 8192 {
		return providerMedia{}, errors.New("紅果 CatPaw 未回傳可直接驗證的影片")
	}
	return hongguoImportedPublicChoice(approved, response.URL)
}

// The signed Manifest resolver may return either its native envelope or
// the CatPaw clear-media result envelope. Presence of parse selects the
// latter contract; malformed data never falls back to the other parser.
// Neither envelope can grant access or change the approved transport.
func manifestV1SelectPlaybackResult(raw json.RawMessage, approved providerMedia) (providerMedia, error) {
	if len(raw) == 0 || len(raw) > 32<<10 {
		return providerMedia{}, errors.New("紅果 JS 播放回應大小無效")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return providerMedia{}, errors.New("紅果 JS 播放回應格式無效")
	}
	if _, ok := fields["parse"]; ok {
		return hongguoImportedPublicPlayResult(raw, approved)
	}
	return manifestV1SelectApprovedMedia(raw, approved)
}

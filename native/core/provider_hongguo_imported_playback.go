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

package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
)

// A single-source review envelope is separate from Manifest API 1. It
// authenticates the exact original bytes without asserting that the source
// implements D-TV's active playback contract. It cannot enter that registry.
type hongguoCatPawSourceRelease struct {
	Schema int `json:"schema"`
	ID string `json:"id"`
	Kind string `json:"kind"`
	Version string `json:"version"`
	ScriptSHA256 string `json:"scriptSha256"`
}

type hongguoCatPawSourceEnvelope struct {
	Release string `json:"release"`
	Signature string `json:"signature"`
	Script string `json:"script"`
}

func verifyHongguoCatPawSourceEnvelope(ctx context.Context, body []byte, key ed25519.PublicKey) ([]manifestOfflineCategory, error) {
	fail := errors.New("紅果單檔來源簽章或規格驗證失敗")
	if len(key) != ed25519.PublicKeySize || len(body) == 0 || len(body) > hongguoManifestUpdateLimit {
		return nil, fail
	}
	var pkg hongguoCatPawSourceEnvelope
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if dec.Decode(&pkg) != nil || dec.Decode(new(any)) != io.EOF || len(pkg.Release) > 4096 || len(pkg.Script) == 0 || len(pkg.Script) > catPawScriptLimit {
		return nil, fail
	}
	if verifyProviderCompatibilitySignatureWithKey([]byte(pkg.Release), pkg.Signature, key) != nil {
		return nil, fail
	}
	var release hongguoCatPawSourceRelease
	dec = json.NewDecoder(bytes.NewBufferString(pkg.Release))
	dec.DisallowUnknownFields()
	if dec.Decode(&release) != nil || dec.Decode(new(any)) != io.EOF ||
		release.Schema != 1 || release.ID != sourceHongguo || release.Kind != "catpaw-source-review" ||
		release.Version != "1.1.0-dev.23" || release.ScriptSHA256 != hongguoCatPawReviewDigest ||
		hongguoModuleDigest(pkg.Script) != release.ScriptSHA256 {
		return nil, fail
	}
	return reviewOriginalHongguoCatPaw(ctx, pkg.Script)
}

package core

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"bytes"
	"strings"
)

// A signed manifest may identify an exact reviewed, bundled module version.
// It cannot introduce executable code, network permissions or a new source.
type sourceModuleRelease struct {
	Schema int `json:"schema"`
	Source string `json:"source"`
	Version int `json:"version"`
	SHA256 string `json:"sha256"`
}

func verifyBundledSourceModuleRelease(body []byte, signature string, key ed25519.PublicKey, source string, minVersion int, script string) (sourceModuleRelease, error) {
	var release sourceModuleRelease
	if len(body) == 0 || len(body) > 4096 || len(script) == 0 || len(script) > hongguoModuleScriptLimit {
		return release, errors.New("片源模組版本資料大小無效")
	}
	if err := verifyProviderCompatibilitySignatureWithKey(body, signature, key); err != nil {
		return release, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&release); err != nil || dec.Decode(new(any)) != io.EOF ||
		release.Schema != 1 || release.Source != source || release.Version < 1 || release.Version < minVersion {
		return sourceModuleRelease{}, errors.New("片源模組版本或識別不符")
	}
	sum := sha256.Sum256([]byte(script))
	if !strings.EqualFold(release.SHA256, hex.EncodeToString(sum[:])) {
		return sourceModuleRelease{}, errors.New("片源模組內容與簽章版本不符")
	}
	return release, nil
}

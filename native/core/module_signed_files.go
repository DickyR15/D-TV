package core

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// All local module bytes must be authenticated before parsing or compiling.
// This does not authorize media access or replace the existing cloud verifier.
func readSignedModuleFiles(directory string, key ed25519.PublicKey, entryLimit int64) ([]byte, []byte, error) {
	if len(key) != ed25519.PublicKeySize {
		return nil, nil, errors.New("缺少有效的模組驗證公鑰")
	}
	raw, err := readBoundedModuleFile(filepath.Join(directory, "manifest.json"), 16<<10)
	if err != nil {
		return nil, nil, err
	}
	code, err := readBoundedModuleFile(filepath.Join(directory, "main.js"), entryLimit)
	if err != nil {
		return nil, nil, err
	}
	sig, err := readBoundedModuleFile(filepath.Join(directory, "manifest.sig"), 1024)
	if err != nil {
		return nil, nil, err
	}
	payload := append(append(append([]byte(nil), raw...), '\n'), code...)
	if err := verifyModuleSignatureEd25519(key, payload, string(sig)); err != nil {
		return nil, nil, err
	}
	return raw, code, nil
}

func readBoundedModuleFile(path string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, errors.New("模組檔案大小限制無效")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("讀取模組檔案失敗：%s：%w", filepath.Base(path), err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, fmt.Errorf("模組檔案無效或超出大小限制：%s", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errors.New("模組檔案在讀取前已變更")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit || len(b) == 0 {
		return nil, errors.New("模組檔案大小無效")
	}
	return b, nil
}

func verifyModuleSignatureEd25519(publicKey ed25519.PublicKey, payload []byte, signatureB64 string) error {
	if len(publicKey) != ed25519.PublicKeySize {
		return errors.New("Ed25519 公鑰長度無效")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signatureB64))
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(publicKey, payload, sig) {
		return errors.New("模組 Ed25519 簽章驗證失敗")
	}
	return nil
}

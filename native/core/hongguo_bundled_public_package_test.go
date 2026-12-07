package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
)

func TestBundledHongguoPublicPackage(t *testing.T) {
	key, err := hex.DecodeString(providerCompatibilityPublicKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodeBundledHongguoPublicPackage(ed25519.PublicKey(key))
	if err != nil {
		t.Fatal(err)
	}
	if p.version != hongguoOnlineModuleMinVersion || p.Script != hongguoPublicModuleV2 {
		t.Fatal("unexpected bundled public module")
	}
	original, err := os.ReadFile("../../config/hongguo-public-module.release.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(original) != string(bundledHongguoPublicPackage) {
		t.Fatal("embedded package differs from canonical package")
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeBundledHongguoPublicPackage(other); err == nil {
		t.Fatal("untrusted key accepted")
	}
}

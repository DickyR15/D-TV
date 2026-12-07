package core

import (
	"crypto/ed25519"
	_ "embed"
	"errors"
)

// Byte-for-byte copy of the project's signed, data-only public media adapter.
// This is not the private CatPaw source and grants no new media permissions.
//go:embed source_modules/hongguo_public_v3.release.json
var bundledHongguoPublicPackage []byte

func decodeBundledHongguoPublicPackage(key ed25519.PublicKey) (hongguoSignedPublicPackage, error) {
	p, err := decodeHongguoSignedPublicPackage(bundledHongguoPublicPackage, key, hongguoOnlineModuleMinVersion)
	if err != nil {
		return hongguoSignedPublicPackage{}, err
	}
	if p.version != hongguoOnlineModuleMinVersion || p.Script != hongguoPublicModuleV2 {
		return hongguoSignedPublicPackage{}, errors.New("內建公開媒體模組與已審查版本不符")
	}
	return p, nil
}

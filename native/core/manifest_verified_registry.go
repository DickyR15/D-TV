package core

import (
	"errors"
	"sync"
)

// One registry per native engine. Only the existing authenticated cloud
// loader may publish a release. A snapshot is immutable and contains the
// exact signed manifest and script; mutable JS globals are never shared.
type manifestVerifiedRegistry struct {
	mu      sync.RWMutex
	modules map[string]hongguoManifestVerifiedRelease
}

func (r *manifestVerifiedRegistry) lookup(id string) (hongguoManifestVerifiedRelease, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	module, ok := r.modules[id]
	return module, ok
}

func (r *manifestVerifiedRegistry) install(candidate hongguoManifestVerifiedRelease) error {
	return r.installPersisted(candidate, nil)
}

// Check the registry and persist the verified package as a single locked
// transition. A failed disk write must not change the active module, and a
// conflicting or older candidate must never overwrite the verified cache.
func (r *manifestVerifiedRegistry) installPersisted(candidate hongguoManifestVerifiedRelease, persist func() error) error {
	release := candidate.release
	// Other providers must have their own explicit trust and host policy
	// before registration is permitted. A signed manifest grants no access.
	if release.ID != sourceHongguo || release.Schema != 1 || release.API != 1 {
		return errors.New("不支援的已驗證模組")
	}
	if _, err := hongguoModuleVersion(release.Version); err != nil || compareHongguoModuleVersion(release.Version, hongguoManifestBaseVersion) < 0 {
		return errors.New("模組版本無效")
	}
	if len(candidate.manifest) == 0 || len(candidate.manifest) > 16<<10 || len(candidate.script) == 0 || len(candidate.script) > 512<<10 ||
		hongguoModuleDigest(candidate.manifest) != release.ManifestSHA256 || hongguoModuleDigest(candidate.script) != release.ScriptSHA256 {
		return errors.New("模組內容與已驗證版本不符")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if previous, ok := r.modules[release.ID]; ok {
		cmp := compareHongguoModuleVersion(release.Version, previous.release.Version)
		if cmp < 0 || cmp == 0 && (release.ManifestSHA256 != previous.release.ManifestSHA256 || release.ScriptSHA256 != previous.release.ScriptSHA256) {
			return errors.New("module rollback or same-version conflict")
		}
		if cmp == 0 {
			return nil
		}
	}
	if persist != nil {
		if err := persist(); err != nil {
			return err
		}
	}
	if r.modules == nil {
		r.modules = make(map[string]hongguoManifestVerifiedRelease)
	}
	r.modules[release.ID] = candidate
	return nil
}

package core

import (
	"context"
	"crypto/ed25519"
	"errors"
	"sync"
)

// Only reviewed scripts included in the executable may be selected by a
// signed manifest. This manager never downloads or evaluates external code.
// An update is probed in an isolated runtime before atomically replacing the
// active runtime. An unsuccessful update leaves the last known good unchanged.
// A provider access failure during playback is never a reason to try another
// version or repeat the request.
type hongguoBundledModuleManager struct {
	mu sync.RWMutex
	key ed25519.PublicKey
	bundled map[int]string
	active hongguoModuleBackend
	version int
}

func newHongguoBundledModuleManager(key ed25519.PublicKey, bundled map[int]string, initialVersion int, initial hongguoModuleBackend) (*hongguoBundledModuleManager, error) {
	if len(key) != ed25519.PublicKeySize || initialVersion < 1 || initial.load == nil || len(bundled) == 0 || len(bundled) > 16 {
		return nil, errors.New("片源模組初始設定無效")
	}
	copyOfBundled := make(map[int]string, len(bundled))
	for version, script := range bundled {
		if version < 1 || len(script) == 0 || len(script) > hongguoModuleScriptLimit {
			return nil, errors.New("內建片源模組無效")
		}
		copyOfBundled[version] = script
	}
	return &hongguoBundledModuleManager{
		key: append(ed25519.PublicKey(nil), key...), bundled: copyOfBundled,
		active: initial, version: initialVersion,
	}, nil
}

func (m *hongguoBundledModuleManager) name() string { return "reviewed_bundled_module_v1" }

func (m *hongguoBundledModuleManager) resolve(ctx context.Context, req hongguoPlaybackRequest) (providerMedia, error) {
	m.mu.RLock()
	backend := m.active
	m.mu.RUnlock()
	return backend.resolve(ctx, req)
}

func (m *hongguoBundledModuleManager) activeVersion() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.version
}

// probe is supplied by native code and must use offline, non-user fixture
// data. The runtime used for probing is not reused for live playback.
func (m *hongguoBundledModuleManager) activate(ctx context.Context, version int, manifest []byte, signature string, probe hongguoPlaybackRequest) error {
	m.mu.RLock()
	minVersion := m.version
	script := m.bundled[version]
	m.mu.RUnlock()
	if err := ctx.Err(); err != nil { return err }
	if version <= minVersion || script == "" {
		return errors.New("未內建此片源模組版本，或版本未更新")
	}
	release, err := verifyBundledSourceModuleRelease(manifest, signature, m.key, sourceHongguo, minVersion+1, script)
	if err != nil { return err }
	if release.Version != version {
		return errors.New("片源模組版本不符")
	}
	candidate, err := newHongguoJSModuleBackend(script)
	if err != nil { return err }
	if _, err := candidate.resolve(ctx, probe); err != nil {
		return errors.New("片源模組自我檢查失敗，保留原版本")
	}
	fresh, err := newHongguoJSModuleBackend(script)
	if err != nil { return err }
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if version <= m.version {
		return errors.New("片源模組已有較新版本")
	}
	m.active, m.version = fresh, version
	return nil
}

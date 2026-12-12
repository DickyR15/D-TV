package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Build-time owner-controlled configuration; never embed a repository token.
var hongguoManifestUpdateURL string
var hongguoManifestUpdateKeyHex string

const hongguoManifestBaseVersion = "1.0.9"
const hongguoManifestBaseDigest = "b77146a314157ad9a2f7238b42151eec165ca34c439df27078d908bccd01c5da"
const hongguoManifestUpdateLimit = 2 << 20
const hongguoManifestUpdateCache = "hongguo-manifest-api1.signed.json"

type hongguoManifestRelease struct {
	Schema         int    `json:"schema"`
	ID             string `json:"id"`
	API            int    `json:"api"`
	Version        string `json:"version"`
	ManifestSHA256 string `json:"manifestSha256"`
	ScriptSHA256   string `json:"scriptSha256"`
}

type hongguoManifestEnvelope struct {
	Release   string `json:"release"`
	Signature string `json:"signature"`
	Manifest  string `json:"manifest"`
	Script    string `json:"script"`
}

type hongguoManifestVerifiedRelease struct {
	release  hongguoManifestRelease
	manifest string
	script   string
}

type hongguoManifestCloudState struct {
	once         sync.Once
	registry     manifestVerifiedRegistry
	readyMu      sync.RWMutex
	ready        chan struct{}
	reviewReady  chan struct{}
	updateStatus hongguoUpdateStatus
}

func hongguoModuleVersion(raw string) ([3]int, error) {
	var out [3]int
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return out, errors.New("invalid module version")
	}
	for i, p := range parts {
		n, e := strconv.Atoi(p)
		if e != nil || n < 0 || n > 999999 || strconv.Itoa(n) != p {
			return out, errors.New("invalid module version")
		}
		out[i] = n
	}
	return out, nil
}

func compareHongguoModuleVersion(a, b string) int {
	av, _ := hongguoModuleVersion(a)
	bv, _ := hongguoModuleVersion(b)
	for i := range av {
		if av[i] < bv[i] {
			return -1
		}
		if av[i] > bv[i] {
			return 1
		}
	}
	return 0
}

func hongguoModuleDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func decodeHongguoManifestCloud(body []byte, key ed25519.PublicKey) (hongguoManifestVerifiedRelease, error) {
	var out hongguoManifestVerifiedRelease
	fail := errors.New("紅果模組更新驗證失敗")
	if len(body) == 0 || len(body) > hongguoManifestUpdateLimit {
		return out, fail
	}
	var pkg hongguoManifestEnvelope
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&pkg) != nil || decoder.Decode(new(any)) != io.EOF || len(pkg.Release) > 4096 ||
		len(pkg.Manifest) == 0 || len(pkg.Manifest) > 16<<10 || len(pkg.Script) == 0 || len(pkg.Script) > 512<<10 {
		return out, fail
	}
	if verifyProviderCompatibilitySignatureWithKey([]byte(pkg.Release), pkg.Signature, key) != nil {
		return out, fail
	}
	var release hongguoManifestRelease
	decoder = json.NewDecoder(strings.NewReader(pkg.Release))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&release) != nil || decoder.Decode(new(any)) != io.EOF || release.Schema != 1 || release.ID != "hongguo" || release.API != 1 {
		return out, fail
	}
	if _, e := hongguoModuleVersion(release.Version); e != nil || compareHongguoModuleVersion(release.Version, hongguoManifestBaseVersion) < 0 {
		return out, fail
	}
	if release.ManifestSHA256 != hongguoModuleDigest(pkg.Manifest) || release.ScriptSHA256 != hongguoModuleDigest(pkg.Script) {
		return out, fail
	}
	if release.Version == hongguoManifestBaseVersion && (release.ManifestSHA256 != hongguoManifestBaseDigest || release.ScriptSHA256 != manifestHongguoDigest) {
		return out, fail
	}
	var manifest struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Runtime string `json:"runtime"`
		API     int    `json:"api"`
		Adult   *bool  `json:"adult"`
	}
	if json.Unmarshal([]byte(pkg.Manifest), &manifest) != nil || manifest.ID != "hongguo" || manifest.Version != release.Version || manifest.Runtime != "js" || manifest.API != 1 || manifest.Adult == nil || *manifest.Adult {
		return out, fail
	}
	return hongguoManifestVerifiedRelease{release: release, manifest: pkg.Manifest, script: pkg.Script}, nil
}

func (s *hongguoManifestCloudState) current() hongguoManifestVerifiedRelease {
	active, _ := s.registry.lookup(sourceHongguo)
	return active
}

func (s *hongguoManifestCloudState) install(candidate hongguoManifestVerifiedRelease) error {
	return s.registry.install(candidate)
}

func (engine *nativeEngine) manifestModuleContext(ctx context.Context, bundled string) context.Context {
	if engine.downloader != nil {
		ctx = withManifestHostConfig(ctx, engine.downloader.cfg)
	}
	if engine.manifestMetadataCache != nil {
		ctx = context.WithValue(ctx, manifestMetadataCacheKey{}, engine.manifestMetadataCache)
	}
	if engine.manifestCatalogState != nil {
		ctx = context.WithValue(ctx, manifestStateStoreKey{}, engine.manifestCatalogState)
	}
	if active := engine.hongguoManifestCloud.current(); active.script != "" {
		return context.WithValue(ctx, manifestRankingScriptKey{}, active.script)
	}
	return manifestRankingScript(ctx, bundled)
}

// First playback without any verified local module may await the bounded
// startup refresh. Existing verified local modules remain immediately usable.
func (s *hongguoManifestCloudState) beginRefresh() chan struct{} {
	s.readyMu.Lock()
	defer s.readyMu.Unlock()
	ch := make(chan struct{})
	s.ready = ch
	return ch
}

func (s *hongguoManifestCloudState) finishRefresh(ch chan struct{}) {
	if ch == nil {
		return
	}
	s.readyMu.Lock()
	if s.ready == ch {
		s.ready = nil
	}
	s.readyMu.Unlock()
	close(ch)
}

func (s *hongguoManifestCloudState) waitRefresh(ctx context.Context) {
	s.readyMu.RLock()
	ready := s.ready
	s.readyMu.RUnlock()
	if ready == nil {
		return
	}
	select {
	case <-ready:
	case <-ctx.Done():
	}
}

func hongguoManifestSignedCachePath(directory string) string {
	return filepath.Join(directory, "modules", "hongguo", hongguoManifestUpdateCache)
}

func (engine *nativeEngine) startHongguoManifestCloud() {
	engine.hongguoManifestCloud.once.Do(func() {
		if hongguoManifestUpdateURL == "" || hongguoManifestUpdateKeyHex == "" {
			engine.hongguoManifestCloud.updateStatus.configure("not_configured", 0, 0)
			engine.downloader.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.manifest_cloud", Source: sourceHongguo, Message: "status=not_configured"})
			return
		}
		key, e := hex.DecodeString(hongguoManifestUpdateKeyHex)
		u, ue := url.Parse(hongguoManifestUpdateURL)
		if e != nil || len(key) != ed25519.PublicKeySize || ue != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Opaque != "" {
			engine.hongguoManifestCloud.updateStatus.configure("invalid_configuration", 0, 0)
			engine.downloader.recordDiagnostic(diagnosticEvent{Level: "warn", Event: "hongguo.manifest_cloud", Source: sourceHongguo, Message: "status=invalid_configuration"})
			return
		}
		removed, failed := removeRetiredHongguoFiles(engine.directory, ed25519.PublicKey(key))
		engine.hongguoManifestCloud.updateStatus.configure("checking", removed, failed)
		engine.downloader.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.manifest_cloud", Source: sourceHongguo, Message: "status=legacy_retired removed=" + strconv.Itoa(removed) + " cleanup_failed=" + strconv.Itoa(failed)})
		readyCh := engine.hongguoManifestCloud.beginRefresh()
		go func() {
			defer engine.hongguoManifestCloud.finishRefresh(readyCh)
			engine.refreshHongguoManifestCloud(ed25519.PublicKey(key), u.String())
		}()
		go engine.checkHongguoCloudProbe(ed25519.PublicKey(key), u.String())
		reviewReady := engine.hongguoManifestCloud.beginReviewRefresh()
		go func() {
			defer close(reviewReady)
			engine.checkHongguoCatPawReview(ed25519.PublicKey(key), u.String())
		}()
	})
}

func (engine *nativeEngine) refreshHongguoManifestCloud(key ed25519.PublicKey, address string) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	state := &engine.hongguoManifestCloud
	cache := hongguoManifestSignedCachePath(engine.directory)
	legacyCache := filepath.Join(engine.directory, hongguoManifestUpdateCache)
	nestedCache := filepath.Join(engine.directory, "D TV", "modules", "hongguo", hongguoManifestUpdateCache)
	log := func(status string) {
		engine.downloader.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.manifest_cloud", Source: sourceHongguo, Message: status})
	}
	verify := func(body []byte) (hongguoManifestVerifiedRelease, error) {
		candidate, e := decodeHongguoManifestCloud(body, key)
		if e != nil {
			return candidate, e
		}
		// Require current offline category and export compatibility. Network and
		// media authorization capabilities are unchanged for every downloaded script.
		if _, e = offlineManifestCategoriesWithExports(ctx, candidate.script, true); e != nil {
			return hongguoManifestVerifiedRelease{}, e
		}
		return candidate, nil
	}
	// Reverify both cache locations. The registry rejects downgrade and
	// same-version conflicts; the legacy file remains untouched for recovery.
	var verifiedCacheBody []byte
	var verifiedCachePath string
	var verifiedCacheVersion string
	// Prefer the canonical signed cache when equally versioned legacy files
	// disagree. A strictly newer verified legacy package may still migrate.
	for _, candidatePath := range []string{cache, legacyCache, nestedCache} {
		if info, e := os.Lstat(candidatePath); e == nil && info.Mode().IsRegular() && info.Size() <= hongguoManifestUpdateLimit {
			if f, e := os.Open(candidatePath); e == nil {
				body, readErr := io.ReadAll(io.LimitReader(f, hongguoManifestUpdateLimit+1))
				f.Close()
				if readErr == nil {
					if cached, e := verify(body); e == nil {
						if state.install(cached) == nil {
							if verifiedCachePath == "" || compareHongguoModuleVersion(cached.release.Version, verifiedCacheVersion) > 0 {
								verifiedCacheBody = body
								verifiedCachePath = candidatePath
								verifiedCacheVersion = cached.release.Version
							}
							log("status=cache_verified version=" + cached.release.Version)
						}
					}
				}
			}
		}
	}
	// Copy only a successfully authenticated cached package; keep legacy files.
	if len(verifiedCacheBody) > 0 && verifiedCachePath != cache {
		if e := os.MkdirAll(filepath.Dir(cache), 0700); e == nil {
			if e = writeNativeCacheFile(cache, verifiedCacheBody); e != nil {
				log("status=cache_migration_failed retained=true")
			}
		}
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if e != nil {
		log("status=update_failed retained=true")
		return
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "D-TV-Module-Update/1")
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	log("status=checking")
	response, e := client.Do(req)
	if e != nil {
		log("status=update_failed reason=network retained=true")
		return
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		log("status=update_failed http_status=" + strconv.Itoa(response.StatusCode) + " retained=true")
		return
	}
	body, e := io.ReadAll(io.LimitReader(response.Body, hongguoManifestUpdateLimit+1))
	if e != nil {
		log("status=update_failed retained=true")
		return
	}
	candidate, e := decodeHongguoManifestCloud(body, key)
	if e != nil {
		log("status=verification_failed reason=signature_or_package retained=true")
		return
	}
	if _, e = offlineManifestCategoriesWithExports(ctx, candidate.script, true); e != nil {
		log("status=verification_failed reason=offline_contract retained=true")
		return
	}
	current := state.current().release
	if current.Version != "" && compareHongguoModuleVersion(candidate.release.Version, current.Version) <= 0 {
		if candidate.release.Version == current.Version && candidate.release.ManifestSHA256 == current.ManifestSHA256 && candidate.release.ScriptSHA256 == current.ScriptSHA256 {
			log("status=current version=" + current.Version)
		} else {
			log("status=rollback_or_conflict retained=true")
		}
		return
	}
	persistFailed := false
	if e = state.registry.installPersisted(candidate, func() error {
		if err := os.MkdirAll(filepath.Dir(cache), 0700); err != nil {
			persistFailed = true
			return err
		}
		if err := writeNativeCacheFile(cache, body); err != nil {
			persistFailed = true
			return err
		}
		return nil
	}); e != nil {
		if persistFailed {
			log("status=cache_write_failed retained=true")
		} else {
			log("status=activation_failed retained=true")
		}
		return
	}
	log("status=activated version=" + candidate.release.Version)
}

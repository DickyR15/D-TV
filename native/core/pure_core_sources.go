package core

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"duanjuapp/native/jsworker"
)

// Generic preset JS source modules (CatPawOpen/CatVodOpen spider shape),
// modelled on THLRedGuo's preset flow: a bundled script is imported into
// <dataDir>/pure_core/sources on first launch and a strictly newer local
// version is kept while its digest still matches the recorded state. A
// damaged install (missing/empty file, digest mismatch, corrupt state or
// guest session) is auto-repaired by re-importing the exact bundled
// preset, so a corrupted local copy never bricks the source until the
// user reinstalls the app; only the hash-verified bundled bytes (with
// host signing injected) are ever written or executed.
//
// The bundled Hongguo script is the original module with only its signing
// configuration replaced by placeholders (the script itself treats an id
// starting with "__THL_" as unconfigured). The host supplies the signing
// configuration out of the box from the same license/material constants the
// native Hongguo signer already uses, injected only into the hash-verified
// bundled script; a local pure_core/sources/.signing/<id>.json on the
// user's own device still takes precedence when present and valid. Signing
// values are never logged or returned through status actions; only the
// source ("builtin" or "local") is reported. Hongguo is always enabled:
// it is the source itself, not an optional module.

//go:embed source_modules/hongguo_preset.js
var hongguoPresetScript string

//go:embed source_modules/kkys_preset.js
var kkysPresetScript string

//go:embed source_modules/fourkvm_preset.js
var fourkvmPresetScript string

//go:embed source_modules/xykk_preset.js
var xykkPresetScript string

//go:embed source_modules/nunuyy_preset.js
var nunuyyPresetScript string

const hongguoPresetVersion = "1.1.0-dev.23"

// Only a build-time generated Go file from the verified private archive
// sets this override. Public builds keep the existing embedded preset.
// An incomplete/corrupt override is intentionally not silently ignored:
// verifiedBundledScript rejects it.
type hongguoPrivatePresetData struct {
	Version string
	SHA256  string
	Script  string
}

var hongguoPrivatePreset hongguoPrivatePresetData

func effectiveHongguoPreset() hongguoPrivatePresetData {
	if hongguoPrivatePreset != (hongguoPrivatePresetData{}) {
		return hongguoPrivatePreset
	}
	return hongguoPrivatePresetData{Version: hongguoPresetVersion, SHA256: hongguoPresetSHA256, Script: hongguoPresetScript}
}

const hongguoPresetSHA256 = "10e72524804fd4c1c55f18d31f811cd60b6561a5e9eadb605580ebd16714d5fe"
const kkysPresetSHA256 = "2ea0122db4bef79b29c5bd9e7d56e641176f019c16f1d587e3bf7883e8b055a7"
const fourkvmPresetSHA256 = "b20ff2540f3f62530798d1e5d8656ae1c2b288f889132ff7fe3840cd65039a70"
const xykkPresetSHA256 = "c847dcf4a51363448d36b48ce9796e50ac73cf0c617fce0389d5a785a4acd245"
const nunuyyPresetSHA256 = "0ea8e7bb17c87d8d322ddbaef9455a827e209dbc54fb7680b7d5fe3574da1d5b"

// fourkvmSigningPlaceholder replaces the module's hardcoded site signing
// constant in the bundled copy. The real material is injected by the host
// (staged build value or a local .signing/fourkvm.json override) only into
// the hash-verified bundled script, mirroring the Hongguo signing model;
// without material the module's playback signing fails closed while
// catalog/search/detail keep working.
const fourkvmSigningPlaceholder = "__DTV_FOURKVM_SIGN_SECRET__"

type pureCorePreset struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Version         string   `json:"version"`
	SHA256          string   `json:"sha256"`
	Features        []string `json:"features"`
	ApprovedDomains []string `json:"approvedDomains"`
	MediaDomains    []string `json:"mediaDomains"`
	DefaultEnabled  bool     `json:"defaultEnabled"`
	// Kind selects the JS contract: "" / "catpaw" for the Hongguo spider
	// shape, "manifest" for Manifest API 1 modules (kkys/fourkvm).
	Kind string `json:"kind,omitempty"`
	// Categories mirrors the manifest module's categories() for offline
	// category validation; the module remains the source of truth at runtime.
	Categories []nativeCategory `json:"-"`
	script     string
}

func pureCorePresets() []pureCorePreset {
	hg := effectiveHongguoPreset()
	return []pureCorePreset{{
		ID:      sourceHongguo,
		Name:    "紅果",
		Version: hg.Version,
		SHA256:  hg.SHA256,
		Features: []string{"search", "suggestions", "rankingBoards", "rankings",
			"recommendations", "categories", "seriesSeasons", "feed"},
		ApprovedDomains: []string{
			"hongguoduanju.com", "fqnovel.com", "snssdk.com", "byteimg.com",
			// Media CDN hosts the module itself filters play URLs to; its
			// play flow HEAD-probes the media URL through fetch.
			"qznovelvod.com", "fqnovelvod.com", "douyinvod.com",
		},
		MediaDomains: []string{
			"hongguoduanju.com", "fqnovel.com", "snssdk.com", "byteimg.com",
			"qznovelvod.com", "fqnovelvod.com", "douyinvod.com",
		},
		DefaultEnabled: true,
		script:         hg.Script,
	}, {
		ID:       sourceKKYS,
		Name:     "可可影視",
		Version:  "1.0.505",
		SHA256:   kkysPresetSHA256,
		Kind:     "manifest",
		Features: []string{"search", "categories"},
		ApprovedDomains: []string{
			"kkys20.com", "kkys24.com", "kkys25.com", "kkys26.com",
			"jzxjlj.com",
		},
		MediaDomains:   []string{"kkys20.com", "jzxjlj.com"},
		DefaultEnabled: true,
		Categories: []nativeCategory{
			{ID: "1", Name: "電影"}, {ID: "2", Name: "連續劇"},
			{ID: "3", Name: "動漫"}, {ID: "4", Name: "綜藝紀錄"},
			{ID: "6", Name: "短劇"},
		},
		script: kkysPresetScript,
	}, {
		ID:       sourceFourKVM,
		Name:     "4K影視",
		Version:  "1.1.6",
		SHA256:   fourkvmPresetSHA256,
		Kind:     "manifest",
		Features: []string{"search", "suggestions", "recommendations", "categories"},
		ApprovedDomains: []string{
			"4kvm.net", "staticimgjs.org", "baidu.com", "douyinbit.com",
		},
		MediaDomains:   []string{"4kvm.net"},
		DefaultEnabled: true,
		// 綜藝 (classify 4) removed 2026-12-18 at Chen's direction; the
		// module mirror drops it too so the category is formally invalid.
		Categories: []nativeCategory{
			{ID: "1", Name: "電影"}, {ID: "2", Name: "電視劇"},
			{ID: "3", Name: "動漫"},
		},
		script: fourkvmPresetScript,
	}, {
		ID:       sourceXYKK,
		Name:     "小鴨看看",
		Version:  "1.0.557",
		SHA256:   xykkPresetSHA256,
		Kind:     "manifest",
		Features: []string{"search", "suggestions", "recommendations", "categories"},
		// Only the site itself: the module never fetches media CDNs
		// (host fallback validates lines) and covers are returned as
		// URLs for the cover pipeline, not fetched by the module.
		ApprovedDomains: []string{
			"xykk.tv",
		},
		MediaDomains:   []string{"xykk.tv"},
		DefaultEnabled: true,
		Categories: []nativeCategory{
			{ID: "dm", Name: "動漫"}, {ID: "movies", Name: "電影"},
			{ID: "tv", Name: "電視劇"}, {ID: "tvshow", Name: "綜藝"},
			{ID: "sc", Name: "短劇"},
		},
		script: xykkPresetScript,
	}, {
		ID:       sourceNunuyy,
		Name:     "努努影院",
		Version:  "1.0.426",
		SHA256:   nunuyyPresetSHA256,
		Kind:     "manifest",
		Features: []string{"search", "suggestions", "recommendations", "categories"},
		// Only the site itself: playback variants point at many CDNs the
		// host validates as media, and covers are returned as URLs for
		// the cover pipeline, not fetched by the module.
		ApprovedDomains: []string{
			"nnyy.in",
		},
		MediaDomains:   []string{"nnyy.in"},
		DefaultEnabled: true,
		Categories: []nativeCategory{
			{ID: "dianying", Name: "電影"}, {ID: "dianshiju", Name: "電視劇"},
			{ID: "zongyi", Name: "綜藝"}, {ID: "dongman", Name: "動漫"},
		},
		script: nunuyyPresetScript,
	}}
}

type pureCoreModuleState struct {
	Version string `json:"version"`
	// SHA256 is the bundled placeholder script digest for preset installs.
	SHA256 string `json:"sha256"`
	// InstalledSHA256 is the digest of the exact file bytes we installed
	// (signing-injected when configured). Execution always re-hashes the
	// actual file and compares; an unverified script never runs.
	InstalledSHA256   string `json:"installedSha256,omitempty"`
	Enabled           bool   `json:"enabled"`
	SigningConfigured bool   `json:"signingConfigured"`
	SigningSource     string `json:"signingSource,omitempty"`
	Conflict          bool   `json:"conflict,omitempty"`
	// RepairCount/LastRepairReason record auto-repairs of a damaged
	// install (reason is a stable stage label, never file content or
	// credentials) so a repaired source is diagnosable from status/logs.
	RepairCount      int    `json:"repairCount,omitempty"`
	LastRepairReason string `json:"lastRepairReason,omitempty"`
}

type pureCoreState struct {
	Modules map[string]*pureCoreModuleState `json:"modules"`
}

func pureCoreSourcesDir(root string) string {
	return filepath.Join(root, "pure_core", "sources")
}

var pureCoreIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// compareModuleVersions returns -1/0/1 for semver-like versions including
// prerelease suffixes ("1.1.0-dev.23" < "1.1.0"). Unparseable input compares
// equal so an unknown local version is never silently downgraded.
func compareModuleVersions(a, b string) int {
	parse := func(v string) ([]int, string, bool) {
		v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
		if v == "" || len(v) > 128 {
			return nil, "", false
		}
		core, pre, _ := strings.Cut(v, "-")
		parts := strings.Split(core, ".")
		if len(parts) > 4 {
			return nil, "", false
		}
		nums := make([]int, 0, len(parts))
		for _, p := range parts {
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 {
				return nil, "", false
			}
			nums = append(nums, n)
		}
		return nums, pre, true
	}
	an, apre, aok := parse(a)
	bn, bpre, bok := parse(b)
	if !aok || !bok {
		return 0
	}
	for i := 0; i < len(an) || i < len(bn); i++ {
		var x, y int
		if i < len(an) {
			x = an[i]
		}
		if i < len(bn) {
			y = bn[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	if apre == bpre {
		return 0
	}
	if apre == "" {
		return 1
	}
	if bpre == "" {
		return -1
	}
	if apre < bpre {
		return -1
	}
	return 1
}

func readPureCoreState(dir string) pureCoreState {
	state := pureCoreState{Modules: map[string]*pureCoreModuleState{}}
	body, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err == nil && len(body) <= 64<<10 {
		_ = json.Unmarshal(body, &state)
		if state.Modules == nil {
			state.Modules = map[string]*pureCoreModuleState{}
		}
	}
	return state
}

// pureCoreStateFileCorrupt reports whether state.json exists but cannot
// be parsed (truncated write, storage damage). The import then treats
// every module as unrecorded and re-imports the bundled presets instead
// of trusting or bricking on the damaged state.
func pureCoreStateFileCorrupt(dir string) bool {
	body, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		return false
	}
	if len(body) == 0 || len(body) > 64<<10 {
		return true
	}
	var state pureCoreState
	return json.Unmarshal(body, &state) != nil
}

func writePureCoreFile(path string, body []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, perm); err != nil {
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// localSigningConfig carries the signing id/material pair substituted into
// the bundled script's placeholders. Values are never logged or returned
// through status actions; only the source is reported.
type localSigningConfig struct {
	ID       string `json:"id"`
	Material string `json:"material"`
}

// builtinHongguoSigningConfig is the host-supplied signing configuration,
// derived from the same license/material constants the native Hongguo V5
// signer uses, so the JS module works out of the box with no manual local
// injection. It is a var so tests can substitute synthetic values.
var builtinHongguoSigningConfig = localSigningConfig{
	ID:       base64.StdEncoding.EncodeToString([]byte(hongguoV5LicenseID)),
	Material: base64.StdEncoding.EncodeToString(hongguoV5SignKey),
}

func applySigningConfig(script string, cfg localSigningConfig) (string, bool) {
	rawID, err1 := base64.StdEncoding.DecodeString(cfg.ID)
	rawMaterial, err2 := base64.StdEncoding.DecodeString(cfg.Material)
	if err1 != nil || err2 != nil || len(rawID) == 0 || len(rawID) > 64 || len(rawMaterial) != 32 {
		return script, false
	}
	// Only canonical base64 is substituted, so the injected bytes are exactly
	// the validated values and cannot smuggle alternate encodings.
	if base64.StdEncoding.EncodeToString(rawID) != cfg.ID ||
		base64.StdEncoding.EncodeToString(rawMaterial) != cfg.Material {
		return script, false
	}
	if !strings.Contains(script, "__THL_HONGGUO_SIGNING_ID__") ||
		!strings.Contains(script, "__THL_HONGGUO_SIGNING_MATERIAL__") {
		return script, false
	}
	out := strings.Replace(script, "__THL_HONGGUO_SIGNING_ID__", cfg.ID, 1)
	out = strings.Replace(out, "__THL_HONGGUO_SIGNING_MATERIAL__", cfg.Material, 1)
	if strings.Contains(out, "__THL_HONGGUO_SIGNING_") {
		return script, false
	}
	return out, true
}

// injectSigning substitutes the signing configuration into the bundled
// script and reports its source: a valid local
// pure_core/sources/.signing/<id>.json wins ("local"), otherwise the
// host-supplied builtin configuration is used ("builtin"). It returns an
// empty source when neither applies.
func injectSigning(script, dir, id string) (string, string) {
	if body, err := os.ReadFile(filepath.Join(dir, ".signing", id+".json")); err == nil &&
		len(body) <= 8<<10 {
		var cfg localSigningConfig
		if json.Unmarshal(body, &cfg) == nil {
			if id == sourceFourKVM {
				if out, ok := applyFourkvmSigning(script, cfg.Material); ok {
					return out, "local"
				}
			} else if out, ok := applySigningConfig(script, cfg); ok {
				return out, "local"
			}
		}
	}
	if id == sourceHongguo {
		if out, ok := applySigningConfig(script, builtinHongguoSigningConfig); ok {
			return out, "builtin"
		}
	}
	if id == sourceFourKVM {
		if out, ok := applyFourkvmSigning(script, fourkvmStagedSigningMaterial); ok {
			return out, "builtin"
		}
	}
	return script, ""
}

// applyFourkvmSigning substitutes the site signing material (base64 in
// storage, raw string in the script) into the placeholder. Only printable
// ASCII without quote/backslash is accepted, so the injected bytes cannot
// break out of the JS string literal. The value is never logged.
func applyFourkvmSigning(script, materialB64 string) (string, bool) {
	if !strings.Contains(script, fourkvmSigningPlaceholder) {
		return script, false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(materialB64))
	if err != nil || len(raw) < 8 || len(raw) > 128 ||
		base64.StdEncoding.EncodeToString(raw) != strings.TrimSpace(materialB64) {
		return script, false
	}
	for _, b := range raw {
		if b < 0x21 || b > 0x7e || b == '"' || b == '\\' {
			return script, false
		}
	}
	out := strings.Replace(script, fourkvmSigningPlaceholder, string(raw), 1)
	if strings.Contains(out, fourkvmSigningPlaceholder) {
		return script, false
	}
	return out, true
}

func pureCoreFileSHA256(path string) (string, []byte, bool) {
	body, err := os.ReadFile(path)
	if err != nil || len(body) == 0 || len(body) > jsworker.ScriptLimit {
		return "", nil, false
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), body, true
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// normalizeScriptLineEndings converts CRLF to LF. A Windows checkout with
// autocrlf used to change the embedded preset bytes and fail the pinned
// SHA-256 check; .gitattributes now pins *.js to eol=lf, and this is the
// belt-and-braces path for checkouts made before that rule existed. The
// normalized bytes must still match the pinned digest exactly, so this
// never weakens integrity verification.
func normalizeScriptLineEndings(script string) string {
	return strings.ReplaceAll(script, "\r\n", "\n")
}

// verifiedBundledScript returns the embedded preset bytes only when they
// (or their CRLF-normalized form) match the pinned digest.
func verifiedBundledScript(preset pureCorePreset) (string, bool) {
	if sha256Hex([]byte(preset.script)) == preset.SHA256 {
		return preset.script, true
	}
	normalized := normalizeScriptLineEndings(preset.script)
	if normalized != preset.script && sha256Hex([]byte(normalized)) == preset.SHA256 {
		return normalized, true
	}
	return "", false
}

// importPureCorePresets performs the first-launch auto-import and returns a
// status snapshot. Failures are reported per module, never fatal to startup.
// Serialized: every module invoke re-runs the import (signing refresh), and
// catalog aggregation invokes several categories concurrently; the shared
// tmp-file writes must not race.
var pureCoreImportMu sync.Mutex

func importPureCorePresets(root string) map[string]any {
	pureCoreImportMu.Lock()
	defer pureCoreImportMu.Unlock()
	status := map[string]any{"directory": "pure_core/sources", "modules": []any{}}
	if root == "" {
		status["error"] = "data directory unavailable"
		return status
	}
	dir := pureCoreSourcesDir(root)
	if err := os.MkdirAll(dir, 0700); err != nil {
		status["error"] = "cannot create pure_core/sources"
		return status
	}
	state := readPureCoreState(dir)
	stateCorrupt := pureCoreStateFileCorrupt(dir)
	modules := []any{}
	dirty := stateCorrupt
	for _, preset := range pureCorePresets() {
		entry := map[string]any{
			"id": preset.ID, "name": preset.Name, "version": preset.Version,
			"features": preset.Features, "approvedDomains": preset.ApprovedDomains,
		}
		bundledScript, bundledOK := verifiedBundledScript(preset)
		if !bundledOK {
			// Hongguo is always enabled; integrity failure is reported as a
			// formal error state, never as a user-disableable module.
			entry["enabled"] = true
			entry["signingConfigured"] = false
			entry["signingSource"] = ""
			entry["error"] = "bundled module integrity check failed"
			modules = append(modules, entry)
			continue
		}
		current := state.Modules[preset.ID]
		scriptPath := filepath.Join(dir, preset.ID+".js")
		actualSHA, actualBody, exists := pureCoreFileSHA256(scriptPath)
		// Expected installed bytes are recomputed from the embedded script plus
		// the signing config (local override, else host builtin), so a
		// signing-injected install is verified exactly like the placeholder
		// install; nothing is skipped.
		expectedScript, signingSource := injectSigning(bundledScript, dir, preset.ID)
		configured := signingSource != ""
		expectedSum := sha256.Sum256([]byte(expectedScript))
		expectedSHA := hex.EncodeToString(expectedSum[:])
		// Auto-repair: a damaged install is re-imported from the exact
		// bundled preset below instead of bricking the source until the
		// user reinstalls the app (observed on GT-King Pro: Hongguo
		// worked, then every title failed with a JS error, and only a
		// reinstall recovered). The unverified local bytes are never
		// executed or kept; only hash-verified bundled bytes (signing
		// injected by the host) replace them, so fail-closed integrity
		// is preserved. Favorites/history/settings live outside
		// pure_core/sources and are untouched.
		normalizedSHA := ""
		if exists {
			normalizedSHA = sha256Hex([]byte(normalizeScriptLineEndings(string(actualBody))))
		}
		ownCopy := exists && (actualSHA == expectedSHA || actualSHA == preset.SHA256 ||
			current != nil && current.InstalledSHA256 != "" && actualSHA == current.InstalledSHA256 ||
			normalizedSHA == expectedSHA || normalizedSHA == preset.SHA256 ||
			current != nil && current.InstalledSHA256 != "" && normalizedSHA == current.InstalledSHA256)
		_, statErr := os.Stat(scriptPath)
		filePresent := statErr == nil
		newerVerified := false
		if current != nil && exists && compareModuleVersions(current.Version, preset.Version) > 0 {
			recorded := current.InstalledSHA256
			if recorded == "" {
				recorded = current.SHA256
			}
			newerVerified = recorded != "" && actualSHA == recorded
		}
		repairReason := ""
		switch {
		case stateCorrupt && filePresent:
			repairReason = "state-corrupt"
		case current != nil && !filePresent:
			repairReason = "missing-file"
		case filePresent && !exists:
			// Present but empty, oversize, or unreadable.
			repairReason = "damaged-file"
		case current != nil && exists &&
			compareModuleVersions(current.Version, preset.Version) > 0 && !newerVerified:
			// Recorded newer install no longer matches the file.
			repairReason = "digest-mismatch"
		case exists && !ownCopy:
			// Bytes match neither the expected install, the placeholder,
			// nor the recorded install (corruption or tampering). A
			// strictly newer local module whose digest still matches its
			// recorded state is ownCopy and kept below; a newer module
			// with a mismatched digest is damaged and repaired.
			repairReason = "digest-mismatch"
		case ownCopy && current != nil && current.Version == preset.Version &&
			(actualSHA != expectedSHA || current.Conflict):
			// CRLF-mangled copy or a legacy conflict flag on our own
			// import. A signing-config change also lands here only when
			// the recorded install no longer matches the expected bytes;
			// that re-import is a refresh, not damage, unless flagged.
			if current.Conflict || actualSHA != expectedSHA &&
				strings.Contains(string(actualBody), "\r\n") {
				repairReason = "damaged-install"
			}
		}
		repair := repairReason != ""
		priorRepairs := 0
		if current != nil {
			priorRepairs = current.RepairCount
		}
		entry["repairCount"] = priorRepairs
		switch {
		case newerVerified:
			// A strictly newer local module wins, as in THLRedGuo presets,
			// only while the actual file still matches the recorded digest.
			if current.Conflict {
				current.Conflict = false
				dirty = true
			}
			if !current.Enabled {
				current.Enabled = true
				dirty = true
			}
			entry["version"] = current.Version
			entry["enabled"] = true
			entry["signingConfigured"] = current.SigningConfigured &&
				!pureCoreScriptHasPlaceholder(preset, string(actualBody))
			entry["signingSource"] = ""
			if entry["signingConfigured"] == true {
				entry["signingSource"] = current.SigningSource
			}
			entry["origin"] = "local-newer"
		default:
			// Hongguo is the source itself and always enabled; a legacy
			// Enabled:false state migrates back to true.
			enabled := true
			if exists && actualSHA == expectedSHA && current != nil &&
				current.Version == preset.Version &&
				current.InstalledSHA256 == expectedSHA &&
				current.SigningConfigured == configured &&
				current.SigningSource == signingSource && !current.Conflict {
				// Already imported exactly as expected: status reads must not
				// rewrite the module files on every poll.
				if !current.Enabled {
					current.Enabled = true
					dirty = true
				}
				entry["enabled"] = enabled
				entry["signingConfigured"] = configured
				entry["signingSource"] = signingSource
				entry["origin"] = "bundled-preset"
				modules = append(modules, entry)
				continue
			}
			perm := os.FileMode(0644)
			if configured {
				perm = 0600
			}
			entry["enabled"] = enabled
			entry["signingConfigured"] = configured
			entry["signingSource"] = signingSource
			if repair {
				entry["repairReason"] = repairReason
			}
			if err := writePureCoreFile(scriptPath, []byte(expectedScript), perm); err != nil {
				entry["error"] = "cannot import bundled module"
				if repair {
					entry["repaired"] = false
				}
				modules = append(modules, entry)
				continue
			}
			// Re-hash what actually landed on disk before recording it.
			writtenSHA, _, written := pureCoreFileSHA256(scriptPath)
			if !written || writtenSHA != expectedSHA {
				entry["error"] = "imported module integrity check failed"
				if repair {
					entry["repaired"] = false
				}
				modules = append(modules, entry)
				continue
			}
			descriptor, _ := json.MarshalIndent(preset, "", "  ")
			_ = writePureCoreFile(filepath.Join(dir, preset.ID+".json"), descriptor, 0644)
			repairCount := priorRepairs
			lastRepairReason := ""
			if current != nil {
				lastRepairReason = current.LastRepairReason
			}
			if repair {
				repairCount++
				lastRepairReason = repairReason
			}
			state.Modules[preset.ID] = &pureCoreModuleState{
				Version: preset.Version, SHA256: preset.SHA256,
				InstalledSHA256: expectedSHA,
				Enabled:         enabled, SigningConfigured: configured,
				SigningSource: signingSource,
				RepairCount:   repairCount, LastRepairReason: lastRepairReason,
			}
			dirty = true
			entry["enabled"] = enabled
			entry["signingConfigured"] = configured
			entry["signingSource"] = signingSource
			entry["origin"] = "bundled-preset"
			entry["repairCount"] = repairCount
			if repair {
				entry["origin"] = "bundled-preset-repaired"
				entry["repaired"] = true
			}
		}
		modules = append(modules, entry)
	}
	// Host-bridge status (no session or signing values, only presence):
	// trusted means the installed bytes are exactly the bundled preset
	// (signing-injected by the host), which is the only state
	// that receives a guest session or account access.
	for _, raw := range modules {
		entry, _ := raw.(map[string]any)
		if entry == nil {
			continue
		}
		id, _ := entry["id"].(string)
		preset, ok := pureCorePresetByID(id)
		if !ok {
			continue
		}
		_, body, exists := pureCoreFileSHA256(filepath.Join(dir, id+".js"))
		trusted := false
		accountSupported := false
		if exists {
			if bundled, bundledOK := verifiedBundledScript(preset); bundledOK {
				expected, _ := injectSigning(bundled, dir, preset.ID)
				trusted = sha256Hex(body) == sha256Hex([]byte(expected))
			}
			// D-TV uses Hongguo's guest flow only. A newer bundled JS
			// may export account functions, but this is not permission to
			// activate a login flow in D-TV.
			accountSupported = id != sourceHongguo &&
				strings.Contains(string(body), "accountRequest") &&
				strings.Contains(string(body), "accountParse")
		}
		entry["trusted"] = trusted
		// A guest-session file that exists but no longer validates
		// (truncated/corrupt write) is removed so the module
		// re-registers on the next invoke instead of failing forever.
		if repairCorruptGuestDeviceSession(dir, id) {
			entry["sessionRepaired"] = true
			entry["repaired"] = true
			if entry["repairReason"] == nil {
				entry["repairReason"] = "guest-session-corrupt"
			}
			if moduleState := state.Modules[id]; moduleState != nil {
				moduleState.RepairCount++
				moduleState.LastRepairReason = "guest-session-corrupt"
				entry["repairCount"] = moduleState.RepairCount
				dirty = true
			}
		}
		entry["guestSessionPresent"] = loadGuestDeviceSession(dir, id) != ""
		entry["accountSupported"] = trusted && accountSupported
	}
	if dirty {
		if body, err := json.MarshalIndent(state, "", "  "); err == nil {
			_ = writePureCoreFile(filepath.Join(dir, "state.json"), body, 0600)
		}
	}
	status["modules"] = modules
	return status
}

func pureCoreScriptHasPlaceholder(preset pureCorePreset, script string) bool {
	if preset.ID == sourceFourKVM {
		return strings.Contains(script, fourkvmSigningPlaceholder)
	}
	return strings.Contains(script, "__THL_HONGGUO_SIGNING_")
}

func pureCorePresetByID(id string) (pureCorePreset, bool) {
	for _, preset := range pureCorePresets() {
		if preset.ID == id {
			return preset, true
		}
	}
	return pureCorePreset{}, false
}

// pureCoreSetEnabledCommand validates the wire command strictly: a typo must
// error, never silently disable the module.
func pureCoreSetEnabledCommand(root, id, command string) (map[string]any, error) {
	switch command {
	case "enable":
		return setPureCoreModuleEnabled(root, id, true)
	case "disable":
		return setPureCoreModuleEnabled(root, id, false)
	default:
		return nil, errors.New("模組啟用指令無效")
	}
}

func setPureCoreModuleEnabled(root, id string, enabled bool) (map[string]any, error) {
	if !pureCoreIDPattern.MatchString(id) {
		return nil, errors.New("模組識別無效")
	}
	if _, ok := pureCorePresetByID(id); !ok {
		return nil, errors.New("未知模組")
	}
	dir := pureCoreSourcesDir(root)
	state := readPureCoreState(dir)
	current := state.Modules[id]
	if current == nil {
		return nil, errors.New("模組尚未匯入")
	}
	// Hongguo is the source itself and cannot be disabled: a disable
	// request is a no-op that reports enabled:true and repairs any legacy
	// disabled state.
	_ = enabled
	current.Enabled = true
	body, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writePureCoreFile(filepath.Join(dir, "state.json"), body, 0600); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "enabled": true}, nil
}

// invokePureCoreModule executes an enabled preset through the shared Goja
// runtime with the host shims in native/jsworker. Play results are converted
// to the same verified playback plan shape the player/preloader consume;
// decryption keys returned by a module are never forwarded.
func invokePureCoreModule(ctx context.Context, root, id, method string, args []any) (map[string]any, error) {
	return invokePureCoreModuleWithTransport(ctx, root, id, method, args, nil)
}

// invokePureCoreModuleWithTransport additionally routes approved-domain
// fetch through the application network stack (proxy routing + DNS
// fallback) so the module works in the same network environments as the
// native providers instead of a pinned public-IP dialer that fails behind
// proxies and fake-IP/RPZ DNS.
func invokePureCoreModuleWithTransport(ctx context.Context, root, id, method string, args []any, transport http.RoundTripper) (map[string]any, error) {
	return invokePureCoreModuleWithDiagnostics(ctx, root, id, method, args, transport, nil)
}

func invokePureCoreModuleWithDiagnostics(ctx context.Context, root, id, method string, args []any, transport http.RoundTripper, record func(diagnosticEvent)) (map[string]any, error) {
	// Danmaku was removed from D-TV in an earlier version and must not
	// be reintroduced: the JS danmaku() interface is deliberately not
	// in this allowlist, so it can never be invoked by the host.
	preset, ok := pureCorePresetByID(id)
	if !ok {
		return nil, errors.New("未知模組")
	}
	if preset.Kind == "manifest" {
		switch method {
		case "categories", "filters", "validCategory", "catalogPage",
			"search", "detail", "resolveMedia", "suggestions",
			"recommendations", "validRecommendation", "coverAddress",
			"needsExtraMetadata", "extraMetadata":
		default:
			return nil, errors.New("不支援的模組函式")
		}
	} else {
		switch method {
		case "meta", "home", "homeVod", "category", "search", "detail", "play",
			"suggestions", "rankingBoards", "rankings", "recommendations",
			"seriesSeasons", "feed", "accountRequest", "accountParse":
		default:
			return nil, errors.New("不支援的模組函式")
		}
	}
	// Signing-cache refresh (THLRedGuo _refreshSigningCache equivalent):
	// re-running the import re-reads the signing config (local override,
	// else host builtin) and re-injects it into the hash-verified bundled
	// script only, so adding or rotating a local override takes effect
	// without a restart. A tampered or newer local script never receives
	// injected signing.
	importPureCorePresets(root)
	dir := pureCoreSourcesDir(root)
	state := readPureCoreState(dir)
	current := state.Modules[id]
	if current == nil || !current.Enabled {
		return nil, errors.New("模組未啟用")
	}
	if current.Conflict {
		return nil, errors.New("模組版本衝突，已拒絕執行")
	}
	actualSHA, body, exists := pureCoreFileSHA256(filepath.Join(dir, id+".js"))
	if !exists {
		return nil, errors.New("模組檔案無效")
	}
	script := string(body)
	signingSource := ""
	// Always hash the actual file. For the bundled version the expected bytes
	// are recomputed from the embedded script plus the signing config,
	// so signing-injected installs are verified too; for a strictly newer
	// local module the file must match the digest recorded in state.
	switch {
	case compareModuleVersions(current.Version, preset.Version) > 0:
		recorded := current.InstalledSHA256
		if recorded == "" {
			recorded = current.SHA256
		}
		if recorded == "" || actualSHA != recorded {
			return nil, errors.New("模組 SHA-256 不符，已拒絕執行")
		}
	case current.Version == preset.Version:
		bundledScript, bundledOK := verifiedBundledScript(preset)
		if !bundledOK {
			return nil, errors.New("模組 SHA-256 不符，已拒絕執行")
		}
		var expectedScript string
		expectedScript, signingSource = injectSigning(bundledScript, dir, preset.ID)
		sum := sha256.Sum256([]byte(expectedScript))
		if actualSHA != hex.EncodeToString(sum[:]) {
			return nil, errors.New("模組 SHA-256 不符，已拒絕執行")
		}
	default:
		return nil, errors.New("模組版本無效，已拒絕執行")
	}
	signingConfigured := signingSource != ""
	if current.Version != preset.Version {
		// A newer local module carries its own signing state.
		signingConfigured = current.SigningConfigured &&
			!pureCoreScriptHasPlaceholder(preset, script)
		if signingConfigured {
			signingSource = current.SigningSource
		}
	}
	if signingConfigured && pureCoreScriptHasPlaceholder(preset, script) {
		return nil, errors.New("模組簽章設定不完整")
	}
	// Trusted = installed bytes are exactly the bundled preset
	// (signing-injected by the host). Only a trusted script receives the
	// guest device session or account access, mirroring THLRedGuo's
	// bundled-hash check; a newer local module still runs, but sessionless.
	trusted := false
	if current.Version == preset.Version {
		if bundled, bundledOK := verifiedBundledScript(preset); bundledOK {
			expected, _ := injectSigning(bundled, dir, preset.ID)
			trusted = actualSHA == sha256Hex([]byte(expected))
		}
	}
	if method == "accountRequest" || method == "accountParse" {
		if id == sourceHongguo {
			return nil, errors.New("目前模組版本不支援帳號介面")
		}
		if !trusted {
			return nil, errors.New("目前模組非內建可信版本，不支援安全帳號接入")
		}
		if !strings.Contains(script, method) {
			return nil, errors.New("目前模組版本不支援帳號介面")
		}
	}
	if preset.Kind == "manifest" {
		raw, err := jsworker.EvaluateManifestModule(ctx, jsworker.ModuleRequest{
			Script: script, Source: id, Method: method, Args: args,
			ApprovedDomains: preset.ApprovedDomains,
			Transport:       wrapManifestFetchTransport(transport, id),
			Cache:           sharedManifestModuleCache,
		})
		if err != nil {
			return nil, err
		}
		var reply map[string]any
		if json.Unmarshal([]byte(raw), &reply) != nil || reply == nil {
			// categories()/filters() return bare arrays.
			var rows []any
			if json.Unmarshal([]byte(raw), &rows) == nil {
				reply = map[string]any{"items": rows}
			} else {
				var value any
				if json.Unmarshal([]byte(raw), &value) != nil {
					return nil, errors.New("模組回傳格式無效")
				}
				reply = map[string]any{"value": value}
			}
		}
		scrubPureCoreReply(reply)
		reply["module"] = id
		reply["version"] = current.Version
		reply["signingConfigured"] = signingConfigured
		reply["signingSource"] = signingSource
		reply["trusted"] = trusted
		return reply, nil
	}
	domains, err := normalizeApprovedDomains(preset.ApprovedDomains)
	if err != nil {
		return nil, err
	}
	requestDomains := domains
	if method == "meta" || method == "accountParse" {
		requestDomains = nil
	}
	// A Hongguo ranking refresh loads the full top-100 in one invoke:
	// the worker fetches pages sequentially in the same VM (reusing the
	// module cursor) instead of one disposable VM per page replaying
	// all earlier pages.
	aggregateRankings := method == "rankings" && pureCoreArgIsOne(args, 1)
	// Category raw pages are ~6 rows; aggregate each requested page
	// into a >=24-row chunk in the same VM (page 1 keeps its
	// initialBatch) so scrolling does not stall on tiny pages.
	// Phase 15: 48-row chunks took too long to fill even with the
	// replay fetch cache; 24 rows halves each chunk's new fetches
	// and Dart prefetches two chunks ahead.
	aggregateCategory := method == "category"
	input, err := json.Marshal(jsworker.Request{
		Script: script, Method: method, Args: args, ApprovedDomains: requestDomains,
		AggregateRankings: aggregateRankings, AggregateCategory: aggregateCategory,
	})
	if err != nil || len(input) > jsworker.InputLimit {
		return nil, errors.New("模組輸入無效")
	}
	execCtx := jsworker.WithApprovedDomains(ctx, domains)
	if trusted {
		// Only the trusted bundled script may send the signed App API
		// headers its signer produces, and only to approved domains.
		execCtx = jsworker.WithSignedRequestHeaders(execCtx)
	}
	// Restore genre metadata the module drops from catalog rows (see
	// hongguo_genre_enrich.go) from its own API responses.
	var genreCollector *hongguoGenreCollector
	if trusted && id == sourceHongguo {
		switch method {
		case "category", "search", "recommendations", "feed", "homeVod", "rankings":
			genreCollector = newHongguoGenreCollector()
		}
	}
	attempt := 0
	runWithSession := func(session string) (string, error) {
		attempt++
		var host *jsworker.HostBridge
		if trusted {
			// Paged catalog invokes replay earlier raw pages in a fresh
			// VM; the fetch cache makes that replay free (phase 15).
			host = &jsworker.HostBridge{Transport: wrapHongguoFetchCache(transport, method)}
			if genreCollector != nil {
				host.OnFetchBody = genreCollector.observe
			}
			host.DeviceJSON = session
			if id == sourceHongguo && method == "detail" && record != nil {
				host.OnFetchSummary = func(summary jsworker.FetchSummary) {
					record(hongguoDetailFetchDiagnostic(attempt, summary))
				}
			}
		}
		raw, runErr := jsworker.EvaluateWithHost(execCtx, input, true, nil, host)
		if host != nil && host.SavedDevice != "" {
			saveGuestDeviceSession(dir, id, host.SavedDevice)
		}
		return raw, runErr
	}
	loadSession := func() string {
		if !trusted {
			return ""
		}
		return loadGuestDeviceSession(dir, id)
	}
	run := func(withSession bool) (string, error) {
		if withSession {
			return runWithSession(loadSession())
		}
		return runWithSession("")
	}
	initialSession := loadSession()
	raw, err := runWithSession(initialSession)
	if trusted && id == sourceHongguo && method == "detail" && hongguoDetailAccessFailure(err) {
		// A provider authorization, business, or rate-limit rejection
		// is final. Do not turn it into guest registration or a retry.
	} else if trusted && id == sourceHongguo && method == "detail" && hongguoDetailIsEmptyResponse(err) {
		// A guest session that was just registered, or refreshed by another
		// request, is not stale merely because the detail body was empty.
		// Preserve it and never start a second guest registration on the
		// final transient retry.
		raw, err = retryHongguoEmptyDetail(ctx, raw, err, initialSession, loadSession,
			func(expected string) bool { return clearGuestDeviceSessionIfMatches(dir, id, expected) },
			runWithSession, waitHongguoDetailRetry)
	} else {
		sessionDropped := false
		if err != nil && trusted && pureCoreSessionFailure(err) &&
			loadGuestDeviceSession(dir, id) != "" && pureCoreRetryWithoutSession(method) {
			// Guest-session refresh on failure (THLRedGuo refresh path): drop
			// the cached device once and let the module re-register; the new
			// device is persisted through __native_save_device. Exactly one
			// retry, including play: a stale session otherwise fails every
			// title until reinstall, and resolve/preload retrying on top of
			// a cleared session is harmless. EMPTY_RESPONSE joins this
			// path (Chen 2026-12-23 Windows 紅果 detail): the detail
			// endpoint answers a stale session with an empty body and
			// the module has no in-module retry for it.
			clearGuestDeviceSession(dir, id)
			sessionDropped = true
			raw, err = run(false)
		}
		if err != nil && pureCoreTransientFailure(err) &&
			pureCoreRetryWithoutSession(method) && ctx.Err() == nil {
			// Bounded automatic recovery for every JS preset
			// （紅果/可可/4K/小鴨）: one more invoke after a short
			// pause for empty/timeout/5xx/connection-class
			// failures, instead of surfacing the error for a
			// manual retry. Session state follows whatever the
			// session-refresh step left behind.
			select {
			case <-ctx.Done():
			case <-time.After(500 * time.Millisecond):
				raw, err = run(!sessionDropped)
			}
		}
	}
	if err != nil {
		if method == "accountParse" || method == "accountRequest" {
			return nil, pureCoreAccountError(err)
		}
		return nil, err
	}
	var reply map[string]any
	if json.Unmarshal([]byte(raw), &reply) != nil || reply == nil {
		return nil, errors.New("模組回傳格式必須為 JSON 物件")
	}
	if method == "play" {
		if err := pureCorePlayReply(reply, preset.MediaDomains, trusted); err != nil {
			return nil, err
		}
	}
	genreCollector.enrich(reply)
	scrubPureCoreReply(reply)
	reply["module"] = id
	reply["version"] = current.Version
	reply["signingConfigured"] = signingConfigured
	reply["signingSource"] = signingSource
	reply["trusted"] = trusted
	return reply, nil
}

var pureCoreErrorCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)

// scrubPureCoreReply recursively removes decryption keys from a module reply
// so no nested shape can forward one to Dart or the player.
func scrubPureCoreReply(value any) {
	switch typed := value.(type) {
	case map[string]any:
		delete(typed, "decryptionKey")
		for _, child := range typed {
			scrubPureCoreReply(child)
		}
	case []any:
		for _, child := range typed {
			scrubPureCoreReply(child)
		}
	}
}

// pureCorePlayReply converts a module play reply into a verified playback
// plan in place. Only the plan crosses to Dart: raw module URL/headers are
// removed. The Hongguo media stream is CENC-encrypted MP4, so a trusted
// bundled module's validated decryption key stays inside the plan (the
// same internal channel native plans use) for the player's demuxer
// decryption_key option; it is never shown in UI or logs. Untrusted
// modules may not contribute a key.
func pureCorePlayReply(reply map[string]any, mediaDomains []string, trusted bool) error {
	if code, _ := reply["error"].(string); code != "" {
		if pureCoreErrorCodePattern.MatchString(code) {
			return fmt.Errorf("播放解析失敗（%s）", code)
		}
		return errors.New("播放解析失敗")
	}
	plan, err := buildVerifiedPlaybackPlan(reply, mediaDomains, trusted)
	if err != nil {
		return err
	}
	delete(reply, "url")
	delete(reply, "header")
	delete(reply, "headers")
	delete(reply, "decryptionKey")
	reply["playbackPlan"] = plan
	return nil
}

// --- Guest device session host bridge -------------------------------------
//
// Mirrors THLRedGuo's HongguoGuestSession: the module registers its own
// guest device and hands it to the host through __native_save_device; the
// host persists it locally (0600, never logged or returned) and preloads it
// as __hongguoCachedDevice on later invokes so the device identity is
// stable across the disposable Goja VMs. Only trusted bundled scripts
// receive or save a session.

// Serialize guest-session writes/removals so a failing detail request cannot
// erase a newer validated session saved concurrently by the catalog.
var guestDeviceSessionMu sync.Mutex

var guestDeviceIDPattern = regexp.MustCompile(`^[1-9][0-9]{9,23}$`)

func guestDeviceSessionPath(dir, id string) string {
	return filepath.Join(dir, ".session", id+"-device.json")
}

// validGuestDeviceJSON accepts only a flat primitive device object with
// numeric iid/device_id, matching the module's own cached-device check.
func validGuestDeviceJSON(raw string) (map[string]any, bool) {
	if len(raw) == 0 || len(raw) > 8192 {
		return nil, false
	}
	var device map[string]any
	if json.Unmarshal([]byte(raw), &device) != nil || device == nil {
		return nil, false
	}
	for _, key := range []string{"iid", "device_id"} {
		value, _ := device[key].(string)
		if !guestDeviceIDPattern.MatchString(value) {
			return nil, false
		}
	}
	for key, value := range device {
		switch value.(type) {
		case string, float64, bool:
		default:
			delete(device, key)
		}
	}
	return device, true
}

func loadGuestDeviceSession(dir, id string) string {
	body, err := os.ReadFile(guestDeviceSessionPath(dir, id))
	if err != nil || len(body) > 16384 {
		return ""
	}
	var stored struct {
		Device    json.RawMessage `json:"device"`
		CreatedAt int64           `json:"createdAt"`
	}
	if json.Unmarshal(body, &stored) != nil {
		return ""
	}
	device, ok := validGuestDeviceJSON(string(stored.Device))
	if !ok {
		return ""
	}
	clean, err := json.Marshal(device)
	if err != nil {
		return ""
	}
	return string(clean)
}

func saveGuestDeviceSession(dir, id, raw string) {
	guestDeviceSessionMu.Lock()
	defer guestDeviceSessionMu.Unlock()
	device, ok := validGuestDeviceJSON(raw)
	if !ok {
		return
	}
	if existing := loadGuestDeviceSession(dir, id); existing != "" {
		var current map[string]any
		if json.Unmarshal([]byte(existing), &current) == nil &&
			current["iid"] == device["iid"] && current["device_id"] == device["device_id"] {
			return
		}
	}
	body, err := json.Marshal(map[string]any{
		"device": device, "createdAt": time.Now().UnixMilli(),
	})
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Join(dir, ".session"), 0700) != nil {
		return
	}
	_ = writePureCoreFile(guestDeviceSessionPath(dir, id), body, 0600)
}

func clearGuestDeviceSession(dir, id string) {
	guestDeviceSessionMu.Lock()
	defer guestDeviceSessionMu.Unlock()
	_ = os.Remove(guestDeviceSessionPath(dir, id))
}

func clearGuestDeviceSessionIfMatches(dir, id, expected string) bool {
	guestDeviceSessionMu.Lock()
	defer guestDeviceSessionMu.Unlock()
	if expected != "" && loadGuestDeviceSession(dir, id) == expected {
		return os.Remove(guestDeviceSessionPath(dir, id)) == nil
	}
	return false
}

// repairCorruptGuestDeviceSession removes a session file that exists but
// fails validation, returning true when it repaired one. A valid session
// and a missing file are left alone.
func repairCorruptGuestDeviceSession(dir, id string) bool {
	guestDeviceSessionMu.Lock()
	defer guestDeviceSessionMu.Unlock()
	path := guestDeviceSessionPath(dir, id)
	if _, err := os.Stat(path); err != nil {
		return false
	}
	if loadGuestDeviceSession(dir, id) != "" {
		return false
	}
	return os.Remove(path) == nil
}

// pureCoreSessionFailure reports whether a failure plausibly comes from a
// stale guest device session. Only then is the cached session dropped and
// the invoke retried once; unrelated failures (invalid board, header or
// network classification, JSON limits) must not destroy a valid session.
func pureCoreSessionFailure(err error) bool {
	msg := err.Error()
	for _, marker := range []string{
		"GUEST_REGISTRATION_FAILED", "LOCAL_PROFILE", "ACCOUNT_",
		"HTTP_401", "HTTP_403", "SESSION",
		// An empty App-API body (Chen 2026-12-23 Windows 紅果
		// detail, EMPTY_RESPONSE) is how a stale guest
		// session/signing state surfaces on the detail
		// endpoint, which — unlike search/play — has no
		// in-module transient retry. Dropping the cached
		// session and re-registering is the recovery.
		"EMPTY_RESPONSE", "RESPONSE_NOT_UTF8",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// pureCoreTransientFailure reports failures a bounded automatic
// retry can plausibly clear for any JS preset （紅果/可可/4K/小鴨）:
// empty/timeout/5xx/connection-class answers. Deterministic
// failures (invalid board, header approval, JSON limits,
// security blocks, business rejection) never retry.
func pureCoreTransientFailure(err error) bool {
	msg := err.Error()
	for _, marker := range []string{
		"EMPTY_RESPONSE", "RESPONSE_NOT_UTF8", "ETIMEDOUT",
		"HTTP_0", "HTTP_408", "HTTP_429", "HTTP_500", "HTTP_502",
		"HTTP_503", "HTTP_504", "CONNECTION", "DNS",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func pureCoreRetryWithoutSession(method string) bool {
	switch method {
	case "home", "homeVod", "category", "catalogPage", "search",
		"detail", "play", "resolveMedia",
		"suggestions", "rankingBoards", "rankings", "recommendations",
		"seriesSeasons", "feed":
		return true
	}
	return false
}

// pureCoreAccountError maps the stable account failure classes the JS
// boundary surfaces to formal user-facing states. Secondary verification
// and challenges are presented, never bypassed.
func pureCoreAccountError(err error) error {
	switch {
	case strings.Contains(err.Error(), "ACCOUNT_SECONDARY_VERIFICATION_REQUIRED"):
		return errors.New("請在紅果 App 完成帳號安全驗證後再使用掃碼登入（SECONDARY_VERIFICATION_REQUIRED）")
	case strings.Contains(err.Error(), "ACCOUNT_CHALLENGE_REQUIRED"):
		return errors.New("紅果要求額外安全驗證，請使用紅果 App 掃碼登入（CHALLENGE_REQUIRED）")
	case strings.Contains(err.Error(), "ACCOUNT_BUSINESS_"):
		code := err.Error()[strings.Index(err.Error(), "ACCOUNT_BUSINESS_")+len("ACCOUNT_BUSINESS_"):]
		if regexp.MustCompile(`^-?[0-9]{1,9}$`).MatchString(code) {
			return fmt.Errorf("官方帳號請求失敗（錯誤碼 %s）", code)
		}
	}
	return errors.New("帳號介面執行失敗，請稍後重試")
}

func pureCoreArgIsOne(args []any, index int) bool {
	if index >= len(args) {
		return false
	}
	switch value := args[index].(type) {
	case float64:
		return value == 1
	case int:
		return value == 1
	case int64:
		return value == 1
	case json.Number:
		return value.String() == "1"
	}
	return false
}

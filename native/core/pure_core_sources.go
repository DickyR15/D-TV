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
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"duanjuapp/native/jsworker"
)

// Generic preset JS source modules (CatPawOpen/CatVodOpen spider shape),
// modelled on THLRedGuo's preset flow: a bundled script is imported into
// <dataDir>/pure_core/sources on first launch, a strictly newer local
// version is kept, a same-version digest conflict keeps the existing file,
// and the module is enabled by default unless the user disabled it.
//
// The bundled Hongguo script is the original module with only its signing
// configuration replaced by placeholders (the script itself treats an id
// starting with "__THL_" as unconfigured). Real signing material is never
// committed to this public repository; it may be injected locally from
// pure_core/sources/.signing/<id>.json on the user's own device, mirroring
// THLRedGuo's local-debug transformer. Without local material the module
// reports SOURCE_CONFIGURATION_MISSING for signed App API calls and the
// native provider remains authoritative.

//go:embed source_modules/hongguo_preset.js
var hongguoPresetScript string

const hongguoPresetSHA256 = "10e72524804fd4c1c55f18d31f811cd60b6561a5e9eadb605580ebd16714d5fe"

type pureCorePreset struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Version         string   `json:"version"`
	SHA256          string   `json:"sha256"`
	Features        []string `json:"features"`
	ApprovedDomains []string `json:"approvedDomains"`
	MediaDomains    []string `json:"mediaDomains"`
	DefaultEnabled  bool     `json:"defaultEnabled"`
	script          string
}

func pureCorePresets() []pureCorePreset {
	return []pureCorePreset{{
		ID:      sourceHongguo,
		Name:    "官方免費短劇",
		Version: "1.1.0-dev.23",
		SHA256:  hongguoPresetSHA256,
		Features: []string{"search", "suggestions", "rankingBoards", "rankings",
			"recommendations", "categories", "danmaku", "seriesSeasons", "feed"},
		ApprovedDomains: []string{
			"hongguoduanju.com", "fqnovel.com", "snssdk.com", "byteimg.com",
		},
		MediaDomains: []string{
			"hongguoduanju.com", "fqnovel.com", "snssdk.com", "byteimg.com",
		},
		DefaultEnabled: true,
		script:         hongguoPresetScript,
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
	Conflict          bool   `json:"conflict,omitempty"`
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

// localSigningConfig is read only from the user's device. Values are never
// logged or returned through status actions.
type localSigningConfig struct {
	ID       string `json:"id"`
	Material string `json:"material"`
}

func injectLocalSigning(script, dir, id string) (string, bool) {
	body, err := os.ReadFile(filepath.Join(dir, ".signing", id+".json"))
	if err != nil || len(body) > 8<<10 {
		return script, false
	}
	var cfg localSigningConfig
	if json.Unmarshal(body, &cfg) != nil {
		return script, false
	}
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

func pureCoreFileSHA256(path string) (string, []byte, bool) {
	body, err := os.ReadFile(path)
	if err != nil || len(body) == 0 || len(body) > jsworker.ScriptLimit {
		return "", nil, false
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), body, true
}

// importPureCorePresets performs the first-launch auto-import and returns a
// status snapshot. Failures are reported per module, never fatal to startup.
func importPureCorePresets(root string) map[string]any {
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
	modules := []any{}
	dirty := false
	for _, preset := range pureCorePresets() {
		entry := map[string]any{
			"id": preset.ID, "name": preset.Name, "version": preset.Version,
			"features": preset.Features, "approvedDomains": preset.ApprovedDomains,
		}
		sum := sha256.Sum256([]byte(preset.script))
		if hex.EncodeToString(sum[:]) != preset.SHA256 {
			entry["error"] = "bundled module integrity check failed"
			modules = append(modules, entry)
			continue
		}
		current := state.Modules[preset.ID]
		scriptPath := filepath.Join(dir, preset.ID+".js")
		actualSHA, actualBody, exists := pureCoreFileSHA256(scriptPath)
		// Expected installed bytes are recomputed from the embedded script plus
		// the local signing config, so a signing-injected install is verified
		// exactly like the placeholder install; nothing is skipped.
		expectedScript, configured := injectLocalSigning(preset.script, dir, preset.ID)
		expectedSum := sha256.Sum256([]byte(expectedScript))
		expectedSHA := hex.EncodeToString(expectedSum[:])
		switch {
		case current != nil && exists && compareModuleVersions(current.Version, preset.Version) > 0:
			// A strictly newer local module wins, as in THLRedGuo presets, but
			// only when the actual file still matches the recorded digest.
			recorded := current.InstalledSHA256
			if recorded == "" {
				recorded = current.SHA256
			}
			verified := recorded != "" && actualSHA == recorded
			if current.Conflict == verified {
				current.Conflict = !verified
				dirty = true
			}
			entry["version"] = current.Version
			entry["enabled"] = current.Enabled
			entry["signingConfigured"] = current.SigningConfigured &&
				!strings.Contains(string(actualBody), "__THL_HONGGUO_SIGNING_")
			entry["origin"] = "local-newer"
			if !verified {
				entry["conflict"] = true
				entry["error"] = "local module digest does not match recorded state"
			}
		case current != nil && exists && current.Version == preset.Version &&
			actualSHA != expectedSHA && actualSHA != preset.SHA256 &&
			actualSHA != current.InstalledSHA256:
			// Same version but the actual file matches neither the expected
			// install nor our previously recorded install: keep it, flag a
			// conflict, and refuse execution. Comparing the actual file (not
			// just state) catches tampering with either one. A file matching
			// the placeholder or the recorded install is our own previous
			// import, so a signing-config change re-imports cleanly below.
			if !current.Conflict {
				current.Conflict = true
				dirty = true
			}
			entry["enabled"] = current.Enabled
			entry["signingConfigured"] = current.SigningConfigured &&
				!strings.Contains(string(actualBody), "__THL_HONGGUO_SIGNING_")
			entry["conflict"] = true
			entry["origin"] = "local-conflict-kept"
			entry["error"] = "local module digest conflict"
		default:
			enabled := preset.DefaultEnabled
			if current != nil {
				enabled = current.Enabled
			}
			if exists && actualSHA == expectedSHA && current != nil &&
				current.Version == preset.Version &&
				current.InstalledSHA256 == expectedSHA &&
				current.SigningConfigured == configured && !current.Conflict {
				// Already imported exactly as expected: status reads must not
				// rewrite the module files on every poll.
				entry["enabled"] = enabled
				entry["signingConfigured"] = configured
				entry["origin"] = "bundled-preset"
				modules = append(modules, entry)
				continue
			}
			perm := os.FileMode(0644)
			if configured {
				perm = 0600
			}
			if err := writePureCoreFile(scriptPath, []byte(expectedScript), perm); err != nil {
				entry["error"] = "cannot import bundled module"
				modules = append(modules, entry)
				continue
			}
			// Re-hash what actually landed on disk before recording it.
			writtenSHA, _, written := pureCoreFileSHA256(scriptPath)
			if !written || writtenSHA != expectedSHA {
				entry["error"] = "imported module integrity check failed"
				modules = append(modules, entry)
				continue
			}
			descriptor, _ := json.MarshalIndent(preset, "", "  ")
			_ = writePureCoreFile(filepath.Join(dir, preset.ID+".json"), descriptor, 0644)
			state.Modules[preset.ID] = &pureCoreModuleState{
				Version: preset.Version, SHA256: preset.SHA256,
				InstalledSHA256: expectedSHA,
				Enabled:         enabled, SigningConfigured: configured,
			}
			dirty = true
			entry["enabled"] = enabled
			entry["signingConfigured"] = configured
			entry["origin"] = "bundled-preset"
		}
		modules = append(modules, entry)
	}
	if dirty {
		if body, err := json.MarshalIndent(state, "", "  "); err == nil {
			_ = writePureCoreFile(filepath.Join(dir, "state.json"), body, 0600)
		}
	}
	status["modules"] = modules
	return status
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
	current.Enabled = enabled
	body, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writePureCoreFile(filepath.Join(dir, "state.json"), body, 0600); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "enabled": enabled}, nil
}

// invokePureCoreModule executes an enabled preset through the shared Goja
// runtime with the host shims in native/jsworker. Play results are converted
// to the same verified playback plan shape the player/preloader consume;
// decryption keys returned by a module are never forwarded.
func invokePureCoreModule(ctx context.Context, root, id, method string, args []any) (map[string]any, error) {
	switch method {
	case "meta", "home", "homeVod", "category", "search", "detail", "play",
		"suggestions", "rankingBoards", "rankings", "recommendations",
		"seriesSeasons", "danmaku", "feed":
	default:
		return nil, errors.New("不支援的模組函式")
	}
	preset, ok := pureCorePresetByID(id)
	if !ok {
		return nil, errors.New("未知模組")
	}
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
	// Always hash the actual file. For the bundled version the expected bytes
	// are recomputed from the embedded script plus the local signing config,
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
		expectedScript, _ := injectLocalSigning(preset.script, dir, preset.ID)
		sum := sha256.Sum256([]byte(expectedScript))
		if actualSHA != hex.EncodeToString(sum[:]) {
			return nil, errors.New("模組 SHA-256 不符，已拒絕執行")
		}
	default:
		return nil, errors.New("模組版本無效，已拒絕執行")
	}
	if current.SigningConfigured && strings.Contains(script, "__THL_HONGGUO_SIGNING_") {
		return nil, errors.New("模組簽章設定不完整")
	}
	domains, err := normalizeApprovedDomains(preset.ApprovedDomains)
	if err != nil {
		return nil, err
	}
	requestDomains := domains
	if method == "meta" || method == "feed" {
		requestDomains = nil
	}
	input, err := json.Marshal(jsworker.Request{
		Script: script, Method: method, Args: args, ApprovedDomains: requestDomains,
	})
	if err != nil || len(input) > jsworker.InputLimit {
		return nil, errors.New("模組輸入無效")
	}
	execCtx := jsworker.WithApprovedDomains(ctx, domains)
	raw, err := jsworker.Evaluate(execCtx, input, true)
	if err != nil {
		return nil, err
	}
	var reply map[string]any
	if json.Unmarshal([]byte(raw), &reply) != nil || reply == nil {
		return nil, errors.New("模組回傳格式必須為 JSON 物件")
	}
	if method == "play" {
		if err := pureCorePlayReply(reply, preset.MediaDomains); err != nil {
			return nil, err
		}
	}
	scrubPureCoreReply(reply)
	reply["module"] = id
	reply["version"] = current.Version
	reply["signingConfigured"] = current.SigningConfigured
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
// plan in place. Only the plan crosses to Dart: the raw module URL/headers
// and any decryption key are removed, never forwarded to the player.
func pureCorePlayReply(reply map[string]any, mediaDomains []string) error {
	if code, _ := reply["error"].(string); code != "" {
		if pureCoreErrorCodePattern.MatchString(code) {
			return fmt.Errorf("播放解析失敗（%s）", code)
		}
		return errors.New("播放解析失敗")
	}
	plan, err := buildVerifiedPlaybackPlan(reply, mediaDomains)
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

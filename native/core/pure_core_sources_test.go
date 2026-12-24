package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useFakeBuiltinSigning swaps the host builtin signing config for synthetic
// values so tests never assert on (or write) real signing material.
func useFakeBuiltinSigning(t *testing.T) localSigningConfig {
	t.Helper()
	fake := localSigningConfig{
		ID:       base64.StdEncoding.EncodeToString([]byte("123456789")),
		Material: base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	previous := builtinHongguoSigningConfig
	builtinHongguoSigningConfig = fake
	t.Cleanup(func() { builtinHongguoSigningConfig = previous })
	return fake
}

func TestPureCoreFirstLaunchImportAndDefaultEnable(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	status := importPureCorePresets(root)
	modules, _ := status["modules"].([]any)
	if len(modules) != 5 {
		t.Fatalf("modules = %v", status)
	}
	entry, _ := modules[0].(map[string]any)
	if entry["enabled"] != true || entry["origin"] != "bundled-preset" {
		t.Fatalf("entry = %v", entry)
	}
	// Signing is supplied by the host out of the box: no local
	// .signing/hongguo.json exists in this root.
	if entry["signingConfigured"] != true || entry["signingSource"] != "builtin" {
		t.Fatalf("signing must be host-supplied builtin: %v", entry)
	}
	if entry["trusted"] != true {
		t.Fatalf("builtin-injected install must be trusted: %v", entry)
	}
	body, err := os.ReadFile(filepath.Join(root, "pure_core", "sources", "hongguo.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "__THL_HONGGUO_SIGNING_") {
		t.Fatal("placeholder must be substituted by the host builtin config")
	}
	info, err := os.Stat(filepath.Join(root, "pure_core", "sources", "hongguo.js"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("signing-injected script perm = %v", info.Mode().Perm())
	}
	// Hongguo cannot be disabled: disable is a no-op reporting enabled.
	result, err := setPureCoreModuleEnabled(root, "hongguo", false)
	if err != nil {
		t.Fatal(err)
	}
	if result["enabled"] != true {
		t.Fatalf("disable must report enabled:true: %v", result)
	}
	status = importPureCorePresets(root)
	entry, _ = status["modules"].([]any)[0].(map[string]any)
	if entry["enabled"] != true {
		t.Fatalf("hongguo must stay enabled: %v", entry)
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err != nil {
		t.Fatalf("hongguo must execute after disable attempt: %v", err)
	}
	// A legacy Enabled:false state migrates back to true and is written back.
	dir := pureCoreSourcesDir(root)
	state := readPureCoreState(dir)
	state.Modules["hongguo"].Enabled = false
	stateBody, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), stateBody, 0600); err != nil {
		t.Fatal(err)
	}
	entry, _ = importPureCorePresets(root)["modules"].([]any)[0].(map[string]any)
	if entry["enabled"] != true {
		t.Fatalf("legacy disable must migrate to enabled: %v", entry)
	}
	if !readPureCoreState(dir).Modules["hongguo"].Enabled {
		t.Fatal("migrated enabled state must be written back")
	}
}

func TestPureCoreVersionAndConflictRules(t *testing.T) {
	if compareModuleVersions("1.1.0-dev.23", "1.1.0") != -1 ||
		compareModuleVersions("1.2.0", "1.1.9") != 1 ||
		compareModuleVersions("1.1.0", "1.1.0") != 0 {
		t.Fatal("version comparison broken")
	}
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	dir := pureCoreSourcesDir(root)
	// Same version, damaged actual file: auto-repair re-imports the exact
	// bundled preset instead of bricking the source until reinstall.
	// The damaged bytes are never executed.
	scriptPath := filepath.Join(dir, "hongguo.js")
	original, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, append(original, []byte("\n// damaged\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	status := importPureCorePresets(root)
	entry, _ := status["modules"].([]any)[0].(map[string]any)
	if entry["repaired"] != true || entry["repairReason"] != "digest-mismatch" ||
		entry["origin"] != "bundled-preset-repaired" || entry["enabled"] != true ||
		entry["repairCount"] != 1 || entry["trusted"] != true {
		t.Fatalf("repair entry = %v", entry)
	}
	restored, err := os.ReadFile(scriptPath)
	if err != nil || string(restored) != string(original) {
		t.Fatalf("repaired file must equal the bundled install: %v", err)
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err != nil {
		t.Fatalf("repaired module must execute: %v", err)
	}
	// Strictly newer local version is kept when its digest matches state.
	if err := os.WriteFile(scriptPath, append(original, []byte("\n// newer\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	state := readPureCoreState(dir)
	actualSHA, _, _ := pureCoreFileSHA256(scriptPath)
	state.Modules["hongguo"].Version = "9.9.9"
	state.Modules["hongguo"].InstalledSHA256 = actualSHA
	state.Modules["hongguo"].Conflict = false
	body, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	status = importPureCorePresets(root)
	entry, _ = status["modules"].([]any)[0].(map[string]any)
	if entry["origin"] != "local-newer" || entry["version"] != "9.9.9" {
		t.Fatalf("newer entry = %v", entry)
	}
}

func TestPureCoreLocalSigningInjection(t *testing.T) {
	fake := useFakeBuiltinSigning(t)
	root := t.TempDir()
	dir := pureCoreSourcesDir(root)
	if err := os.MkdirAll(filepath.Join(dir, ".signing"), 0700); err != nil {
		t.Fatal(err)
	}
	localMaterial := make([]byte, 32)
	for i := range localMaterial {
		localMaterial[i] = byte(i + 1)
	}
	cfg := localSigningConfig{
		ID:       base64.StdEncoding.EncodeToString([]byte("987654321")),
		Material: base64.StdEncoding.EncodeToString(localMaterial),
	}
	body, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(dir, ".signing", "hongguo.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	status := importPureCorePresets(root)
	entry, _ := status["modules"].([]any)[0].(map[string]any)
	if entry["signingConfigured"] != true || entry["signingSource"] != "local" {
		t.Fatalf("local signing must win over builtin: %v", entry)
	}
	script, err := os.ReadFile(filepath.Join(dir, "hongguo.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(script), "__THL_HONGGUO_SIGNING_") {
		t.Fatal("placeholder must be substituted in the local copy only")
	}
	if !strings.Contains(string(script), cfg.ID) ||
		strings.Contains(string(script), fake.ID) {
		t.Fatal("local signing values must be injected, not the builtin ones")
	}
	info, err := os.Stat(filepath.Join(dir, "hongguo.js"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("injected script perm = %v", info.Mode().Perm())
	}
}

func TestPureCoreInvokeMeta(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	meta, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil)
	if err != nil {
		t.Fatal(err)
	}
	if meta["id"] != "hongguo" || meta["version"] != "1.1.0-dev.23" {
		t.Fatalf("meta = %v", meta)
	}
	if meta["signingConfigured"] != true || meta["signingSource"] != "builtin" {
		t.Fatalf("invoke reply must report builtin signing: %v", meta)
	}
}

func TestPureCoreCRLFCheckoutAndDamagedInstallRepair(t *testing.T) {
	// A CRLF-mangled embedded script is accepted only when its normalized
	// bytes match the pinned digest exactly.
	lf := "line1\nline2\n"
	preset := pureCorePreset{script: strings.ReplaceAll(lf, "\n", "\r\n"),
		SHA256: sha256Hex([]byte(lf))}
	if script, ok := verifiedBundledScript(preset); !ok || script != lf {
		t.Fatalf("CRLF embedded script not normalized: %q %v", script, ok)
	}
	preset.script = "line1\r\ntampered\r\n"
	if _, ok := verifiedBundledScript(preset); ok {
		t.Fatal("tampered CRLF script must fail integrity")
	}

	// An install damaged by the CRLF bug (mangled copy, conflict flag,
	// disabled) is re-imported and restored to default-enabled on upgrade,
	// without the user deleting anything by hand.
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	dir := pureCoreSourcesDir(root)
	scriptPath := filepath.Join(dir, "hongguo.js")
	original, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	mangled := strings.ReplaceAll(string(original), "\n", "\r\n")
	if err := os.WriteFile(scriptPath, []byte(mangled), 0644); err != nil {
		t.Fatal(err)
	}
	state := readPureCoreState(dir)
	state.Modules["hongguo"].Enabled = false
	state.Modules["hongguo"].Conflict = true
	body, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	status := importPureCorePresets(root)
	entry, _ := status["modules"].([]any)[0].(map[string]any)
	if entry["enabled"] != true || entry["origin"] != "bundled-preset-repaired" ||
		entry["conflict"] == true || entry["error"] != nil {
		t.Fatalf("repair entry = %v", entry)
	}
	if entry["name"] != "紅果" {
		t.Fatalf("module must carry the Hongguo name: %v", entry)
	}
	repaired, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	// The repaired install is the pinned preset with host signing injected:
	// no placeholder remains and the file is private.
	if strings.Contains(string(repaired), "__THL_HONGGUO_SIGNING_") ||
		entry["signingConfigured"] != true || entry["signingSource"] != "builtin" {
		t.Fatalf("repaired install must carry builtin signing: %v", entry)
	}
	if info, err := os.Stat(scriptPath); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("repaired script perm = %v %v", info, err)
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err != nil {
		t.Fatalf("repaired module must execute: %v", err)
	}
	// Hongguo still cannot be disabled after repair.
	if _, err := setPureCoreModuleEnabled(root, "hongguo", false); err != nil {
		t.Fatal(err)
	}
	entry, _ = importPureCorePresets(root)["modules"].([]any)[0].(map[string]any)
	if entry["enabled"] != true {
		t.Fatalf("disable after repair must be a no-op: %v", entry)
	}
}

func TestGuestDeviceSessionBridge(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	dir := pureCoreSourcesDir(root)
	if loadGuestDeviceSession(dir, sourceHongguo) != "" {
		t.Fatal("session should start empty")
	}
	saveGuestDeviceSession(dir, sourceHongguo, `{"iid":"bad","device_id":"12345678902"}`)
	if loadGuestDeviceSession(dir, sourceHongguo) != "" {
		t.Fatal("invalid device must not persist")
	}
	saveGuestDeviceSession(dir, sourceHongguo,
		`{"iid":"12345678901","device_id":"12345678902","cdid":"abc","nested":{"x":1}}`)
	loaded := loadGuestDeviceSession(dir, sourceHongguo)
	if !strings.Contains(loaded, "12345678901") || strings.Contains(loaded, "nested") {
		t.Fatalf("unexpected stored session %s", loaded)
	}
	info, err := os.Stat(guestDeviceSessionPath(dir, sourceHongguo))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("session file must be 0600: %v %v", info, err)
	}
	status := importPureCorePresets(root)
	modules, _ := status["modules"].([]any)
	entry, _ := modules[0].(map[string]any)
	if entry["trusted"] != true || entry["guestSessionPresent"] != true {
		t.Fatalf("status bridge fields wrong: %v", entry)
	}
	if entry["accountSupported"] != false {
		t.Fatalf("bundled preset has no account exports: %v", entry)
	}
	clearGuestDeviceSession(dir, sourceHongguo)
	if loadGuestDeviceSession(dir, sourceHongguo) != "" {
		t.Fatal("session should clear")
	}
}

func TestPureCoreAccountGateAndFeedNetwork(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	// The bundled 1.1.0-dev.23 preset exports no account interface: the
	// bridge must fail formally instead of fabricating an account flow.
	if _, err := invokePureCoreModule(context.Background(), root, sourceHongguo,
		"accountParse", []any{"profile", "{}"}); err == nil ||
		!strings.Contains(err.Error(), "不支援帳號介面") {
		t.Fatalf("expected account-unsupported error, got %v", err)
	}
	// Feed is a network method now: with host builtin signing it reaches
	// the module (and fails on the network here) instead of being rejected
	// as offline-only or unconfigured.
	if _, err := invokePureCoreModule(context.Background(), root, sourceHongguo,
		"feed", []any{1, ""}); err == nil ||
		strings.Contains(err.Error(), "離線") {
		t.Fatalf("feed must reach the module and fail closed, got %v", err)
	}
}

// Danmaku was removed from D-TV in an earlier version; the host must
// never invoke the JS danmaku() interface again.
func TestPureCoreDanmakuInvokeRejected(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "danmaku", []any{"hongguo:1:2", 0, 60000}); err == nil {
		t.Fatal("danmaku invoke must be rejected")
	}
	for _, preset := range pureCorePresets() {
		for _, feature := range preset.Features {
			if feature == "danmaku" {
				t.Fatal("preset features must not advertise danmaku")
			}
		}
	}
}

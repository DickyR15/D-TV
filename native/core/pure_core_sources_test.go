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

func TestPureCoreFirstLaunchImportAndDefaultEnable(t *testing.T) {
	root := t.TempDir()
	status := importPureCorePresets(root)
	modules, _ := status["modules"].([]any)
	if len(modules) != 1 {
		t.Fatalf("modules = %v", status)
	}
	entry, _ := modules[0].(map[string]any)
	if entry["enabled"] != true || entry["origin"] != "bundled-preset" {
		t.Fatalf("entry = %v", entry)
	}
	if entry["signingConfigured"] != false {
		t.Fatalf("signing must default to placeholder: %v", entry)
	}
	body, err := os.ReadFile(filepath.Join(root, "pure_core", "sources", "hongguo.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "__THL_HONGGUO_SIGNING_ID__") {
		t.Fatal("bundled script must keep signing placeholder")
	}
	// Second launch is idempotent and preserves a user disable.
	if _, err := setPureCoreModuleEnabled(root, "hongguo", false); err != nil {
		t.Fatal(err)
	}
	status = importPureCorePresets(root)
	entry, _ = status["modules"].([]any)[0].(map[string]any)
	if entry["enabled"] != false {
		t.Fatalf("disable not preserved: %v", entry)
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err == nil {
		t.Fatal("disabled module must not execute")
	}
}

func TestPureCoreVersionAndConflictRules(t *testing.T) {
	if compareModuleVersions("1.1.0-dev.23", "1.1.0") != -1 ||
		compareModuleVersions("1.2.0", "1.1.9") != 1 ||
		compareModuleVersions("1.1.0", "1.1.0") != 0 {
		t.Fatal("version comparison broken")
	}
	root := t.TempDir()
	importPureCorePresets(root)
	dir := pureCoreSourcesDir(root)
	// Same version, tampered actual file: keep it, flag conflict, and refuse
	// execution. Conflict detection compares the actual file digest, so
	// editing only state cannot bless or condemn a script.
	scriptPath := filepath.Join(dir, "hongguo.js")
	original, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, append(original, []byte("\n// tampered\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	status := importPureCorePresets(root)
	entry, _ := status["modules"].([]any)[0].(map[string]any)
	if entry["conflict"] != true || entry["origin"] != "local-conflict-kept" {
		t.Fatalf("conflict entry = %v", entry)
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err == nil {
		t.Fatal("conflicting module must not execute")
	}
	// Strictly newer local version is kept when its digest matches state.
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
	root := t.TempDir()
	dir := pureCoreSourcesDir(root)
	if err := os.MkdirAll(filepath.Join(dir, ".signing"), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := localSigningConfig{
		ID:       base64.StdEncoding.EncodeToString([]byte("123456789")),
		Material: base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	body, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(dir, ".signing", "hongguo.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	status := importPureCorePresets(root)
	entry, _ := status["modules"].([]any)[0].(map[string]any)
	if entry["signingConfigured"] != true {
		t.Fatalf("entry = %v", entry)
	}
	script, err := os.ReadFile(filepath.Join(dir, "hongguo.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(script), "__THL_HONGGUO_SIGNING_") {
		t.Fatal("placeholder must be substituted in the local copy only")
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
	root := t.TempDir()
	importPureCorePresets(root)
	meta, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil)
	if err != nil {
		t.Fatal(err)
	}
	if meta["id"] != "hongguo" || meta["version"] != "1.1.0-dev.23" {
		t.Fatalf("meta = %v", meta)
	}
	if meta["signingConfigured"] != false {
		t.Fatalf("placeholder module must report unconfigured signing: %v", meta)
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
	if sha256Hex(repaired) != hongguoPresetSHA256 {
		t.Fatal("repaired install must match the pinned digest")
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err != nil {
		t.Fatalf("repaired module must execute: %v", err)
	}
	// A later intentional disable is still preserved.
	if _, err := setPureCoreModuleEnabled(root, "hongguo", false); err != nil {
		t.Fatal(err)
	}
	entry, _ = importPureCorePresets(root)["modules"].([]any)[0].(map[string]any)
	if entry["enabled"] != false {
		t.Fatalf("intentional disable after repair not preserved: %v", entry)
	}
}

func TestGuestDeviceSessionBridge(t *testing.T) {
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
	root := t.TempDir()
	importPureCorePresets(root)
	// The bundled 1.1.0-dev.23 preset exports no account interface: the
	// bridge must fail formally instead of fabricating an account flow.
	if _, err := invokePureCoreModule(context.Background(), root, sourceHongguo,
		"accountParse", []any{"profile", "{}"}); err == nil ||
		!strings.Contains(err.Error(), "不支援帳號介面") {
		t.Fatalf("expected account-unsupported error, got %v", err)
	}
	// Feed is a network method now: without local signing it fails closed
	// inside the module instead of being rejected as offline-only.
	if _, err := invokePureCoreModule(context.Background(), root, sourceHongguo,
		"feed", []any{1, ""}); err == nil ||
		strings.Contains(err.Error(), "離線") {
		t.Fatalf("feed must reach the module and fail closed, got %v", err)
	}
}

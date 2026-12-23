package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func pureCoreEntryByID(t *testing.T, status map[string]any, id string) map[string]any {
	t.Helper()
	modules, _ := status["modules"].([]any)
	for _, raw := range modules {
		entry, _ := raw.(map[string]any)
		if entry["id"] == id {
			return entry
		}
	}
	t.Fatalf("module %s missing from %v", id, status)
	return nil
}

// Auto-repair covers every bundled preset: a corrupted or deleted
// installed file is re-imported from the exact bundled preset, a corrupt
// guest session is cleared for re-registration, and user data outside
// pure_core/sources is untouched.
func TestPureCoreAutoRepairAllPresets(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	dir := pureCoreSourcesDir(root)

	// Sentinels standing in for favorites/history/settings.
	sentinel := filepath.Join(root, "favorites.json")
	if err := os.WriteFile(sentinel, []byte(`{"keep":true}`), 0600); err != nil {
		t.Fatal(err)
	}

	// Corrupt every installed module file.
	for _, preset := range pureCorePresets() {
		path := filepath.Join(dir, preset.ID+".js")
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(body, []byte("\n// damaged\n")...), 0644); err != nil {
			t.Fatal(err)
		}
	}
	status := importPureCorePresets(root)
	for _, preset := range pureCorePresets() {
		entry := pureCoreEntryByID(t, status, preset.ID)
		if entry["repaired"] != true || entry["repairReason"] != "digest-mismatch" ||
			entry["origin"] != "bundled-preset-repaired" || entry["trusted"] != true ||
			entry["repairCount"] != 1 || entry["error"] != nil {
			t.Fatalf("%s repair entry = %v", preset.ID, entry)
		}
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err != nil {
		t.Fatalf("repaired hongguo must execute: %v", err)
	}
	if _, err := invokePureCoreModule(context.Background(), root, sourceKKYS, "categories", nil); err != nil {
		t.Fatalf("repaired kkys must execute: %v", err)
	}

	// Deleted and emptied files repair as missing/damaged, count grows.
	if err := os.Remove(filepath.Join(dir, "hongguo.js")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, sourceFourKVM+".js"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	status = importPureCorePresets(root)
	if entry := pureCoreEntryByID(t, status, "hongguo"); entry["repaired"] != true ||
		entry["repairReason"] != "missing-file" || entry["repairCount"] != 2 {
		t.Fatalf("missing-file entry = %v", entry)
	}
	if entry := pureCoreEntryByID(t, status, sourceFourKVM); entry["repaired"] != true ||
		entry["repairReason"] != "damaged-file" {
		t.Fatalf("damaged-file entry = %v", entry)
	}

	// Corrupt guest session is cleared so the module re-registers.
	sessionPath := guestDeviceSessionPath(dir, sourceHongguo)
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte("{truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	status = importPureCorePresets(root)
	entry := pureCoreEntryByID(t, status, "hongguo")
	if entry["sessionRepaired"] != true || entry["guestSessionPresent"] != false {
		t.Fatalf("session repair entry = %v", entry)
	}
	if _, err := os.Stat(sessionPath); !os.IsNotExist(err) {
		t.Fatalf("corrupt session must be removed: %v", err)
	}
	// A valid session is left alone.
	saveGuestDeviceSession(dir, sourceHongguo,
		`{"iid":"12345678901","device_id":"12345678902"}`)
	status = importPureCorePresets(root)
	entry = pureCoreEntryByID(t, status, "hongguo")
	if entry["sessionRepaired"] == true || entry["guestSessionPresent"] != true {
		t.Fatalf("valid session must survive: %v", entry)
	}

	// Corrupt state.json re-imports presets instead of bricking.
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	status = importPureCorePresets(root)
	entry = pureCoreEntryByID(t, status, "hongguo")
	if entry["repaired"] != true || entry["repairReason"] != "state-corrupt" ||
		entry["trusted"] != true || entry["error"] != nil {
		t.Fatalf("state-corrupt entry = %v", entry)
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err != nil {
		t.Fatalf("hongguo must execute after state repair: %v", err)
	}

	body, err := os.ReadFile(sentinel)
	if err != nil || string(body) != `{"keep":true}` {
		t.Fatalf("user data must be untouched: %s %v", body, err)
	}
}

// A stale guest session retries exactly once, including play, so a bad
// session cannot fail every title until reinstall.
func TestPureCoreSessionRetryIncludesPlay(t *testing.T) {
	if !pureCoreRetryWithoutSession("play") {
		t.Fatal("play must retry once without the stale session")
	}
	if pureCoreRetryWithoutSession("meta") || pureCoreRetryWithoutSession("accountParse") {
		t.Fatal("meta/account must not session-retry")
	}
}

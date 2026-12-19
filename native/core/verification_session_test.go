package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVerificationSessionSaveLoadAndStale(t *testing.T) {
	dir := t.TempDir()
	engine := &nativeEngine{directory: dir}
	if err := engine.saveVerificationSession(sourceSupJav, "cf_clearance=abc123; other=1", "UA-Test"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "verification", "supjav.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("session file perm = %o, want 600", info.Mode().Perm())
	}
	session, ok := engine.loadVerificationSession(sourceSupJav)
	if !ok || session.UserAgent != "UA-Test" || session.stale() {
		t.Fatalf("loaded session = %+v ok=%v", session, ok)
	}
	session.VerifiedAt = time.Now().Add(-31 * time.Minute)
	if !session.stale() {
		t.Fatal("31-minute-old session must be stale")
	}
}

func TestVerificationSessionRejectsInvalid(t *testing.T) {
	engine := &nativeEngine{directory: t.TempDir()}
	if err := engine.saveVerificationSession(sourceSupJav, "other=1", "UA"); err == nil {
		t.Fatal("cookie without cf_clearance must be rejected")
	}
	if err := engine.saveVerificationSession("kkys", "cf_clearance=abc", "UA"); err == nil {
		t.Fatal("non-supjav source must be rejected")
	}
	if _, ok := engine.loadVerificationSession(sourceSupJav); ok {
		t.Fatal("no session should load after rejected saves")
	}
}

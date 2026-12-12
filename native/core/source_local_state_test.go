package core

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLocalPluginStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	state := &localPluginState{path: path}
	if got, err := state.load(); err != nil || got != nil {
		t.Fatal("missing state", err)
	}
	for _, raw := range [][]byte{[]byte(`{"theme":"dark","page":1}`), []byte(`{"theme":"light","page":2}`)} {
		if err := state.save(raw); err != nil {
			t.Fatal(err)
		}
		reopened := &localPluginState{path: path}
		got, err := reopened.load()
		if err != nil || !bytes.Equal(raw, got) {
			t.Fatal("round trip failed", err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal("invalid file permissions")
		}
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".plugin-state-*"))
	if err != nil || len(matches) != 0 {
		t.Fatal("temporary file left behind", err)
	}
}

func TestLocalPluginStateRejectInvalidWithoutOverwriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	state := &localPluginState{path: path}
	original := []byte(`{"page":1}`)
	if err := state.save(original); err != nil {
		t.Fatal(err)
	}
	oversized := append([]byte(`{"value":"`), bytes.Repeat([]byte("x"), localPluginStateMaxBytes)...)
	oversized = append(oversized, []byte(`"}`)...)
	for _, raw := range [][]byte{nil, []byte(`null`), []byte(`[]`), []byte(`{}` + `{}`), []byte{0xff}, oversized} {
		if err := state.save(raw); err == nil {
			t.Fatal("invalid state accepted")
		}
		got, err := state.load()
		if err != nil || !bytes.Equal(got, original) {
			t.Fatal("previous state lost", err)
		}
	}
	if err := os.WriteFile(path, oversized, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.load(); err == nil {
		t.Fatal("oversized on-disk state accepted")
	}
}

func TestLocalPluginStateFileFailures(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{"page":1}`)
	bad := &localPluginState{path: filepath.Join(dir, "missing", "state.json")}
	if err := bad.save(raw); err == nil {
		t.Fatal("missing parent error ignored")
	}
	if err := os.Mkdir(filepath.Join(dir, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	bad.path = filepath.Join(dir, "directory")
	if err := bad.save(raw); err == nil {
		t.Fatal("directory overwrite accepted")
	}
	if _, err := bad.load(); err == nil {
		t.Fatal("directory read accepted")
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "target.json")
		if err := os.WriteFile(target, raw, 0600); err != nil {
			t.Fatal(err)
		}
		bad.path = filepath.Join(dir, "symlink.json")
		if err := os.Symlink(target, bad.path); err != nil {
			t.Fatal(err)
		}
		if err := bad.save(raw); err == nil {
			t.Fatal("symlink write accepted")
		}
		if _, err := bad.load(); err == nil {
			t.Fatal("symlink read accepted")
		}
		bad.path = target
		if err := os.Chmod(target, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := bad.load(); err == nil {
			t.Fatal("insecure permissions accepted")
		}
	}
}

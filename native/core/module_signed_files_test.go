package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestReadSignedModuleFilesFailClosed(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"id":"fixture"}`)
	code := []byte(`exports.categories=()=>[];`)
	payload := append(append(append([]byte(nil), raw...), '\n'), code...)
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, payload)))
	for _, tc := range []struct {
		name      string
		key       ed25519.PublicKey
		signature []byte
		script    []byte
		limit     int64
		ok        bool
	}{
		{"valid", pub, sig, code, 1024, true},
		{"missing key", nil, sig, code, 1024, false},
		{"missing signature", pub, nil, code, 1024, false},
		{"invalid signature", pub, []byte("invalid"), code, 1024, false},
		{"modified script", pub, sig, []byte("changed"), 1024, false},
		{"oversized script", pub, sig, code, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			write := func(name string, b []byte) {
				if err := os.WriteFile(filepath.Join(d, name), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("manifest.json", raw)
			write("main.js", tc.script)
			if tc.signature != nil {
				write("manifest.sig", tc.signature)
			}
			m, s, err := readSignedModuleFiles(d, tc.key, tc.limit)
			if (err == nil) != tc.ok {
				t.Fatalf("expected success=%v, got %v", tc.ok, err)
			}
			if tc.ok && (string(m) != string(raw) || string(s) != string(code)) {
				t.Fatal("verified bytes changed")
			}
			if !tc.ok && (m != nil || s != nil) {
				t.Fatal("unverified bytes returned")
			}
		})
	}
}

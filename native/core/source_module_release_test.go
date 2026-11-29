package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"testing"
)

func TestBundledSourceModuleReleaseSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	script := "function resolveMedia() {}"
	body := []byte(fmt.Sprintf(`{"schema":1,"source":"hongguo","version":2,"sha256":"%x"}`, sha256.Sum256([]byte(script))))
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, body))
	if _, err := verifyBundledSourceModuleRelease(body, sig, pub, "hongguo", 1, script); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct { source string; min int; script string; sig string }{
		{"hongguo",3,script,sig},
		{"duoduo",1,script,sig},
		{"hongguo",1,script+" ",sig},
		{"hongguo",1,script,"invalid"},
	} {
		if _, err := verifyBundledSourceModuleRelease(body,tc.sig,pub,tc.source,tc.min,tc.script); err == nil {
			t.Fatal("invalid module release accepted")
		}
	}
}

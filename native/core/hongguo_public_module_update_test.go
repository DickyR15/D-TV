package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestHongguoOnlineModulePackageRejectsTamperingAndRollback(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil{t.Fatal(err)}
	script:=hongguoPublicModuleV2
	manifest:=fmt.Sprintf(`{"schema":1,"source":"hongguo","version":3,"sha256":"%x"}`,sha256.Sum256([]byte(script)))
	p:=hongguoSignedPublicPackage{Manifest:manifest,Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,[]byte(manifest))),Script:script}
	body,_:=json.Marshal(p)
	got,err:=decodeHongguoSignedPublicPackage(body,pub,3)
	if err!=nil||got.version!=3{t.Fatalf("signed package rejected: %v",err)}
	if _,err:=decodeHongguoSignedPublicPackage(body,pub,4);err==nil{t.Fatal("rollback accepted")}
	p.Script+="\n"
	body,_=json.Marshal(p)
	if _,err:=decodeHongguoSignedPublicPackage(body,pub,3);err==nil{t.Fatal("tampered script accepted")}
}

func TestHongguoPublicModuleCachePath(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, "pure_core", "sources", hongguoOnlineModuleCache)
	if got := hongguoPublicModuleCachePath(root); got != want {
		t.Fatalf("cache path = %q, want %q", got, want)
	}
	// Storage preserves signed envelope bytes and does not create raw JS.
	body := []byte("signed-envelope-storage-test")
	if err := writeHongguoPublicModuleCache(root, body); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(want)
	if err != nil || string(got) != string(body) {
		t.Fatalf("cache bytes changed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(want), "hongguo.js")); !os.IsNotExist(err) {
		t.Fatal("unexpected raw executable source")
	}
}

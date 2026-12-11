package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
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

func TestShouldImportBundledHongguoPublicPackage(t *testing.T) {
	for _, tc := range []struct {
		name string
		active, bundled int
		want bool
	}{
		{"first launch", 0, 3, true},
		{"newer bundled version", 3, 4, true},
		{"same version", 3, 3, false},
		{"newer local version", 4, 3, false},
		{"invalid bundled version", 0, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldImportBundledHongguoPublicPackage(hongguoSignedPublicPackage{version: tc.active}, hongguoSignedPublicPackage{version: tc.bundled}); got != tc.want {
				t.Fatalf("import = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPackagedPublicModuleActivation(t *testing.T) {
	key, err := hex.DecodeString(providerCompatibilityPublicKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	p, err := activatePackagedHongguoPublicModule(context.Background(), ed25519.PublicKey(key))
	if err != nil || p.version != hongguoOnlineModuleMinVersion || p.Script != hongguoPublicModuleV2 {
		t.Fatalf("packaged activation failed: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := activatePackagedHongguoPublicModule(ctx, ed25519.PublicKey(key)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled activation returned %v", err)
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := activatePackagedHongguoPublicModule(context.Background(), other); err == nil {
		t.Fatal("untrusted packaged adapter accepted")
	}
	for _, platform := range []string{"android", "ios"} {
		runner, origin := hongguoActivePublicRunner(platform, p)
		if runner == nil || origin != "signed_packaged_adapter" {
			t.Fatalf("%s did not select the reviewed packaged adapter", platform)
		}
		if err := probeHongguoPublicModuleWithRunner(context.Background(), p, runner); err != nil {
			t.Fatalf("%s contract failed: %v", platform, err)
		}
		changed := p
		changed.Script += "\n"
		if runner, _ := hongguoActivePublicRunner(platform, changed); runner != nil {
			t.Fatal("modified mobile script selected")
		}
		changed = p
		changed.version++
		if runner, _ := hongguoActivePublicRunner(platform, changed); runner != nil {
			t.Fatal("unknown mobile version selected")
		}
	}
	for _, platform := range []string{"windows", "darwin"} {
		if runner, origin := hongguoActivePublicRunner(platform, p); runner == nil || origin != "signed_public_adapter" {
			t.Fatalf("%s isolated runner missing", platform)
		}
	}
	if runner, _ := hongguoActivePublicRunner("linux", p); runner != nil {
		t.Fatal("unsupported platform selected")
	}
}

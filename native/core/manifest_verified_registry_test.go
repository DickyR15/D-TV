package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func signedRegistryFixture(t *testing.T, pub ed25519.PublicKey, priv ed25519.PrivateKey, version, script string) hongguoManifestVerifiedRelease {
	t.Helper()
	manifest := `{"id":"hongguo","version":"` + version + `","runtime":"js","api":1,"adult":false,"name":"fixture"}`
	release := hongguoManifestRelease{Schema: 1, ID: sourceHongguo, API: 1, Version: version, ManifestSHA256: hongguoModuleDigest(manifest), ScriptSHA256: hongguoModuleDigest(script)}
	raw, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(hongguoManifestEnvelope{Release: string(raw), Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw)), Manifest: manifest, Script: script})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := decodeHongguoManifestCloud(body, pub)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.manifest != manifest {
		t.Fatal("signed manifest was not preserved")
	}
	return candidate
}

func TestVerifiedRegistryCloudSelectionSnapshot(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	engine := &nativeEngine{}
	first := signedRegistryFixture(t, pub, priv, "1.0.10", `module.exports.categories=()=>["first"]`)
	second := signedRegistryFixture(t, pub, priv, "1.0.11", `module.exports.categories=()=>["second"]`)
	if err := engine.hongguoManifestCloud.install(first); err != nil {
		t.Fatal(err)
	}
	oldContext := engine.manifestModuleContext(context.Background(), "")
	if err := engine.hongguoManifestCloud.install(second); err != nil {
		t.Fatal(err)
	}
	if err := engine.hongguoManifestCloud.install(first); err == nil {
		t.Fatal("rollback accepted")
	}
	tampered := second
	tampered.manifest += " "
	if err := engine.hongguoManifestCloud.install(tampered); err == nil {
		t.Fatal("modified manifest accepted")
	}
	for _, tc := range []struct {
		ctx  context.Context
		want string
	}{
		{oldContext, `["first"]`},
		{engine.manifestModuleContext(context.Background(), ""), `["second"]`},
	} {
		script, ok := tc.ctx.Value(manifestRankingScriptKey{}).(string)
		if !ok {
			t.Fatal("active script not selected")
		}
		r, err := newManifestV1Runtime(tc.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.load(script); err != nil {
			r.close()
			t.Fatal(err)
		}
		v, err := r.callExport("categories", []byte("[false]"))
		r.close()
		if err != nil || v.String() != tc.want {
			t.Fatalf("unexpected snapshot result: %v", err)
		}
	}
	if _, ok := engine.hongguoManifestCloud.registry.lookup("other"); ok {
		t.Fatal("unexpected source")
	}
}

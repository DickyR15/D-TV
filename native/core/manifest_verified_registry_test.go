package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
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

func TestVerifiedRegistryPersistedTransition(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	reg := &manifestVerifiedRegistry{}
	first := signedRegistryFixture(t, pub, priv, "1.0.10", "module.exports={}")
	second := signedRegistryFixture(t, pub, priv, "1.0.11", "module.exports={}")
	conflict := signedRegistryFixture(t, pub, priv, "1.0.10", "module.exports={different:true}")
	if err := reg.install(first); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("fixture disk failure")
	if err := reg.installPersisted(second, func() error { return failed }); !errors.Is(err, failed) {
		t.Fatal("disk failure not returned", err)
	}
	if active, _ := reg.lookup(sourceHongguo); active.release != first.release {
		t.Fatal("failed persistence changed active module")
	}
	writes := 0
	persist := func() error { writes++; return nil }
	if err := reg.installPersisted(conflict, persist); err == nil {
		t.Fatal("same version conflict accepted")
	}
	if writes != 0 {
		t.Fatal("conflict reached disk writer")
	}
	if err := reg.installPersisted(second, persist); err != nil {
		t.Fatal(err)
	}
	if active, _ := reg.lookup(sourceHongguo); active.release != second.release || writes != 1 {
		t.Fatal("successful persisted transition not installed")
	}
	if err := reg.installPersisted(first, persist); err == nil {
		t.Fatal("rollback accepted")
	}
	if err := reg.installPersisted(second, persist); err != nil {
		t.Fatal(err)
	}
	if writes != 1 {
		t.Fatal("rollback or duplicate reached disk writer")
	}
}

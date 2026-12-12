package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"
)

func TestManifestHostCacheEngineAndRevisionIsolation(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	first := signedRegistryFixture(t, pub, priv, "1.0.10", "module.exports.categories=()=>[]")
	second := signedRegistryFixture(t, pub, priv, "1.0.11", "module.exports.categories=()=>[1]")
	a := &nativeEngine{manifestMetadataCache: newManifestMetadataCache()}
	b := &nativeEngine{manifestMetadataCache: newManifestMetadataCache()}
	for _, engine := range []*nativeEngine{a, b} {
		if err := engine.hongguoManifestCloud.install(first); err != nil {
			t.Fatal(err)
		}
	}
	old := a.manifestModuleContext(context.Background(), "")
	input := []byte("{}")
	binding := manifestMetadataCacheFor(old, first.script, "detailExport", "123", input)
	if binding.cache != a.manifestMetadataCache {
		t.Fatal("selected verified module did not use engine cache")
	}
	if err := binding.seed("fixture"); err != nil {
		t.Fatal(err)
	}
	read := manifestMetadataCacheFor(old, first.script, "detailExport", "123", input)
	if v, ok := read.cache.get(read.scope, time.Now()); !ok || v != "fixture" {
		t.Fatal("same engine and revision missed cache")
	}
	other := manifestMetadataCacheFor(b.manifestModuleContext(context.Background(), ""), first.script, "detailExport", "123", input)
	if _, ok := other.cache.get(other.scope, time.Now()); ok {
		t.Fatal("cross-engine cache hit")
	}
	mismatch := manifestMetadataCacheFor(old, second.script, "detailExport", "123", input)
	if mismatch.cache == a.manifestMetadataCache {
		t.Fatal("unselected script received trusted cache")
	}
	if err := a.hongguoManifestCloud.install(second); err != nil {
		t.Fatal(err)
	}
	next := manifestMetadataCacheFor(a.manifestModuleContext(context.Background(), ""), second.script, "detailExport", "123", input)
	if next.cache != a.manifestMetadataCache || next.scope == binding.scope {
		t.Fatal("updated module cache scope mismatch")
	}
	if _, ok := next.cache.get(next.scope, time.Now()); ok {
		t.Fatal("stale module revision cache hit")
	}
	// A changed detail snapshot for the same series must never inherit the
	// previous episode list, even under an unchanged verified script.
	changed := manifestMetadataCacheFor(old, first.script, "detailExport", "123", []byte("{\"changed\":true}"))
	if changed.cache != binding.cache || changed.scope == binding.scope {
		t.Fatal("changed metadata snapshot scope mismatch")
	}
	if _, ok := changed.cache.get(changed.scope, time.Now()); ok {
		t.Fatal("changed detail snapshot reused stale metadata")
	}
	otherSeries := manifestMetadataCacheFor(old, first.script, "detailExport", "456", input)
	if otherSeries.scope == binding.scope {
		t.Fatal("different series reused metadata scope")
	}
	if _, ok := otherSeries.cache.get(otherSeries.scope, time.Now()); ok {
		t.Fatal("different series reused cached detail")
	}
}

func TestManifestHostPublicResponseContract(t *testing.T) {
	const address = "https://fixture.example.invalid/page"
	calls := 0
	read := &manifestV1PublicRead{address: address, fetch: func(context.Context) (string, error) {
		calls++
		return "fixture", nil
	}}
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := read.broker().install(r); err != nil {
		t.Fatal(err)
	}
	if err := r.load(`module.exports.categories=()=>{const reply=host.fetchText({url:"https://fixture.example.invalid/page"});return [reply.status,reply.body,reply.url,Object.keys(reply.headers).length]}`); err != nil {
		t.Fatal(err)
	}
	raw, err := r.callProviderExport("categories", []byte("[false]"))
	if err != nil || string(raw) != `[200,"fixture","https://fixture.example.invalid/page",0]` {
		t.Fatalf("unexpected HTTP reply: %s, %v", raw, err)
	}
	if _, err := read.get(context.Background()); err != nil || calls != 1 {
		t.Fatal("native read was repeated")
	}
}

func TestManifestHostPublicReadCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	read := &manifestV1PublicRead{fetch: func(context.Context) (string, error) {
		cancel()
		return "late response", nil
	}}
	if value, err := read.get(ctx); !errors.Is(err, context.Canceled) || value != "" {
		t.Fatal("late response accepted")
	}
	if _, err := read.get(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation was not retained")
	}
	if _, err := (&manifestV1PublicRead{}).get(context.Background()); err == nil {
		t.Fatal("missing transport accepted")
	}
}

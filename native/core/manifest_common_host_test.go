package core

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestManifestCommonHostCatalogContext(t *testing.T) {
	id := providerDramaID(sourceHongguo, "123")
	ctx := context.WithValue(context.Background(), libraryKnownKey{}, map[string]bool{id: true, "duoduo:456": true})
	ctx = context.WithValue(ctx, libraryMoreKey{}, true)
	ctx = context.WithValue(ctx, backgroundCatalogKey{}, true)
	ctx = withManifestHostConfig(ctx, Config{MaxPagesPerSort: 900})
	r, err := newManifestV1Runtime(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	script := `module.exports.categories=function(){const c=host.catalogContext();return [c.more,c.background,host.isKnown("hongguo:123"),host.isKnown("hongguo:999"),host.isKnown("duoduo:456"),host.maxPages(),host.retries(),typeof host.fetch,typeof host.finishMedia]}`
	if err := r.load(script); err != nil {
		t.Fatal(err)
	}
	raw, err := r.callProviderExport("categories", []byte("[false]"))
	if err != nil || string(raw) != `[true,true,true,false,false,200,0,"undefined","undefined"]` {
		t.Fatalf("catalog host context mismatch: %s, %v", raw, err)
	}
}

func TestManifestCommonHostSleepCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	r, err := newManifestV1Runtime(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := r.load(`module.exports.categories=()=>{host.sleep(1000);return []}`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.callProviderExport("categories", []byte("[false]")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline, got %v", err)
	}
}

func TestManifestCommonHostDefaultAndSleepBounds(t *testing.T) {
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := r.load(`module.exports.categories=()=>{const c=host.catalogContext();let denied=0;for(const n of [-1,1001]){try{host.sleep(n)}catch(e){denied++}}return [c.more,c.background,host.maxPages(),denied]}`); err != nil {
		t.Fatal(err)
	}
	raw, err := r.callProviderExport("categories", []byte("[false]"))
	if err != nil || string(raw) != `[false,false,50,2]` {
		t.Fatalf("default host mismatch: %s, %v", raw, err)
	}
}

func TestManifestCommonHostProgressBoundedAndLocal(t *testing.T) {
	callbacks := 0
	ctx := context.WithValue(context.Background(), libraryProgressKey{}, libraryProgressFunc(func(string, []Drama, error, bool) {
		callbacks++
	}))
	r, err := newManifestV1Runtime(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := r.load(`module.exports.categories=()=>{host.reportProgress([{id:"unverified"}]);host.reportProgress([1,2,3]);host.reportProgress([]);return []}`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.callProviderExport("categories", []byte("[false]")); err != nil {
		t.Fatal(err)
	}
	if r.progress != (manifestProgressSummary{Reports: 3, Latest: 0, Peak: 3}) || callbacks != 0 {
		t.Fatalf("progress escaped invocation or count mismatch: %+v, %d", r.progress, callbacks)
	}
	for _, bad := range []string{`host.reportProgress({length:1})`, `host.reportProgress(new Array(5001))`, `host.reportProgress(null)`} {
		if _, err := r.vm.RunString(bad); err == nil {
			t.Fatal("invalid progress accepted")
		}
	}
	if _, err := r.vm.RunString(`for(let i=0;i<197;i++)host.reportProgress([])`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.vm.RunString(`host.reportProgress([])`); err == nil {
		t.Fatal("report limit not enforced")
	}
	next, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer next.close()
	if next.progress != (manifestProgressSummary{}) {
		t.Fatal("progress leaked into next VM")
	}
}

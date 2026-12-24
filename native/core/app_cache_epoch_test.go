package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Chen 2026-12-22 cache audit: catalogs.json carried only a
// format version, so rows bound by an older parser survived
// every upgrade. The epoch stamp drops audited sources'
// persisted catalogs exactly once; Jable (device-verified
// normal) and untouched sources keep theirs.
func TestCatalogCacheEpochPurgesAuditedSourcesOnly(t *testing.T) {
	directory := t.TempDir()
	row := func(source, id string) nativeDrama {
		return nativeDrama{
			ID: source + ":" + id, Source: source, SourceID: id,
			Title: "作品" + id, Cover: "https://imgs.example/" + id + ".jpg",
		}
	}
	disk := nativeCatalogDisk{
		Version: 3, // no epoch: written by an older build
		Catalogs: map[string][]nativeDrama{
			"missav":       {row("missav", "a")},
			"missav|new":   {row("missav", "b")},
			"removed-src":  {row("removed-src", "c")},
			"huangju":      {row("huangju", "d")},
			"gimyai|tv":    {row("gimyai", "e")},
			"ppnix":        {row("ppnix", "f")},
			"maple|movie":  {row("maple", "g")},
			"jable":        {row("jable", "h")},
			"jable|latest": {row("jable", "i")},
			"hongguo":      {row("hongguo", "j")},
			"duoduo":       {row("duoduo", "k")},
		},
		States: map[string]nativeCatalogState{
			"missav": {Page: 2}, "jable": {Page: 3}, "hongguo": {Page: 4},
			"removed-src": {Page: 5},
		},
		Categories: map[string][]nativeCategory{
			"missav":      {{ID: "new", Name: "最近更新"}},
			"jable":       {{ID: "latest", Name: "最新影片"}},
			"removed-src": {{ID: "all", Name: "全部"}},
		},
	}
	body, err := json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(directory, "catalogs.json"), body, 0o600,
	); err != nil {
		t.Fatal(err)
	}
	engine := &nativeEngine{directory: directory}
	engine.loadCatalogCache()
	for _, key := range []string{
		"missav", "missav|new", "removed-src", "huangju",
		"gimyai|tv", "ppnix", "maple|movie",
	} {
		if _, found := engine.catalogs[key]; found {
			t.Fatalf("stale-epoch catalog %q survived purge", key)
		}
	}
	for _, key := range []string{"jable", "jable|latest", "hongguo", "duoduo"} {
		if len(engine.catalogs[key]) != 1 {
			t.Fatalf("untouched catalog %q was purged: %+v", key, engine.catalogs)
		}
	}
	if _, found := engine.catalogStates["missav"]; found {
		t.Fatal("stale-epoch state survived purge")
	}
	if engine.catalogStates["jable"].Page != 3 {
		t.Fatal("jable state was purged")
	}
	if _, found := engine.categoryOptions["missav"]; found {
		t.Fatal("stale-epoch category menu survived purge")
	}
	if len(engine.categoryOptions["jable"]) != 1 {
		t.Fatal("jable category menu was purged")
	}
	// A fully removed source keeps no retired identity: its
	// catalog, state and category menu are all dropped on load.
	if _, found := engine.catalogStates["removed-src"]; found {
		t.Fatal("removed-source state survived load")
	}
	if _, found := engine.categoryOptions["removed-src"]; found {
		t.Fatal("removed-source category menu survived load")
	}

	// A current-epoch file keeps everything, audited or not.
	disk.Epoch = nativeCatalogCacheEpoch
	body, err = json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(directory, "catalogs.json"), body, 0o600,
	); err != nil {
		t.Fatal(err)
	}
	engine = &nativeEngine{directory: directory}
	engine.loadCatalogCache()
	if len(engine.catalogs["missav"]) != 1 ||
		len(engine.catalogs["gimyai|tv"]) != 1 {
		t.Fatalf("current-epoch catalogs were purged: %+v", engine.catalogs)
	}
	// Unknown-source caches drop even at the current epoch.
	if _, found := engine.catalogs["removed-src"]; found {
		t.Fatal("current-epoch removed-source catalog survived load")
	}
	if _, found := engine.catalogStates["removed-src"]; found {
		t.Fatal("current-epoch removed-source state survived load")
	}
	if _, found := engine.categoryOptions["removed-src"]; found {
		t.Fatal("current-epoch removed-source category menu survived load")
	}
}

// Remote-listing rule generalized: a MissAV page-1 refresh
// replaces wholesale (no stale splice, no base-aggregate
// merge), and a failed/partial update keeps the last complete
// listing exactly.
func TestRemoteListingRefreshAndFailureNeverSplice(t *testing.T) {
	engine := &nativeEngine{
		directory:     t.TempDir(),
		catalogs:      map[string][]nativeDrama{},
		catalogStates: map[string]nativeCatalogState{},
	}
	row := func(id, cover string) nativeDrama {
		return nativeDrama{
			ID: "missav:" + id, Source: sourceMissAV, SourceID: id,
			Title: "作品" + id, Cover: cover,
		}
	}
	complete := nativeCatalogResult{Page: 1, HasMore: true, Items: []nativeDrama{
		row("a", "https://imgs.example/a.jpg"),
		row("stale", "https://imgs.example/stale.jpg"),
	}}
	if err := engine.saveCatalogCache("missav|new", &complete); err != nil {
		t.Fatal(err)
	}
	failed := nativeCatalogResult{
		Page: 1, Warning: "目錄讀取失敗",
		Items: []nativeDrama{row("partial", "https://imgs.example/p.jpg")},
	}
	if err := engine.saveCatalogCache("missav|new", &failed); err != nil {
		t.Fatal(err)
	}
	if len(failed.Items) != 2 || failed.Items[1].ID != "missav:stale" ||
		!failed.HasMore || failed.Fresh {
		t.Fatalf("failed update spliced/discarded last listing: %+v", failed)
	}
	fresh := nativeCatalogResult{Page: 1, Items: []nativeDrama{
		row("a", "https://imgs.example/a2.jpg"),
	}}
	if err := engine.saveCatalogCache("missav|new", &fresh); err != nil {
		t.Fatal(err)
	}
	if len(fresh.Items) != 1 || fresh.Items[0].Cover != "https://imgs.example/a2.jpg" {
		t.Fatalf("page-1 refresh spliced stale rows: %+v", fresh.Items)
	}
	if len(engine.catalogs["missav"]) != 0 {
		t.Fatalf("chip rows merged into base aggregate: %+v", engine.catalogs["missav"])
	}
}

// Shared primary artwork across distinct adult works is
// rejected for every card (not just XMOREX); Jable rows are
// untouched.
func TestBindNativeCoversRejectsSharedAdultArtwork(t *testing.T) {
	items := []nativeDrama{
		{ID: "rou:a", Source: sourceRou, Title: "A",
			Cover:           "https://imgs.example/ad.jpg",
			CoverCandidates: []string{"https://imgs.example/a.jpg"}},
		{ID: "rou:b", Source: sourceRou, Title: "B",
			Cover: "https://imgs.example/ad.jpg"},
		{ID: "jable:c", Source: sourceJable, Title: "C",
			Cover: "https://imgs.example/ad.jpg"},
		{ID: "jable:d", Source: sourceJable, Title: "D",
			Cover: "https://imgs.example/ad.jpg"},
	}
	bindNativeCovers(items)
	if items[0].Cover != "https://imgs.example/a.jpg" {
		t.Fatalf("shared artwork not rejected/promoted: %+v", items[0])
	}
	if items[1].Cover != "" {
		t.Fatalf("shared artwork kept as poster: %+v", items[1])
	}
	if items[2].Cover != "https://imgs.example/ad.jpg" ||
		items[3].Cover != "https://imgs.example/ad.jpg" {
		t.Fatalf("jable rows must be untouched: %+v", items[2:])
	}
}

// Fresh cover is authoritative for adult sources in merges;
// Jable and general sources keep the refill behavior.
func TestMergeNativeDramaAdultCoverAuthoritative(t *testing.T) {
	previous := nativeDrama{
		ID: "missav:a", Source: sourceMissAV, Title: "A",
		Cover: "https://imgs.example/old.jpg",
	}
	fresh := nativeDrama{ID: "missav:a", Source: sourceMissAV, Title: "A"}
	if merged := mergeNativeDrama(previous, fresh); merged.Cover != "" ||
		len(merged.CoverCandidates) != 0 {
		t.Fatalf("stale missav poster resurrected: %+v", merged)
	}
	previous = nativeDrama{
		ID: "jable:a", Source: sourceJable, Title: "A",
		Cover: "https://imgs.example/old.jpg",
	}
	fresh = nativeDrama{ID: "jable:a", Source: sourceJable, Title: "A"}
	if merged := mergeNativeDrama(previous, fresh); merged.Cover !=
		"https://imgs.example/old.jpg" {
		t.Fatalf("jable refill behavior changed: %+v", merged)
	}
}

// Cover image files of audited sources are epoch-keyed; the
// Jable key is byte-identical to the pre-audit digest.
func TestCoverCacheDigestEpochAndJableUnchanged(t *testing.T) {
	legacy := sha256.Sum256([]byte("jable\x00https://imgs.example/a.jpg\x00https://jable.example/"))
	if got := nativeCoverCacheDigest(
		"jable", "https://imgs.example/a.jpg", "https://jable.example/",
	); got != hex.EncodeToString(legacy[:]) {
		t.Fatalf("jable cover key changed: %s", got)
	}
	legacyMissAV := sha256.Sum256([]byte("missav\x00https://imgs.example/a.jpg\x00https://missav.example/"))
	if got := nativeCoverCacheDigest(
		"missav", "https://imgs.example/a.jpg", "https://missav.example/",
	); got == hex.EncodeToString(legacyMissAV[:]) {
		t.Fatal("missav cover key must advance with the epoch")
	}
}

// Repair addresses from a pre-epoch file drop for audited
// sources; Jable and general records restore as before.
func TestCoverRepairsEpochPurge(t *testing.T) {
	directory := t.TempDir()
	retryAt := time.Now().Add(time.Hour)
	records := map[string]nativeCoverRepairRecord{
		"gimyai:a":  {ProviderAddress: "https://imgs.example/a.jpg", RetryAt: retryAt},
		"jable:b":   {ProviderAddress: "https://imgs.example/b.jpg", RetryAt: retryAt},
		"duoduo:c":  {ProviderAddress: "https://imgs.example/c.jpg", RetryAt: retryAt},
		"missav:d":  {ProviderAddress: "https://imgs.example/d.jpg", RetryAt: retryAt},
		"huangju:e": {ProviderAddress: "https://imgs.example/e.jpg", RetryAt: retryAt},
	}
	body, err := json.Marshal(records) // legacy bare-map format
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(directory, nativeCoverRepairCacheFile), body, 0o600,
	); err != nil {
		t.Fatal(err)
	}
	cache := &nativeCoverCache{
		directory: directory,
		repairs:   map[string]*nativeCoverRepair{},
	}
	cache.loadCoverRepairs()
	for _, id := range []string{"gimyai:a", "missav:d", "huangju:e"} {
		if _, found := cache.repairs[id]; found {
			t.Fatalf("pre-epoch repair %q restored", id)
		}
	}
	for _, id := range []string{"jable:b", "duoduo:c"} {
		if _, found := cache.repairs[id]; !found {
			t.Fatalf("untouched repair %q was purged", id)
		}
	}
	if !strings.Contains(string(body), "gimyai:a") {
		t.Fatal("fixture sanity")
	}
}

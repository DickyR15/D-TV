package core

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestPresetsBundledIntegrity(t *testing.T) {
	presets := pureCorePresets()
	if len(presets) != 3 {
		t.Fatalf("expected 3 presets, got %d", len(presets))
	}
	for _, preset := range presets {
		if _, ok := verifiedBundledScript(preset); !ok {
			t.Fatalf("preset %s integrity check failed", preset.ID)
		}
		if !preset.DefaultEnabled {
			t.Fatalf("preset %s must be default enabled", preset.ID)
		}
	}
	for _, id := range []string{sourceKKYS, sourceFourKVM} {
		preset, ok := pureCorePresetByID(id)
		if !ok || preset.Kind != "manifest" || len(preset.Categories) == 0 {
			t.Fatalf("manifest preset %s incomplete", id)
		}
		if !validManifestCategory(id, "") || !validManifestCategory(id, preset.Categories[0].ID) {
			t.Fatalf("manifest category validation failed for %s", id)
		}
		if validManifestCategory(id, "no-such-category") {
			t.Fatalf("manifest category validation accepted junk for %s", id)
		}
	}
	// The bundled fourkvm copy carries only the placeholder.
	if !strings.Contains(fourkvmPresetScript, fourkvmSigningPlaceholder) {
		t.Fatal("fourkvm preset must carry the signing placeholder")
	}
}

func TestManifestPresetImportForceEnabled(t *testing.T) {
	root := t.TempDir()
	status := importPureCorePresets(root)
	modules, _ := status["modules"].([]any)
	if len(modules) != 3 {
		t.Fatalf("expected 3 modules, got %v", status)
	}
	for _, raw := range modules {
		entry, _ := raw.(map[string]any)
		if entry["enabled"] != true || entry["trusted"] != true {
			t.Fatalf("module not enabled/trusted: %v", entry)
		}
		if _, err := os.Stat(filepath.Join(root, "pure_core", "sources",
			entry["id"].(string)+".js")); err != nil {
			t.Fatalf("module file missing: %v", err)
		}
	}
	// Disable is a no-op for bundled sources (no management UI).
	result, err := pureCoreSetEnabledCommand(root, sourceKKYS, "disable")
	if err != nil || result["enabled"] != true {
		t.Fatalf("disable must be a no-op: %v %v", result, err)
	}
}

func TestFourkvmSigningFailClosedAndInjection(t *testing.T) {
	root := t.TempDir()
	importPureCorePresets(root)
	// Without staged/local material the placeholder stays and signing is
	// reported unconfigured; catalog-side exports still run offline. CI
	// builds with private staging carry material, so accept that state
	// too instead of assuming the committed empty default.
	downloader := &Downloader{cfg: Config{dataDir: root}}
	reply, err := downloader.invokeManifestPreset(context.Background(),
		sourceFourKVM, "categories", []any{})
	if err != nil {
		t.Fatal(err)
	}
	if fourkvmStagedSigningMaterial == "" {
		if reply["signingConfigured"] != false {
			t.Fatalf("signing must fail closed without material: %v", reply)
		}
	} else if reply["signingConfigured"] != true || reply["signingSource"] != "builtin" {
		t.Fatalf("staged signing material must report builtin: %v", reply)
	}
	rows, _ := reply["items"].([]any)
	if len(rows) != 5 {
		t.Fatalf("expected 5 fourkvm categories, got %v", reply)
	}

	// Synthetic local override injects and reports local source.
	dir := filepath.Join(root, "pure_core", "sources", ".signing")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	material := base64.StdEncoding.EncodeToString([]byte("synthetic-test-material"))
	body := `{"material":"` + material + `"}`
	if err := os.WriteFile(filepath.Join(dir, "fourkvm.json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	reply, err = downloader.invokeManifestPreset(context.Background(),
		sourceFourKVM, "categories", []any{})
	if err != nil {
		t.Fatal(err)
	}
	if reply["signingConfigured"] != true || reply["signingSource"] != "local" {
		t.Fatalf("local signing override not applied: %v", reply)
	}
	installed, err := os.ReadFile(filepath.Join(root, "pure_core", "sources", "fourkvm.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(installed), fourkvmSigningPlaceholder) {
		t.Fatal("placeholder must be substituted in the installed copy")
	}
	info, err := os.Stat(filepath.Join(root, "pure_core", "sources", "fourkvm.js"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("signing-injected module must be 0600, got %v", info.Mode().Perm())
	}
}

func TestManifestReplyMapping(t *testing.T) {
	reply := map[string]any{"items": []any{
		map[string]any{"id": "kkys:1", "source": "evil", "sourceId": "1",
			"title": "片名", "cover": "https://vres.jzxjlj.com/a.jpg"},
		map[string]any{"id": "kkys:1", "sourceId": "1", "title": "重複"},
		map[string]any{"title": "無 id"},
	}}
	items := manifestReplyItems(reply, sourceKKYS)
	if len(items) != 1 || items[0].ID != "kkys:1" || items[0].Source != sourceKKYS {
		t.Fatalf("unexpected items: %+v", items)
	}
	media, err := manifestProviderMedia(map[string]any{
		"url": "https://cdn.example.net/v.m3u8", "referer": "https://www.kkys20.com/",
		"variants": []any{
			map[string]any{"url": "https://cdn2.example.net/v.m3u8", "quality": float64(720)},
			map[string]any{"url": "http://cdn.example.net/v.m3u8"},
			map[string]any{"url": "https://127.0.0.1/v.m3u8"},
		},
	}, sourceKKYS)
	if err != nil {
		t.Fatal(err)
	}
	if len(media.Variants) != 1 || media.Variants[0].Quality != 720 {
		t.Fatalf("unexpected variants: %+v", media.Variants)
	}
	if _, err := manifestProviderMedia(map[string]any{
		"url": "https://user:pass@cdn.example.net/v.m3u8",
	}, sourceKKYS); err == nil {
		t.Fatal("credential URL must be rejected")
	}
}

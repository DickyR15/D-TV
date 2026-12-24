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
	if len(presets) != 5 {
		t.Fatalf("expected 5 presets, got %d", len(presets))
	}
	for _, preset := range presets {
		if _, ok := verifiedBundledScript(preset); !ok {
			t.Fatalf("preset %s integrity check failed", preset.ID)
		}
		if !preset.DefaultEnabled {
			t.Fatalf("preset %s must be default enabled", preset.ID)
		}
	}
	for _, id := range []string{sourceKKYS, sourceFourKVM, sourceXYKK, sourceNunuyy} {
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
	if len(modules) != 5 {
		t.Fatalf("expected 5 modules, got %v", status)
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
	// home + 電影/電視劇/動漫; 綜藝 was removed 2026-12-18.
	if len(rows) != 4 {
		t.Fatalf("expected 4 fourkvm categories, got %v", reply)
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

func TestManifestCategoryRemovalAndFilters(t *testing.T) {
	if validManifestCategory(sourceFourKVM, "4") {
		t.Fatal("fourkvm 綜藝 (4) must stay removed")
	}
	for _, id := range []string{"1", "2", "3", ""} {
		if !validManifestCategory(sourceFourKVM, id) {
			t.Fatalf("fourkvm category %q must stay valid", id)
		}
	}
	if !validManifestFilters(sourceKKYS, map[string]string{"sort": "3", "area": "美国"}) {
		t.Fatal("kkys sort/area filters must be accepted")
	}
	if validManifestFilters(sourceKKYS, map[string]string{"areas": "5"}) {
		t.Fatal("fourkvm key must not pass for kkys")
	}
	if validManifestFilters(sourceFourKVM, map[string]string{"sort": "hits|evil"}) {
		t.Fatal("separator in filter value must be rejected")
	}
	if validManifestFilters(sourceHanxiaoquan, map[string]string{"sort": "hits"}) {
		t.Fatal("native sources take no remote filters")
	}
}

func TestFormalManifestError(t *testing.T) {
	cases := map[string]string{
		"KKYS 没有分类":     "可可影視分類無效，請重新整理分類",
		"4k影视没有找到这一部影片": "4K影視找不到這部影片",
		"公開網路請求失敗或不符合宿主限制（DTV_FETCH_TIMEOUT）": "可可影視連線逾時，請稍後重試",
	}
	for input, want := range cases {
		source := sourceKKYS
		if len(input) > 0 && input[0] == '4' {
			source = sourceFourKVM
		}
		if got := formalManifestError(source, errString(input)).Error(); got != want {
			t.Fatalf("formalManifestError(%q) = %q, want %q", input, got, want)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestNormalizeManifestCategory(t *testing.T) {
	cases := []struct{ source, in, want string }{
		{sourceKKYS, "動畫", "動漫"},
		{sourceKKYS, "动画", "動漫"},
		{sourceFourKVM, "動畫", "動漫"},
		{sourceFourKVM, "未分類", ""},
		{sourceFourKVM, "影視", ""},
		{sourceKKYS, "影集", "連續劇"},
		{sourceFourKVM, "影集", "電視劇"},
		{sourceKKYS, "連續劇", "連續劇"},
		{sourceFourKVM, "電視劇", "電視劇"},
	}
	for _, c := range cases {
		if got := normalizeManifestCategory(c.source, c.in); got != c.want {
			t.Fatalf("normalizeManifestCategory(%s, %q) = %q, want %q",
				c.source, c.in, got, c.want)
		}
	}
	// Reply items carry the normalized label into the catalog cache.
	items := manifestReplyItems(map[string]any{"items": []any{
		map[string]any{"sourceId": "1", "title": "甲", "categoryName": "動畫"},
		map[string]any{"sourceId": "2", "title": "乙", "categoryName": "影集"},
	}}, sourceKKYS)
	if len(items) != 2 || items[0].CategoryName != "動漫" ||
		items[1].CategoryName != "連續劇" {
		t.Fatalf("reply categories not normalized: %+v", items)
	}
}

// Without staged material (PR test builds, where CI private
// staging does not run) fourkvm resolveMedia fails formally with
// a signing-not-configured error instead of masking the token
// with the placeholder and reporting a site verification
// failure. The guard runs before any network fetch.
func TestFourkvmResolveMediaPlaceholderFailsFormally(t *testing.T) {
	if fourkvmStagedSigningMaterial != "" {
		t.Skip("staged material present in this build")
	}
	root := t.TempDir()
	importPureCorePresets(root)
	downloader := &Downloader{cfg: Config{dataDir: root}}
	_, err := downloader.invokeManifestPreset(context.Background(),
		sourceFourKVM, "resolveMedia", []any{map[string]any{
			"chapter": map[string]any{
				"id":      "fourkvm:fixture:123_fixturekey",
				"pageUrl": "https://www.4kvm.net/play/fixturekey",
			},
		}})
	if err == nil || !strings.Contains(err.Error(), "播放簽名未設定") {
		t.Fatalf("placeholder resolve error = %v", err)
	}
	if strings.Contains(err.Error(), "站方播放驗證未通過") {
		t.Fatalf("placeholder must not pose as site rejection: %v", err)
	}
}

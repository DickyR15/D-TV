package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSyntheticSigning(t *testing.T, root string) string {
	t.Helper()
	useFakeBuiltinSigning(t)
	dir := pureCoreSourcesDir(root)
	if err := os.MkdirAll(filepath.Join(dir, ".signing"), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := localSigningConfig{
		ID:       base64.StdEncoding.EncodeToString([]byte("123456789")),
		Material: base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	body, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(dir, ".signing", "hongguo.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPureCoreSigningInjectedTamperRepaired(t *testing.T) {
	root := t.TempDir()
	dir := writeSyntheticSigning(t, root)
	status := importPureCorePresets(root)
	entry, _ := status["modules"].([]any)[0].(map[string]any)
	if entry["signingConfigured"] != true || entry["signingSource"] != "local" {
		t.Fatalf("entry = %v", entry)
	}
	// Tampering with the signing-injected install is detected by
	// recomputing the expected bytes; the tampered bytes never execute,
	// the exact bundled preset is re-imported instead.
	scriptPath := filepath.Join(dir, "hongguo.js")
	body, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, append(body, []byte("\n// tampered\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err != nil {
		t.Fatalf("auto-repaired module must execute: %v", err)
	}
	restored, err := os.ReadFile(scriptPath)
	if err != nil || string(restored) != string(body) {
		t.Fatalf("tampered install must be restored to bundled bytes: %v", err)
	}
	status = importPureCorePresets(root)
	entry, _ = status["modules"].([]any)[0].(map[string]any)
	if entry["repairCount"] != 1 || entry["trusted"] != true {
		t.Fatalf("repair must be recorded: %v", entry)
	}
}

func TestPureCoreLocalNewerDigestMismatchRepaired(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	dir := pureCoreSourcesDir(root)
	state := readPureCoreState(dir)
	state.Modules["hongguo"].Version = "9.9.9"
	state.Modules["hongguo"].InstalledSHA256 = strings.Repeat("0", 64)
	body, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	status := importPureCorePresets(root)
	entry, _ := status["modules"].([]any)[0].(map[string]any)
	if entry["origin"] != "bundled-preset-repaired" || entry["repaired"] != true ||
		entry["repairReason"] != "digest-mismatch" {
		t.Fatalf("entry = %v", entry)
	}
	if _, err := invokePureCoreModule(context.Background(), root, "hongguo", "meta", nil); err != nil {
		t.Fatalf("auto-repaired module must execute: %v", err)
	}
}

func TestPureCoreSetEnabledCommandValidation(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	importPureCorePresets(root)
	if _, err := pureCoreSetEnabledCommand(root, "hongguo", "enabel"); err == nil {
		t.Fatal("typo command must error, not disable")
	}
	state := readPureCoreState(pureCoreSourcesDir(root))
	if !state.Modules["hongguo"].Enabled {
		t.Fatal("typo command changed enabled state")
	}
	// Disable is a no-op: Hongguo is always enabled.
	result, err := pureCoreSetEnabledCommand(root, "hongguo", "disable")
	if err != nil {
		t.Fatal(err)
	}
	if result["enabled"] != true ||
		!readPureCoreState(pureCoreSourcesDir(root)).Modules["hongguo"].Enabled {
		t.Fatalf("disable must keep hongguo enabled: %v", result)
	}
	if _, err := pureCoreSetEnabledCommand(root, "hongguo", "enable"); err != nil {
		t.Fatal(err)
	}
}

func TestPureCorePlayReplyScrubsURLAndKey(t *testing.T) {
	reply := map[string]any{
		"parse":         float64(0),
		"url":           "https://media.hongguoduanju.com/video.m3u8?token=synthetic",
		"header":        map[string]any{"Referer": "https://hongguoduanju.com/"},
		"decryptionKey": "00112233445566778899aabbccddeeff",
		"quality":       float64(720),
		"qualities":     []any{float64(1080), float64(720), float64(720)},
		"expiresAt":     float64(1893456000000),
		"nested":        map[string]any{"decryptionKey": "synthetic-nested"},
	}
	if err := pureCorePlayReply(reply, []string{"hongguoduanju.com"}, true); err != nil {
		t.Fatal(err)
	}
	scrubPureCoreReply(reply)
	for _, key := range []string{"url", "header", "headers", "decryptionKey"} {
		if _, present := reply[key]; present {
			t.Fatalf("play reply still contains %q: %v", key, reply)
		}
	}
	plan, ok := reply["playbackPlan"].(verifiedPlaybackPlan)
	if !ok || plan.URL == "" || plan.Quality != 720 ||
		len(plan.Qualities) != 2 || plan.ExpiresAt != 1893456000000 ||
		plan.Headers["Referer"] == "" {
		t.Fatalf("plan = %+v", reply["playbackPlan"])
	}
	nested, _ := reply["nested"].(map[string]any)
	if _, present := nested["decryptionKey"]; present {
		t.Fatal("nested decryptionKey must be scrubbed")
	}
	encoded, _ := json.Marshal(reply)
	if strings.Contains(string(encoded), "synthetic-nested") {
		t.Fatal("nested decryption key leaked into encoded reply")
	}
	// The validated key survives only inside the verified plan.
	if plan.DecryptionKey != "00112233445566778899aabbccddeeff" {
		t.Fatalf("plan decryption key missing: %+v", plan)
	}
	// Untrusted modules may not contribute a key; malformed keys rejected.
	for _, tc := range []struct {
		key     string
		trusted bool
	}{
		{"00112233445566778899aabbccddeeff", false},
		{"synthetic-key", true},
		{"00112233", true},
	} {
		bad := map[string]any{
			"url":           "https://media.hongguoduanju.com/video.mp4",
			"decryptionKey": tc.key,
		}
		if err := pureCorePlayReply(bad, []string{"hongguoduanju.com"}, tc.trusted); err == nil {
			t.Fatalf("key %q trusted=%v must be rejected", tc.key, tc.trusted)
		}
	}
}

func TestBuildVerifiedPlaybackPlanHeadersAndURLGuards(t *testing.T) {
	domains := []string{"hongguoduanju.com"}
	plan, err := buildVerifiedPlaybackPlan(map[string]any{
		"url": "https://media.hongguoduanju.com/video.m3u8",
		"header": map[string]any{
			"Referer":       "https://hongguoduanju.com/",
			"Authorization": "Bearer synthetic",
			"Cookie":        "session=synthetic",
			"X-Custom":      "synthetic",
		},
		"headers": map[string]any{"user-agent": "SyntheticAgent/1.0"},
		"quality": float64(480),
	}, domains, false)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Headers["Referer"] == "" || plan.Headers["User-Agent"] == "" {
		t.Fatalf("allowlisted headers missing: %v", plan.Headers)
	}
	for _, name := range []string{"Authorization", "Cookie", "X-Custom"} {
		if _, present := plan.Headers[name]; present {
			t.Fatalf("header %q must not be forwarded", name)
		}
	}
	for _, rawURL := range []string{
		"https://user:pass@media.hongguoduanju.com/video.m3u8",
		"https://media.hongguoduanju.com/video.m3u8#fragment",
		"http://media.hongguoduanju.com/video.m3u8",
		"https://example.com/video.m3u8",
	} {
		if _, err := buildVerifiedPlaybackPlan(
			map[string]any{"url": rawURL}, domains, false,
		); err == nil {
			t.Fatalf("URL must be rejected: %s", rawURL)
		}
	}
}

func TestHongguoJSNativeGuardAndCoverAlias(t *testing.T) {
	if canonicalProviderSource("hongguo-js") != sourceHongguo {
		t.Fatal("hongguo-js must alias to Hongguo for the cover cache")
	}
	drama := nativeDrama{ID: "hongguo-js:1234567890", Source: "hongguo-js"}
	for _, action := range []string{
		"catalog", "cached", "cachedPreview", "categories", "detail",
		"seasons", "metadata", "followCheck", "preload",
		"prepareHandoff", "enqueueDownloads", "localPlayback",
		"sourceStatus", "sourceJob", "cancelSourceJob",
	} {
		input := nativeInput{Action: action, Source: "hongguo-js", Drama: drama}
		if err := nativeAuthorizeInput(input); err == nil {
			t.Fatalf("hongguo-js identity must be rejected for %s", action)
		}
	}
	if err := nativeAuthorizeInput(nativeInput{
		Action: "cast", Command: "play", Drama: drama,
	}); err == nil {
		t.Fatal("hongguo-js cast must be rejected")
	}
	// Identity hidden only in the drama id is still rejected.
	if err := nativeAuthorizeInput(nativeInput{
		Action: "detail",
		Drama:  nativeDrama{ID: "hongguo-js:1234567890"},
	}); err == nil {
		t.Fatal("hongguo-js drama id must be rejected for detail")
	}
	// Cover actions reuse the native cover cache through the alias.
	for _, action := range []string{"cover", "prepareCover"} {
		if err := nativeAuthorizeInput(nativeInput{
			Action: action, Drama: drama,
		}); err != nil {
			t.Fatalf("%s must be allowed for hongguo-js cover: %v", action, err)
		}
	}
	// The JS module replaced the built-in Hongguo provider for search
	// and playback: native actions for the hongguo identity fail
	// closed, except the detail/seasons stage-switch fallback (Chen
	// 2026-12-25). Category actions carrying a drama
	// identity are not the exact Dart catalog payload and stay rejected;
	// the exact payloads are covered by the phase-16 gate test.
	hongguoDrama := nativeDrama{ID: "hongguo:1234567890", Source: "hongguo"}
	for _, action := range []string{"detail", "seasons"} {
		if err := nativeAuthorizeInput(nativeInput{Action: action, Source: "hongguo", Drama: hongguoDrama}); err != nil {
			t.Fatalf("native hongguo %s fallback must be allowed: %v", action, err)
		}
	}
	for _, action := range []string{
		"catalog", "cached", "cachedPreview", "categories",
		"metadata", "followCheck", "preload",
		"prepareHandoff", "enqueueDownloads",
		"sourceStatus", "sourceJob", "cancelSourceJob",
		"recommendations", "cachedRecommendations", "suggestions",
		"hongguoDevices", "hongguoUpdateStatus", "hongguoManifestCategories",
	} {
		input := nativeInput{Action: action, Source: "hongguo", Drama: hongguoDrama}
		if err := nativeAuthorizeInput(input); err == nil {
			t.Fatalf("native hongguo action must be rejected: %s", action)
		}
	}
	if err := nativeAuthorizeInput(nativeInput{
		Action: "cast", Command: "play", Drama: hongguoDrama,
	}); err == nil {
		t.Fatal("native hongguo cast must be rejected")
	}
	if err := nativeAuthorizeInput(nativeInput{Action: "resolve", Drama: hongguoDrama, Chapter: Chapter{ID: "hongguo:1234567890:456", Source: "hongguo", VideoURL: "hongguo-cenc://456"}}); err != nil {
		t.Fatalf("native hongguo resolve fallback must be allowed: %v", err)
	}
	// The four legacy hot boards are the one native exception: the
	// official website ranking (exactly 100 rows). Detail/playback of
	// ranked dramas still go through the JS module.
	for _, board := range []string{"hongguo-hot", "hongguo-real", "hongguo-ai", "hongguo-comic"} {
		if err := nativeAuthorizeInput(nativeInput{
			Action: "rankings", Board: board,
		}); err != nil {
			t.Fatalf("official hongguo ranking board must be allowed: %s: %v", board, err)
		}
	}
	// Cover cache and already-downloaded local playback remain available.
	for _, action := range []string{"cover", "prepareCover", "localPlayback"} {
		if err := nativeAuthorizeInput(nativeInput{
			Action: action, Drama: hongguoDrama,
		}); err != nil {
			t.Fatalf("%s must stay allowed for hongguo: %v", action, err)
		}
	}
	// Other sources are unaffected.
	if err := nativeAuthorizeInput(nativeInput{
		Action: "detail",
		Drama:  nativeDrama{ID: "duoduo:123", Source: "duoduo"},
	}); err != nil {
		t.Fatalf("other source detail must stay allowed: %v", err)
	}
}

// Regression: Dart _pureInvoke sends the exact payload shape
// {action:"pureCoreInvoke", source:"hongguo", customMethod, customArgs}
// (module id == source id). The native-Hongguo retirement gate must not
// reject the formal JS module entry points, or every home/rankings/
// search/detail/play invoke fails closed with errNativeBuildSource.
func TestPureCoreModuleActionsPassNativeGateWithDartPayload(t *testing.T) {
	for _, method := range []string{
		"meta", "home", "category", "search", "suggestions", "detail",
		"seriesSeasons", "play", "rankingBoards", "rankings",
		"recommendations", "feed",
	} {
		input := nativeInput{
			Action:       "pureCoreInvoke",
			Source:       "hongguo",
			CustomMethod: method,
			CustomArgs:   []any{},
		}
		if err := nativeAuthorizeInput(input); err != nil {
			t.Fatalf("pureCoreInvoke %s with Dart payload rejected: %v", method, err)
		}
	}
	for _, command := range []string{"enable", "disable"} {
		if err := nativeAuthorizeInput(nativeInput{
			Action: "pureCoreSetEnabled", Source: "hongguo", Command: command,
		}); err != nil {
			t.Fatalf("pureCoreSetEnabled %s rejected: %v", command, err)
		}
	}
	if err := nativeAuthorizeInput(nativeInput{Action: "pureCoreSources"}); err != nil {
		t.Fatalf("pureCoreSources rejected: %v", err)
	}
	// Detail/seasons native stage-switch fallback (Chen 2026-12-25)
	// is authorized for an exact Hongguo drama identity.
	for _, action := range []string{"detail", "seasons"} {
		if err := nativeAuthorizeInput(nativeInput{
			Action: action, Source: "hongguo",
			Drama: nativeDrama{ID: "hongguo:1234567890", Source: "hongguo"},
		}); err != nil {
			t.Fatalf("native hongguo %s fallback rejected: %v", action, err)
		}
	}
	// Retired native provider actions for Hongguo still fail closed.
	for _, action := range []string{
		"catalog", "categories",
		"preload", "prepareHandoff", "metadata", "followCheck",
		"sourceStatus", "sourceJob", "cancelSourceJob",
		"enqueueDownloads", "recommendations", "suggestions",
	} {
		if err := nativeAuthorizeInput(nativeInput{
			Action: action, Source: "hongguo",
			Drama: nativeDrama{ID: "hongguo:1234567890", Source: "hongguo"},
		}); err == nil {
			t.Fatalf("native hongguo action must stay rejected: %s", action)
		}
	}
	// The legacy hongguo-js identity stays rejected even on module actions.
	for _, action := range []string{"pureCoreInvoke", "pureCoreSetEnabled"} {
		if err := nativeAuthorizeInput(nativeInput{
			Action: action, Source: "hongguo-js", CustomMethod: "home",
		}); err == nil {
			t.Fatalf("hongguo-js %s must stay rejected", action)
		}
	}
}

// Dispatch-level: a Dart-shaped pureCoreInvoke must reach module
// execution (meta needs no network), and pureCoreSetEnabled must reach
// the module layer, instead of dying at the authorization gate.
func TestPureCoreDispatchReachesModuleExecution(t *testing.T) {
	useFakeBuiltinSigning(t)
	root := t.TempDir()
	downloader := &Downloader{}
	downloader.compatibilityStartupVerified.Store(true)
	nativeState.Lock()
	previous := nativeState.engine
	nativeState.engine = &nativeEngine{directory: root, downloader: downloader}
	nativeState.Unlock()
	t.Cleanup(func() {
		nativeState.Lock()
		nativeState.engine = previous
		nativeState.Unlock()
	})
	result, err := nativeDispatch(nativeInput{
		Action: "pureCoreInvoke", Source: "hongguo",
		CustomMethod: "meta", CustomArgs: []any{},
	})
	if err != nil {
		t.Fatalf("dispatch pureCoreInvoke meta failed: %v", err)
	}
	meta, ok := result.(map[string]any)
	if !ok || meta["name"] == nil {
		t.Fatalf("unexpected meta result: %#v", result)
	}
	if _, err := nativeDispatch(nativeInput{
		Action: "pureCoreSetEnabled", Source: "hongguo", Command: "disable",
	}); err != nil {
		t.Fatalf("dispatch pureCoreSetEnabled failed: %v", err)
	}
	// Phase 16: the native category menu dispatch is allowed (no network),
	// while a native catalog search query stays rejected at the gate.
	categories, err := nativeDispatch(nativeInput{
		Action: "categories", Source: "hongguo",
	})
	if err != nil {
		t.Fatalf("dispatch native hongguo categories failed: %v", err)
	}
	if items, ok := categories.(map[string]any)["items"].([]nativeCategory); !ok ||
		len(items) != 4 || items[1].ID != "short_play" ||
		items[2].ID != "comic_series" || items[3].ID != "ai_series" {
		t.Fatalf("unexpected native hongguo categories: %#v", categories)
	}
	if _, err := nativeDispatch(nativeInput{
		Action: "catalog", Source: "hongguo", Query: "合成",
	}); err == nil {
		t.Fatal("dispatch native hongguo catalog search must stay rejected")
	}
}

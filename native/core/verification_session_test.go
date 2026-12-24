package core

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVerificationSessionSaveLoadAndStale(t *testing.T) {
	dir := t.TempDir()
	engine := &nativeEngine{directory: dir}
	if err := engine.saveVerificationSession(sourceJavrate, "cf_clearance=abc123; other=1", "UA-Test"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "verification", "javrate.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("session file perm = %o, want 600", info.Mode().Perm())
	}
	session, ok := engine.loadVerificationSession(sourceJavrate)
	if !ok || session.UserAgent != "UA-Test" || session.stale() {
		t.Fatalf("loaded session = %+v ok=%v", session, ok)
	}
	session.VerifiedAt = time.Now().Add(-31 * time.Minute)
	if !session.stale() {
		t.Fatal("31-minute-old session must be stale")
	}
}

func TestVerificationSessionRejectsInvalid(t *testing.T) {
	engine := &nativeEngine{directory: t.TempDir()}
	// Non-Cloudflare verification sources (huaduys) carry only
	// site session cookies; requiring cf_clearance rejected
	// every harvested session and blanked their posters.
	if err := engine.saveVerificationSession(sourceHuaduys, "other=1", "UA"); err != nil {
		t.Fatalf("site session cookie must be accepted: %v", err)
	}
	if err := engine.saveVerificationSession(sourceJavrate, "not-a-cookie", "UA"); err == nil {
		t.Fatal("malformed cookie header must be rejected")
	}
	if err := engine.saveVerificationSession(sourceJavrate, "a=1\r\nInjected: x", "UA"); err == nil {
		t.Fatal("CRLF cookie header must be rejected")
	}
	if err := engine.saveVerificationSession("kkys", "cf_clearance=abc", "UA"); err == nil {
		t.Fatal("unsupported source must be rejected")
	}
	if _, ok := engine.loadVerificationSession(sourceJavrate); ok {
		t.Fatal("no javrate session should load after rejected saves")
	}
}

func TestVerificationSessionJableSaveStatusClear(t *testing.T) {
	dir := t.TempDir()
	engine := &nativeEngine{directory: dir}
	status, err := engine.verificationStatus(sourceJable)
	if err != nil || status["exists"] != false || status["stale"] != true {
		t.Fatalf("empty status = %v err=%v", status, err)
	}
	if err := engine.saveVerificationSession(sourceJable, "cf_clearance=xyz; a=1", "UA-Jable"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "verification", "jable.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("jable session file perm = %o, want 600", info.Mode().Perm())
	}
	status, err = engine.verificationStatus(sourceJable)
	if err != nil || status["exists"] != true || status["stale"] != false {
		t.Fatalf("fresh status = %v err=%v", status, err)
	}
	if _, leaked := status["cookieHeader"]; leaked {
		t.Fatal("status must never carry the cookie")
	}
	// Sites are isolated: a jable session is not a javrate session.
	if _, ok := engine.loadVerificationSession(sourceJavrate); ok {
		t.Fatal("jable session leaked into javrate")
	}
	if _, ok := engine.loadVerificationSession(sourceSupJav); ok {
		t.Fatal("jable session leaked into supjav")
	}
	if err := engine.clearVerificationSession(sourceJable); err != nil {
		t.Fatal(err)
	}
	if _, ok := engine.loadVerificationSession(sourceJable); ok {
		t.Fatal("session still loads after clear")
	}
	if err := engine.clearVerificationSession(sourceJable); err != nil {
		t.Fatalf("clearing an absent session must be a no-op: %v", err)
	}
}

func TestApplyVerificationSessionAllowlist(t *testing.T) {
	dir := t.TempDir()
	engine := &nativeEngine{directory: dir}
	if err := engine.saveVerificationSession(sourceJable, "cf_clearance=xyz", "UA-Jable"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		address string
		want    bool
	}{
		{"https://jable.tv/latest-updates/1/", true},
		{"https://www.jable.tv/videos/HND-765/", true},
		{"https://cdn.jable.tv/hls/master.m3u8", true},
		{"https://jable.tv.evil.example/", false},
		{"https://notjable.tv/", false},
		{"https://cdn.example.net/hls/master.m3u8", false},
		{"https://javrate.com/", false},
		{"https://supjav.com/zh/", false},
	} {
		req, err := http.NewRequest(http.MethodGet, tc.address, nil)
		if err != nil {
			t.Fatal(err)
		}
		applyVerificationSession(req, dir, sourceJable)
		got := req.Header.Get("Cookie") != ""
		if got != tc.want {
			t.Fatalf("apply to %s cookie=%v, want %v", tc.address, got, tc.want)
		}
		if tc.want && req.Header.Get("User-Agent") != "UA-Jable" {
			t.Fatalf("apply to %s UA = %q, want session UA", tc.address, req.Header.Get("User-Agent"))
		}
	}
	// A javrate request never receives the jable cookie.
	req, _ := http.NewRequest(http.MethodGet, "https://javrate.com/", nil)
	applyVerificationSession(req, dir, sourceJavrate)
	if req.Header.Get("Cookie") != "" {
		t.Fatal("jable cookie applied to javrate request")
	}
}

// 黃果影片 (Chen 2026-12-24): detail 403 demanding browser
// verification; its WebView session must save and inject
// only for huangguo.video hosts.
func TestVerificationSessionHuangguoVideo(t *testing.T) {
	engine := &nativeEngine{directory: t.TempDir()}
	if err := engine.saveVerificationSession(sourceHuangguoVideo, "cf_clearance=abc123", "UA-Test"); err != nil {
		t.Fatal(err)
	}
	site, ok := verificationSiteFor("huangguo-video")
	if !ok || site.probeURL != "https://huangguo.video/videos" {
		t.Fatalf("huangguo-video site = %+v ok=%v", site, ok)
	}
	if !site.hostAllowed("huangguo.video") || site.hostAllowed("evil.example") {
		t.Fatal("huangguo-video host allowlist wrong")
	}
	// 黃果 AI is a different source and must not resolve here.
	if site, ok := verificationSiteFor("huangguo"); ok && site.source == sourceHuangguoVideo {
		t.Fatal("huangguo alias must not map to huangguo-video")
	}
}

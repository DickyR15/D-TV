package core

import (
	"errors"
	"testing"
)

// Phase-6 regression: only session/auth-class failures drop the cached
// guest session for a retry; unrelated failures keep it.
func TestPureCoreSessionFailureGating(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（GUEST_REGISTRATION_FAILED）"), true},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（HTTP_403）"), true},
		// Chen 2026-12-23 Windows 紅果 detail EMPTY_RESPONSE:
		// empty App-API body drops the stale guest session.
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（EMPTY_RESPONSE）"), true},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（INVALID_BOARD）"), false},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（DTV_FETCH_HEADER_NOT_APPROVED）"), false},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（JSON_INPUT_LIMIT）"), false},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗"), false},
	} {
		if got := pureCoreSessionFailure(tc.err); got != tc.want {
			t.Fatalf("%v: got %v want %v", tc.err, got, tc.want)
		}
	}
}

// Automatic recovery for every JS preset: transient classes
// retry once at the host invoke layer; deterministic failures
// never do.
func TestPureCoreTransientFailureGating(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（EMPTY_RESPONSE）"), true},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（ETIMEDOUT）"), true},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（HTTP_503）"), true},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（HTTP_408）"), true},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（SECURITY_BLOCKED）"), false},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（BUSINESS_REJECTED）"), false},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗（INVALID_BOARD）"), false},
		{errors.New("片源 JS 非同步工作遭拒或執行失敗"), false},
	} {
		if got := pureCoreTransientFailure(tc.err); got != tc.want {
			t.Fatalf("%v: got %v want %v", tc.err, got, tc.want)
		}
	}
	for _, method := range []string{"detail", "catalogPage", "resolveMedia", "search", "play"} {
		if !pureCoreRetryWithoutSession(method) {
			t.Fatalf("method %s must be retryable", method)
		}
	}
	if pureCoreRetryWithoutSession("accountRequest") {
		t.Fatal("accountRequest must not auto-retry")
	}
}

// Phase-6 regression: media CDN hosts the module filters play URLs to are
// approved for fetch probing and playback-plan validation.
func TestPureCorePresetMediaDomains(t *testing.T) {
	preset, ok := pureCorePresetByID(sourceHongguo)
	if !ok {
		t.Fatal("hongguo preset missing")
	}
	for _, domain := range []string{"qznovelvod.com", "fqnovelvod.com", "douyinvod.com"} {
		found := false
		for _, d := range preset.MediaDomains {
			if d == domain {
				found = true
			}
		}
		if !found {
			t.Fatalf("media domain %s missing", domain)
		}
		found = false
		for _, d := range preset.ApprovedDomains {
			if d == domain {
				found = true
			}
		}
		if !found {
			t.Fatalf("approved domain %s missing", domain)
		}
	}
}

// EMPTY_RESPONSE recovery (Chen 2026-12-24, 1.0.12 Android TV):
// backoff must span a risk-control window, not a single 500ms retry.
func TestPureCoreTransientRetryDelays(t *testing.T) {
	delays := pureCoreTransientRetryDelays()
	if len(delays) != 3 {
		t.Fatalf("want 3 backoff retries, got %d", len(delays))
	}
	var total int64
	for i, d := range delays {
		if d <= 0 {
			t.Fatalf("delay %d not positive: %v", i, d)
		}
		if i > 0 && d <= delays[i-1] {
			t.Fatalf("delays must increase: %v", delays)
		}
		total += int64(d)
	}
	if total < int64(5_000_000_000) {
		t.Fatalf("backoff span too short: %v", delays)
	}
}

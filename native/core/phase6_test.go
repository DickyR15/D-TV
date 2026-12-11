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

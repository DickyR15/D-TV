package core

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNativeCoverFailureCooldownClassifiesHTTPStatus(t *testing.T) {
	tests := []struct {
		status int
		want   time.Duration
	}{
		{404, 30 * time.Minute}, {410, 30 * time.Minute},
		{403, 5 * time.Minute}, {429, 2 * time.Minute}, {503, nativeCoverBusyCooldown},
	}
	for _, test := range tests {
		got := nativeCoverFailureCooldown(&nativeCoverHTTPStatusError{StatusCode: test.status})
		if got != test.want {
			t.Errorf("HTTP %d cooldown = %s, want %s", test.status, got, test.want)
		}
	}
	if got := nativeCoverFailureCooldown(errors.New("timeout")); got != nativeCoverBusyCooldown {
		t.Fatalf("network failure cooldown = %s, want 90s", got)
	}
}

func TestNativeCoverFailureCooldownIsScopedByRefererAndCanBeCleared(t *testing.T) {
	cache := &nativeCoverCache{failures: make(map[string]time.Time)}
	address := "https://images.example.test/poster.jpg"
	referer := "https://source.example.test/play/1"
	if cache.coverOnCooldown(address, referer) {
		t.Fatal("new cover URL unexpectedly cooled down")
	}
	cache.noteCoverFailure(address, referer, &nativeCoverHTTPStatusError{StatusCode: 404})
	if !cache.coverOnCooldown(address, referer) {
		t.Fatal("failed cover URL was not cooled down")
	}
	if cache.coverOnCooldown(address, "https://other.example.test/") {
		t.Fatal("different Referer should have its own retry opportunity")
	}
	cache.clearCoverFailure(address, referer)
	if cache.coverOnCooldown(address, referer) {
		t.Fatal("successful retry did not clear cooldown")
	}
}

func TestNativeCoverFailureCooldownPersistsAcrossCacheRestart(t *testing.T) {
	directory := t.TempDir()
	address := "https://images.example.test/missing-poster.jpg"
	referer := "https://source.example.test/play/137937"
	first := newNativeCoverCache(directory, nil)
	first.noteCoverFailure(address, referer, &nativeCoverHTTPStatusError{StatusCode: 404})

	second := newNativeCoverCache(directory, nil)
	if !second.coverOnCooldown(address, referer) {
		t.Fatal("poster failure cooldown was lost after cache restart")
	}
	if second.coverOnCooldown(address, "https://other.example.test/") {
		t.Fatal("persisted cooldown was not scoped to the original Referer")
	}
	second.clearCoverFailure(address, referer)

	third := newNativeCoverCache(directory, nil)
	if third.coverOnCooldown(address, referer) {
		t.Fatal("successful poster retry did not persist cooldown removal")
	}
}

func TestNativeCoverFailureCooldownExpires(t *testing.T) {
	cache := &nativeCoverCache{failures: make(map[string]time.Time)}
	address, referer := "https://images.example.test/poster.jpg", "https://source.example.test/"
	key := nativeCoverFailureKey(address, referer)
	cache.failures[key] = time.Now().Add(-time.Second)
	if cache.coverOnCooldown(address, referer) {
		t.Fatal("expired failure remained on cooldown")
	}
	if _, ok := cache.failures[key]; ok {
		t.Fatal("expired failure was not removed")
	}
}

func TestPermanentMissingCoverOnlyTreatsNotFoundAsPermanent(t *testing.T) {
	for _, status := range []int{404, 410} {
		if !isPermanentMissingCover(&nativeCoverHTTPStatusError{StatusCode: status}) {
			t.Errorf("HTTP %d should be treated as permanently missing", status)
		}
	}
	for _, status := range []int{401, 403, 429, 500, 503} {
		if isPermanentMissingCover(&nativeCoverHTTPStatusError{StatusCode: status}) {
			t.Errorf("HTTP %d must not invalidate a cached poster", status)
		}
	}
	if isPermanentMissingCover(errors.New("timeout")) {
		t.Fatal("network timeout must not invalidate a cached poster")
	}
}

func TestNativeCoverNodeCooldownClassifiesOnlyTransientHostFailures(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want time.Duration
	}{
		{name: "not found is URL-specific", err: &nativeCoverHTTPStatusError{StatusCode: 404}, want: 0},
		{name: "forbidden is referer-specific", err: &nativeCoverHTTPStatusError{StatusCode: 403}, want: 0},
		{name: "rate limited", err: &nativeCoverHTTPStatusError{StatusCode: 429}, want: 2 * time.Minute},
		{name: "server unavailable", err: &nativeCoverHTTPStatusError{StatusCode: 503}, want: nativeCoverBusyCooldown},
		{name: "request timeout", err: context.DeadlineExceeded, want: nativeCoverBusyCooldown},
		{name: "invalid image is not a host outage", err: errors.New("站源未返回有效海報"), want: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := nativeCoverNodeCooldown(test.err); got != test.want {
				t.Fatalf("node cooldown = %s, want %s", got, test.want)
			}
		})
	}
}

func TestNativeCoverNodeCooldownIsSharedByHostAndCanBeCleared(t *testing.T) {
	cache := &nativeCoverCache{nodeFailures: make(map[string]time.Time)}
	first := "https://edge.example.test/first.jpg"
	second := "https://edge.example.test/second.jpg"
	other := "https://origin.example.test/poster.jpg"

	// One or two transient failures must not blank the whole host;
	// the node cools only after three consecutive failures.
	cache.noteCoverNodeFailure(first, &nativeCoverHTTPStatusError{StatusCode: 503})
	cache.noteCoverNodeFailure(first, &nativeCoverHTTPStatusError{StatusCode: 503})
	if cache.coverNodeOnCooldown(second) {
		t.Fatal("node cooled before three consecutive failures")
	}
	cache.noteCoverNodeFailure(first, &nativeCoverHTTPStatusError{StatusCode: 503})
	if !cache.coverNodeOnCooldown(second) {
		t.Fatal("a second URL on the same image node did not inherit the cooldown")
	}
	if cache.coverNodeOnCooldown(other) {
		t.Fatal("a different image node inherited the edge cooldown")
	}
	cache.clearCoverNodeFailure(second)
	if cache.coverNodeOnCooldown(first) {
		t.Fatal("successful request did not clear the node cooldown")
	}
}

func TestNativeCoverNodeCooldownExpires(t *testing.T) {
	cache := &nativeCoverCache{nodeFailures: map[string]time.Time{
		"edge.example.test": time.Now().Add(-time.Second),
	}}
	if cache.coverNodeOnCooldown("https://edge.example.test/poster.jpg") {
		t.Fatal("expired node failure remained on cooldown")
	}
	if _, ok := cache.nodeFailures["edge.example.test"]; ok {
		t.Fatal("expired node failure was not removed")
	}
}

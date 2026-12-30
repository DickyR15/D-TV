package core

import (
	"testing"
	"time"
)

// Slow-but-successful domain must not pin ahead of an untried
// mirror (kkys shape generalized to chaoliu/黃果AI/多多/sex8zy,
// Chen 2026-12-30).
func TestOrderProviderEndpointsSlowSuccessExploresUntried(t *testing.T) {
	d := &Downloader{providerHealth: map[string]providerEndpointHealth{
		"chaoliu|site|slow.example.test": {
			AverageLatency: 8 * time.Second, Successes: 5,
			LastSuccess: time.Now(), LastSeen: time.Now(),
		},
		"chaoliu|site|fast.example.test": {
			AverageLatency: time.Second, Successes: 5,
			LastSuccess: time.Now(), LastSeen: time.Now(),
		},
	}}
	ordered := d.orderProviderEndpoints(sourceChaoliu, "site", []string{
		"https://slow.example.test/",
		"https://untried.example.test/",
		"https://fast.example.test/",
	})
	want := []string{
		"https://fast.example.test/",
		"https://untried.example.test/",
		"https://slow.example.test/",
	}
	for i := range want {
		if ordered[i] != want[i] {
			t.Fatalf("ordered = %v, want %v", ordered, want)
		}
	}
}

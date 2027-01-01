package core

import (
	"testing"
	"time"
)

// kkys posters (Chen 2026-12-30): slow + title-only cards. The cover
// CDN resets/hangs intermittently, so manifest-preset sources get a
// short attempt/fetch budget and their no-Referer variants must run
// after any failure, including a node-cooldown skip.
func TestManifestCoverBudgets(t *testing.T) {
	for _, source := range []string{sourceKKYS, sourceFourKVM, sourceXYKK, sourceNunuyy} {
		if got := nativeCoverAttemptTimeout(source, "https://vres.example.invalid/a.jpg"); got != 3500*time.Millisecond {
			t.Fatalf("%s attempt timeout = %v, want 6s", source, got)
		}
		if got := nativeCoverFetchTimeout(source); got != 15*time.Second {
			t.Fatalf("%s fetch timeout = %v, want 15s", source, got)
		}
	}
}

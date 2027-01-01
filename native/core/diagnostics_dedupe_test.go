package core

import (
	"os"
	"strings"
	"testing"
)

// Identical warn lines inside the window collapse to one
// (parallel background detail backfills, Chen log 2027-01-01);
// distinct dramas and error level always write.
func TestDiagnosticWarnDedupe(t *testing.T) {
	log := newDiagnosticLog(t.TempDir())
	warn := diagnosticEvent{
		Level: "warn", Event: "catalog.manifest_error",
		Source: "nunuyy", Message: "method=detail error=context deadline exceeded",
	}
	for range 3 {
		if err := log.write(warn); err != nil {
			t.Fatal(err)
		}
	}
	other := warn
	other.DramaID = "nunuyy:1"
	if err := log.write(other); err != nil {
		t.Fatal(err)
	}
	fatal := warn
	fatal.Level = "error"
	for range 2 {
		if err := log.write(fatal); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(log.path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Count(strings.TrimSpace(string(data)), "\n") + 1
	if lines != 4 {
		t.Fatalf("wrote %d lines, want 4 (1 warn + 1 other drama + 2 error):\n%s", lines, data)
	}
}

func TestDedupeDiagnosticLines(t *testing.T) {
	got := dedupeDiagnosticLines("站源未返回有效海報\n站源未返回有效海報\n海報伺服器回應 HTTP 404\n")
	want := "站源未返回有效海報\n海報伺服器回應 HTTP 404"
	if got != want {
		t.Fatalf("dedupeDiagnosticLines = %q, want %q", got, want)
	}
}

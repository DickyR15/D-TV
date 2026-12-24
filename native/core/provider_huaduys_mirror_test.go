package core

import (
	"strings"
	"testing"
)

// Chen #2985: www.huaduys.org ERR_SSL_PROTOCOL_ERROR on device.
// The .org mirrors sit on different CDN edges, so native seeds
// rb first and the verification probe rotates mirrors on
// transport/TLS failure; .org hosts must map to the source and
// carry the stored session like .vip/.com already did.
func TestHuaduysMirrorSeeds(t *testing.T) {
	if huaduysBaseURL != "https://rb.huaduys.org" {
		t.Fatalf("huaduysBaseURL = %s, want rb seed", huaduysBaseURL)
	}
	if len(huaduysBaseURLs) != 7 {
		t.Fatalf("huaduysBaseURLs = %v, want 7 mirrors", huaduysBaseURLs)
	}
	seen := map[string]bool{}
	for _, base := range huaduysBaseURLs {
		if !strings.HasPrefix(base, "https://") || !strings.HasSuffix(base, ".huaduys.org") {
			t.Fatalf("mirror %s is not an https .org host", base)
		}
		if base == "https://huaduys.org" {
			t.Fatal("bare huaduys.org has no A record and must not seed")
		}
		if seen[base] {
			t.Fatalf("duplicate mirror %s", base)
		}
		seen[base] = true
	}
	if huaduysBaseURLs[1] != "https://www.huaduys.org" {
		t.Fatalf("www must stay a fallback mirror, got %v", huaduysBaseURLs)
	}
}

func TestHuaduysMirrorHostMapping(t *testing.T) {
	for _, host := range []string{
		"rb.huaduys.org", "www.huaduys.org", "long.huaduys.org",
		"ww.huaduys.org", "rb1.huaduys.org", "rb2.huaduys.org",
		"rb3.huaduys.org", "skbf.huaduys.vip", "www.huaduys.com",
	} {
		if got := canonicalProviderSource(host); got != sourceHuaduys {
			t.Fatalf("canonicalProviderSource(%s) = %s", host, got)
		}
		if got := providerSourceForURL("https://"+host+"/"); got != sourceHuaduys {
			t.Fatalf("providerSourceForURL(%s) = %s", host, got)
		}
	}
	site, ok := verificationSiteFor(sourceHuaduys)
	if !ok {
		t.Fatal("huaduys verification site missing")
	}
	for _, host := range []string{"rb.huaduys.org", "www.huaduys.org", "skbf.huaduys.vip"} {
		if !site.hostAllowed(host) {
			t.Fatalf("session host %s not allowlisted", host)
		}
	}
	if len(site.probeURLs) != len(huaduysBaseURLs) ||
		site.probeURLs[0] != "https://rb.huaduys.org/" {
		t.Fatalf("probeURLs = %v, want mirror rotation from rb", site.probeURLs)
	}
}

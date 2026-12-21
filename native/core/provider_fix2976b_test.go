package core

import (
	"context"
	"strings"
	"testing"
)

// XMOREX's real poster is .../tmb6/{id}/default.jpg (verified
// live 2026-12-21); the generic default.* placeholder rule
// dropped every cover at harvest (Chen: XMOREX 作品都沒圖片）.
func TestXMOREXDefaultPosterNotPlaceholder(t *testing.T) {
	real := "https://img.xmorex.com/w_330/media/videos/tmb6/211020/default.jpg"
	if providerCoverLooksLikePlaceholder(real) {
		t.Fatalf("XMOREX tmb default.jpg judged placeholder")
	}
	for _, junk := range []string{
		"https://img.example/default.jpg",
		"https://img.example/static/default.png",
		"https://img.example/logo.png",
	} {
		if !providerCoverLooksLikePlaceholder(junk) {
			t.Fatalf("%q should stay placeholder", junk)
		}
	}
	body := `<div><a href="/video/0123456789abcdef0123"><img src="` + real +
		`"></a><a href="/video/0123456789abcdef0123">Title One</a></div>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 1 || items[0].Cover != real {
		t.Fatalf("xmorex card cover = %+v, want %q", items, real)
	}
}

// Native verification registry must cover every Dart registry
// source that routes catalog/playback through the WebView:
// ppnix/123Kubo were missing (session save rejected, covers
// never carried it) and gimyai joins for playback-only
// verification (native play resolve HTTP 403, Chen log).
func TestVerificationSitesCoverGeneralBatch(t *testing.T) {
	for source, host := range map[string]string{
		sourcePPNix:  "www.ppnix.com",
		sourceKubo:   "123kubo.net",
		sourceGimyAI: "gimyai.tw",
		sourceGetAV:  "getav.net",
	} {
		site, ok := verificationSiteFor(source)
		if !ok || !site.hostAllowed(host) {
			t.Fatalf("verificationSiteFor(%q) ok=%v host %q allowed=%v",
				source, ok, host, site.hostAllowed(host))
		}
		if site.hostAllowed("evil.example") {
			t.Fatalf("%q allowlists foreign host", source)
		}
	}
}

// General-batch posters get the Referer/UA retry matrix, not a
// single detail-Referer attempt.
func TestGeneralNewCoverRetryScope(t *testing.T) {
	for _, source := range []string{sourcePPNix, sourceGimyAI, sourceKubo, sourceMaple} {
		if !nativeCoverRetrySource(source) {
			t.Fatalf("nativeCoverRetrySource(%q) = false", source)
		}
	}
}

// GetAV/huaduys/xo cover repair walks harvested candidates
// instead of erroring 「不支援補齊海報」.
func TestVerificationSourceCoverRepairCandidates(t *testing.T) {
	d := &Downloader{}
	drama := nativeDrama{
		ID: "getav:zh-TW/videos/abc-123", Source: sourceGetAV,
		SourceID: "zh-TW/videos/abc-123",
		Cover:    "https://static.example/a.jpg",
		CoverCandidates: []string{
			"https://static.example/logo.png",
			"https://static.example/b.jpg",
		},
	}
	addresses, err := d.nativeCoverAddresses(context.Background(), drama)
	if err != nil || len(addresses) != 2 ||
		addresses[0] != drama.Cover ||
		!strings.HasSuffix(addresses[1], "/b.jpg") {
		t.Fatalf("addresses=%v err=%v", addresses, err)
	}
}

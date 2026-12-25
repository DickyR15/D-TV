package core

import (
	"context"
	"net/http"
	"testing"
)

// Phase 16: Hongguo categories return to the 1.0.7 native landpage path
// while search/detail/playback stay on the JS module. The gate exception
// must match the exact Dart catalog payloads and nothing wider.
func TestHongguoNativeCategoryGateExactPayloads(t *testing.T) {
	allowed := []nativeInput{
		{Action: "catalog", Source: "hongguo", Page: 1, Category: ""},
		{Action: "catalog", Source: "hongguo", Page: 2, Category: "short_play"},
		{Action: "catalog", Source: "hongguo", Page: 1, Category: "comic_series", Force: true},
		{Action: "catalog", Source: "hongguo", Page: 3, Category: "ai_series"},
		{Action: "cached", Source: "hongguo", Category: ""},
		{Action: "cached", Source: "hongguo", Category: "short_play"},
		{Action: "cachedPreview", Source: "hongguo", Category: "ai_series"},
		{Action: "categories", Source: "hongguo"},
		{Action: "categories", Source: "hongguo", Force: true},
	}
	for _, input := range allowed {
		if err := nativeAuthorizeInput(input); err != nil {
			t.Fatalf("native hongguo category payload rejected: %+v: %v", input, err)
		}
	}
	rejected := []nativeInput{
		// A query would revive native search; search stays on JS.
		{Action: "catalog", Source: "hongguo", Page: 1, Query: "合成"},
		{Action: "catalog", Source: "hongguo", Page: 1, Sort: "hits"},
		// Drama/chapter identity must not ride along on a catalog action.
		{Action: "catalog", Source: "hongguo", Drama: nativeDrama{ID: "hongguo:1234567890", Source: "hongguo"}},
		{Action: "cached", Source: "hongguo", Drama: nativeDrama{ID: "hongguo:1234567890"}},
		{Action: "categories", Drama: nativeDrama{ID: "hongguo:1234567890", Source: "hongguo"}},
		// Legacy identity stays rejected, including for categories.
		{Action: "catalog", Source: "hongguo-js", Page: 1},
		{Action: "cached", Source: "hongguo-js"},
		{Action: "categories", Source: "hongguo-js"},
		// Every other native Hongguo content action stays fail-closed.
		// Detail/seasons/resolve are the stage-switch fallback exception;
		// resolve without an exact chapter identity stays rejected.
		// (Chen 2026-12-25) and are covered in app_build_test.go.
		{Action: "resolve", Source: "hongguo", Drama: nativeDrama{ID: "hongguo:1234567890", Source: "hongguo"}},
		{Action: "recommendations", Source: "hongguo"},
		{Action: "suggestions", Source: "hongguo", Query: "合"},
		{Action: "sourceStatus", Source: "hongguo"},
		{Action: "sourceJob", Source: "hongguo", Command: "update"},
		{Action: "cancelSourceJob", Source: "hongguo"},
	}
	for _, input := range rejected {
		if err := nativeAuthorizeInput(input); err == nil {
			t.Fatalf("native hongguo payload must stay rejected: %+v", input)
		}
	}
}

// The category landpage request is V5-signed with the App UA; other
// native App requests keep the legacy signing mode (not revived).
func TestHongguoCatalogRequestUsesV5SigningOnlyForCategory(t *testing.T) {
	var captured []*http.Request
	d := sourceFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		captured = append(captured, request.Clone(request.Context()))
		return sourceFixtureResponse(request, http.StatusOK,
			`{"code":0,"data":{"video_data":[],"has_more":false,"next_offset":"0"}}`), nil
	})
	payload := map[string]any{"req_scene": "default", "offset": 0, "limit": 54}
	if _, err := d.hongguoAppCatalogRequest(context.Background(), http.MethodPost,
		"/reading/distribution/category/landpage/v/", nil, payload); err != nil {
		t.Fatalf("catalog request failed: %v", err)
	}
	if len(captured) != 1 {
		t.Fatalf("expected one catalog request, got %d", len(captured))
	}
	request := captured[0]
	for _, header := range []string{"X-Medusa", "X-Helios", "X-Khronos", "X-SS-Req-Ticket"} {
		if request.Header.Get(header) == "" {
			t.Fatalf("V5 header %s missing on catalog request", header)
		}
	}
	if request.Header.Get("User-Agent") != hongguoAppUserAgent {
		t.Fatalf("catalog request must keep the App UA, got %q", request.Header.Get("User-Agent"))
	}
	if request.URL.Query().Get("device_id") == "" || request.URL.Query().Get("_rticket") == "" {
		t.Fatal("signed catalog query must carry device and ticket")
	}

	captured = nil
	if _, err := d.hongguoAppRequest(context.Background(), http.MethodPost,
		"/reading/distribution/category/landpage/v/", nil, payload); err != nil {
		t.Fatalf("legacy request failed: %v", err)
	}
	if len(captured) != 1 || captured[0].Header.Get("X-Medusa") != "" {
		t.Fatal("non-category native App requests must not gain V5 signing")
	}
}

package jsworker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Phase-6 regression: JS rejection codes surface sanitized, arbitrary
// rejection text never does.
func TestRejectionCodeSurfacing(t *testing.T) {
	for _, tc := range []struct {
		script string
		code   string
	}{
		{`module.exports.home=async()=>{throw Object.assign(new Error("secret https://x/?token=abc"),{code:"GUEST_REGISTRATION_FAILED"})}`, "GUEST_REGISTRATION_FAILED"},
		{`module.exports.home=async()=>{throw Object.assign(new Error("bad"),{code:"JSON_INPUT_LIMIT"})}`, "JSON_INPUT_LIMIT"},
		{`module.exports.home=async()=>{throw new Error("failed INVALID_RESPONSE secret")}`, "INVALID_RESPONSE"},
		{`module.exports.home=async()=>{throw Object.assign(new Error("bad"),{code:"not a code!"})}`, ""},
		{`module.exports.home=async()=>{throw new Error("private-error-body")}`, ""},
	} {
		raw, _ := json.Marshal(Request{Script: tc.script, Method: "home"})
		_, err := Evaluate(context.Background(), raw, false)
		if !errors.Is(err, errWorkerPromiseRejected) {
			t.Fatalf("want promise rejected, got %v", err)
		}
		if tc.code != "" && !strings.Contains(err.Error(), "（"+tc.code+"）") {
			t.Fatalf("code %s not surfaced: %v", tc.code, err)
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private-error-body") || strings.Contains(err.Error(), "token=") {
			t.Fatalf("rejection text leaked: %v", err)
		}
	}
}

// Phase-6 regression: signed App API GETs carry Content-Type:
// application/json; the host must accept it without a body.
func TestSignedGETContentTypeAllowed(t *testing.T) {
	ctx := WithSignedRequestHeaders(WithApprovedDomains(context.Background(), []string{"example.com"}))
	raw := `{"url":"https://example.com/resource","method":"GET","headers":{"Content-Type":"application/json","x-gorgon":"synthetic"}}`
	request, cancel, err := buildPublicFetch(ctx, "example.com", raw)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cancel()
	if request.Header.Get("Content-Type") != "application/json" {
		t.Fatal("content-type lost", request.Header)
	}
	// Non-JSON content types stay rejected on GET.
	bad := `{"url":"https://example.com/resource","method":"GET","headers":{"Content-Type":"text/plain"}}`
	if _, cancel, err := buildPublicFetch(ctx, "example.com", bad); err == nil {
		cancel()
		t.Fatal("non-json content-type accepted")
	} else {
		cancel()
		var coded *fetchCodedError
		if !errors.As(err, &coded) || !strings.HasPrefix(coded.code, "DTV_FETCH_HEADER_NOT_APPROVED:") {
			t.Fatalf("want header code, got %v", err)
		}
	}
}

// Phase-6 regression: fetch failures carry a sanitized DTV_FETCH_* code
// through the JS rejection, without the request URL.
func TestFetchFailureCodeSurfacing(t *testing.T) {
	script := `module.exports.home=async()=>{await fetch("https://example.com/secret?token=abc",{headers:{"Cookie":"x"}});return {}}`
	raw, _ := json.Marshal(Request{Script: script, Method: "home", ApprovedDomains: []string{"example.com"}})
	_, err := EvaluateWithHost(context.Background(), raw, true, nil, &HostBridge{})
	if err == nil || !strings.Contains(err.Error(), "DTV_FETCH_HEADER_NOT_APPROVED") {
		t.Fatalf("want fetch code, got %v", err)
	}
	if strings.Contains(err.Error(), "token=") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("fetch failure leaked URL: %v", err)
	}
}

// Phase-6 regression: a host-provided transport performs approved-domain
// fetch (proxy/DNS behaviour of the application network stack) instead of
// the pinned public-IP dialer.
func TestHostTransportUsedForFetch(t *testing.T) {
	calls := 0
	transport := hostTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "example.com" {
			t.Fatal("unexpected host", r.URL.Host)
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Request:    r,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
		}, nil
	})
	script := `module.exports.home=async()=>{const r=await fetch("https://example.com/data",{headers:{"Content-Type":"application/json"}});return await r.json()}`
	raw, _ := json.Marshal(Request{Script: script, Method: "home", ApprovedDomains: []string{"example.com"}})
	got, err := EvaluateWithHost(context.Background(), raw, true, nil, &HostBridge{Transport: transport})
	if err != nil || got != `{"ok":true}` || calls != 1 {
		t.Fatalf("host transport fetch: %q %v calls=%d", got, err, calls)
	}
}

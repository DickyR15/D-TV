package jsworker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fetchSummaryFixtureTransport func(*http.Request) (*http.Response, error)

func (fixture fetchSummaryFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return fixture(req)
}

func TestFetchSummaryReportsEmptyBodyBeforeJSRejection(t *testing.T) {
	const script = `module.exports.detail=async()=>{const r=await fetch("https://example.com/novel/player/video_detail/v1/?token=private-test-value");if(!(await r.text()).trim())throw Object.assign(new Error("secret fixture response text"),{code:"EMPTY_RESPONSE"});return {list:[]}}`
	input, err := json.Marshal(Request{Script: script, Method: "detail", ApprovedDomains: []string{"example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	var observed []FetchSummary
	host := &HostBridge{
		Transport: fetchSummaryFixtureTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200, Header: make(http.Header),
				Body: io.NopCloser(strings.NewReader(" \n")), Request: req,
			}, nil
		}),
		OnFetchSummary: func(summary FetchSummary) { observed = append(observed, summary) },
	}
	_, err = EvaluateWithHost(context.Background(), input, true, nil, host)
	if err == nil || !strings.Contains(err.Error(), "EMPTY_RESPONSE") ||
		strings.Contains(err.Error(), "secret fixture") {
		t.Fatalf("expected sanitized promise rejection; got %v", err)
	}
	if len(observed) != 1 {
		t.Fatalf("expected exactly one observation, got %d", len(observed))
	}
	got := observed[0]
	if got.Path != "/novel/player/video_detail/v1/" || got.Status != 200 ||
		got.BodyBytes != 2 || !got.BlankBody || got.ErrorCode != "" {
		t.Fatalf("incorrect empty response observation: %+v", got)
	}
}

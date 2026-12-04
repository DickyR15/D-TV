package core

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCatPawReviewDownloadDiagnostics(t *testing.T) {
	const address = "https://modules.example.test/v1/modules/hongguo/latest.json"
	for _, tt := range []struct {
		name string
		address string
		status int
		body string
		network error
		want string
	}{
		{name: "missing endpoint", address: address, status: 404, want: "http_rejected http_status=404"},
		{name: "redirect denied", address: address, status: 302, want: "http_rejected http_status=302"},
		{name: "network error redacted", address: address, network: errors.New("private request value"), want: "network_failed"},
		{name: "invalid package", address: address, status: 200, body: "{invalid}", want: "source_verification_failed"},
		{name: "insecure address", address: "http://modules.example.test/v1/modules/hongguo/latest.json", want: "invalid_endpoint"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := &http.Client{Transport: manifestV1FixtureTransport(func(req *http.Request) (*http.Response,error) {
				if tt.network != nil {
					return nil, tt.network
				}
				return &http.Response{StatusCode:tt.status, Header:http.Header{"Location":[]string{"https://other.example.test/"}}, Body:io.NopCloser(strings.NewReader(tt.body))},nil
			})}
			err := downloadHongguoCatPawReview(context.Background(),client,nil,tt.address,t.TempDir())
			if err == nil || catPawReviewFailureCode(err) != tt.want {
				t.Fatalf("diagnostic mismatch: got %q, want %q", catPawReviewFailureCode(err), tt.want)
			}
		})
	}
}

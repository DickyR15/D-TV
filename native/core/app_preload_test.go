package core

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Phase 12: warming must not block the prepared plan. The upstream fetch
// below blocks until released; startPreloadWarming has to return at once,
// the warmed prefix must land in the same stream session afterwards, and
// releasing the session must cancel a still-blocked warming fetch.
func TestStartPreloadWarmingIsAsyncAndCancellable(t *testing.T) {
	releaseFetch := make(chan struct{})
	fetchStarted := make(chan struct{}, 1)
	transport := nativeStreamRoundTripperFunc(func(request *http.Request) (*http.Response, error) {
		select {
		case fetchStarted <- struct{}{}:
		default:
		}
		select {
		case <-releaseFetch:
		case <-request.Context().Done():
			return nil, request.Context().Err()
		}
		body := "0123456789"
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"video/mp4"}, "ETag": []string{`"v1"`}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    request,
		}, nil
	})
	downloader := &Downloader{client: &http.Client{Transport: transport}}
	sessionCtx, sessionCancel := context.WithCancel(context.Background())
	session := &nativeStreamSession{
		origin: "http://127.0.0.1:9",
		assets: map[string]nativeStreamAsset{
			"v.mp4": {address: "https://cdn.example.test/v.mp4", contentType: "video/mp4"},
		},
		ctx:    sessionCtx,
		cancel: sessionCancel,
	}
	stream := &nativeStreamServer{
		downloader: downloader,
		sessions:   map[string]*nativeStreamSession{"tok": session},
	}
	engine := &nativeEngine{
		stream:    stream,
		playbacks: map[string]nativePlaybackChoice{"plan-session": {streamSession: "tok"}},
	}
	plan := nativePlan{Session: "plan-session", URL: "http://127.0.0.1:9/tok/v.mp4"}

	started := time.Now()
	if !engine.startPreloadWarming(context.Background(), plan, 0) {
		t.Fatal("warming was not launched")
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("startPreloadWarming blocked for %s on a hung upstream", elapsed)
	}
	select {
	case <-fetchStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("background warming fetch never started")
	}
	// Releasing the session cancels the blocked warming fetch.
	sessionCancel()
	deadline := time.Now().Add(2 * time.Second)
	for {
		session.mu.Lock()
		warmed := len(session.assets["v.mp4"].data)
		session.mu.Unlock()
		if warmed != 0 {
			t.Fatalf("cancelled warming stored %d bytes", warmed)
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A warming fetch that completes stores the prefix in the session.
	close(releaseFetch)
	sessionCtx2, sessionCancel2 := context.WithCancel(context.Background())
	defer sessionCancel2()
	session.ctx, session.cancel = sessionCtx2, sessionCancel2
	if !engine.startPreloadWarming(context.Background(), plan, 0) {
		t.Fatal("second warming was not launched")
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		session.mu.Lock()
		warmed := len(session.assets["v.mp4"].data)
		session.mu.Unlock()
		if warmed == 10 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("warmed prefix = %d bytes, want 10", warmed)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Unknown sessions launch nothing.
	if engine.startPreloadWarming(context.Background(), nativePlan{Session: "missing"}, 0) {
		t.Fatal("warming launched for an unknown session")
	}
}

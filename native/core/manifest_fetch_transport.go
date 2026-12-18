package core

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Manifest preset modules fetch through the application transport. This
// wrapper adds the rate-limit behaviour the modules cannot implement
// themselves (their fetch is synchronous and per-call):
//
//   - jisuzhuiju is throttled to one in-flight request with an 800ms
//     minimum start interval: the site answers bursts with HTTP 429,
//     and the catalog 全部 aggregation plus per-line resolveMedia would
//     otherwise fire several requests at once. Other manifest sources
//     keep full concurrency so kkys/fourkvm speed does not regress.
//   - A foreground GET answered 429/503 is retried at most twice.
//     Retry-After is honoured only when it asks for <=15s; a longer
//     server-requested wait is returned to the module immediately as a
//     formal rate-limit error instead of stalling playback resolve.
//     Without the header the waits are 2s then 5s, plus jitter.
//   - Background/preload requests never retry: they fail fast so a
//     speculative fetch cannot hold the gate or delay the foreground.
//
// The jisu gate is held across a retry wait on purpose: the whole
// source is rate-limited, so queued requests would only earn their own
// 429 if released early.
const (
	manifestFetchMaxRetries   = 2
	manifestFetchMaxRetryWait = 15 * time.Second
	jisuFetchMinInterval      = 800 * time.Millisecond
)

var manifestFetchRetryWaits = []time.Duration{2 * time.Second, 5 * time.Second}

type manifestSourceGate struct {
	sem       chan struct{}
	mu        sync.Mutex
	lastStart time.Time
	interval  time.Duration
}

var manifestSourceGates sync.Map // source -> *manifestSourceGate

func manifestGateFor(source string) *manifestSourceGate {
	if source != sourceJisu {
		return nil
	}
	gate, _ := manifestSourceGates.LoadOrStore(source, &manifestSourceGate{
		sem:      make(chan struct{}, 1),
		interval: jisuFetchMinInterval,
	})
	return gate.(*manifestSourceGate)
}

func (gate *manifestSourceGate) acquire(ctx context.Context) (func(), error) {
	select {
	case gate.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	release := func() { <-gate.sem }
	gate.mu.Lock()
	wait := time.Until(gate.lastStart.Add(gate.interval))
	gate.mu.Unlock()
	if wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			release()
			return nil, ctx.Err()
		}
	}
	gate.mu.Lock()
	gate.lastStart = time.Now()
	gate.mu.Unlock()
	return release, nil
}

type manifestFetchTransport struct {
	base   http.RoundTripper
	source string
	gate   *manifestSourceGate
	// wait is injectable for tests; nil uses a real timer.
	wait func(ctx context.Context, delay time.Duration) error
}

func wrapManifestFetchTransport(base http.RoundTripper, source string) http.RoundTripper {
	if base == nil {
		return nil
	}
	return &manifestFetchTransport{base: base, source: source, gate: manifestGateFor(source)}
}

func (transport *manifestFetchTransport) sleep(ctx context.Context, delay time.Duration) error {
	if transport.wait != nil {
		return transport.wait(ctx, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// manifestRetryWait decides the wait before the next attempt. ok=false
// means do not retry (server asked for a longer wait than we accept).
func manifestRetryWait(response *http.Response, attempt int) (wait time.Duration, ok bool) {
	if header := response.Header.Get("Retry-After"); header != "" {
		if seconds, err := strconv.Atoi(header); err == nil {
			wait = time.Duration(seconds) * time.Second
		} else if until, err := http.ParseTime(header); err == nil {
			wait = time.Until(until)
		} else {
			wait = -1
		}
		if wait < 0 || wait > manifestFetchMaxRetryWait {
			return 0, false
		}
		return wait + time.Duration(rand.Int64N(int64(250*time.Millisecond))), true
	}
	base := manifestFetchRetryWaits[min(attempt, len(manifestFetchRetryWaits)-1)]
	return base + time.Duration(rand.Int64N(int64(500*time.Millisecond))), true
}

func (transport *manifestFetchTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	ctx := request.Context()
	if transport.gate != nil {
		release, err := transport.gate.acquire(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	background, _ := ctx.Value(backgroundCatalogKey{}).(bool)
	for attempt := 0; ; attempt++ {
		attemptRequest := request
		if attempt > 0 {
			attemptRequest = request.Clone(ctx)
		}
		response, err := transport.base.RoundTrip(attemptRequest)
		if err != nil || background || request.Method != http.MethodGet ||
			attempt >= manifestFetchMaxRetries ||
			(response.StatusCode != http.StatusTooManyRequests &&
				response.StatusCode != http.StatusServiceUnavailable) {
			return response, err
		}
		wait, ok := manifestRetryWait(response, attempt)
		if !ok {
			return response, nil
		}
		if deadline, hasDeadline := ctx.Deadline(); hasDeadline &&
			time.Until(deadline) <= wait {
			// The caller's budget cannot cover the wait; hand the
			// rate-limit response to the module for a formal error.
			return response, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024))
		_ = response.Body.Close()
		if err := transport.sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

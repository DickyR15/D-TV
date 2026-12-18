package core

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

// Manifest preset modules fetch through the application transport. This
// wrapper adds the rate-limit behaviour the modules cannot implement
// themselves (their fetch is synchronous and per-call): a foreground
// GET answered 429/503 is retried at most twice, honouring Retry-After
// only when it asks for <=15s; a longer server-requested wait is
// returned to the module immediately as a formal rate-limit error
// instead of stalling playback resolve. Without the header the waits
// are 2s then 5s, plus jitter. Background/preload requests never
// retry: they fail fast so a speculative fetch cannot delay the
// foreground.
const (
	manifestFetchMaxRetries   = 2
	manifestFetchMaxRetryWait = 15 * time.Second
)

var manifestFetchRetryWaits = []time.Duration{2 * time.Second, 5 * time.Second}

type manifestFetchTransport struct {
	base   http.RoundTripper
	source string
	// wait is injectable for tests; nil uses a real timer.
	wait func(ctx context.Context, delay time.Duration) error
}

func wrapManifestFetchTransport(base http.RoundTripper, source string) http.RoundTripper {
	if base == nil {
		return nil
	}
	return &manifestFetchTransport{base: base, source: source}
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

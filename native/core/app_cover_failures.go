package core

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const nativeCoverFailureCacheFile = "failures-v1.json"

// nativeCoverBusyCooldown bounds how long a transient busy-host
// failure (reset/EOF/hang/5xx) suppresses retries. 90s turned one
// busy edge node into a grid of title-only cards with no automatic
// recovery (the UI does not auto-retry a cooldown answer); 20s
// still bounds hammering while letting the card recover in place.
// Rate limiting (429) and policy/permanent answers keep their
// longer, deliberate cooldowns.
const nativeCoverBusyCooldown = 20 * time.Second
const nativeCoverFailureCacheMaxBytes = 1 << 20

type nativeCoverHTTPStatusError struct{ StatusCode int }

func (err *nativeCoverHTTPStatusError) Error() string {
	return fmt.Sprintf("海報伺服器回應 HTTP %d", err.StatusCode)
}

func nativeCoverFailureCooldown(err error) time.Duration {
	var statusErr *nativeCoverHTTPStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.StatusCode {
		case 404, 410:
			return 30 * time.Minute
		case 401, 403:
			return 5 * time.Minute
		case 429:
			return 2 * time.Minute
		default:
			if statusErr.StatusCode >= 500 && statusErr.StatusCode <= 599 {
				return nativeCoverBusyCooldown
			}
		}
	}
	return nativeCoverBusyCooldown
}

func nativeCoverFailureKey(address, referer string) string {
	sum := sha256.Sum256([]byte(address + "\x00" + referer))
	return hex.EncodeToString(sum[:])
}

func (cache *nativeCoverCache) loadCoverFailures() {
	if cache == nil || cache.directory == "" {
		return
	}
	file, err := os.Open(filepath.Join(cache.directory, nativeCoverFailureCacheFile))
	if err != nil {
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, nativeCoverFailureCacheMaxBytes+1))
	if err != nil || len(body) == 0 || len(body) > nativeCoverFailureCacheMaxBytes {
		return
	}
	var saved map[string]time.Time
	if json.Unmarshal(body, &saved) != nil {
		return
	}
	now := time.Now()
	for key, until := range saved {
		if len(key) != 64 || !until.After(now) || until.After(now.Add(31*24*time.Hour)) {
			continue
		}
		if _, err := hex.DecodeString(key); err == nil {
			cache.failures[key] = until
		}
	}
}

// persistCoverFailuresLocked stores only short-lived URL+Referer hashes and
// expiry timestamps. It never writes the original poster URLs or credentials.
func (cache *nativeCoverCache) persistCoverFailuresLocked() {
	if cache == nil || cache.directory == "" {
		return
	}
	now := time.Now()
	for key, until := range cache.failures {
		if !until.After(now) {
			delete(cache.failures, key)
		}
	}
	path := filepath.Join(cache.directory, nativeCoverFailureCacheFile)
	if len(cache.failures) == 0 {
		_ = os.Remove(path)
		return
	}
	body, err := json.Marshal(cache.failures)
	if err != nil || len(body) > nativeCoverFailureCacheMaxBytes {
		return
	}
	if os.MkdirAll(cache.directory, 0700) != nil {
		return
	}
	_ = nativeDownloadWrite(path, body)
}

func (cache *nativeCoverCache) coverOnCooldown(address, referer string) bool {
	key := nativeCoverFailureKey(address, referer)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	until, found := cache.failures[key]
	if !found {
		return false
	}
	if time.Now().Before(until) {
		return true
	}
	delete(cache.failures, key)
	cache.persistCoverFailuresLocked()
	return false
}

// nativeCoverTransientError reports failures worth an immediate retry:
// timeouts, network errors, 429 and 5xx. Permanent HTTP answers
// (401/403/404/410) and validation failures are not transient.
func nativeCoverTransientError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var statusErr *nativeCoverHTTPStatusError
	if errors.As(err, &statusErr) {
		return statusErr.StatusCode == 429 ||
			statusErr.StatusCode >= 500 && statusErr.StatusCode <= 599
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var networkErr net.Error
	return errors.As(err, &networkErr)
}

func isPermanentMissingCover(err error) bool {
	var statusErr *nativeCoverHTTPStatusError
	return errors.As(err, &statusErr) && (statusErr.StatusCode == 404 || statusErr.StatusCode == 410)
}

func (cache *nativeCoverCache) noteCoverFailure(address, referer string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	key := nativeCoverFailureKey(address, referer)
	now := time.Now()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.failures == nil {
		cache.failures = make(map[string]time.Time)
	}
	if len(cache.failures) >= 4096 {
		for candidate, until := range cache.failures {
			if !now.Before(until) {
				delete(cache.failures, candidate)
			}
		}
		if len(cache.failures) >= 4096 {
			var oldestKey string
			var oldest time.Time
			for candidate, until := range cache.failures {
				if oldestKey == "" || until.Before(oldest) {
					oldestKey, oldest = candidate, until
				}
			}
			delete(cache.failures, oldestKey)
		}
	}
	cache.failures[key] = now.Add(nativeCoverFailureCooldown(err))
	cache.persistCoverFailuresLocked()
}

func (cache *nativeCoverCache) clearCoverFailure(address, referer string) {
	key := nativeCoverFailureKey(address, referer)
	cache.mu.Lock()
	if _, found := cache.failures[key]; found {
		delete(cache.failures, key)
		cache.persistCoverFailuresLocked()
	}
	cache.mu.Unlock()
}

// nativeCoverNodeKey groups requests by image host, so a transient outage on a
// CDN edge is not retried independently for every poster URL.
func nativeCoverNodeKey(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
}

// Only host-wide failures cool a node. 404/410 and hotlink 401/403 remain
// URL+Referer scoped because they can describe one image or one access policy.
func nativeCoverNodeCooldown(err error) time.Duration {
	if err == nil || errors.Is(err, context.Canceled) {
		return 0
	}
	var statusErr *nativeCoverHTTPStatusError
	if errors.As(err, &statusErr) {
		switch {
		case statusErr.StatusCode == 429:
			return 2 * time.Minute
		case statusErr.StatusCode >= 500 && statusErr.StatusCode <= 599:
			return nativeCoverBusyCooldown
		default:
			return 0
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return nativeCoverBusyCooldown
	}
	if nativeCoverEOFOrTLSError(err) {
		return nativeCoverBusyCooldown
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) {
		return nativeCoverBusyCooldown
	}
	return 0
}

// nativeCoverEOFOrTLSError reports connection-level EOF/TLS failures.
// These almost always mean the edge node itself is broken (not one
// poster), so they cool the node after fewer consecutive failures.
func nativeCoverEOFOrTLSError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var recordErr tls.RecordHeaderError
	if errors.As(err, &recordErr) {
		return true
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return true
	}
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) {
		return true
	}
	var authorityErr x509.UnknownAuthorityError
	if errors.As(err, &authorityErr) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unexpected eof") ||
		strings.HasSuffix(strings.TrimSpace(message), ": eof") ||
		strings.Contains(message, "tls:") ||
		strings.Contains(message, "x509:")
}

// nativeCoverNodeStreakThreshold is how many consecutive host-wide
// failures cool a node: two for EOF/TLS edge breakage, three otherwise
// so one slow response never blanks every poster on a host.
func nativeCoverNodeStreakThreshold(err error) int {
	if nativeCoverEOFOrTLSError(err) {
		return 2
	}
	return 3
}

func (cache *nativeCoverCache) coverNodeOnCooldown(address string) bool {
	if cache == nil {
		return false
	}
	key := nativeCoverNodeKey(address)
	if key == "" || key == "wsrv.nl" {
		// The shared image proxy serves every origin through one host;
		// cooling it would blank all proxied posters at once, and its
		// per-URL failure cooldown already bounds retries.
		return false
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	until, found := cache.nodeFailures[key]
	if !found {
		return false
	}
	if time.Now().Before(until) {
		return true
	}
	delete(cache.nodeFailures, key)
	return false
}

func (cache *nativeCoverCache) noteCoverNodeFailure(address string, err error) {
	if cache == nil || err == nil || errors.Is(err, context.Canceled) {
		return
	}
	key := nativeCoverNodeKey(address)
	cooldown := nativeCoverNodeCooldown(err)
	if key == "" || key == "wsrv.nl" || cooldown <= 0 {
		return
	}
	now := time.Now()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.nodeFailures == nil {
		cache.nodeFailures = make(map[string]time.Time)
	}
	if cache.nodeStreaks == nil {
		cache.nodeStreaks = make(map[string]int)
	}
	// One slow edge response must not blank every poster on the host:
	// cool the node only after a short streak of consecutive failures
	// (two for EOF/TLS, three otherwise). A success
	// (clearCoverNodeFailure) resets the streak.
	cache.nodeStreaks[key]++
	if cache.nodeStreaks[key] < nativeCoverNodeStreakThreshold(err) {
		return
	}
	if len(cache.nodeFailures) >= 256 {
		for candidate, until := range cache.nodeFailures {
			if !now.Before(until) {
				delete(cache.nodeFailures, candidate)
			}
		}
		if len(cache.nodeFailures) >= 256 {
			var oldestKey string
			var oldest time.Time
			for candidate, until := range cache.nodeFailures {
				if oldestKey == "" || until.Before(oldest) {
					oldestKey, oldest = candidate, until
				}
			}
			delete(cache.nodeFailures, oldestKey)
		}
	}
	cache.nodeFailures[key] = now.Add(cooldown)
}

func (cache *nativeCoverCache) clearCoverNodeFailure(address string) {
	if cache == nil {
		return
	}
	key := nativeCoverNodeKey(address)
	if key == "" {
		return
	}
	cache.mu.Lock()
	delete(cache.nodeFailures, key)
	delete(cache.nodeStreaks, key)
	cache.mu.Unlock()
}

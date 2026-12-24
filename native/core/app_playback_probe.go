package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Route probing is only a ranking hint (phase 11). Up to 8 same-quality
// routes are probed concurrently within a 2.5s total budget; each HLS route
// must serve both its playlist and the first segment (Range 32KB), because
// a live playlist on a dead segment CDN was the common failure. Waiting
// stops once 2 routes are proven, or 800ms after start when at least one
// route is proven, so a stalled backup cannot hold first-frame startup.
// Proven-dead routes (HTTP 404/410 or truncated/EOF body) are removed from
// the candidate list unless every route is dead, in which case the original
// order is kept for real playback failover.
const nativePlaybackRouteProbeTimeout = 2500 * time.Millisecond

// Individual probes may run past the ranking wait budget in the background
// purely to record host health for the next resolve; ranking itself never
// waits longer than nativePlaybackRouteProbeTimeout.
const nativePlaybackRouteProbeBackgroundTimeout = 6 * time.Second
const nativePlaybackRouteProbeLimit = 8
const nativePlaybackRouteProbeBytes = 64 * 1024
const nativePlaybackRouteProbeSegmentBytes = 32 * 1024
const nativePlaybackRouteProbeWaitWindow = 800 * time.Millisecond
const nativePlaybackRouteProbePlaylistBytes = 256 * 1024

// Red Fruit now uses the same bounded CDN transport ranking after a
// successful media resolve. This probe measures bytes only; it does not
// validate playback entitlement or decode encrypted media. Other sources
// retain their original startup policy.
func nativePlaybackRouteProbeEnabled(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceIkanBot, sourcePPP, sourceDuoduo, sourceHongguo, sourceKKYS, sourceMaple:
		// 楓林網 (2026-12-22 speed): up to eight same-episode site
		// lines ride as routes, but maple was missing here, so a
		// line whose playlist answered yet whose segments refused
		// was only discovered by the player's 8s startup stall,
		// one line at a time. The bounded parallel probe (8 routes,
		// 800ms wait window / 2 proven, 2.5s budget, playlist +
		// first segment) now ranks a proven line first and keeps
		// the rest as labelled fallbacks; proven-dead routes are
		// dropped only when another route survives.
		return true
	default:
		return false
	}
}

type nativePlaybackRouteProbeResult struct {
	index          int
	host           string
	latency        time.Duration
	segmentLatency time.Duration
	status         int
	bytes          int
	probeTimedOut  bool
	dead           bool
	err            error
}

var errNativePlaybackProbeBudgetExceeded = errors.New("playback route probe budget exceeded")

func nativePlaybackProbeError(parent, probe context.Context, err error) error {
	if err != nil && parent.Err() == nil && probe.Err() == context.DeadlineExceeded && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", errNativePlaybackProbeBudgetExceeded, err)
	}
	return err
}

// Put same-quality CDN fallbacks on distinct hosts before retrying a slow origin.
func diversifyNativePlaybackRoutesByHost(routes []providerMedia) []providerMedia {
	seen := make(map[string]bool, len(routes))
	unique := make([]providerMedia, 0, len(routes))
	repeated := make([]providerMedia, 0, len(routes))
	for _, media := range routes {
		host := ""
		if parsed, err := url.Parse(media.URL); err == nil {
			host = strings.ToLower(parsed.Host)
		}
		if host == "" || seen[host] {
			repeated = append(repeated, media)
			continue
		}
		seen[host] = true
		unique = append(unique, media)
	}
	return append(unique, repeated...)
}

// orderNativePlaybackRoutesByHealth applies the persisted per-host health
// table (source|media|host) so a host proven dead on another title starts
// behind hosts proven alive, before any probing happens.
func (engine *nativeEngine) orderNativePlaybackRoutesByHealth(source string, routes []providerMedia) []providerMedia {
	if engine.downloader == nil || source == "" || len(routes) < 2 {
		return routes
	}
	urls := make([]string, 0, len(routes))
	for _, media := range routes {
		urls = append(urls, media.URL)
	}
	ordered := engine.downloader.orderProviderEndpoints(source, "media", urls)
	queues := make(map[string][]providerMedia, len(routes))
	for _, media := range routes {
		queues[media.URL] = append(queues[media.URL], media)
	}
	out := make([]providerMedia, 0, len(routes))
	for _, address := range ordered {
		queue := queues[address]
		if len(queue) == 0 {
			continue
		}
		out = append(out, queue[0])
		queues[address] = queue[1:]
	}
	if len(out) != len(routes) {
		return routes
	}
	return out
}

// rankNativePlaybackRoutes performs a small, concurrent HTTP probe of the
// highest-quality alternatives before playback starts. It only reorders (or
// drops proven-dead) candidates within that quality, preserving quality
// preference and fallback availability. This measures media response, not
// ICMP reachability.
func (engine *nativeEngine) rankNativePlaybackRoutes(
	ctx context.Context,
	choice nativePlaybackChoice,
	task Task,
) nativePlaybackChoice {
	if engine.downloader == nil || engine.downloader.client == nil || len(choice.media) < 2 {
		return choice
	}

	bestQuality := choice.media[0].Quality
	topQualityCount := 0
	for _, media := range choice.media {
		if media.Quality != bestQuality {
			break
		}
		topQualityCount++
	}
	if topQualityCount < 2 {
		return choice
	}
	source := sourceFromDramaID(task.DramaID)

	// Keep recently failed CDN hosts behind unpenalized hosts even after a
	// fresh online resolve returns the same set of signed URLs, and order
	// the healthy set by persisted host health.
	lowerQuality := append([]providerMedia(nil), choice.media[topQualityCount:]...)
	topRoutes := diversifyNativePlaybackRoutesByHost(choice.media[:topQualityCount])
	healthyRoutes := make([]providerMedia, 0, len(topRoutes))
	coolingRoutes := make([]providerMedia, 0, len(topRoutes))
	for _, media := range topRoutes {
		if engine.downloader.nativeStreamHostCoolingDown(media.URL) {
			coolingRoutes = append(coolingRoutes, media)
		} else {
			healthyRoutes = append(healthyRoutes, media)
		}
	}
	healthyRoutes = engine.orderNativePlaybackRoutesByHealth(source, healthyRoutes)
	choice.media = append(append(healthyRoutes, coolingRoutes...), lowerQuality...)
	// Cooling hosts do not consume parallel probe slots when enough
	// healthy routes exist: probing known-dead hosts alongside live ones
	// only adds contention that pushes live probes past the budget.
	probeCount := min(topQualityCount, nativePlaybackRouteProbeLimit)
	if len(healthyRoutes) >= 2 {
		probeCount = min(len(healthyRoutes), nativePlaybackRouteProbeLimit)
	}

	wasCooling := make(map[int]bool, probeCount)
	for index := 0; index < probeCount; index++ {
		wasCooling[index] = engine.downloader.nativeStreamHostCoolingDown(choice.media[index].URL)
	}

	resultsChannel := make(chan nativePlaybackRouteProbeResult, probeCount)
	probeCtx, cancelProbes := context.WithCancel(ctx)
	for index := 0; index < probeCount; index++ {
		index := index
		media := choice.media[index]
		go func() {
			result := engine.downloader.probeNativePlaybackRoute(probeCtx, media)
			result.index = index
			resultsChannel <- result
		}()
	}
	results := make([]nativePlaybackRouteProbeResult, 0, probeCount)
	resultsByIndex := make(map[int]nativePlaybackRouteProbeResult, probeCount)
	successes := 0
	waitWindowElapsed := false
	waitTimer := time.NewTimer(nativePlaybackRouteProbeWaitWindow)
	defer waitTimer.Stop()
	budgetTimer := time.NewTimer(nativePlaybackRouteProbeTimeout)
	defer budgetTimer.Stop()
	// Stop waiting when 2 routes are proven, or when the 800ms window has
	// elapsed with at least one proven route; slower alternatives remain
	// available as fallbacks. With no proven route yet, wait for the full
	// 2.5s budget so a merely slow first route can still win.
	completed := 0
probeResults:
	for completed < probeCount {
		select {
		case result := <-resultsChannel:
			completed++
			results = append(results, result)
			resultsByIndex[result.index] = result
			if result.err == nil {
				successes++
				// A successful media probe means this host has recovered.
				engine.downloader.clearNativeStreamHostFailure(choice.media[result.index].URL)
				wasCooling[result.index] = false
				if successes >= 2 || waitWindowElapsed {
					break probeResults
				}
				continue
			}
			if result.probeTimedOut {
				// A probe has a deliberately short budget. Expiring that
				// budget is evidence that this route is slow, not that the
				// CDN is dead; keep it behind responsive/untested routes
				// for this resolution without suppressing it across later
				// episodes.
			} else if ctx.Err() == nil {
				reason := nativeStreamError(result.err)
				if result.status == http.StatusTooManyRequests || result.status >= http.StatusInternalServerError {
					reason = "upstream_http"
				}
				engine.downloader.rememberNativeStreamHostFailure(choice.media[result.index].URL, reason)
			}
			wasCooling[result.index] = engine.downloader.nativeStreamHostCoolingDown(choice.media[result.index].URL)
		case <-waitTimer.C:
			waitWindowElapsed = true
			if successes >= 1 {
				break probeResults
			}
		case <-budgetTimer.C:
			break probeResults
		case <-ctx.Done():
			break probeResults
		}
	}
	if completed < probeCount {
		if ctx.Err() != nil {
			cancelProbes()
		} else {
			// Let unfinished probes complete in the background (bounded
			// by their own timeout) and record host health; canceling
			// them would throw away exactly the slow-host evidence the
			// health table needs.
			remaining := probeCount - completed
			mediaSnapshot := append([]providerMedia(nil), choice.media[:probeCount]...)
			go func() {
				defer cancelProbes()
				for i := 0; i < remaining; i++ {
					result := <-resultsChannel
					if result.probeTimedOut || ctx.Err() != nil {
						continue
					}
					address := mediaSnapshot[result.index].URL
					if result.err == nil {
						engine.downloader.clearNativeStreamHostFailure(address)
					} else {
						reason := nativeStreamError(result.err)
						if result.status == http.StatusTooManyRequests || result.status >= http.StatusInternalServerError {
							reason = "upstream_http"
						}
						engine.downloader.rememberNativeStreamHostFailure(address, reason)
					}
					if source != "" {
						latency := result.segmentLatency
						if latency <= 0 {
							latency = result.latency
						}
						engine.downloader.recordProviderEndpoint(source, "media", address, latency, result.err)
					}
				}
			}()
		}
	} else {
		cancelProbes()
	}

	// Write probe outcomes back into the persisted host-health table so the
	// next title/episode starts from this evidence. Budget timeouts and
	// probes canceled after another route won are not host failures.
	if source != "" && ctx.Err() == nil {
		for _, result := range results {
			if result.probeTimedOut {
				continue
			}
			latency := result.segmentLatency
			if latency <= 0 {
				latency = result.latency
			}
			engine.downloader.recordProviderEndpoint(source, "media", choice.media[result.index].URL, latency, result.err)
		}
	}

	// Rank the entire preferred-quality tier, not just the routes we probed.
	// A candidate that just timed out must not immediately remain first; an
	// untested alternative is safer to try next. Never move a lower quality
	// up. Proven-dead routes are removed unless every top route is dead.
	rankedPosition := make(map[int]int, topQualityCount)
	if ctx.Err() == nil {
		deadCount := 0
		for _, result := range results {
			if result.dead {
				deadCount++
			}
		}
		allDead := deadCount == topQualityCount
		order := make([]int, 0, topQualityCount)
		for index := 0; index < topQualityCount; index++ {
			if result, probed := resultsByIndex[index]; probed && result.dead && !allDead {
				rankedPosition[index] = -1
				continue
			}
			order = append(order, index)
		}
		if allDead {
			// Keep the original order; playback failover still gets its
			// chance in case the probe verdict was transient.
			for position, originalIndex := range order {
				rankedPosition[originalIndex] = position
			}
		} else {
			routeClass := func(index int) int {
				result, probed := resultsByIndex[index]
				if probed && result.err == nil {
					return 0 // proven responsive (playlist + first segment)
				}
				if !probed {
					return 1 // not yet tested; prefer over a known failure
				}
				if wasCooling[index] {
					return 3 // transient connection/transport failure
				}
				return 2 // non-transient response failure, such as an HTTP denial
			}
			sort.SliceStable(order, func(i, j int) bool {
				leftIndex, rightIndex := order[i], order[j]
				leftClass, rightClass := routeClass(leftIndex), routeClass(rightIndex)
				if leftClass != rightClass {
					return leftClass < rightClass
				}
				left, leftProbed := resultsByIndex[leftIndex]
				right, rightProbed := resultsByIndex[rightIndex]
				if leftClass == 0 && leftProbed && rightProbed {
					if wasCooling[leftIndex] != wasCooling[rightIndex] {
						return !wasCooling[leftIndex]
					}
					leftLatency := left.segmentLatency
					if leftLatency <= 0 {
						leftLatency = left.latency
					}
					rightLatency := right.segmentLatency
					if rightLatency <= 0 {
						rightLatency = right.latency
					}
					if leftLatency != rightLatency {
						return leftLatency < rightLatency
					}
				}
				return leftIndex < rightIndex
			})
			rankedTop := make([]providerMedia, 0, len(order))
			for position, originalIndex := range order {
				rankedTop = append(rankedTop, choice.media[originalIndex])
				rankedPosition[originalIndex] = position
			}
			choice.media = append(rankedTop, lowerQuality...)
		}
	}

	for _, result := range results {
		state := "ok"
		reason := ""
		if result.err != nil {
			state = "failed"
			reason = nativeStreamError(result.err)
		}
		if result.dead {
			state = "dead"
		}
		ranked := result.index
		if value, ok := rankedPosition[result.index]; ok {
			ranked = value
		}
		engine.downloader.recordDiagnostic(diagnosticEvent{
			Level:      "info",
			Event:      "playback.route_probe",
			Source:     source,
			DramaID:    task.DramaID,
			DramaTitle: task.DramaTitle,
			Episode:    task.Index,
			Quality:    choice.media[min(max(ranked, 0), len(choice.media)-1)].Quality,
			Host:       result.host,
			Message: fmt.Sprintf(
				"state=%s original_route=%d ranked_route=%d media_ms=%d segment_ms=%d http=%d bytes=%d error=%s",
				state, result.index+1, ranked+1, result.latency.Milliseconds(),
				result.segmentLatency.Milliseconds(),
				result.status, result.bytes, reason,
			),
		})
	}
	return choice
}

// probeClient picks the same transport real playback will use for this
// route: StandardHTTP=false routes play through the dedicated stream
// client, so probing them through the general client measured the wrong
// path (and missed stream-transport-only failures/successes).
func (downloader *Downloader) probeClient(media providerMedia) *http.Client {
	if !media.StandardHTTP && downloader.streamClient != nil {
		return downloader.streamClient
	}
	return downloader.client
}

func nativePlaybackProbeDeadStatus(status int) bool {
	return status == http.StatusNotFound || status == http.StatusGone
}

func nativePlaybackProbeDeadError(err error) bool {
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}

// firstHLSPlaylistURI returns the first media/variant URI line of a playlist.
func firstHLSPlaylistURI(playlist string) string {
	for _, line := range strings.Split(playlist, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return line
	}
	return ""
}

// resolveNativePlaybackProbeURI resolves a playlist URI without rewriting
// its scheme: the probe must hit exactly what playback will hit.
func resolveNativePlaybackProbeURI(baseURL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	reference, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	if reference.IsAbs() {
		return reference.String()
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	return base.ResolveReference(reference).String()
}

func (downloader *Downloader) probeNativePlaybackRoute(
	parent context.Context,
	media providerMedia,
) nativePlaybackRouteProbeResult {
	result := nativePlaybackRouteProbeResult{}
	if !isProviderHTTPMediaURL(media.URL) {
		result.err = fmt.Errorf("invalid media URL")
		return result
	}
	parsed, err := url.Parse(media.URL)
	if err != nil {
		result.err = err
		return result
	}
	result.host = parsed.Hostname()
	ctx, cancel := context.WithTimeout(
		providerMediaContext(parent, media.credentials),
		nativePlaybackRouteProbeBackgroundTimeout,
	)
	defer cancel()
	client := downloader.probeClient(media)
	start := time.Now()
	isPlaylist := strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8")
	if !isPlaylist {
		status, size, err := downloader.probeNativePlaybackBytes(ctx, parent, client, media, media.URL, nativePlaybackRouteProbeBytes)
		result.latency = time.Since(start)
		result.segmentLatency = result.latency
		result.status, result.bytes, result.err = status, size, err
		result.probeTimedOut = errors.Is(err, errNativePlaybackProbeBudgetExceeded)
		result.dead = nativePlaybackProbeDeadStatus(status) || nativePlaybackProbeDeadError(err)
		return result
	}
	// Two-stage HLS validation: playlist, then the first segment. A master
	// playlist is followed one level to its first variant.
	address := media.URL
	for depth := 0; depth < 2; depth++ {
		status, body, finalURL, err := downloader.probeNativePlaybackPlaylist(ctx, parent, client, media, address)
		result.status = status
		result.bytes += len(body)
		if err != nil {
			result.latency = time.Since(start)
			result.err = err
			result.probeTimedOut = errors.Is(err, errNativePlaybackProbeBudgetExceeded)
			result.dead = nativePlaybackProbeDeadStatus(status) || nativePlaybackProbeDeadError(err)
			return result
		}
		uri := firstHLSPlaylistURI(body)
		if uri == "" {
			result.latency = time.Since(start)
			result.err = fmt.Errorf("HLS playlist has no media segment")
			return result
		}
		segmentURL := resolveNativePlaybackProbeURI(finalURL, uri)
		if !isProviderHTTPMediaURL(segmentURL) {
			result.latency = time.Since(start)
			result.err = fmt.Errorf("invalid HLS segment URL")
			return result
		}
		if strings.Contains(body, "#EXT-X-STREAM-INF") && depth == 0 {
			address = segmentURL
			continue
		}
		segmentStart := time.Now()
		status, size, err := downloader.probeNativePlaybackBytes(ctx, parent, client, media, segmentURL, nativePlaybackRouteProbeSegmentBytes)
		result.segmentLatency = time.Since(segmentStart)
		result.latency = time.Since(start)
		result.status, result.err = status, err
		result.bytes += size
		result.probeTimedOut = errors.Is(err, errNativePlaybackProbeBudgetExceeded)
		result.dead = nativePlaybackProbeDeadStatus(status) || nativePlaybackProbeDeadError(err)
		return result
	}
	result.latency = time.Since(start)
	result.err = fmt.Errorf("HLS playlist nesting too deep")
	return result
}

func (downloader *Downloader) probeNativePlaybackPlaylist(
	ctx, parent context.Context,
	client *http.Client,
	media providerMedia,
	address string,
) (int, string, string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, "", address, err
	}
	request.Header.Set("Referer", media.Referer)
	response, err := downloader.doMediaRequestWithClient(request, client)
	if err != nil {
		return 0, "", address, nativePlaybackProbeError(parent, ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return response.StatusCode, "", address, fmt.Errorf("media HTTP %d", response.StatusCode)
	}
	// Stream only until the first URI line: episode playlists can be tens
	// of KB, and the probe needs nothing past the first segment/variant.
	var body strings.Builder
	reader := bufio.NewReader(io.LimitReader(response.Body, nativePlaybackRouteProbePlaylistBytes))
	for body.Len() < nativePlaybackRouteProbePlaylistBytes {
		line, readErr := reader.ReadString('\n')
		body.WriteString(line)
		if firstHLSPlaylistURI(body.String()) != "" {
			break
		}
		if readErr != nil {
			if readErr == io.EOF && body.Len() > 0 {
				break
			}
			return response.StatusCode, "", address, nativePlaybackProbeError(parent, ctx, readErr)
		}
	}
	if !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(body.String(), "\ufeff")), "#EXTM3U") {
		return response.StatusCode, "", address, fmt.Errorf("invalid HLS playlist")
	}
	finalURL := address
	if response.Request != nil && response.Request.URL != nil {
		finalURL = response.Request.URL.String()
	}
	return response.StatusCode, body.String(), finalURL, nil
}

func (downloader *Downloader) probeNativePlaybackBytes(
	ctx, parent context.Context,
	client *http.Client,
	media providerMedia,
	address string,
	limit int,
) (int, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, 0, err
	}
	request.Header.Set("Referer", media.Referer)
	request.Header.Set("Range", fmt.Sprintf("bytes=0-%d", limit-1))
	response, err := downloader.doMediaRequestWithClient(request, client)
	if err != nil {
		return 0, 0, nativePlaybackProbeError(parent, ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return response.StatusCode, 0, fmt.Errorf("media HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(limit)))
	if err != nil {
		return response.StatusCode, len(body), nativePlaybackProbeError(parent, ctx, err)
	}
	if len(body) == 0 {
		return response.StatusCode, 0, fmt.Errorf("empty media response")
	}
	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	prefix := strings.ToLower(strings.TrimSpace(string(body)))
	if strings.Contains(contentType, "text/html") ||
		strings.Contains(contentType, "application/json") ||
		strings.HasPrefix(prefix, "<!doctype html") ||
		strings.HasPrefix(prefix, "<html") {
		return response.StatusCode, len(body), fmt.Errorf("non-media response")
	}
	return response.StatusCode, len(body), nil
}

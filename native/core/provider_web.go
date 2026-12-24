package core

import (
	"context"
	"errors"
	"fmt"
	htmlstd "html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type providerTextUserAgentKey struct{}
type providerTextNoCacheKey struct{}
type providerTextCookieKey struct{}

// Per-request fetch budget overrides (slow detail/play pages,
// Chen 2026-12-21: the default 12s x 3 attempts with backoff
// turned one slow page into ~41s before any fallback shape or
// line was even tried). Zero values keep the defaults.
type providerTextTimeoutKey struct{}
type providerTextAttemptsKey struct{}

var webProviderNumericID = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)

func webProviderInteger(value any, maximum int) (int, bool) {
	number, err := strconv.Atoi(nativeText(value))
	return number, err == nil && number >= 0 && number <= maximum
}

func providerHTMLAttr(node *html.Node, name string) string {
	if node != nil {
		for _, attribute := range node.Attr {
			if attribute.Key == name {
				return attribute.Val
			}
		}
	}
	return ""
}

func providerHTMLClass(node *html.Node, name string) bool {
	for _, value := range strings.Fields(providerHTMLAttr(node, "class")) {
		if value == name {
			return true
		}
	}
	return false
}

func providerHTMLNodes(root *html.Node, match func(*html.Node) bool) []*html.Node {
	var found []*html.Node
	if root == nil {
		return found
	}
	pending := []*html.Node{root}
	for len(pending) > 0 {
		node := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if match(node) {
			found = append(found, node)
		}
		for child := node.LastChild; child != nil; child = child.PrevSibling {
			pending = append(pending, child)
		}
	}
	return found
}

func providerHTMLFirstClass(root *html.Node, names ...string) *html.Node {
	for _, name := range names {
		matches := providerHTMLNodes(root, func(node *html.Node) bool {
			return providerHTMLClass(node, name)
		})
		if len(matches) > 0 {
			return matches[0]
		}
	}
	return nil
}

func providerHTMLText(root *html.Node) string {
	var text strings.Builder
	for _, node := range providerHTMLNodes(root, func(node *html.Node) bool {
		return node.Type == html.TextNode
	}) {
		if node.Parent != nil && (node.Parent.Data == "script" || node.Parent.Data == "style") {
			continue
		}
		text.WriteString(node.Data)
		text.WriteByte(' ')
	}
	return strings.Join(strings.Fields(text.String()), " ")
}

// providerHTMLPlainText converts provider synopsis fields to readable text.
// Providers commonly return either HTML fragments or HTML-escaped fragments;
// decoding once before parsing handles both without exposing markup tags.
func providerHTMLPlainText(raw string) string {
	raw = strings.TrimSpace(htmlstd.UnescapeString(raw))
	if raw == "" {
		return ""
	}
	document, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return strings.Join(strings.Fields(raw), " ")
	}
	return strings.TrimSpace(providerHTMLText(document))
}

func (d *Downloader) fetchProviderPage(ctx context.Context, address, referer, agent string) (*html.Node, string, error) {
	responses := &playbackResponseURLs{}
	ctx = context.WithValue(ctx, playbackResponseURLsKey{}, responses)
	if agent != "" {
		ctx = context.WithValue(ctx, providerTextUserAgentKey{}, agent)
	}
	body, err := d.fetchProviderText(ctx, address, referer)
	if err != nil {
		return nil, "", err
	}
	if len(body) > 4<<20 {
		return nil, "", errors.New("片源頁面過大")
	}
	if actual, found := responses.values.Load(address); found {
		address = actual.(string)
	}
	document, err := html.Parse(strings.NewReader(body))
	return document, address, err
}

// webProviderPreparePolicy bounds playlist pre-validation per source
// (phase 11): madou gets 8s x2 instead of 20s x2, chaoliu a single 6s
// attempt per line so hedged qualities are not stuck behind one slow line.
// kkys/xykk resolve up to ~8 lines per episode, so each line gets one
// bounded 7s attempt and the fallback loop moves on instead of retrying
// a dead CDN. The source id (never the display name — the manifest
// sources used to pass their Chinese name here, which silently disabled
// both the policy and host-health ordering/recording) also enables
// host-health recording for the attempt.
func webProviderPreparePolicy(sourceID string) (source string, timeout time.Duration, attempts int) {
	switch sourceID {
	case sourceMadou:
		return sourceMadou, 8 * time.Second, 2
	case sourceChaoliu:
		return sourceChaoliu, 6 * time.Second, 1
	case sourceKKYS, sourceXYKK, sourceNunuyy:
		return sourceID, 7 * time.Second, 1
	case sourceMaple:
		// 楓林網 speed (2026-12-22): playlist probes run in
		// parallel (see prepareMapleMediaParallel), so each one
		// gets a tighter 4s budget (was 8s sequential per line);
		// a playlist that cannot answer in 4s is not the fast
		// line anyway, and it stays reachable as a variant.
		// Two attempts: a transient disconnect retries once
		// (live 2026-12-24 《心機》幕雲線 playlist disconnected
		// 2 of 3 probes and answered the third, while the other
		// lines were definitively 403/404/dead — one attempt
		// failed the episode although a working line existed).
		// Definitive HTTP refusals never retry, and the parallel
		// grace window keeps a retrying line from gating a line
		// that already answered.
		return sourceID, 4 * time.Second, 2
	case sourceGimyAI:
		// Bounded playlist probe per line/referer route; a
		// refusing line falls to the next variant instead of
		// burning the default 20s x 2 per candidate. The second
		// attempt is only for a transient disconnect, never a
		// definitive refusal.
		return sourceID, 8 * time.Second, 2
	case "":
		return "", 20 * time.Second, 2
	default:
		return sourceID, 20 * time.Second, 2
	}
}

// providerTransientPlaylistError reports whether a playlist
// fetch failed in a way a single retry can plausibly fix: the
// CDN edge dropped/reset/refused the connection (live
// 2026-12-24: 楓林網《心機》the only answering line
// disconnected most probes). A definitive HTTP status
// (403/404/410 …) is a dead line: retrying it only delays the
// automatic switch to the next line.
func providerTransientPlaylistError(err error) bool {
	if err == nil {
		return false
	}
	var statusErr *playlistHTTPStatusError
	if errors.As(err, &statusErr) {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, fragment := range []string{
		"eof", "connection reset", "connection refused",
		"broken pipe", "server closed", "connection closed",
		"reset by peer", "unexpected end", "no route to host",
		"network is unreachable", "temporary failure",
	} {
		if strings.Contains(message, fragment) {
			return true
		}
	}
	return false
}

func (d *Downloader) prepareWebProviderMedia(ctx context.Context, media providerMedia, sourceID, sourceName string) (providerMedia, error) {
	address, err := url.Parse(media.URL)
	if err != nil || !isProviderHTTPMediaURL(media.URL) || address.User != nil {
		return providerMedia{}, fmt.Errorf("%s未提供有效的播放網址，請重新整理詳情後重試", sourceName)
	}
	if strings.HasSuffix(strings.ToLower(address.Path), ".m3u8") {
		if media.credentials != nil {
			ctx = providerMediaContext(ctx, media.credentials)
		}
		source, timeout, attempts := webProviderPreparePolicy(sourceID)
		// Bound each playlist attempt and retry once on a transient
		// timeout: some CDNs intermittently stall on response headers
		// (observed madou ~26s), and a single slow reply should not
		// consume the whole resolve budget.
		started := time.Now()
		originalURL := media.URL
		for attempt := 0; attempt < attempts; attempt++ {
			attemptCtx, cancel := context.WithTimeout(ctx, timeout)
			media.Playlist, media.URL, err = d.fetchProviderMediaPlaylist(attemptCtx, media, media.URL)
			cancel()
			if err == nil || ctx.Err() != nil {
				break
			}
			if !errors.Is(err, context.DeadlineExceeded) &&
				!strings.Contains(err.Error(), "timeout") &&
				!providerTransientPlaylistError(err) {
				break
			}
			media.URL = originalURL
		}
		if source != "" && ctx.Err() == nil {
			// Record against the original host: a redirect target is the
			// same route's evidence either way, and the original host is
			// what future ordering sees.
			d.recordProviderEndpoint(source, "media", originalURL, time.Since(started), err)
		}
		if err != nil {
			return providerMedia{}, fmt.Errorf("取得%s播放清單失敗：%w", sourceName, err)
		}
		if !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(media.Playlist, "\ufeff")), "#EXTM3U") {
			return providerMedia{}, fmt.Errorf("%s播放清單無效，請重新解析播放", sourceName)
		}
		if duration := m3u8Duration(media.Playlist); duration > 0 {
			media.Duration = duration
		}
	}
	return media, nil
}

func (d *Downloader) prepareWebProviderMediaWithFallback(ctx context.Context, media providerMedia, sourceID, sourceName string) (providerMedia, error) {
	candidates := append([]providerMedia{media}, media.Variants...)
	if source, _, _ := webProviderPreparePolicy(sourceID); source != "" && len(candidates) > 1 {
		// Try hosts with a proven record first (ppp routes especially:
		// the first listed stream is often the dead one).
		urls := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			urls = append(urls, candidate.URL)
		}
		ordered := d.orderProviderEndpoints(source, "media", urls)
		queues := make(map[string][]providerMedia, len(candidates))
		for _, candidate := range candidates {
			queues[candidate.URL] = append(queues[candidate.URL], candidate)
		}
		reordered := make([]providerMedia, 0, len(candidates))
		for _, address := range ordered {
			if queue := queues[address]; len(queue) > 0 {
				reordered = append(reordered, queue[0])
				queues[address] = queue[1:]
			}
		}
		if len(reordered) == len(candidates) {
			candidates = reordered
		}
	}
	var lastErr error
	if sourceID == sourceMaple && len(candidates) > 1 {
		// 楓林網 speed (2026-12-22): probe the distinct lines'
		// playlists in parallel instead of serially. Before, each
		// hanging line burned its full 8s playlist budget before
		// the next line was even tried (8 lines = up to 64s);
		// now the first 8 candidates probe concurrently at 4s
		// each, so the same sweep is bounded by ~4s + grace.
		prepared, remaining, err := d.prepareMapleMediaParallel(
			ctx, candidates, sourceName)
		if err == nil {
			return prepared, nil
		}
		if ctx.Err() != nil {
			return providerMedia{}, ctx.Err()
		}
		lastErr = err
		candidates = remaining
	}
	seen := map[string]bool{}
	for index, candidate := range candidates {
		if !isProviderHTTPMediaURL(candidate.URL) {
			continue
		}
		identity := nativePlaybackMediaIdentity(candidate)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		candidate.Variants = nil
		parsed, err := url.Parse(candidate.URL)
		if err != nil {
			lastErr = err
			continue
		}
		prepared := candidate
		if strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") {
			prepared, err = d.prepareWebProviderMedia(ctx, candidate, sourceID, sourceName)
			if err != nil {
				lastErr = err
				if ctx.Err() != nil {
					return providerMedia{}, ctx.Err()
				}
				continue
			}
		}
		for _, fallback := range candidates[index+1:] {
			if !isProviderHTTPMediaURL(fallback.URL) {
				continue
			}
			key := nativePlaybackMediaIdentity(fallback)
			if seen[key] {
				continue
			}
			seen[key] = true
			fallback.Variants = nil
			prepared.Variants = append(prepared.Variants, fallback)
		}
		return prepared, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%s沒有可用的播放線路", sourceName)
	}
	return providerMedia{}, lastErr
}

// 楓林網 parallel playlist probe bounds (2026-12-22): the site
// lists up to eight same-episode lines, so eight concurrent
// probes cover every distinct line; root-referer duplicates ride
// behind them as variants. The grace window after the first
// success lets a higher-preference line that answers almost as
// fast still win, keeping the choice deterministic instead of a
// pure completion race.
const (
	maplePrepareParallelLimit = 8
	maplePrepareGrace         = 300 * time.Millisecond
)

// prepareMapleMediaParallel probes the first maplePrepareParallelLimit
// distinct candidates concurrently and returns the lowest-index
// success seen within the grace window, with every other distinct
// candidate (probed or not) preserved in order as variants. When
// none of the probed candidates succeeds it returns the untried
// remainder so the caller can sweep it sequentially and still
// fail formally with the last error.
func (d *Downloader) prepareMapleMediaParallel(
	ctx context.Context, candidates []providerMedia, sourceName string,
) (providerMedia, []providerMedia, error) {
	seen := map[string]bool{}
	var unique []providerMedia
	for _, candidate := range candidates {
		if !isProviderHTTPMediaURL(candidate.URL) {
			continue
		}
		identity := nativePlaybackMediaIdentity(candidate)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		candidate.Variants = nil
		unique = append(unique, candidate)
	}
	if len(unique) == 0 {
		return providerMedia{}, nil,
			fmt.Errorf("%s沒有可用的播放線路", sourceName)
	}
	probeCount := min(len(unique), maplePrepareParallelLimit)
	probeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type probeResult struct {
		index    int
		prepared providerMedia
		err      error
	}
	results := make(chan probeResult, probeCount)
	for index := 0; index < probeCount; index++ {
		go func(index int, candidate providerMedia) {
			parsed, err := url.Parse(candidate.URL)
			if err != nil {
				results <- probeResult{index, providerMedia{}, err}
				return
			}
			if !strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") {
				results <- probeResult{index, candidate, nil}
				return
			}
			prepared, err := d.prepareWebProviderMedia(
				probeCtx, candidate, sourceMaple, sourceName)
			results <- probeResult{index, prepared, err}
		}(index, unique[index])
	}
	var best *probeResult
	provenFailed := map[int]bool{}
	var lastErr error
	var grace <-chan time.Time
	completed := 0
	for completed < probeCount {
		select {
		case result := <-results:
			completed++
			if result.err != nil {
				provenFailed[result.index] = true
				lastErr = result.err
				continue
			}
			if best == nil || result.index < best.index {
				winner := result
				best = &winner
			}
			if best.index == 0 {
				completed = probeCount
			} else if grace == nil {
				grace = time.After(maplePrepareGrace)
			}
		case <-grace:
			completed = probeCount
		case <-ctx.Done():
			return providerMedia{}, nil, ctx.Err()
		}
	}
	if best == nil {
		if lastErr == nil {
			lastErr = fmt.Errorf("%s沒有可用的播放線路", sourceName)
		}
		return providerMedia{}, unique[probeCount:], lastErr
	}
	prepared := best.prepared
	prepared.Variants = nil
	for index, candidate := range unique {
		// Proven-failed lines do not ride as routes (the old
		// sequential sweep excluded tried failures too); lines
		// proven in parallel and lines never probed stay as
		// labelled fallbacks in their original order.
		if index != best.index && !provenFailed[index] {
			prepared.Variants = append(prepared.Variants, candidate)
		}
	}
	return prepared, nil, nil
}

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

// Per-request fetch budget overrides (劇場TV detail/play,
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
	case sourceKKYS, sourceXYKK:
		return sourceID, 7 * time.Second, 1
	case sourceJuchangTV:
		// One bounded playlist probe per line; a stalled line
		// falls to the next variant instead of burning the
		// default 20s x 2 before playback can start
		// (Chen 2026-12-21: 點擊播放很慢才有反應).
		return sourceID, 8 * time.Second, 1
	case "":
		return "", 20 * time.Second, 2
	default:
		return sourceID, 20 * time.Second, 2
	}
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
			if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "timeout") {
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
	seen := map[string]bool{}
	var lastErr error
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

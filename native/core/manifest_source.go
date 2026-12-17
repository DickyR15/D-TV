package core

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"duanjuapp/native/jsworker"
)

// Bundled Manifest API 1 preset sources (kkys / fourkvm). The JS
// modules replace the former native adapters under the same source id and
// display name, are imported into pure_core/sources on first launch and
// force-enabled with no management UI, exactly like Hongguo. The host only
// grants approved-domain fetch, a bounded cache and pure utilities; module
// replies are re-validated before they become Drama/Chapter/providerMedia.

const (
	sourceFourKVM  = "fourkvm"
	sourceKKYS     = "kkys"
	fourkvmBaseURL = "https://www.4kvm.net"
	kkysBaseURL    = "https://www.kkys20.com"
	// guipian retired 2026-12-17: site serves empty shell pages.
	guipianBaseURL = "https://guipianwu.com"
)

func isManifestPresetSource(source string) bool {
	switch source {
	case sourceKKYS, sourceFourKVM:
		return true
	}
	return false
}

func manifestSourceName(source string) string {
	switch source {
	case sourceFourKVM:
		return "4K影視"
	case sourceKKYS:
		return "可可影視"
	}
	return source
}

func manifestSiteHost(source, host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	switch source {
	case sourceFourKVM:
		return host == "4kvm.net" || host == "www.4kvm.net"
	case sourceKKYS:
		switch host {
		case "kkys20.com", "www.kkys20.com", "kkys24.com", "www.kkys24.com",
			"kkys25.com", "www.kkys25.com", "kkys26.com", "www.kkys26.com":
			return true
		}
	}
	return false
}

// Process-wide module cache (search tokens, userlink, filter groups). Keys
// are namespaced by source inside the jsworker host; values never persist.
type manifestModuleCache struct {
	mu      sync.Mutex
	entries map[string]manifestModuleCacheEntry
}

type manifestModuleCacheEntry struct {
	value   string
	expires time.Time
}

var sharedManifestModuleCache = &manifestModuleCache{
	entries: map[string]manifestModuleCacheEntry{},
}

func (c *manifestModuleCache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || time.Now().After(entry.expires) {
		delete(c.entries, key)
		return "", false
	}
	return entry.value, true
}

func (c *manifestModuleCache) Set(key, value string, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= 256 {
		for existing, entry := range c.entries {
			if time.Now().After(entry.expires) {
				delete(c.entries, existing)
			}
		}
		if len(c.entries) >= 256 {
			return
		}
	}
	c.entries[key] = manifestModuleCacheEntry{value: value, expires: time.Now().Add(ttl)}
}

// invokeManifestPreset executes one manifest preset export through the same
// integrity/trust gate as the Hongguo preset, then returns the decoded reply.
func (d *Downloader) invokeManifestPreset(ctx context.Context, source, method string, args []any) (map[string]any, error) {
	var transport http.RoundTripper
	if d != nil && d.client != nil {
		transport = d.client.Transport
	}
	root := ""
	if d != nil {
		root = d.cfg.dataDir
	}
	reply, err := invokePureCoreModuleWithTransport(ctx, root, source, method, args, transport)
	if err != nil {
		return nil, err
	}
	return reply, nil
}

func manifestReplyItems(reply map[string]any, source string) []Drama {
	rows, _ := reply["items"].([]any)
	items := make([]Drama, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		body, err := json.Marshal(row)
		if err != nil {
			continue
		}
		var drama Drama
		if json.Unmarshal(body, &drama) != nil {
			continue
		}
		// Identity is host-owned: never trust a module-supplied source.
		sourceID := strings.TrimSpace(drama.SourceID)
		if sourceID == "" {
			if _, id, valid := splitProviderDramaID(drama.ID); valid {
				sourceID = id
			}
		}
		if sourceID == "" || drama.DisplayTitle() == "短剧" && strings.TrimSpace(drama.Title) == "" && strings.TrimSpace(drama.Name) == "" {
			continue
		}
		drama.ID = providerDramaID(source, sourceID)
		drama.Source = source
		drama.SourceID = sourceID
		if seen[drama.ID] {
			continue
		}
		seen[drama.ID] = true
		items = append(items, drama)
	}
	return items
}

func (d *Downloader) fetchManifestCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama, bool, error) {
	if page < 1 {
		page = 1
	}
	method := "catalogPage"
	args := []any{page, category, nil}
	if strings.TrimSpace(query) != "" {
		method = "search"
		args = []any{page, query, nil}
	}
	reply, err := d.invokeManifestPreset(ctx, source, method, args)
	if err != nil {
		return nil, false, err
	}
	items := manifestReplyItems(reply, source)
	hasMore, _ := reply["hasMore"].(bool)
	return items, hasMore && len(items) > 0, nil
}

func (d *Downloader) fetchManifestDetail(ctx context.Context, source, sourceID string) (Drama, []Chapter, error) {
	reply, err := d.invokeManifestPreset(ctx, source, "detail", []any{sourceID})
	if err != nil {
		return Drama{}, nil, err
	}
	rawDrama, _ := reply["drama"].(map[string]any)
	body, _ := json.Marshal(rawDrama)
	var drama Drama
	_ = json.Unmarshal(body, &drama)
	drama.ID = providerDramaID(source, sourceID)
	drama.Source = source
	drama.SourceID = sourceID
	if drama.ChannelName == "" {
		drama.ChannelName = manifestSourceName(source)
	}
	rows, _ := reply["chapters"].([]any)
	chapters := make([]Chapter, 0, len(rows))
	seen := map[string]bool{}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			continue
		}
		var chapter Chapter
		if json.Unmarshal(encoded, &chapter) != nil || strings.TrimSpace(chapter.ID) == "" {
			continue
		}
		if seen[chapter.ID] {
			continue
		}
		seen[chapter.ID] = true
		chapter.Source = source
		if chapter.Referer == "" {
			chapter.Referer = d.providerBaseURL(source) + "/"
		}
		chapters = append(chapters, chapter)
	}
	if len(chapters) == 0 {
		return drama, nil, errors.New(manifestSourceName(source) + "暫無可播放分集")
	}
	return drama, chapters, nil
}

// manifestMediaURL validates a module-returned media address: HTTPS public
// host only, no credentials/fragment. Media CDN hosts are site-chosen and
// cannot be allowlisted ahead of time, so the check is structural.
func manifestMediaURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || strings.ToLower(parsed.Scheme) != "https" ||
		parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return "", false
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") {
		return "", false
	}
	return parsed.String(), true
}

func manifestProviderMedia(reply map[string]any, source string) (providerMedia, error) {
	convert := func(row map[string]any) (providerMedia, bool) {
		rawURL, _ := row["url"].(string)
		address, ok := manifestMediaURL(rawURL)
		if !ok {
			return providerMedia{}, false
		}
		media := providerMedia{URL: address}
		if referer, _ := row["referer"].(string); referer != "" {
			if parsed, err := url.Parse(referer); err == nil &&
				strings.ToLower(parsed.Scheme) == "https" && parsed.Hostname() != "" &&
				parsed.User == nil {
				media.Referer = parsed.String()
			}
		}
		if quality, ok := verifiedPlanNumber(row["quality"]); ok &&
			quality > 0 && quality <= 10000 && quality == float64(int(quality)) {
			media.Quality = int(quality)
		}
		return media, true
	}
	media, ok := convert(reply)
	if !ok {
		return providerMedia{}, errors.New(manifestSourceName(source) + "播放地址無效")
	}
	if rows, ok := reply["variants"].([]any); ok {
		seen := map[string]bool{media.URL: true}
		for _, raw := range rows {
			row, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			variant, ok := convert(row)
			if !ok || seen[variant.URL] || len(media.Variants) >= 16 {
				continue
			}
			seen[variant.URL] = true
			media.Variants = append(media.Variants, variant)
		}
	}
	return media, nil
}

func (d *Downloader) resolveManifestMedia(ctx context.Context, task Task) (providerMedia, error) {
	source := canonicalProviderSource(task.Chapter.Source)
	if !isManifestPresetSource(source) {
		source = sourceFromDramaID(task.DramaID)
	}
	if !isManifestPresetSource(source) {
		return providerMedia{}, errors.New("片源資訊無效，請重新整理詳情")
	}
	chapter := map[string]any{
		"id": task.Chapter.ID, "title": task.Chapter.Title,
		"pageUrl": task.Chapter.PageURL, "referer": task.Chapter.Referer,
		"source": source,
	}
	reply, err := d.invokeManifestPreset(ctx, source, "resolveMedia", []any{
		map[string]any{"dramaId": task.DramaID, "chapter": chapter},
	})
	if err != nil {
		return providerMedia{}, err
	}
	media, err := manifestProviderMedia(reply, source)
	if err != nil {
		return providerMedia{}, err
	}
	if source == sourceFourKVM {
		// 4KVM segment CDN returns 403 when any Referer is sent
		// (verified 2026-12-17); playlist and segments load without it.
		media.Referer = ""
		for i := range media.Variants {
			media.Variants[i].Referer = ""
		}
	} else if media.Referer == "" {
		media.Referer = d.providerBaseURL(source) + "/"
	}
	// Same web-media preparation as the former native adapters: prefetch
	// and validate the HLS playlist, fall back across variant routes, and
	// record duration. A dead primary line (e.g. kkys 403) must not block
	// a working variant.
	return d.prepareWebProviderMediaWithFallback(ctx, media, manifestSourceName(source))
}

var manifestCategoriesCache sync.Map // source -> []nativeCategory

func (d *Downloader) manifestCategories(ctx context.Context, source string) ([]nativeCategory, error) {
	if cached, ok := manifestCategoriesCache.Load(source); ok {
		return append([]nativeCategory(nil), cached.([]nativeCategory)...), nil
	}
	reply, err := d.invokeManifestPreset(ctx, source, "categories", []any{})
	if err != nil {
		return nil, err
	}
	// categories() returns a bare array, wrapped by the invoker reply shape.
	rows, _ := reply["items"].([]any)
	categories := make([]nativeCategory, 0, len(rows))
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, _ := row["id"].(string)
		name, _ := row["name"].(string)
		if name == "" || id == "home" {
			continue
		}
		categories = append(categories, nativeCategory{ID: id, Name: name})
	}
	if len(categories) == 0 {
		return nil, errors.New(manifestSourceName(source) + "分類暫時無法載入")
	}
	manifestCategoriesCache.Store(source, categories)
	return append([]nativeCategory(nil), categories...), nil
}

func validManifestCategory(source, category string) bool {
	if category == "" {
		return true
	}
	preset, ok := pureCorePresetByID(source)
	if !ok {
		return false
	}
	for _, entry := range preset.Categories {
		if entry.ID == category {
			return true
		}
	}
	return false
}

var _ = jsworker.ScriptLimit

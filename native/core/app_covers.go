package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gen2brain/gav1d/avif"
)

const nativeCoverMaxBytes = 20 << 20
const nativeCoverCacheBytes = 256 << 20
const nativeCoverCacheEntries = 2000
const nativeCoverTTL = 30 * 24 * time.Hour

const nativeCoverDuoduoFetchBudget = 12 * time.Second
const nativeCoverDuoduoFallbackBudget = 12 * time.Second
const nativeCoverDuoduoOriginHedgeDelay = 650 * time.Millisecond

func nativeCoverFetchTimeout(source string) time.Duration {
	if source == sourceDuoduo {
		return nativeCoverDuoduoFetchBudget
	}
	// Every source: a busy poster host resets/hangs intermittently
	// (kkys cover CDN first, Chen 2026-12-30; generalized to all
	// sources the same day). A 25s primary budget held cards blank
	// and delayed the provider/external repair chain.
	return 15 * time.Second
}

func nativeCoverAlternativeTimeout(source, cacheClass string) time.Duration {
	if source == sourceDuoduo {
		if cacheClass == "provider" {
			return nativeCoverDuoduoFallbackBudget
		}
		return 0
	}
	// Bound the whole alternative (primary + busy-host variants)
	// like the primary fetch, instead of leaving it to the inner
	// per-download cap alone.
	return 15 * time.Second
}
func nativeCoverAttemptTimeout(source, address string, cacheClass ...string) time.Duration {
	if source == sourceHongguo {
		// Single byteimg CDN with a long tail: fail fast and retry
		// once immediately instead of holding a blank poster for 12s.
		return 3 * time.Second
	}
	if nativeCoverRetrySource(source) {
		// The compatibility matrix walks up to ~11 Referer/UA/scheme
		// variants inside the 25s fetch budget; a 12s per-attempt
		// budget let one hanging variant starve every later one
		// (XMOREX/GetAV/huaduys blank posters, Chen 2026-12-21).
		return 6 * time.Second
	}
	if source == sourceDuoduo {
		parsed, err := url.Parse(strings.TrimSpace(address))
		if err == nil && strings.EqualFold(parsed.Hostname(), "wsrv.nl") {
			return 6 * time.Second
		}
		// Calls without an explicit cache class are the original provider
		// poster path; keep its existing 2.5s budget. Only explicit external
		// artwork receives the shorter 4s failover window.
		if len(cacheClass) == 0 || cacheClass[0] == "provider" {
			return 2500 * time.Millisecond
		}
		// Curated/external mirrors must fail over quickly. A dead official
		// artwork host should not hold a poster card for the old 12s window.
		return 4 * time.Second
	}
	// All remaining sources: 3.5s per attempt so a hanging busy
	// host fails over to the no-Referer/desktop-UA variants (and
	// then to repair) instead of holding a scheduler slot through
	// three serial 6s waits (kkys grid all blank, Chen
	// 2026-12-30). Posters are small; a host that cannot deliver
	// one in 3.5s is busy, and the UI auto-retry re-asks.
	return 3500 * time.Millisecond
}

const nativeCoverRepairConcurrency = 8

type nativeCoverEntry struct {
	size      int64
	updatedAt time.Time
	usedAt    time.Time
	// validated memoizes the on-disk image check for this process.
	// Duoduo provider hits otherwise re-read and re-decode the whole
	// file under cache.mu on every grid repaint; the size check on
	// each hit still catches truncation or replacement, and a fresh
	// process always re-validates once after scanning the directory.
	validated bool
}

type nativeCoverCall struct {
	done chan struct{}
	path string
	err  error
}

type nativeCoverCache struct {
	directory    string
	downloader   *Downloader
	mu           sync.Mutex
	entries      map[string]nativeCoverEntry
	pending      map[string]*nativeCoverCall
	failures     map[string]time.Time
	nodeFailures map[string]time.Time
	nodeStreaks  map[string]int
	slots        chan struct{}
	// refreshSlots bounds background stale-while-revalidate downloads
	// so a screen full of expired posters cannot occupy every
	// download slot ahead of foreground misses.
	refreshSlots chan struct{}
	repairSlots  chan struct{}
	repairs      map[string]*nativeCoverRepair
	size         int64
	limit        int64
}

func newNativeCoverCache(directory string, downloader *Downloader) *nativeCoverCache {
	cache := &nativeCoverCache{
		directory: filepath.Join(directory, "covers-v1"), downloader: downloader,
		entries: map[string]nativeCoverEntry{}, pending: map[string]*nativeCoverCall{},
		failures:     map[string]time.Time{},
		nodeFailures: map[string]time.Time{},
		nodeStreaks:  map[string]int{},
		// Match the six-request Flutter scheduler for the first visible grid.
		slots:        make(chan struct{}, 12),
		limit:        nativeCoverCacheBytes,
		refreshSlots: make(chan struct{}, 2),
		repairSlots:  make(chan struct{}, nativeCoverRepairConcurrency), repairs: map[string]*nativeCoverRepair{},
	}
	files, _ := os.ReadDir(cache.directory)
	for _, file := range files {
		if strings.HasPrefix(file.Name(), ".decode-") && !file.IsDir() {
			if info, err := file.Info(); err == nil && time.Since(info.ModTime()) > time.Hour {
				_ = os.Remove(filepath.Join(cache.directory, file.Name()))
			}
		}
		key, valid := strings.CutSuffix(file.Name(), ".img")
		if !valid || len(key) != 64 || file.IsDir() {
			continue
		}
		if _, err := hex.DecodeString(key); err != nil {
			continue
		}
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > nativeCoverMaxBytes {
			continue
		}
		cache.entries[key] = nativeCoverEntry{size: info.Size(), updatedAt: info.ModTime(), usedAt: info.ModTime()}
		cache.size += info.Size()
	}
	cache.loadCoverFailures()
	cache.loadCoverRepairs()
	cache.prune("")
	return cache
}

// registrableDomain approximates the registrable domain (last
// two labels, three for common multi-part public suffixes) for
// Sec-Fetch-Site classification.
func registrableDomain(host string) string {
	labels := strings.Split(strings.ToLower(strings.TrimSpace(host)), ".")
	if len(labels) <= 2 {
		return strings.Join(labels, ".")
	}
	switch strings.Join(labels[len(labels)-2:], ".") {
	case "co.uk", "org.uk", "com.tw", "com.hk", "com.cn",
		"com.au", "co.jp", "co.kr", "com.br", "com.mx":
		return strings.Join(labels[len(labels)-3:], ".")
	}
	return strings.Join(labels[len(labels)-2:], ".")
}

func nativeCoverOriginReferer(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed == nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case host == "movie.douban.com" || host == "www.douban.com" ||
		strings.HasSuffix(host, ".doubanio.com"):
		return "https://movie.douban.com/"
	case host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com") ||
		host == "hdslb.com" || strings.HasSuffix(host, ".hdslb.com"):
		return "https://www.bilibili.com/"
	case host == "bgm.tv" || strings.HasSuffix(host, ".bgm.tv"):
		return "https://bgm.tv/"
	case host == "k.sinaimg.cn" || strings.HasSuffix(host, ".sinaimg.cn"):
		return "https://news.sina.com.cn/"
	case host == "live.ykimg.com" || strings.HasSuffix(host, ".ykimg.com"):
		return "https://www.youku.com/"
	case host == "af-original.com" || strings.HasSuffix(host, ".af-original.com"):
		return "https://" + host + "/"
	default:
		return ""
	}
}

func nativeCoverReferer(downloader *Downloader, source, address string) string {
	if referer := nativeCoverOriginReferer(address); referer != "" {
		return referer
	}
	if source == sourceCloudFront {
		if parsed, err := url.Parse(address); err == nil && (strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".zdmhyg.cn") || strings.EqualFold(parsed.Hostname(), "pic.tuafjz.cn")) {
			return downloader.providerBaseURL(sourceHuangguoAI) + "/"
		}
	}
	return downloader.providerBaseURL(source) + "/"
}

// Duoduo's image server can require the exact detail page as its Referer.
// The website shows posters at /play/{id}; a homepage-only Referer may be
// rejected even though the same image is visible from the official page.
func nativeCoverRefererForDrama(downloader *Downloader, drama nativeDrama, address string) string {
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	if source == sourceMissAV {
		return strings.TrimRight(downloader.providerBaseURL(source), "/") + "/cn/"
	}
	if isGeneralNewSource(source) {
		// Detail-page Referer: poster hosts may hotlink-reject a
		// homepage-only Referer.
		if _, sourceID, valid := splitProviderDramaID(drama.ID); valid {
			if detail := generalNewDetailURL(source, sourceID); detail != "" {
				return detail
			}
		}
		if drama.SourceID != "" {
			if detail := generalNewDetailURL(source, drama.SourceID); detail != "" {
				return detail
			}
		}
		return generalNewBaseURL(source) + "/"
	}
	if isNewRestrictedSource(source) {
		// Detail-page Referer (XMOREX/GetAV posters invisible on
		// Chen's device 2026-12-21): poster hosts may hotlink-
		// reject a homepage-only Referer. The root-page Referer
		// stays as the compatibility retry in
		// duoduoPosterAttemptsForDrama.
		if _, sourceID, valid := splitProviderDramaID(drama.ID); valid {
			if detail := newSourceDetailURL(source, sourceID); detail != "" {
				return detail
			}
		}
		if drama.SourceID != "" {
			if detail := newSourceDetailURL(source, drama.SourceID); detail != "" {
				return detail
			}
		}
		return downloader.providerBaseURL(source) + "/"
	}
	switch source {
	case sourceGetAV, source5lxtv, sourceJavrate, sourceHuaduys, sourceXO:
		// Human-verification sources save the card's site path as
		// the source id; that detail page is the poster Referer.
		base := strings.TrimRight(downloader.providerBaseURL(source), "/")
		sourceID := strings.Trim(drama.SourceID, "/")
		if sourceID == "" {
			if _, id, valid := splitProviderDramaID(drama.ID); valid {
				sourceID = strings.Trim(id, "/")
			}
		}
		if sourceID != "" && !strings.Contains(sourceID, "..") {
			return base + "/" + sourceID
		}
		return base + "/"
	}
	if source == sourceDuoduo {
		// Bilibili's CDN requires its own site Referer to avoid returning its
		// "image hotlink disabled" placeholder. Other original catalogue
		// images keep Duoduo's exact work page Referer; external fallback
		// images continue to use their own host-specific Referer below.
		if parsed, err := url.Parse(strings.TrimSpace(address)); err == nil {
			host := strings.ToLower(parsed.Hostname())
			if host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com") ||
				host == "hdslb.com" || strings.HasSuffix(host, ".hdslb.com") {
				return "https://www.bilibili.com/"
			}
			if host == "af-original.com" || strings.HasSuffix(host, ".af-original.com") {
				return "https://" + host + "/"
			}
		}
		if _, sourceID, valid := splitProviderDramaID(drama.ID); valid && webProviderNumericID.MatchString(sourceID) {
			base := strings.TrimRight(downloader.providerBaseURL(source), "/")
			if base == "" {
				base = strings.TrimRight(duoduoPublicEntryURL, "/")
			}
			return base + "/play/" + url.PathEscape(sourceID)
		}
	}
	return nativeCoverReferer(downloader, source, address)
}

type duoduoPosterAttempt struct {
	address string
	referer string
	// userAgent overrides the default cover UA for this attempt
	// (empty keeps the default). Adult-source poster CDNs may
	// policy-reject the default mobile UA while serving the
	// desktop Chrome UA the catalog itself was fetched with.
	userAgent string
	// accept overrides the default cover Accept header (empty
	// keeps it). Format-variant attempts exclude image/avif so
	// content negotiation cannot hand back AVIF bytes at a
	// .jpg/.webp address.
	accept string
	// rootRefererRetry marks the compatibility retry group. It
	// runs after any first-attempt failure (or cooldown skip):
	// poster hosts also answer a disliked Referer/UA with EOF,
	// a reset, a fake 404 or a hang, and the previous
	// policy-answer-only gate meant those hosts never saw a
	// single variant — every card stayed blank on Chen's device
	// (2026-12-21) while the matrix existed. The group stays
	// bounded by the fetch budget and per-variant cooldowns.
	rootRefererRetry bool
	// busyVariant marks nativeCoverFallbackAttempts: skipped after
	// a permanent 404/410 so provider/external repair starts at
	// once instead of re-asking a retired URL in other shapes.
	busyVariant bool
}

// nativeCoverAuthError reports a 401/403 hotlink-policy answer, the
// only failure a different Referer can plausibly fix.
func nativeCoverAuthError(err error) bool {
	var statusErr *nativeCoverHTTPStatusError
	return errors.As(err, &statusErr) &&
		(statusErr.StatusCode == 401 || statusErr.StatusCode == 403)
}

// errNativeCoverInvalidImage marks a 200 answer whose body is not a
// usable image (challenge HTML, hotlink notice page). Like a 403 it
// is a policy answer a different Referer/UA may fix.
var errNativeCoverInvalidImage = errors.New("站源未返回有效海報")

func nativeCoverPolicyError(err error) bool {
	return nativeCoverAuthError(err) ||
		errors.Is(err, errNativeCoverInvalidImage)
}

// nativeCoverRetrySource reports whether a source's posters get the
// compatibility retry matrix below. The 2026-12-20/21 restricted
// batch (XMOREX/GetAV/huaduys posters all invisible on Chen's
// device while titles loaded) previously had exactly one attempt:
// detail-page Referer + default mobile UA, so any poster host
// whose hotlink policy wants the homepage Referer, no Referer, an
// https address, or the desktop UA the catalog was fetched with
// blanked every card. Jable keeps its verified paths.
func nativeCoverRetrySource(source string) bool {
	if isNewRestrictedSource(source) || isGeneralNewSource(source) {
		// General batch too (ppnix/gimyai/楓林網): their
		// posters previously got exactly one detail-Referer
		// attempt, so a hotlink policy wanting the homepage or
		// no Referer blanked the grid the same way.
		return true
	}
	switch canonicalProviderSource(source) {
	case sourceGetAV, source5lxtv, sourceJavrate, sourceHuaduys, sourceXO:
		return true
	}
	return false
}

// nativeCoverShardAddresses returns the same poster path on the
// interchangeable shard hosts of known poster CDNs (multi-domain
// real-time failover, Chen 2026-12-30): one busy shard
// (img9.doubanio / i0.hdslb) must not blank the card while its
// siblings serve the identical path. Only groups evidenced in
// this codebase are listed; unknown hosts are never guessed.
func nativeCoverShardAddresses(address string) []string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed == nil || !validNativeCoverURL(parsed) {
		return nil
	}
	host := strings.ToLower(parsed.Hostname())
	var shards []string
	switch {
	case strings.HasSuffix(host, ".doubanio.com"):
		shards = []string{"img1.doubanio.com", "img3.doubanio.com", "img9.doubanio.com"}
	case strings.HasSuffix(host, ".hdslb.com"):
		shards = []string{"i0.hdslb.com", "i1.hdslb.com", "i2.hdslb.com"}
	case host == "vres.jzxjlj.com":
		// kkys covers are relative /vod1/... paths. The site's own
		// resourceDomainChecker (verified 2026-12-30) now lists
		// vres.crw279.com as the resource domain; the old
		// vres.jzxjlj.com resets every connection and the site
		// domains answer the same path with 403, so cached old-host
		// covers heal onto the new host only.
		shards = []string{"vres.crw279.com"}
	default:
		return nil
	}
	out := []string{}
	for _, shard := range shards {
		if shard == host {
			continue
		}
		alternate := *parsed
		alternate.Host = shard
		out = append(out, alternate.String())
	}
	return out
}

// nativeCoverFallbackAttempts is the busy-host variant pair for
// sources without their own retry matrix (manifest preset, MissAV,
// ppp, madou, chaoliu, 黃果 family, 韓小圈, 愛看, 紅果, external
// artwork, ...): after ANY primary failure — reset, EOF, hang,
// 5xx, or a node/per-URL cooldown skip — retry the same address
// with no Referer, then with the desktop UA. A busy edge node
// often answers one shape while resetting another, and a cooldown
// skip of the first attempt must not skip every variant and leave
// a title-only card (kkys, Chen 2026-12-30, all sources).
// Duoduo (origin+proxy pair) and retry-matrix sources already
// walk equivalent variants; Jable keeps its verified paths.
func nativeCoverFallbackAttempts(source, address, referer string) []duoduoPosterAttempt {
	if source == sourceDuoduo || source == sourceJable {
		return nil
	}
	attempts := []duoduoPosterAttempt{}
	// Shard-domain failover first: same path, same Referer, a
	// different (presumably less busy) domain. Retry-matrix
	// sources get only these — their Referer/UA matrix already
	// covers the shape variants.
	for _, shard := range nativeCoverShardAddresses(address) {
		attempts = append(attempts, duoduoPosterAttempt{
			address: shard, referer: referer,
			rootRefererRetry: true, busyVariant: true,
		})
	}
	if nativeCoverRetrySource(source) {
		if len(attempts) == 0 {
			return nil
		}
		return attempts
	}
	if referer != "" {
		attempts = append(attempts, duoduoPosterAttempt{
			address: address, referer: "", rootRefererRetry: true, busyVariant: true,
		})
	}
	attempts = append(attempts, duoduoPosterAttempt{
		address: address, referer: "", userAgent: adultUserAgent,
		rootRefererRetry: true, busyVariant: true,
	})
	// MissAV (d.surrit.com) and douban artwork (ikanbot): the host
	// can answer 200 with a challenge HTML page (invalid image) or
	// 404/418 on every shard while the poster exists (Chen log
	// 2026-12-30: 31 MissAV cards, ikanbot douban 404/418). The
	// wsrv edge fetches from a different network position and
	// returns a resized JPEG; it is the last variant so a healthy
	// origin still wins the race.
	if host := coverAddressHost(address); host == "d.surrit.com" ||
		strings.HasSuffix(host, ".doubanio.com") {
		if proxyURL := duoduoPosterProxyURL(address); proxyURL != "" {
			// Not busyVariant: a 404 from the origin is exactly
			// when the edge copy must still run; the busy skip
			// would drop it (Chen log 2027-01-01).
			attempts = append(attempts, duoduoPosterAttempt{
				address: proxyURL, referer: "https://wsrv.nl/",
				rootRefererRetry: true,
			})
		}
	}
	return attempts
}

// dedupeDiagnosticLines collapses repeated lines in a joined
// variant error ("站源未返回有效海報" once per variant, Chen log
// 2027-01-01) so one cover_failed line stays one readable line.
func dedupeDiagnosticLines(message string) string {
	seen := map[string]bool{}
	lines := []string{}
	for _, line := range strings.Split(message, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func coverAddressHost(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed == nil {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

// nativeCoverAttemptsForDrama is the poster attempt list for the
// retry-matrix sources: the historical first attempt (detail-page
// Referer, default UA, address as harvested) unchanged, then —
// only after a policy answer — homepage Referer, no Referer, the
// https variant of an http address, and the adult desktop UA the
// catalog fetch itself uses, in that order.
func nativeCoverAttemptsForDrama(
	address string,
	downloader *Downloader,
	drama nativeDrama,
	referer string,
) []duoduoPosterAttempt {
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	rootReferer := nativeCoverReferer(downloader, source, address)
	secure := ""
	if parsed, err := url.Parse(strings.TrimSpace(address)); err == nil &&
		strings.EqualFold(parsed.Scheme, "http") && validNativeCoverURL(parsed) {
		upgraded := *parsed
		upgraded.Scheme = "https"
		secure = upgraded.String()
	}
	attempts := []duoduoPosterAttempt{}
	seen := map[string]bool{}
	add := func(candidate, candidateReferer, candidateUA, candidateAccept string, retry bool) {
		if candidate == "" {
			return
		}
		key := candidate + "\x00" + candidateReferer + "\x00" + candidateUA + "\x00" + candidateAccept
		if seen[key] {
			return
		}
		seen[key] = true
		attempts = append(attempts, duoduoPosterAttempt{
			address: candidate, referer: candidateReferer,
			userAgent: candidateUA, accept: candidateAccept,
			rootRefererRetry: retry,
		})
	}
	addRetry := func(candidate, candidateReferer, candidateUA string) {
		add(candidate, candidateReferer, candidateUA, "", true)
	}
	// AVIF thumbs (GetAV 無碼 external posters on
	// static.worldstatic.com, Chen 2026-12-26): the bundled
	// FFmpeg (ffmpeg_kit min-gpl, no dav1d) cannot software-decode
	// AV1, so an AVIF download "succeeding" still blanks the card
	// at transcode time — and the old .jpg fallback sat behind
	// every AVIF variant, unreachable once the AVIF bytes landed.
	// Same-stem .jpg/.webp siblings therefore go first, with an
	// Accept that excludes image/avif; the AVIF address itself
	// remains the last resort for platforms whose transcode works.
	if jpegAddress := nativeCoverFormatVariant(address, ".jpg"); jpegAddress != "" {
		add(jpegAddress, rootReferer, "", nativeCoverJPEGAccept, false)
		add(jpegAddress, "", adultUserAgent, nativeCoverJPEGAccept, true)
		if webpAddress := nativeCoverFormatVariant(address, ".webp"); webpAddress != "" {
			add(webpAddress, rootReferer, "", nativeCoverWebPAccept, true)
			add(webpAddress, "", adultUserAgent, nativeCoverWebPAccept, true)
		}
	}
	add(address, referer, "", "", len(attempts) > 0)
	// huaduys posters sit on one external image host
	// (aa.3010.top): every Referer/UA variant races the same
	// slow host, so 12 cards x 4 variants saturated it and
	// posters trickled in one by one with deadline-exceeded
	// failures (Chen log 2027-01-01: 22 cover_failed, host
	// aa.3010.top; previously normal before the variant race).
	// The wsrv edge variant rides second in the race head: a
	// different network position serving a resized JPEG, so a
	// slow origin no longer gates the whole grid.
	// MissAV (d.surrit.com) and douban artwork ride the same
	// second position: their wsrv variant used to live only in
	// nativeCoverFallbackAttempts, which retry-matrix sources
	// never reach (early return) and whose busyVariant flag a
	// 404 skips — so it never ran (Chen log 2027-01-01: 12
	// MissAV cover_failed HTTP 404, no wsrv attempt).
	if host := coverAddressHost(address); source == sourceHuaduys ||
		host == "d.surrit.com" || strings.HasSuffix(host, ".doubanio.com") {
		if proxyURL := duoduoPosterProxyURL(address); proxyURL != "" {
			add(proxyURL, "https://wsrv.nl/", "", "", true)
		}
	}
	// Most-likely-served first: homepage/no Referer, then the
	// desktop UA the catalog itself was fetched with, then the
	// https upgrade of an http address. The fetch budget is
	// finite, so ordering decides which variants actually run.
	addRetry(address, rootReferer, "")
	addRetry(address, "", "")
	addRetry(address, rootReferer, adultUserAgent)
	addRetry(address, "", adultUserAgent)
	addRetry(address, referer, adultUserAgent)
	addRetry(secure, rootReferer, "")
	addRetry(secure, "", "")
	addRetry(secure, referer, "")
	addRetry(secure, rootReferer, adultUserAgent)
	addRetry(secure, "", adultUserAgent)
	addRetry(secure, referer, adultUserAgent)
	return attempts
}

const (
	nativeCoverDefaultAccept = "image/avif,image/webp,image/jpeg,image/png,image/gif,*/*;q=0.5"
	nativeCoverJPEGAccept    = "image/jpeg,image/png,image/webp,image/gif,*/*;q=0.5"
	nativeCoverWebPAccept    = "image/webp,image/jpeg,image/png,image/gif,*/*;q=0.5"
)

// nativeCoverFormatVariant maps an .avif poster address to its
// same-stem sibling shape (.jpg/.webp), or "" when the address is
// not an AVIF file path.
func nativeCoverFormatVariant(address, extension string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || !validNativeCoverURL(parsed) {
		return ""
	}
	if !strings.HasSuffix(strings.ToLower(parsed.Path), ".avif") {
		return ""
	}
	parsed.Path = parsed.Path[:len(parsed.Path)-len(".avif")] + extension
	parsed.RawPath = ""
	return parsed.String()
}

func nativeCoverJPEGVariant(address string) string {
	return nativeCoverFormatVariant(address, ".jpg")
}

// recordDuoduoPosterAttempt captures origin-vs-edge latency without writing
// signed image URLs, query strings, or Referer values into exported logs.
func (cache *nativeCoverCache) recordDuoduoPosterAttempt(
	drama nativeDrama,
	attempt duoduoPosterAttempt,
	number int,
	started time.Time,
	data []byte,
	err error,
) {
	if cache == nil || cache.downloader == nil {
		return
	}
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	// wsrv edge attempts log for every source: MissAV's
	// cover_failed 404s carried no attempt lines (this
	// recorder was duoduo-only), so Chen's log could not
	// prove the edge fallback ran at all (2027-01-01).
	if source != sourceDuoduo &&
		coverAddressHost(attempt.address) != "wsrv.nl" {
		return
	}
	parsed, parseErr := url.Parse(strings.TrimSpace(attempt.address))
	host := ""
	if parseErr == nil {
		host = strings.ToLower(parsed.Hostname())
	}
	strategy := "origin"
	if host == "wsrv.nl" {
		strategy = "cloudflare_edge"
	}
	result := "success"
	level := "info"
	if errors.Is(err, context.Canceled) {
		// A slower request cancelled after the competing route returned a
		// verified image is a measured hedge loss, not a host failure.
		result = "hedge_cancelled"
	} else if err != nil {
		// One route of a raced pair failing is not a poster
		// failure: the competing route usually lands the bytes
		// (Chen log 2027-01-01: wsrv io_error, origin success
		// 200ms later, shown red). Keep info; cover_failed
		// warns once if every route fails.
		result = nativeStreamError(err)
		if result == "io_error" {
			message := strings.ToLower(err.Error())
			if strings.Contains(message, "status") || strings.Contains(message, "content-type") ||
				strings.Contains(message, "image") {
				result = "http_or_invalid_image"
			}
		}
	}
	cache.downloader.recordDiagnostic(diagnosticEvent{
		Level: level, Event: "cover.attempt", Source: source, DramaID: drama.ID,
		Host: host, Attempt: number,
		Message: fmt.Sprintf("strategy=%s elapsed_ms=%d bytes=%d result=%s",
			strategy, time.Since(started).Milliseconds(), len(data), result),
	})
}

// Baidu's gimg endpoint sometimes wraps a real poster URL inside its path,
// for example /gimg/app=2001&fmt=jpeg&src=https%3A%2F%2Fi0.hdslb.com%2F...png.
// Keep the original wrapper as the first choice, but expose the embedded
// source as a separate fallback so a broken proxy does not hide the real file.
func duoduoBaiduPosterSourceURL(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || !validNativeCoverURL(parsed) {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if !strings.HasPrefix(host, "gimg") || !strings.HasSuffix(host, ".baidu.com") {
		return ""
	}
	values := url.Values{}
	if parsed.RawQuery != "" {
		queryValues, _ := url.ParseQuery(parsed.RawQuery)
		for key, entries := range queryValues {
			for _, value := range entries {
				values.Add(key, value)
			}
		}
	}
	pathValues, pathErr := url.ParseQuery(strings.TrimPrefix(parsed.Path, "/gimg/"))
	if pathErr == nil {
		for key, entries := range pathValues {
			for _, value := range entries {
				values.Add(key, value)
			}
		}
	}
	if values == nil {
		return ""
	}
	candidate := strings.TrimSpace(values.Get("src"))
	if strings.HasPrefix(candidate, "//") {
		candidate = "https:" + candidate
	} else if candidate != "" && !strings.Contains(candidate, "://") {
		// Baidu's gimg wrapper commonly stores a bare hostname in src,
		// e.g. src=img.example.com/path/poster.webp.
		candidate = "https://" + strings.TrimLeft(candidate, "/")
	}
	source, err := url.Parse(candidate)
	if err != nil || !validNativeCoverURL(source) || strings.EqualFold(source.Hostname(), host) {
		return ""
	}
	return source.String()
}

// Only public DNS hostnames are sent to the third-party image proxy. This
// avoids turning poster fallback into a proxy for localhost or literal IPs.
// The full escaped path and query are retained because poster URLs can be
// signed or can themselves be image-proxy wrappers.
func duoduoPosterProxyURL(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || !validNativeCoverURL(parsed) {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if host == "" || !strings.Contains(host, ".") || strings.Contains(host, "..") ||
		net.ParseIP(host) != nil || host == "localhost" ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") {
		return ""
	}
	if port := parsed.Port(); port != "" && port != "80" && port != "443" {
		return ""
	}
	parsed.Fragment = ""
	target := strings.TrimPrefix(parsed.String(), parsed.Scheme+"://")

	// wsrv.nl resizes and caches images behind Cloudflare's global network.
	// Keep a portrait-safe bounding box and return JPEG so the Go cache can
	// fully decode and reject corrupt edge responses before they reach Flutter.
	// The edge is attempted first; the origin remains the immediate fallback.
	proxy, err := url.Parse("https://wsrv.nl/")
	if err != nil {
		return ""
	}
	query := proxy.Query()
	query.Set("url", target)
	query.Set("w", "440")
	query.Set("h", "660")
	query.Set("fit", "inside")
	query.Set("output", "jpg")
	query.Set("q", "80")
	proxy.RawQuery = query.Encode()
	return proxy.String()
}

func duoduoPosterAttemptsForDrama(address string, downloader *Downloader, drama nativeDrama) []duoduoPosterAttempt {
	referer := nativeCoverRefererForDrama(downloader, drama, address)
	attempts := duoduoPosterAttempts(address, referer)

	// Keep the former root-page Referer as a compatibility retry for image
	// mirrors that only allow the site's origin-level hotlink policy.
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	rootReferer := nativeCoverReferer(downloader, source, address)
	if rootReferer != "" && rootReferer != referer {
		for _, attempt := range duoduoPosterAttempts(address, rootReferer) {
			attempt.rootRefererRetry = true
			attempts = append(attempts, attempt)
		}
	}

	seen := make(map[string]bool, len(attempts))
	unique := make([]duoduoPosterAttempt, 0, len(attempts))
	for _, attempt := range attempts {
		key := attempt.address + "\x00" + attempt.referer
		if attempt.address == "" || seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, attempt)
	}
	return unique
}

// downloadDuoduoPosterPair prefers wsrv.nl's Cloudflare edge cache, then
// starts the original provider image as a fallback after a short hedge window.
// Cloudflare routes each client to its nearest available POP (including Taipei
// when selected by the network); the app does not pin a region or IP address.
// The first fully validated image wins, and failures are remembered per route.
func (cache *nativeCoverCache) downloadDuoduoPosterPair(
	ctx context.Context,
	drama nativeDrama,
	attempts []duoduoPosterAttempt,
) ([]byte, int, error) {
	if cache == nil || len(attempts) < 2 {
		return nil, 0, nil
	}
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	proxyURL, err := url.Parse(strings.TrimSpace(attempts[1].address))
	if source != sourceDuoduo || err != nil || !strings.EqualFold(proxyURL.Hostname(), "wsrv.nl") {
		return nil, 0, nil
	}

	eligible := [2]bool{
		!cache.coverOnCooldown(attempts[0].address, attempts[0].referer) &&
			!cache.coverNodeOnCooldown(attempts[0].address),
		!cache.coverOnCooldown(attempts[1].address, attempts[1].referer) &&
			!cache.coverNodeOnCooldown(attempts[1].address),
	}
	nextIndex := 2
	if !eligible[0] && !eligible[1] {
		return nil, nextIndex, errors.New("多多海報原始網址與代理節點均在冷卻中")
	}

	type attemptResult struct {
		data []byte
		err  error
	}
	pairCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan attemptResult, 2)
	launched := [2]bool{}
	launchedCount := 0
	completed := 0
	launch := func(index int) {
		if index < 0 || index > 1 || !eligible[index] || launched[index] {
			return
		}
		launched[index] = true
		launchedCount++
		attempt := attempts[index]
		go func() {
			started := time.Now()
			attemptCtx, attemptCancel := context.WithTimeout(
				pairCtx,
				nativeCoverAttemptTimeout(source, attempt.address, "provider"),
			)
			data, requestErr := cache.downloadAttempt(
				attemptCtx, attempt.address, attempt.referer, source, "provider",
				attempt.userAgent, attempt.accept,
			)
			attemptCancel()
			cache.recordDuoduoPosterAttempt(drama, attempt, index+1, started, data, requestErr)
			if requestErr == nil {
				cache.clearCoverFailure(attempt.address, attempt.referer)
				cache.clearCoverNodeFailure(attempt.address)
			} else if !errors.Is(requestErr, context.Canceled) {
				cache.noteCoverFailure(attempt.address, attempt.referer, requestErr)
				cache.noteCoverNodeFailure(attempt.address, requestErr)
			}
			results <- attemptResult{data: data, err: requestErr}
		}()
	}

	preferredIndex := 1
	if !eligible[1] {
		preferredIndex = 0
	}
	launch(preferredIndex)
	var hedgeTimer *time.Timer
	var hedge <-chan time.Time
	if eligible[0] && eligible[1] {
		// Try the Cloudflare edge first. Fall back to the provider origin if
		// the edge remains slow beyond the short hedge window.
		hedgeTimer = time.NewTimer(nativeCoverDuoduoOriginHedgeDelay)
		hedge = hedgeTimer.C
	}
	stopHedge := func() {
		if hedgeTimer != nil {
			hedgeTimer.Stop()
			hedgeTimer = nil
		}
		hedge = nil
	}

	var failures []error
	for {
		if completed == launchedCount && (!eligible[0] || launched[0]) && (!eligible[1] || launched[1]) {
			stopHedge()
			if len(failures) == 0 {
				return nil, nextIndex, errors.New("多多海報下載失敗")
			}
			return nil, nextIndex, errors.Join(failures...)
		}
		select {
		case <-ctx.Done():
			stopHedge()
			return nil, nextIndex, ctx.Err()
		case <-hedge:
			launch(0)
			hedge = nil
		case result := <-results:
			completed++
			if result.err == nil {
				stopHedge()
				cancel()
				return result.data, nextIndex, nil
			}
			failures = append(failures, result.err)
			// A fast edge failure should trigger the original source immediately.
			if !launched[0] && eligible[0] {
				stopHedge()
				launch(0)
			}
		}
	}
}

// nativeCoverRaceStagger is the hedge delay between starting
// consecutive poster attempts in the raced busy-host path.
const nativeCoverRaceStagger = 600 * time.Millisecond

// downloadCoverAttemptsRaced runs the busy-host attempt set
// (primary + shard/mirror domains + Referer/UA variants) as a
// staggered race instead of a serial walk: each next attempt
// starts 600ms after the previous one (or immediately on its
// failure), the first fully validated image wins and cancels
// the rest. Serially, a hanging kkys cover CDN cost 3.5s per
// variant — over 10s of blank card before repair even started
// (Chen 2026-12-30, title posters across the grid). Eligibility
// mirrors the serial loop: the first attempt still respects
// node/per-URL cooldowns, variants always run.
func (cache *nativeCoverCache) downloadCoverAttemptsRaced(
	ctx context.Context,
	drama nativeDrama,
	source string,
	attempts []duoduoPosterAttempt,
) ([]byte, error) {
	type attemptResult struct {
		data []byte
		err  error
	}
	eligible := make([]bool, len(attempts))
	eligibleCount := 0
	for index, attempt := range attempts {
		if attempt.rootRefererRetry ||
			(!cache.coverNodeOnCooldown(attempt.address) &&
				!cache.coverOnCooldown(attempt.address, attempt.referer)) {
			eligible[index] = true
			eligibleCount++
		}
	}
	if eligibleCount == 0 {
		return nil, errors.New("海報節點暫時冷卻，略過重複請求")
	}
	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan attemptResult, len(attempts))
	launched := make([]bool, len(attempts))
	launchedCount := 0
	completed := 0
	next := 0
	launchNext := func() bool {
		for next < len(attempts) && !eligible[next] {
			next++
		}
		if next >= len(attempts) {
			return false
		}
		index := next
		next++
		launched[index] = true
		launchedCount++
		attempt := attempts[index]
		go func() {
			started := time.Now()
			attemptCtx, attemptCancel := context.WithTimeout(
				raceCtx, nativeCoverAttemptTimeout(source, attempt.address),
			)
			data, requestErr := cache.downloadAttempt(
				attemptCtx, attempt.address, attempt.referer, source, "",
				attempt.userAgent, attempt.accept,
			)
			attemptCancel()
			cache.recordDuoduoPosterAttempt(drama, attempt, index+1, started, data, requestErr)
			if requestErr == nil {
				cache.clearCoverFailure(attempt.address, attempt.referer)
				cache.clearCoverNodeFailure(attempt.address)
			} else if !errors.Is(requestErr, context.Canceled) {
				cache.noteCoverFailure(attempt.address, attempt.referer, requestErr)
			}
			results <- attemptResult{data: data, err: requestErr}
		}()
		return true
	}
	launchNext()
	var failures []error
	for {
		if completed == launchedCount && next >= len(attempts) {
			if len(failures) == 0 {
				return nil, errors.New("海報下載失敗")
			}
			return nil, errors.Join(failures...)
		}
		timer := time.NewTimer(nativeCoverRaceStagger)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
			launchNext()
		case result := <-results:
			timer.Stop()
			completed++
			if result.err == nil {
				cancel()
				return result.data, nil
			}
			failures = append(failures, result.err)
			// A fast failure starts the next attempt at once
			// instead of waiting out the stagger.
			launchNext()
		}
	}
}

func duoduoPosterAttempts(address, referer string) []duoduoPosterAttempt {
	var attempts []duoduoPosterAttempt
	seen := map[string]bool{}
	add := func(candidate, candidateReferer string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			return
		}
		identity := candidate + "\x00" + candidateReferer
		if seen[identity] {
			return
		}
		seen[identity] = true
		attempts = append(attempts, duoduoPosterAttempt{
			address: candidate,
			referer: firstNonEmpty(candidateReferer, referer),
		})
	}
	// An http:// poster usually also answers on https://; try the secure
	// variant (and its edge proxy, keeping the pair layout attempts[0]=
	// origin, attempts[1]=wsrv) before the plain-http origin, which some
	// networks reset or downgrade.
	primary := address
	if parsed, err := url.Parse(strings.TrimSpace(address)); err == nil &&
		strings.EqualFold(parsed.Scheme, "http") && validNativeCoverURL(parsed) {
		secure := *parsed
		secure.Scheme = "https"
		primary = secure.String()
	}
	add(primary, referer)
	// Keep the original poster and its globally cached WebP edge variant at
	// the front of the route list; the pair downloader prefers the edge and
	// immediately falls back to the origin on an edge error.
	if proxyURL := duoduoPosterProxyURL(primary); proxyURL != "" {
		add(proxyURL, "https://wsrv.nl/")
	}
	if primary != address {
		add(address, referer)
		if proxyURL := duoduoPosterProxyURL(address); proxyURL != "" {
			add(proxyURL, "https://wsrv.nl/")
		}
	}
	if sourceURL := duoduoBaiduPosterSourceURL(address); sourceURL != "" {
		add(address, "https://www.baidu.com/")
		add(sourceURL, "https://www.bilibili.com/")
		add(sourceURL, "https://www.baidu.com/")
		if proxyURL := duoduoPosterProxyURL(sourceURL); proxyURL != "" {
			add(proxyURL, "https://wsrv.nl/")
		}
	}
	return attempts
}

func validNativeCoverURL(address *url.URL) bool {
	if address == nil ||
		(address.Scheme != "https" && address.Scheme != "http") ||
		address.Hostname() == "" || address.User != nil {
		return false
	}
	// api.zxki.cn exposes a paid image hotlink-bypass API that requires a
	// private API key. It is not a public image CDN and must not be treated as
	// an ordinary poster URL or called without credentials.
	if strings.EqualFold(address.Hostname(), "api.zxki.cn") {
		return false
	}
	return true
}

func (cache *nativeCoverCache) loadAddress(ctx context.Context, drama nativeDrama, force bool) (string, error) {
	drama.Cover = repairLegacyCoverURL(drama)
	address, err := url.Parse(drama.Cover)
	if err != nil || !validNativeCoverURL(address) {
		return "", errors.New("海報網址無效")
	}
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	referer := nativeCoverRefererForDrama(cache.downloader, drama, drama.Cover)
	if force {
		// An explicit retry must bypass a previous failure cooldown. For Duoduo,
		// clear every equivalent URL/Referer attempt, not just the first URL.
		attempts := []duoduoPosterAttempt{{address: drama.Cover, referer: referer}}
		if source == sourceDuoduo {
			attempts = duoduoPosterAttemptsForDrama(drama.Cover, cache.downloader, drama)
		}
		if nativeCoverRetrySource(source) {
			attempts = nativeCoverAttemptsForDrama(drama.Cover, cache.downloader, drama, referer)
		}
		attempts = append(attempts,
			nativeCoverFallbackAttempts(source, drama.Cover, referer)...)
		for _, attempt := range attempts {
			cache.clearCoverFailure(attempt.address, attempt.referer)
		}
	}
	key := nativeCoverCacheDigest(source, drama.Cover, referer)
	path := filepath.Join(cache.directory, key+".img")
	cache.mu.Lock()
	fallback := ""
	if entry, found := cache.entries[key]; found {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() &&
			info.Size() == entry.size &&
			(entry.validated || nativeCoverCacheImageValid(source, "provider", path)) {
			entry.usedAt = time.Now()
			entry.validated = true
			cache.entries[key] = entry
			age := time.Since(entry.updatedAt)
			if !force && age >= 0 && age < nativeCoverTTL {
				cache.mu.Unlock()
				return path, nil
			}
			if !force {
				fallback = path
			}
		} else {
			_ = os.Remove(path)
			delete(cache.entries, key)
			cache.size -= entry.size
		}
	}
	call := cache.pending[key]
	if call == nil {
		if len(cache.pending) >= 256 {
			cache.mu.Unlock()
			return "", errors.New("海报正在加载，请稍后重试")
		}
		call = &nativeCoverCall{done: make(chan struct{})}
		cache.pending[key] = call
		go cache.fetch(key, drama, referer, fallback != "" && !force, call)
	}
	cache.mu.Unlock()
	// If an expired but verified image exists, show it immediately. The
	// refresh goroutine above keeps running and replaces the disk cache in the
	// background; users never wait for a slow origin just to see a poster.
	if fallback != "" && !force {
		return fallback, nil
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-call.done:
		return call.path, call.err
	}
}

func (cache *nativeCoverCache) fetch(key string, drama nativeDrama, referer string, background bool, call *nativeCoverCall) {
	coverSource := canonicalProviderSource(drama.Source)
	if coverSource == "" {
		coverSource = sourceFromDramaID(drama.ID)
	}
	// Queueing for a download slot must not consume the download budget:
	// a full first grid (24-42 posters, 6 slots) otherwise lets later
	// posters time out before their first byte is even requested, which
	// shows up as blank cards that only appear after scrolling/retry.
	// Slot holders are each bounded by their own download budget, so the
	// queue always drains; the generous queue bound only guards against a
	// wedged slot holder.
	queueCtx, queueCancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer queueCancel()
	var data []byte
	var err error
	if background && cache.refreshSlots != nil {
		// Stale-while-revalidate refreshes yield download slots to
		// foreground misses; at most two run at once.
		select {
		case cache.refreshSlots <- struct{}{}:
			defer func() { <-cache.refreshSlots }()
		case <-queueCtx.Done():
			err = queueCtx.Err()
		}
	}
	slots := cache.slots
	if err == nil {
		select {
		case slots <- struct{}{}:
			// Duoduo image mirrors can spend a long time on dead hosts or Referer
			// retries. Bound the initial poster path so the repair pipeline can start
			// sooner; other providers retain the existing 25-second budget.
			ctx, cancel := context.WithTimeout(context.Background(), nativeCoverFetchTimeout(coverSource))
			defer cancel()
			attempts := []duoduoPosterAttempt{{address: drama.Cover, referer: referer}}
			if coverSource == sourceDuoduo {
				attempts = duoduoPosterAttemptsForDrama(drama.Cover, cache.downloader, drama)
			}
			if nativeCoverRetrySource(coverSource) {
				attempts = nativeCoverAttemptsForDrama(
					drama.Cover, cache.downloader, drama, referer,
				)
			}
			// Busy-host variants for every source without its own
			// matrix (see nativeCoverFallbackAttempts).
			attempts = append(attempts,
				nativeCoverFallbackAttempts(coverSource, drama.Cover, referer)...)
			startIndex := 0
			nodeFailureAddress := ""
			var nodeFailureErr error
			if coverSource == sourceDuoduo {
				data, startIndex, err = cache.downloadDuoduoPosterPair(ctx, drama, attempts)
			} else if coverSource != sourceHongguo && len(attempts) > 1 {
				// Busy-host and retry-matrix sources race their
				// variants/mirrors instead of walking serially:
				// javrate first posters all stalled on variant 1
				// then landed together (Chen 2027-01-01).
				// Retry-matrix races only the head variants;
				// the serial walk remains as tail fallback.
				raceAttempts := attempts
				startIndex = len(attempts)
				if nativeCoverRetrySource(coverSource) && len(attempts) > 4 {
					raceAttempts = attempts[:4]
					startIndex = 4
				}
				data, err = cache.downloadCoverAttemptsRaced(ctx, drama, coverSource, raceAttempts)
				if err != nil {
					nodeFailureAddress = drama.Cover
					nodeFailureErr = err
				}
			}
			if startIndex == 0 || err != nil {
				sawAuthError := nativeCoverPolicyError(err)
				// Retry-matrix sources: any first failure — or a
				// cooldown skip of the first attempt, which the
				// persisted failure cache from a previous build
				// produces for every card — must still let the
				// Referer/UA variants run. The old policy-only
				// gate read the generic cooldown error as "not a
				// policy answer" and skipped the whole matrix.
				sawFailure := err != nil
				for index := startIndex; index < len(attempts); index++ {
					if ctx.Err() != nil {
						err = ctx.Err()
						break
					}
					attempt := attempts[index]
					if attempt.rootRefererRetry && !sawAuthError && !sawFailure {
						continue
					}
					if attempt.busyVariant && isPermanentMissingCover(err) {
						continue
					}
					// The retry matrix's variants must run even
					// when the node is cooling: one card walking
					// its variants used to cool the whole poster
					// host (each variant counted as a node
					// failure), after which every other card
					// skipped every variant — the matrix blanked
					// the grid it was meant to save (XMOREX/GetAV
					// posters, Chen 2026-12-21). Node cooldown
					// still skips the first attempt of a fresh
					// card; variants are bounded by the fetch
					// budget and per-URL cooldowns.
					if !attempt.rootRefererRetry &&
						cache.coverNodeOnCooldown(attempt.address) {
						err = errors.New("海報節點暫時冷卻，略過重複請求")
						sawFailure = true
						continue
					}
					// A deliberate policy retry in this same load
					// must not be skipped by the failure cooldown
					// the first attempt just recorded under the
					// same address+Referer (the UA variant).
					if !attempt.rootRefererRetry &&
						cache.coverOnCooldown(attempt.address, attempt.referer) {
						err = errors.New("海報網址暫時冷卻，略過重複請求")
						sawFailure = true
						continue
					}
					cacheClass := ""
					if coverSource == sourceDuoduo {
						cacheClass = "provider"
					}
					// Hongguo covers retry a transient failure once
					// immediately (3s attempt budget) before giving up.
					maxTries := 1
					if coverSource == sourceHongguo {
						maxTries = 2
					}
					for try := 0; try < maxTries; try++ {
						started := time.Now()
						attemptCtx, attemptCancel := context.WithTimeout(
							ctx, nativeCoverAttemptTimeout(coverSource, attempt.address),
						)
						data, err = cache.downloadAttempt(
							attemptCtx, attempt.address, attempt.referer, coverSource, cacheClass,
							attempt.userAgent, attempt.accept,
						)
						attemptCancel()
						cache.recordDuoduoPosterAttempt(drama, attempt, index+1, started, data, err)
						if err == nil || !nativeCoverTransientError(err) || ctx.Err() != nil {
							break
						}
					}
					if err == nil {
						cache.clearCoverFailure(attempt.address, attempt.referer)
						cache.clearCoverNodeFailure(attempt.address)
						break
					}
					if nativeCoverPolicyError(err) {
						sawAuthError = true
					}
					sawFailure = true
					if !(coverSource == sourceHongguo && nativeCoverTransientError(err)) {
						// A transient Hongguo failure must not cool this
						// URL for 90s; the UI auto-retry re-requests it.
						cache.noteCoverFailure(attempt.address, attempt.referer, err)
					}
					// One node-failure note per fetch, not per
					// variant (see the cooldown skip above).
					nodeFailureAddress = attempt.address
					nodeFailureErr = err
				}
			}

			if err != nil && nodeFailureErr != nil {
				cache.noteCoverNodeFailure(nodeFailureAddress, nodeFailureErr)
			}

			// Provider-detail alternatives are checked once by load() -> repair().
			// Do not repeat the same detail API request here after the primary
			// catalogue poster fails; that used to add one full network round trip
			// before the actual fallback pipeline could even start.

			<-slots
		case <-queueCtx.Done():
			err = queueCtx.Err()
		}
	}
	path := filepath.Join(cache.directory, key+".img")
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if err == nil {
		err = writeNativeCacheFile(path, data)
		if err == nil {
			cache.size -= cache.entries[key].size
			now := time.Now()
			cache.entries[key] = nativeCoverEntry{size: int64(len(data)), updatedAt: now, usedAt: now, validated: true}
			cache.size += int64(len(data))
			cache.prune(key)
			call.path = path
		}
	}
	// Expired images are returned directly to non-forced callers by
	// loadAddress. Preserve the actual refresh error in the shared call:
	// an explicit retry may have joined this in-flight refresh.
	if isPermanentMissingCover(err) {
		// A confirmed 404/410 means this exact poster URL has been removed.
		// Do not keep showing an expired image from the same URL's cache.
		_ = os.Remove(path)
		cache.size -= cache.entries[key].size
		delete(cache.entries, key)
	}
	call.err = err
	delete(cache.pending, key)
	close(call.done)
	if err != nil {
		// Host + status only (never the full poster URL), so a device
		// log can tell "no poster URL parsed" (catalog.covers) apart
		// from "poster URL rejected" and by which host/status.
		host := ""
		if parsed, parseErr := url.Parse(strings.TrimSpace(drama.Cover)); parseErr == nil {
			host = strings.ToLower(parsed.Hostname())
		}
		status := 0
		var statusErr *nativeCoverHTTPStatusError
		if errors.As(err, &statusErr) {
			status = statusErr.StatusCode
		}
		cache.downloader.recordDiagnostic(diagnosticEvent{
			Level: "warn", Event: "cover_failed", Source: drama.Source,
			DramaID: drama.ID, Host: host, HTTPStatus: status,
			Message: dedupeDiagnosticLines(err.Error()),
		})
	}
}

func (cache *nativeCoverCache) download(ctx context.Context, address, referer, source, userAgentOverride, acceptOverride string) ([]byte, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(context.WithValue(attemptCtx, nativeCoverNetworkKey{}, true), http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	agent := userAgent
	if userAgentOverride != "" {
		agent = userAgentOverride
	}
	request.Header.Set("User-Agent", agent)
	if referer != "" {
		request.Header.Set("Referer", referer)
	}
	accept := nativeCoverDefaultAccept
	if acceptOverride != "" {
		accept = acceptOverride
	}
	request.Header.Set("Accept", accept)
	// Human-verification batch (GetAV/huaduys/…): posters served
	// from the site's own domain sit behind the same Cloudflare
	// wall as the catalog. The cover download never carried the
	// user-passed session, so every Referer/UA variant was
	// challenged and all posters stayed blank (Chen 2026-12-21).
	// applyVerificationSession only injects for that source's
	// allowlisted hosts and only while the session is fresh;
	// Jable poster paths are untouched.
	switch canonicalProviderSource(source) {
	case sourceGetAV, source5lxtv, sourceJavrate, sourceHuaduys, sourceXO,
		sourcePPNix, sourceGimyAI:
		if cache.downloader != nil {
			applyVerificationSession(request, cache.downloader.cfg.dataDir, source)
		}
	}
	request.Header.Set("Sec-Fetch-Mode", "no-cors")
	request.Header.Set("Sec-Fetch-Dest", "image")
	if source != sourceJable {
		// Browser-shaped image request: the catalog itself was
		// fetched with a desktop Chrome UA + Accept-Language,
		// while poster downloads went out with neither language
		// nor client hints — hotlink policies that compare the
		// two blanked every card (XMOREX/GetAV, Chen 2026-12-21).
		request.Header.Set("Accept-Language", "zh-TW,zh;q=0.9,en;q=0.8")
		site := "cross-site"
		if referer != "" {
			if ref, refErr := url.Parse(referer); refErr == nil &&
				strings.EqualFold(ref.Hostname(), request.URL.Hostname()) {
				site = "same-origin"
			} else if refErr == nil && ref.Hostname() != "" &&
				registrableDomain(ref.Hostname()) ==
					registrableDomain(request.URL.Hostname()) {
				site = "same-site"
			}
		}
		request.Header.Set("Sec-Fetch-Site", site)
		if strings.Contains(agent, "Chrome/") {
			request.Header.Set("Sec-Ch-Ua",
				`"Chromium";v="131", "Google Chrome";v="131", "Not_A Brand";v="24"`)
			request.Header.Set("Sec-Ch-Ua-Mobile", "?0")
			request.Header.Set("Sec-Ch-Ua-Platform", `"Windows"`)
		}
	}
	client := *cache.downloader.client
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !validNativeCoverURL(request.URL) {
			return errors.New("海報重新導向位址無效")
		}
		if referer != "" {
			request.Header.Set("Referer", referer)
		} else {
			request.Header.Del("Referer")
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return nil, &nativeCoverHTTPStatusError{StatusCode: response.StatusCode}
	}
	if !nativeCoverResponseComplete(response) {
		return nil, &nativeCoverHTTPStatusError{StatusCode: response.StatusCode}
	}
	if response.ContentLength > nativeCoverMaxBytes {
		return nil, errors.New("海報檔案過大")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, nativeCoverMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > nativeCoverMaxBytes {
		return nil, errors.New("海報檔案過大")
	}
	data = nativeDecodeCover(data, source)
	if err := nativeValidateCoverImage(data); err != nil {
		return nil, err
	}
	return data, nil
}

const (
	// Reject only tiny pixel/thumbnail placeholders. Some valid source images
	// are intentionally delivered at 16x24 and must remain usable.
	nativeDuoduoPosterMinimumWidth  = 8
	nativeDuoduoPosterMinimumHeight = 12
)

// nativeValidateDuoduoProviderPoster rejects tiny, technically valid image
// containers commonly returned as anti-hotlink placeholders. It is limited to
// provider artwork; external catalogues and verified fallback images are not
// subject to this provider-specific size rule.
func nativeValidateDuoduoProviderPoster(data []byte) error {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// WebP/AVIF/HEIC signatures are accepted by nativeValidateCoverImage,
		// but the standard library may not expose their dimensions.
		if format == "" && nativeIsCoverImage(data) {
			return nil
		}
		return fmt.Errorf("多多影視海報尺寸檢查失敗：%w", err)
	}
	if config.Width < nativeDuoduoPosterMinimumWidth ||
		config.Height < nativeDuoduoPosterMinimumHeight {
		return fmt.Errorf(
			"多多影視海報尺寸過小（%dx%d），疑似防盜鏈佔位圖",
			config.Width, config.Height,
		)
	}
	return nil
}

// nativeMaplePlaceholderPoster reports the site's own no-poster
// artwork: a 100x140 near-white icon PNG (1677 bytes) hosted on
// the poster CDN itself (Chen 2026-12-22 《來自遠方》 detail
// poster was this icon, bound to the right detail id but not a
// real poster). URL heuristics cannot see it; only the bytes
// can. Scoped to maple and to tiny near-white thumbnails so a
// real small poster with actual artwork survives. Rejecting it
// lets the cover pipeline fall through to detail/external
// repair instead of caching the icon for 30 days.
func nativeConvertAVIFCover(data []byte) ([]byte, error) {
	img, err := avif.Decode(bytes.NewReader(data),
		avif.Options{AutoRotate: true, FrameSizeLimit: 4_000_000})
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func nativeMaplePlaceholderPoster(data []byte) bool {
	return nativeBrightGrayPlaceholderPoster(data, 120, 168, 4096)
}

// nativeWebPDimensions reads the canvas size from a WebP
// header (VP8 lossy, VP8L lossless or VP8X extended) without
// decoding pixels — Go has no WebP decoder in this build, so
// image.DecodeConfig cannot see these files at all.
func nativeWebPDimensions(data []byte) (int, int, bool) {
	if len(data) < 21 || string(data[0:4]) != "RIFF" ||
		string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	switch string(data[12:16]) {
	case "VP8 ":
		// Frame tag (3) + start code 9d 01 2a (3), then
		// 14-bit width/height with 2-bit scale each.
		if len(data) < 30 || data[23] != 0x9d || data[24] != 0x01 ||
			data[25] != 0x2a {
			return 0, 0, false
		}
		width := int(data[26]) | int(data[27]&0x3f)<<8
		height := int(data[28]) | int(data[29]&0x3f)<<8
		return width, height, width > 0 && height > 0
	case "VP8L":
		if len(data) < 25 || data[20] != 0x2f {
			return 0, 0, false
		}
		bits := uint32(data[21]) | uint32(data[22])<<8 |
			uint32(data[23])<<16 | uint32(data[24])<<24
		return int(bits&0x3fff) + 1, int((bits>>14)&0x3fff) + 1, true
	case "VP8X":
		if len(data) < 30 {
			return 0, 0, false
		}
		width := int(data[24]) | int(data[25])<<8 | int(data[26])<<16
		height := int(data[27]) | int(data[28])<<8 | int(data[29])<<16
		return width + 1, height + 1, true
	}
	return 0, 0, false
}

// nativeNunuyyPlaceholderPoster reports 努努影院's no-poster artwork:
// a 150x214 near-white gray basket icon (identical hash across
// works, verified 2026-12-26 on 《戀愛方程式》《諸神之戰3》
// 《讓我來告訴你》catalog thumbs; the detail /nnimg/ 270x378 path
// carries the same placeholder). It is a valid image, so without
// this check it was cached and displayed as the poster while the
// real detail/external repair never ran, and the title-artwork
// fallback never showed (Chen 2026-12-26). The pixel check alone
// left a hole: any byte shape the Go decoder cannot fully decode
// slipped through, so a tiny-file shape check backs it up for
// this source — a poster-sized file of at most 2048 bytes that
// does not decode to real artwork is the placeholder, in JPEG
// (806/1392 bytes) or in the WebP re-encode Accept negotiation
// returns today (354/576-608 bytes; 60 sampled real nunuyy
// thumbs were all >= 4194 bytes).
func nativeNunuyyPlaceholderPoster(data []byte) bool {
	if nativeBrightGrayPlaceholderPoster(data, 400, 560, 32768) {
		return true
	}
	if len(data) == 0 || len(data) > 2048 {
		return false
	}
	// Accept negotiation re-encodes the same placeholder as
	// WebP (verified live 2026-12-26: catalog 150x214 at 354
	// bytes, detail 270x378 at 576-608 bytes, identical hash
	// across the three no-poster works). The bright-gray pixel
	// check cannot decode WebP and the tiny-JPEG branch below
	// requires JPEG magic, so the WebP placeholder was cached
	// and displayed as a real poster and repair never ran.
	// A poster-sized WebP this small carries no artwork —
	// sampled real nunuyy thumbs are far larger in either
	// encoding.
	if width, height, ok := nativeWebPDimensions(data); ok {
		return width >= 80 && height >= 80 &&
			width <= 400 && height <= 560
	}
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) {
		return false
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 80 || config.Height < 80 ||
		config.Width > 400 || config.Height > 560 {
		return false
	}
	// Decodable and not bright-gray (checked above) is real
	// artwork, however small; only an undecodable tiny file at
	// poster dimensions matches the placeholder shape.
	_, _, err = image.Decode(bytes.NewReader(data))
	return err != nil
}

// nativeSitePlaceholderPoster is the same bright-gray no-poster
// shape generalized to every source (Chen 2026-12-26): a small
// poster that is >= 98% near-white neutral gray carries no
// artwork worth showing, whatever station served it, and must
// fall through to detail/external repair or the title-artwork
// fallback instead of being cached as the poster. The byte bound
// is wider than nunuyy's so a re-encoded/resized copy of the same
// icon is still caught; the dimension bound keeps full-size
// minimalist artwork out.
func nativeSitePlaceholderPoster(data []byte) bool {
	return nativeBrightGrayPlaceholderPoster(data, 400, 560, 131072)
}

// nativeChaoliuLogoPoster reports chaoliu's site logo served
// as poster artwork: a near-black field with a white ring/V
// glyph and no colour at all (Chen 2027-01-01: 200GANA-3418,
// 300MIUM-1390, 393OTIM-672 cards all showed the same black
// ring after the imgstream2 host and 1v.jpg URL fixes — the
// logo bytes also arrive under per-work poster addresses and
// from cover files cached by older builds, so URL heuristics
// cannot see it; only the pixels can). Scoped to chaoliu and
// to a two-tone neutral shape: >=70% near-black neutral,
// the rest near-white neutral, <2% coloured or mid-tone
// pixels. Real artwork — even a dark cover — carries colour
// or mid-tones well past that bound.
func nativeChaoliuLogoPoster(data []byte) bool {
	// Bounds cover og:image-sized copies of the logo too
	// (1200x630-class, well past the old 800px/128KiB caps —
	// Chen 2027-01-01 detail page still showed the ring).
	// Sampling step grows with the image so the decode/scan
	// cost stays bounded on real large posters.
	if len(data) == 0 || len(data) > 4194304 {
		return false
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 64 || config.Height < 64 ||
		config.Width > 3000 || config.Height > 3000 {
		return false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	step := 2
	if config.Width > 800 || config.Height > 800 {
		step = 6
	}
	bounds := img.Bounds()
	total, nearBlack, nearWhite, other := 0, 0, 0, 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y += step {
		for x := bounds.Min.X; x < bounds.Max.X; x += step {
			r, g, b, _ := img.At(x, y).RGBA()
			r, g, b = r>>8, g>>8, b>>8
			total++
			hi, lo := r, r
			if g > hi {
				hi = g
			}
			if b > hi {
				hi = b
			}
			if g < lo {
				lo = g
			}
			if b < lo {
				lo = b
			}
			switch {
			case hi-lo <= 12 && hi <= 40:
				nearBlack++
			case hi-lo <= 12 && lo >= 200:
				nearWhite++
			default:
				other++
			}
		}
	}
	return total > 0 && nearBlack*100 >= total*70 &&
		nearWhite > 0 && other*100 <= total*3
}

func nativeBrightGrayPlaceholderPoster(data []byte, maxWidth, maxHeight, maxBytes int) bool {
	if len(data) == 0 || len(data) > maxBytes {
		return false
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	// The 64px floor keeps tiny real thumbnails (some sources
	// legitimately serve 16x24 posters) out of the shape.
	if err != nil || config.Width < 64 || config.Height < 64 ||
		config.Width > maxWidth || config.Height > maxHeight {
		return false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	// The icon is entirely bright neutral gray (background
	// 242, glyph 224, verified on the live file); real artwork
	// at this size carries colour or dark pixels.
	bounds := img.Bounds()
	total, brightGray := 0, 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 2 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 2 {
			r, g, b, _ := img.At(x, y).RGBA()
			r, g, b = r>>8, g>>8, b>>8
			total++
			hi, lo := r, r
			if g > hi {
				hi = g
			}
			if b > hi {
				hi = b
			}
			if g < lo {
				lo = g
			}
			if b < lo {
				lo = b
			}
			if lo >= 200 && hi-lo <= 8 {
				brightGray++
			}
		}
	}
	return total > 0 && brightGray*100 >= total*98
}

func nativeCoverCacheImageValid(source, cacheClass, path string) bool {
	// A placeholder cached by an older build must be evicted on
	// first read in a fresh process instead of being served for
	// the 30-day TTL. The bright-gray shape is checked for every
	// source now, but only small files can match it, so large
	// posters are never read back just to validate them.
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	duoduoProvider := source == sourceDuoduo && cacheClass == "provider"
	// chaoliu is excluded from the large-file shortcut: its
	// cached logo can exceed 128KiB at og:image size and was
	// served for the whole TTL without ever being checked.
	if !duoduoProvider && !nativeCoverRetrySource(source) &&
		source != sourceNunuyy && source != sourceChaoliu &&
		info.Size() > 131072 {
		return true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if isAVIFImage(data) {
		// Pre-fix cached AVIF blanks at Dart transcode; evict so
		// the native AVIF->JPEG conversion runs on re-download.
		return false
	}
	if source == sourceNunuyy {
		// Evict a placeholder cached by an older build so the
		// detail/external repair (or the title-artwork fallback)
		// can run on first read.
		return !nativeNunuyyPlaceholderPoster(data)
	}
	if nativeSitePlaceholderPoster(data) {
		return false
	}
	if source == sourceChaoliu && nativeChaoliuLogoPoster(data) {
		// Logo bytes cached by an older build must be evicted
		// so the real poster (or repair) runs on first read.
		return false
	}
	if duoduoProvider || nativeCoverRetrySource(source) {
		if nativeValidateDuoduoProviderPoster(data) != nil {
			return false
		}
	}
	return true
}

func (cache *nativeCoverCache) downloadAttempt(
	ctx context.Context,
	address, referer, source, cacheClass, userAgentOverride, acceptOverride string,
) ([]byte, error) {
	data, err := cache.download(ctx, address, referer, source, userAgentOverride, acceptOverride)
	if err != nil {
		return nil, err
	}
	if isAVIFImage(data) {
		// Decode AVIF natively (pure-Go dav1d port) and cache JPEG:
		// the bundled FFmpeg has no AV1 software decode, so AVIF
		// bytes reaching Dart blanked GetAV 無碼 cards on Windows
		// even though the download succeeded (Chen 2026-12-26;
		// same-stem .jpg also returns AVIF bytes, .webp 404s).
		converted, err := nativeConvertAVIFCover(data)
		if err != nil {
			return nil, fmt.Errorf("%w：AVIF 海報解碼失敗", errNativeCoverInvalidImage)
		}
		data = converted
	}
	if source == sourceDuoduo && cacheClass == "provider" {
		if err := nativeValidateDuoduoProviderPoster(data); err != nil {
			return nil, err
		}
	}
	if source == sourceNunuyy && nativeNunuyyPlaceholderPoster(data) {
		return nil, fmt.Errorf("%w：努努影院海報為站方佔位圖", errNativeCoverInvalidImage)
	}
	if source == sourceChaoliu && nativeChaoliuLogoPoster(data) {
		return nil, fmt.Errorf("%w：chaoliu 海報為站方 logo", errNativeCoverInvalidImage)
	}
	if nativeSitePlaceholderPoster(data) {
		// Same bright-gray no-poster shape on any source
		// (楓林網 icon included): reject so detail/external
		// repair runs, and with no real poster anywhere the
		// card shows the title-artwork fallback, never the
		// white placeholder (Chen 2026-12-26).
		return nil, fmt.Errorf("%w：海報為站方佔位圖", errNativeCoverInvalidImage)
	}
	if nativeCoverRetrySource(source) {
		// A tiny valid-image anti-hotlink placeholder must not
		// count as success: it was cached for 30 days and the
		// retry matrix never ran again. Rejecting it as an
		// invalid image keeps the variants walking.
		if err := nativeValidateDuoduoProviderPoster(data); err != nil {
			return nil, fmt.Errorf("%w：%v", errNativeCoverInvalidImage, err)
		}
	}
	return data, nil
}

func nativeCoverResponseComplete(response *http.Response) bool {
	if response == nil {
		return false
	}
	if response.StatusCode == http.StatusOK {
		return true
	}
	if response.StatusCode != http.StatusPartialContent {
		return false
	}
	value := strings.TrimSpace(response.Header.Get("Content-Range"))
	if !strings.HasPrefix(strings.ToLower(value), "bytes ") {
		return false
	}
	rangeAndTotal := strings.TrimSpace(value[len("bytes "):])
	byteRange, totalValue, found := strings.Cut(rangeAndTotal, "/")
	if !found {
		return false
	}
	startValue, endValue, found := strings.Cut(strings.TrimSpace(byteRange), "-")
	if !found {
		return false
	}
	start, startErr := strconv.ParseInt(strings.TrimSpace(startValue), 10, 64)
	end, endErr := strconv.ParseInt(strings.TrimSpace(endValue), 10, 64)
	total, totalErr := strconv.ParseInt(strings.TrimSpace(totalValue), 10, 64)
	return startErr == nil && endErr == nil && totalErr == nil &&
		start == 0 && total > 0 && end >= 0 && end+1 == total
}

func nativeDecodeCover(data []byte, source ...string) []byte {
	if nativeIsCoverImage(data) {
		return data
	}
	// Some poster CDNs return a gzip-wrapped image body while still labelling
	// it as image/jpeg or image/png. Go only transparently decompresses HTTP
	// responses when Content-Encoding is set; unwrap a raw gzip body as a
	// bounded fallback, then validate the actual image signature.
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		reader, err := gzip.NewReader(bytes.NewReader(data))
		if err == nil {
			decoded, readErr := io.ReadAll(io.LimitReader(reader, nativeCoverMaxBytes+1))
			closeErr := reader.Close()
			if readErr == nil && closeErr == nil &&
				len(decoded) > 0 && len(decoded) <= nativeCoverMaxBytes &&
				nativeIsCoverImage(decoded) {
				return decoded
			}
		}
	}
	encrypted := data
	if bytes.HasPrefix(encrypted, []byte("Salted__")) && len(encrypted) > 16 {
		encrypted = encrypted[16:]
	}
	if len(encrypted) > 0 {
		block, err := aes.NewCipher([]byte("f5d965df75336270"))
		if err == nil {
			plain := make([]byte, (len(encrypted)+aes.BlockSize-1)/aes.BlockSize*aes.BlockSize)
			copy(plain, encrypted)
			cipher.NewCBCDecrypter(block, []byte("97b60394abc2fbe1")).CryptBlocks(plain, plain)
			plain = plain[:len(encrypted)]
			if unpadded, err := pkcs7Unpad(plain, aes.BlockSize); err == nil {
				plain = unpadded
			}
			if nativeIsCoverImage(plain) {
				return plain
			}
		}
	}
	plain := append([]byte(nil), data...)
	key := []byte("2019ysapp7527")
	for index := 0; index < min(100, len(plain)); index++ {
		plain[index] ^= key[index%len(key)]
	}
	if nativeIsCoverImage(plain) {
		return plain
	}
	return data
}

func nativeValidateCoverImage(data []byte) error {
	if !nativeIsCoverImage(data) {
		return errNativeCoverInvalidImage
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// WebP/AVIF/HEIC/BMP are accepted by signature here. Duoduo's
		// preferred wsrv.nl path is normalized to JPEG and fully decoded.
		if format == "" {
			return nil
		}
		return fmt.Errorf("%w：海報影像標頭解碼失敗：%w", errNativeCoverInvalidImage, err)
	}
	if config.Width <= 0 || config.Height <= 0 ||
		config.Width > 8192 || config.Height > 8192 ||
		int64(config.Width)*int64(config.Height) > 20_000_000 {
		return fmt.Errorf("%w：海報影像尺寸無效", errNativeCoverInvalidImage)
	}
	if _, format, err = image.Decode(bytes.NewReader(data)); err != nil {
		if format == "" {
			return nil
		}
		return fmt.Errorf("%w：海報影像解碼失敗：%w", errNativeCoverInvalidImage, err)
	}
	return nil
}

func nativeIsCoverImage(data []byte) bool {
	if isHEICImage(data) || isAVIFImage(data) {
		return true
	}
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) ||
		bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) || bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return true
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return true
	}
	if len(data) >= 2 && data[0] == 'B' && data[1] == 'M' {
		return true
	}
	if len(data) >= 16 && string(data[4:8]) == "ftyp" {
		switch string(data[8:12]) {
		case "avif", "avis", "heic", "heix", "hevc", "hevx", "mif1":
			return true
		}
	}
	return false
}

func (cache *nativeCoverCache) prune(keep string) {
	if cache.size <= cache.limit && len(cache.entries) <= nativeCoverCacheEntries {
		return
	}
	keys := make([]string, 0, len(cache.entries))
	for key := range cache.entries {
		if key != keep {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return cache.entries[keys[i]].usedAt.Before(cache.entries[keys[j]].usedAt) })
	for _, key := range keys {
		if cache.size <= cache.limit && len(cache.entries) <= nativeCoverCacheEntries {
			break
		}
		if err := os.Remove(filepath.Join(cache.directory, key+".img")); err == nil || errors.Is(err, os.ErrNotExist) {
			cache.size -= cache.entries[key].size
			delete(cache.entries, key)
		}
	}
}

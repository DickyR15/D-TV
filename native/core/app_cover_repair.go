package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type nativeCoverNetworkKey struct{}

type nativeCoverRepair struct {
	done            chan struct{}
	providerAddress string
	address         string
	err             error
	retryAt         time.Time
	// noPoster is a confirmed absent-poster verdict: the
	// primary poster was a site placeholder / 404 / 410 /
	// invalid / missing and the whole repair chain (provider
	// detail plus external catalogues) found nothing, with no
	// transient failure in the chain. cover binds the verdict
	// to the exact primary address it judged ("" when the
	// catalogue supplied no usable primary), so a later row
	// carrying a different cover URL is never suppressed by it.
	noPoster bool
	cover    string
}

// errNativeCoverNoPoster is the fast sentinel a non-force load
// returns while a confirmed no-poster verdict is in its
// cooldown, instead of re-running the external repair chain.
// The Dart widget matches 暫無可用海報 as a no-poster verdict:
// title artwork at once, no automatic retry, no retry button.
var errNativeCoverNoPoster = errors.New("暫無可用海報")

const (
	// Ordinary repair outcomes (success or transient failure)
	// keep the short refresh window they always had.
	nativeCoverRepairTransientCooldown = 5 * time.Minute
	// A confirmed no-poster verdict holds for most of a day:
	// the site placeholder and every external catalogue have
	// already answered, and re-asking on every remount only
	// delays the title artwork. A manual force load bypasses
	// it, and a changed cover URL does not match it.
	nativeCoverNoPosterCooldown = 18 * time.Hour
	// Repair budgets. A primary poster already proven to be
	// the site placeholder gets the short budget: the external
	// chain is a long shot for an unreleased/placeholder title,
	// and the card should settle on its title artwork quickly
	// instead of holding the loading surface for the full
	// chain. Every other primary keeps the full budget.
	nativeCoverRepairBudgetDefault     = 22 * time.Second
	nativeCoverRepairBudgetPlaceholder = 8 * time.Second
)

func nativeCoverRepairBudget(placeholderPrimary bool) time.Duration {
	if placeholderPrimary {
		return nativeCoverRepairBudgetPlaceholder
	}
	return nativeCoverRepairBudgetDefault
}

// nativeCoverRepairVerdict carries what load() already proved
// about the primary poster into repair(), which otherwise only
// sees its own provider/external failures and cannot tell a
// confirmed absent poster from a transient primary failure
// whose external search happened to miss.
type nativeCoverRepairVerdict struct {
	primaryErr  error
	cover       string
	placeholder bool
	// transientPrimary: the poster host reset/timed out/5xx'd.
	// The poster exists; re-fetching the provider detail page
	// per card (kkys detail ~8s on the slow domain) only queues
	// the whole grid behind repair slots while the UI slot is
	// held. External lookup still runs on the short budget.
	transientPrimary bool
}

// nativeCoverPrimaryNoPoster reports primary-poster failures
// that prove there is no poster at the catalogue address: the
// site placeholder image, a retired URL (404/410), an invalid
// image/URL, or no usable primary address at all. Transient
// answers (timeout, 5xx, 401/403 hotlink denial, cooldown)
// are not proof and keep the ordinary retry behaviour.
func nativeCoverPrimaryNoPoster(err error) bool {
	if err == nil {
		return false
	}
	if isPermanentMissingCover(err) ||
		errors.Is(err, errNativeCoverInvalidImage) {
		return true
	}
	message := err.Error()
	for _, marker := range []string{
		"佔位圖",
		"片源尚未提供原始海報網址",
		"海報網址無效",
		"海報資料無效",
		"暫無可用海報",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// nativeCoverRepairTransient reports repair-chain failures
// that leave the verdict unconfirmed: a catalogue that timed
// out, was rate-limited/blocked, or never initialised might
// still hold the poster, so the long no-poster cooldown must
// not lock it out. Plain catalogue misses are not transient.
func nativeCoverRepairTransient(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) ||
		nativeCoverTransientError(err) {
		return true
	}
	message := err.Error()
	for _, marker := range []string{
		"冷卻", "正在載入", "尚未初始化", "請稍後重試",
		"context deadline", "Client.Timeout", "i/o timeout",
		"connection refused", "connection reset", "no such host",
		"TLS handshake", "unexpected EOF",
		"HTTP 401", "HTTP 403", "HTTP 408", "HTTP 425",
		"HTTP 429", "HTTP 500", "HTTP 501", "HTTP 502",
		"HTTP 503", "HTTP 504",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// nativeCoverRepairCooldown decides the retry window for a
// finished repair. Only a proven-absent primary whose repair
// chain completed without a transient failure earns the long
// no-poster cooldown; everything else keeps the short window.
func nativeCoverRepairCooldown(
	verdict nativeCoverRepairVerdict,
	repairErr error,
) (time.Duration, bool) {
	if repairErr == nil ||
		!nativeCoverPrimaryNoPoster(verdict.primaryErr) ||
		nativeCoverRepairTransient(repairErr) {
		return nativeCoverRepairTransientCooldown, false
	}
	return nativeCoverNoPosterCooldown, true
}

// noPosterCoverActive reports a live confirmed no-poster
// verdict for this work bound to this exact primary address.
// Strict poster sources never take part: their artwork is
// re-derived per card and a saved verdict must not answer for
// a fresh row (Jable is not strict and is unaffected in
// normal operation, where its posters simply load).
func (cache *nativeCoverCache) noPosterCoverActive(id, primaryAddress string) bool {
	if nativeStrictPosterID(id) {
		return false
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	repair := cache.repairs[id]
	return repair != nil && repair.noPoster &&
		!repair.retryAt.IsZero() &&
		time.Now().Before(repair.retryAt) &&
		repair.cover == strings.TrimSpace(primaryAddress)
}

// nativeKnownNoPosterWork reports works proven to have no
// poster anywhere, known before any fetch (Chen 2026-12-27):
// 努努影院《戀愛方程式》《諸神之戰3》《讓我來告訴你》are
// unreleased (site year 2030), the site serves only its 806B
// placeholder icon on both the catalog /nnimg2/ and detail
// /nnimg/ paths, and provider detail plus every external
// catalogue (incl. cross-source exact-title) already missed.
// Chen directed skipping the official image entirely and
// presenting the title poster directly on load, cold start
// included, instead of the title card arriving only after
// the placeholder fetch + repair chain.
//
// Identification is source + exact normalized title because
// nothing else can identify them before a fetch: their cover
// URLs are ordinary per-work numeric paths with no
// placeholder marker — the placeholder is only recognizable
// from its bytes (nativeNunuyyPlaceholderPoster), and
// fetching those bytes is exactly the slow path being
// skipped. A generic placeholder-URL rule must NOT skip the
// fetch: for other works a placeholder/logo catalog URL is
// what the detail/external repair chain exists to replace
// with a real poster. The generic fast paths remain the
// persisted 18h verdict above and the Dart session verdict
// set; this registry is only for works already proven
// posterless end to end. Mirrors
// CachedCoverImage.isKnownNoPosterWork in lib/widgets.dart,
// which paints the title artwork on the first frame without
// mounting the cover image at all. If a real poster ever
// appears, removing the title here (and in Dart) is the way
// back; there is deliberately no retry button and even a
// force load answers with the sentinel.
func nativeKnownNoPosterWork(drama nativeDrama) bool {
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	if source != sourceNunuyy {
		return false
	}
	for _, title := range []string{drama.Title, drama.OriginalTitle} {
		switch nativeNormalizeKnownNoPosterTitle(title) {
		case "戀愛方程式", "諸神之戰3", "讓我來告訴你":
			return true
		}
	}
	return false
}

// nativeNormalizeKnownNoPosterTitle folds exactly the
// characters in the registered titles (the site serves
// simplified titles, the app displays traditional) and drops
// spacing/punctuation/fullwidth-digit variation. Anything
// else must match exactly, so a sequel or spinoff
// （戀愛方程式外傳） never matches.
func nativeNormalizeKnownNoPosterTitle(value string) string {
	fold := map[rune]rune{
		'恋': '戀', '爱': '愛', '诸': '諸', '战': '戰',
		'让': '讓', '来': '來', '诉': '訴', '３': '3',
	}
	var normalized strings.Builder
	for _, character := range strings.TrimSpace(value) {
		if folded, ok := fold[character]; ok {
			character = folded
		}
		switch character {
		case ' ', '\t', '\n', '\r', '　', '.', '。', '．', '…',
			'·', '・', '-', '—', '_':
			continue
		}
		normalized.WriteRune(character)
	}
	return normalized.String()
}

// clearNoPosterVerdict drops a confirmed no-poster verdict
// after a poster for the work actually loaded: the verdict
// judged an earlier state of the primary address (e.g. an
// invalid-image response a manual force retry then replaced
// with a real image), and must not answer over the cached
// image after a restart or its expiry.
func (cache *nativeCoverCache) clearNoPosterVerdict(id string) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	repair := cache.repairs[id]
	if repair == nil || !repair.noPoster {
		return
	}
	repair.noPoster = false
	repair.cover = ""
	if repair.err == errNativeCoverNoPoster {
		repair.err = nil
	}
	cache.persistCoverRepairsLocked()
}

// cachedCoverPath checks the on-disk cache without starting a network request.
// A verified fallback image can therefore render immediately while an origin
// URL is slow or temporarily unreachable.
func (cache *nativeCoverCache) cachedCoverPath(key, source, cacheClass string) (string, bool) {
	path := filepathJoinCover(cache.directory, key+".img")
	cache.mu.Lock()
	defer cache.mu.Unlock()
	entry, found := cache.entries[key]
	if !found {
		return "", false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != entry.size ||
		(!entry.validated && !nativeCoverCacheImageValid(source, cacheClass, path)) {
		_ = os.Remove(path)
		delete(cache.entries, key)
		cache.size -= entry.size
		return "", false
	}
	age := time.Since(entry.updatedAt)
	if age < 0 || age >= nativeCoverTTL {
		return "", false
	}
	entry.usedAt = time.Now()
	entry.validated = true
	cache.entries[key] = entry
	return path, true
}

func (cache *nativeCoverCache) cachedPrimaryCoverPath(drama nativeDrama) (string, bool) {
	if cache.downloader == nil {
		return "", false
	}
	drama.Cover = repairLegacyCoverURL(drama)
	if drama.Cover == "" {
		return "", false
	}
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	referer := nativeCoverRefererForDrama(cache.downloader, drama, drama.Cover)
	return cache.cachedCoverPath(
		nativeCoverCacheDigest(source, drama.Cover, referer),
		source, "provider")
}

func (cache *nativeCoverCache) cachedAlternativeCoverPath(
	drama nativeDrama,
	address string,
	referer string,
	cacheClass string,
) (string, bool) {
	address = strings.TrimSpace(address)
	parsed, err := url.Parse(address)
	if err != nil || !validNativeCoverURL(parsed) {
		return "", false
	}
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	if referer == "" {
		if cache.downloader == nil {
			return "", false
		}
		referer = nativeCoverFallbackReferer(cache.downloader, drama, address)
	}
	return cache.cachedCoverPath(
		nativeCoverCacheDigest(source, cacheClass, address, referer),
		source, cacheClass)
}

// load keeps a strict source-preference order:
// catalogue poster -> provider detail poster -> external poster.
func (cache *nativeCoverCache) load(ctx context.Context, drama nativeDrama, force bool) (string, error) {
	// Known no-poster works (see nativeKnownNoPosterWork)
	// answer with the sentinel before any cached-image,
	// network or repair work — even on a force load, and
	// even if an earlier build cached a fallback for them:
	// the title artwork is the final poster, and a stale
	// wrong-work fallback must never resurface over it. The
	// Dart card normally never calls here for these works;
	// this keeps every other caller (player poster blur,
	// format fallbacks) equally fetch-free.
	if nativeKnownNoPosterWork(drama) {
		return "", errNativeCoverNoPoster
	}
	requestedForce := force
	// Curated official artwork is an exact-record external override. Resolve its
	// address without I/O now; check its local cache alongside other verified
	// fallbacks before any remote poster or metadata request.
	preferredOfficialAddress := ""
	preferredOfficialOverride := false
	if cache.downloader != nil {
		preferredOfficialAddress, _ = nativePreferredOfficialPosterAddress(drama)
		if entry, ok := nativeVerifiedOfficialPosterEntry(drama); ok && entry.preferred {
			preferredOfficialOverride = entry.overrideProvider
		}
	}
	// Remember a placeholder primary before it is stripped
	// below: it earns the repair chain the short budget.
	placeholderCoverURL := providerCoverLooksLikePlaceholder(drama.Cover)
	// A cached site logo / placeholder (123AV og:image) is not a
	// poster: treat it as absent so the real catalog/detail artwork
	// or repair wins, and never serve the logo from cache as cover.
	if providerCoverLooksLikePlaceholder(drama.Cover) {
		drama.Cover = ""
	}
	if providerCoverLooksLikePlaceholder(drama.FallbackCover) {
		drama.FallbackCover = ""
	}
	if providerCoverLooksLikePlaceholder(drama.ProviderFallbackCover) {
		drama.ProviderFallbackCover = ""
	}
	keptCandidates := drama.CoverCandidates[:0]
	for _, candidate := range drama.CoverCandidates {
		if !providerCoverLooksLikePlaceholder(candidate) {
			keptCandidates = append(keptCandidates, candidate)
		}
	}
	drama.CoverCandidates = keptCandidates
	// XMOREX/GetAV/5lxtv strict poster identity (#2986/#2993):
	// a persisted fallback/repair address must never outrank
	// or replace the
	// fresh catalog poster — the shared ad creative (XMOREX)
	// and the previous category's poster (GetAV) survived
	// exactly there, served from cache before the new primary
	// was even tried, until a manual force refresh. Only the
	// card's own cover/candidates, then a freshly derived
	// detail repair (XMOREX/5lxtv og:image / GetAV candidates),
	// may display; no external title-matched artwork either.
	strictPoster := nativeStrictPosterSource(drama)
	if strictPoster {
		drama.FallbackCover = ""
		drama.ProviderFallbackCover = ""
	}
	primaryAddress := strings.TrimSpace(drama.Cover)

	// Some provider URLs return a valid image container with an anti-hotlink
	// notice instead of the poster. For these exact, verified records, prefer
	// the official image (including its local cache) before trusting the
	// provider's previously cached placeholder.
	if preferredOfficialOverride && preferredOfficialAddress != "" {
		officialAddresses := nativePreferredOfficialPosterAddresses(drama)
		if !force {
			// Reuse any already-cached curated artwork before downloading.
			for _, officialAddress := range officialAddresses {
				referer := nativeCoverFallbackReferer(
					cache.downloader, drama, officialAddress,
				)
				if path, ok := cache.cachedAlternativeCoverPath(
					drama, officialAddress, referer, "external",
				); ok {
					return path, nil
				}
			}
			// A verified repaired image from an earlier run takes precedence
			// over a new network request, preserving instant repeat opens.
			_, cachedExternal := cache.cachedRepair(drama.ID)
			for _, externalAddress := range duoduoUniqueStrings([]string{
				strings.TrimSpace(drama.FallbackCover),
				cachedExternal,
			}) {
				if externalAddress == "" || externalAddress == primaryAddress {
					continue
				}
				if path, ok := cache.cachedAlternativeCoverPath(
					drama, externalAddress,
					nativeCoverFallbackReferer(cache.downloader, drama, externalAddress),
					"external",
				); ok {
					return path, nil
				}
			}
		}
		// Try every verified official mirror only after checking local cache.
		for _, officialAddress := range officialAddresses {
			path, err := cache.loadAlternativeAddress(
				ctx, drama, officialAddress,
				nativeCoverFallbackReferer(cache.downloader, drama, officialAddress),
				"external", force,
			)
			if err == nil {
				return path, nil
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
		}
	}
	primaryErr := errors.New("片源尚未提供原始海報網址")

	// Reuse verified local images before contacting remote hosts. For any
	// record that has already been repaired, its external fallback was saved
	// only after strict identity matching and full image-signature validation.
	// Check that durable fallback before a possibly hotlink-blocked catalogue
	// image cache, just as the exact 永生 override does. This gives all repaired
	// posters the same instant second-open behavior instead of special-casing
	// one title.
	if !force && !preferredOfficialOverride {
		_, cachedExternal := cache.cachedRepair(drama.ID)
		for _, externalAddress := range duoduoUniqueStrings([]string{
			strings.TrimSpace(drama.FallbackCover),
			cachedExternal,
		}) {
			if externalAddress == "" || externalAddress == primaryAddress {
				continue
			}
			if path, ok := cache.cachedAlternativeCoverPath(
				drama, externalAddress,
				nativeCoverFallbackReferer(cache.downloader, drama, externalAddress), "external",
			); ok {
				return path, nil
			}
		}
	}
	if !force {
		if preferredOfficialAddress != "" {
			if path, ok := cache.cachedAlternativeCoverPath(
				drama, preferredOfficialAddress,
				nativeCoverFallbackReferer(cache.downloader, drama, preferredOfficialAddress), "external",
			); ok {
				return path, nil
			}
		} else {
			if path, ok := cache.cachedPrimaryCoverPath(drama); ok {
				return path, nil
			}
			for _, candidate := range nativeUniqueCoverAddresses(drama.CoverCandidates...) {
				if candidate == primaryAddress {
					continue
				}
				if path, ok := cache.cachedAlternativeCoverPath(
					drama, candidate,
					nativeCoverRefererForDrama(cache.downloader, drama, candidate), "provider",
				); ok {
					return path, nil
				}
			}
			cachedProvider, _ := cache.cachedRepair(drama.ID)
			providerAddress := firstNonEmpty(strings.TrimSpace(drama.ProviderFallbackCover), cachedProvider)
			if providerAddress != "" && providerAddress != primaryAddress {
				if path, ok := cache.cachedAlternativeCoverPath(
					drama, providerAddress,
					nativeCoverFallbackReferer(cache.downloader, drama, providerAddress), "provider",
				); ok {
					return path, nil
				}
			}
		}

		_, cachedExternal := cache.cachedRepair(drama.ID)
		for _, externalAddress := range duoduoUniqueStrings([]string{
			strings.TrimSpace(drama.FallbackCover),
			cachedExternal,
		}) {
			if externalAddress == "" || externalAddress == primaryAddress {
				continue
			}
			if path, ok := cache.cachedAlternativeCoverPath(
				drama, externalAddress,
				nativeCoverFallbackReferer(cache.downloader, drama, externalAddress), "external",
			); ok {
				return path, nil
			}
		}
	}

	// A live confirmed no-poster verdict for this exact primary
	// address answers at once when nothing else could still
	// produce a poster: no curated official artwork, no
	// catalogue candidates and no saved fallback addresses.
	// Cached verified images above still win, a manual force
	// load bypasses the verdict, and any other shape falls
	// through to the ordinary attempts plus the pre-repair
	// check below.
	if !requestedForce && !strictPoster &&
		preferredOfficialAddress == "" &&
		len(drama.CoverCandidates) == 0 &&
		strings.TrimSpace(drama.FallbackCover) == "" &&
		strings.TrimSpace(drama.ProviderFallbackCover) == "" &&
		cache.noPosterCoverActive(drama.ID, primaryAddress) {
		return "", errNativeCoverNoPoster
	}

	// Exact, independently verified official artwork retains override
	// semantics, including over stale or hotlink-denial images already cached
	// under the original source URL.
	if preferredOfficialAddress != "" && !preferredOfficialOverride {
		path, err := cache.loadAlternativeAddress(
			ctx, drama, preferredOfficialAddress,
			nativeCoverFallbackReferer(cache.downloader, drama, preferredOfficialAddress), "external", force,
		)
		if err == nil {
			return path, nil
		}
	}

	if primaryAddress != "" {
		path, err := cache.loadAddress(ctx, drama, force)
		if err == nil {
			cache.clearNoPosterVerdict(drama.ID)
			return path, nil
		}
		if ctx.Err() != nil {
			return path, err
		}
		primaryErr = err
		// A transient Hongguo CDN failure (already retried once in
		// fetch) must not enter the long repair chain of metadata /
		// external lookups; surface it so the UI auto-retry simply
		// re-requests the main cover URL.
		source := canonicalProviderSource(drama.Source)
		if source == "" {
			source = sourceFromDramaID(drama.ID)
		}
		if source == sourceHongguo && nativeCoverTransientError(err) {
			return "", err
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	// The catalogue can supply several artwork fields. Keep the original first,
	// then try every other provider URL before another metadata or external lookup.
	// Multi-domain real-time failover: candidates on a host that is
	// not cooling go before candidates on a busy/cooling host, so a
	// busy domain never delays a healthy mirror of the same poster.
	candidates := nativeUniqueCoverAddresses(drama.CoverCandidates...)
	sort.SliceStable(candidates, func(i, j int) bool {
		return !cache.coverNodeOnCooldown(candidates[i]) &&
			cache.coverNodeOnCooldown(candidates[j])
	})
	for _, candidate := range candidates {
		if candidate == primaryAddress {
			continue
		}
		path, err := cache.loadAlternativeAddress(
			ctx, drama, candidate,
			nativeCoverRefererForDrama(cache.downloader, drama, candidate), "provider", force,
		)
		if err == nil {
			return path, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		force = true
	}

	cachedProvider, cachedExternal := cache.cachedRepair(drama.ID)
	providerAddress := firstNonEmpty(strings.TrimSpace(drama.ProviderFallbackCover), cachedProvider)
	if providerAddress != "" && providerAddress != primaryAddress {
		path, err := cache.loadAlternativeAddress(
			ctx, drama, providerAddress,
			nativeCoverFallbackReferer(cache.downloader, drama, providerAddress), "provider", force,
		)
		if err == nil {
			return path, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		force = true
	}

	// FallbackCover and cachedExternal are saved only after a strict identity
	// match and a complete image-signature check. Try their local cache entries
	// before refreshing provider details; a previously repaired poster should
	// not wait for another metadata round trip every time a catalogue is opened.
	for _, externalAddress := range duoduoUniqueStrings([]string{
		strings.TrimSpace(drama.FallbackCover),
		cachedExternal,
	}) {
		if externalAddress == "" || externalAddress == primaryAddress || externalAddress == providerAddress {
			continue
		}
		path, err := cache.loadAlternativeAddress(
			ctx, drama, externalAddress,
			nativeCoverFallbackReferer(cache.downloader, drama, externalAddress),
			"external", requestedForce,
		)
		if err == nil {
			return path, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		force = true
	}

	// Every address this row carries has now been tried. A live
	// confirmed no-poster verdict for this exact primary
	// address stops here instead of re-running the external
	// repair chain — the mutated force flag above (a failed
	// candidate/fallback attempt) must not bypass the verdict;
	// only the caller's own force load may.
	if !requestedForce && !strictPoster &&
		cache.noPosterCoverActive(drama.ID, primaryAddress) {
		return "", errors.Join(primaryErr, errNativeCoverNoPoster)
	}
	verdict := nativeCoverRepairVerdict{
		primaryErr: primaryErr,
		cover:      primaryAddress,
		placeholder: placeholderCoverURL ||
			strings.Contains(primaryErr.Error(), "佔位圖"),
		transientPrimary: primaryAddress != "" &&
			nativeCoverTransientError(primaryErr),
	}

	// Refresh provider metadata only when no previously validated local poster
	// can be reused. This still refreshes expired or unavailable fallback URLs.
	// Strict sources re-derive repair every time: the repair
	// cache is keyed by work id alone, so a previous
	// category's derived address must not answer for the new
	// catalog row. The derived image file itself still hits
	// the address-keyed cover cache.
	providerAddress, repairedExternal, repairErr := cache.repairWithVerdict(ctx, drama, force || strictPoster, !strictPoster, verdict)
	if providerAddress != "" && providerAddress != primaryAddress {
		path, err := cache.loadAlternativeAddress(
			ctx, drama, providerAddress,
			nativeCoverFallbackReferer(cache.downloader, drama, providerAddress), "provider", false,
		)
		if err == nil {
			return path, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		force = true
	}
	if repairedExternal != "" && repairedExternal != primaryAddress && repairedExternal != providerAddress {
		path, err := cache.loadAlternativeAddress(
			ctx, drama, repairedExternal,
			nativeCoverFallbackReferer(cache.downloader, drama, repairedExternal), "external", false,
		)
		if err == nil {
			return path, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		force = true
	}

	if force && repairErr == nil {
		providerAddress, repairedExternal, repairErr = cache.repairWithVerdict(ctx, drama, true, !strictPoster, verdict)
		if providerAddress != "" && providerAddress != primaryAddress {
			path, err := cache.loadAlternativeAddress(
				ctx, drama, providerAddress,
				nativeCoverFallbackReferer(cache.downloader, drama, providerAddress), "provider", force,
			)
			if err == nil {
				return path, nil
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
		}
		if repairedExternal != "" && repairedExternal != primaryAddress && repairedExternal != providerAddress {
			path, _, err := cache.loadExternalPoster(ctx, drama, repairedExternal, force)
			if err == nil {
				return path, nil
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
		}
	}
	if repairErr != nil {
		return "", errors.Join(primaryErr, repairErr)
	}
	return "", primaryErr
}

// loadExternalPoster downloads an external poster and, when that URL fails,
// retries with a strict Bangumi title/type/year match. This covers stale Douban
// CDN URLs, hotlink/authorization denials and old cached proxy URLs without
// accepting a loose title search result.
func (cache *nativeCoverCache) loadExternalPoster(
	ctx context.Context,
	drama nativeDrama,
	address string,
	force bool,
) (string, string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", "", errors.New("外部海報網址是空的")
	}
	path, primaryErr := cache.loadAlternativeAddress(
		ctx, drama, address,
		nativeCoverFallbackReferer(cache.downloader, drama, address), "external", force,
	)
	if primaryErr == nil {
		return path, address, nil
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	// Avoid repeating the same Bangumi request when the preferred URL already
	// came from Bangumi itself.
	parsed, parseErr := url.Parse(address)
	if parseErr == nil {
		host := strings.ToLower(parsed.Hostname())
		if host == "bgm.tv" || strings.HasSuffix(host, ".bgm.tv") {
			return "", "", primaryErr
		}
	}
	if cache.downloader == nil {
		return "", "", primaryErr
	}

	// A previously cached external fallback can become unavailable after its
	// CDN disappears. Re-check exact, curated official programme artwork before
	// falling back to a third-party title search.
	var officialErr error
	if officialAddress, ok := nativeVerifiedOfficialPosterAddress(drama); ok && officialAddress != address {
		officialPath, err := cache.loadAlternativeAddress(
			ctx, drama, officialAddress,
			nativeCoverFallbackReferer(cache.downloader, drama, officialAddress), "external", force,
		)
		if err == nil {
			return officialPath, officialAddress, nil
		}
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		officialErr = fmt.Errorf("官方節目海報下載失敗：%w", err)
	}

	bangumiAddress, bangumiErr := cache.downloader.bangumiPosterAddress(ctx, drama)
	if bangumiErr != nil {
		return "", "", errors.Join(primaryErr, officialErr, bangumiErr)
	}
	if bangumiAddress == "" || bangumiAddress == address {
		return "", "", errors.Join(primaryErr, officialErr)
	}
	fallbackPath, fallbackErr := cache.loadAlternativeAddress(
		ctx, drama, bangumiAddress,
		nativeCoverFallbackReferer(cache.downloader, drama, bangumiAddress), "external", force,
	)
	if fallbackErr != nil {
		return "", "", errors.Join(primaryErr, officialErr, fallbackErr)
	}
	return fallbackPath, bangumiAddress, nil
}

const nativeCoverRepairCacheFile = "repairs-v1.json"
const nativeCoverRepairCacheMaxBytes = 1 << 20
const nativeCoverRepairCacheEntries = 512

type nativeCoverRepairRecord struct {
	ProviderAddress string    `json:"providerAddress,omitempty"`
	Address         string    `json:"address,omitempty"`
	RetryAt         time.Time `json:"retryAt"`
	Failed          bool      `json:"failed,omitempty"`
	// NoPoster/Cover persist a confirmed absent-poster
	// verdict (see nativeCoverRepair) across restarts, bound
	// to the primary address it judged. Older records simply
	// lack the fields and restore as ordinary outcomes.
	NoPoster bool   `json:"noPoster,omitempty"`
	Cover    string `json:"cover,omitempty"`
}

// loadCoverRepairs restores verified fallback addresses (and the
// short failure cooldown) from the previous process. Without it, a
// repaired poster whose drama is not in the persisted catalogue had
// to re-run the whole metadata/external repair chain after every
// restart before its already-cached fallback image could be found.
// The addresses are the same poster URLs the catalogue cache already
// persists as FallbackCover/ProviderFallbackCover.
func (cache *nativeCoverCache) loadCoverRepairs() {
	if cache == nil || cache.directory == "" {
		return
	}
	file, err := os.Open(filepath.Join(cache.directory, nativeCoverRepairCacheFile))
	if err != nil {
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, nativeCoverRepairCacheMaxBytes+1))
	if err != nil || len(body) == 0 || len(body) > nativeCoverRepairCacheMaxBytes {
		return
	}
	// Current format wraps records with the cache epoch; the
	// bare-map format predates it (epoch 0). Repair addresses
	// are keyed by work id alone with no title/cover binding,
	// so an address derived by an older parser must not answer
	// for the current card: audited sources' records drop on
	// an epoch advance (strict adult sources never restore at
	// all, below; Jable records are untouched).
	var disk struct {
		Epoch   int                                `json:"epoch"`
		Records map[string]nativeCoverRepairRecord `json:"records"`
	}
	saved := map[string]nativeCoverRepairRecord(nil)
	epoch := 0
	if json.Unmarshal(body, &disk) == nil && disk.Records != nil {
		saved, epoch = disk.Records, disk.Epoch
	} else if json.Unmarshal(body, &saved) != nil {
		return
	}
	now := time.Now()
	for id, record := range saved {
		if id == "" || len(id) > 256 || len(cache.repairs) >= nativeCoverRepairCacheEntries {
			continue
		}
		if nativeStrictPosterID(id) {
			// Strict poster sources never restore a saved
			// repair address (#2986 stale ad/old-category
			// artwork); bound artwork is re-derived.
			continue
		}
		if epoch < nativeCatalogCacheEpoch {
			if source, _, found := strings.Cut(id, ":"); found &&
				nativeCacheEpochPurgeSource(source) {
				continue
			}
		}
		// Addresses stay useful while their cached image can live;
		// a bare failure cooldown is only worth its retry window.
		if record.RetryAt.Before(now.Add(-nativeCoverTTL)) ||
			record.RetryAt.After(now.Add(nativeCoverTTL)) {
			continue
		}
		if record.ProviderAddress == "" && record.Address == "" &&
			(!record.Failed || !now.Before(record.RetryAt)) {
			continue
		}
		valid := true
		for _, address := range []string{record.ProviderAddress, record.Address} {
			if address == "" {
				continue
			}
			parsed, parseErr := url.Parse(address)
			if parseErr != nil || !validNativeCoverURL(parsed) {
				valid = false
			}
		}
		// The verdict cover is only a comparison string (it may
		// be the invalid address the verdict judged), so it is
		// length-bounded rather than URL-validated.
		if len(record.Cover) > 2048 {
			valid = false
		}
		if !valid {
			continue
		}
		repair := &nativeCoverRepair{
			done:            make(chan struct{}),
			providerAddress: record.ProviderAddress,
			address:         record.Address,
			retryAt:         record.RetryAt,
			noPoster:        record.NoPoster,
			cover:           record.Cover,
		}
		if record.Failed && record.ProviderAddress == "" && record.Address == "" {
			if record.NoPoster {
				repair.err = errNativeCoverNoPoster
			} else {
				repair.err = errors.New("海報修復暫時失敗，請稍後重試")
			}
		}
		close(repair.done)
		cache.repairs[id] = repair
	}
}

// persistCoverRepairsLocked stores completed repair outcomes only;
// in-flight repairs (retryAt unset) are never written.
func (cache *nativeCoverCache) persistCoverRepairsLocked() {
	if cache == nil || cache.directory == "" {
		return
	}
	now := time.Now()
	records := make(map[string]nativeCoverRepairRecord, len(cache.repairs))
	for id, repair := range cache.repairs {
		if repair == nil || repair.retryAt.IsZero() || id == "" || len(id) > 256 {
			continue
		}
		if nativeStrictPosterID(id) {
			continue
		}
		if repair.retryAt.Before(now.Add(-nativeCoverTTL)) {
			continue
		}
		if repair.providerAddress == "" && repair.address == "" &&
			!now.Before(repair.retryAt) {
			continue
		}
		records[id] = nativeCoverRepairRecord{
			ProviderAddress: repair.providerAddress,
			Address:         repair.address,
			RetryAt:         repair.retryAt,
			Failed:          repair.err != nil,
			NoPoster:        repair.noPoster,
			Cover:           repair.cover,
		}
	}
	path := filepath.Join(cache.directory, nativeCoverRepairCacheFile)
	if len(records) == 0 {
		_ = os.Remove(path)
		return
	}
	body, err := json.Marshal(struct {
		Epoch   int                                `json:"epoch"`
		Records map[string]nativeCoverRepairRecord `json:"records"`
	}{Epoch: nativeCatalogCacheEpoch, Records: records})
	if err != nil || len(body) > nativeCoverRepairCacheMaxBytes {
		return
	}
	if os.MkdirAll(cache.directory, 0700) != nil {
		return
	}
	_ = nativeDownloadWrite(path, body)
}

// nativeStrictPosterSource reports sources whose poster must
// be bound to the current card/detail only (XMOREX/GetAV/
// 5lxtv rule generalized 2026-12-22 to every adult restricted
// source except device-verified Jable, plus gimyai after its
// poster->wrong-work splice): persisted fallback/repair
// artwork and external matches are never served (#2986).
func nativeStrictPosterSource(drama nativeDrama) bool {
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	return nativePosterBoundSource(source)
}

func nativeStrictPosterID(id string) bool {
	source, _, found := strings.Cut(id, ":")
	return found && nativePosterBoundSource(source)
}

// nativeCoverCacheDigest keys a cached cover image file. The
// audited sources include the cache epoch so an image file
// downloaded under an older parser/binding (shared rail or
// ad artwork served at a poster URL, TTL 30 days) is never
// served again after an epoch bump; every other source —
// Jable included — keeps its exact previous key.
func nativeCoverCacheDigest(source string, parts ...string) string {
	prefix := source
	if nativeCacheEpochPurgeSource(source) {
		prefix = source + "\x00epoch" +
			strconv.Itoa(nativeCatalogCacheEpoch)
	}
	digest := sha256.Sum256([]byte(
		strings.Join(append([]string{prefix}, parts...), "\x00")))
	return hex.EncodeToString(digest[:])
}

func (cache *nativeCoverCache) cachedRepair(id string) (string, string) {
	if nativeStrictPosterID(id) {
		// A repair address saved by an earlier build/process
		// may be the shared ad creative or the previous
		// category's poster; it is never reused. repair()
		// re-derives bound artwork in-process when needed.
		return "", ""
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	repair := cache.repairs[id]
	if repair == nil || repair.retryAt.IsZero() {
		return "", ""
	}
	// Repairs saved by older builds may hold the site logo; it must
	// not be reused as the poster.
	providerAddress, address := repair.providerAddress, repair.address
	if providerCoverLooksLikePlaceholder(providerAddress) {
		providerAddress = ""
	}
	if providerCoverLooksLikePlaceholder(address) {
		address = ""
	}
	return providerAddress, address
}

func nativeCoverFallbackReferer(downloader *Downloader, drama nativeDrama, address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err == nil {
		host := strings.ToLower(parsed.Hostname())
		if host == "live.ykimg.com" || strings.HasSuffix(host, ".ykimg.com") {
			// The official Youku image CDN was observed timing out with a
			// Youku-domain Referer and succeeding with Duoduo's public homepage.
			// Use the currently active Duoduo mirror when available, matching
			// the successful live smoke-test request.
			source := canonicalProviderSource(drama.Source)
			if source == "" {
				source = sourceFromDramaID(drama.ID)
			}
			if source == sourceDuoduo {
				if downloader != nil {
					base := strings.TrimRight(downloader.providerBaseURL(sourceDuoduo), "/")
					if base != "" {
						return base + "/"
					}
				}
				return strings.TrimRight(duoduoPublicEntryURL, "/") + "/"
			}
			return "https://www.youku.com/"
		}
		if host == "k.sinaimg.cn" || strings.HasSuffix(host, ".sinaimg.cn") {
			return "https://news.sina.com.cn/"
		}
		if host == "bgm.tv" || strings.HasSuffix(host, ".bgm.tv") {
			return "https://bgm.tv/"
		}
		if host == "hdslb.com" || strings.HasSuffix(host, ".hdslb.com") {
			return "https://www.bilibili.com/"
		}
		if host == "movie.douban.com" || host == "www.douban.com" || strings.HasSuffix(host, ".doubanio.com") {
			return "https://movie.douban.com/"
		}
	}
	return nativeCoverRefererForDrama(downloader, drama, address)
}

// loadAlternativeAddress validates and caches a non-catalogue poster using a
// cache namespace derived from its origin. Provider and external images cannot
// overwrite each other or the original catalogue poster cache.
func (cache *nativeCoverCache) loadAlternativeAddress(
	ctx context.Context,
	drama nativeDrama,
	address string,
	referer string,
	cacheClass string,
	force bool,
) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || !validNativeCoverURL(parsed) {
		return "", errors.New("備用海報網址無效")
	}
	source := canonicalProviderSource(drama.Source)
	if source == "" {
		source = sourceFromDramaID(drama.ID)
	}
	if referer == "" {
		referer = nativeCoverRefererForDrama(cache.downloader, drama, address)
	}
	key := nativeCoverCacheDigest(source, cacheClass, address, referer)
	path := filepathJoinCover(cache.directory, key+".img")

	cache.mu.Lock()
	var stalePath string
	if entry, found := cache.entries[key]; found {
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() &&
			info.Size() == entry.size &&
			(entry.validated || nativeCoverCacheImageValid(source, cacheClass, path)) {
			entry.usedAt = time.Now()
			entry.validated = true
			cache.entries[key] = entry
			age := time.Since(entry.updatedAt)
			if !force && age >= 0 && age < nativeCoverTTL {
				cache.mu.Unlock()
				return path, nil
			}
			if !force {
				stalePath = path
			}
		} else {
			_ = os.Remove(path)
			delete(cache.entries, key)
			cache.size -= entry.size
		}
	}
	// Share one in-flight download per alternative address, matching
	// the primary cover path: a grid can request the same fallback
	// poster from several cards, and each duplicate used to occupy a
	// download slot and re-fetch the same bytes.
	call := cache.pending[key]
	if call == nil {
		if len(cache.pending) >= 256 {
			cache.mu.Unlock()
			if stalePath != "" {
				return stalePath, nil
			}
			return "", errors.New("海報正在載入，請稍後重試")
		}
		call = &nativeCoverCall{done: make(chan struct{})}
		cache.pending[key] = call
		go cache.fetchAlternativeAddress(
			key, path, drama, address, referer, source, cacheClass, force, stalePath, call,
		)
	}
	cache.mu.Unlock()
	// Unlike the primary poster, an expired alternative still waits
	// for its refresh: a confirmed 404/410 must evict the stale
	// bytes and let load() fall through to the next fallback in the
	// same open (TestLoadAlternativeAddressHTTP404EvictsExpiredStaleBytes).
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-call.done:
		return call.path, call.err
	}
}

func (cache *nativeCoverCache) fetchAlternativeAddress(
	key, path string,
	drama nativeDrama,
	address, referer, source, cacheClass string,
	force bool,
	stalePath string,
	call *nativeCoverCall,
) {
	finish := func(result string, err error) {
		cache.mu.Lock()
		call.path, call.err = result, err
		delete(cache.pending, key)
		close(call.done)
		cache.mu.Unlock()
	}
	// The shared download outlives any single caller (scroll-away or
	// a repair timeout must not cancel bytes other cards await); it
	// stays bounded by the alternative/attempt timeouts below.
	requestCtx := context.Background()
	cancel := func() {}
	if timeout := nativeCoverAlternativeTimeout(source, cacheClass); timeout > 0 {
		requestCtx, cancel = context.WithTimeout(requestCtx, timeout)
	}
	defer cancel()

	select {
	case cache.slots <- struct{}{}:
	case <-requestCtx.Done():
		finish("", requestCtx.Err())
		return
	}
	var data []byte
	var downloadErr error
	attempts := []duoduoPosterAttempt{{address: address, referer: referer}}
	// Only provider-hosted artwork needs Duoduo's page Referer and its
	// provider-specific CDN/Baidu proxy retries. External database images must
	// retain their own trusted Referer (e.g. Douban's domain) or their CDN may
	// reject the download even though the poster URL is valid.
	if source == sourceDuoduo && cacheClass == "provider" {
		attempts = duoduoPosterAttemptsForDrama(address, cache.downloader, drama)
	}
	// Provider-class alternatives (catalog cover candidates,
	// detail posters) of the restricted batch get the same
	// policy-retry matrix as the primary poster; external
	// artwork keeps its own trusted Referer only.
	if cacheClass == "provider" && nativeCoverRetrySource(source) {
		attempts = nativeCoverAttemptsForDrama(address, cache.downloader, drama, referer)
	}
	// Busy-host variants for every other source/class, same as the
	// primary path: a repair candidate on a busy host must not be
	// a single attempt that a node cooldown then skips outright.
	attempts = append(attempts,
		nativeCoverFallbackAttempts(source, address, referer)...)
	startIndex := 0
	nodeFailureAddress := ""
	var nodeFailureErr error
	sawAuthError := false
	// Same matrix gate as the primary path: any failure or
	// cooldown skip lets the Referer/UA variants run for
	// retry-matrix sources (see app_covers.go fetch).
	sawFailure := false
	if source == sourceDuoduo && cacheClass == "provider" {
		if force {
			for _, attempt := range attempts {
				cache.clearCoverFailure(attempt.address, attempt.referer)
				cache.clearCoverNodeFailure(attempt.address)
			}
		}
		data, startIndex, downloadErr = cache.downloadDuoduoPosterPair(requestCtx, drama, attempts)
		sawAuthError = nativeCoverPolicyError(downloadErr)
		sawFailure = downloadErr != nil
	}
	if startIndex == 0 || downloadErr != nil {
		for index := startIndex; index < len(attempts); index++ {
			if requestCtx.Err() != nil {
				downloadErr = requestCtx.Err()
				break
			}
			attempt := attempts[index]
			if attempt.rootRefererRetry && !sawAuthError && !sawFailure {
				continue
			}
			if attempt.busyVariant && isPermanentMissingCover(downloadErr) {
				continue
			}
			if force {
				cache.clearCoverFailure(attempt.address, attempt.referer)
			}
			if !force && !attempt.rootRefererRetry &&
				cache.coverNodeOnCooldown(attempt.address) {
				downloadErr = errors.New("海報節點暫時冷卻，略過重複請求")
				sawFailure = true
				continue
			}
			if !force && !attempt.rootRefererRetry &&
				cache.coverOnCooldown(attempt.address, attempt.referer) {
				downloadErr = errors.New("海報網址暫時冷卻，略過重複請求")
				sawFailure = true
				continue
			}
			started := time.Now()
			attemptCtx, attemptCancel := context.WithTimeout(
				requestCtx, nativeCoverAttemptTimeout(source, attempt.address, cacheClass),
			)
			data, downloadErr = cache.downloadAttempt(
				attemptCtx, attempt.address, attempt.referer, source, cacheClass,
				attempt.userAgent, attempt.accept,
			)
			attemptCancel()
			cache.recordDuoduoPosterAttempt(drama, attempt, index+1, started, data, downloadErr)
			if downloadErr == nil {
				cache.clearCoverFailure(attempt.address, attempt.referer)
				cache.clearCoverNodeFailure(attempt.address)
				break
			}
			if nativeCoverPolicyError(downloadErr) {
				sawAuthError = true
			}
			sawFailure = true
			cache.noteCoverFailure(attempt.address, attempt.referer, downloadErr)
			nodeFailureAddress = attempt.address
			nodeFailureErr = downloadErr
		}
	}
	// One node-failure note per fetch, not per variant: one card
	// walking its variants must not cool the whole poster host
	// for every other card (parity with the primary path).
	if downloadErr != nil && nodeFailureErr != nil {
		cache.noteCoverNodeFailure(nodeFailureAddress, nodeFailureErr)
	}
	<-cache.slots
	if downloadErr != nil {
		if isPermanentMissingCover(downloadErr) {
			// Remove stale bytes for a URL that the server has explicitly
			// retired so load() can fall through to the next fallback.
			// Temporary network failures still retain stale-if-error below.
			cache.mu.Lock()
			if entry, found := cache.entries[key]; found {
				_ = os.Remove(path)
				cache.size -= entry.size
				delete(cache.entries, key)
			}
			cache.mu.Unlock()
		} else if stalePath != "" {
			// Stale-if-error: a temporary failure keeps showing the
			// expired but verified alternative image.
			if _, statErr := os.Stat(stalePath); statErr == nil {
				finish(stalePath, nil)
				return
			}
		}
		finish("", downloadErr)
		return
	}

	cache.mu.Lock()
	if err := writeNativeCacheFile(path, data); err != nil {
		cache.mu.Unlock()
		finish("", err)
		return
	}
	cache.size -= cache.entries[key].size
	now := time.Now()
	cache.entries[key] = nativeCoverEntry{size: int64(len(data)), updatedAt: now, usedAt: now, validated: true}
	cache.size += int64(len(data))
	cache.prune(key)
	cache.mu.Unlock()
	finish(path, nil)
}

func filepathJoinCover(directory, name string) string {
	return strings.TrimRight(directory, string(os.PathSeparator)) + string(os.PathSeparator) + name
}

type nativeCoverExternalPosterResult struct {
	address string
	err     error
}

// startNativeCoverExternalPosterLookup overlaps the external catalogue
// lookup (exact Douban ID when present, otherwise strict title match)
// with the provider-detail request. The provider poster is still
// downloaded and selected first; this only removes a serial metadata
// round trip. If the detail page later supplies a year or Douban ID
// the catalogue row lacked and this lookup missed, repair re-queries
// once with the supplemented metadata.
func startNativeCoverExternalPosterLookup(
	ctx context.Context,
	downloader *Downloader,
	drama nativeDrama,
) <-chan nativeCoverExternalPosterResult {
	if downloader == nil ||
		(!validDoubanSubjectID(drama.DoubanID) && strings.TrimSpace(drama.Title) == "") {
		return nil
	}
	result := make(chan nativeCoverExternalPosterResult, 1)
	go func() {
		address, err := downloader.externalPosterAddress(ctx, drama)
		result <- nativeCoverExternalPosterResult{address: address, err: err}
	}()
	return result
}

func (cache *nativeCoverCache) repair(ctx context.Context, drama nativeDrama, force bool, searchExternal bool) (string, string, error) {
	return cache.repairWithVerdict(ctx, drama, force, searchExternal, nativeCoverRepairVerdict{})
}

func (cache *nativeCoverCache) repairWithVerdict(ctx context.Context, drama nativeDrama, force bool, searchExternal bool, verdict nativeCoverRepairVerdict) (string, string, error) {
	cache.mu.Lock()
	if previous := cache.repairs[drama.ID]; previous != nil {
		if previous.retryAt.IsZero() {
			cache.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", "", ctx.Err()
			case <-previous.done:
				return previous.providerAddress, previous.address, previous.err
			}
		}
		// A no-poster verdict only answers for the exact
		// primary address it judged; a row that now carries a
		// different cover URL re-runs the chain instead of
		// inheriting the old verdict for its whole cooldown.
		if !force && time.Now().Before(previous.retryAt) &&
			!(previous.noPoster && verdict.cover != previous.cover) {
			cache.mu.Unlock()
			return previous.providerAddress, previous.address, previous.err
		}
	}
	if len(cache.repairs) >= 512 {
		for id, entry := range cache.repairs {
			if !entry.retryAt.IsZero() {
				delete(cache.repairs, id)
				break
			}
		}
		if len(cache.repairs) >= 512 {
			cache.mu.Unlock()
			return "", "", errors.New("海報正在載入，請稍後重試")
		}
	}
	call := &nativeCoverRepair{done: make(chan struct{})}
	cache.repairs[drama.ID] = call
	cache.mu.Unlock()

	var providerAddress, externalAddress string
	var providerErr, externalErr error
	select {
	case cache.repairSlots <- struct{}{}:
		// Queue time must not consume the per-title repair timeout. Previously,
		// queued titles could expire before their metadata lookup even began.
		func() {
			defer func() { <-cache.repairSlots }()
			// A primary already proven to be the site
			// placeholder gets the short budget so the card
			// settles on its title artwork quickly; every
			// other primary keeps the full chain budget.
			repairBudget := nativeCoverRepairBudget(verdict.placeholder)
			if verdict.transientPrimary {
				repairBudget = nativeCoverRepairBudgetPlaceholder
			}
			work, cancel := context.WithTimeout(ctx, repairBudget)
			defer cancel()

			// Resolve external poster metadata while the official provider
			// detail request is in flight. Provider artwork remains higher
			// priority; the external result is only used on provider miss.
			externalLookup := (<-chan nativeCoverExternalPosterResult)(nil)
			initialYear := bangumiPosterYear(drama.OnlineDate)
			initialDoubanID := strings.TrimSpace(drama.DoubanID)
			initialDescription := drama.Description
			initialTags := len(drama.Tags)
			initialOriginalTitle := drama.OriginalTitle
			if searchExternal {
				externalLookup = startNativeCoverExternalPosterLookup(work, cache.downloader, drama)
			}

			var nativeAddresses []string
			var doubanID string
			var nativeErr error
			if !verdict.transientPrimary {
				nativeAddresses, doubanID, nativeErr = cache.downloader.nativeCoverRecoveryMetadata(work, &drama)
			}
			if !validDoubanSubjectID(drama.DoubanID) && validDoubanSubjectID(doubanID) {
				drama.DoubanID = doubanID
			}
			if nativeErr != nil {
				providerErr = nativeErr
			}
			for _, nativeAddress := range nativeUniqueCoverAddresses(nativeAddresses...) {
				if nativeAddress == drama.Cover {
					continue
				}
				_, candidateErr := cache.loadAlternativeAddress(
					work, drama, nativeAddress,
					nativeCoverFallbackReferer(cache.downloader, drama, nativeAddress), "provider", force,
				)
				if candidateErr == nil {
					providerAddress = nativeAddress
					break
				}
				providerErr = candidateErr
				if work.Err() != nil {
					break
				}
			}
			if providerAddress == "" && providerErr == nil {
				providerErr = errors.New("片源詳情沒有可用的備用海報")
			}

			// An official/provider detail poster always outranks external matches.
			if providerAddress == "" && work.Err() == nil && searchExternal {
				if externalLookup != nil {
					select {
					case result := <-externalLookup:
						externalAddress, externalErr = result.address, result.err
					case <-work.Done():
						externalErr = work.Err()
					}
					// The parallel lookup ran with catalogue metadata. If it
					// missed and the detail page supplemented the release
					// year, Douban ID, intro/cast tags or original-title
					// alias, re-query once with the richer metadata
					// instead of accepting the earlier miss.
					supplemented := bangumiPosterYear(drama.OnlineDate) != initialYear ||
						(!validDoubanSubjectID(initialDoubanID) && validDoubanSubjectID(drama.DoubanID)) ||
						drama.Description != initialDescription ||
						len(drama.Tags) != initialTags ||
						drama.OriginalTitle != initialOriginalTitle
					if externalAddress == "" && supplemented && work.Err() == nil {
						if retryAddress, retryErr := cache.downloader.externalPosterAddress(work, drama); retryErr == nil && retryAddress != "" {
							externalAddress, externalErr = retryAddress, nil
						} else if externalErr == nil {
							externalErr = retryErr
						}
					}
				} else {
					externalAddress, externalErr = cache.downloader.externalPosterAddress(work, drama)
				}
				if externalErr == nil && externalAddress != "" && externalAddress != drama.Cover {
					_, resolvedAddress, candidateErr := cache.loadExternalPoster(work, drama, externalAddress, force)
					if candidateErr != nil {
						externalErr = candidateErr
						externalAddress = ""
					} else {
						externalAddress = resolvedAddress
					}
				}
			}
		}()
	case <-ctx.Done():
		providerErr = ctx.Err()
	}

	err := error(nil)
	if providerAddress == "" && externalAddress == "" {
		err = errors.Join(providerErr, externalErr)
		if err == nil {
			err = errors.New("沒有找到可驗證的備用海報")
		}
	}
	// Only a proven-absent primary whose chain completed
	// without a transient failure becomes a long-lived
	// no-poster verdict; a timed-out/blocked catalogue keeps
	// the short window so a later load can still find it.
	cooldown, noPoster := nativeCoverRepairCooldown(verdict, err)
	if noPoster {
		err = errors.Join(err, errNativeCoverNoPoster)
	}
	cache.mu.Lock()
	call.providerAddress, call.address, call.err = providerAddress, externalAddress, err
	call.noPoster = noPoster
	if noPoster {
		call.cover = verdict.cover
	}
	call.retryAt = time.Now().Add(cooldown)
	close(call.done)
	cache.persistCoverRepairsLocked()
	cache.mu.Unlock()
	return providerAddress, externalAddress, err
}

// nativeMergeCoverRepairMetadata restores identifiers and matching hints that
// may be absent from older Flutter models or persisted watch-history entries.
// These fields are needed to look up a safe external poster when the source CDN
// has removed its original image.
func nativeMergeCoverRepairMetadata(drama, cached nativeDrama) nativeDrama {
	if drama.Source == "" {
		drama.Source = cached.Source
	}
	if drama.SourceID == "" {
		drama.SourceID = cached.SourceID
	}
	if drama.DoubanID == "" {
		drama.DoubanID = cached.DoubanID
	}
	if drama.Title == "" || drama.Title == "短劇" {
		drama.Title = cached.Title
	}
	if drama.Category == "" {
		drama.Category = cached.Category
	}
	if drama.OnlineDate == "" {
		drama.OnlineDate = cached.OnlineDate
	}
	if len(drama.Tags) == 0 {
		drama.Tags = append([]string(nil), cached.Tags...)
	}
	return drama
}

func (engine *nativeEngine) loadCover(ctx context.Context, drama nativeDrama, force bool) (map[string]any, error) {
	// XMOREX: never refill cover/candidates from the persisted
	// catalog/detail cache (#2985) — a deliberately emptied
	// (unprovable/shared) poster would resurrect the pre-fix
	// wrong artwork, and stale candidates resurface on primary
	// failure. Detail repair re-derives bound artwork instead.
	xmorexStrict := nativeStrictPosterSource(drama)
	engine.mu.Lock()
	for _, cached := range engine.catalogs[drama.Source] {
		if cached.ID != drama.ID {
			continue
		}
		drama = nativeMergeCoverRepairMetadata(drama, cached)
		if !xmorexStrict {
			if drama.Cover == "" {
				drama.Cover = cached.Cover
			}
			if drama.ProviderFallbackCover == "" {
				drama.ProviderFallbackCover = cached.ProviderFallbackCover
			}
			if drama.FallbackCover == "" {
				drama.FallbackCover = cached.FallbackCover
			}
			drama.CoverCandidates = nativeUniqueCoverAddresses(append(drama.CoverCandidates, cached.CoverCandidates...)...)
		}
		break
	}
	if cached, ok := engine.detailCache[drama.ID]; ok {
		drama = nativeMergeCoverRepairMetadata(drama, cached.Drama)
		if !xmorexStrict {
			if drama.Cover == "" {
				drama.Cover = cached.Drama.Cover
			}
			if drama.ProviderFallbackCover == "" {
				drama.ProviderFallbackCover = cached.Drama.ProviderFallbackCover
			}
			if drama.FallbackCover == "" {
				drama.FallbackCover = cached.Drama.FallbackCover
			}
			drama.CoverCandidates = nativeUniqueCoverAddresses(append(drama.CoverCandidates, cached.Drama.CoverCandidates...)...)
		}
	}
	engine.mu.Unlock()

	path, err := engine.covers.load(ctx, drama, force)
	if err != nil {
		return nil, err
	}
	providerAddress, externalAddress := engine.covers.cachedRepair(drama.ID)
	if providerAddress != "" && providerAddress != drama.Cover {
		engine.saveProviderFallbackCover(drama.ID, providerAddress)
	}
	if externalAddress != "" && externalAddress != drama.Cover {
		engine.saveFallbackCover(drama.ID, externalAddress)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	header := make([]byte, 256)
	count, err := file.Read(header)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return map[string]any{
		"path": path,
		"heic": isHEICImage(header[:count]),
		"avif": isAVIFImage(header[:count]),
	}, nil
}

// Provider-native detail artwork is kept separately so it always outranks an
// external database match while leaving the original catalogue URL untouched.
func (engine *nativeEngine) saveProviderFallbackCover(id, address string) {
	if strings.TrimSpace(address) == "" || providerCoverLooksLikePlaceholder(address) {
		return
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	changed := false
	for _, items := range engine.catalogs {
		for index := range items {
			if items[index].ID == id && items[index].ProviderFallbackCover != address {
				items[index].ProviderFallbackCover = address
				changed = true
			}
		}
	}
	for key, entry := range engine.detailCache {
		if entry.Drama.ID == id && entry.Drama.ProviderFallbackCover != address {
			entry.Drama.ProviderFallbackCover = address
			engine.detailCache[key] = entry
		}
	}
	if changed {
		engine.writeCatalogDiskLocked()
	}
}

// External matches are cached independently from both catalogue and provider
// detail artwork. A refreshed upstream poster can therefore regain priority.
func (engine *nativeEngine) saveFallbackCover(id, address string) {
	if strings.TrimSpace(address) == "" || providerCoverLooksLikePlaceholder(address) {
		return
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	changed := false
	for _, items := range engine.catalogs {
		for index := range items {
			if items[index].ID == id && items[index].FallbackCover != address {
				items[index].FallbackCover = address
				changed = true
			}
		}
	}
	for key, entry := range engine.detailCache {
		if entry.Drama.ID == id && entry.Drama.FallbackCover != address {
			entry.Drama.FallbackCover = address
			engine.detailCache[key] = entry
		}
	}
	if changed {
		engine.writeCatalogDiskLocked()
	}
}

func (engine *nativeEngine) prepareCover(ctx context.Context, drama nativeDrama) (any, error) {
	result, err := engine.loadCover(ctx, drama, false)
	if err != nil {
		return nil, err
	}
	if result["heic"] != true {
		return result, nil
	}
	file, err := os.Open(result["path"].(string))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, nativeCoverMaxBytes+1))
	file.Close()
	if err != nil {
		return nil, err
	}
	image, err := extractHEICImage(data)
	if err != nil {
		return nil, err
	}
	output, err := os.CreateTemp(engine.covers.directory, ".decode-*.hevc")
	if err != nil {
		return nil, err
	}
	_, writeErr := output.Write(image.data)
	closeErr := output.Close()
	if writeErr != nil || closeErr != nil {
		os.Remove(output.Name())
		return nil, errors.Join(writeErr, closeErr)
	}
	result["input"], result["filters"] = output.Name(), strings.Join(image.filters, ",")
	return result, nil
}

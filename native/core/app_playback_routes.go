package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"time"
)

type nativePlaybackChoice struct {
	media            []providerMedia
	index            int
	qualities        []int
	streamSession    string
	created          time.Time
	task             Task
	requestedQuality int
	earlyRefreshUsed bool
	manifestScript   string // in-memory verified module snapshot, never part of nativePlan
}

// After three consecutive failed routes, resolve fresh signed URLs once but
// retain every not-yet-tried route from the previous list as a last resort.
const nativeEarlyPlaybackRefreshAfterFailedRoutes = 3

// Keep every valid resolution, including unknown metadata.
func nativePlaybackQualityAllowed(quality int) bool {
	return quality >= 0
}

// Infer quality only from explicit resolution markers in the URL path/query.
// Opaque signed tokens and bandwidth values are not used as quality evidence.
func nativePlaybackMediaQuality(option providerMedia) int {
	if option.Quality > 0 {
		return option.Quality
	}
	parsed, err := url.Parse(option.URL)
	if err != nil {
		return 0
	}
	uri := parsed.EscapedPath()
	if parsed.RawQuery != "" {
		uri += "?" + parsed.RawQuery
	}
	return nativeHLSVariantQuality("", uri)
}

func nativePlaybackChoices(media providerMedia, quality int) nativePlaybackChoice {
	choice := nativePlaybackChoice{qualities: []int{}}
	seen := map[string]bool{}
	qualities := map[int]bool{}
	for _, option := range append([]providerMedia{media}, media.Variants...) {
		qualityValue := nativePlaybackMediaQuality(option)
		if !isProviderHTTPMediaURL(option.URL) || !nativePlaybackQualityAllowed(qualityValue) {
			continue
		}
		if option.Quality == 0 && qualityValue > 0 {
			option.Quality = qualityValue
		}
		identity := nativePlaybackMediaIdentity(option)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		option.Variants = nil
		choice.media = append(choice.media, option)
		if option.Quality > 0 {
			qualities[option.Quality] = true
		}
	}
	sort.SliceStable(choice.media, func(i, j int) bool { return choice.media[i].Quality > choice.media[j].Quality })
	// A primary whose playlist was already fetched and validated during
	// resolve must not be overtaken by an unverified variant merely
	// because the variant claims a higher quality: the verified line
	// plays first, the rest keep quality order as fallbacks.
	if media.Playlist != "" && len(choice.media) > 1 && choice.media[0].URL != media.URL {
		for index := 1; index < len(choice.media); index++ {
			if choice.media[index].URL == media.URL {
				verified := choice.media[index]
				choice.media = append(choice.media[:index], choice.media[index+1:]...)
				choice.media = append([]providerMedia{verified}, choice.media...)
				break
			}
		}
	}
	for value := range qualities {
		choice.qualities = append(choice.qualities, value)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(choice.qualities)))
	if quality > 0 && qualities[quality] {
		filtered := make([]providerMedia, 0, len(choice.media))
		for _, option := range choice.media {
			if option.Quality == quality {
				filtered = append(filtered, option)
			}
		}
		choice.media = filtered
	}
	return choice
}

// nativeInitialPlaybackChoice preserves the provider's preferred route for the first
// frame. Network probing belongs to recovery, not the cold-start critical path.
func nativeInitialPlaybackChoice(media providerMedia, quality int, task Task) nativePlaybackChoice {
	choice := nativePlaybackChoices(media, quality)
	choice.task = task
	choice.requestedQuality = quality
	return choice
}

func (engine *nativeEngine) nativeOpenPlayback(ctx context.Context, choice nativePlaybackChoice) (nativePlan, error) {
	if err := ctx.Err(); err != nil {
		return nativePlan{}, err
	}
	if choice.index < 0 || choice.index >= len(choice.media) {
		return nativePlan{}, errors.New("此集沒有其他可用的播放路線")
	}
	media := choice.media[choice.index]
	var err error
	if !isProviderHTTPMediaURL(media.URL) {
		return nativePlan{}, errors.New("片源未提供有效的播放網址")
	}
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nativePlan{}, errors.New("無法初始化播放工作階段")
	}
	plan := nativePlan{
		FullEpisodeUnverified: media.fullEpisodeUnverified,
		URL:                   media.URL, Headers: map[string]string{"User-Agent": userAgent, "Referer": media.Referer},
		Key: hex.EncodeToString(media.CENCKey), Quality: media.Quality, Qualities: choice.qualities,
		RouteIndex: choice.index, RouteCount: len(choice.media), RouteLabel: media.Label, Session: hex.EncodeToString(tokenBytes),
	}
	if media.credentials != nil && !media.credentials.expires.IsZero() {
		if !time.Now().Before(media.credentials.expires) {
			return nativePlan{}, errors.New("播放憑證已過期，請重新解析播放")
		}
		plan.ExpiresAt = media.credentials.expires.UnixMilli()
	}
	choice.streamSession = ""
	{
		engine.mu.Lock()
		if engine.stream == nil {
			engine.stream, err = newNativeStreamServer(engine.downloader)
		}
		stream := engine.stream
		engine.mu.Unlock()
		if err != nil {
			return nativePlan{}, err
		}
		if err := stream.ensureLoopback(ctx); err != nil {
			return nativePlan{}, err
		}
		plan.URL, choice.streamSession = stream.nativeOpen(media)
	}
	choice.created = time.Now()
	engine.mu.Lock()
	if engine.playbacks == nil {
		engine.playbacks = map[string]nativePlaybackChoice{}
	}
	var expired []string
	for token, old := range engine.playbacks {
		if time.Since(old.created) > 12*time.Hour {
			expired = append(expired, old.streamSession)
			delete(engine.playbacks, token)
		}
	}
	if len(engine.playbacks) >= 8 {
		oldest := ""
		for token, old := range engine.playbacks {
			if oldest == "" || old.created.Before(engine.playbacks[oldest].created) {
				oldest = token
			}
		}
		expired = append(expired, engine.playbacks[oldest].streamSession)
		delete(engine.playbacks, oldest)
	}
	engine.playbacks[plan.Session] = choice
	stream := engine.stream
	engine.mu.Unlock()
	if stream != nil {
		for _, token := range expired {
			stream.nativeRelease(token)
		}
	}
	if err := ctx.Err(); err != nil {
		engine.nativeReleasePlayback(plan.Session)
		return nativePlan{}, err
	}
	return plan, nil
}

// nextNativePlaybackRouteIndex prefers an uncooled candidate after the
// current failed route. If every remaining host is cooling down, preserve the
// original fallback order so recovery still has a chance to succeed.
func nextNativePlaybackRouteIndex(
	media []providerMedia,
	currentIndex int,
	isCooling func(string) bool,
) int {
	next := currentIndex + 1
	if next >= len(media) {
		return len(media)
	}
	for index := next; index < len(media); index++ {
		if isCooling == nil || !isCooling(media[index].URL) {
			return index
		}
	}
	return next
}

// Advance by one attempted route, moving a healthy candidate ahead of cooling
// hosts without discarding the untried candidates. Copy before reordering so
// concurrent recovery requests and the old playback session remain isolated.
func nextHongguoHighestQualityRouteIndex(media []providerMedia, next int, isCooling func(string) bool) int {
	if next < 0 || next >= len(media) {
		return len(media)
	}
	best := next
	for i := next + 1; i < len(media); i++ {
		if media[i].Quality > media[best].Quality {
			best = i
		}
	}
	for i := next; i < len(media); i++ {
		if media[i].Quality == media[best].Quality && (isCooling == nil || !isCooling(media[i].URL)) {
			return i
		}
	}
	return best
}

func nativeAdvancePlaybackChoice(choice nativePlaybackChoice, isCooling func(string) bool) nativePlaybackChoice {
	next := choice.index + 1
	selected := nextNativePlaybackRouteIndex(choice.media, choice.index, isCooling)
	// For Red Fruit automatic quality, keep untried higher-quality
	// routes ahead of lower-quality routes even if a host is cooling.
	// Within the highest remaining quality, prefer a healthy host.
	if sourceFromDramaID(choice.task.DramaID) == sourceHongguo &&
		choice.requestedQuality == 0 && next < len(choice.media) {
		selected = nextHongguoHighestQualityRouteIndex(choice.media, next, isCooling)
	}
	if selected > next && selected < len(choice.media) {
		choice.media = append([]providerMedia(nil), choice.media...)
		candidate := choice.media[selected]
		copy(choice.media[next+1:selected+1], choice.media[next:selected])
		choice.media[next] = candidate
	}
	choice.index = selected
	if selected < len(choice.media) {
		choice.index = next
	}
	return choice
}

func (engine *nativeEngine) nativeNextPlayback(ctx context.Context, session string) (nativePlan, error) {
	engine.mu.Lock()
	choice, exists := engine.playbacks[session]
	engine.mu.Unlock()
	if !exists {
		return nativePlan{}, errors.New("播放路線已失效，請重新解析播放")
	}
	// A repeated open/demux failure is often caused by an expired signed URL
	// set, not by the TV decoder. Refresh after a few failures rather than making
	// the viewer wait through ten serial opens. Untried prior routes are kept.
	// Multi-line site sources （楓林網/gimyai) are the exception: their
	// routes are distinct site lines for the same episode, so every
	// untried line gets its turn before a re-resolve (which would
	// return the same lines and reshuffle the sweep).
	multiLineSource := false
	switch sourceFromDramaID(choice.task.DramaID) {
	case sourceMaple, sourceGimyAI:
		multiLineSource = choice.index+1 < len(choice.media)
	}
	if !choice.earlyRefreshUsed &&
		choice.task.DramaID != "" &&
		!multiLineSource &&
		(choice.index+1 >= nativeEarlyPlaybackRefreshAfterFailedRoutes || len(choice.media) == 1) {
		// A single-route source gets one refresh too: a fresh token may
		// fix it. nativeRefreshPlaybackAfterFailures refuses to replay
		// the identical route if the refresh returns the same identity.
		return engine.nativeRefreshPlaybackAfterFailures(ctx, choice)
	}
	choice = nativeAdvancePlaybackChoice(
		choice,
		func(address string) bool {
			return engine.downloader != nil &&
				engine.downloader.nativeStreamHostCoolingDown(address)
		},
	)
	return engine.nativeOpenPlayback(ctx, choice)
}

func (engine *nativeEngine) nativeRefreshPlaybackAfterFailures(
	ctx context.Context,
	previous nativePlaybackChoice,
) (nativePlan, error) {
	if engine.downloader == nil || previous.task.DramaID == "" {
		previous.earlyRefreshUsed = true
		previous = nativeAdvancePlaybackChoice(previous, func(address string) bool {
			return engine.downloader != nil && engine.downloader.nativeStreamHostCoolingDown(address)
		})
		return engine.nativeOpenPlayback(ctx, previous)
	}
	attemptedEnd := previous.index + 1
	if attemptedEnd > len(previous.media) {
		attemptedEnd = len(previous.media)
	}
	if attemptedEnd < 0 {
		attemptedEnd = 0
	}
	attempted := previous.media[:attemptedEnd]
	remaining := append([]providerMedia(nil), previous.media[attemptedEnd:]...)

	resolveCtx := engine.manifestPlaybackRefreshContext(ctx, previous)
	freshMedia, err := engine.downloader.resolveProviderMedia(resolveCtx, previous.task)
	if ctx.Err() != nil {
		return nativePlan{}, ctx.Err()
	}

	freshChoice := nativePlaybackChoice{
		task:             previous.task,
		requestedQuality: previous.requestedQuality,
		earlyRefreshUsed: true,
		qualities:        append([]int(nil), previous.qualities...),
	}
	freshCount := 0
	refreshState := "failed"
	refreshError := ""
	if err == nil {
		freshChoice = nativePlaybackChoices(freshMedia, previous.requestedQuality)
		freshChoice.task = previous.task
		freshChoice.requestedQuality = previous.requestedQuality
		freshChoice.earlyRefreshUsed = true
		freshChoice.media = nativeExcludeAttemptedPlaybackRoutes(freshChoice.media, attempted)
		freshChoice.qualities = nativeMergePlaybackQualities(freshChoice.qualities, previous.qualities)
		freshCount = len(freshChoice.media)
		if freshCount > 0 && len(remaining) == 0 && nativeAllRoutesAttempted(freshChoice.media, attempted) {
			// Same URL+keys as already tried; only the Referer changed,
			// which does not make it a new route.
			freshCount = 0
			freshChoice.media = nil
		}
		if freshCount == 0 && len(remaining) == 0 {
			// Phase 11: the refresh returned only routes already tried
			// (the single-route source re-issued the identical URL).
			// Replaying it would loop the same failure; report instead.
			engine.downloader.recordDiagnostic(diagnosticEvent{
				Level:      "info",
				Event:      "playback.route_refresh",
				Source:     sourceFromDramaID(previous.task.DramaID),
				DramaID:    previous.task.DramaID,
				DramaTitle: previous.task.DramaTitle,
				Episode:    previous.task.Index,
				Message:    fmt.Sprintf("state=identical failed_routes=%d fresh_routes=0 preserved_routes=0", attemptedEnd),
			})
			return nativePlan{}, errors.New("重新解析後仍是同一條已失敗的播放線路，請稍後再試或切換片源")
		}
		if len(freshChoice.media) > 0 {
			freshChoice = engine.rankNativePlaybackRoutes(ctx, freshChoice, previous.task)
		}
		refreshState = "success"
	} else {
		refreshError = nativeStreamError(err)
	}

	// If the resolver did not return any new, untried URLs, probe the unused
	// old candidates instead of looping over media that has already failed.
	if len(freshChoice.media) == 0 && len(remaining) > 0 {
		fallbackChoice := nativePlaybackChoice{
			media:            remaining,
			qualities:        append([]int(nil), previous.qualities...),
			task:             previous.task,
			requestedQuality: previous.requestedQuality,
			earlyRefreshUsed: true,
		}
		freshChoice = engine.rankNativePlaybackRoutes(ctx, fallbackChoice, previous.task)
	}
	freshChoice = nativeMergeRefreshedPlaybackChoice(previous, freshChoice, remaining)
	if len(freshChoice.media) == 0 {
		return nativePlan{}, errors.New("此集沒有其他可用的播放路線")
	}
	engine.downloader.recordDiagnostic(diagnosticEvent{
		Level:      "info",
		Event:      "playback.route_refresh",
		Source:     sourceFromDramaID(previous.task.DramaID),
		DramaID:    previous.task.DramaID,
		DramaTitle: previous.task.DramaTitle,
		Episode:    previous.task.Index,
		Message: fmt.Sprintf(
			"state=%s failed_routes=%d fresh_routes=%d preserved_routes=%d error=%s",
			refreshState, attemptedEnd, freshCount, len(remaining), refreshError,
		),
	})
	return engine.nativeOpenPlayback(ctx, freshChoice)
}

// nativeAllRoutesAttempted reports whether every candidate is the same
// route (URL + decryption keys, ignoring Referer) as one already tried.
func nativeAllRoutesAttempted(candidates, attempted []providerMedia) bool {
	if len(candidates) == 0 {
		return false
	}
	identity := func(option providerMedia) string {
		return option.URL + "\x00" + hex.EncodeToString(option.CENCKey) + "\x00" + hex.EncodeToString(option.HLSKey)
	}
	used := make(map[string]bool, len(attempted))
	for _, option := range attempted {
		used[identity(option)] = true
	}
	for _, option := range candidates {
		if !used[identity(option)] {
			return false
		}
	}
	return true
}

func nativePlaybackMediaIdentity(option providerMedia) string {
	return option.URL + "\x00" + option.Referer + "\x00" +
		hex.EncodeToString(option.CENCKey) + "\x00" + hex.EncodeToString(option.HLSKey)
}

func nativeExcludeAttemptedPlaybackRoutes(candidates, attempted []providerMedia) []providerMedia {
	used := make(map[string]bool, len(attempted))
	for _, option := range attempted {
		used[nativePlaybackMediaIdentity(option)] = true
	}
	seen := make(map[string]bool, len(candidates))
	result := make([]providerMedia, 0, len(candidates))
	for _, option := range candidates {
		qualityValue := nativePlaybackMediaQuality(option)
		if !isProviderHTTPMediaURL(option.URL) || !nativePlaybackQualityAllowed(qualityValue) {
			continue
		}
		if option.Quality == 0 && qualityValue > 0 {
			option.Quality = qualityValue
		}
		identity := nativePlaybackMediaIdentity(option)
		if used[identity] || seen[identity] {
			continue
		}
		seen[identity] = true
		option.Variants = nil
		result = append(result, option)
	}
	return result
}

func nativeMergePlaybackRoutes(primary, fallback []providerMedia) []providerMedia {
	seen := make(map[string]bool, len(primary)+len(fallback))
	result := make([]providerMedia, 0, len(primary)+len(fallback))
	for _, group := range [][]providerMedia{primary, fallback} {
		for _, option := range group {
			qualityValue := nativePlaybackMediaQuality(option)
			if !isProviderHTTPMediaURL(option.URL) || !nativePlaybackQualityAllowed(qualityValue) {
				continue
			}
			if option.Quality == 0 && qualityValue > 0 {
				option.Quality = qualityValue
			}
			identity := nativePlaybackMediaIdentity(option)
			if seen[identity] {
				continue
			}
			seen[identity] = true
			option.Variants = nil
			result = append(result, option)
		}
	}
	return result
}

func nativeMergePlaybackQualities(primary, fallback []int) []int {
	seen := make(map[int]bool, len(primary)+len(fallback))
	var result []int
	for _, values := range [][]int{primary, fallback} {
		for _, quality := range values {
			if quality <= 0 || seen[quality] {
				continue
			}
			seen[quality] = true
			result = append(result, quality)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(result)))
	return result
}

func nativeMergeRefreshedPlaybackChoice(
	previous nativePlaybackChoice,
	fresh nativePlaybackChoice,
	remaining []providerMedia,
) nativePlaybackChoice {
	fresh.media = nativeMergePlaybackRoutes(fresh.media, remaining)
	// Refresh must not put a new lower-resolution route before an untried
	// higher-resolution route. Preserve same-quality ranking and ordering.
	if sourceFromDramaID(previous.task.DramaID) == sourceHongguo && previous.requestedQuality == 0 {
		sort.SliceStable(fresh.media, func(i, j int) bool {
			return fresh.media[i].Quality > fresh.media[j].Quality
		})
	}
	fresh.qualities = nativeMergePlaybackQualities(fresh.qualities, previous.qualities)
	fresh.task = previous.task
	fresh.manifestScript = previous.manifestScript
	fresh.requestedQuality = previous.requestedQuality
	fresh.earlyRefreshUsed = true
	fresh.index = 0
	fresh.streamSession = ""
	fresh.created = time.Time{}
	return fresh
}

func (engine *nativeEngine) nativeReleasePlayback(session string) {
	engine.mu.Lock()
	choice, exists := engine.playbacks[session]
	delete(engine.playbacks, session)
	stream := engine.stream
	engine.mu.Unlock()
	if exists && stream != nil && choice.streamSession != "" {
		stream.nativeRelease(choice.streamSession)
	}
}

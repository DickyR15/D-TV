package core

import (
	"errors"
	"strings"
)

var buildAllSources = "false"

var errNativeBuildSource = errors.New("目前版本不包含此片源")

func nativePrimarySource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceHongguo, sourceHanxiaoquan, sourceDuoduo, sourceIkanBot, sourceFourKVM, sourceKKYS, sourceXYKK, sourceNunuyy, sourcePPNix, sourceGimyAI, sourceMaple:
		return true
	default:
		return false
	}
}

func nativeSourceAvailable(source string) bool {
	source = canonicalProviderSource(source)
	return nativePrimarySource(source) || buildAllSources == "true" && isHuangguoProviderSource(source)
}

func nativeDramaAvailable(drama nativeDrama) bool {
	source, _, valid := splitProviderDramaID(drama.ID)
	return valid && nativeSourceAvailable(source) &&
		(drama.Source == "" || canonicalProviderSource(drama.Source) == source)
}

func nativeChapterAvailable(drama nativeDrama, chapter Chapter) bool {
	if !nativeDramaAvailable(drama) {
		return false
	}
	source, _, _ := splitProviderDramaID(drama.ID)
	if chapter.Source != "" && canonicalProviderSource(chapter.Source) != source {
		return false
	}
	if chapterSource, _, valid := splitProviderDramaID(chapter.ID); valid && chapterSource != source {
		return false
	}
	return true
}

func nativeDownloadAvailable(job nativeDownloadJob) bool {
	return nativeChapterAvailable(job.Drama, job.Chapter)
}

// hongguoJSIdentity reports whether any identity field carries the legacy
// stage-2 pure_core UI source id. canonicalProviderSource aliases it to
// Hongguo solely for the cover cache, so authorization must reject it
// explicitly everywhere else: unmigrated records fail closed.
func hongguoJSIdentity(input nativeInput) bool {
	isJS := func(value string) bool {
		return strings.EqualFold(strings.TrimSpace(value), "hongguo-js")
	}
	hasPrefix := func(value string) bool {
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(value)), "hongguo-js:")
	}
	return isJS(input.Source) || isJS(input.Drama.Source) || hasPrefix(input.Drama.ID) ||
		isJS(input.Chapter.Source) || hasPrefix(input.Chapter.ID)
}

// hongguoNativeIdentity reports whether any identity field names the
// Hongguo source, whose content is now served only by the JS module.
func hongguoNativeIdentity(input nativeInput) bool {
	if canonicalProviderSource(input.Source) == sourceHongguo && input.Source != "" {
		return true
	}
	if canonicalProviderSource(input.Drama.Source) == sourceHongguo && input.Drama.Source != "" {
		return true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(input.Drama.ID)), "hongguo:") {
		return true
	}
	if canonicalProviderSource(input.Chapter.Source) == sourceHongguo && input.Chapter.Source != "" {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(input.Chapter.ID)), "hongguo:")
}

func nativeAuthorizeInput(input nativeInput) error {
	if hongguoJSIdentity(input) {
		switch input.Action {
		case "cover", "prepareCover":
			// Cover cache reuse only; falls through to drama validation below.
		default:
			return errNativeBuildSource
		}
	}
	// The bundled JS module is the Hongguo source for search and
	// playback. Native provider actions for Hongguo are retired and must
	// fail closed rather than serve as a fallback when the module is
	// disabled or unconfigured. Cover cache reuse and playback of
	// already-downloaded files remain available. The category catalog is
	// the second native exception (after the official hot boards): it is
	// served by the 1.0.7 native App landpage path because the JS module
	// replays its whole cursor in a disposable VM on every chunk.
	// Detail/seasons are the third exception (Chen 2026-12-25): the JS
	// detail stage is rejected by the service (empty body, header
	// rejection, HTTP 444) while registration/other stages succeed, so
	// Dart switches stage to the native detail chain (V5, legacy once,
	// SDK, official web) and native seasons. Search and playback stay
	// on the JS module. Resolve joined the exception (Chen
	// 2026-12-25): detail episodes load via the native SDK stage but
	// JS play is rejected HTTP_444 at prepare, so Dart switches play
	// stage to native resolve (SDK/native provider chain) for an
	// exact Hongguo drama+chapter identity, validated below. Cast,
	// downloads, preload and handoff actions stay fail-closed; Dart
	// preload/handoff reach playback through this resolve action.
	if hongguoNativeIdentity(input) {
		switch input.Action {
		case "cover", "prepareCover", "localPlayback", "detail", "seasons":
			// Falls through to drama validation below.
		case "resolve":
			// Exact chapter identity only: canonical
			// hongguo:<series>:<video> chapter with matching
			// hongguo-cenc:// video URL, as Dart constructs it.
			_, seriesID, valid := splitProviderDramaID(input.Drama.ID)
			videoID := hongguoChapterVideoID(seriesID, input.Chapter)
			if !valid || videoID == "" ||
				input.Chapter.ID != providerChapterID(sourceHongguo, seriesID, videoID) ||
				input.Chapter.VideoURL != "hongguo-cenc://"+videoID ||
				canonicalProviderSource(input.Chapter.Source) != sourceHongguo {
				return errNativeBuildSource
			}
		case "catalog", "cached", "cachedPreview", "categories":
			// Exact Dart catalog payloads only: source="hongguo", no
			// drama/chapter identity, and never a search query (native
			// catalog with a query would revive native search, which
			// stays on the JS module) or a sort the native path does
			// not implement. Category validity itself is checked by
			// the catalog handler.
			if canonicalProviderSource(input.Source) != sourceHongguo ||
				input.Drama.ID != "" || input.Drama.Source != "" ||
				input.Chapter.ID != "" || input.Chapter.Source != "" ||
				strings.TrimSpace(input.Query) != "" || input.Sort != "" {
				return errNativeBuildSource
			}
			if !nativeSourceAvailable(sourceHongguo) {
				return errNativeBuildSource
			}
			return nil
		case "pureCoreInvoke", "pureCoreSetEnabled", "pureCoreSources":
			// The JS module IS the Hongguo source: Dart sends
			// source="hongguo" (the module id) on these formal module
			// entry points, so they must not be mistaken for retired
			// native provider actions. Trusted-hash, signing, session
			// and access-control checks still run inside the module
			// layer. The legacy hongguo-js identity stays rejected
			// above, including for these actions.
			return nil
		default:
			return errNativeBuildSource
		}
	}
	switch input.Action {
	case "hongguoDevices", "hongguoUpdateStatus", "hongguoManifestCategories",
		"recommendations", "cachedRecommendations", "suggestions":
		// Retired native Hongguo entry points; Dart routes these to the
		// JS module (pureCoreInvoke) instead.
		return errNativeBuildSource
	}
	// The four legacy Hongguo hot boards are a native exception: they are
	// served from the official website ranking (exactly 100 rows) because
	// the JS App API boards drop rows. Detail/playback of ranked dramas
	// still go through the JS module; every other native Hongguo content
	// action above stays retired.
	switch input.Action {
	case "recommendations", "cachedRecommendations", "suggestions":
		if !nativeSourceAvailable(sourceHongguo) {
			return errNativeBuildSource
		}
	case "rankings":
		board, found := findRankingBoard(input.Board)
		if !found || !nativeSourceAvailable(board.Source) {
			return errNativeBuildSource
		}
	case "catalog", "cached", "cachedPreview", "categories", "sourceStatus", "sourceJob", "cancelSourceJob":
		if !nativeSourceAvailable(input.Source) {
			return errNativeBuildSource
		}
		if input.Action == "sourceJob" && input.Drama.ID != "" &&
			(!nativeDramaAvailable(input.Drama) || sourceFromDramaID(input.Drama.ID) != canonicalProviderSource(input.Source)) {
			return errNativeBuildSource
		}
	case "cover", "prepareCover":
		if !nativeDramaAvailable(input.Drama) {
			return errNativeBuildSource
		}
	case "detail", "seasons", "metadata", "tmdbCast", "followCheck", "resolve", "preload", "prepareHandoff", "enqueueDownloads", "localPlayback":
		if !nativeDramaAvailable(input.Drama) {
			return errNativeBuildSource
		}
		if (input.Action == "resolve" || input.Action == "preload" || input.Action == "prepareHandoff") && !nativeChapterAvailable(input.Drama, input.Chapter) {
			return errNativeBuildSource
		}
	case "cast":
		if input.Command == "play" &&
			(!nativeDramaAvailable(input.Drama) || !nativeChapterAvailable(input.Drama, input.Chapter)) {
			return errNativeBuildSource
		}
	}
	return nil
}

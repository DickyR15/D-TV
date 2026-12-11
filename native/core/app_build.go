package core

import (
	"errors"
	"strings"
)

var buildAllSources = "false"

var errNativeBuildSource = errors.New("目前版本不包含此片源")

func nativePrimarySource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceHongguo, sourceHanxiaoquan, sourceGuipian, sourceDuoduo, sourceIkanBot:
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

// hongguoJSIdentity reports whether any identity field carries the pure_core
// UI source id. canonicalProviderSource aliases it to Hongguo solely for the
// cover cache, so authorization must reject it explicitly everywhere else:
// a missed Dart route must fail closed, never fall back to native Hongguo.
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

func nativeAuthorizeInput(input nativeInput) error {
	if hongguoJSIdentity(input) {
		switch input.Action {
		case "cover", "prepareCover":
			// Cover cache reuse only; falls through to drama validation below.
		default:
			return errNativeBuildSource
		}
	}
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
	case "detail", "seasons", "metadata", "followCheck", "resolve", "preload", "prepareHandoff", "enqueueDownloads", "localPlayback":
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

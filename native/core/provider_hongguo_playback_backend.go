package core

import (
	"context"
	"errors"
	"fmt"
)

// hongguoPlaybackRequest carries stable episode identity across the playback
// boundary. The backend owns only source resolution and its session lifecycle;
// rendering, route selection and user data remain in the existing D TV core.
type hongguoPlaybackRequest struct {
	seriesID string
	videoID string
}

type hongguoPlaybackBackend interface {
	name() string
	resolve(context.Context, hongguoPlaybackRequest) (providerMedia, error)
}

// An optional recovery capability belongs to a backend, not to the
// common resolver. Independent providers implement only resolve.
type hongguoPlaybackRecovery interface {
	recover(context.Context, hongguoPlaybackRequest, error, string) (providerMedia, error)
}

// Keep the SDK as the default when no existing native session supports the
// THL playback-model route. No dynamic scripts are loaded.
type hongguoSDKPlaybackBackend struct {
	downloader *Downloader
}

func (hongguoSDKPlaybackBackend) name() string { return "openhongguo" }

func (b hongguoSDKPlaybackBackend) resolve(ctx context.Context, request hongguoPlaybackRequest) (providerMedia, error) {
	// Only interactive playback may initiate the new request. Background
	// work keeps its established SDK behavior.
	switch hongguoPlaybackRequestOrigin(ctx) {
	case "resolve", "prepareHandoff":
		media, err := b.downloader.resolveHongguoTabMedia(ctx, request)
		if err == nil {
			return media, nil
		}
		if !errors.Is(err, errHongguoTabUnavailable) && !hongguoTabFailureFallsThrough(err) {
			return providerMedia{}, &hongguoTabRequestError{cause: err}
		}
	}
	// An empty/missing-model tab response is not a policy rejection:
	// the SDK route (different guest identity, its own retry and
	// legacy-interface fallback) must still get its attempt instead
	// of recovery jumping straight to quick/web pages.
	return b.downloader.resolveHongguoSDKMedia(ctx, request.videoID)
}

// Preserve the cause for access status and prevent legacy recovery from
// repeating an unsuccessful request through a different identity.
type hongguoTabRequestError struct { cause error }

func (e *hongguoTabRequestError) Error() string { return fmt.Sprintf("紅果原生分集介接（非 THL JS）：%v", e.cause) }
func (e *hongguoTabRequestError) Unwrap() error { return e.cause }

func (b hongguoSDKPlaybackBackend) recover(ctx context.Context, request hongguoPlaybackRequest, err error, explanation string) (providerMedia, error) {
	var tabErr *hongguoTabRequestError
	if errors.As(err, &tabErr) {
		// An empty playback-model response or a local cooldown is not a
		// policy rejection: cascade into the existing recovery routes
		// (quick-app page, legacy App, multi-model, official web player)
		// instead of stopping at the first empty endpoint. Explicit
		// auth/verification/signature rejections still stop here.
		status, _ := hongguoPlaybackAccessStatus(tabErr.cause)
		if hongguoPlaybackStopsFallback(status) {
			return providerMedia{}, err
		}
	}
	return b.downloader.recoverHongguoSDKMedia(ctx, request, err, explanation)
}

// hongguoTabFailureFallsThrough reports tab failures that may continue to
// the SDK attempt: empty body, missing/invalid model, expired model and
// local cooldowns. Explicit auth/verification/signature/rate/protection
// rejections stop here and never cascade to another identity.
func hongguoTabFailureFallsThrough(err error) bool {
	if err == nil {
		return false
	}
	status, _ := hongguoPlaybackAccessStatus(err)
	return !hongguoPlaybackStopsFallback(status)
}

func hongguoPlaybackStopsFallback(status string) bool {
	switch status {
	case "interrupted", "authentication_required", "verification_required",
		"signature_rejected", "rate_limited", "access_rejected", "protected_media":
		return true
	default:
		// anonymous_empty and the local cooldowns deliberately cascade:
		// detail loads while the playback endpoint returns an empty body,
		// so other existing routes must get their attempt.
		return false
	}
}

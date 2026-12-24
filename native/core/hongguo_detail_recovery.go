package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"duanjuapp/native/jsworker"
)

// The worker reports a sanitized, parenthesized code. Do not classify
// arbitrary provider messages or treat an HTTP authorization failure as an
// empty response.
func hongguoDetailIsEmptyResponse(err error) bool {
	return err != nil && strings.HasSuffix(err.Error(), "（EMPTY_RESPONSE）")
}

func hongguoDetailAccessFailure(err error) bool {
	if err == nil {
		return false
	}
	for _, code := range []string{"HTTP_401", "HTTP_403", "HTTP_429", "DETAIL_REJECTED", "BUSINESS_REJECTED", "SECURITY_BLOCKED"} {
		if strings.HasSuffix(err.Error(), "（"+code+"）") {
			return true
		}
	}
	return false
}

func hongguoDetailRetryable(err error) bool {
	if err == nil {
		return false
	}
	for _, code := range []string{
		"EMPTY_RESPONSE", "ETIMEDOUT", "DTV_FETCH_TIMEOUT",
		"DTV_FETCH_NETWORK_FAILED", "DTV_FETCH_DNS_FAILED",
		"HTTP_408", "HTTP_500", "HTTP_502", "HTTP_503", "HTTP_504",
	} {
		if strings.HasSuffix(err.Error(), "（"+code+"）") {
			return true
		}
	}
	return false
}

func waitHongguoDetailRetry(ctx context.Context) bool {
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// Recover from a detail-only empty body after the initial invocation. Keep the
// existing single cached-session refresh, but only invalidate the session
// actually used by the failed request. If the first invocation created a
// guest session (or another request already refreshed it), reuse that session.
// The final bounded transient retry must also reuse the saved session instead
// of triggering another registration. No retry on access/business rejection.
func retryHongguoEmptyDetail(
	ctx context.Context,
	raw string,
	err error,
	initial string,
	load func() string,
	invalidate func(string) bool,
	run func(string) (string, error),
	wait func(context.Context) bool,
) (string, error) {
	if !hongguoDetailIsEmptyResponse(err) {
		return raw, err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	current := load()
	if initial == "" && current == "" {
		// The initial attempt did not obtain a device. An empty
		// registration response is not proof that a new session will help.
		return raw, err
	}
	if !wait(ctx) || ctx.Err() != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return raw, err
	}
	mayRegister := initial != "" && current == initial && invalidate(initial)
	// Compare-and-remove above preserves a concurrent refresh. Load again
	// after it so that the refreshed device is preferred if available.
	session := load()
	if session == "" && !mayRegister {
		return raw, err
	}
	raw, err = run(session)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if !hongguoDetailRetryable(err) {
		return raw, err
	}
	if load() == "" {
		// A refresh that did not produce a validated session must not
		// cause another registration in this same detail request.
		return raw, err
	}
	if !wait(ctx) || ctx.Err() != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return raw, err
	}
	if session := load(); session != "" {
		return run(session)
	}
	return raw, err
}

// Only a fixed stage name and numeric response metadata leave the observer.
// Never log a request URL, identifier, signing header, cookie, response body,
// session value, or raw transport error.
func hongguoDetailFetchDiagnostic(attempt int, summary jsworker.FetchSummary) diagnosticEvent {
	stage := "other"
	switch summary.Path {
	case "/novel/player/video_detail/v1/", "/novel/player/multi_video_detail/v1/":
		stage = "detail"
	case "/service/2/device_register/":
		stage = "registration"
	}
	level := "info"
	if summary.ErrorCode != "" || summary.Status != 200 || summary.BlankBody {
		level = "warning"
	}
	return diagnosticEvent{
		Event:      "hongguo.detail_http",
		Source:     sourceHongguo,
		Level:      level,
		Attempt:    attempt,
		HTTPStatus: summary.Status,
		Message: fmt.Sprintf("stage=%s body_bytes=%d blank=%t transport=%s",
			stage, summary.BodyBytes, summary.BlankBody, summary.ErrorCode),
	}
}

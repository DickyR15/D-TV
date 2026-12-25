package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const hongguoAppBaseURL = "https://api5-normal-sinfonlineb.fqnovel.com"

const hongguoAppUserAgent = "com.phoenix.read/74332 (Linux; U; Android 16; zh_CN; 25053RT47C; Build/BP2A.250605.031.A3; Cronet/TTNetVersion:04657795 2026-01-23 QuicVersion:c67e9834 2025-09-08)"

type hongguoCatalogCursor struct {
	Offset        int       `json:"offset"`
	SessionID     string    `json:"sessionId,omitempty"`
	LastID        string    `json:"lastId,omitempty"`
	PageSignature string    `json:"pageSignature,omitempty"`
	Initialized   bool      `json:"initialized"`
	Exhausted     bool      `json:"exhausted"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type hongguoCatalogState struct {
	Version          int                             `json:"version"`
	DeviceID         string                          `json:"deviceId"`
	InstallID        string                          `json:"installId"`
	Registered       bool                            `json:"registered,omitempty"`
	HelperDeviceID   string                          `json:"helperDeviceId,omitempty"`
	HelperInstallID  string                          `json:"helperInstallId,omitempty"`
	HelperRegistered bool                            `json:"helperRegistered,omitempty"`
	Feeds            map[string]hongguoCatalogCursor `json:"feeds"`
}

type hongguoAppClient struct {
	mu                  sync.Mutex
	catalogMu           sync.Mutex
	deviceMu            sync.Mutex
	registerPausedUntil time.Time
	registerPauseErr    error
	baseURL             string
	state               hongguoCatalogState
	details             map[string]hongguoDetailEntry
	pending             map[string]*hongguoDetailCall
	searches            map[string]hongguoSearchEntry
	searchPending       map[string]*hongguoSearchCall
	searchCursors       map[string]hongguoSearchCursor
	suggestions         map[string]hongguoSuggestionEntry
	suggestPending      map[string]*hongguoSuggestionCall
}

func (downloader *Downloader) hongguoClient() *hongguoAppClient {
	downloader.hongguoOnce.Do(func() {
		downloader.hongguo = &hongguoAppClient{
			baseURL: hongguoAppBaseURL,
			state:   hongguoCatalogState{Version: 1, DeviceID: newHongguoDeviceID(), InstallID: newHongguoDeviceID(), Feeds: map[string]hongguoCatalogCursor{}},
			details: map[string]hongguoDetailEntry{}, pending: map[string]*hongguoDetailCall{},
			searches: map[string]hongguoSearchEntry{}, searchPending: map[string]*hongguoSearchCall{}, searchCursors: map[string]hongguoSearchCursor{},
			suggestions: map[string]hongguoSuggestionEntry{}, suggestPending: map[string]*hongguoSuggestionCall{},
		}
	})
	return downloader.hongguo
}

func cloneHongguoCatalogState(state *hongguoCatalogState) *hongguoCatalogState {
	if state == nil {
		return nil
	}
	cloned := *state
	cloned.Feeds = make(map[string]hongguoCatalogCursor, len(state.Feeds))
	for name, cursor := range state.Feeds {
		cloned.Feeds[name] = cursor
	}
	return &cloned
}

func (downloader *Downloader) restoreHongguoCatalog(state *hongguoCatalogState) {
	if state == nil || state.Version != 1 || !hongguoNumericID.MatchString(state.DeviceID) || !hongguoNumericID.MatchString(state.InstallID) {
		return
	}
	cloned := cloneHongguoCatalogState(state)
	for name, cursor := range cloned.Feeds {
		known := false
		for _, genre := range hongguoAppGenres {
			known = known || name == genre.key || name == "category:"+genre.key
		}
		isWebsiteFeed := false
		for _, route := range hongguoWebCatalogRoutes {
			isWebsiteFeed = isWebsiteFeed || name == "web:"+route.path
		}
		if (!known && !isWebsiteFeed) || !cursor.Initialized || cursor.Offset < 0 || cursor.Offset > 1_000_000 || len(cursor.SessionID) > 4096 || len(cursor.LastID) > 256 || len(cursor.PageSignature) > 64 {
			delete(cloned.Feeds, name)
		}
	}
	client := downloader.hongguoClient()
	client.catalogMu.Lock()
	defer client.catalogMu.Unlock()
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.state.Feeds) == 0 {
		client.state = *cloned
	}
}

func (downloader *Downloader) hongguoCatalogSnapshot() *hongguoCatalogState {
	client := downloader.hongguoClient()
	client.mu.Lock()
	defer client.mu.Unlock()
	return cloneHongguoCatalogState(&client.state)
}

func hongguoCatalogInitialized(state *hongguoCatalogState) bool {
	if state != nil && state.Version == 1 {
		for name, cursor := range state.Feeds {
			if strings.HasPrefix(name, "web:") {
				continue
			}
			if cursor.Initialized {
				return true
			}
		}
	}
	return false
}

func hongguoAppCatalogHasMore(state *hongguoCatalogState) bool {
	for _, genre := range hongguoAppGenres {
		if state == nil || !state.Feeds[genre.key].Exhausted {
			return true
		}
	}
	return false
}

func hongguoCatalogHasMore(state *hongguoCatalogState) bool {
	if hongguoAppCatalogHasMore(state) {
		return true
	}
	for _, route := range hongguoWebCatalogRoutes {
		if state == nil || !state.Feeds["web:"+route.path].Exhausted {
			return true
		}
	}
	return false
}

func hongguoAppQuery(deviceID, installID string) url.Values {
	return url.Values{
		"aid": {"8662"}, "app_name": {"novelread"}, "version_code": {"74332"}, "version_name": {"7.4.3.32"},
		"manifest_version_code": {"74332"}, "update_version_code": {"74332"}, "channel": {"update_64"},
		"device_platform": {"android"}, "os": {"android"}, "ssmix": {"a"}, "device_type": {"25053RT47C"},
		"device_brand": {"Redmi"}, "language": {"zh"}, "os_api": {"36"}, "os_version": {"16"},
		"resolution": {"1280*2772"}, "dpi": {"520"}, "ac": {"wifi"}, "device_id": {deviceID}, "iid": {installID},
	}
}

func clientDeviceIDs(client *hongguoAppClient) (string, string, bool) {
	client.mu.Lock()
	defer client.mu.Unlock()
	return client.state.DeviceID, client.state.InstallID, client.state.Registered
}

func (downloader *Downloader) hongguoHelperAppRequest(ctx context.Context, method, path string, extra url.Values, payload any) (map[string]any, error) {
	helperCtx := context.WithValue(ctx, hongguoHelperDeviceKey{}, true)
	return downloader.hongguoAppRequest(helperCtx, method, path, extra, payload)
}

func (downloader *Downloader) hongguoCompatibilityPath(path string) string {
	name := ""
	switch path {
	case "/novel/player/video_detail/v1/":
		name = "videoDetail"
	case "/novel/player/video_model/v1/":
		name = "videoModel"
	case hongguoPlaybackPath:
		name = "playback"
	case hongguoSearchTabPath:
		name = "searchTab"
	}
	if name == "" {
		return path
	}
	return downloader.providerCompatibilityPath(sourceHongguo, name, nil, path)
}

func (downloader *Downloader) hongguoAppRequest(ctx context.Context, method, path string, extra url.Values, payload any) (map[string]any, error) {
	return downloader.hongguoAppRequestMode(ctx, method, path, extra, payload, false)
}

// hongguoAppCatalogRequest is the category landpage request. The legacy
// player signer no longer produces an accepted signature for it (HTTP 200
// with an empty body), so the category path signs with the same host V5
// signer as playback. Signing material stays in the host; it is never
// logged or returned.
func (downloader *Downloader) hongguoAppCatalogRequest(ctx context.Context, method, path string, extra url.Values, payload any) (map[string]any, error) {
	return downloader.hongguoAppRequestMode(ctx, method, path, extra, payload, true)
}

// hongguoAppDetailRequest is the native detail stage. Chen 2026-12-24:
// the JS detail request (reading.snssdk.com, legacy/local signing shape
// shared with THLRedGuo and the original author's module) returned
// HTTP 200 with an empty body on every title, through session resets
// and same-path retries, while a different request stage returned a
// full body. The catalog landpage already proved the legacy signer
// earns exactly that empty-body answer and the host V5 signer is
// accepted, so native detail tries the V5 stage first (App UA, same
// fqnovel host family as other native App requests) instead of
// repeating the JS stage. Fail-closed: a signing failure is returned,
// never downgraded silently.
func (downloader *Downloader) hongguoAppDetailRequest(ctx context.Context, method, path string, extra url.Values, payload any) (map[string]any, error) {
	return downloader.hongguoAppRequestMode(ctx, method, path, extra, payload, true)
}

// hongguoStageError classifies one native Hongguo request stage so a
// formal failure carries stage/attempt/body_bytes diagnostics instead
// of a bare empty-response claim. It never carries headers, signing
// material, or body content.
type hongguoStageError struct {
	Stage     string
	Status    int
	BodyBytes int
	EmptyBody bool
	Err       error
}

func (e *hongguoStageError) Error() string {
	return fmt.Sprintf("%s (stage=%s status=%d body_bytes=%d)", e.Err, e.Stage, e.Status, e.BodyBytes)
}

func (e *hongguoStageError) Unwrap() error { return e.Err }

func hongguoEmptyBodyStage(err error) bool {
	var stage *hongguoStageError
	return errors.As(err, &stage) && stage.EmptyBody
}

func hongguoRequestStage(path string, v5, playback bool) string {
	switch {
	case playback:
		return "playback_v5"
	case v5 && path == "/novel/player/video_detail/v1/":
		return "detail_v5"
	case v5:
		return "catalog_v5"
	case path == "/novel/player/video_detail/v1/":
		return "detail_legacy"
	default:
		return "app_legacy"
	}
}

func (downloader *Downloader) hongguoAppRequestMode(ctx context.Context, method, path string, extra url.Values, payload any, appV5 bool) (map[string]any, error) {
	client := downloader.hongguoClient()
	helper, _ := ctx.Value(hongguoHelperDeviceKey{}).(bool)
	signed := path != hongguoBookmallTabPath
	playback := path == hongguoPlaybackPath
	v5 := playback || appV5
	path = downloader.hongguoCompatibilityPath(path)
	stage := hongguoRequestStage(path, v5, playback)
	if signed {
		// Never issue a signed request using an unregistered or rejected
		// identity after registration has failed.
		if err := downloader.ensureHongguoDeviceFor(ctx, helper, ""); err != nil {
			return nil, err
		}
	}
	client.mu.Lock()
	base := client.baseURL
	deviceID, installID, registered := client.deviceLocked(helper)
	client.mu.Unlock()
	base = downloader.providerCompatibilityAPIBaseURL(
		sourceHongguo,
		downloader.providerCompatibilityBaseURL(sourceHongguo, base),
	)
	if playback {
		base = downloader.providerCompatibilityPlaybackBaseURL(sourceHongguo, hongguoPlaybackBaseURL)
	}
	if helper && (!signed || !registered || !hongguoNumericID.MatchString(deviceID) || !hongguoNumericID.MatchString(installID) || deviceID == "0" || installID == "0") {
		return nil, errors.New("紅果輔助設備尚未完成註冊")
	}
	query := hongguoAppQuery(deviceID, installID)
	if playback {
		query = make(url.Values)
		for key, value := range hongguoPlaybackQuery(deviceID, installID) {
			query.Set(key, value)
		}
	}
	for key, values := range extra {
		query[key] = append([]string(nil), values...)
	}
	var body []byte
	var err error
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		if playback {
			// player/v1 takes the gzip-compressed JSON body; the V5
			// signature covers the exact compressed bytes sent.
			var output bytes.Buffer
			writer := gzip.NewWriter(&output)
			if _, err := writer.Write(body); err != nil {
				return nil, err
			}
			if err := writer.Close(); err != nil {
				return nil, err
			}
			body = output.Bytes()
		}
	}
	attempts := downloader.cfg.Retries
	if attempts < 1 {
		attempts = 1
	}
	if attempts > 3 {
		attempts = 3
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(time.Duration(attempt) * time.Second):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		requestURL := strings.TrimRight(base, "/") + path
		var v5Headers http.Header
		if v5 {
			values := make(map[string]string, len(query))
			for key, items := range query {
				if len(items) > 0 {
					values[key] = items[0]
				}
			}
			var signErr error
			requestURL, v5Headers, signErr = signHongguoPlaybackV5(requestURL, values, body, time.Now())
			if signErr != nil {
				return nil, signErr
			}
		}
		request, err := http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		if v5 {
			// Playback keeps its player UA; the category landpage keeps
			// the App UA. The V5 header set (Accept/Content-Type/X-XS…)
			// overwrites the defaults below it.
			if playback {
				request.Header.Set("User-Agent", hongguoPlaybackUserAgent)
			} else {
				request.Header.Set("User-Agent", hongguoAppUserAgent)
			}
			request.Header.Set("Accept", "application/json")
			for key, values := range v5Headers {
				request.Header[key] = append([]string(nil), values...)
			}
			if playback {
				request.Header.Set("Content-Encoding", "gzip")
			}
		} else {
			request.Header.Set("User-Agent", hongguoAppUserAgent)
			request.Header.Set("Accept", "application/json")
			request.Header.Set("X-XS-From-Web", "0")
			request.Header.Set("Sdk-Version", "2")
			if payload != nil {
				request.Header.Set("Content-Type", "application/json; charset=utf-8")
			}
		}
		response, err := downloader.doPreparedCatalogRequest(request, 20*time.Second, func(prepared *http.Request) {
			if v5 {
				// The V5 signature covers the exact query and ticket;
				// never rewrite them or add the legacy signature.
				return
			}
			now := time.Now()
			query.Set("_rticket", strconv.FormatInt(now.UnixMilli(), 10))
			prepared.URL.RawQuery = query.Encode()
			if signed {
				signHongguoPlayerRequest(prepared, body, now)
			}
		})
		if err != nil {
			lastErr = err
			var backoff *requestBackoff
			if errors.As(err, &backoff) || ctx.Err() != nil {
				return nil, err
			}
			continue
		}
		content, readErr := io.ReadAll(io.LimitReader(response.Body, providerMaxBodyBytes+1))
		response.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if response.StatusCode != http.StatusOK {
			lastErr = &hongguoStageError{Stage: stage, Status: response.StatusCode,
				BodyBytes: len(content),
				Err:       fmt.Errorf("紅果 App 接口 HTTP %d", response.StatusCode)}
			if response.StatusCode >= 400 && response.StatusCode < 500 {
				return nil, lastErr
			}
			continue
		}
		if len(bytes.TrimSpace(content)) == 0 {
			// A missing response is not proof that a new device is
			// required; classify it so callers can switch stage
			// instead of churning device registrations.
			return nil, &hongguoStageError{Stage: stage, Status: response.StatusCode,
				BodyBytes: len(content), EmptyBody: true,
				Err: errors.New("紅果 App 接口未返回有效資料 EMPTY_RESPONSE")}
		}
		if len(content) > providerMaxBodyBytes {
			return nil, errors.New("紅果 App 介面未提供有效資料")
		}
		var result map[string]any
		decoder := json.NewDecoder(bytes.NewReader(content))
		decoder.UseNumber()
		if err := decoder.Decode(&result); err != nil || result == nil {
			return nil, errors.New("红果 App 接口返回格式异常")
		}
		code := firstNonEmpty(mapString(result, "code", "Code", "status_code"), mapString(nestedMap(result, "BaseResp"), "StatusCode"))
		if code != "" && code != "0" {
			return nil, fmt.Errorf("红果 App 接口暂不可用（%s）", truncate(code, 20))
		}
		return result, nil
	}
	return nil, lastErr
}

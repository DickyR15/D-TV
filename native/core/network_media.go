package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type nativeMediaRequestKey struct{}

// playlistHTTPStatusError carries the HTTP status of a failed playlist
// fetch so callers can distinguish a dead route (403/404/410: retrying
// through another transport only wastes time and can trigger host
// backoff) from a transport-level failure worth a second attempt.
type playlistHTTPStatusError struct {
	status int
	err    error
}

func (e *playlistHTTPStatusError) Error() string { return e.err.Error() }
func (e *playlistHTTPStatusError) Unwrap() error { return e.err }

type huangguoPreviewSession struct {
	mu      sync.Mutex
	token   string
	expires time.Time
	pending chan struct{}
}

func mediaRequestHeaders(request *http.Request, referer string) {
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Referer", referer)
	request.Header.Set("Accept", "*/*")
	request.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	request.Header.Set("Sec-Fetch-Mode", "cors")
	request.Header.Set("Sec-Fetch-Dest", "empty")
	if origin, err := url.Parse(referer); err == nil && origin.Host != "" {
		request.Header.Set("Origin", origin.Scheme+"://"+origin.Host)
	}
}

func (d *Downloader) isHuangguoVideoURL(address *url.URL) bool {
	configured, err := url.Parse(d.providerBaseURL(sourceHuangguoVideo))
	return address != nil && (strings.EqualFold(address.Hostname(), "huangguo.video") || err == nil && strings.EqualFold(address.Host, configured.Host))
}

func (d *Downloader) previewSession(origin string) *huangguoPreviewSession {
	d.previewMu.Lock()
	defer d.previewMu.Unlock()
	if d.previewSessions == nil {
		d.previewSessions = map[string]*huangguoPreviewSession{}
	}
	if d.previewSessions[origin] == nil {
		d.previewSessions[origin] = &huangguoPreviewSession{}
	}
	return d.previewSessions[origin]
}

func (d *Downloader) huangguoPreviewToken(ctx context.Context, origin, referer string) (string, error) {
	session := d.previewSession(origin)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		session.mu.Lock()
		if session.token != "" && time.Now().Add(15*time.Second).Before(session.expires) {
			token := session.token
			session.mu.Unlock()
			return token, nil
		}
		if pending := session.pending; pending != nil {
			session.mu.Unlock()
			select {
			case <-pending:
				continue
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		pending := make(chan struct{})
		session.pending = pending
		session.mu.Unlock()
		token, expiry, err := d.fetchHuangguoPreviewToken(ctx, origin, referer)
		session.mu.Lock()
		if err == nil {
			session.token, session.expires = token, expiry
		}
		session.pending = nil
		close(pending)
		session.mu.Unlock()
		return token, err
	}
}

func (d *Downloader) fetchHuangguoPreviewToken(ctx context.Context, origin, referer string) (string, time.Time, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/api/preview-token", nil)
	if err != nil {
		return "", time.Time{}, err
	}
	mediaRequestHeaders(request, referer)
	request.Header.Set("Accept", "application/json")
	response, err := d.doCatalogRequestWithTimeout(request, providerTimeout)
	if err != nil {
		return "", time.Time{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 16<<10))
	if err != nil {
		return "", time.Time{}, err
	}
	if response.StatusCode != http.StatusOK || catalogResponseBlockReason(response, body) != "" {
		return "", time.Time{}, d.catalogResponseError(request, response, body)
	}
	var result struct {
		OK        bool   `json:"ok"`
		Token     string `json:"token"`
		ExpiresAt int64  `json:"expires_at"`
		ExpiresIn int64  `json:"expires_in"`
	}
	if json.Unmarshal(body, &result) != nil || !result.OK || result.Token == "" || !validLegacyToken(result.Token) {
		return "", time.Time{}, errors.New("黃果影片未提供有效的播放憑證，請稍後重試")
	}
	expiry := time.Now().Add(time.Duration(max(30, min(result.ExpiresIn, 1800))) * time.Second)
	if result.ExpiresAt > 0 {
		expiry = time.Unix(result.ExpiresAt, 0)
	}
	if !expiry.After(time.Now()) {
		return "", time.Time{}, errors.New("黃果影片播放憑證已過期，請檢查裝置時間")
	}
	return result.Token, expiry, nil
}

func (d *Downloader) doMediaRequest(request *http.Request) (*http.Response, error) {
	return d.doMediaRequestWithClient(request, d.client)
}

func (d *Downloader) doMediaRequestWithClient(request *http.Request, client *http.Client) (*http.Response, error) {
	request = request.WithContext(context.WithValue(request.Context(), nativeMediaRequestKey{}, true))
	mediaRequestHeaders(request, request.Header.Get("Referer"))
	if credentials, _ := request.Context().Value(providerMediaCredentialsKey{}).(*providerMediaCredentials); credentials != nil {
		if err := credentials.apply(request); err != nil {
			return nil, err
		}
		client = credentials.client(client)
	}
	keyRequest := d.isHuangguoVideoURL(request.URL) && strings.HasPrefix(request.URL.Path, "/api/hls_key/")
	origin := request.URL.Scheme + "://" + request.URL.Host
	for attempt := 0; attempt < 2; attempt++ {
		if keyRequest {
			token, err := d.huangguoPreviewToken(request.Context(), origin, request.Header.Get("Referer"))
			if err != nil {
				return nil, fmt.Errorf("取得播放憑證失敗：%w", err)
			}
			request.Header.Set("X-Preview-Token", token)
		}
		response, err := client.Do(request)
		if err != nil {
			return nil, err
		}
		if keyRequest && attempt == 0 && (response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden) {
			body, readErr := io.ReadAll(io.LimitReader(response.Body, 64<<10))
			response.Body.Close()
			if readErr == nil && catalogResponseBlockReason(response, body) == "" {
				session := d.previewSession(origin)
				session.mu.Lock()
				if session.token == request.Header.Get("X-Preview-Token") {
					session.token = ""
				}
				session.mu.Unlock()
				continue
			}
			response.Body = io.NopCloser(bytes.NewReader(body))
		}
		if d.limiter != nil {
			d.limiter.observe(request, response)
		}
		observeSourceResponse(request.Context(), response)
		return response, nil
	}
	return nil, errors.New("播放憑證重新整理失敗")
}

func (d *Downloader) fetchProviderMediaPlaylist(ctx context.Context, media providerMedia, address string) (string, string, error) {
	playlist, finalURL, err := d.fetchMediaPlaylistWithClient(ctx, address, media.Referer, d.client)
	if err == nil || media.StandardHTTP || d.streamClient == nil || d.streamClient == d.client {
		return playlist, finalURL, err
	}
	// A definitive HTTP denial means the route itself is dead; the stream
	// transport would get the same answer, doubling the wait before the
	// next fallback route is tried (and can trip host backoff).
	var statusErr *playlistHTTPStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.status {
		case http.StatusForbidden, http.StatusNotFound, http.StatusGone:
			return "", "", err
		}
	}
	// Preserve the established manifest transport first. If that path fails
	// (for example a CDN/TLS edge denial), try the dedicated stream transport
	// before treating the selected source route as unavailable.
	fallbackPlaylist, fallbackURL, fallbackErr := d.fetchMediaPlaylistWithClient(ctx, address, media.Referer, d.streamClient)
	if fallbackErr == nil {
		return fallbackPlaylist, fallbackURL, nil
	}
	// Both transports usually fail identically (e.g. playlist HTTP 404);
	// joining them repeats the same line twice in the user-facing error.
	if err.Error() == fallbackErr.Error() {
		return "", "", err
	}
	return "", "", errors.Join(err, fallbackErr)
}

func (d *Downloader) fetchMediaPlaylist(ctx context.Context, address, referer string) (string, string, error) {
	return d.fetchMediaPlaylistWithClient(ctx, address, referer, d.client)
}

func (d *Downloader) fetchMediaPlaylistWithClient(ctx context.Context, address, referer string, client *http.Client) (string, string, error) {
	if !isProviderHTTPMediaURL(address) {
		return "", "", errors.New("播放清單網址無效")
	}
	if client == nil {
		client = d.client
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", "", err
	}
	request.Header.Set("Referer", referer)
	response, err := d.doMediaRequestWithClient(request, client)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil || len(body) > 4<<20 {
		return "", "", errors.New("播放清單過大或讀取失敗")
	}
	if response.StatusCode != http.StatusOK || catalogResponseBlockReason(response, body) != "" {
		return "", "", &playlistHTTPStatusError{status: response.StatusCode, err: d.catalogResponseError(request, response, body)}
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(body), "\ufeff"))
	if !strings.HasPrefix(text, "#EXTM3U") {
		var envelope apiEnvelope
		if json.Unmarshal(body, &envelope) == nil && strings.Trim(string(envelope.Code), `"`) == "5005" {
			return "", "", &legacyAPIError{code: "5005", message: "播放会话已失效"}
		}
		return "", "", errors.New("片源未提供有效的播放清單，連結可能已失效")
	}
	finalURL := address
	if response.Request != nil && response.Request.URL != nil {
		finalURL = response.Request.URL.String()
	}
	return text, finalURL, nil
}

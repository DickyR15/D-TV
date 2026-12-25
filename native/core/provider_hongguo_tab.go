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
	"sort"
	"strings"
	"time"

	openhongguo "github.com/beilunyang/openhongguo/sdk"
)

// The THL 1.1.0-dev.23 module uses the existing POST playback-model route.
// Reuse only an already registered native session and the existing request
// implementation. Never rotate a rejected identity or derive a media key here.
var (
	errHongguoTabUnavailable  = errors.New("紅果分集播放介面未啟用")
	errHongguoTHLMissingModel = errors.New("紅果 THL 回應缺少指定分集模型")
	errHongguoTHLInvalidModel = errors.New("紅果 THL 分集模型格式異常")
	// A CENC model whose key material is missing or cannot be unwrapped by
	// the existing native path is not a policy rejection: the SDK and
	// recovery routes carry the same supported CENC shape and must still
	// get their attempt instead of a protected-media dead end.
	errHongguoCENCKeyUnavailable = errors.New("紅果 CENC 金鑰資料無法使用")
)

func (d *Downloader) resolveHongguoTabMedia(ctx context.Context, req hongguoPlaybackRequest) (providerMedia, error) {
	client := d.hongguoClient()
	deviceID, installID, registered := client.device(false)
	if !registered || hongguoExactID(deviceID) == "" || hongguoExactID(installID) == "" {
		return providerMedia{}, errHongguoTabUnavailable
	}
	release, err := d.hongguoSDKSession.acquirePlayback(ctx)
	if err != nil {
		return providerMedia{}, err
	}
	defer release()
	// This route uses the native registered identity, not the SDK guest
	// profile: SDK registration/playback cooldowns must neither block it
	// nor be set by it, or an empty tab response would also suppress the
	// SDK attempt that follows it.
	body, err := hongguoPlaybackBody(req.videoID)
	if err != nil {
		return providerMedia{}, err
	}
	// Use the configured playback origin, not the legacy metadata origin.
	endpoint := strings.TrimRight(d.providerCompatibilityPlaybackBaseURL(sourceHongguo, hongguoPlaybackBaseURL), "/") + hongguoPlaybackPath
	requestURL, headers, err := signHongguoPlaybackV5(endpoint, hongguoPlaybackQuery(deviceID, installID), body, time.Now())
	if err != nil {
		return providerMedia{}, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, requestURL, bytes.NewReader(body))
	if err != nil {
		return providerMedia{}, err
	}
	for key, items := range headers {
		request.Header[key] = append([]string(nil), items...)
	}
	request.Header.Set("User-Agent", hongguoPlaybackUserAgent)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	request.Header.Set("Content-Encoding", "gzip")
	response, err := d.doPreparedCatalogRequest(request, 6*time.Second, nil)
	if err != nil {
		return providerMedia{}, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return providerMedia{}, errHongguoTabUnavailable
	case http.StatusUnauthorized, http.StatusForbidden:
		return providerMedia{}, openhongguo.ErrAuthenticationRequired
	case http.StatusTooManyRequests:
		return providerMedia{}, openhongguo.ErrRateLimited
	case http.StatusOK:
	default:
		return providerMedia{}, fmt.Errorf("紅果分集播放介面 HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, providerMaxBodyBytes+1))
	if err != nil {
		return providerMedia{}, err
	}
	if len(raw) > providerMaxBodyBytes {
		return providerMedia{}, errors.New("紅果分集播放回應過大")
	}
	d.recordHongguoSDKPlaybackResponse(
		request.Method, request.URL.Hostname(), request.URL.Path, response.StatusCode,
		len(raw), response.Header.Get("Content-Type"), response.Header.Get("Content-Encoding"),
		hongguoSDKPlaybackResponseShape(raw, response.Header.Get("Content-Encoding")),
	)
	result, err := decodeHongguoTHLResponse(raw, response.Header.Get("Content-Encoding"))
	if err != nil {
		return providerMedia{}, err
	}
	if code := firstNonEmpty(mapString(result, "code", "Code", "status_code"), mapString(nestedMap(result, "BaseResp"), "StatusCode")); code != "" && code != "0" {
		return providerMedia{}, fmt.Errorf("紅果分集播放介面拒絕請求（%s）", truncate(code, 20))
	}
	media, err := hongguoTabMedia(req, result)
	var blocked *hongguoTabProtectionError
	if errors.As(err, &blocked) {
		d.recordDiagnostic(diagnosticEvent{Level: "warn", Event: "hongguo.tab_model_protection", Source: sourceHongguo,
			Message: "stage=" + blocked.stage + " field=" + blocked.field})
	}
	return media, err
}

// Decode the HTTP representation before interpreting the JSON. The Go HTTP
// transport can already have decompressed the response; only read gzip when
// its magic bytes are present. Keep both wire and inflated sizes bounded.
func decodeHongguoTHLResponse(raw []byte, encoding string) (map[string]any, error) {
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		reader, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("紅果 THL gzip 回應無法解碼：%w", err)
		}
		defer reader.Close()
		raw, err = io.ReadAll(io.LimitReader(reader, providerMaxBodyBytes+1))
		if err != nil || len(raw) > providerMaxBodyBytes {
			return nil, errors.New("紅果 THL gzip 回應無效或過大")
		}
	} else if value := strings.ToLower(strings.TrimSpace(encoding)); value != "" && value != "identity" && value != "gzip" {
		return nil, errors.New("紅果 THL 回應使用不支援的內容編碼")
	}
	raw = bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(raw), []byte{0xef, 0xbb, 0xbf}))
	if len(raw) == 0 {
		return nil, fmt.Errorf("紅果 THL HTTP 正文為空：%w", openhongguo.ErrAnonymousLimited)
	}
	var result map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil || result == nil {
		return nil, errors.New("紅果 THL HTTP 回應不是有效 JSON 物件")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("紅果 THL HTTP 回應包含額外資料")
	}
	return result, nil
}

// hongguoTabMedia selects playable media from the playback model. Hongguo's
// normal full-episode shape is CENC-encrypted MP4 (encrypt_info/spade_a,
// key_seed-wrapped URLs); that is the platform-supported path the native
// selector already handles by deriving providerMedia.CENCKey for the
// player's demuxer, so it must not be classified as unsupported DRM.
// Preview/trial rows, a drm flag, a license URL or an unknown encryption
// method remain formal protected-media failures and never cascade.
func hongguoTabMedia(req hongguoPlaybackRequest, result map[string]any) (providerMedia, error) {
	entry := hongguoPlaybackEpisodeEntry(result, req.videoID, false)
	if len(entry) == 0 {
		return providerMedia{}, errHongguoTHLMissingModel
	}
	if id := mapString(entry, "vid", "video_id"); id != "" && id != req.videoID {
		return providerMedia{}, errHongguoTHLMissingModel
	}
	if field := hongguoTabUnsupportedField(entry); field != "" {
		return providerMedia{}, &hongguoTabProtectionError{stage: "episode", field: field}
	}
	model := decodeHongguoVideoModel(entry["video_model"])
	if len(model) == 0 && hongguoHasVideoList(entry["video_list"]) {
		model = entry
	}
	if len(model) == 0 {
		return providerMedia{}, errHongguoTHLInvalidModel
	}
	if expiry := hongguoPlaybackModelExpiry(model, entry, time.Now()); !expiry.After(time.Now().Add(5 * time.Second)) {
		return providerMedia{}, errors.New("紅果播放模型已過期")
	}
	if field := hongguoTabUnsupportedField(model); field != "" {
		return providerMedia{}, &hongguoTabProtectionError{stage: "model", field: field}
	}
	rows := anyList(model["video_list"])
	if object, ok := model["video_list"].(map[string]any); ok && len(rows) == 0 {
		keys := make([]string, 0, len(object))
		for key := range object {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			rows = append(rows, object[key])
		}
	}
	// spade_a/key_seed may sit on the episode entry or the model instead of
	// each variant; the native selector reads them per variant (and the
	// model key_seed), so propagate the shared values without mutating the
	// parsed response.
	sharedSpade := firstNonEmpty(hongguoTabSpade(entry), hongguoTabSpade(model))
	sharedSeed := firstNonEmpty(mapString(entry, "key_seed"), mapString(model, "key_seed"),
		mapString(nestedMap(entry, "encrypt_info"), "key_seed"),
		mapString(nestedMap(model, "encrypt_info"), "key_seed"))
	sharedEncrypted := hongguoTabEncrypted(entry) || hongguoTabEncrypted(model)
	var filtered []any
	blockedField := ""
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if field := hongguoTabUnsupportedField(row); field != "" {
			if blockedField == "" {
				blockedField = field
			}
			continue
		}
		variant := make(map[string]any, len(row)+2)
		for key, value := range row {
			variant[key] = value
		}
		if hongguoTabSpade(variant) == "" && sharedSpade != "" {
			variant["spade_a"] = sharedSpade
		}
		if mapString(variant, "key_seed") == "" && sharedSeed != "" {
			variant["key_seed"] = sharedSeed
		}
		if sharedEncrypted && hongguoTabSpade(variant) == "" && !hongguoTabEncrypted(variant) {
			// Encrypted model with no key material anywhere: let the native
			// selector report the missing key so this falls through to the
			// SDK/recovery CENC routes instead of playing ciphertext clear.
			variant["encrypt_info"] = map[string]any{"encrypt": true}
		}
		filtered = append(filtered, variant)
	}
	if len(filtered) == 0 && blockedField != "" {
		return providerMedia{}, &hongguoTabProtectionError{stage: "stream", field: blockedField}
	}
	normalized := make(map[string]any, len(model)+1)
	for key, value := range model {
		normalized[key] = value
	}
	normalized["video_list"] = filtered
	if mapString(normalized, "key_seed") == "" && sharedSeed != "" {
		normalized["key_seed"] = sharedSeed
	}
	media, err := selectHongguoAppMedia(normalized)
	if err != nil {
		return providerMedia{}, err
	}
	if media.Duration < 0 || media.Duration > 86400*time.Second {
		media.Duration = 0
		for index := range media.Variants {
			media.Variants[index].Duration = 0
		}
	}
	seen := make(map[string]bool, len(media.Variants))
	distinct := media.Variants[:0]
	for _, variant := range media.Variants {
		if !seen[variant.URL] {
			seen[variant.URL] = true
			distinct = append(distinct, variant)
		}
	}
	media.Variants = distinct
	return media, nil
}

func hongguoTabSpade(value map[string]any) string {
	return firstNonEmpty(mapString(value, "spade_a"), mapString(nestedMap(value, "encrypt_info"), "spade_a"))
}

func hongguoTabEncrypted(value map[string]any) bool {
	if flag, present := value["encrypt"]; present && !hongguoTabExplicitFalse(flag) && flag != nil && flag != "" {
		return true
	}
	info := nestedMap(value, "encrypt_info")
	if flag, present := info["encrypt"]; present && !hongguoTabExplicitFalse(flag) && flag != nil && flag != "" {
		return true
	}
	return mapString(info, "encryption_method") == "cenc-aes-ctr" || hongguoTabSpade(value) != ""
}

// Preserve the typed access failure. Diagnostics report only a fixed
// stage and allowlisted field name, never a URL, raw model or key.
type hongguoTabProtectionError struct{ stage, field string }

func (e *hongguoTabProtectionError) Error() string {
	return fmt.Sprintf("紅果播放模型未通過驗證（stage=%s field=%s）", e.stage, e.field)
}
func (e *hongguoTabProtectionError) Unwrap() error { return openhongguo.ErrDRMProtected }

// Boolean flags may be serialized as JSON booleans, 0, "0" or "false".
// Do not apply these coercions to keys, licenses or encryption methods.
func hongguoTabExplicitFalse(value any) bool {
	switch field := value.(type) {
	case bool:
		return !field
	case json.Number:
		return string(field) == "0"
	case float64:
		return field == 0
	case int:
		return field == 0
	case string:
		return field == "0" || strings.EqualFold(field, "false")
	default:
		return false
	}
}

func hongguoTabProtected(value map[string]any) bool {
	return hongguoTabUnsupportedField(value) != ""
}

// hongguoTabUnsupportedField reports only protection shapes the existing
// native CENC path cannot play: preview/trial, a drm flag, a license URL,
// a raw decryption key, an encryption method other than cenc-aes-ctr, or an
// encrypt_info carrying fields outside the supported CENC envelope.
// encrypt/spade_a/key_seed by themselves are that supported envelope.
func hongguoTabUnsupportedField(value map[string]any) string {
	for _, key := range []string{"preview", "is_preview", "drm"} {
		field := value[key]
		if field == nil || field == "" || hongguoTabExplicitFalse(field) {
			continue
		}
		return key
	}
	for _, key := range []string{"license_url", "decryptionKey"} {
		if field := value[key]; field != nil && field != "" {
			return key
		}
	}
	if method := mapString(value, "encryption_method"); method != "" && method != "cenc-aes-ctr" {
		return "encryption_method"
	}
	if field, exists := value["encrypt_info"]; exists && field != nil {
		info, ok := field.(map[string]any)
		if !ok {
			return "encrypt_info"
		}
		for key, item := range info {
			if item == nil || item == "" ||
				((key == "encrypt" || key == "preview" || key == "is_preview" || key == "drm") && hongguoTabExplicitFalse(item)) {
				continue
			}
			switch key {
			case "encrypt", "spade_a", "key_seed":
			case "encryption_method":
				if mapString(info, key) != "cenc-aes-ctr" {
					return "encrypt_info"
				}
			default:
				// Unknown nested field names are not safe to echo in logs.
				return "encrypt_info"
			}
		}
	}
	return ""
}

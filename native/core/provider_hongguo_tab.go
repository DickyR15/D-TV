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
	"strconv"
	"strings"
	"time"

	openhongguo "github.com/beilunyang/openhongguo/sdk"
)

// The THL 1.1.0-dev.23 module uses the existing POST playback-model route.
// Reuse only an already registered native session and the existing request
// implementation. Never rotate a rejected identity or derive a media key here.
var (
	errHongguoTabUnavailable = errors.New("紅果分集播放介面未啟用")
	errHongguoTHLMissingModel = errors.New("紅果 THL 回應缺少指定分集模型")
	errHongguoTHLInvalidModel = errors.New("紅果 THL 分集模型格式異常")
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
	if err := d.hongguoSDKRegistrationCooldownError(); err != nil {
		return providerMedia{}, err
	}
	if err := d.hongguoSDKSession.playbackCooldownError(); err != nil {
		return providerMedia{}, err
	}
	body, err := json.Marshal(hongguoPlaybackPayload(req.videoID, false))
	if err != nil {
		return providerMedia{}, err
	}
	// Use the configured playback origin, not the legacy metadata origin.
	endpoint := strings.TrimRight(d.providerCompatibilityPlaybackBaseURL(sourceHongguo, hongguoPlaybackBaseURL), "/") + "/novel/player/multi_video_model/v1/"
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
		d.hongguoSDKSession.recordPlaybackResult(err)
		return providerMedia{}, err
	}
	if code := firstNonEmpty(mapString(result, "code", "Code", "status_code"), mapString(nestedMap(result, "BaseResp"), "StatusCode")); code != "" && code != "0" {
		return providerMedia{}, fmt.Errorf("紅果分集播放介面拒絕請求（%s）", truncate(code, 20))
	}
	media, err := hongguoTabClearMedia(req, result)
	var blocked *hongguoTabProtectionError
	if errors.As(err, &blocked) {
		d.recordDiagnostic(diagnosticEvent{Level:"warn", Event:"hongguo.tab_model_protection", Source:sourceHongguo,
			Message:"stage="+blocked.stage+" field="+blocked.field})
	}
	d.hongguoSDKSession.recordPlaybackResult(err)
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

func hongguoTabClearMedia(req hongguoPlaybackRequest, result map[string]any) (providerMedia, error) {
	entry := hongguoPlaybackEpisodeEntry(result, req.videoID, false)
	if len(entry) == 0 {
		return providerMedia{}, errHongguoTHLMissingModel
	}
	if id := mapString(entry, "vid", "video_id"); id != "" && id != req.videoID {
		return providerMedia{}, errHongguoTHLMissingModel
	}
	if field := hongguoTabProtectionField(entry); field != "" {
		return providerMedia{}, &hongguoTabProtectionError{stage:"episode",field:field}
	}
	model := decodeHongguoVideoModel(entry["video_model"])
	if len(model) == 0 && hongguoHasVideoList(entry["video_list"]) {
		model = entry
	}
	if len(model) == 0 {
		return providerMedia{}, errHongguoTHLInvalidModel
	}
	if expiry := hongguoPlaybackModelExpiry(model, entry, time.Now()); !expiry.After(time.Now().Add(5*time.Second)) {
		return providerMedia{}, errors.New("紅果播放模型已過期")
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
	if field := hongguoTabProtectionField(model); field != "" {
		return providerMedia{}, &hongguoTabProtectionError{stage:"model",field:field}
	}
	seconds, _ := strconv.ParseFloat(mapString(model, "video_duration", "duration"), 64)
	var duration time.Duration
	if seconds > 0 && seconds <= 86400 {
		duration = time.Duration(seconds * float64(time.Second))
	}
	module := hongguoModuleResult{Version: hongguoModuleContractVersion, SeriesID: req.seriesID, VideoID: req.videoID, Duration: duration}
	blockedField := ""
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if field := hongguoTabProtectionField(row); field != "" {
			if blockedField=="" {blockedField=field}
			continue
		}
		meta := nestedMap(row, "video_meta")
		codec := firstNonEmpty(mapString(meta, "codec_type"), mapString(row, "codec_type"))
		if hongguoSDKCodecRank(codec) == 0 || strings.Contains(strings.ToLower(mapString(row, "gear_des_key")), "bytevc2") {
			continue
		}
		width, _ := strconv.Atoi(firstNonEmpty(mapString(row, "vwidth", "width"), mapString(meta, "vwidth", "width")))
		height, _ := strconv.Atoi(firstNonEmpty(mapString(row, "vheight", "height"), mapString(meta, "vheight", "height")))
		definition, _ := strconv.Atoi(hongguoQualityNumber.FindString(firstNonEmpty(mapString(row, "quality_desc", "definition"), mapString(meta, "quality_desc", "definition"))))
		quality := hongguoMediaShortEdgeQuality(width, height, definition)
		add := func(raw any) {
			address, ok := raw.(string)
			if !ok || len(address) > 16384 {
				return
			}
			address = strings.TrimSpace(address)
			if !strings.HasPrefix(address, "https://") {
				if decoded, err := decodeHongguoBase64(address); err == nil {
					address = strings.TrimSpace(string(decoded))
				}
			}
			if strings.HasPrefix(address, "https://") {
				module.Streams = append(module.Streams, hongguoModuleStream{URL: address, Quality: quality})
			}
		}
		for _, key := range []string{"main_url", "backup_url", "backup_url_1", "backup_url_2", "backup_url_3", "backup_url_list", "url_list"} {
			if list, ok := row[key].([]any); ok {
				for _, raw := range list {
					add(raw)
				}
			} else {
				add(row[key])
			}
		}
	}
	if len(module.Streams) == 0 && blockedField!="" {
		return providerMedia{}, &hongguoTabProtectionError{stage:"stream",field:blockedField}
	}
	return hongguoModuleMedia(req, module)
}

// Preserve the typed access failure. Diagnostics report only a fixed
// stage and allowlisted field name, never a URL, raw model or key.
type hongguoTabProtectionError struct { stage,field string }
func (e *hongguoTabProtectionError) Error() string {
	return fmt.Sprintf("紅果播放模型未通過驗證（stage=%s field=%s）",e.stage,e.field)
}
func (e *hongguoTabProtectionError) Unwrap() error { return openhongguo.ErrDRMProtected }

// Boolean flags may be serialized as JSON booleans, 0, "0" or "false".
// Do not apply these coercions to keys, licenses or encryption methods.
func hongguoTabExplicitFalse(value any) bool {
	switch field:=value.(type) {
	case bool: return !field
	case json.Number: return string(field)=="0"
	case float64: return field==0
	case int: return field==0
	case string: return field=="0"||strings.EqualFold(field,"false")
	default: return false
	}
}

func hongguoTabProtected(value map[string]any) bool {
	return hongguoTabProtectionField(value)!=""
}

func hongguoTabProtectionField(value map[string]any) string {
	for _, key := range []string{"encrypt", "preview", "is_preview", "drm", "spade_a", "license_url", "encryption_method", "key_seed"} {
		field:=value[key]
		if (key=="encrypt"||key=="preview"||key=="is_preview"||key=="drm")&&hongguoTabExplicitFalse(field){continue}
		switch field := field.(type) {
		case nil:
		case bool:
			if field {return key}
		case string:
			if field != "" {return key}
		default:
			return key
		}
	}
	if field, exists := value["encrypt_info"]; exists && field != nil {
		info, ok := field.(map[string]any)
		if !ok {return "encrypt_info"}
		for key, item := range info {
			if (key == "encrypt" && hongguoTabExplicitFalse(item)) || item == nil || item == "" {
				continue
			}
			// Unknown nested field names are not safe to echo in logs.
			return "encrypt_info"
		}
	}
	return ""
}

package core

import (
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

// The supplied v1.0.8 module identifies a separate GET playback-model route.
// Reuse only an already registered native session and the existing request
// implementation. Never rotate a rejected identity or derive a media key here.
var errHongguoTabUnavailable = errors.New("紅果分集播放介面未啟用")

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
	query := hongguoAppQuery(deviceID, installID)
	for key, value := range map[string]string{
		"video_id": req.videoID, "video_id_type": "0", "device_level": "1",
		"need_all_video_definition": "1", "need_mp4_align": "0", "use_os_player": "0",
		"video_platform": "1024", "source": "0", "from_video_id": "",
	} {
		query.Set(key, value)
	}
	values := make(map[string]string, len(query))
	for key := range query {
		values[key] = query.Get(key)
	}
	endpoint := hongguoAppBaseURL + "/reading/bookapi/video_tab/multi_video_model/v1/"
	requestURL, headers, err := signHongguoPlaybackV5(endpoint, values, nil, time.Now())
	if err != nil {
		return providerMedia{}, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, requestURL, nil)
	if err != nil {
		return providerMedia{}, err
	}
	for key, items := range headers {
		request.Header[key] = append([]string(nil), items...)
	}
	request.Header.Set("User-Agent", hongguoPlaybackUserAgent)
	request.Header.Set("Accept", "application/json")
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
	if strings.TrimSpace(string(raw)) == "" {
		d.hongguoSDKSession.recordPlaybackResult(openhongguo.ErrAnonymousLimited)
		return providerMedia{}, openhongguo.ErrAnonymousLimited
	}
	var result map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil || result == nil {
		return providerMedia{}, errors.New("紅果分集播放回應格式異常")
	}
	if code := firstNonEmpty(mapString(result, "code", "Code", "status_code"), mapString(nestedMap(result, "BaseResp"), "StatusCode")); code != "" && code != "0" {
		return providerMedia{}, fmt.Errorf("紅果分集播放介面拒絕請求（%s）", truncate(code, 20))
	}
	media, err := hongguoTabClearMedia(req, result)
	d.hongguoSDKSession.recordPlaybackResult(err)
	return media, err
}

func hongguoTabClearMedia(req hongguoPlaybackRequest, result map[string]any) (providerMedia, error) {
	entry := nestedMap(result, "data", "video_model_data", req.videoID)
	if len(entry) == 0 {
		return providerMedia{}, openhongguo.ErrAnonymousLimited
	}
	model := decodeHongguoVideoModel(entry["video_model"])
	if len(model) == 0 && hongguoHasVideoList(entry["video_list"]) {
		model = entry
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
	if hongguoTabProtected(model) {
		return providerMedia{}, openhongguo.ErrDRMProtected
	}
	seconds, _ := strconv.ParseFloat(mapString(model, "video_duration", "duration"), 64)
	var duration time.Duration
	if seconds > 0 && seconds <= 86400 {
		duration = time.Duration(seconds * float64(time.Second))
	}
	module := hongguoModuleResult{Version: hongguoModuleContractVersion, SeriesID: req.seriesID, VideoID: req.videoID, Duration: duration}
	blockedMedia := false
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if hongguoTabProtected(row) {
			blockedMedia = true
			continue
		}
		meta := nestedMap(row, "video_meta")
		codec := firstNonEmpty(mapString(meta, "codec_type"), mapString(row, "codec_type"))
		if hongguoSDKCodecRank(codec) == 0 || strings.Contains(strings.ToLower(mapString(row, "gear_des_key")), "bytevc2") {
			continue
		}
		width, _ := strconv.Atoi(mapString(meta, "vwidth", "width"))
		height, _ := strconv.Atoi(mapString(meta, "vheight", "height"))
		definition, _ := strconv.Atoi(hongguoQualityNumber.FindString(mapString(meta, "definition")))
		quality := hongguoMediaShortEdgeQuality(width, height, definition)
		if quality < 720 {
			continue
		}
		for _, key := range []string{"main_url", "backup_url", "backup_url_1", "backup_url_2"} {
			if address := mapString(row, key); strings.HasPrefix(address, "https://") {
				module.Streams = append(module.Streams, hongguoModuleStream{URL: address, Quality: quality})
			}
		}
	}
	if len(module.Streams) == 0 && blockedMedia {
		return providerMedia{}, openhongguo.ErrDRMProtected
	}
	return hongguoModuleMedia(req, module)
}

// Accept explicitly false or empty metadata, not protection indicators or
// ambiguous nonempty objects. This path never extracts or decrypts media keys.
func hongguoTabProtected(value map[string]any) bool {
	for _, key := range []string{"encrypt", "preview", "is_preview", "drm", "spade_a", "license_url", "encryption_method", "key_seed"} {
		switch field := value[key].(type) {
		case nil:
		case bool:
			if field {
				return true
			}
		case string:
			if field != "" {
				return true
			}
		default:
			return true
		}
	}
	if field, exists := value["encrypt_info"]; exists && field != nil {
		info, ok := field.(map[string]any)
		if !ok {
			return true
		}
		for key, item := range info {
			if (key == "encrypt" && item == false) || item == nil || item == "" {
				continue
			}
			return true
		}
	}
	return false
}

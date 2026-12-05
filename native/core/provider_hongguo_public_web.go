package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var errHongguoPublicMediaMissing = errors.New("官網播放器未提供可確認的公開影片資料或公開影片連結")

// Independently check the official website's explicit public episode scope.
// Never substitute another episode or request protected media.
func (d *Downloader) verifyHongguoPublicWebEpisode(ctx context.Context, seriesID, videoID string) (providerMedia, error) {
	return d.verifyHongguoPublicWebEpisodeNumber(ctx, seriesID, videoID, 0)
}

func (d *Downloader) verifyHongguoPublicWebEpisodeNumber(ctx context.Context, seriesID, videoID string, number int) (providerMedia, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return verifyHongguoPublicWebEpisodeWithReader(ctx, seriesID, videoID, number, d.fetchProviderText)
}

type hongguoPublicPageReader func(context.Context, string, string) (string, error)

func verifyHongguoPublicWebEpisodeWithReader(ctx context.Context, seriesID, videoID string, number int, read hongguoPublicPageReader) (providerMedia, error) {
	if err := ctx.Err(); err != nil {
		return providerMedia{}, err
	}
	body, err := read(ctx, hongguoBaseURL+"/detail?series_id="+url.QueryEscape(seriesID), hongguoBaseURL+"/")
	if contextErr := ctx.Err(); contextErr != nil {
		return providerMedia{}, contextErr
	}
	if err != nil {
		return providerMedia{}, err
	}
	path := "/player/"+url.PathEscape(seriesID)+"/"+url.PathEscape(videoID)
	identity := videoID
	if scopeErr := hongguoPublicWebEpisodeScopeError(body, seriesID, videoID); scopeErr != nil {
		// A separate, explicit numbered website link may identify a public
		// episode in the website's own namespace. Never decode its identifier.
		var ok bool
		path, identity, ok = hongguoPublicNumberedLink(body, seriesID, number)
		if !ok {
			return providerMedia{}, scopeErr
		}
	}
	if err := ctx.Err(); err != nil {
		return providerMedia{}, err
	}
	body, err = read(ctx, hongguoBaseURL+path, hongguoBaseURL+"/")
	if contextErr := ctx.Err(); contextErr != nil {
		return providerMedia{}, contextErr
	}
	if err != nil {
		return providerMedia{}, err
	}
	media, err := hongguoPublicWebMediaFromPage(body, seriesID, identity)
	if contextErr := ctx.Err(); contextErr != nil {
		return providerMedia{}, contextErr
	}
	return media, err
}

// Independent verification above is also used by the imported JS resolver.
// The legacy public adapter path retains its existing behavior.
func (d *Downloader) resolveHongguoPublicWebEpisode(ctx context.Context, seriesID, videoID string) (providerMedia, error) {
	ctx,cancel:=context.WithTimeout(ctx,8*time.Second)
	defer cancel()
	approved,err:=d.verifyHongguoPublicWebEpisode(ctx,seriesID,videoID)
	if err!=nil{return providerMedia{},err}
	script, version := d.hongguoBundledPublicModule()
	if script == "" {
		return approved, nil
	}
	// Only the already validated public media candidates reach the module.
	// An internal module failure may retain the same authorized native result,
	// never retry the network or change the requested episode.
	media, version, err := d.hongguoSelectedPublicModuleMedia(ctx, hongguoPlaybackRequest{seriesID: seriesID, videoID: videoID}, approved, script, version)
	if err != nil {
		if ctx.Err() != nil {
			return providerMedia{}, ctx.Err()
		}
		d.recordDiagnostic(diagnosticEvent{Level: "warn", Event: "hongguo.public_web_module", Source: sourceHongguo, Message: "內建 JS 模組處理失敗；保留原已驗證的公開影片"})
		return approved, nil
	}
	// Exercise the CatPaw play contract on the validated public result only.
	// Preserve all variants, referer and transport metadata. Failure does
	// not cause another network request or permit a new URL.
	if err := hongguoCatPawApprovedPlay(ctx, hongguoPlaybackRequest{seriesID:seriesID,videoID:videoID}, media, hongguoCatPawPublicV1); err != nil {
		if ctx.Err()!=nil {return providerMedia{},ctx.Err()}
		d.recordDiagnostic(diagnosticEvent{Level:"warn",Event:"hongguo.catpaw_play",Source:sourceHongguo,Message:"公開影片模組 play 檢查未通過；保留已驗證的原生影片"})
	} else {
		d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.catpaw_play",Source:sourceHongguo,Message:"已驗證公開影片；CatPaw play 回傳原始網址"})
	}
	d.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.public_web_module", Source: sourceHongguo, Message: "module=hongguo_public version=" + version + " result=validated"})
	return media, nil
}

func hongguoPublicWebEpisodeAllowed(body, seriesID, videoID string) bool {
	return hongguoPublicWebEpisodeScopeError(body, seriesID, videoID) == nil
}

// Distinguish unavailable page data from an explicit public-scope denial.
// Accept a complete catalog or a public-only list exactly matching its declared
// accessible count. Never infer access for an unlisted episode.
func hongguoPublicWebEpisodeScopeError(body, seriesID, videoID string) error {
	if hongguoExactID(seriesID) == "" || hongguoExactID(videoID) == "" {
		return errors.New("官網分集識別資料無效")
	}
	data := parseRouterData(body)
	if len(data) == 0 {
		return errors.New("官網詳情頁缺少可解析的 ROUTER_DATA；無法確認公開範圍")
	}
	page := routerLoaderMap(data, "detail_page", "detail_")
	if len(page) == 0 {
		return errors.New("官網詳情頁缺少 detail loader；無法確認公開範圍")
	}
	if success, ok := page["isSuccess"].(bool); !ok || !success {
		return errors.New("官網詳情未回報成功；無法確認公開範圍")
	}
	detail, _ := page["seriesDetail"].(map[string]any)
	if hongguoExactID(detail["series_id"]) != seriesID {
		return errors.New("官網詳情劇集識別不符；無法確認公開範圍")
	}
	vids := anyList(detail["vid_list"])
	count, countOK := hongguoPublicWebCount(detail["episode_cnt"])
	accessible, accessibleOK := hongguoPublicWebCount(detail["accessible_episode_cnt"])
	if !countOK || count < 1 {
		return fmt.Errorf("官網總集數缺失或無效（episode_cnt 類型=%T，vid_list 長度=%d）；無法確認公開範圍", detail["episode_cnt"], len(vids))
	}
	if !accessibleOK || accessible > count {
		return fmt.Errorf("官網公開集數缺失或無效（accessible_episode_cnt 類型=%T，episode_cnt=%d）；無法確認公開範圍", detail["accessible_episode_cnt"], count)
	}
	// The official detail page may list only the publicly accessible episodes.
	// Accept that shape only when every listed ID fits the explicit public count.
	// Arbitrary truncated lists remain ambiguous and must fail closed.
	if len(vids) != count && len(vids) != accessible {
		return fmt.Errorf("官網分集清單與總集數不一致（episode_cnt=%d，vid_list 長度=%d，accessible_episode_cnt=%d，公開集數有效=%t）；無法確認公開範圍", count, len(vids), accessible, accessibleOK)
	}
	seen := make(map[string]bool, len(vids))
	index := -1
	for i, raw := range vids {
		id := hongguoWebEpisodeIdentity(seriesID, raw)
		if id == "" {
			// Do not infer correspondence from episode position. Report only
			// shape information, never the original string, token or URL.
			return fmt.Errorf("官網第 %d 筆分集識別格式與 App 不相容（型別=%T，格式=%s）；未確認對應關係，無法確認公開範圍",i+1,raw,hongguoWebIdentityShape(raw))
		}
		if seen[id] {
			return fmt.Errorf("官網第 %d 筆分集識別重複；無法確認公開範圍",i+1)
		}
		seen[id] = true
		if id == videoID {
			index = i
		}
	}
	if index < 0 {
		return errors.New("官網分集清單未包含所選影片；無法確認公開範圍")
	}
	if index >= accessible {
		return errors.New("官網公開範圍不包含所選分集")
	}
	return nil
}

// The official site can express the same identity as a player route.
// Require the exact series ID and numeric video ID; no ordinal inference,
// token decoding, external host, query or fragment is accepted.
func hongguoWebEpisodeIdentity(seriesID string, raw any) string {
 if hongguoExactID(seriesID)=="" {return ""}
 if id:=hongguoWebChapterID(raw);id!=""{return id}
 value,ok:=raw.(string)
 if !ok{return ""}
 value=strings.TrimSpace(value)
 u,err:=url.Parse(value)
 if err!=nil || u.User!=nil || u.RawQuery!="" || u.ForceQuery || u.Fragment!="" || u.RawPath!="" || u.Opaque!="" {return ""}
 if u.IsAbs(){
  if u.Scheme!="https" || u.Host!="hongguoduanju.com"{return ""}
 } else if u.Host!="" || !strings.HasPrefix(value,"/player/"){return ""}
 prefix:="/player/"+seriesID+"/"
 if !strings.HasPrefix(u.Path,prefix){return ""}
 videoID:=strings.TrimPrefix(u.Path,prefix)
 if len(videoID)<10 || hongguoExactID(videoID)!=videoID {return ""}
 return videoID
}

func hongguoWebIdentityShape(raw any) string {
 value,ok:=raw.(string)
 if !ok{return "非字串"}
 value=strings.TrimSpace(value)
 digits:=0
 for _,c:=range value{if c>='0'&&c<='9'{digits++}}
 shape:="其他字串"
 switch {
 case value=="":shape="空字串"
 case digits==len(value):shape="純數字"
 case strings.HasPrefix(value,"https://")||strings.HasPrefix(value,"http://"):shape="完整網址"
 case strings.HasPrefix(value,"/"):shape="路徑"
 case strings.Contains(value,"_"):shape="底線分隔"
 case strings.Contains(value,"-"):shape="連字號分隔"
 case strings.Contains(value,":"):shape="冒號分隔"
 case strings.Contains(value,"/"):shape="斜線分隔"
 }
 return fmt.Sprintf("%s，長度=%d，數字數=%d",shape,len(value),digits)
}

// Accept only exact nonnegative integer counts from the decoded JSON or its
// decimal-string representation. Do not coerce missing, boolean or fractional fields.
func hongguoPublicWebCount(raw any) (int, bool) {
	var value string
	switch v := raw.(type) {
	case json.Number:
		value = string(v)
	case string:
		value = strings.TrimSpace(v)
	default:
		return 0, false
	}
	if value == "" {
		return 0, false
	}
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(value)
	return n, err == nil
}

func hongguoPublicWebMediaFromPage(body, seriesID, videoID string) (providerMedia, error) {
	page := routerLoaderMap(parseRouterData(body), "player_", "player_page")
	identity := hongguoExactID(page["vid"])
	if hongguoPublicOpaqueID(videoID) {
		if raw, ok := page["vid"].(string); ok && raw == videoID {
			identity = raw
		}
	}
	if identity != videoID || hongguoExactID(page["series_id"]) != seriesID {
		return providerMedia{}, errors.New("官網回傳的劇集或分集不符")
	}
	info, _ := page["video_player_info"].(map[string]any)
	if len(info) == 0 {
		// The official page may expose a normal public "open video" link
		// instead of the legacy embedded player object. Accept only that
		// exact visible same-origin link for the already verified episode.
		// Never create a URL, change its quality, or use a protected route.
		if page["video_player_info"] == nil {
			if media, ok := hongguoPublicVisibleMedia(body, page, videoID); ok {
				return media, nil
			}
		}
		return providerMedia{}, errHongguoPublicMediaMissing
	}
	for _, key := range []string{"spade_a", "encrypt_info", "drm", "license_url", "decryptionKey", "cenc", "preview", "is_preview"} {
		if _, exists := info[key]; exists {
			return providerMedia{}, errors.New("官網未提供可確認的完整未加密影片")
		}
	}
	width, _ := strconv.Atoi(mapString(info, "width", "vwidth"))
	height, _ := strconv.Atoi(mapString(info, "height", "vheight"))
	quality := hongguoMediaShortEdgeQuality(width, height, 0)
	if width < 0 || width > 16384 || height < 0 || height > 16384 {
		return providerMedia{}, errors.New("官網公開影片畫質資料無效")
	}
	seconds, _ := strconv.ParseFloat(mapString(info, "duration"), 64)
	var duration time.Duration
	if seconds > 0 && seconds <= 86400 {
		duration = time.Duration(seconds * float64(time.Second))
	}
	// Only consider explicit, unencrypted URLs in this already validated
	// public episode response. Do not synthesize a CDN URL or change tokens.
	var variants []providerMedia
	seen := make(map[string]bool)
	add := func(raw any) {
		address, ok := raw.(string)
		if !ok {
			return
		}
		address = strings.TrimSpace(address)
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" ||
			(u.Port() != "" && u.Port() != "443") ||
			!strings.HasSuffix(strings.ToLower(u.Hostname()), ".qznovelvod.com") ||
			!isProviderHTTPMediaURL(address) || seen[address] {
			return
		}
		seen[address] = true
		variants = append(variants, providerMedia{URL: address, Referer: hongguoBaseURL + "/", Quality: quality, Duration: duration, fullEpisodeUnverified: true})
	}
	add(info["main_url"])
	// The primary must still be a valid public URL before accepting backups.
	if len(variants) == 0 {
		return providerMedia{}, errors.New("官網未提供有效的公開影片網址")
	}
	for _, key := range []string{"backup_url", "backup_url_1", "backup_url_2"} {
		add(info[key])
	}
	for _, key := range []string{"backup_url_list", "backup_urls"} {
		for _, raw := range anyList(info[key]) {
			if len(variants) >= 8 {
				break
			}
			add(raw)
		}
	}
	selected := variants[0]
	selected.Variants = variants
	return selected, nil
}

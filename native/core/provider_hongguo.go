package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const hongguoBaseURL = "https://hongguoduanju.com"

const hongguoQuickAppBaseURL = "https://novelquickapp.com"
const hongguoQuickAppUserAgent = "Mozilla/5.0 (Linux; Android 16; 25053RT47C) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"
var hongguoQuickAppMainURLPattern = regexp.MustCompile("\"main_url\"\\s*:\\s*(\"(\\\\.|[^\"\\\\])*\")")

func (d *Downloader) fetchHongguoDramas(ctx context.Context) ([]Drama, error) {
	initialized := hongguoCatalogInitialized(d.hongguoCatalogSnapshot())
	dramas, appErr := d.fetchHongguoAppCatalog(ctx)
	if len(dramas) > 0 || appErr == nil && initialized {
		return dramas, appErr
	}
	if ctx.Err() != nil {
		return dramas, ctx.Err()
	}
	webDramas, webErr := d.fetchHongguoWebDramas(ctx)
	if len(webDramas) > 0 && webErr == nil {
		return webDramas, nil
	}
	return webDramas, errors.Join(appErr, webErr)
}

func (d *Downloader) fetchHongguoWebDramas(ctx context.Context) ([]Drama, error) {
	routes := hongguoWebCatalogRoutes
	type routeResult struct {
		dramas []Drama
		err    error
	}
	results := make(chan routeResult, len(routes))
	for _, route := range routes {
		route := route
		go func() {
			dramas, err := d.fetchHongguoRoute(ctx, route.path, route.name)
			results <- routeResult{dramas: dramas, err: err}
		}()
	}
	seen := map[string]bool{}
	var out []Drama
	var failures []error
	for range routes {
		result := <-results
		if result.err != nil {
			failures = append(failures, result.err)
		}
		for _, drama := range result.dramas {
			if drama.ID != "" && !seen[drama.ID] {
				seen[drama.ID] = true
				out = append(out, drama)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].DisplayTitle() < out[j].DisplayTitle() })
	return out, errors.Join(failures...)
}

func (d *Downloader) fetchHongguoRoute(ctx context.Context, route, category string) ([]Drama, error) {
	pages := d.cfg.MaxPagesPerSort
	if pages < 1 {
		pages = 1
	}
	var dramas []Drama
	seen := map[string]bool{}
	for page := 1; page <= pages; page++ {
		items, totalPages, err := d.fetchHongguoCategoryPage(ctx, route+"?page="+strconv.Itoa(page), category)
		if err != nil {
			return dramas, fmt.Errorf("%s: %w", category, err)
		}
		if totalPages > pages {
			pages = totalPages
			if pages > 500 {
				pages = 500
			}
		}
		reportLibraryProgress(ctx, sourceHongguo, items, nil, false)
		added := 0
		for _, drama := range items {
			if !seen[drama.ID] {
				seen[drama.ID] = true
				dramas = append(dramas, drama)
				added++
			}
		}
		if added == 0 || len(items) < 24 {
			break
		}
	}
	return dramas, nil
}

func (d *Downloader) fetchHongguoCategoryPage(ctx context.Context, route, category string) ([]Drama, int, error) {
	body, err := d.fetchProviderText(ctx, hongguoBaseURL+"/category/"+route, hongguoBaseURL+"/")
	if err != nil {
		return nil, 0, err
	}
	data := parseRouterData(body)
	page := routerLoaderMap(data, "category_page", "category_$")
	if len(page) == 0 || page["isSuccess"] == false {
		return nil, 0, errors.New("紅果分類資料無法使用，可能是頁面結構或存取權限已變更")
	}
	items := anyList(page["recommendList"])
	out := make([]Drama, 0, len(items))
	for _, item := range items {
		if dr := hongguoDramaFromAny(item, category); dr.ID != "" {
			out = append(out, dr)
		}
	}
	pages, _ := strconv.Atoi(mapString(nestedMap(page, "pagination"), "totalPages"))
	if len(out)>0 && d.bundledSourceModuleEnabled(sourceHongguo) {
		if reviewed, moduleErr := reconcileDownloadedCatPawCatalog(ctx, route, out); moduleErr == nil {
			d.recordDiagnostic(diagnosticEvent{Level:"info", Event:"hongguo.catpaw_public_catalog", Source:sourceHongguo, Message:"status=original_metadata_verified"})
			return reviewed,pages,nil
		} else if ctx.Err()!=nil {
			return nil,0,ctx.Err()
		}
		if reviewed, moduleErr := hongguoCatPawPublicPage(ctx,page,out); moduleErr==nil {
			out=reviewed
		} else if ctx.Err()!=nil {
			return nil,0,ctx.Err()
		}
	}
	return out, pages, nil
}

// Preserve exact decimal IDs without rounding JSON numbers or accepting objects.
func hongguoExactID(value any) string {
	var id string
	switch value := value.(type) {
	case string:
		id = strings.TrimSpace(value)
	case json.Number:
		id = string(value)
	default:
		return ""
	}
	if id == "0" || !hongguoNumericID.MatchString(id) {
		return ""
	}
	return id
}

func hongguoChapterVideoID(seriesID string, chapter Chapter) string {
	if hongguoExactID(seriesID) == "" {
		return ""
	}
	const scheme = "hongguo-cenc://"
	if strings.HasPrefix(chapter.VideoURL, scheme) {
		if id := hongguoExactID(strings.TrimPrefix(chapter.VideoURL, scheme)); id != "" {
			return id
		}
	}
	// Recover only an exact canonical chapter identity for the same series.
	// Never substitute an episode ordinal or an unrelated provider ID.
	prefix := providerChapterID(sourceHongguo, seriesID, "")
	if strings.HasPrefix(chapter.ID, prefix) {
		id := hongguoExactID(strings.TrimPrefix(chapter.ID, prefix))
		if id != "" && chapter.ID == providerChapterID(sourceHongguo, seriesID, id) {
			return id
		}
	}
	return ""
}

func hongguoChaptersValid(seriesID string, chapters []Chapter) bool {
	if len(chapters) == 0 {
		return false
	}
	seen := make(map[string]bool, len(chapters))
	for _, chapter := range chapters {
		id := hongguoChapterVideoID(seriesID, chapter)
		if id == "" || seen[id] || chapter.ID != providerChapterID(sourceHongguo, seriesID, id) {
			return false
		}
		seen[id] = true
	}
	return true
}

func hongguoWebChapterID(value any) string {
	if row, ok := value.(map[string]any); ok {
		for _, key := range []string{"vid", "vid_str", "video_id", "video_id_str"} {
			if id := hongguoExactID(row[key]); id != "" {
				return id
			}
		}
		return ""
	}
	return hongguoExactID(value)
}

func (d *Downloader) fetchHongguoChapters(ctx context.Context, sourceID string) (string, []Chapter, error) {
	sourceID = strings.TrimPrefix(strings.TrimSpace(sourceID), "hg-series-v1:")
	if hongguoExactID(sourceID) == "" {
		return "", nil, errors.New("紅果劇集 ID 無效")
	}
	// Bound the slow App API route separately. If it stalls, keep enough of
	// the overall detail deadline for the website fallback to respond.
	appCtx, cancelApp := context.WithTimeout(ctx, 12*time.Second)
	entry, appErr := d.hongguoAppDetail(appCtx, sourceID)
	cancelApp()
	if appErr == nil {
		if hongguoChaptersValid(sourceID, entry.Chapters) {
			return entry.Drama.DisplayTitle(), append([]Chapter(nil), entry.Chapters...), nil
		}
		appErr = errors.New("紅果 App 分集識別資料無效")
	}
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	// The public SDK's typed episode list avoids the legacy web parser's
	// ambiguous IDs. Keep App detail metadata when available, and keep the
	// website fallback for ordinary metadata compatibility failures.
	sdkCtx, cancelSDK := context.WithTimeout(ctx, 10*time.Second)
	chapters, sdkErr := d.fetchHongguoSDKEpisodes(sdkCtx, sourceID)
	cancelSDK()
	if sdkErr == nil {
		title := entry.Drama.DisplayTitle()
		if script,ok:=ctx.Value(manifestRankingScriptKey{}).(string);ok {
			jsErr:=manifestSDKDetailCheck(ctx,script,sourceID,title,chapters)
			if ctx.Err()!=nil{return "",nil,ctx.Err()}
			if jsErr==nil {
				d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_detail",Source:sourceHongguo,Message:"backend=manifest_v1 sdk_snapshot=validated"})
			}else{
				d.recordDiagnostic(diagnosticEvent{Level:"warn",Event:"hongguo.manifest_detail",Source:sourceHongguo,Message:"backend=native fallback=sdk_snapshot_parser_failed"})
			}
		}
		return title, chapters, nil
	}
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	title, chapters, webErr := d.fetchHongguoWebChapters(ctx, sourceID)
	if webErr == nil {
		return title, chapters, nil
	}
	return "", nil, fmt.Errorf("App 詳情失敗：%v；SDK 分集失敗：%v；網頁詳情失敗：%w", publicError(appErr), publicError(sdkErr), webErr)
}

func (d *Downloader) fetchHongguoWebChapters(ctx context.Context, sourceID string) (string, []Chapter, error) {
	body, err := d.fetchProviderText(ctx, hongguoBaseURL+"/detail?series_id="+url.QueryEscape(sourceID), hongguoBaseURL+"/")
	if err != nil {
		return "", nil, err
	}
	data := parseRouterData(body)
	page := routerLoaderMap(data, "detail_page", "detail_")
	detail, _ := page["seriesDetail"].(map[string]any)
	if len(detail) == 0 {
		return "", nil, fmt.Errorf("hongguo detail is empty")
	}
	title := firstNonEmpty(mapString(detail, "series_name", "series_title", "name"), sourceID)
	vids := anyList(detail["vid_list"])
	chapters := make([]Chapter, 0, len(vids))
	seen := make(map[string]bool, len(vids))
	for i, v := range vids {
		vid := hongguoWebEpisodeIdentity(sourceID, v)
		if vid == "" || seen[vid] {
			return title, nil, fmt.Errorf("紅果網頁第 %d 集影片 ID 無效或重複", i+1)
		}
		seen[vid] = true
		idx := i + 1
		chapters = append(chapters, Chapter{ID: providerChapterID(sourceHongguo, sourceID, vid), Source: sourceHongguo, Title: fmt.Sprintf("第%d集", idx), VideoURL: "hongguo-cenc://" + vid, CurrentEpisode: rawEpisode(idx)})
	}
	if len(chapters) == 0 {
		return title, nil, errors.New("紅果詳情未回傳分集影片 ID")
	}
	return title, chapters, nil
}

var hongguoRouterDataMarker = regexp.MustCompile(`(?s)(?:window\.)?_ROUTER_DATA\s*=\s*`)
var hongguoNextDataScript = regexp.MustCompile(`(?is)<script\b[^>]*\bid\s*=\s*["']__NEXT_DATA__["'][^>]*>(.*?)</script\s*>`)

func parseRouterData(raw string) map[string]any {
	if idx := hongguoRouterDataMarker.FindStringIndex(raw); idx != nil {
		// Preserve the primary response's meaning; never replace an
		// explicitly supplied but invalid router object with another one.
		return decodeHongguoRouterObject(raw[idx[1]:])
	}
	// Some public pages embed data as JSON rather than a JS assignment.
	// Accept only the same root loaderData contract. Access and episode
	// checks remain the responsibility of the existing callers.
	if matches := hongguoNextDataScript.FindAllStringSubmatch(raw, 2); len(matches) == 1 {
		data := decodeHongguoRouterObject(matches[0][1])
		if loader, ok := data["loaderData"].(map[string]any); ok && len(loader) > 0 {
			return data
		}
	}
	return nil
}

func decodeHongguoRouterObject(raw string) map[string]any {
	var data map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		return nil
	}
	return data
}

func (d *Downloader) resolveHongguoQuickAppMedia(ctx context.Context, seriesID, videoID string) (providerMedia, error) {
	if !hongguoNumericID.MatchString(seriesID) || !hongguoNumericID.MatchString(videoID) {
		return providerMedia{}, errors.New("紅果快捷網頁劇集 ID 無效")
	}
	ctx = context.WithValue(ctx, providerTextUserAgentKey{}, hongguoQuickAppUserAgent)
	pageURL := hongguoQuickAppBaseURL + "/player/" + url.PathEscape(seriesID) + "/" + url.PathEscape(videoID)
	requestCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	body, err := d.fetchProviderText(requestCtx, pageURL, hongguoQuickAppBaseURL+"/")
	if err != nil {
		return providerMedia{}, err
	}
	return hongguoQuickAppMediaFromPage(body)
}

func hongguoQuickAppMediaFromPage(body string) (providerMedia, error) {
	body = html.UnescapeString(body)
	index := strings.Index(body, "video_player_info")
	if index < 0 {
		return providerMedia{}, errors.New("紅果快捷網頁未提供 video_player_info")
	}
	end := min(len(body), index+8192)
	match := hongguoQuickAppMainURLPattern.FindStringSubmatch(body[index:end])
	if len(match) < 2 {
		return providerMedia{}, errors.New("紅果快捷網頁未提供公開播放網址")
	}
	var address string
	if err := json.Unmarshal([]byte(match[1]), &address); err != nil {
		return providerMedia{}, errors.New("紅果快捷網頁播放網址格式異常")
	}
	address = strings.TrimSpace(address)
	parsed, err := url.Parse(address)
	if err != nil || !isProviderHTTPMediaURL(address) || parsed.User != nil {
		return providerMedia{}, errors.New("紅果快捷網頁未提供有效的公開播放網址")
	}
	return providerMedia{URL: address, Referer: hongguoQuickAppBaseURL + "/"}, nil
}

func (d *Downloader) resolveHongguoWebMedia(ctx context.Context, seriesID, videoID string) (providerMedia, error) {
	pageURL := hongguoBaseURL + "/player/" + url.PathEscape(seriesID) + "/" + url.PathEscape(videoID)
	body, err := d.fetchProviderText(ctx, pageURL, hongguoBaseURL+"/")
	if err != nil {
		return providerMedia{}, err
	}
	page := routerLoaderMap(parseRouterData(body), "player_", "player_page")
	if mapString(page, "vid") != videoID || mapString(page, "series_id") != seriesID {
		return providerMedia{}, fmt.Errorf("红果未返回所请求的剧集，可能仅允许网页试看；请在站点确认该集的访问权限")
	}
	info, _ := page["video_player_info"].(map[string]any)
	addresses := hongguoMediaAddresses(info)
	if len(addresses) == 0 {
		return providerMedia{}, fmt.Errorf("紅果此集未提供公開播放網址，可能需要登入或 App 授權；不會將試看集當成該集下載")
	}
	duration, _ := strconv.ParseFloat(mapString(info, "duration"), 64)
	media := providerMedia{URL: addresses[0], Referer: d.providerBaseURL(sourceHongguo) + "/", Duration: time.Duration(duration * float64(time.Second))}
	for _, address := range addresses {
		variant := media
		variant.URL, variant.Variants = address, nil
		media.Variants = append(media.Variants, variant)
	}
	return media, nil
}

func hongguoDramaFromAny(v any, category string) Drama {
	m, ok := v.(map[string]any)
	if !ok {
		return Drama{}
	}
	vd, _ := m["video_data"].(map[string]any)
	if len(vd) == 0 {
		vd = m
	}
	sourceID := firstNonEmpty(mapString(vd, "series_id_str", "series_id"), mapString(m, "series_id_str", "series_id"), mapString(vd, "keyword"), mapString(m, "keyword"))
	if !hongguoNumericID.MatchString(sourceID) {
		return Drama{}
	}
	title := firstNonEmpty(mapString(vd, "series_title", "series_name", "title"), mapString(m, "series_name", "name"), sourceID)
	coverCandidates := append(providerCoverAddresses(vd, hongguoBaseURL+"/"), providerCoverAddresses(m, hongguoBaseURL+"/")...)
	coverCandidates = nativeUniqueCoverAddresses(coverCandidates...)
	cover := firstNonEmpty(coverCandidates...)
	intro := firstNonEmpty(mapString(vd, "series_intro", "video_desc"), mapString(m, "series_intro"))
	count := firstNonEmpty(mapString(vd, "episode_cnt"), mapString(m, "episode_cnt"))
	remark := firstNonEmpty(mapString(vd, "episode_right_text"), mapString(m, "episode_right_text"))
	releaseStatus := releaseStatusFromRemark(remark)
	if mapString(vd, "series_status") == "1" {
		releaseStatus = "finished"
	} else if mapString(vd, "series_status") == "0" {
		releaseStatus = "ongoing"
	}
	if remark == "" && count != "" {
		remark = "共" + count + "集"
	}
	tags := mapStringSlice(vd, "tags")
	for _, value := range anyList(vd["category_list"]) {
		item, _ := value.(map[string]any)
		if name := mapString(item, "name"); name != "" && !slices.Contains(tags, name) {
			tags = append(tags, name)
		}
	}
	var categories []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(mapString(vd, "category_schema")), &categories) == nil {
		for _, item := range categories {
			if item.Name != "" && !slices.Contains(tags, item.Name) {
				tags = append(tags, item.Name)
			}
		}
	}
	genre := mapString(vd, "category_name", "categoryName", "category")
	if genre == "" && len(tags) > 0 {
		genre = tags[0]
	}
	return Drama{ID: providerDramaID(sourceHongguo, sourceID), Source: sourceHongguo, SourceID: sourceID, Title: title, Name: title, Desc: intro, Intro: intro, Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates), CategoryName: firstNonEmpty(genre, category), ChannelName: "红果", Remark: remark, TotalEpisode: count, EpisodeCount: count, Tags: tags, ReleaseStatus: releaseStatus, Score: mapString(vd, "score"), Views: mapString(vd, "series_play_cnt", "play_cnt"), Heat: hongguoHeat(vd), OnlineDate: hongguoOnlineDate(vd, time.Now())}
}

func nestedMap(v any, keys ...string) map[string]any {
	cur, _ := v.(map[string]any)
	for _, key := range keys {
		if cur == nil {
			return nil
		}
		cur, _ = cur[key].(map[string]any)
	}
	return cur
}

func routerLoaderMap(data map[string]any, names ...string) map[string]any {
	loader, _ := data["loaderData"].(map[string]any)
	for _, name := range names {
		if page, _ := loader[name].(map[string]any); len(page) > 0 {
			return page
		}
	}
	for key, value := range loader {
		for _, name := range names {
			if strings.TrimSuffix(name, "$") != "" && strings.HasPrefix(key, strings.TrimSuffix(name, "$")) {
				if page, _ := value.(map[string]any); len(page) > 0 {
					return page
				}
			}
		}
	}
	return nil
}

func anyList(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case map[string]any:
		for _, key := range []string{"list", "items", "data"} {
			if out := anyList(x[key]); len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

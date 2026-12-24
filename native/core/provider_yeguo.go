package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

var yeguoFilterFields = []string{"theme", "setting", "background", "time", "recommend"}

func validYeguoCategory(category string) bool {
	field, value, valid := strings.Cut(category, ":")
	if !valid || !webProviderNumericID.MatchString(value) {
		return false
	}
	for _, known := range yeguoFilterFields {
		if field == known {
			return true
		}
	}
	return false
}

func yeguoFlag(value any) (bool, bool) {
	if flag, valid := value.(bool); valid {
		return flag, true
	}
	switch nativeText(value) {
	case "0", "false":
		return false, true
	case "1", "true":
		return true, true
	}
	return false, false
}

func firstPresent(values map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := values[key]; ok && value != nil && nativeText(value) != "" {
			return value
		}
	}
	return nil
}

// yeguoFilterGroupNames are provisional display names for the
// site's video_filter dimensions, used only when the payload
// carries no group title of its own.
var yeguoFilterGroupNames = map[string]string{
	"theme": "主題", "setting": "設定", "background": "背景",
	"time": "時間", "recommend": "推薦",
}

// fetchYeguoFilterGroups returns the site's video_filter
// dimensions as 排序與篩選 groups (Chen 2026-12-22). They used to
// be flattened into one chip row with the group names lost.
func (d *Downloader) fetchYeguoFilterGroups(ctx context.Context) ([]catalogFilterGroup, error) {
	data, err := d.yeguoClient().call(ctx, "/api/home/contentOptions", nil)
	if err != nil {
		return nil, err
	}
	filters, valid := data["video_filter"].(map[string]any)
	if !valid {
		return nil, errors.New("野果分類資料格式無效")
	}
	var groups []catalogFilterGroup
	for _, field := range yeguoFilterFields {
		filter, _ := filters[field].(map[string]any)
		options, _ := filter["list"].([]any)
		group := catalogFilterGroup{
			ID:      field,
			Name:    firstNonEmpty(mapString(filter, "title", "name", "label"), yeguoFilterGroupNames[field]),
			Options: []catalogFilterOption{{ID: "", Name: "全部"}},
		}
		// One invalid/duplicate option must not kill the whole
		// panel (audit 2026-12-24): skip it and keep the rest.
		// The 300 cap likewise truncates instead of failing.
		seen := map[string]bool{}
		for _, option := range options {
			if len(group.Options) > 300 {
				break
			}
			row, _ := option.(map[string]any)
			value, name := mapString(row, "value"), mapString(row, "name")
			if value == "0" || !validYeguoCategory(field+":"+value) ||
				name == "" || len([]rune(name)) > 48 || seen[value] {
				continue
			}
			seen[value] = true
			group.Options = append(group.Options, catalogFilterOption{ID: value, Name: name})
		}
		if len(group.Options) > 1 {
			groups = append(groups, group)
		}
	}
	if len(groups) == 0 {
		return nil, errors.New("野果暂未返回分类")
	}
	return groups, nil
}

func yeguoDramaFromMap(row map[string]any, site string) (Drama, error) {
	id, title := mapString(row, "video_id", "id"), mapString(row, "title")
	if !webProviderNumericID.MatchString(id) || title == "" {
		return Drama{}, errors.New("野果剧集资料不完整")
	}
	episodes := 0
	for _, key := range []string{"episode_count", "episodes", "total_serial"} {
		if count, valid := webProviderInteger(row[key], 100000); valid {
			episodes = max(episodes, count)
		}
	}
	status := ""
	switch mapString(row, "serialize_status") {
	case "1":
		status = "ongoing"
	case "2":
		status = "finished"
	}
	var tags []string
	seenTags := map[string]bool{}
	if values, valid := row["tags"].([]any); valid {
		for _, value := range values {
			if tag, valid := value.(string); valid && len(tags) < 32 {
				tag = strings.TrimSpace(tag)
				if tag != "" && len([]rune(tag)) <= 48 && !seenTags[tag] {
					seenTags[tag] = true
					tags = append(tags, tag)
				}
			}
		}
	}
	coverCandidates := providerCoverAddresses(row, site+"/")
	cover := firstNonEmpty(coverCandidates...)
	description := truncate(mapString(row, "description"), 12000)
	// actor_list shape was not confirmable from the build
	// network (audit 2026-12-24); parse only the two shapes
	// every other provider evidences — a name string list or
	// objects carrying name/title/label — and drop numeric
	// entries so an id list can never render as actor names.
	if actors := yeguoActorNames(row["actor_list"]); len(actors) > 0 {
		if tag := siteCastTag(actors); tag != "" {
			tags = append(tags, tag)
		}
	}
	drama := Drama{ID: providerDramaID(sourceYeguo, id), Source: sourceYeguo, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512), Desc: description, Intro: description,
		Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates),
		EpisodeCount: episodes, TotalEpisode: episodes,
		CategoryName: "短剧", ChannelName: "野果", Views: normalizeViews(mapString(row, "play_count", "play_count_text")),
		Tags: tags, ReleaseStatus: status, OnlineDate: providerReleaseDate(mapString(row, "published_at", "created_at"))}
	if vip, known := yeguoFlag(row["is_vip"]); known {
		drama.VIP = &vip
	}
	// Paid marker follows the existing convention （黃豆/4K:
	// paid content carries the VIP flag and gold label);
	// content_access_type=coin is the site's coin-paid access.
	// The badge slot stays for cover_badge so the episode
	// count is not displaced by a paid label.
	if strings.EqualFold(mapString(row, "content_access_type"), "coin") {
		vip := true
		drama.VIP = &vip
	}
	// cover_badge priority: completed （完結） outranks new
	// （新劇） — a finished series is the stronger signal, and
	// the badge replaces the episode-count text either way.
	switch strings.ToLower(mapString(row, "cover_badge")) {
	case "completed", "complete", "finished":
		drama.Badge = "完結"
		if drama.ReleaseStatus == "" {
			drama.ReleaseStatus = "finished"
		}
	case "new":
		drama.Badge = "新劇"
	}
	return drama, nil
}

func yeguoActorNames(value any) []string {
	var names []string
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] || len(names) >= 24 {
			return
		}
		if _, err := strconv.Atoi(name); err == nil {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	switch value := value.(type) {
	case string:
		for _, name := range splitSiteCastNames(value) {
			add(name)
		}
	case []any:
		for _, entry := range value {
			switch entry := entry.(type) {
			case string:
				add(entry)
			case map[string]any:
				add(mapString(entry, "name", "title", "label"))
			}
		}
	}
	return names
}

func (d *Downloader) fetchYeguoCatalogPage(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	return d.fetchYeguoCatalogPageFiltered(ctx, page, category, query, nil)
}

// fetchYeguoCatalogPageFiltered sends every selected panel
// dimension to exploreList; dimensions combine on the site API.
// A legacy chip category (field:value) still applies when the
// panel has no selection for that field.
func (d *Downloader) fetchYeguoCatalogPageFiltered(ctx context.Context, page int, category, query string, filters map[string]string) ([]Drama, bool, error) {
	if page < 1 || page > 1000000 || len(query) > 1024 || category != "" && !validYeguoCategory(category) {
		return nil, false, errors.New("野果目錄查詢參數無效")
	}
	route := "/api/theater/exploreList"
	values := url.Values{"page": {strconv.Itoa(page)}, "limit": {"20"}}
	if query != "" {
		route = "/api/search/result"
		values.Set("keyword", query)
		values.Set("tab", "video")
	} else {
		if category != "" {
			field, value, _ := strings.Cut(category, ":")
			values.Set(field, value)
		}
		for field, value := range filters {
			if value != "" && validYeguoCategory(field+":"+value) {
				values.Set(field, value)
			}
		}
	}
	data, err := d.yeguoClient().call(ctx, route, values)
	if err != nil {
		return nil, false, err
	}
	rows, valid := data["list"].([]any)
	if !valid || len(rows) > 500 {
		return nil, false, errors.New("野果目錄格式無效")
	}
	if actualPage, pageValid := webProviderInteger(firstPresent(data, "page", "page_num", "pageNum", "current_page", "currentPage"), 1000000); pageValid && actualPage != page {
		return nil, false, errors.New("野果分頁資訊無效，請重試")
	}
	limit, limitValid := webProviderInteger(firstPresent(data, "limit", "page_size", "pageSize", "per_page", "perPage"), 500)
	if !limitValid || limit < 1 || limit < len(rows) {
		limit = len(rows)
	}
	total, totalValid := webProviderInteger(firstPresent(data, "total", "total_count", "totalCount"), 100000000)
	if totalValid && total < len(rows) {
		totalValid = false
	}
	hasMore := limit > 0 && len(rows) >= limit
	if totalValid && limit > 0 {
		hasMore = page < (total+limit-1)/limit
	}
	if data["has_more"] != nil {
		more, valid := yeguoFlag(data["has_more"])
		if !valid {
			return nil, false, errors.New("野果分頁資訊無效，請重試")
		}
		hasMore = more
	}
	if hasMore && len(rows) == 0 {
		return nil, false, errors.New("野果未提供預期的目錄頁，請重試")
	}
	items := make([]Drama, 0, len(rows))
	seen := map[string]bool{}
	for _, value := range rows {
		row, _ := value.(map[string]any)
		drama, err := yeguoDramaFromMap(row, d.yeguoClient().siteURL())
		if err != nil {
			return nil, false, err
		}
		if seen[drama.ID] {
			return nil, false, errors.New("野果目錄包含重複集數")
		}
		seen[drama.ID] = true
		items = append(items, drama)
	}
	return items, hasMore, nil
}

func yeguoEpisodePage(site, id string, episode int) string {
	address := site + "/drama/video/" + id + "/"
	if episode > 1 {
		address += "ep-" + strconv.Itoa(episode) + "/"
	}
	return address
}

func (d *Downloader) fetchYeguoDetail(ctx context.Context, sourceID string) (Drama, []Chapter, error) {
	if !webProviderNumericID.MatchString(sourceID) {
		return Drama{}, nil, errors.New("野果劇集 ID 無效")
	}
	row, err := d.yeguoClient().call(ctx, "/api/playlet/detail", url.Values{
		"video_id": {sourceID}, "id": {sourceID}, "episode_id": {"0"}, "related_limit": {"0"},
	})
	if err != nil {
		return Drama{}, nil, err
	}
	site := d.yeguoClient().siteURL()
	drama, err := yeguoDramaFromMap(row, site)
	if err != nil {
		return Drama{}, nil, err
	}
	if drama.SourceID != sourceID {
		return Drama{}, nil, errors.New("野果详情与请求剧集不符")
	}
	episodes, valid := row["episodes"].([]any)
	if !valid || len(episodes) > 10000 {
		return Drama{}, nil, errors.New("野果分集目錄格式無效")
	}
	chapters := make([]Chapter, 0, len(episodes))
	seenIDs, seenNumbers := map[string]bool{}, map[int]bool{}
	for _, value := range episodes {
		episode, _ := value.(map[string]any)
		if advertisement, _ := yeguoFlag(episode["is_adv"]); advertisement {
			continue
		}
		id := mapString(episode, "id")
		number, valid := webProviderInteger(episode["sort"], 100000)
		if !webProviderNumericID.MatchString(id) || !valid || number < 1 || seenIDs[id] || seenNumbers[number] {
			return Drama{}, nil, errors.New("野果集數編號無效或重複，請重新整理詳情")
		}
		seenIDs[id], seenNumbers[number] = true, true
		title := firstNonEmpty(mapString(episode, "title"), fmt.Sprintf("第 %d 集", number))
		chapters = append(chapters, Chapter{ID: providerChapterID(sourceYeguo, sourceID, id), Source: sourceYeguo,
			Title: truncate(title, 256), CurrentEpisode: rawEpisode(number), VideoURL: "yeguo-play://" + id,
			PageURL: yeguoEpisodePage(site, sourceID, number), Referer: site + "/"})
	}
	sort.SliceStable(chapters, func(i, j int) bool {
		left, _ := strconv.Atoi(chapters[i].EpisodeString(i + 1))
		right, _ := strconv.Atoi(chapters[j].EpisodeString(j + 1))
		return left < right
	})
	return drama, chapters, nil
}

func yeguoMediaQuality(resolution string) int {
	parts := strings.Split(strings.ToLower(resolution), "x")
	if len(parts) != 2 {
		return 0
	}
	width, widthValid := webProviderInteger(parts[0], 16384)
	height, heightValid := webProviderInteger(parts[1], 16384)
	if !widthValid || !heightValid || width < 1 || height < 1 {
		return 0
	}
	return min(width, height)
}

func (d *Downloader) resolveYeguoMedia(ctx context.Context, task Task) (providerMedia, error) {
	source, sourceID, valid := splitProviderDramaID(task.DramaID)
	prefix := providerChapterID(sourceYeguo, sourceID, "")
	if !valid || source != sourceYeguo || !webProviderNumericID.MatchString(sourceID) || !strings.HasPrefix(task.Chapter.ID, prefix) {
		return providerMedia{}, errors.New("野果播放集數資訊無效，請重新整理詳情")
	}
	episodeID := strings.TrimPrefix(task.Chapter.ID, prefix)
	if !webProviderNumericID.MatchString(episodeID) {
		return providerMedia{}, errors.New("野果播放集數 ID 無效")
	}
	row, err := d.yeguoClient().call(ctx, "/api/playlet/play", url.Values{
		"playlet_id": {sourceID}, "video_id": {sourceID}, "episode_id": {episodeID},
	})
	if err != nil {
		return providerMedia{}, err
	}
	if mapString(row, "playlet_id") != sourceID || mapString(row, "id") != episodeID {
		return providerMedia{}, errors.New("野果回傳的播放網址與要求的集數不符")
	}
	if advertisement, _ := yeguoFlag(row["is_adv"]); advertisement {
		return providerMedia{}, errors.New("野果未返回该集正片，请重试")
	}
	number, valid := webProviderInteger(row["episode_sort"], 100000)
	if !valid || number < 1 {
		return providerMedia{}, errors.New("野果播放集數編號無效")
	}
	referer := yeguoEpisodePage(d.yeguoClient().siteURL(), sourceID, number)
	quality := yeguoMediaQuality(mapString(row, "resolution"))
	var options []providerMedia
	seen := map[string]bool{}
	for _, field := range []string{"video_url", "video_url_h265"} {
		raw := mapString(row, field)
		if raw == "" {
			continue
		}
		address := resolveProviderURL(referer, raw)
		if !isProviderHTTPMediaURL(address) || seen[address] {
			continue
		}
		seen[address] = true
		media := providerMedia{URL: address, Referer: referer, Quality: quality}
		if duration, err := strconv.ParseFloat(mapString(row, "episode_duration"), 64); err == nil && duration > 0 && duration <= 604800 {
			media.Duration = time.Duration(duration * float64(time.Second))
		}
		options = append(options, media)
	}
	if len(options) == 0 {
		return providerMedia{}, errors.New("野果未提供此集播放網址，請重試或確認片源權限")
	}
	media := options[0]
	media.Variants = options
	return d.prepareWebProviderMedia(ctx, media, sourceYeguo, "野果")
}

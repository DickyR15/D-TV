package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const huangjuNewestCategory = "@new"

func validHuangjuID(value string) bool {
	return value != "" && len(value) <= 450 && strings.TrimSpace(value) == value && value != "." && value != ".." &&
		!strings.ContainsAny(value, "/\\:?#%|\"<>") && strings.IndexFunc(value, unicode.IsControl) < 0
}

func huangjuInteger(value any, maximum int) (int, bool) {
	text := nativeText(value)
	number, err := strconv.Atoi(text)
	return number, err == nil && number >= 0 && number <= maximum
}

func huangjuCategoryNames(row map[string]any) []string {
	var names []string
	seen := map[string]bool{}
	add := func(value any) {
		name := ""
		switch value := value.(type) {
		case map[string]any:
			name, _ = value["name"].(string)
		case string:
			name = value
		}
		name = strings.TrimSpace(name)
		if name != "" && len([]rune(name)) <= 48 && !seen[name] && len(names) < 24 {
			seen[name] = true
			names = append(names, name)
		}
	}
	add(row["category"])
	if entries, ok := row["categories"].([]any); ok {
		for _, entry := range entries {
			add(entry)
		}
	}
	return names
}

func huangjuDramaFromMap(row map[string]any, site, sourceID string) (Drama, error) {
	id := mapString(row, "id")
	slug := mapString(row, "slug")
	title, _ := row["title"].(string)
	if !validHuangjuID(id) || strings.TrimSpace(title) == "" {
		return Drama{}, errors.New("劇果回傳的劇集資訊不完整")
	}
	if sourceID == "" {
		if !validHuangjuID(slug) {
			return Drama{}, errors.New("劇果回傳的劇集網址無效")
		}
		sourceID = slug + "-" + id
	}
	if !validHuangjuID(sourceID) || !strings.HasSuffix(sourceID, "-"+id) {
		return Drama{}, errors.New("劇果詳情與要求的劇集不符")
	}
	episodes := 0
	if row["totalEpisodes"] != nil {
		var valid bool
		episodes, valid = huangjuInteger(row["totalEpisodes"], 100000)
		if !valid {
			return Drama{}, errors.New("劇果集數格式無效")
		}
	}
	categories := huangjuCategoryNames(row)
	category := "短剧"
	if len(categories) > 0 {
		category = categories[0]
	}
	tags := append([]string{}, categories...)
	if region := mapString(row, "region"); region != "" {
		tags = append(tags, truncate(region, 48))
	}
	if year, valid := huangjuInteger(row["year"], 9999); valid && year >= 1000 {
		tags = append(tags, strconv.Itoa(year)+"年")
	}
	score := mapString(row, "score")
	if value, err := strconv.ParseFloat(score, 64); err == nil && value > 0 && value <= 10 && !math.IsNaN(value) && !math.IsInf(value, 0) {
		tags = append(tags, "评分 "+score)
	} else {
		score = ""
	}
	status := mapString(row, "status")
	if status == "completed" {
		status = "finished"
	}
	if status != "finished" && status != "ongoing" {
		status = ""
	}
	description, _ := row["description"].(string)
	coverCandidates := providerCoverAddresses(row, site+"/")
	cover := firstNonEmpty(coverCandidates...)
	drama := Drama{
		ID: providerDramaID(sourceHuangju, sourceID), Source: sourceHuangju, SourceID: sourceID,
		Title: truncate(title, 256), Name: truncate(title, 256), Desc: truncate(description, 12000), Intro: truncate(description, 12000),
		Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates),
		TotalEpisode: episodes, EpisodeCount: episodes,
		Category: category, ChannelName: "剧果", Tags: tags, ReleaseStatus: status, Score: score,
		OnlineDate: providerReleaseDate(mapString(row, "publishedAt")),
	}
	if duration, valid := huangjuInteger(row["durationSec"], 604800); valid && duration > 0 {
		drama.Duration = duration
	}
	return drama, nil
}

// fetchHuangjuCategoryOptions returns the site's /categories
// as 排序與篩選 類型 options (audit 2026-12-24: 442 rows live,
// over the old 300 chip cap, so the whole menu failed). Chips
// stay 全部 only — the site's 劇場推薦/最新/熱門 are sorts and
// already live in the panel. Rows with dramaCount=0 (242 of
// 442 live), invalid shape, or a duplicate name/slug are
// skipped, never whole-batch fatal; the rest sort by
// dramaCount descending and the panel collapses the long list.
func (d *Downloader) fetchHuangjuCategoryOptions(ctx context.Context) ([]catalogFilterOption, error) {
	response, err := d.huangjuClient().get(ctx, "/categories", nil, 4<<20)
	if err != nil {
		return nil, err
	}
	rows, valid := huangjuPayload(response.value).([]any)
	if !valid || len(rows) > 1000 {
		return nil, errors.New("劇果分類資料格式無效")
	}
	return huangjuCategoryOptions(rows), nil
}

func huangjuCategoryOptions(rows []any) []catalogFilterOption {
	type entry struct {
		option catalogFilterOption
		count  int
	}
	var entries []entry
	seenIDs, seenNames := map[string]bool{}, map[string]bool{}
	for _, value := range rows {
		row, _ := value.(map[string]any)
		id, name := mapString(row, "slug"), mapString(row, "name")
		count, countValid := huangjuInteger(row["dramaCount"], 100000000)
		if id == "hot" || id == "new" || !countValid || count == 0 ||
			!validNativeCategory(sourceHuangju, id) || id == "" ||
			strings.ContainsAny(id, " \t") ||
			name == "" || len([]rune(name)) > 48 ||
			seenIDs[id] || seenNames[name] {
			continue
		}
		seenIDs[id], seenNames[name] = true, true
		entries = append(entries, entry{catalogFilterOption{ID: id, Name: name}, count})
		}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].count > entries[j].count })
	options := make([]catalogFilterOption, 0, len(entries))
	for _, entry := range entries {
		options = append(options, entry.option)
	}
	return options
}

func (d *Downloader) fetchHuangjuCatalogPage(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	return d.fetchHuangjuCatalogPageFiltered(ctx, page, category, query, nil)
}

// fetchHuangjuCatalogPageFiltered applies the panel 排序 selection
// (hot default / new) alongside any chip category.
func (d *Downloader) fetchHuangjuCatalogPageFiltered(ctx context.Context, page int, category, query string, filters map[string]string) ([]Drama, bool, error) {
	if page < 1 || page > 1000000 || len(query) > 1024 || !validNativeCategory(sourceHuangju, category) {
		return nil, false, errors.New("劇果目錄查詢參數無效")
	}
	values := url.Values{"page": {strconv.Itoa(page)}}
	if query != "" {
		values.Set("q", query)
		} else {
		// Panel 類型 selection wins; a legacy chip category
		// (older build's slug chip) still applies when the
		// panel has none. Category and sort combine on the
		// site API (category+sort route).
		selected := strings.TrimSpace(filters["category"])
		if selected == "" && category != "" && category != huangjuNewestCategory {
			selected = category
		}
		if selected != "" {
			if !validHuangjuID(selected) || strings.HasPrefix(selected, "@") {
				return nil, false, errors.New("劇果目錄查詢參數無效")
		}
			values.Set("category", selected)
		}
		if filters["sort"] == "new" || category == huangjuNewestCategory {
			values.Set("sort", "new")
		} else {
			values.Set("sort", "hot")
		}
	}
	response, err := d.huangjuClient().get(ctx, "/dramas", values, 4<<20)
	if err != nil {
		return nil, false, err
	}
	row, _ := huangjuPayload(response.value).(map[string]any)
	rows, valid := row["items"].([]any)
	if !valid || len(rows) > 500 {
		return nil, false, errors.New("劇果目錄資料格式無效")
	}
	pageSize := 20
	if row["pageSize"] != nil {
		pageSize, valid = huangjuInteger(row["pageSize"], 500)
		if !valid || pageSize < 1 {
			return nil, false, errors.New("劇果分頁資料格式無效")
		}
	}
	if row["page"] != nil {
		actualPage, valid := huangjuInteger(row["page"], 1000000)
		if !valid || actualPage != page {
			return nil, false, errors.New("劇果回傳的頁碼與要求不符")
		}
	}
	if len(rows) > pageSize {
		return nil, false, errors.New("劇果分頁資料格式無效")
	}
	hasMore := len(rows) >= pageSize
	if row["total"] != nil {
		total, valid := huangjuInteger(row["total"], 100000000)
		if !valid || total < len(rows) {
			return nil, false, errors.New("劇果分頁總數無效")
		}
		hasMore = page < (total+pageSize-1)/pageSize
	}
	if hasMore && len(rows) == 0 {
		return nil, false, errors.New("劇果未提供預期的目錄頁，請重試")
	}
	items := make([]Drama, 0, len(rows))
	seen := map[string]bool{}
	for _, entry := range rows {
		value, _ := entry.(map[string]any)
		drama, err := huangjuDramaFromMap(value, d.providerBaseURL(sourceHuangju), "")
		if err != nil {
			return nil, false, err
		}
		if seen[drama.ID] {
			return nil, false, errors.New("劇果目錄包含重複集數，請重試")
		}
		seen[drama.ID] = true
		items = append(items, drama)
	}
	return items, hasMore, nil
}

func (d *Downloader) fetchHuangjuDetail(ctx context.Context, sourceID string) (Drama, []Chapter, error) {
	if !validHuangjuID(sourceID) {
		return Drama{}, nil, errors.New("劇果集數網址無效")
	}
	response, err := d.huangjuClient().get(ctx, "/dramas/"+url.PathEscape(sourceID), nil, 8<<20)
	if err != nil {
		return Drama{}, nil, err
	}
	row, _ := huangjuPayload(response.value).(map[string]any)
	drama, err := huangjuDramaFromMap(row, d.providerBaseURL(sourceHuangju), sourceID)
	if err != nil {
		return Drama{}, nil, err
	}
	rows, valid := row["episodes"].([]any)
	if !valid || len(rows) > 10000 {
		return Drama{}, nil, errors.New("劇果分集目錄格式無效")
	}
	chapters := make([]Chapter, 0, len(rows))
	seenIDs, seenNumbers := map[string]bool{}, map[int]bool{}
	for index, entry := range rows {
		episode, _ := entry.(map[string]any)
		if playable, ok := episode["playable"].(bool); ok && !playable {
			continue
		}
		id := mapString(episode, "id")
		if !validHuangjuID(id) || seenIDs[id] {
			return Drama{}, nil, errors.New("劇果分集目錄包含無效或重複集數")
		}
		number := index + 1
		if episode["epNo"] != nil {
			var valid bool
			number, valid = huangjuInteger(episode["epNo"], 100000)
			if !valid {
				return Drama{}, nil, errors.New("劇果集數編號無效")
			}
			if number == 0 {
				number = index + 1
			}
		}
		if seenNumbers[number] {
			return Drama{}, nil, errors.New("劇果集數編號重複，請重新整理目錄")
		}
		seenIDs[id], seenNumbers[number] = true, true
		chapters = append(chapters, Chapter{
			ID: providerChapterID(sourceHuangju, sourceID, id), Source: sourceHuangju,
			Title: fmt.Sprintf("第 %d 集", number), CurrentEpisode: json.RawMessage(strconv.Itoa(number)),
			VideoURL: "huangju-play://" + url.PathEscape(id), Referer: d.providerBaseURL(sourceHuangju) + "/",
		})
	}
	sort.SliceStable(chapters, func(i, j int) bool {
		left, _ := strconv.Atoi(chapters[i].EpisodeString(i + 1))
		right, _ := strconv.Atoi(chapters[j].EpisodeString(j + 1))
		return left < right
	})
	return drama, chapters, nil
}

var huangjuSignedCookie = regexp.MustCompile(`(?:^|[,;\s])CloudFront-(Policy|Signature|Key-Pair-Id)\s*=\s*([^;,\s"']+)`)

func huangjuExpiration(value any) time.Time {
	text := nativeText(value)
	if stamp, err := strconv.ParseInt(text, 10, 64); err == nil && stamp > 0 && stamp <= 253402300799000 {
		if stamp > 100000000000 {
			return time.UnixMilli(stamp)
		}
		return time.Unix(stamp, 0)
	}
	parsed, _ := time.Parse(time.RFC3339Nano, text)
	return parsed
}

func huangjuMediaCredentials(headers http.Header, address, site string, expiration any) (*providerMediaCredentials, error) {
	cookies := map[string]string{}
	expires := huangjuExpiration(expiration)
	rememberExpiry := func(value time.Time) {
		if !value.IsZero() && (expires.IsZero() || value.Before(expires)) {
			expires = value
		}
	}
	response := &http.Response{Header: headers}
	for _, cookie := range response.Cookies() {
		switch cookie.Name {
		case "CloudFront-Policy", "CloudFront-Signature", "CloudFront-Key-Pair-Id":
			cookies[cookie.Name] = cookie.Value
			rememberExpiry(cookie.Expires)
			if cookie.MaxAge != 0 {
				rememberExpiry(time.Now().Add(time.Duration(min(cookie.MaxAge, 86400*365)) * time.Second))
			}
		}
	}
	for _, header := range headers.Values("Set-Cookie") {
		for _, match := range huangjuSignedCookie.FindAllStringSubmatch(header, 12) {
			cookies["CloudFront-"+match[1]] = match[2]
		}
	}
	var values []string
	for _, name := range []string{"CloudFront-Policy", "CloudFront-Signature", "CloudFront-Key-Pair-Id"} {
		value := cookies[name]
		if value == "" || len(value) > 8192 || strings.ContainsAny(value, ",;\"\\") || strings.IndexFunc(value, func(r rune) bool { return r <= 32 || r >= 127 }) >= 0 {
			return nil, errors.New("劇果未提供完整的媒體憑證，請重試")
		}
		values = append(values, name+"="+value)
	}
	if !expires.IsZero() && !time.Now().Before(expires) {
		return nil, errors.New("劇果媒體憑證已過期，請檢查裝置時間後重試")
	}
	parsed, err := url.Parse(address)
	if err != nil || !isProviderHTTPMediaURL(address) || parsed.User != nil {
		return nil, errors.New("劇果播放網址無效")
	}
	return &providerMediaCredentials{
		cookie: strings.Join(values, "; "), origin: providerMediaOrigin(parsed),
		referer: site + "/", userAgent: huangjuUserAgent, expires: expires,
	}, nil
}

func (d *Downloader) resolveHuangjuMedia(ctx context.Context, task Task) (providerMedia, error) {
	source, sourceID, valid := splitProviderDramaID(task.DramaID)
	prefix := providerChapterID(sourceHuangju, sourceID, "")
	if !valid || source != sourceHuangju || !validHuangjuID(sourceID) || !strings.HasPrefix(task.Chapter.ID, prefix) {
		return providerMedia{}, errors.New("劇果播放集數資訊無效，請重新整理詳情")
	}
	id := strings.TrimPrefix(task.Chapter.ID, prefix)
	if !validHuangjuID(id) {
		return providerMedia{}, errors.New("劇果集數網址無效")
	}
	response, err := d.huangjuClient().get(ctx, "/play/"+url.PathEscape(id), nil, 64<<10)
	if err != nil {
		return providerMedia{}, err
	}
	row, _ := huangjuPayload(response.value).(map[string]any)
	address, _ := row["url"].(string)
	credentials, err := huangjuMediaCredentials(response.headers, address, d.providerBaseURL(sourceHuangju), row["expiresAt"])
	if err != nil {
		return providerMedia{}, err
	}
	media := providerMedia{URL: address, Referer: credentials.referer, credentials: credentials}
	parsed, _ := url.Parse(address)
	if strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") {
		media.Playlist, media.URL, err = d.fetchMediaPlaylist(providerMediaContext(ctx, credentials), media.URL, media.Referer)
		if err != nil {
			return providerMedia{}, fmt.Errorf("取得劇果播放清單失敗：%w", err)
		}
		media.Duration = m3u8Duration(media.Playlist)
	}
	return media, nil
}

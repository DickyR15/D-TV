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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 禁果 (jinguo) is a restricted short-drama source (Chen 2026-12-24).
// The id follows the existing pinyin convention of the other
// restricted short-drama sources （紅果 hongguo,
// 野果 yeguo, 劇果 huangju); the module id jinguoduanju and the
// site hosts stay canonical aliases.
//
// Site facts (verified against the live site 2026-12-24 with normal
// requests): the API lives under /api/v1 on three mirrors, a guest
// device session is issued by POST /auth/device and carried as a
// Bearer token (the site's own guest session, the same pattern as
// 紅果 — no verification is bypassed), /dramas returns the whole
// listing as a bare array (no server pagination; sort, displayArea,
// navigationId, tags and q narrow it), /top-navigation lists the
// site sections, /filter-config lists the tag groups, /dramas/{id}
// returns {description, drama, episodes} and /episodes/{id}/play
// returns videoUrl plus allowance.allowed. filmType FREE marks a
// free title; VIP/COIN titles are labelled VIP and a locked
// episode or allowance.allowed=false fails formally — the paywall
// is never bypassed.

const sourceJinguo = "jinguo"

const jinguoBaseURL = "https://jinguoduanju.app"

var jinguoMirrors = []string{
	"https://jinguoduanju.app",
	"https://play.jinguoduanju.app",
	"https://jgdj.app",
}

const (
	jinguoRecommendCategory = "recommend"
	jinguoHeatCategory      = "heat"
	jinguoPageSize          = 30
	jinguoCatalogCacheTTL   = 2 * time.Minute
)

func validJinguoCategory(category string) bool {
	if category == jinguoRecommendCategory || category == jinguoHeatCategory {
		return true
	}
	id, found := strings.CutPrefix(category, "nav:")
	return found && webProviderNumericID.MatchString(id)
}

// jinguoCategoryName renders the site's section names in Taiwan
// wording; unknown names pass through as the site returns them.
func jinguoCategoryName(name string) string {
	switch strings.TrimSpace(name) {
	case "找剧":
		return "找劇"
	case "原创":
		return "原創"
	case "精选":
		return "精選"
	case "单集":
		return "單集"
	case "短剧":
		return "短劇"
	case "漫剧":
		return "漫劇"
	}
	return strings.TrimSpace(name)
}

type jinguoCatalogEntry struct {
	items   []Drama
	expires time.Time
}

type jinguoAPIClient struct {
	downloader *Downloader
	mirrors    []string

	mu       sync.Mutex
	base     string
	token    string
	deviceID string
	catalogs map[string]jinguoCatalogEntry
}

func (d *Downloader) jinguoClient() *jinguoAPIClient {
	d.jinguoOnce.Do(func() {
		d.jinguo = &jinguoAPIClient{downloader: d, mirrors: jinguoMirrors}
	})
	return d.jinguo
}

func (client *jinguoAPIClient) siteURL() string {
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.base != "" {
		return client.base
	}
	if len(client.mirrors) > 0 {
		return client.mirrors[0]
	}
	return jinguoBaseURL
}

// orderedMirrors starts from the mirror that last answered so a
// dead first mirror is not retried on every call.
func (client *jinguoAPIClient) orderedMirrors() []string {
	client.mu.Lock()
	preferred := client.base
	client.mu.Unlock()
	mirrors := append([]string(nil), client.mirrors...)
	if len(mirrors) == 0 {
		mirrors = []string{jinguoBaseURL}
	}
	for index, mirror := range mirrors {
		if mirror == preferred && index > 0 {
			return append([]string{mirror}, append(mirrors[:index], mirrors[index+1:]...)...)
		}
	}
	return mirrors
}

type jinguoHTTPError struct {
	status  int
	message string
}

func (failure *jinguoHTTPError) Error() string {
	if failure.message != "" {
		return fmt.Sprintf("禁果介面回應 HTTP %d：%s", failure.status, failure.message)
	}
	return fmt.Sprintf("禁果介面回應 HTTP %d", failure.status)
}

func (client *jinguoAPIClient) guestToken(ctx context.Context, base string, force bool) (string, error) {
	client.mu.Lock()
	if !force && client.token != "" && client.base == base {
		token := client.token
		client.mu.Unlock()
		return token, nil
	}
	if client.deviceID == "" {
		client.deviceID = "h5:" + uuidLike()
	}
	deviceID := client.deviceID
	client.mu.Unlock()

	body, err := json.Marshal(map[string]string{"deviceId": deviceID})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		base+"/api/v1/auth/device", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	payload, err := client.doJSON(request)
	if err != nil {
		return "", err
	}
	row, _ := payload.(map[string]any)
	token := mapString(row, "token", "accessToken", "access_token")
	if token == "" {
		return "", errors.New("禁果未提供訪客工作階段，請稍後重試")
	}
	client.mu.Lock()
	client.base, client.token = base, token
	client.mu.Unlock()
	return token, nil
}

func (client *jinguoAPIClient) doJSON(request *http.Request) (any, error) {
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120 Safari/537.36")
	response, err := client.downloader.doPreparedCatalogRequest(request, 8*time.Second, nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	blob, err := io.ReadAll(io.LimitReader(response.Body, providerMaxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(blob) > providerMaxBodyBytes {
		return nil, errors.New("禁果介面回應過大")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message := ""
		var envelope map[string]any
		if json.Unmarshal(blob, &envelope) == nil {
			message = truncate(mapString(envelope, "message", "msg", "error"), 180)
		}
		return nil, &jinguoHTTPError{status: response.StatusCode, message: message}
	}
	decoder := json.NewDecoder(bytes.NewReader(blob))
	decoder.UseNumber()
	var payload any
	if err := decoder.Decode(&payload); err != nil {
		return nil, errors.New("禁果介面回應格式無效")
	}
	return payload, nil
}

// call performs one authenticated GET, walking the mirrors on
// transport failures and 5xx answers. A 401 refreshes the guest
// session once on the same mirror; other 4xx answers are formal
// errors and never retried against another mirror.
func (client *jinguoAPIClient) call(ctx context.Context, path string, query url.Values) (any, error) {
	var lastErr error
	mirrors := client.orderedMirrors()
	for mirrorIndex, base := range mirrors {
		started := time.Now()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for attempt := 0; attempt < 2; attempt++ {
			token, err := client.guestToken(ctx, base, attempt > 0)
			if err != nil {
				lastErr = err
				break
			}
			address := base + "/api/v1" + path
			if len(query) > 0 {
				address += "?" + query.Encode()
			}
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
			if err != nil {
				return nil, err
			}
			request.Header.Set("Authorization", "Bearer "+token)
			request.Header.Set("Referer", base+"/")
			payload, err := client.doJSON(request)
			if err == nil {
				// Slow-but-successful must not pin this mirror:
				// past 4s, prefer the next mirror next call so
				// a faster one gets discovered (kkys shape).
				preferred := base
				if time.Since(started) > 4*time.Second && len(mirrors) > 1 {
					preferred = mirrors[(mirrorIndex+1)%len(mirrors)]
				}
				client.mu.Lock()
				client.base = preferred
				client.mu.Unlock()
				return payload, nil
			}
			lastErr = err
			var httpErr *jinguoHTTPError
			if errors.As(err, &httpErr) {
				if httpErr.status == http.StatusUnauthorized && attempt == 0 {
					continue
				}
				if httpErr.status < 500 {
					return nil, err
				}
			}
			break
		}
	}
	if lastErr == nil {
		lastErr = errors.New("禁果片源連線失敗，請稍後重試")
	}
	return nil, lastErr
}

func jinguoRows(payload any) ([]map[string]any, error) {
	rows, valid := payload.([]any)
	if !valid || len(rows) > 10000 {
		return nil, errors.New("禁果目錄格式無效")
	}
	items := make([]map[string]any, 0, len(rows))
	for _, value := range rows {
		row, valid := value.(map[string]any)
		if !valid {
			return nil, errors.New("禁果目錄格式無效")
		}
		items = append(items, row)
	}
	return items, nil
}

func jinguoDramaFromMap(row map[string]any, site string) (Drama, error) {
	id, title := mapString(row, "id"), strings.TrimSpace(mapString(row, "title"))
	if !webProviderNumericID.MatchString(id) || title == "" {
		return Drama{}, errors.New("禁果劇集資料不完整")
	}
	episodes := 0
	if count, valid := webProviderInteger(row["episodeCount"], 100000); valid {
		episodes = count
	}
	coverCandidates := providerCoverAddresses(row, site+"/")
	cover := firstNonEmpty(coverCandidates...)
	description := truncate(firstNonEmpty(mapString(row, "description"), mapString(row, "subtitle")), 12000)
	drama := Drama{ID: providerDramaID(sourceJinguo, id), Source: sourceJinguo, SourceID: id,
		Title: truncate(title, 512), Name: truncate(title, 512), Desc: description, Intro: description,
		Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates),
		EpisodeCount: episodes, TotalEpisode: episodes,
		CategoryName: "短劇", ChannelName: "禁果",
		Heat: mapString(row, "heat"), Tags: mapStringSlice(row, "tags"),
		OnlineDate: providerReleaseDate(mapString(row, "publishedAt", "published_at"))}
	if filmType := strings.ToUpper(mapString(row, "filmType")); filmType != "" {
		vip := filmType != "FREE"
		drama.VIP = &vip
		// No Badge="VIP": the gold VIP label already shows and the
		// badge slot masked the episode count (Chen 2026-12-26).
	}
	if episodes > 0 {
		drama.Remark = fmt.Sprintf("全%d集", episodes)
	}
	return drama, nil
}

// fetchJinguoCategories returns the chip row: 推薦/熱度 plus the
// site's own top-navigation sections. The SYSTEM/FILTER section
// （找劇） is the site's filter entry, not a listing of its own —
// its navigationId returns the whole catalog — so it is not a chip;
// the tag groups it opens live in 排序與篩選 instead.
func (d *Downloader) fetchJinguoCategories(ctx context.Context) ([]nativeCategory, error) {
	payload, err := d.jinguoClient().call(ctx, "/top-navigation", nil)
	if err != nil {
		return nil, err
	}
	rows, err := jinguoRows(payload)
	if err != nil {
		return nil, errors.New("禁果分類資料格式無效")
	}
	categories := []nativeCategory{
		{ID: jinguoRecommendCategory, Name: "推薦"},
		{ID: jinguoHeatCategory, Name: "熱度"},
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if active, known := yeguoFlag(row["active"]); known && !active {
			continue
		}
		if strings.EqualFold(mapString(row, "targetType"), "SYSTEM") {
			continue
		}
		id := mapString(row, "id")
		name := jinguoCategoryName(mapString(row, "frontendName", "name"))
		if !webProviderNumericID.MatchString(id) || name == "" || len([]rune(name)) > 24 || seen[id] {
			continue
		}
		seen[id] = true
		categories = append(categories, nativeCategory{ID: "nav:" + id, Name: name})
	}
	if len(categories) == 2 {
		return nil, errors.New("禁果暫未回傳站方分類，請稍後重試")
	}
	return categories, nil
}

// fetchJinguoFilterGroups returns the site's filter-config tag
// groups as 排序與篩選 groups; picking a tag reloads the catalog
// with that tag id in the tags parameter.
func (d *Downloader) fetchJinguoFilterGroups(ctx context.Context) ([]catalogFilterGroup, error) {
	payload, err := d.jinguoClient().call(ctx, "/filter-config", nil)
	if err != nil {
		return nil, err
	}
	rows, err := jinguoRows(payload)
	if err != nil {
		return nil, errors.New("禁果篩選資料格式無效")
	}
	var groups []catalogFilterGroup
	for _, row := range rows {
		if active, known := yeguoFlag(row["active"]); known && !active {
			continue
		}
		if visible, known := yeguoFlag(row["frontendVisible"]); known && !visible {
			continue
		}
		groupID, name := mapString(row, "id"), jinguoCategoryName(mapString(row, "name"))
		tags, _ := row["tags"].([]any)
		if !webProviderNumericID.MatchString(groupID) || name == "" || len(tags) == 0 || len(tags) > 300 {
			continue
		}
		group := catalogFilterGroup{ID: groupID, Name: name,
			Options: []catalogFilterOption{{ID: "", Name: "全部"}}}
		seen := map[string]bool{}
		for _, value := range tags {
			tag, _ := value.(map[string]any)
			if active, known := yeguoFlag(tag["active"]); known && !active {
				continue
			}
			if visible, known := yeguoFlag(tag["frontendVisible"]); known && !visible {
				continue
			}
			tagID, tagName := mapString(tag, "id"), strings.TrimSpace(mapString(tag, "name"))
			if !webProviderNumericID.MatchString(tagID) || tagName == "" || len([]rune(tagName)) > 48 || seen[tagID] {
				continue
			}
			seen[tagID] = true
			group.Options = append(group.Options, catalogFilterOption{ID: tagID, Name: tagName})
		}
		if len(group.Options) > 1 {
			groups = append(groups, group)
		}
	}
	if len(groups) == 0 {
		return nil, errors.New("禁果暫未回傳篩選分類，請稍後重試")
	}
	return groups, nil
}

func jinguoCatalogQuery(category, query string, filters map[string]string) url.Values {
	values := url.Values{}
	if query != "" {
		values.Set("q", query)
		return values
	}
	switch {
	case category == jinguoHeatCategory:
		values.Set("sort", "heat")
	case strings.HasPrefix(category, "nav:"):
		values.Set("navigationId", strings.TrimPrefix(category, "nav:"))
	default:
		values.Set("sort", "latest")
		values.Set("displayArea", "HOME_FEED")
	}
	// Panel picks combine: one tag per group, sent as the site's
	// comma-joined tags parameter (verified live: tags=22,1
	// narrows to the intersection).
	var tagIDs []string
	for _, groupID := range sortedFilterKeys(filters) {
		if tagID := strings.TrimSpace(filters[groupID]); tagID != "" {
			tagIDs = append(tagIDs, tagID)
		}
	}
	if len(tagIDs) > 0 {
		values.Set("tags", strings.Join(tagIDs, ","))
	}
	return values
}

func sortedFilterKeys(filters map[string]string) []string {
	keys := make([]string, 0, len(filters))
	for key := range filters {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// fetchJinguoCatalogPageFiltered loads one listing. The site
// returns the whole listing in one bare array, so paging slices
// locally and the listing is cached briefly instead of being
// re-downloaded for every page.
func (d *Downloader) fetchJinguoCatalogPageFiltered(ctx context.Context, page int, category, query string, filters map[string]string) ([]Drama, bool, error) {
	if page < 1 || page > 1000000 || len(query) > 1024 ||
		category != "" && !validJinguoCategory(category) {
		return nil, false, errors.New("禁果目錄查詢參數無效")
	}
	values := jinguoCatalogQuery(category, query, filters)
	client := d.jinguoClient()
	cacheKey := values.Encode()
	client.mu.Lock()
	entry, cached := client.catalogs[cacheKey]
	client.mu.Unlock()
	var items []Drama
	if cached && time.Now().Before(entry.expires) {
		items = entry.items
	} else {
		payload, err := client.call(ctx, "/dramas", values)
		if err != nil {
			return nil, false, err
		}
		rows, err := jinguoRows(payload)
		if err != nil {
			return nil, false, err
		}
		site := client.siteURL()
		seen := map[string]bool{}
		for _, row := range rows {
			drama, err := jinguoDramaFromMap(row, site)
			if err != nil {
				return nil, false, err
			}
			if seen[drama.ID] {
				continue
			}
			seen[drama.ID] = true
			items = append(items, drama)
		}
		client.mu.Lock()
		if client.catalogs == nil || len(client.catalogs) >= 32 {
			client.catalogs = map[string]jinguoCatalogEntry{}
		}
		client.catalogs[cacheKey] = jinguoCatalogEntry{
			items: items, expires: time.Now().Add(jinguoCatalogCacheTTL)}
		client.mu.Unlock()
	}
	start := (page - 1) * jinguoPageSize
	if start >= len(items) {
		return nil, false, nil
	}
	end := min(start+jinguoPageSize, len(items))
	return append([]Drama(nil), items[start:end]...), end < len(items), nil
}

func (d *Downloader) fetchJinguoCatalogPage(ctx context.Context, page int, category, query string) ([]Drama, bool, error) {
	return d.fetchJinguoCatalogPageFiltered(ctx, page, category, query, nil)
}

func (d *Downloader) fetchJinguoDetail(ctx context.Context, sourceID string) (Drama, []Chapter, error) {
	if !webProviderNumericID.MatchString(sourceID) {
		return Drama{}, nil, errors.New("禁果劇集 ID 無效")
	}
	client := d.jinguoClient()
	payload, err := client.call(ctx, "/dramas/"+url.PathEscape(sourceID), nil)
	if err != nil {
		return Drama{}, nil, err
	}
	row, valid := payload.(map[string]any)
	if !valid {
		return Drama{}, nil, errors.New("禁果詳情格式無效")
	}
	dramaRow, _ := row["drama"].(map[string]any)
	if dramaRow == nil {
		dramaRow = row
	}
	site := client.siteURL()
	drama, err := jinguoDramaFromMap(dramaRow, site)
	if err != nil {
		return Drama{}, nil, err
	}
	if drama.SourceID != sourceID {
		return Drama{}, nil, errors.New("禁果詳情與請求劇集不符")
	}
	if description := truncate(mapString(row, "description"), 12000); description != "" {
		drama.Desc, drama.Intro = description, description
	}
	episodes, valid := row["episodes"].([]any)
	if !valid || len(episodes) > 10000 {
		return Drama{}, nil, errors.New("禁果分集目錄格式無效")
	}
	chapters := make([]Chapter, 0, len(episodes))
	seenIDs, seenNumbers := map[string]bool{}, map[int]bool{}
	for _, value := range episodes {
		episode, _ := value.(map[string]any)
		id := mapString(episode, "id")
		number, valid := webProviderInteger(episode["number"], 100000)
		if !webProviderNumericID.MatchString(id) || !valid || number < 1 || seenIDs[id] || seenNumbers[number] {
			return Drama{}, nil, errors.New("禁果集數編號無效或重複，請重新整理詳情")
		}
		seenIDs[id], seenNumbers[number] = true, true
		locked, _ := yeguoFlag(episode["locked"])
		title := firstNonEmpty(mapString(episode, "title"), fmt.Sprintf("第 %d 集", number))
		chapters = append(chapters, Chapter{ID: providerChapterID(sourceJinguo, sourceID, id),
			Source: sourceJinguo, VIP: locked,
			Title: truncate(title, 256), CurrentEpisode: rawEpisode(number),
			VideoURL: "jinguo-play://" + id, Referer: site + "/"})
	}
	sort.SliceStable(chapters, func(i, j int) bool {
		left, _ := strconv.Atoi(chapters[i].EpisodeString(i + 1))
		right, _ := strconv.Atoi(chapters[j].EpisodeString(j + 1))
		return left < right
	})
	if len(chapters) > 0 {
		drama.EpisodeCount = max(drama.EpisodeCount.(int), len(chapters))
		drama.TotalEpisode = drama.EpisodeCount
	}
	return drama, chapters, nil
}

func (d *Downloader) resolveJinguoMedia(ctx context.Context, task Task) (providerMedia, error) {
	source, sourceID, valid := splitProviderDramaID(task.DramaID)
	prefix := providerChapterID(sourceJinguo, sourceID, "")
	if !valid || source != sourceJinguo || !webProviderNumericID.MatchString(sourceID) ||
		!strings.HasPrefix(task.Chapter.ID, prefix) {
		return providerMedia{}, errors.New("禁果播放集數資訊無效，請重新整理詳情")
	}
	if task.Chapter.VIP {
		return providerMedia{}, errors.New("禁果此集為 VIP 鎖定內容，無法播放；不會繞過付費限制")
	}
	episodeID := strings.TrimPrefix(task.Chapter.ID, prefix)
	if !webProviderNumericID.MatchString(episodeID) {
		return providerMedia{}, errors.New("禁果播放集數 ID 無效")
	}
	client := d.jinguoClient()
	payload, err := client.call(ctx, "/episodes/"+url.PathEscape(episodeID)+"/play", nil)
	if err != nil {
		return providerMedia{}, err
	}
	row, valid := payload.(map[string]any)
	if !valid {
		return providerMedia{}, errors.New("禁果播放回應格式無效")
	}
	if returned := mapString(row, "episodeId"); returned != "" && returned != episodeID {
		return providerMedia{}, errors.New("禁果回傳的播放網址與要求的集數不符")
	}
	if allowance, ok := row["allowance"].(map[string]any); ok {
		if allowed, known := yeguoFlag(allowance["allowed"]); known && !allowed {
			return providerMedia{}, errors.New("禁果此集需要 VIP 權限，無法播放；不會繞過付費限制")
		}
	}
	address := resolveProviderURL(client.siteURL()+"/", mapString(row, "videoUrl"))
	if !isProviderHTTPMediaURL(address) {
		return providerMedia{}, errors.New("禁果未提供此集播放網址，請重試或確認片源權限")
	}
	media := providerMedia{URL: address, Referer: client.siteURL() + "/"}
	return d.prepareWebProviderMedia(ctx, media, sourceJinguo, "禁果")
}

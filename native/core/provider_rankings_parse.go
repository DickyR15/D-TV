package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var rankingScriptTags = regexp.MustCompile(`(?is)<script\b[^>]*>`)
var rankingJSONLD = regexp.MustCompile(`(?is)<script\b[^>]*type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
var rankingSourceID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`)
var errHongguoRankingIncomplete = errors.New("紅果榜單資料尚未完整回傳，請稍後重試")
var errHongguoRankingFormat = errors.New("红果榜单格式或分页已变化，请稍后重试")

// hongguoRankingShortPageError reports a coherent official page that simply
// has fewer rows than the board's usual 20 (measured on the real-person
// board: page 5 returned 19 rows with rank 97 missing, then 20 rows again
// minutes later). It still matches errHongguoRankingIncomplete so the fetch
// layer retries first; only when every retry stays short does the caller
// accept the page as the official board instead of erroring forever.
type hongguoRankingShortPageError struct {
	page rankingPage
}

func (e *hongguoRankingShortPageError) Error() string {
	return errHongguoRankingIncomplete.Error()
}

func (e *hongguoRankingShortPageError) Is(target error) bool {
	return target == errHongguoRankingIncomplete
}

// A page missing more than half its rows is not a plausible official
// snapshot; keep it a plain incomplete failure with no accept fallback.
const hongguoRankingShortPageMinRows = 10

func hongguoRankingShortPage(page rankingPage) (rankingPage, error) {
	if len(page.Items) < hongguoRankingShortPageMinRows {
		return rankingPage{}, errHongguoRankingIncomplete
	}
	page.Short = true
	return page, &hongguoRankingShortPageError{page: page}
}

type hongguoRankingContent struct {
	Success bool `json:"isSuccess"`
	Rows    []struct {
		ID          string   `json:"id"`
		SeriesID    string   `json:"seriesId"`
		Rank        int      `json:"rank"`
		Title       string   `json:"title"`
		Heat        string   `json:"heatText"`
		Score       string   `json:"scoreText"`
		Tags        []string `json:"tags"`
		Description string   `json:"description"`
		EpisodeIDs        []string `json:"episodeVids"`
		EpisodeCount      any      `json:"episodeCount"`
		EpisodeCountSnake any      `json:"episode_count"`
		TotalEpisode      any      `json:"totalEpisode"`
		TotalEpisodeSnake any      `json:"total_episode"`
		ChapterCount      any      `json:"chapterCount"`
		ChapterCountSnake any      `json:"chapter_count"`
		Episodes          any      `json:"episodes"`
		Total             any      `json:"total"`
		Cover             any      `json:"cover"`
	} `json:"rankList"`
	Pagination struct {
		Page       int `json:"pageNum"`
		TotalPages int `json:"totalPages"`
	} `json:"pagination"`
}

func rankingExplicitEpisodeCount(values ...any) int {
	for _, value := range values {
		count, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(value)))
		if err == nil && count > 0 && count <= 100000 {
			return count
		}
	}
	return 0
}

func parseHongguoRanking(body string, board rankingBoard, page int) (rankingPage, error) {
	failure := errHongguoRankingFormat
	loaderKey := "rank_" + board.path + "/page"
	loader := nestedMap(parseRouterData(body), "loaderData", loaderKey)
	if len(loader) > 0 && (mapString(loader, "rankKey") != board.upstreamKey || mapString(loader, "pageNum") != strconv.Itoa(page)) {
		return rankingPage{}, failure
	}
	var content hongguoRankingContent
	if inline := nestedMap(loader, "content"); len(inline) > 0 {
		raw, err := json.Marshal(inline)
		if err != nil || json.Unmarshal(raw, &content) != nil {
			return rankingPage{}, failure
		}
	} else if merged, found := parseHongguoMergeLoader(body, loaderKey); found {
		content = merged
	} else {
		for _, tag := range rankingScriptTags.FindAllString(body, -1) {
			if extractAttr(tag, "data-fn-name") != "r" || extractAttr(tag, "data-script-src") != "modern-run-router-data-fn" {
				continue
			}
			var args []json.RawMessage
			if json.Unmarshal([]byte(extractAttr(tag, "data-fn-args")), &args) != nil || len(args) != 3 {
				continue
			}
			var route, field string
			if json.Unmarshal(args[0], &route) != nil || json.Unmarshal(args[1], &field) != nil || route != loaderKey || field != "content" {
				continue
			}
			if json.Unmarshal(args[2], &content) != nil {
				return rankingPage{}, failure
			}
			break
		}
	}
	if !content.Success || content.Rows == nil {
		return parseHongguoRankingDocument(body, board, page, loader)
	}
	if content.Pagination.Page != page || content.Pagination.TotalPages < page || content.Pagination.TotalPages > 500 {
		return rankingPage{}, failure
	}
	// The four Red Fruit hot boards expose 20 ranked items per page. A short
	// payload can still be syntactically valid but silently produce 99 items
	// after the five-page preload. In that case, parse the actual page cards
	// before accepting an incomplete API/loader payload. Keep this check scoped
	// to the five-page top-100 window; smaller or single-page boards are valid.
	// The official board itself also intermittently returns a short page
	// (one rank missing), so a coherent short page is reported through
	// hongguoRankingShortPage for bounded retry-then-accept handling.
	expectsTwentyRows := page <= 5 && content.Pagination.TotalPages >= 5
	result := rankingPage{Items: make([]rankingItem, 0, len(content.Rows)), TotalPages: content.Pagination.TotalPages, HasMore: page < content.Pagination.TotalPages, UpdatedText: mapString(loader, "updatedText")}
	seen := map[string]bool{}
	previous := (page - 1) * 20
	for _, row := range content.Rows {
		id := firstNonEmpty(row.SeriesID, row.ID)
		if !hongguoNumericID.MatchString(id) || row.ID != "" && row.SeriesID != "" && row.ID != row.SeriesID || strings.TrimSpace(row.Title) == "" || row.Rank <= previous || row.Rank > page*20 || seen[id] {
			return rankingPage{}, failure
		}
		seen[id], previous = true, row.Rank
		drama := Drama{ID: providerDramaID(sourceHongguo, id), Source: sourceHongguo, SourceID: id, Title: row.Title, Name: row.Title, Desc: row.Description, Intro: row.Description, Tags: row.Tags, Heat: row.Heat, Score: strings.TrimPrefix(row.Score, "评分"), ChannelName: "红果"}
		if cover := hongguoCoverAddress(coverPathFromAny(row.Cover)); cover != "" {
			drama.Cover, drama.CoverURL = cover, cover
		}
		if len(row.Tags) > 0 {
			drama.CategoryName = row.Tags[0]
		}
		if count := rankingExplicitEpisodeCount(
			row.EpisodeCount,
			row.EpisodeCountSnake,
			row.TotalEpisode,
			row.TotalEpisodeSnake,
			row.ChapterCount,
			row.ChapterCountSnake,
			row.Episodes,
			row.Total,
		); count > 0 {
			drama.TotalEpisode = count
			drama.EpisodesVerified = true
		}
		result.Items = append(result.Items, rankingItem{Rank: row.Rank, Drama: drama, Metric: row.Heat})
	}
	if len(result.Items) == 0 && result.HasMore {
		return rankingPage{}, failure
	}
	// Structured loader rows may contain all IDs and titles but omit poster
	// URLs. Merge the matching lazy-loaded HTML card covers for this path too.
	enrichHongguoRankingCoversFromBody(body, result.Items)
	if expectsTwentyRows && len(result.Items) != 20 {
		// Prefer the visible page cards when they recover the full page;
		// otherwise keep whichever coherent short candidate has more rows.
		document, documentErr := parseHongguoRankingDocument(body, board, page, loader)
		if documentErr == nil {
			return document, nil
		}
		var short *hongguoRankingShortPageError
		if errors.As(documentErr, &short) && len(short.page.Items) > len(result.Items) {
			return hongguoRankingShortPage(short.page)
		}
		return hongguoRankingShortPage(result)
	}
	return result, nil
}

func parseHuangdouRanking(decoded any, page int) (rankingPage, error) {
	data := huangdouDataMap(decoded)
	rows, valid := data["list"].([]any)
	if !valid {
		return rankingPage{}, errors.New("黄豆未返回有效榜单")
	}
	if len(rows) > 20 {
		return rankingPage{}, errors.New("黄豆榜单分页格式已变化")
	}
	result := rankingPage{Items: make([]rankingItem, 0, len(rows)), HasMore: len(rows) == 20}
	seen := map[string]bool{}
	for index, value := range rows {
		row, valid := value.(map[string]any)
		id := strings.TrimPrefix(firstNonEmpty(mapString(row, "id"), mapString(row, "drama_id")), "rp_")
		title := mapString(row, "name", "title", "t")
		if !valid || !rankingSourceID.MatchString(id) || strings.TrimSpace(title) == "" || seen[id] {
			return rankingPage{}, errors.New("黃豆榜單包含無效或重複項目")
		}
		seen[id] = true
		drama := huangdouDramaFromMap(row)
		drama.ID, drama.Source, drama.SourceID = providerDramaID(sourceHuangdou, id), sourceHuangdou, id
		metric := ""
		if drama.Heat != "" {
			metric = drama.Heat + "热度"
		}

		result.Items = append(result.Items, rankingItem{Rank: (page-1)*20 + index + 1, Drama: drama, Metric: metric})
	}
	return result, nil
}

func parseHuangguoRanking(body string, board rankingBoard) (rankingPage, error) {
	failure := errors.New("黄果未返回有效榜单，可能是页面结构变化")
	for _, match := range rankingJSONLD.FindAllStringSubmatch(body, -1) {
		var schema struct {
			Graph []struct {
				Type  string `json:"@type"`
				ID    string `json:"@id"`
				Items []struct {
					Position int    `json:"position"`
					Name     string `json:"name"`
					URL      string `json:"url"`
				} `json:"itemListElement"`
			} `json:"@graph"`
		}
		if json.Unmarshal([]byte(match[1]), &schema) != nil {
			continue
		}
		for _, graph := range schema.Graph {
			if graph.Type != "ItemList" || !strings.HasSuffix(graph.ID, "/ranks/"+board.path+"/#itemlist") {
				continue
			}
			if len(graph.Items) == 0 || len(graph.Items) > 100 {
				return rankingPage{}, failure
			}
			result := rankingPage{Items: make([]rankingItem, 0, len(graph.Items)), TotalPages: 1}
			seen, previous := map[string]bool{}, 0
			for _, item := range graph.Items {
				parsed, err := url.Parse(item.URL)
				if err != nil || !strings.HasPrefix(parsed.Path, "/detail/") {
					return rankingPage{}, failure
				}
				id := strings.TrimSuffix(strings.TrimPrefix(parsed.Path, "/detail/"), "/")
				if !rankingSourceID.MatchString(id) || strings.TrimSpace(item.Name) == "" || item.Position <= previous || seen[id] {
					return rankingPage{}, failure
				}
				seen[id], previous = true, item.Position
				drama := Drama{ID: providerDramaID(sourceHuangguoAI, id), Source: sourceHuangguoAI, SourceID: id, Title: item.Name, Name: item.Name}
				for _, card := range parseHuangguoAIDramaCards(body, item.URL, "") {
					if card.ID == drama.ID {
						drama = card
						break
					}
				}
				result.Items = append(result.Items, rankingItem{Rank: item.Position, Drama: drama})
			}
			return result, nil
		}
	}
	return rankingPage{}, fmt.Errorf("%s: %w", board.Name, failure)
}

package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"
)

const rankingCacheTTL = 5 * time.Minute

// An official Hongguo board page occasionally returns fewer than its usual
// 20 rows (for example 19 rows with one rank missing while the board is
// being recomputed, then 20 again minutes later). Such a page is accepted
// after bounded retries instead of erroring forever, but it is only trusted
// briefly so the next open refetches and can pick up the full board.
const rankingShortPageTTL = time.Minute

type rankingBoard struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Name        string `json:"name"`
	Description string `json:"description"`
	path        string
	upstreamKey string
}

var rankingBoards = []rankingBoard{
	{ID: "hongguo-hot", Source: sourceHongguo, Name: "总热播榜", Description: "红果观看、互动等综合热度；每日更新。", path: "hot-drama", upstreamKey: "hongguo"},
	{ID: "hongguo-real", Source: sourceHongguo, Name: "真人剧榜", Description: "红果真人剧热播榜；每日更新。", path: "hot-real-drama", upstreamKey: "real"},
	{ID: "hongguo-comic", Source: sourceHongguo, Name: "漫剧榜", Description: "红果漫剧热播榜；每日更新。", path: "hot-comic-drama", upstreamKey: "comic"},
	{ID: "hongguo-ai", Source: sourceHongguo, Name: "AI剧榜", Description: "红果 AI 剧热播榜；每日更新。", path: "hot-ai-drama", upstreamKey: "ai"},
	{ID: "huangdou-all", Source: sourceHuangdou, Name: "总榜", Description: "黄豆短剧总榜，保留站点返回的顺序。", upstreamKey: "all"},
	{ID: "huangdou-mogai", Source: sourceHuangdou, Name: "魔改榜", Description: "黄豆站点魔改榜。", upstreamKey: "mogai"},
	{ID: "huangdou-search", Source: sourceHuangdou, Name: "搜尋榜", Description: "黃豆片源搜尋榜。", upstreamKey: "search"},
	{ID: "huangdou-favorite", Source: sourceHuangdou, Name: "收藏榜", Description: "黄豆站点收藏榜。", upstreamKey: "favorite"},
	{ID: "huangdou-finish", Source: sourceHuangdou, Name: "完结榜", Description: "黄豆站点完结榜。", upstreamKey: "finish"},
	{ID: "huangguo-hot", Source: sourceHuangguoAI, Name: "热播榜", Description: "黄果站点热播 TOP 20；每日更新。", path: "hot"},
	{ID: "huangguo-recommend", Source: sourceHuangguoAI, Name: "推荐榜", Description: "黄果站点推荐 TOP 20。", path: "recommend"},
	{ID: "huangguo-potential", Source: sourceHuangguoAI, Name: "潜力榜", Description: "黄果站点潜力 TOP 20。", path: "potential"},
	{ID: "huangju-hot", Source: sourceHuangju, Name: "热门榜", Description: "剧果目录热门顺序，按源站返回顺序展示。"},
	{ID: "huangju-new", Source: sourceHuangju, Name: "最新榜", Description: "剧果最新目录顺序，按源站返回顺序展示。", path: huangjuNewestCategory},
	{ID: "yeguo-recommend", Source: sourceYeguo, Name: "目录榜", Description: "野果預設目錄順序，依片源回傳順序顯示。"},
	{ID: "dsd-catalog", Source: sourceDSD, Name: "目录榜", Description: "帝果分类目录聚合顺序，按源站返回顺序展示。"},
}

type rankingItem struct {
	Rank   int    `json:"rank"`
	Drama  Drama  `json:"drama"`
	Metric string `json:"metric,omitempty"`
}

type rankingPage struct {
	BoardID     string        `json:"boardId"`
	Page        int           `json:"page"`
	Items       []rankingItem `json:"items"`
	HasMore     bool          `json:"hasMore"`
	TotalPages  int           `json:"totalPages,omitempty"`
	UpdatedText string        `json:"updatedText,omitempty"`
	FetchedAt   time.Time     `json:"fetchedAt"`
	Stale       bool          `json:"stale,omitempty"`
	Warning     string        `json:"warning,omitempty"`
	// Short marks an accepted official page with fewer rows than the
	// board's usual page size. It is shown without a warning, but its
	// cache lifetime is rankingShortPageTTL instead of rankingCacheTTL.
	Short bool `json:"short,omitempty"`
}

type rankingCall struct {
	done chan struct{}
	page rankingPage
	err  error
}

type rankingCache struct {
	mu      sync.Mutex
	pages   map[string]rankingPage
	pending map[string]*rankingCall
}

func findRankingBoard(id string) (rankingBoard, bool) {
	for _, board := range rankingBoards {
		if board.ID == id {
			return board, true
		}
	}
	return rankingBoard{}, false
}

func cloneRankingPage(page rankingPage) rankingPage {
	page.Items = append([]rankingItem{}, page.Items...)
	return page
}

// cachedRankingTop100 returns the contiguous local pages without making any
// upstream request. It is used to paint cached posters immediately on TV start,
// while the normal ranking path refreshes stale or missing pages in background.
func (d *Downloader) cachedRankingTop100(board rankingBoard) rankingPage {
	cache := &d.rankings
	cache.mu.Lock()
	defer cache.mu.Unlock()

	result := rankingPage{
		BoardID: board.ID,
		Page:    1,
		Items:   []rankingItem{},
		Stale:   true,
	}
	if cache.pages == nil {
		return result
	}

	// Ranking position is the row identity here; a repeated drama ID on
	// another upstream page must not shrink the cached board from 100 rows.
	rows := map[int]rankingItem{}
	result.Stale = false
	for pageNo := 1; pageNo <= 5; pageNo++ {
		cached, exists := cache.pages[board.ID+":"+strconv.Itoa(pageNo)]
		if !exists || cached.Page != pageNo || len(cached.Items) == 0 {
			if pageNo == 1 {
				result.Stale = true
			}
			break
		}
		if pageNo > 1 && !result.HasMore {
			break
		}
		age := time.Since(cached.FetchedAt)
		if age < 0 || age >= 24*time.Hour {
			result.Stale = true
			break
		}

		for _, item := range cached.Items {
			if item.Rank >= 1 && item.Rank <= 100 && item.Drama.ID != "" {
				rows[item.Rank] = item
			}
		}
		result.Page = pageNo
		result.HasMore = cached.HasMore
		result.TotalPages = cached.TotalPages
		result.FetchedAt = cached.FetchedAt
		if cached.UpdatedText != "" {
			result.UpdatedText = cached.UpdatedText
		}
		if age >= rankingCacheTTL || cached.Short && age >= rankingShortPageTTL {
			result.Stale = true
		}
		if cached.Short {
			result.Short = true
		}
		if len(rows) >= 100 || !result.HasMore {
			break
		}
	}

	result.Items = make([]rankingItem, 0, len(rows))
	for _, item := range rows {
		result.Items = append(result.Items, item)
	}
	sort.Slice(result.Items, func(i, j int) bool {
		return result.Items[i].Rank < result.Items[j].Rank
	})
	if len(result.Items) > 100 {
		result.Items = result.Items[:100]
	}
	result.HasMore = result.HasMore && result.Page < 5 && len(result.Items) < 100
	if len(result.Items) == 0 {
		result.Page = 1
		result.HasMore = false
		result.Stale = true
	}
	result.Warning = ""
	return result
}

func singlePageRankingBoard(board rankingBoard) bool {
	return board.Source == sourceHuangguoAI || board.Source == sourceDSD
}

func rankingDramaWithoutImages(drama Drama) Drama {
	drama.Cover, drama.CoverURL, drama.CoverURLSnake = nil, nil, nil
	drama.Image, drama.ImageURL, drama.ImageURLSnake = nil, nil, nil
	drama.Img, drama.Pic, drama.Picture = nil, nil, nil
	drama.Poster, drama.Thumb, drama.Thumbnail = nil, nil, nil
	return drama
}

func (d *Downloader) loadRankingPage(ctx context.Context, board rankingBoard, page int, refresh bool) (rankingPage, error) {
	key := board.ID + ":" + strconv.Itoa(page)
	cache := &d.rankings
	cache.mu.Lock()
	if cache.pages == nil {
		cache.pages = map[string]rankingPage{}
		cache.pending = map[string]*rankingCall{}
	}
	cached, exists := cache.pages[key]
	age := time.Since(cached.FetchedAt)
	if exists && !refresh && age >= 0 && age < rankingCacheTTL &&
		(!cached.Short || age < rankingShortPageTTL) {
		cache.mu.Unlock()
		return cloneRankingPage(cached), nil
	}
	if exists && !refresh && !cached.Short && age >= rankingCacheTTL && age < 24*time.Hour {
		// On lower-powered Android TV devices, waiting for the ranking HTML
		// endpoint can leave the whole page looking busy. Paint the last valid
		// page first and update the persisted cache asynchronously.
		stale := cloneRankingPage(cached)
		stale.Stale = true
		stale.Warning = ""
		refreshAlreadyRunning := cache.pending[key] != nil
		cache.mu.Unlock()
		if !refreshAlreadyRunning {
			go func() {
				background := context.Background()
				if script, ok := ctx.Value(manifestRankingScriptKey{}).(string); ok {
					background = manifestRankingScript(background, script)
				}
				refreshCtx, cancel := context.WithTimeout(background, 60*time.Second)
				defer cancel()
				_, _ = d.loadRankingPage(refreshCtx, board, page, true)
			}()
		}
		return stale, nil
	}
	if pending := cache.pending[key]; pending != nil {
		cache.mu.Unlock()
		select {
		case <-ctx.Done():
			return rankingPage{}, ctx.Err()
		case <-pending.done:
			if (errors.Is(pending.err, context.Canceled) || errors.Is(pending.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				return d.loadRankingPage(ctx, board, page, refresh)
			}
			return cloneRankingPage(pending.page), pending.err
		}
	}
	pending := &rankingCall{done: make(chan struct{})}
	cache.pending[key] = pending
	cache.mu.Unlock()

	result, err := d.fetchRankingPage(ctx, board, page)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if err == nil {
		result.BoardID, result.Page, result.FetchedAt = board.ID, page, time.Now()
		if refresh && page == 1 {
			for cachedKey, old := range cache.pages {
				if old.BoardID == board.ID {
					delete(cache.pages, cachedKey)
				}
			}
		}
		if len(cache.pages) >= 128 {
			oldestKey, oldest := "", time.Now()
			for cachedKey, old := range cache.pages {
				if old.FetchedAt.Before(oldest) {
					oldestKey, oldest = cachedKey, old.FetchedAt
				}
			}
			delete(cache.pages, oldestKey)
		}
		cache.pages[key] = cloneRankingPage(result)
		d.writeRankingCacheLocked()
	} else if exists && ctx.Err() == nil && time.Since(cached.FetchedAt) >= 0 && time.Since(cached.FetchedAt) < 24*time.Hour {
		result = cloneRankingPage(cached)
		result.Stale = true
		result.Warning = "片源暫時無法使用，先顯示上次取得的榜單，請稍後重新整理。"
		err = nil
	}
	pending.page, pending.err = cloneRankingPage(result), err
	delete(cache.pending, key)
	close(pending.done)
	return result, err
}

func (d *Downloader) fetchRankingPage(ctx context.Context, board rankingBoard, page int) (rankingPage, error) {
	switch board.Source {
	case sourceHongguo:
		return d.fetchHongguoRankingPage(ctx, board, page)
	case sourceHuangdou:
		var decoded any
		err := newHuangdouAPIClient(d).call(ctx, "/drama/rank", map[string]any{"tab": board.upstreamKey, "page": strconv.Itoa(page)}, &decoded)
		if err != nil {
			return rankingPage{}, err
		}
		return parseHuangdouRanking(decoded, page)
	case sourceHuangguoAI:
		if page != 1 {
			return rankingPage{}, errors.New("該榜單只有一頁")
		}
		var ranking struct {
			Items []map[string]any `json:"items"`
		}
		if err := d.huangguoAIAPI(ctx, "/api/ranks/"+board.path, &ranking); err != nil {
			return rankingPage{}, err
		}
		result, err := parseHuangguoAIRankingRows(ranking.Items, d.providerBaseURL(sourceHuangguoAI)+"/")
		if err != nil {
			return rankingPage{}, fmt.Errorf("%s: %w", board.Name, err)
		}
		return result, nil
	case sourceHuangju, sourceYeguo, sourceDSD:
		return d.fetchCatalogRankingPage(ctx, board, page)
	default:
		return rankingPage{}, fmt.Errorf("不支援的榜單片源 %s", board.Source)
	}
}

func (d *Downloader) fetchCatalogRankingPage(ctx context.Context, board rankingBoard, page int) (rankingPage, error) {
	if singlePageRankingBoard(board) && page != 1 {
		return rankingPage{}, errors.New("该榜单只有一页")
	}
	category := board.path
	if board.Source == sourceYeguo && category == "recommend" {
		category = ""
		groups, err := d.fetchYeguoFilterGroups(ctx)
		if err == nil {
			for _, group := range groups {
				if group.ID != "recommend" {
					continue
				}
				for _, option := range group.Options {
					if option.ID != "" {
						category = "recommend:" + option.ID
						break
					}
				}
			}
		}
	}
	var items []Drama
	var more bool
	var err error
	switch board.Source {
	case sourceHuangju:
		items, more, err = d.fetchHuangjuCatalogPage(ctx, page, category, "")
	case sourceYeguo:
		items, more, err = d.fetchYeguoCatalogPage(ctx, page, category, "")
	case sourceDSD:
		items, more, err = d.fetchDSDCatalogPage(ctx, page, category, "")
	}
	if err != nil {
		return rankingPage{}, err
	}
	if board.Source == sourceDSD {
		more = false
	}
	result := rankingPage{Items: make([]rankingItem, 0, len(items)), HasMore: more}
	for index, drama := range items {
		result.Items = append(result.Items, rankingItem{Rank: (page-1)*20 + index + 1, Drama: rankingDramaWithoutImages(drama)})
	}
	return result, nil
}

// loadHongguoRankingTop100 returns the full official website board in one
// reply: page 1 first (it decides whether the board continues), then pages
// 2-5 in parallel. Rows merge by rank, never by drama ID. A page failure
// with no usable cache is a formal error; cached pages keep their stale
// flag and warning so the UI can paint them with their update time.
func (d *Downloader) loadHongguoRankingTop100(ctx context.Context, board rankingBoard, force bool) (rankingPage, error) {
	first, err := d.loadRankingPage(ctx, board, 1, force)
	if err != nil || !first.HasMore {
		return first, err
	}
	type outcome struct {
		page rankingPage
		err  error
	}
	outcomes := make([]outcome, 6)
	var wg sync.WaitGroup
	for pageNo := 2; pageNo <= 5; pageNo++ {
		wg.Add(1)
		go func(pageNo int) {
			defer wg.Done()
			page, err := d.loadRankingPage(ctx, board, pageNo, force)
			outcomes[pageNo] = outcome{page: page, err: err}
		}(pageNo)
	}
	wg.Wait()

	pages := []rankingPage{first}
	for pageNo := 2; pageNo <= 5; pageNo++ {
		if !pages[len(pages)-1].HasMore {
			break
		}
		outcome := outcomes[pageNo]
		if outcome.err != nil {
			return rankingPage{}, outcome.err
		}
		pages = append(pages, outcome.page)
	}
	rows := map[int]rankingItem{}
	result := rankingPage{BoardID: board.ID, Page: 1}
	for _, page := range pages {
		for _, item := range page.Items {
			if item.Rank >= 1 && item.Rank <= 100 {
				rows[item.Rank] = item
			}
		}
		result.Page = page.Page
		result.HasMore = page.HasMore
		result.TotalPages = page.TotalPages
		if page.UpdatedText != "" && result.UpdatedText == "" {
			result.UpdatedText = page.UpdatedText
		}
		if result.FetchedAt.IsZero() || page.FetchedAt.Before(result.FetchedAt) {
			result.FetchedAt = page.FetchedAt
		}
		if page.Stale {
			result.Stale = true
		}
		if page.Short {
			result.Short = true
		}
		if page.Warning != "" && result.Warning == "" {
			result.Warning = page.Warning
		}
	}
	result.Items = make([]rankingItem, 0, len(rows))
	for _, item := range rows {
		result.Items = append(result.Items, item)
	}
	sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].Rank < result.Items[j].Rank })
	if len(result.Items) >= 100 {
		result.Items = result.Items[:100]
		result.HasMore = false
	}
	return result, nil
}

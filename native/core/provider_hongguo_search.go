package core

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	hongguoSearchTimeout      = 40 * time.Second
	hongguoSearchPageTimeout  = 12 * time.Second
	hongguoSearchPendingLimit = 32
	hongguoSearchNameCount    = 50
	hongguoSearchPageSize     = 10
	hongguoSearchSeriesTab    = "29"
	hongguoSearchTabPath      = "/reading/bookapi/search/tab/v/"
)

type hongguoSearchEntry struct {
	Dramas    []Drama
	Total     int
	HasMore   bool
	Warning   string
	ExpiresAt time.Time
}

type hongguoSearchCursor struct {
	Page       int
	SearchID   string
	Passback   string
	NextOffset string
	SeenIDs    []string
	HasMore    bool
	ExpiresAt  time.Time
}

type hongguoSearchCall struct {
	done     chan struct{}
	changed  chan struct{}
	entry    hongguoSearchEntry
	snapshot hongguoSearchEntry
	revision uint64
	err      error
}

type hongguoSearchProgressKey struct{}

func reportHongguoSearchProgress(ctx context.Context, entry hongguoSearchEntry) {
	if progress, ok := ctx.Value(hongguoSearchProgressKey{}).(func(hongguoSearchEntry)); ok && len(entry.Dramas) > 0 {
		entry.Total = max(entry.Total, len(entry.Dramas))
		progress(entry)
	}
}

func hongguoSearchKeyword(keyword string) (string, error) {
	keyword = norm.NFKC.String(strings.TrimSpace(keyword))
	if keyword == "" || !utf8.ValidString(keyword) || utf8.RuneCountInString(keyword) > 80 || strings.IndexFunc(keyword, unicode.IsControl) >= 0 {
		return "", errors.New("請輸入 1 至 80 個字元的搜尋關鍵字")
	}
	return keyword, nil
}

func (downloader *Downloader) searchHongguoDramas(ctx context.Context, keyword string) (hongguoSearchEntry, error) {
	return downloader.searchHongguoDramasProgress(ctx, keyword, nil)
}

func (downloader *Downloader) searchHongguoDramasProgress(ctx context.Context, keyword string, progress func(hongguoSearchEntry)) (hongguoSearchEntry, error) {
	keyword, err := hongguoSearchKeyword(keyword)
	if err != nil {
		return hongguoSearchEntry{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, hongguoSearchTimeout)
	defer cancel()
	client := downloader.hongguoClient()
	for {
		if err := ctx.Err(); err != nil {
			return hongguoSearchEntry{}, err
		}
		client.mu.Lock()
		if cached, found := client.searches[keyword]; found && time.Now().Before(cached.ExpiresAt) {
			client.mu.Unlock()
			return cloneHongguoSearchEntry(cached), nil
		}
		if pending := client.searchPending[keyword]; pending != nil {
			client.mu.Unlock()
			entry, err := downloader.waitHongguoSearch(ctx, pending, progress)
			if (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && ctx.Err() == nil {
				continue
			}
			return entry, err
		}
		if len(client.searchPending) >= hongguoSearchPendingLimit {
			client.mu.Unlock()
			return hongguoSearchEntry{}, errors.New("紅果搜尋要求過多，請稍後重試")
		}
		pending := &hongguoSearchCall{done: make(chan struct{}), changed: make(chan struct{})}
		client.searchPending[keyword] = pending
		client.mu.Unlock()
		fetchCtx := context.WithValue(ctx, hongguoSearchProgressKey{}, func(entry hongguoSearchEntry) {
			client.mu.Lock()
			pending.snapshot = cloneHongguoSearchEntry(entry)
			pending.revision++
			close(pending.changed)
			pending.changed = make(chan struct{})
			client.mu.Unlock()
			if progress != nil {
				progress(cloneHongguoSearchEntry(entry))
			}
		})
		entry, err := downloader.fetchHongguoSearch(fetchCtx, keyword)
		client.mu.Lock()

		if err == nil && entry.Warning == "" {
			if len(client.searches) >= 64 {
				client.searches = map[string]hongguoSearchEntry{}
			}
			entry.ExpiresAt = time.Now().Add(5 * time.Minute)
			client.searches[keyword] = entry
		}
		pending.entry, pending.err = entry, err
		delete(client.searchPending, keyword)
		close(pending.done)
		client.mu.Unlock()
		return cloneHongguoSearchEntry(entry), err
	}
}

func (downloader *Downloader) waitHongguoSearch(ctx context.Context, pending *hongguoSearchCall, progress func(hongguoSearchEntry)) (hongguoSearchEntry, error) {
	client := downloader.hongguoClient()
	var revision uint64
	for {
		client.mu.Lock()
		changed := pending.changed
		var update *hongguoSearchEntry
		if progress != nil && pending.revision > revision {
			entry := cloneHongguoSearchEntry(pending.snapshot)
			update = &entry
			revision = pending.revision
		}
		client.mu.Unlock()
		if update != nil {
			progress(*update)
		}
		select {
		case <-ctx.Done():
			return hongguoSearchEntry{}, ctx.Err()
		case <-pending.done:
			return cloneHongguoSearchEntry(pending.entry), pending.err
		case <-changed:
		}
	}
}

func (downloader *Downloader) fetchHongguoSearch(ctx context.Context, keyword string) (hongguoSearchEntry, error) {

	names, namesErr := downloader.fetchHongguoSearchNames(ctx, keyword)
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) && len(names) > 0 {
			return hongguoSearchEntry{Dramas: names, Total: len(names), Warning: "搜尋已達時間限制，已保留名稱比對結果，可重試"}, nil
		}
		return hongguoSearchEntry{}, err
	}
	reportHongguoSearchProgress(ctx, hongguoSearchEntry{Dramas: mergeHongguoSearchDramas([]Drama{}, names)})
	pageCtx, cancel := context.WithTimeout(ctx, hongguoSearchPageTimeout)
	defer cancel()
	page, pageErr := downloader.fetchHongguoSearchPage(pageCtx, keyword, 1)
	if errors.Is(ctx.Err(), context.Canceled) {
		return hongguoSearchEntry{}, ctx.Err()
	}
	if pageErr != nil && namesErr != nil || len(page.Dramas)+len(names) == 0 && (pageErr != nil || namesErr != nil) {
		return hongguoSearchEntry{}, errors.Join(pageErr, namesErr)
	}
	entry := hongguoSearchEntry{Dramas: make([]Drama, 0, len(page.Dramas)+len(names)), Total: page.Total, HasMore: page.HasMore}
	for _, batch := range [][]Drama{page.Dramas, names} {
		entry.Dramas = mergeHongguoSearchDramas(entry.Dramas, batch)
	}
	reportHongguoSearchProgress(ctx, entry)
	seasonsLimited := downloader.completeHongguoSearchSeasons(ctx, keyword, &entry)
	if errors.Is(ctx.Err(), context.Canceled) {
		return hongguoSearchEntry{}, ctx.Err()
	}
	seasonsLimited = seasonsLimited || errors.Is(ctx.Err(), context.DeadlineExceeded)
	query := keyword
	sort.SliceStable(entry.Dramas, func(left, right int) bool {
		leftTitle, rightTitle := entry.Dramas[left].DisplayTitle(), entry.Dramas[right].DisplayTitle()
		leftRank, rightRank := hongguoTitleSearchRank(leftTitle, query), hongguoTitleSearchRank(rightTitle, query)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		leftBase, leftSeason, leftUnit, _ := hongguoSearchSeason(leftTitle)
		rightBase, rightSeason, rightUnit, _ := hongguoSearchSeason(rightTitle)
		if leftSeason > 0 && rightSeason > 0 && leftUnit == rightUnit && hongguoSearchText(leftBase) == hongguoSearchText(rightBase) {
			return leftSeason < rightSeason
		}
		return false
	})
	if pageErr != nil {
		entry.Warning = "紅果綜合搜尋暫不可用，已保留名稱比對結果，可重試"
	} else if namesErr != nil {
		entry.Warning = "红果名称检索暂不可用，结果可能缺少部分剧集，可重试"
	}
	if seasonsLimited {
		if entry.Warning != "" {
			entry.Warning += "；"
		}
		entry.Warning += "部分季數尚未補齊，已保留目前結果，可重試"
	}
	if entry.Total < len(entry.Dramas) {
		entry.Total = len(entry.Dramas)
	}
	return entry, nil
}

func mergeHongguoSearchDramas(dramas, batch []Drama) []Drama {
	positions := make(map[string]int, len(dramas)+len(batch))
	for index, drama := range dramas {
		positions[drama.ID] = index
	}
	for _, drama := range batch {
		if drama.ID == "" {
			continue
		}
		if index, found := positions[drama.ID]; found {
			dramas[index] = mergeDramaMetadata(dramas[index], drama)
		} else {
			positions[drama.ID] = len(dramas)
			dramas = append(dramas, drama)
		}
	}
	return dramas
}

func (downloader *Downloader) fetchHongguoSearchNames(ctx context.Context, keyword string) ([]Drama, error) {
	records, err := downloader.fetchHongguoSuggestionRecords(ctx, keyword, hongguoSearchNameCount)
	if err != nil {
		return nil, err
	}
	dramas := make([]Drama, 0, len(records))
	for _, record := range records {

		if record.WordType != "short_play_name" || !hongguoNumericID.MatchString(mapString(record.VideoData, "series_id_str", "series_id")) {
			continue
		}
		drama := hongguoDramaFromAny(map[string]any{"video_data": record.VideoData, "name": record.Name, "keyword": record.Keyword}, "短剧")
		if drama.ID != "" && drama.DisplayTitle() != drama.SourceID {
			dramas = append(dramas, drama)
		}
	}
	return dramas, nil
}

func cloneHongguoSearchEntry(entry hongguoSearchEntry) hongguoSearchEntry {
	entry.Dramas = append([]Drama{}, entry.Dramas...)
	for index := range entry.Dramas {
		entry.Dramas[index].Tags = append([]string(nil), entry.Dramas[index].Tags...)
	}
	return entry
}

func hongguoSearchText(text string) string {
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(hongguoSimplifiedRune(r))
	}, norm.NFKC.String(text))
	if normalized == "" {
		return strings.ToLower(strings.TrimSpace(text))
	}
	return normalized
}

func hongguoTitleSearchRank(title, query string) int {
	words := strings.FieldsFunc(norm.NFKC.String(query), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
	query = hongguoSearchText(query)
	title = hongguoSearchText(title)
	switch {
	case title == query:
		return 0
	case strings.HasPrefix(title, query):
		return 1
	case strings.Contains(title, query):
		return 2
	default:
		matches := 0
		for _, word := range words {
			if strings.Contains(title, hongguoSearchText(word)) {
				matches++
			}
		}
		if len(words) > 0 && matches == len(words) {
			return 3
		}
		return 4
	}
}

func (downloader *Downloader) fetchHongguoSearchPage(ctx context.Context, keyword string, pageNum int) (hongguoSearchEntry, error) {
	if pageNum < 1 {
		return hongguoSearchEntry{}, errors.New("紅果搜尋頁碼無效")
	}
	client := downloader.hongguoClient()
	offset := strconv.Itoa((pageNum - 1) * hongguoSearchPageSize)
	query := url.Values{"query": {keyword}, "offset": {offset}, "count": {strconv.Itoa(hongguoSearchPageSize)}, "tab_type": {hongguoSearchSeriesTab}}
	var previous hongguoSearchCursor
	if pageNum > 1 {
		client.mu.Lock()
		cursor, found := client.searchCursors[keyword]
		client.mu.Unlock()
		if !found || !time.Now().Before(cursor.ExpiresAt) {
			return hongguoSearchEntry{}, errors.New("紅果搜尋游標已過期，請重新搜尋")
		}
		if cursor.Page != pageNum-1 {
			return hongguoSearchEntry{}, errors.New("紅果搜尋必須依序續載，請先載入上一頁")
		}
		if !cursor.HasMore {
			return hongguoSearchEntry{}, errors.New("紅果搜尋已沒有更多結果")
		}
		previous = cursor
		if cursor.NextOffset != "" {
			query.Set("offset", cursor.NextOffset)
		}
		if cursor.Passback != "" {
			query.Set("passback", cursor.Passback)
		}
		if cursor.SearchID != "" {
			query.Set("search_id", cursor.SearchID)
		}
	}
	result, err := downloader.hongguoAppRequest(ctx, http.MethodGet, hongguoSearchTabPath, query, nil)
	if err != nil {
		return hongguoSearchEntry{}, err
	}
	var tab map[string]any
	for _, item := range anyList(result["search_tabs"]) {
		if candidate, _ := item.(map[string]any); mapString(candidate, "tab_type") == hongguoSearchSeriesTab {
			tab = candidate
		}
	}
	if tab == nil {
		return hongguoSearchEntry{}, errors.New("紅果搜尋未提供有效結果")
	}
	cells := anyList(tab["data"])
	entry := hongguoSearchEntry{Dramas: make([]Drama, 0, len(cells)), HasMore: tab["has_more"] == true}
	seen := make(map[string]bool, len(previous.SeenIDs)+len(cells))
	seenIDs := append([]string(nil), previous.SeenIDs...)
	for _, id := range seenIDs {
		if id != "" {
			seen[id] = true
		}
	}
	recognized := 0
	var manifestRows []map[string]any
	for _, cell := range cells {
		row, _ := cell.(map[string]any)
		for _, video := range anyList(row["video_data"]) {
			drama := hongguoDramaFromAny(map[string]any{"video_data": video}, "短剧")
			if drama.ID == "" {
				continue
			}
			recognized++
			if seen[drama.ID] {
				continue
			}
			seen[drama.ID] = true
			seenIDs = append(seenIDs, drama.ID)
			entry.Dramas = append(entry.Dramas, drama)
			if row,ok:=video.(map[string]any);ok {manifestRows=append(manifestRows,manifestMetadataRow(row))}
		}
	}
	if script,ok:=ctx.Value(manifestRankingScriptKey{}).(string);ok && len(entry.Dramas)>0 {
		if raw,parseErr:=manifestMetadataParse(ctx,script,"searchRows",manifestRows,"");parseErr==nil {
			if rows,reconcileErr:=manifestSearchReconcile(raw,entry.Dramas);reconcileErr==nil {
				entry.Dramas=rows
				downloader.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_search",Source:sourceHongguo,Message:"backend=manifest_v1 native_snapshot=validated"})
			}else{downloader.recordDiagnostic(diagnosticEvent{Level:"warn",Event:"hongguo.manifest_search",Source:sourceHongguo,Message:"backend=native fallback=identity_mismatch"})}
		}else{downloader.recordDiagnostic(diagnosticEvent{Level:"warn",Event:"hongguo.manifest_search",Source:sourceHongguo,Message:"backend=native fallback=parser_failed"})}
		if ctx.Err()!=nil{return hongguoSearchEntry{},ctx.Err()}
	}
	if len(cells) > 0 && recognized == 0 {
		return hongguoSearchEntry{}, errors.New("紅果搜尋結果中沒有可辨識的劇集")
	}
	entry.Total, _ = strconv.Atoi(mapString(tab, "total", "total_count"))
	if entry.Total < len(entry.Dramas) {
		entry.Total = len(entry.Dramas)
	}
	nextOffset := mapString(tab, "next_offset")
	if nextOffset == "" && entry.HasMore {
		if len(cells) == 0 {
			return hongguoSearchEntry{}, errors.New("紅果搜尋分頁游標缺失，已停止續載以避免重複結果")
		}
		nextOffset = strconv.Itoa((pageNum-1)*hongguoSearchPageSize + len(cells))
	}
	searchID := firstNonEmpty(mapString(tab, "search_id"), previous.SearchID)
	passback := firstNonEmpty(mapString(tab, "passback", "next_passback"), previous.Passback)
	if pageNum > 1 && entry.HasMore &&
		nextOffset == previous.NextOffset && passback == previous.Passback && searchID == previous.SearchID {
		return hongguoSearchEntry{}, errors.New("紅果搜尋分頁游標未前進，已停止續載以避免重複結果")
	}
	downloader.storeHongguoSearchCursor(keyword, hongguoSearchCursor{
		Page: pageNum, SearchID: searchID, Passback: passback, NextOffset: nextOffset,
		SeenIDs: seenIDs, HasMore: entry.HasMore, ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	return entry, nil
}

func (downloader *Downloader) storeHongguoSearchCursor(keyword string, cursor hongguoSearchCursor) {
	client := downloader.hongguoClient()
	client.mu.Lock()
	defer client.mu.Unlock()
	now := time.Now()
	for key, current := range client.searchCursors {
		if !now.Before(current.ExpiresAt) {
			delete(client.searchCursors, key)
		}
	}
	if _, exists := client.searchCursors[keyword]; !exists && len(client.searchCursors) >= 64 {
		oldestKey := ""
		var oldest time.Time
		for key, current := range client.searchCursors {
			if oldestKey == "" || current.ExpiresAt.Before(oldest) {
				oldestKey, oldest = key, current.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(client.searchCursors, oldestKey)
		}
	}
	client.searchCursors[keyword] = cursor
}

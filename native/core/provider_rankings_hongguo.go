package core

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var hongguoRankingMetric = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?[万亿]?热度$`)

func (d *Downloader) fetchHongguoRankingPage(ctx context.Context, board rankingBoard, page int) (rankingPage, error) {
	// Keep the caller's cancellation separate from each attempt's deadline.
	// A slow origin must not consume the whole retry budget on the first try.
	parentCtx := ctx
	var lastErr error
	// The official board intermittently returns a coherent short page
	// (e.g. 19 of 20 rows, one rank missing) while it is being recomputed.
	// Retry a bounded number of times to pick up the full page; if every
	// attempt stays short, accept the official page as-is instead of
	// showing the incomplete error until the board happens to refill.
	var shortPage *rankingPage
	acceptShortPage := func() (rankingPage, bool) {
		if shortPage == nil || parentCtx.Err() != nil {
			return rankingPage{}, false
		}
		d.recordDiagnostic(diagnosticEvent{Level: "warn", Event: "hongguo.ranking_short_page", Source: sourceHongguo, Message: "board=" + board.ID + " page=" + strconv.Itoa(page) + " rows=" + strconv.Itoa(len(shortPage.Items)) + " accepted=official_short_page"})
		return *shortPage, true
	}
	// Ranking pages feed all four 100-item boards. Keep a stalled HTML
	// request from holding the TV's "load more" indicator for a minute.
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt*attempt) * 300 * time.Millisecond)
			select {
			case <-timer.C:
			case <-parentCtx.Done():
				timer.Stop()
				return rankingPage{}, parentCtx.Err()
			}
		}

		attemptCtx, cancel := context.WithTimeout(parentCtx, 10*time.Second)
		base := d.providerBaseURL(sourceHongguo)
		address := base + "/rank/" + board.path
		if page > 1 {
			address += "?page=" + strconv.Itoa(page)
		}
		var requestCtx context.Context = attemptCtx
		if attempt > 0 {
			requestCtx = context.WithValue(attemptCtx, providerTextNoCacheKey{}, true)
		}
		var jsPage manifestV1RankPage
		var jsErr error
		script, hasScript := parentCtx.Value(manifestRankingScriptKey{}).(string)
		useManifest := hasScript && base == hongguoBaseURL
		var body string
		var err error
		if useManifest {
			read:=&manifestV1PublicRead{address:address,fetch:func(callCtx context.Context)(string,error){
				return d.fetchProviderText(callCtx,address,base+"/")
			}}
			jsPage,jsErr=manifestRankingWithReader(requestCtx,script,board,page,read)
			if read.attempted {
				body,err=read.body,read.err
			}else if requestCtx.Err()==nil{
				body,err=read.get(requestCtx)
			}else{
				err=requestCtx.Err()
			}
		}else{
			body,err=d.fetchProviderText(requestCtx,address,base+"/")
		}
		cancel()
		if err != nil {
			if parentCtx.Err() != nil {
				return rankingPage{}, parentCtx.Err()
			}
			lastErr = err
			var backoff *requestBackoff
			if errors.As(err, &backoff) {
				if accepted, ok := acceptShortPage(); ok {
					return accepted, nil
				}
				return rankingPage{}, err
			}
			var networkErr net.Error
			retryable := errors.Is(err, context.DeadlineExceeded) ||
				errors.As(err, &networkErr) && networkErr.Timeout()
			if !retryable || attempt == 2 {
				if accepted, ok := acceptShortPage(); ok {
					return accepted, nil
				}
				return rankingPage{}, err
			}
			continue
		}

		if err := parentCtx.Err(); err != nil {
			return rankingPage{}, err
		}
		result, err := parseHongguoRanking(body, board, page)
		if err := parentCtx.Err(); err != nil {
			return rankingPage{}, err
		}
		if err == nil {
			if useManifest {
				if jsErr == nil {
					result, jsErr = manifestRankingReconcile(result, jsPage)
				}
				if parentCtx.Err()!=nil{return rankingPage{},parentCtx.Err()}
				if jsErr==nil {
					d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.manifest_ranking",Source:sourceHongguo,Message:"backend=manifest_v1 public_snapshot=validated"})
				}else{
					d.recordDiagnostic(diagnosticEvent{Level:"warn",Event:"hongguo.manifest_ranking",Source:sourceHongguo,Message:"backend=native fallback=manifest_parse_failed"})
				}
			}
			return result, nil
		}
		if !errors.Is(err, errHongguoRankingIncomplete) {
			if accepted, ok := acceptShortPage(); ok {
				return accepted, nil
			}
			return rankingPage{}, err
		}
		var short *hongguoRankingShortPageError
		if errors.As(err, &short) &&
			(shortPage == nil || len(short.page.Items) > len(shortPage.Items)) {
			candidate := short.page
			shortPage = &candidate
		}
		lastErr = err
	}
	if accepted, ok := acceptShortPage(); ok {
		return accepted, nil
	}
	return rankingPage{}, lastErr
}

func hongguoRankingURLPage(address string, board rankingBoard) (int, bool) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.User != nil || strings.TrimRight(parsed.Path, "/") != "/rank/"+board.path {
		return 0, false
	}
	if parsed.Host != "" && parsed.Hostname() != "hongguoduanju.com" && parsed.Hostname() != "www.hongguoduanju.com" {
		return 0, false
	}
	value := parsed.Query().Get("page")
	if value == "" {
		return 1, true
	}
	page, err := strconv.Atoi(value)
	return page, err == nil && page >= 1 && page <= 500
}

func hongguoRankingDramaID(address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.User != nil || parsed.Path != "/detail" {
		return ""
	}
	if parsed.Host != "" && parsed.Hostname() != "hongguoduanju.com" && parsed.Hostname() != "www.hongguoduanju.com" {
		return ""
	}
	id := parsed.Query().Get("series_id")
	if !hongguoNumericID.MatchString(id) {
		return ""
	}
	return id
}

func parseHongguoRankingDocument(body string, board rankingBoard, page int, loader map[string]any) (rankingPage, error) {
	if len(body) > 4<<20 {
		return rankingPage{}, errHongguoRankingFormat
	}
	document, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return rankingPage{}, errHongguoRankingIncomplete
	}
	identified := len(loader) > 0
	for _, node := range providerHTMLNodes(document, func(node *html.Node) bool {
		return node.Data == "link" && providerHTMLAttr(node, "rel") == "canonical"
	}) {
		actual, valid := hongguoRankingURLPage(providerHTMLAttr(node, "href"), board)
		if !valid || actual != page {
			return rankingPage{}, errHongguoRankingFormat
		}
		identified = true
	}
	if !identified {
		return rankingPage{}, errHongguoRankingIncomplete
	}
	pagination := providerHTMLNodes(document, func(node *html.Node) bool {
		return node.Data == "nav" && providerHTMLAttr(node, "aria-label") == "榜单分页"
	})
	if len(pagination) != 1 {
		return rankingPage{}, errHongguoRankingIncomplete
	}
	current := providerHTMLNodes(pagination[0], func(node *html.Node) bool {
		return providerHTMLAttr(node, "aria-current") == "page"
	})
	if len(current) != 1 || providerHTMLText(current[0]) != strconv.Itoa(page) {
		return rankingPage{}, errHongguoRankingFormat
	}
	result := rankingPage{Items: []rankingItem{}, UpdatedText: mapString(loader, "updatedText")}
	maximumPage := page
	for _, link := range providerHTMLNodes(pagination[0], func(node *html.Node) bool { return node.Data == "a" }) {
		actual, valid := hongguoRankingURLPage(providerHTMLAttr(link, "href"), board)
		if !valid {
			return rankingPage{}, errHongguoRankingFormat
		}
		if actual > maximumPage {
			maximumPage = actual
		}
		if providerHTMLAttr(link, "rel") == "next" {
			if actual != page+1 {
				return rankingPage{}, errHongguoRankingFormat
			}
			result.HasMore = true
		}
	}
	if !result.HasMore {
		if maximumPage != page {
			return rankingPage{}, errHongguoRankingFormat
		}
		result.TotalPages = page
	}
	items, foundJSONLD := parseHongguoRankingJSONLD(body, board, page)
	// JSON-LD is sometimes emitted with fewer entries than the visible ranking
	// cards. Prefer it only when it is complete for a page that must have 20
	// rows; otherwise fall back to the page's actual article cards.
	fullPageRequired := result.HasMore || page == 5
	if foundJSONLD && (!fullPageRequired || len(items) == 20) {
		// JSON-LD supplies stable IDs, ranks and titles, but often omits artwork.
		// Merge the matching visible HTML card's lazy-loaded poster fields so a
		// fresh install does not render every ranking tile with an empty cover.
		enrichHongguoRankingCovers(document, items)
		result.Items = items
	} else {
		for _, list := range providerHTMLNodes(document, func(node *html.Node) bool {
			return node.Data == "ol" && providerHTMLAttr(node, "aria-label") != ""
		}) {
			articles := providerHTMLNodes(list, func(node *html.Node) bool {
				return node.Data == "article" && strings.HasPrefix(providerHTMLAttr(node, "aria-labelledby"), "rank-title-")
			})
			if len(articles) == 0 {
				continue
			}
			if len(result.Items) != 0 || len(articles) > 20 {
				return rankingPage{}, errHongguoRankingFormat
			}
			for _, article := range articles {
				item, valid := parseHongguoRankingArticle(article)
				if !valid {
					return rankingPage{}, errHongguoRankingIncomplete
				}
				result.Items = append(result.Items, item)
			}
		}
	}
	if len(result.Items) == 0 && foundJSONLD {
		// No usable article cards; the structured list is still a coherent
		// candidate for the short-page retry-then-accept path below.
		enrichHongguoRankingCovers(document, items)
		result.Items = items
	}
	if len(result.Items) == 0 {
		return rankingPage{}, errHongguoRankingIncomplete
	}
	seen, previous := map[string]bool{}, (page-1)*20
	for _, item := range result.Items {
		if !hongguoNumericID.MatchString(item.Drama.SourceID) || item.Drama.Title == "" || item.Rank <= previous || item.Rank > page*20 || seen[item.Drama.SourceID] {
			return rankingPage{}, errHongguoRankingFormat
		}
		seen[item.Drama.SourceID], previous = true, item.Rank
	}
	if (result.HasMore || page == 5) && len(result.Items) != 20 {
		return hongguoRankingShortPage(result)
	}
	return result, nil
}

func hongguoRankingArticleCover(article *html.Node) string {
	images := providerHTMLNodes(article, func(node *html.Node) bool {
		return node.Type == html.ElementNode && (node.Data == "img" || node.Data == "source")
	})
	for _, image := range images {
		// Lazy-load fields must be preferred over a placeholder src/data URI.
		for _, attribute := range []string{
			"data-original", "data-src", "data-lazy-src", "data-lazyload",
			"data-url", "data-image",
		} {
			if cover := hongguoCoverAddress(providerHTMLAttr(image, attribute)); cover != "" {
				return cover
			}
		}
		for _, attribute := range []string{"data-srcset", "srcset"} {
			if raw := strings.TrimSpace(providerHTMLAttr(image, attribute)); raw != "" {
				candidate := strings.TrimSpace(strings.SplitN(raw, ",", 2)[0])
				if fields := strings.Fields(candidate); len(fields) > 0 {
					if cover := hongguoCoverAddress(fields[0]); cover != "" {
						return cover
					}
				}
			}
		}
		if cover := hongguoCoverAddress(providerHTMLAttr(image, "src")); cover != "" {
			return cover
		}
	}
	return ""
}

func enrichHongguoRankingCoversFromBody(body string, items []rankingItem) {
	if len(items) == 0 || strings.TrimSpace(body) == "" {
		return
	}
	document, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return
	}
	enrichHongguoRankingCovers(document, items)
}

func enrichHongguoRankingCovers(document *html.Node, items []rankingItem) {
	if document == nil || len(items) == 0 {
		return
	}
	covers := make(map[string]string)
	articles := providerHTMLNodes(document, func(node *html.Node) bool {
		return node.Type == html.ElementNode &&
			node.Data == "article" &&
			strings.HasPrefix(providerHTMLAttr(node, "aria-labelledby"), "rank-title-")
	})
	for _, article := range articles {
		id := strings.TrimPrefix(providerHTMLAttr(article, "aria-labelledby"), "rank-title-")
		if !hongguoNumericID.MatchString(id) {
			continue
		}
		if cover := hongguoRankingArticleCover(article); cover != "" {
			covers[id] = cover
		}
	}
	for index := range items {
		if coverPathFromAny(items[index].Drama.Cover) != "" {
			continue
		}
		if cover := covers[items[index].Drama.SourceID]; cover != "" {
			items[index].Drama.Cover = cover
			items[index].Drama.CoverURL = cover
		}
	}
}

func parseHongguoRankingJSONLD(body string, board rankingBoard, page int) ([]rankingItem, bool) {
	for _, match := range rankingJSONLD.FindAllStringSubmatch(body, -1) {
		var value struct {
			Type  string `json:"@type"`
			URL   string `json:"url"`
			Items []struct {
				Position int    `json:"position"`
				Name     string `json:"name"`
				URL      string `json:"url"`
			} `json:"itemListElement"`
		}
		if json.Unmarshal([]byte(match[1]), &value) != nil || value.Type != "ItemList" {
			continue
		}
		actual, valid := hongguoRankingURLPage(value.URL, board)
		if !valid || actual != page || len(value.Items) == 0 || len(value.Items) > 20 {
			continue
		}
		items := make([]rankingItem, 0, len(value.Items))
		for _, row := range value.Items {
			id := hongguoRankingDramaID(row.URL)
			title := strings.TrimSpace(row.Name)
			items = append(items, rankingItem{Rank: row.Position, Drama: Drama{
				ID: providerDramaID(sourceHongguo, id), Source: sourceHongguo, SourceID: id,
				Title: title, Name: title, ChannelName: "红果",
			}})
		}
		return items, true
	}
	return nil, false
}

func parseHongguoRankingArticle(article *html.Node) (rankingItem, bool) {
	label := providerHTMLAttr(article, "aria-labelledby")
	id := strings.TrimPrefix(label, "rank-title-")
	if !hongguoNumericID.MatchString(id) {
		return rankingItem{}, false
	}
	headings := providerHTMLNodes(article, func(node *html.Node) bool {
		return (node.Data == "h2" || node.Data == "h3") && providerHTMLAttr(node, "id") == label
	})
	if len(headings) != 1 || headings[0].Parent == nil || hongguoRankingDramaID(providerHTMLAttr(headings[0].Parent, "href")) != id {
		return rankingItem{}, false
	}
	title := providerHTMLText(headings[0])
	if title == "" || len([]rune(title)) > 200 {
		return rankingItem{}, false
	}
	drama := Drama{ID: providerDramaID(sourceHongguo, id), Source: sourceHongguo, SourceID: id, Title: title, Name: title, ChannelName: "红果"}
	rank := 0
	for _, link := range providerHTMLNodes(article, func(node *html.Node) bool {
		return node.Data == "a" && strings.HasPrefix(providerHTMLAttr(node, "aria-label"), "查看")
	}) {
		if hongguoRankingDramaID(providerHTMLAttr(link, "href")) != id {
			return rankingItem{}, false
		}
		value, err := strconv.Atoi(providerHTMLText(link))
		if err == nil && value > 0 && (rank == 0 || rank == value) {
			rank = value
		}
		if cover := hongguoRankingArticleCover(article); cover != "" {
			drama.Cover, drama.CoverURL = cover, cover
		}
	}
	for _, node := range providerHTMLNodes(article, func(node *html.Node) bool { return node.Type == html.TextNode }) {
		text := strings.TrimSpace(node.Data)
		if hongguoRankingMetric.MatchString(text) {
			drama.Heat = text
		}
		if strings.HasPrefix(text, "评分") {
			drama.Score = strings.TrimSpace(strings.TrimPrefix(text, "评分"))
		}
	}
	for _, paragraph := range providerHTMLNodes(article, func(node *html.Node) bool { return node.Data == "p" }) {
		var tags []string
		for child := paragraph.FirstChild; child != nil; child = child.NextSibling {
			if child.Data == "span" && child.FirstChild != nil && child.FirstChild == child.LastChild && child.FirstChild.Type == html.TextNode {
				value := providerHTMLText(child)
				if value != "" && len([]rune(value)) <= 20 && !strings.Contains(value, "热度") {
					tags = append(tags, value)
				}
			}
		}
		if len(tags) > 0 {
			drama.Tags, drama.CategoryName = tags, tags[0]
		} else if paragraph.FirstChild != nil && paragraph.FirstChild == paragraph.LastChild && paragraph.FirstChild.Type == html.TextNode {
			drama.Desc = providerHTMLText(paragraph)
			drama.Intro = drama.Desc
		}
	}
	return rankingItem{Rank: rank, Drama: drama, Metric: drama.Heat}, rank > 0
}

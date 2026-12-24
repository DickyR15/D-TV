package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"runtime"
	"strconv"
	"strings"

	htmlnet "golang.org/x/net/html"
)

const (
	supjavBaseURL = "https://supjav.blog"
	pppBaseURL = "https://ppp.porn"
	madouBaseURL = "https://madou.club"
	madouDashBaseURL = "https://dash.madou.club"
)

// SupJav 只保留「最新」（「全部」由 nativeCategories 前置，Chen
// 2026-12-20）；舊分類 ID 見 extraAdultLegacySupJavCategories，
// 仍可載入並安全降級為最新，不回分類無效錯誤。
var extraAdultCategories = map[string][]nativeCategory{
	sourceSupJav: {{ID:"0",Name:"最新"}},
	// ppp chips in Chen's #2993 order (2026-12-22): 最新上架/
	// 熱門排行/中國AV/日本片商/素人自拍/中國/台灣/日本/東南亞/
	// 韓國/香港. The 主題與衣著 subcategories after them live in
	// 排序與篩選 only. 中國AV keeps the c-china-av listing ID
	// (was 中國成人影片); 熱門排行 is the site's /pp1/hot/
	// listing (see extraAdultCategoryPath).
	sourcePPP: {{ID:"new",Name:"最新上架"},{ID:"popular",Name:"熱門排行"},{ID:"c-china-av",Name:"中國AV"},{ID:"c-japan-producer",Name:"日本片商"},{ID:"c-amateur",Name:"素人自拍"},{ID:"c-china",Name:"中國"},{ID:"c-taiwan",Name:"台灣"},{ID:"c-japan",Name:"日本"},{ID:"c-se-asia",Name:"東南亞"},{ID:"c-korea",Name:"韓國"},{ID:"c-hongkong",Name:"香港"},{ID:"c-cosplay",Name:"角色扮演"},{ID:"c-streamer",Name:"直播主"},{ID:"c-first-person-pov",Name:"第一人稱"}},
	sourceMadou: {{ID:"麻豆传媒",Name:"麻豆傳媒"},{ID:"麻豆番外篇",Name:"麻豆番外篇"},{ID:"麻豆花絮",Name:"麻豆花絮"},{ID:"hongkongdoll",Name:"HongKongDoll"},{ID:"psychoporntw",Name:"PsychopornTW"},{ID:"91制片厂",Name:"91製片廠"},{ID:"果冻传媒",Name:"果凍傳媒"},{ID:"蜜桃影像",Name:"蜜桃影像"},{ID:"天美传媒",Name:"天美傳媒"},{ID:"皇家华人",Name:"皇家華人"},{ID:"兔子先生",Name:"兔子先生"},{ID:"星空无限传媒",Name:"星空無限傳媒"},{ID:"爱豆",Name:"愛豆"},{ID:"麻豆导演系列",Name:"麻豆導演系列"},{ID:"大象传媒",Name:"大象傳媒"},{ID:"猫爪影像",Name:"貓爪影像"},{ID:"精东影业",Name:"精東影業"},{ID:"杏吧",Name:"杏吧"},{ID:"乐播传媒",Name:"樂播傳媒"},{ID:"草莓",Name:"草莓"},{ID:"抖阴",Name:"抖陰"},{ID:"sa国际传媒",Name:"SA國際傳媒"},{ID:"起点传媒-性视界传媒",Name:"起點傳媒／性視界傳媒"},{ID:"大鸟十八",Name:"大鳥十八"},{ID:"小鹏奇啪行",Name:"小鵬奇啪行"},{ID:"女优淫娃培训营",Name:"女優培訓營"},{ID:"淫欲游戏王",Name:"淫慾遊戲王"},{ID:"女神羞羞研究所",Name:"女神羞羞研究所"},{ID:"突袭女优家",Name:"突襲女優家"},{ID:"情趣K歌房",Name:"情趣 K 歌房"},{ID:"kiss糖果屋",Name:"KISS 糖果屋"}},
}

func extraAdultBaseURL(source string) string {
	switch canonicalProviderSource(source) {
	case sourceSupJav: return supjavBaseURL
	case sourcePPP: return pppBaseURL
	case sourceMadou: return madouBaseURL
	default: return ""
	}
}
func extraAdultSourceName(source string) string {
	switch canonicalProviderSource(source) {
	case sourceSupJav: return "SupJav"
	case sourcePPP: return "ppp"
	case sourceMadou: return "madou"
	default: return "進階片源"
	}
}
// extraAdultLegacySupJavCategories 是已移除顯示的 SupJav 分類；
// 舊存選擇仍視為有效，目錄路徑一律降級為最新（"0"）。
var extraAdultLegacySupJavCategories = map[string]bool{
	"uncensored": true, "uncensored-leaked": true, "censored": true,
	"chinese": true, "amateur": true,
}
func extraAdultValidCategory(source, category string) bool {
	source = canonicalProviderSource(source)
	if category == "" { return true }
	// Keep accepting the legacy "0" selection from saved Madou preferences,
	// but expose only the shared "全部" option in the category picker.
	if source == sourceMadou && category == "0" { return true }
	if source == sourceSupJav && extraAdultLegacySupJavCategories[category] { return true }
	for _, item := range extraAdultCategories[source] { if item.ID == category { return true } }
	return false
}
func extraAdultCategoriesFor(source string) []nativeCategory {
	return append([]nativeCategory(nil), extraAdultCategories[canonicalProviderSource(source)]...)
}

// parseExtraAdultCategories is the shared category registry used by catalog
// and playback setup for the supported independent adult providers.
func parseExtraAdultCategories(source string) []nativeCategory {
	return extraAdultCategoriesFor(source)
}
func extraAdultCategoryPath(source string, page int, category string) (string,error) {
	source=canonicalProviderSource(source)
	if page<1 || page>100000 || !extraAdultValidCategory(source,category) { return "",errors.New("進階片源分類或頁碼無效") }
	switch source {
	case sourceSupJav:
		if category=="" || extraAdultLegacySupJavCategories[category] { category="0" }; return fmt.Sprintf("/%s?page=%d",url.PathEscape(category),page),nil
	case sourcePPP:
		if category=="" || category=="new" { if page==1{return "/new/",nil};return fmt.Sprintf("/new/%d/",page),nil }
		// 熱門排行： the site's hot listing is /pp1/hot/, not
		// /popular/ — the provisional /popular/ route failed on
		// Chen's device (目錄讀取失敗）. Pagination is the path
		// shape /pp1/hot/<page>/, same as /new/<page>/ and the
		// category listings: harvested 2026-12-22, the listing's
		// own paginator links are /pp1/hot/2/ … /pp1/hot/1338/,
		// and ?page=2 answers with page 1's exact items (the
		// query is ignored), so the old ?page=N primary made
		// 載入更多 re-fetch page 1 and dedup dropped every row.
		if category == "popular" {
			if page == 1 {
				return "/pp1/hot/", nil
			}
			return fmt.Sprintf("/pp1/hot/%d/", page), nil
		}
		slug:=strings.TrimPrefix(category,"c-");if page==1{return "/categories/"+url.PathEscape(slug)+"/",nil};return fmt.Sprintf("/categories/%s/%d/",url.PathEscape(slug),page),nil
	case sourceMadou:
		if category=="" || category=="0" {
			if page==1 { return "/", nil }
			return fmt.Sprintf("/page/%d/", page), nil
		}
		path := "/category/" + url.PathEscape(category)
		if page > 1 { path += fmt.Sprintf("/page/%d", page) }
		return path, nil
	}
	return "",errors.New("不支援的進階片源")
}

// extraAdultCategoryPaths lists the routes to try for one catalog
// load, primary first. Every listing keeps its single evidenced
// route: ppp 熱門排行 formerly retried the ?page=N shape, but
// that shape ignores the query and serves page 1 again, so a
// retry could only splice duplicate rows into a later page.
func extraAdultCategoryPaths(source string, page int, category string) ([]string, error) {
	primary, err := extraAdultCategoryPath(source, page, category)
	if err != nil {
		return nil, err
	}
	return []string{primary}, nil
}
func extraAdultSearchPath(source string,page int,query string)(string,bool,error){
	query=strings.TrimSpace(query);if query==""||len([]rune(query))>256||page<1||page>100000{return "",false,errors.New("搜尋條件無效")};q:=url.QueryEscape(query)
	switch canonicalProviderSource(source){
	case sourceSupJav:
		p := "/search?keyword=" + q
		if page > 1 { p += "&page=" + strconv.Itoa(page) }
		return p, true, nil
	case sourcePPP:
		p := "/search/?q=" + q
		if page > 1 { p += "&page=" + strconv.Itoa(page) }
		return p, true, nil
	case sourceMadou:
		if page == 1 { return "/?s=" + q, true, nil }
		return fmt.Sprintf("/page/%d/?s=%s", page, q), true, nil
	};return "",false,errors.New("不支援的進階片源搜尋")
}
func extraAdultNormalizeID(source,raw string)string{
	source=canonicalProviderSource(source);raw=strings.TrimSpace(html.UnescapeString(raw))
	if parsed,err:=url.Parse(raw);err==nil{
		if source==sourceMadou{
			if parsed.IsAbs(){
				host:=strings.ToLower(parsed.Hostname())
				if parsed.Scheme!="https" || parsed.User!=nil || (host!="madou.club" && !strings.HasSuffix(host,".madou.club")){return ""}
			}
			raw=parsed.Path
		}else if parsed.IsAbs(){
			raw=parsed.EscapedPath()
			if source==sourceSupJav&&parsed.RawQuery!=""{raw+="?"+parsed.RawQuery}
		}
	}
	raw=strings.TrimLeft(raw,"/")
	switch source{
	case sourceSupJav:if canonical:=supjavCanonicalID(raw);canonical!=""{return canonical};return strings.TrimRight(raw,"/")
	case sourcePPP:return strings.Trim(strings.TrimPrefix(raw,"v/"),"/")
	case sourceMadou:return strings.TrimRight(raw,"/")
	};return ""
}
// supjavCanonicalID maps every evidenced SupJav work identity to one
// canonical shape. The WebView catalog harvests /<lang>/video/<slug>
// and the legacy /<lang>/<id>.html (Chen log dramaId supjav:479962.html),
// older rows keep zh/video/<slug> or a trailing slash, and the Go
// catalog keeps video/<slug> / video.php?slug=<slug>. Detail and
// playback previously accepted only the last two, so a catalog card
// opened a detail whose episode identity was rejected as invalid
// （進階片源分集資訊無效） with no way to recover but manual refresh.
// Canonicalizing at every entry re-parses the same work instead.
func supjavCanonicalID(id string) string {
	id = strings.Trim(strings.TrimSpace(id), "/")
	for _, lang := range []string{"zh/", "en/", "ja/"} {
		if strings.HasPrefix(strings.ToLower(id), lang) {
			id = id[len(lang):]
			break
		}
	}
	id = strings.TrimRight(id, "/")
	if regexp.MustCompile(`^(video/[A-Za-z0-9._-]{1,180}|video\.php\?slug=[A-Za-z0-9._-]{1,180}|[A-Za-z0-9][A-Za-z0-9._-]{0,179}\.html)$`).MatchString(id) {
		return id
	}
	return ""
}

// supjavChaptersBound reports whether cached chapters still bind to
// this work identity (original or canonical prefix). A stale detail
// cache entry from an older identity shape must be evicted and
// re-parsed, never served into a playback identity rejection.
func supjavChaptersBound(sourceID string, chapters []Chapter) bool {
	if len(chapters) == 0 {
		return false
	}
	prefixes := []string{providerChapterID(sourceSupJav, sourceID, "")}
	if canonical := supjavCanonicalID(sourceID); canonical != "" && canonical != sourceID {
		prefixes = append(prefixes, providerChapterID(sourceSupJav, canonical, ""))
	}
	for _, chapter := range chapters {
		bound := false
		for _, prefix := range prefixes {
			if strings.HasPrefix(chapter.ID, prefix) {
				bound = true
				break
			}
		}
		if !bound {
			return false
		}
	}
	return true
}

func extraAdultValidID(source,id string)bool{
	switch canonicalProviderSource(source){
	case sourceSupJav:return supjavCanonicalID(id)!=""
	case sourcePPP:return regexp.MustCompile("^[a-z0-9]{1,100}$").MatchString(id)
	case sourceMadou:return regexp.MustCompile("^[\\p{L}\\p{N}][\\p{L}\\p{N}._-]{0,180}(\\.html)?$").MatchString(id)
	};return false
}
func extraAdultDetailURL(source,id string)string{
	if !extraAdultValidID(source,id){return ""};base:=extraAdultBaseURL(source)
	switch canonicalProviderSource(source){
	case sourceSupJav:id=supjavCanonicalID(id);if strings.HasSuffix(id,".html"){return "https://supjav.com/zh/"+id};return base+"/"+id
	case sourcePPP:return base+"/v/"+url.PathEscape(id)+"/"
	case sourceMadou:return base+"/"+url.PathEscape(id)
	};return ""
}
func extraAdultDetailURLs(source,id string)[]string {
	primary:=extraAdultDetailURL(source,id)
	if primary=="" { return nil }
	return []string{primary}
}
func extraAdultUserAgent(source string) string {
	return adultUserAgent
}
func extraAdultFetch(ctx context.Context,d *Downloader,source,address,referer string)(string,string,error){
	return extraAdultFetchWithUserAgent(ctx,d,source,address,referer,extraAdultUserAgent(source))
}

func extraAdultFetchWithUserAgent(ctx context.Context,d *Downloader,source,address,referer,agent string)(string,string,error){
	source = canonicalProviderSource(source)
	if strings.TrimSpace(agent)=="" { agent=adultUserAgent }
	if source == sourcePPP {
		ctx = context.WithValue(ctx, nativeRPZFallbackKey{}, true)
	}
	ctx=context.WithValue(ctx,providerTextUserAgentKey{},agent);rs:=&playbackResponseURLs{};ctx=context.WithValue(ctx,playbackResponseURLsKey{},rs)
	body,e:=d.fetchProviderText(ctx,address,firstNonEmpty(referer,extraAdultBaseURL(source)+"/"));if e!=nil{return "",address,e}
	if actual,ok:=rs.values.Load(address);ok{if v,valid:=actual.(string);valid&&v!=""{address=v}}
	return body,address,nil
}
func extraAdultSegments(body,source string)[]string{
	var re *regexp.Regexp
	switch source{
	case sourceSupJav:re=regexp.MustCompile("(?i)<div\\b[^>]*class=['\\x22]box-item['\\x22][^>]*>")
	case sourcePPP:re=regexp.MustCompile("(?i)<div\\b[^>]*class=['\\x22][^'\\x22]*item\\s+card-video[^'\\x22]*['\\x22][^>]*>")
	case sourceMadou:re=regexp.MustCompile("(?i)<article\\b[^>]*class=['\\x22][^'\\x22]*excerpt[^'\\x22]*['\\x22][^>]*>")
	default:return nil}
	starts:=re.FindAllStringIndex(body,-1);out:=make([]string,0,len(starts))
	for i,x:=range starts{end:=len(body);if i+1<len(starts){end=starts[i+1][0]}else if end>x[0]+6000{end=x[0]+6000};out=append(out,body[x[0]:end])};return out
}
func extraAdultHasNextPage(body, baseURL string, currentPage int, source string) bool {
	more, _ := extraAdultNextPageEvidence(body, baseURL, currentPage, source)
	return more
}

// extraAdultNextPageEvidence also reports whether the page carried
// paginator evidence for this listing at all (a numbered page link
// or a next link). When it did, the paginator decides 到底： a
// full last page must not force one more load-more round just
// because it filled the page size.
func extraAdultNextPageEvidence(body, baseURL string, currentPage int, source string) (bool, bool) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Hostname() == "" || currentPage < 1 {
		return false, false
	}
	doc, err := htmlnet.Parse(strings.NewReader(body))
	if err != nil {
		return false, false
	}
	evidenced := false
	pagePathPatterns := map[string]*regexp.Regexp{
		sourcePPP:   regexp.MustCompile("(?i)/(?:new|pp1/hot|categories/[^/]+)/([0-9]+)/?$"),
		sourceMadou: regexp.MustCompile("(?i)/(?:page|category/[^/]+/page)/([0-9]+)/?$"),
	}
	for _, anchor := range providerHTMLNodes(doc, func(n *htmlnet.Node) bool {
		return n.Type == htmlnet.ElementNode && n.Data == "a"
	}) {
		raw := strings.TrimSpace(providerHTMLAttr(anchor, "href"))
		if raw == "" || strings.HasPrefix(strings.ToLower(raw), "javascript:") {
			continue
		}
		reference, parseErr := url.Parse(html.UnescapeString(raw))
		if parseErr != nil || reference.User != nil {
			continue
		}
		target := base.ResolveReference(reference)
		if target.Scheme != "https" || !strings.EqualFold(target.Hostname(), base.Hostname()) || target.User != nil {
			continue
		}

		nextPage := 0
		if value, convErr := strconv.Atoi(target.Query().Get("page")); convErr == nil {
			nextPage = value
		}
		if pattern := pagePathPatterns[source]; pattern != nil {
			if match := pattern.FindStringSubmatch(target.EscapedPath()); len(match) > 1 {
				if value, convErr := strconv.Atoi(match[1]); convErr == nil && value > nextPage {
					nextPage = value
				}
			}
		}
		if nextPage > 0 {
			evidenced = true
			if nextPage > currentPage {
				return true, true
			}
			continue
		}

		rel := strings.ToLower(providerHTMLAttr(anchor, "rel"))
		class := strings.ToLower(providerHTMLAttr(anchor, "class"))
		title := strings.ToLower(providerHTMLAttr(anchor, "title"))
		label := strings.ToLower(strings.TrimSpace(providerHTMLPlainText(providerHTMLText(anchor))))
		if strings.Contains(rel, "next") ||
			strings.Contains(class, "next") ||
			strings.Contains(title, "next") ||
			strings.Contains(label, "next") ||
			strings.Contains(label, "下一页") ||
			strings.Contains(label, "下一頁") ||
			strings.Contains(label, "下页") ||
			strings.Contains(label, "下頁") ||
			label == "»" || label == "›" || label == "→" {
			return true, true
		}
	}
	return false, evidenced
}

func extraAdultCardCoverCandidates(source, chunk, base, primary string) []string {
	candidates := adultImageCandidates(chunk, base, source)
	if address := adultSafeImageURL(base, primary); address != "" {
		candidates = append(candidates, address)
	}
	return nativeUniqueCoverAddresses(candidates...)
}

func extraAdultDetailCoverCandidates(body, base, source string) []string {
	var candidates []string
	for _, key := range []string{"og:image", "twitter:image"} {
		if raw := adultMetaValue(body, key); raw != "" {
			if address := adultSafeImageURL(base, raw); address != "" {
				candidates = append(candidates, address)
			}
		}
	}
	if address := adultVideoPoster(body, base); address != "" {
		candidates = append(candidates, address)
	}
	candidates = append(candidates, adultImageCandidates(body, base, source)...)
	return nativeUniqueCoverAddresses(candidates...)
}

func extraAdultParseCard(source,chunk,base string)(Drama,bool){
	var id,title,cover,remark string
	switch source{
	case sourceSupJav:
		m:=regexp.MustCompile("(?is)href=['\\x22]([^'\\x22]*(?:video/|video\\.php\\?slug=)[^'\\x22]*)['\\x22]").FindStringSubmatch(chunk);if len(m)<2{return Drama{},false};id=extraAdultNormalizeID(source,m[1]);img:=regexp.MustCompile("(?is)<img\\b[^>]*>").FindString(chunk);if img!=""{cover=adultAttribute(img,"src");if cover==""{cover=adultAttribute(img,"data-src")};title=adultAttribute(img,"alt")};if m:=regexp.MustCompile("(?is)<div\\b[^>]*class=['\\x22]detail['\\x22][^>]*>(.*?)</div>").FindStringSubmatch(chunk);len(m)>1{title=adultClean(m[1])}
	case sourcePPP:
		m:=regexp.MustCompile("(?i)/v/([a-z0-9]{1,100})/").FindStringSubmatch(chunk);if len(m)<2{return Drama{},false};id=m[1];img:=regexp.MustCompile("(?is)<img\\b[^>]*>").FindString(chunk);if img!=""{cover=adultAttribute(img,"data-src");if cover==""{cover=adultAttribute(img,"src")};title=adultAttribute(img,"alt")};if m:=regexp.MustCompile("(?is)card-video__duration[^>]*>([^<]+)<").FindStringSubmatch(chunk);len(m)>1{remark=adultClean(m[1])}
	case sourceMadou:
		for _, anchor := range adultAnchorPattern.FindAllStringSubmatch(chunk, -1) {
			if len(anchor) < 3 { continue }
			href := adultAttribute("<a "+anchor[1]+">", "href")
			candidate := extraAdultNormalizeID(source, href)
			if extraAdultValidID(source, candidate) {
				id = candidate
				if title == "" { title = adultClean(anchor[2]) }
				break
			}
		}
		if id == "" { return Drama{}, false }
		img := adultImagePattern.FindString(chunk)
		if img != "" {
			for _, attribute := range []string{"data-original", "data-src", "data-lazy-src", "src"} {
				cover = adultAttribute(img, attribute)
				if cover != "" && !strings.HasPrefix(strings.ToLower(cover), "data:") { break }
				cover = ""
			}
		}
		if match := regexp.MustCompile("(?is)<h2\\b[^>]*>(.*?)</h2>").FindStringSubmatch(chunk); len(match) > 1 {
			title = adultClean(match[1])
		}
	}
	if !extraAdultValidID(source,id){return Drama{},false}
	title=adultClean(title);if title==""{title=id}
	coverCandidates:=extraAdultCardCoverCandidates(source,chunk,base,cover)
	cover=""
	if len(coverCandidates)>0{cover=coverCandidates[0]}
	return Drama{ID:providerDramaID(source,id),Source:source,SourceID:id,Title:truncate(title,512),Name:truncate(title,512),Cover:cover,CoverURL:cover,CoverCandidates:nativeCoverBackupAddresses(coverCandidates),ChannelName:extraAdultSourceName(source),CategoryName:extraAdultSourceName(source),Remark:truncate(remark,64),TotalEpisode:1,EpisodeCount:1},true
}
func (d *Downloader) fetchExtraAdultCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama, bool, error) {
	source = canonicalProviderSource(source)
	if page < 1 || page > 100000 || !extraAdultValidCategory(source, category) {
		return nil, false, errors.New("進階片源目錄條件無效")
	}
	base := extraAdultBaseURL(source)
	var paths []string
	if strings.TrimSpace(query) != "" {
		path, _, err := extraAdultSearchPath(source, page, query)
		if err != nil { return nil, false, err }
		paths = []string{path}
	} else {
		var err error
		paths, err = extraAdultCategoryPaths(source, page, category)
		if err != nil { return nil, false, err }
	}
	// A successful empty reply outranks a retry error: the last
	// page of a listing is legitimately empty, not a read
	// failure.
	var lastErr error
	sawEmpty := false
	for index, path := range paths {
		body, _, err := extraAdultFetch(ctx, d, source, base+path, base+"/")
		if err != nil {
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			lastErr = fmt.Errorf("%s 目錄讀取失敗：%w", extraAdultSourceName(source), err)
			continue
		}
		items := make([]Drama, 0, 40)
		seen := map[string]bool{}
		for _, block := range extraAdultSegments(body, source) {
			item, ok := extraAdultParseCard(source, block, base)
			if !ok || seen[item.ID] { continue }
			seen[item.ID] = true
			items = append(items, item)
			if len(items) >= 100 { break }
		}
		if len(items) == 0 && index+1 < len(paths) {
			sawEmpty = true
			continue
		}
		limit := 20
		if source == sourcePPP || source == sourceMadou {
			limit = 12
		}
		more, evidenced := extraAdultNextPageEvidence(body, base, page, source)
		if source == sourcePPP && evidenced {
			// The site's own paginator decides: a full last
			// page （熱門排行 /pp1/hot/<last>/ links only to
			// earlier pages) is 到底， not another load-more.
		} else if len(items) >= limit {
			more = true
		}
		if len(items) == 0 {
			more = false
		}
		return items, more, nil
	}
	if sawEmpty {
		return nil, false, nil
	}
	return nil, false, lastErr
}
func extraAdultTitle(body,fallback string)string{
	t:=adultClean(adultMetaValue(body,"og:title"));if t==""{t=adultClean(adultMetaValue(body,"twitter:title"))};if t==""{if m:=regexp.MustCompile("(?is)<h1\\b[^>]*>(.*?)</h1>").FindStringSubmatch(body);len(m)>1{t=adultClean(m[1])}};if t==""{if m:=regexp.MustCompile("(?is)<title\\b[^>]*>(.*?)</title>").FindStringSubmatch(body);len(m)>1{t=adultClean(m[1])}};if t==""{t=fallback};t=regexp.MustCompile("(?i)\\s*[-|]\\s*(?:SupJav|PPP\\.Porn|麻豆.*).*$").ReplaceAllString(t,"");return strings.TrimSpace(t)
}
func (d *Downloader) fetchExtraAdultDetail(ctx context.Context,source,id string)(Drama,[]Chapter,error){
	source=canonicalProviderSource(source);if source==sourceSupJav{if canonical:=supjavCanonicalID(id);canonical!=""{id=canonical}};if !extraAdultValidID(source,id){return Drama{},nil,errors.New("作品識別碼無效")};base:=extraAdultBaseURL(source)
	var body,final string
	var e error
	for _,address:=range extraAdultDetailURLs(source,id) {
		referer:=base+"/"
		if parsed,parseErr:=url.Parse(address);parseErr==nil&&parsed.Host!=""{referer=parsed.Scheme+"://"+parsed.Host+"/"}
		body,final,e=extraAdultFetch(ctx,d,source,address,referer)
		if e==nil { break }
		if ctx.Err()!=nil { return Drama{},nil,ctx.Err() }
	}
	if e!=nil{return Drama{},nil,fmt.Errorf("%s 作品詳情讀取失敗：%w",extraAdultSourceName(source),e)}
	title:=extraAdultTitle(body,id);desc:=adultClean(adultMetaValue(body,"description"))
	coverCandidates:=extraAdultDetailCoverCandidates(body,base,source)
	// madou/ppp detail poster identity (Chen 2026-12-23 madou:
	// catalog poster normal, detail poster became another
	// work's): bound artwork only — og:image / twitter:image /
	// own video poster from the rail-stripped body; the scored
	// whole-page fallback harvested related-rail posters and,
	// as a strict poster-bound source, replaced the catalog
	// poster with the wrong work's.
	if source==sourceMadou||source==sourcePPP {
		coverCandidates=boundDetailCoverCandidates(body,xmorexStripAsideSections(xmorexStripRecommendationSections(body)),base)
	}
	cover:=""
	if len(coverCandidates)>0{cover=coverCandidates[0]}
	drama:=Drama{ID:providerDramaID(source,id),Source:source,SourceID:id,Title:truncate(title,512),Name:truncate(title,512),Desc:truncate(desc,12000),Intro:truncate(desc,12000),Cover:cover,CoverURL:cover,CoverCandidates:nativeCoverBackupAddresses(coverCandidates),ChannelName:extraAdultSourceName(source),CategoryName:extraAdultSourceName(source),TotalEpisode:1,EpisodeCount:1}
	ch:=Chapter{ID:providerChapterID(source,id,final),Source:source,Title:"正片",PageURL:final,Referer:final,VideoURL:"adult-page://"+final,CurrentEpisode:json.RawMessage("1")};return drama,[]Chapter{ch},nil
}
func extraAdultFrames(page, body, source string) []string {
	pattern := regexp.MustCompile("(?is)<iframe\\b[^>]*\\bsrc\\s*=\\s*(?:['\\x22]([^'\\x22]+)['\\x22]|([^\\s>]+))")
	seen := map[string]bool{}
	var result []string
	for _, match := range pattern.FindAllStringSubmatch(body, 16) {
		if len(match) < 3 { continue }
		raw := firstNonEmpty(match[1], match[2])
		address := adultResolvePlaybackURL(page, strings.TrimRight(raw, "/>"))
		if address == "" || adultSafeURL(page, address, source) == "" || seen[address] { continue }
		seen[address] = true
		result = append(result, address)
	}
	return result
}

func extraAdultFrame(page, body string) string {
	// Keep this helper provider-neutral: Madou and SupJav have their own
	// stricter host validation immediately after extracting the iframe URL.
	pattern := regexp.MustCompile("(?is)<iframe\\b[^>]*\\bsrc\\s*=\\s*(?:['\\x22]([^'\\x22]+)['\\x22]|([^\\s>]+))")
	match := pattern.FindStringSubmatch(body)
	if len(match) < 3 {
		return ""
	}
	raw := firstNonEmpty(match[1], match[2])
	return adultResolvePlaybackURL(page, strings.TrimRight(raw, "/>"))
}

func extraAdultPPPIsPreviewMediaURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return true
	}
	lowerPath := strings.ToLower(parsed.Path)
	for _, segment := range strings.Split(lowerPath, "/") {
		switch strings.TrimSpace(segment) {
		case "preview", "previews", "trailer", "trailers", "teaser", "teasers", "sample", "samples", "thumb", "thumbnail":
			return true
		}
	}
	base := strings.ToLower(path.Base(lowerPath))
	for _, marker := range []string{"preview", "trailer", "teaser", "sample"} {
		if strings.Contains(base, marker) {
			return true
		}
	}
	query := parsed.Query()
	for key, values := range query {
		normalizedKey := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
		if normalizedKey == "preview" || normalizedKey == "is_preview" || normalizedKey == "teaser" {
			for _, value := range values {
				switch strings.ToLower(strings.TrimSpace(value)) {
				case "1", "true", "yes", "preview", "teaser":
					return true
				}
			}
		}
	}
	return false
}

type extraAdultPPPStreamRoute struct {
	address, referer string
	lowResolution    bool
}

func extraAdultPPPPreferFullStreams(routes []extraAdultPPPStreamRoute) {
	sort.SliceStable(routes, func(i, j int) bool {
		return !routes[i].lowResolution && routes[j].lowResolution
	})
}

// PPP occasionally exposes a short, low-resolution teaser before the actual
// player stream. Keep these URLs as a last-resort fallback, but never let a
// 180p/240p rendition outrank a normal-resolution stream.
func extraAdultPPPLowResolutionMediaURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return true
	}
	qualityPattern := regexp.MustCompile(`(?i)(?:^|[^0-9])(144|180|240)(?:p|[^0-9]|$)`)
	if qualityPattern.MatchString(parsed.Path) {
		return true
	}
	for key, values := range parsed.Query() {
		switch strings.ToLower(strings.ReplaceAll(key, "-", "_")) {
		case "quality", "resolution", "definition", "height", "video_height":
			for _, value := range values {
				value = strings.ToLower(strings.TrimSpace(value))
				value = strings.TrimSuffix(value, "p")
				if height, parseErr := strconv.Atoi(value); parseErr == nil && height > 0 && height <= 240 {
					return true
				}
			}
		}
	}
	return false
}

func extraAdultPPPStreamURLs(body, page string) []string {
	body = strings.NewReplacer("\\/", "/", "\\u002F", "/", "\\u0026", "&").Replace(html.UnescapeString(body))
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`(?is)\b(?:var|let|const)\s+(?:stream|m3u8|videoUrl|video_url|url|file|hls|backup|backup_url)\s*=\s*['"]([^'"]+)['"]`),
		regexp.MustCompile(`(?is)['"](?:m3u8|hls|file|url|videoUrl|video_url|backup|backup_url)['"]\s*:\s*['"]([^'"]+)['"]`),
		regexp.MustCompile(`(?is)\b(?:src|file|url|backup|backup_url|stream|m3u8|hls)\s*:\s*['"]([^'"]+)['"]`),
	}
	candidates := make([]string, 0, 24)
	for _, pattern := range patterns {
		for _, match := range pattern.FindAllStringSubmatch(body, 64) {
			if len(match) > 1 { candidates = append(candidates, match[1]) }
		}
	}
	tagPattern := regexp.MustCompile(`(?is)<(?:video|source)\b[^>]*>`)
	for _, tag := range tagPattern.FindAllString(body, 64) {
		if raw := firstNonEmpty(adultAttribute(tag, "src"), adultAttribute(tag, "data-src")); raw != "" { candidates = append(candidates, raw) }
	}
	directPattern := regexp.MustCompile(`(?i)https?://[^"'<>[:space:]\\]+?\.(?:m3u8|mp4)(?:\?[^"'<>[:space:]\\]*)?`)
	candidates = append(candidates, directPattern.FindAllString(body, 128)...)
	seen := map[string]bool{}
	var result []string
	for _, raw := range candidates {
		media := adultResolvePlaybackURL(page, strings.TrimRight(strings.TrimSpace(raw), "),;]}"))
		parsed, err := url.Parse(media)
		if err != nil || !isProviderHTTPMediaURL(media) || parsed.User != nil { continue }
		mediaPath := strings.ToLower(parsed.Path)
		if !strings.Contains(mediaPath, "/stream/") || !strings.HasSuffix(mediaPath, ".m3u8") ||
			extraAdultPPPIsPreviewMediaURL(media) || seen[media] { continue }
		seen[media] = true
		result = append(result, media)
		if len(result) >= 16 { break }
	}
	return result
}
func extraAdultPPPStreamURL(body, page string) string {
	candidates := extraAdultPPPStreamURLs(body, page)
	if len(candidates) == 0 { return "" }
	return candidates[0]
}

// pppFrameResult is one fetched iframe page, kept in frame order so route
// preference does not depend on network completion order.
type pppFrameResult struct {
	body string
	url  string
	ok   bool
}

// fetchPPPFrames fetches iframe pages in parallel (phase 11: serial iframe
// chasing dominated ppp resolve time) and cancels the rest as soon as
// enoughPreferred reports that the pages seen so far already expose at
// least two full (non-preview, non-low-resolution) streams.
func (d *Downloader) fetchPPPFrames(ctx context.Context, frames []string, referer string, enoughPreferred func([]pppFrameResult) bool) []pppFrameResult {
	results := make([]pppFrameResult, len(frames))
	if len(frames) == 0 {
		return results
	}
	fetchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type outcome struct {
		index int
		body  string
		url   string
		err   error
	}
	outcomes := make(chan outcome, len(frames))
	semaphore := make(chan struct{}, 4)
	for index, frame := range frames {
		go func(index int, frame string) {
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-fetchCtx.Done():
				outcomes <- outcome{index: index, err: fetchCtx.Err()}
				return
			}
			body, finalURL, err := extraAdultFetch(fetchCtx, d, sourcePPP, frame, referer)
			outcomes <- outcome{index: index, body: body, url: finalURL, err: err}
		}(index, frame)
	}
	for received := 0; received < len(frames); received++ {
		result := <-outcomes
		if result.err == nil {
			results[result.index] = pppFrameResult{body: result.body, url: result.url, ok: true}
			if enoughPreferred != nil && enoughPreferred(results) {
				cancel()
				// Drain so no goroutine outlives the resolve; canceled
				// fetches return promptly.
				for received++; received < len(frames); received++ {
					extra := <-outcomes
					if extra.err == nil {
						results[extra.index] = pppFrameResult{body: extra.body, url: extra.url, ok: true}
					}
				}
				break
			}
		}
		if ctx.Err() != nil {
			cancel()
		}
	}
	return results
}

func (d *Downloader) resolveExtraAdultPPPStreams(ctx context.Context, body, page string) ([]providerMedia, error) {
	var routes []extraAdultPPPStreamRoute
	seen := map[string]bool{}
	add := func(address, referer string) {
		address = strings.TrimSpace(address)
		parsed, err := url.Parse(address)
		if err != nil || !isProviderHTTPMediaURL(address) || parsed.User != nil ||
			!strings.Contains(strings.ToLower(parsed.Path), "/stream/") ||
			!strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") ||
			extraAdultPPPIsPreviewMediaURL(address) || seen[address] {
			return
		}
		seen[address] = true
		routes = append(routes, extraAdultPPPStreamRoute{
			address: address, referer: referer,
			lowResolution: extraAdultPPPLowResolutionMediaURL(address),
		})
	}
	preferredRouteCount := func() int {
		count := 0
		for _, candidate := range routes {
			if !candidate.lowResolution {
				count++
			}
		}
		return count
	}
	pageCandidates := func(sourceBody, sourcePage string) []string {
		candidates := extraAdultPPPStreamURLs(sourceBody, sourcePage)
		if len(candidates) == 0 {
			if candidate := extraAdultHLS(sourceBody, sourcePage); candidate != "" {
				candidates = append(candidates, candidate)
			}
		}
		return candidates
	}
	addPage := func(sourceBody, sourcePage string) {
		for _, address := range pageCandidates(sourceBody, sourcePage) {
			add(address, sourcePage)
		}
	}
	// Count preferred streams a set of fetched pages would add, without
	// mutating routes, for the early-stop check during parallel fetching.
	enoughPreferred := func(pages []pppFrameResult) bool {
		if preferredRouteCount() >= 2 {
			return true
		}
		counted := map[string]bool{}
		count := preferredRouteCount()
		for _, candidate := range routes {
			counted[candidate.address] = true
		}
		for _, fetched := range pages {
			if !fetched.ok {
				continue
			}
			for _, address := range pageCandidates(fetched.body, fetched.url) {
				address = strings.TrimSpace(address)
				parsed, err := url.Parse(address)
				if err != nil || counted[address] || extraAdultPPPIsPreviewMediaURL(address) ||
					extraAdultPPPLowResolutionMediaURL(address) ||
					!strings.Contains(strings.ToLower(parsed.Path), "/stream/") ||
					!strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") {
					continue
				}
				counted[address] = true
				count++
				if count >= 2 {
					return true
				}
			}
		}
		return false
	}
	addPage(body, page)
	// Two proven full streams are enough for playback + failover; chasing
	// every remaining iframe only added seconds.
	if preferredRouteCount() < 2 {
		frames := extraAdultFrames(page, body, sourcePPP)
		fetched := d.fetchPPPFrames(ctx, frames, page, enoughPreferred)
		var nestedFrames []string
		nestedReferers := map[string]string{}
		for index, result := range fetched {
			if !result.ok {
				continue
			}
			beforePreferred := preferredRouteCount()
			addPage(result.body, result.url)
			// A short 180p preview must not stop the parser from following
			// the actual player iframe (and its nested iframe) to the full
			// stream.
			if preferredRouteCount() == beforePreferred && preferredRouteCount() < 2 {
				for _, nestedFrame := range extraAdultFrames(result.url, result.body, sourcePPP) {
					if _, exists := nestedReferers[nestedFrame]; !exists {
						nestedReferers[nestedFrame] = result.url
						nestedFrames = append(nestedFrames, nestedFrame)
					}
				}
			}
			_ = index
		}
		if preferredRouteCount() < 2 && len(nestedFrames) > 0 {
			// Nested frames may sit behind different referers; fetch them
			// in parallel grouped by referer (usually a single group).
			groups := map[string][]string{}
			var groupOrder []string
			for _, frame := range nestedFrames {
				referer := nestedReferers[frame]
				if _, exists := groups[referer]; !exists {
					groupOrder = append(groupOrder, referer)
				}
				groups[referer] = append(groups[referer], frame)
			}
			for _, referer := range groupOrder {
				if preferredRouteCount() >= 2 {
					break
				}
				for _, result := range d.fetchPPPFrames(ctx, groups[referer], referer, enoughPreferred) {
					if result.ok {
						addPage(result.body, result.url)
					}
				}
			}
		}
	}
	if len(routes) == 0 {
		return nil, errors.New("PPP 頁面沒有找到完整的 /stream/ HLS 播放清單（已略過預覽影片）")
	}
	// Keep real streams first and reserve 144p/180p/240p renditions for
	// fallback only when the page exposes no better stream.
	extraAdultPPPPreferFullStreams(routes)
	media := make([]providerMedia, 0, len(routes))
	for _, candidate := range routes {
		credentials := &providerMediaCredentials{referer: candidate.referer, userAgent: adultUserAgent}
		media = append(media, providerMedia{
			URL: candidate.address, Referer: candidate.referer,
			credentials: credentials, StandardHTTP: runtime.GOOS == "android",
		})
	}
	return media, nil
}

func (d *Downloader) resolveExtraAdultPPPStream(ctx context.Context, body, page string) (string, string, error) {
	routes, err := d.resolveExtraAdultPPPStreams(ctx, body, page)
	if err != nil { return "", page, err }
	return routes[0].URL, routes[0].Referer, nil
}

func extraAdultHLS(body,page string)string{
	body=strings.ReplaceAll(body,"\\/","/")
	patterns:=[]*regexp.Regexp{regexp.MustCompile("(?i)setVideoHLS\\s*\\(\\s*['\\x22]([^'\\x22]+)['\\x22]"),regexp.MustCompile("(?i)\\bvar\\s+m3u8\\s*=\\s*['\\x22]([^'\\x22]+)['\\x22]"),regexp.MustCompile("(?i)['\\x22](?:m3u8|hls|file)['\\x22]\\s*:\\s*['\\x22]([^'\\x22]*\\.m3u8[^'\\x22]*)['\\x22]")}
	for _,p:=range patterns{m:=p.FindStringSubmatch(body);if len(m)>1{if v:=adultResolvePlaybackURL(page,m[1]);v!=""{return v}}};if m:=adultM3U8Pattern.FindString(body);m!=""{return adultResolvePlaybackURL(page,m)};return ""
}
// resolveMadouMedia resolves the dash share page to a playlist (phase 11).
// A playlist 404/410 usually means the share token rotated: re-fetch the
// share page once for a fresh token and retry, instead of failing with no
// fallback. Playlist validation is capped at 8s x2 by
// webProviderPreparePolicy, and transient segment failures retry in-stream.
func (d *Downloader) resolveMadouMedia(ctx context.Context, frame, referer string) (providerMedia, error) {
	parsed, err := url.Parse(frame)
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Hostname(), "dash.madou.club") || parsed.User != nil {
		return providerMedia{}, errors.New("madou 播放器分享網址無效")
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		share, shareURL, fetchErr := extraAdultFetch(ctx, d, sourceMadou, frame, referer)
		if fetchErr != nil {
			return providerMedia{}, fetchErr
		}
		token := ""
		if match := regexp.MustCompile(`(?i)\bvar\s+token\s*=\s*['"]([^'"]*)['"]`).FindStringSubmatch(share); len(match) > 1 {
			token = match[1]
		}
		media := ""
		if match := regexp.MustCompile(`(?i)\bvar\s+m3u8\s*=\s*['"]([^'"]+)['"]`).FindStringSubmatch(share); len(match) > 1 {
			media = adultResolvePlaybackURL(shareURL, match[1])
		}
		if media == "" {
			if match := regexp.MustCompile(`(?i)['"](/videos/[^'"]+\.m3u8[^'"]*)['"]`).FindStringSubmatch(share); len(match) > 1 {
				media = adultResolvePlaybackURL(madouDashBaseURL+"/", match[1])
			}
		}
		if media == "" {
			return providerMedia{}, errors.New("madou 分享頁沒有提供 HLS 播放網址")
		}
		if token != "" {
			if mediaURL, parseErr := url.Parse(media); parseErr == nil {
				query := mediaURL.Query()
				if query.Get("token") == "" {
					query.Set("token", token)
					mediaURL.RawQuery = query.Encode()
					media = mediaURL.String()
				}
			}
		}
		credentials := &providerMediaCredentials{referer: shareURL, userAgent: adultUserAgent}
		prepared, prepareErr := d.prepareWebProviderMedia(ctx, providerMedia{
			URL: media, Referer: shareURL, credentials: credentials,
			StandardHTTP: runtime.GOOS == "android", retryTransientSegments: true,
		}, sourceMadou, "madou")
		if prepareErr == nil {
			return prepared, nil
		}
		lastErr = prepareErr
		var statusErr *playlistHTTPStatusError
		if attempt == 0 && errors.As(prepareErr, &statusErr) &&
			(statusErr.status == http.StatusNotFound || statusErr.status == http.StatusGone) &&
			ctx.Err() == nil {
			continue // fresh share page, fresh token
		}
		return providerMedia{}, prepareErr
	}
	return providerMedia{}, lastErr
}
func (d *Downloader) resolveExtraAdultMedia(ctx context.Context,task Task)(providerMedia,error){
	source,id,ok:=splitProviderDramaID(task.DramaID);prefix:=providerChapterID(source,id,"")
	if ok && source==sourceSupJav {
		// Stale episode identity (older catalog/cache shape) must not
		// dead-end on a manual-refresh message: canonicalize the work
		// identity, accept a chapter bound to either shape, and when
		// neither binds, re-parse the detail once (bounded) and play
		// from the fresh chapter bound to the same work.
		canonical:=supjavCanonicalID(id)
		if canonical==""{return providerMedia{},errors.New("進階片源分集資訊無效，請重新整理")}
		canonicalPrefix:=providerChapterID(source,canonical,"")
		if !strings.HasPrefix(task.Chapter.ID,prefix) && !strings.HasPrefix(task.Chapter.ID,canonicalPrefix) {
			_,freshChapters,detailErr:=d.fetchExtraAdultDetail(ctx,source,canonical)
			if detailErr!=nil{return providerMedia{},detailErr}
			if len(freshChapters)==0||!supjavChaptersBound(canonical,freshChapters){return providerMedia{},errors.New("進階片源分集資訊無效，請重新整理")}
			task.Chapter=freshChapters[0]
		}
		if task.Chapter.PageURL=="" && strings.HasPrefix(task.Chapter.ID,prefix) && !strings.HasPrefix(task.Chapter.ID,canonicalPrefix) { task.Chapter.PageURL=strings.TrimPrefix(task.Chapter.ID,prefix) }
		id=canonical;prefix=canonicalPrefix
	} else if !ok||!extraAdultValidID(source,id)||!strings.HasPrefix(task.Chapter.ID,prefix){return providerMedia{},errors.New("進階片源分集資訊無效，請重新整理")}
	userAgent:=extraAdultUserAgent(source)
	base:=extraAdultBaseURL(source);page:=firstNonEmpty(task.Chapter.PageURL,strings.TrimPrefix(task.Chapter.ID,prefix));if page==""{page=extraAdultDetailURL(source,id)};body,final,e:=extraAdultFetchWithUserAgent(ctx,d,source,page,base+"/",userAgent);if e!=nil{return providerMedia{},fmt.Errorf("%s 播放頁讀取失敗：%w",extraAdultSourceName(source),e)}
	switch source{
	case sourcePPP:
		routes, resolveErr := d.resolveExtraAdultPPPStreams(ctx, body, final)
		if resolveErr != nil {
			return providerMedia{}, resolveErr
		}
		primary := routes[0]
		primary.Variants = append([]providerMedia(nil), routes[1:]...)
		return d.prepareWebProviderMediaWithFallback(ctx, primary, sourcePPP, "PPP")
	case sourceMadou:
		frame := extraAdultFrame(final, body)
		return d.resolveMadouMedia(ctx, frame, final)
	case sourceSupJav:
		media:=extraAdultHLS(body,final);referer:=final
		if media==""{
			var lastErr error
			for _,frame:=range extraAdultFrames(final,body,source){
				u,err:=url.Parse(frame);if err!=nil||u.Scheme!="https"||u.User!=nil{continue}
				embed,eu,err:=extraAdultFetch(ctx,d,source,frame,final);if err!=nil{lastErr=err;continue}
				media=extraAdultHLS(embed,eu);referer=eu
				if media==""{if m:=regexp.MustCompile("(?is)window\\.PLAYER_CONFIG\\s*=\\s*(\\{[\\s\\S]*?\\})\\s*;").FindStringSubmatch(embed);len(m)>1{var cfg map[string]any;if json.Unmarshal([]byte(m[1]),&cfg)==nil{for _,k:=range []string{"m3u8","url","hls","file"}{if s,ok:=cfg[k].(string);ok{media=adultResolvePlaybackURL(eu,s);if media!=""{break}}}}}}
				if media!=""{break}
			}
			if media==""&&lastErr!=nil{return providerMedia{},lastErr}
		}
		if media==""{return providerMedia{},errors.New("SupJav 播放器沒有提供 HLS 網址")}
		cred:=&providerMediaCredentials{referer:referer,userAgent:adultUserAgent};return d.prepareWebProviderMedia(ctx,providerMedia{URL:media,Referer:referer,credentials:cred,StandardHTTP:runtime.GOOS=="android"},sourceSupJav,"SupJav")
	}
	return providerMedia{},errors.New("不支援的進階片源")
}

package core

import (
	"context"
	"encoding/json"
	"html"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	htmlnet "golang.org/x/net/html"
)

const (
	ikanbotBaseURL = "https://admin-api.aikanbot.com"
	ikanbotUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	ikanbotPageSize = 36
	ikanbotMaxLines = 40
)

var ikanbotCategories = []nativeCategory{
	{ID:"movie-热门",Name:"熱門電影"},
	{ID:"tv-热门",Name:"熱門影集"},
	{ID:"tv-国产剧",Name:"中國劇"},
	{ID:"tv-日剧",Name:"日劇"},
	{ID:"tv-韩剧",Name:"韓劇"},
	{ID:"tv-美剧",Name:"美劇"},
	{ID:"tv-英剧",Name:"英劇"},
	{ID:"tv-港剧",Name:"港劇"},
	{ID:"tv-日本动画",Name:"日本動畫"},
	{ID:"tv-综艺",Name:"綜藝"},
	{ID:"tv-纪录片",Name:"紀錄片"},
}

type ikanbotLine struct {
	Flag string
	Episodes []ikanbotEpisode
}
type ikanbotEpisode struct {
	Name string
	URL string
	Order int
}

func validIkanbotCategory(category string) bool {
	if category=="" { return true }
	for _, item:=range ikanbotCategories { if item.ID==category { return true } }
	return false
}
func fetchIkanbotPage(ctx context.Context,d *Downloader,address,referer string)(*htmlnet.Node,string,string,error){
	ctx=context.WithValue(ctx,providerTextUserAgentKey{},ikanbotUserAgent)
	responses:=&playbackResponseURLs{}
	ctx=context.WithValue(ctx,playbackResponseURLsKey{},responses)
	body,err:=d.fetchProviderText(ctx,address,firstNonEmpty(referer,ikanbotBaseURL+"/"))
	if err!=nil{return nil,"",address,err}
	if actual,ok:=responses.values.Load(address);ok{if value,valid:=actual.(string);valid&&value!=""{address=value}}
	if len(body)>4<<20{return nil,"",address,errors.New("愛看機器人頁面過大")}
	doc,err:=htmlnet.Parse(strings.NewReader(body))
	return doc,body,address,err
}
func ikanbotNumericID(value string)bool{return regexp.MustCompile("^[0-9]{1,12}$").MatchString(strings.TrimSpace(value))&&strings.TrimSpace(value)!="0"}
func ikanbotCategoryPath(page int,category string)(string,error){
	if !validIkanbotCategory(category)||page<1||page>100000{return "",errors.New("愛看機器人分類或頁碼無效")}
	if category==""{category=ikanbotCategories[0].ID}
	if page==1{return "/hot/index-"+category+".html",nil}
	return fmt.Sprintf("/hot/index-%s-p-%d.html",category,page),nil
}
// ikanbotCoverAddressUsable rejects site chrome (SVG icons, logo paths)
// that detail pages mix into their <img> list; neither is a poster and
// the native cover validator cannot decode SVG.
func ikanbotCoverAddressUsable(address string) bool {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed == nil {
		return false
	}
	path := strings.ToLower(parsed.Path)
	if strings.HasSuffix(path, ".svg") {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if strings.Contains(segment, "logo") {
			return false
		}
	}
	return true
}

// ikanbotCoverVariants rewrites Douban's img9 CDN host to img3 (img9
// frequently resets poster requests) and keeps the original address
// as the next candidate.
func ikanbotCoverVariants(address string) []string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed == nil ||
		!strings.EqualFold(parsed.Hostname(), "img9.doubanio.com") {
		return []string{address}
	}
	rewritten := *parsed
	rewritten.Host = "img3.doubanio.com"
	if parsed.Port() != "" {
		rewritten.Host += ":" + parsed.Port()
	}
	return []string{rewritten.String(), address}
}

func ikanbotImageCandidates(node *htmlnet.Node, pageURL string) []string {
	if node == nil {
		return nil
	}
	seen := map[string]bool{}
	var result []string
	add := func(raw string) {
		raw = strings.TrimSpace(html.UnescapeString(raw))
		if raw == "" || providerCoverLooksLikePlaceholder(raw) ||
			strings.HasPrefix(strings.ToLower(raw), "data:") ||
			strings.HasPrefix(strings.ToLower(raw), "blob:") {
			return
		}
		address := resolveProviderURL(pageURL, raw)
		if !isProviderHTTPMediaURL(address) || !ikanbotCoverAddressUsable(address) {
			return
		}
		for _, variant := range ikanbotCoverVariants(address) {
			if seen[variant] {
				continue
			}
			seen[variant] = true
			result = append(result, variant)
		}
	}
	// Posters may be on an <img>, its source element, or a wrapper with a
	// CSS background/data-bg. Walk the selected card subtree instead of only
	// reading the first <img> node.
	nodes := []*htmlnet.Node{node}
	nodes = append(nodes, providerHTMLNodes(node, func(candidate *htmlnet.Node) bool {
		return candidate.Type == htmlnet.ElementNode
	})...)
	for _, attribute := range []string{
		"data-original", "data-original-src", "data-src", "data-lazy-src",
		"data-lazyload", "data-image", "data-url", "data-bg", "data-background",
	} {
		for _, candidate := range nodes {
			add(providerHTMLAttr(candidate, attribute))
		}
	}
	for _, attribute := range []string{"data-srcset", "data-lazy-srcset", "srcset"} {
		for _, candidate := range nodes {
			for _, entry := range strings.Split(providerHTMLAttr(candidate, attribute), ",") {
				fields := strings.Fields(strings.TrimSpace(entry))
				if len(fields) > 0 {
					add(fields[0])
				}
			}
		}
	}
	for _, candidate := range nodes {
		if style := providerHTMLAttr(candidate, "style"); style != "" {
			for _, address := range providerCSSImageAddresses(style, pageURL) {
				add(address)
			}
		}
	}
	// Standard src is deliberately last; CMS cards often put a spinner there
	// while the real art is available in data-srcset or a CSS background.
	for _, candidate := range nodes {
		if candidate.Data == "img" || candidate.Data == "source" || candidate.Data == "video" {
			add(providerHTMLAttr(candidate, "src"))
		}
	}
	return result
}

func ikanbotImage(node *htmlnet.Node, pageURL string) string {
	candidates := ikanbotImageCandidates(node, pageURL)
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0]
}

func ikanbotFindCard(root *htmlnet.Node)[]*htmlnet.Node{
	return providerHTMLNodes(root,func(n *htmlnet.Node)bool{return n.Type==htmlnet.ElementNode&&providerHTMLClass(n,"item")})
}
func ikanbotCardIDFromHref(raw string)string{
	u,err:=url.Parse(strings.TrimSpace(raw))
	if err!=nil{return ""}
	if u.IsAbs(){
		host:=strings.ToLower(u.Hostname())
		if host!="ikanbot.com"&&host!="www.ikanbot.com"&&host!="v.ikanbot.com"&&host!="v.aikanbot.com"&&host!="admin-api.aikanbot.com"{return ""}
	}
	m:=regexp.MustCompile("^/play/([0-9]{1,12})(?:/|$)").FindStringSubmatch(u.Path)
	if len(m)<2||!ikanbotNumericID(m[1]){return ""}
	return m[1]
}

func ikanbotFirstImage(root *htmlnet.Node)*htmlnet.Node{
	if root==nil{return nil}
	for _,node:=range providerHTMLNodes(root,func(n *htmlnet.Node)bool{return n.Type==htmlnet.ElementNode&&n.Data=="img"}){
		if ikanbotImage(node,ikanbotBaseURL+"/")!=""{return node}
	}
	return nil
}

func ikanbotParseCards(root *htmlnet.Node,pageURL,category string)[]Drama{
	out:=[]Drama{};seen:=map[string]bool{}
	anchors:=providerHTMLNodes(root,func(n *htmlnet.Node)bool{
		return n.Type==htmlnet.ElementNode&&n.Data=="a"&&ikanbotCardIDFromHref(providerHTMLAttr(n,"href"))!=""
	})
	for _,anchor:=range anchors{
		id:=ikanbotCardIDFromHref(providerHTMLAttr(anchor,"href"))
		if id==""||seen[id]{continue}
		var image *htmlnet.Node
		var posterRoot *htmlnet.Node
		// Current iKanBot templates put the poster inside the title link. Older
		// layouts may place it in a sibling image or on the card's CSS background.
		for current, depth := anchor, 0; current != nil && depth < 4 && posterRoot == nil; current, depth = current.Parent, depth+1 {
			image = ikanbotFirstImage(current)
			if image != nil {
				posterRoot = current
				break
			}
			if len(ikanbotImageCandidates(current, pageURL)) > 0 {
				posterRoot = current
			}
		}
		title:=providerHTMLPlainText(providerHTMLAttr(anchor,"title"))
		if title==""&&image!=nil{title=providerHTMLPlainText(providerHTMLAttr(image,"alt"))}
		if title==""{title=providerHTMLPlainText(providerHTMLText(anchor))}
		if title==""{
			for current,depth:=anchor.Parent,0;current!=nil&&depth<3;current,depth=current.Parent,depth+1{
				for _,node:=range providerHTMLNodes(current,func(n *htmlnet.Node)bool{
					return n.Type==htmlnet.ElementNode&&(n.Data=="h3"||n.Data=="h4"||n.Data=="p")
				}){
					title=providerHTMLPlainText(providerHTMLText(node))
					if title!=""{break}
				}
				if title!=""{break}
			}
		}
		if title==""{continue}
		coverRoot := posterRoot
		if coverRoot == nil {
			coverRoot = image
		}
		coverCandidates := ikanbotImageCandidates(coverRoot, pageURL)
		cover := ""
		if len(coverCandidates) > 0 {
			cover = coverCandidates[0]
		}
		seen[id]=true
		kind:=ikanbotCategoryKind(category);episodes:=0;if kind=="電影"{episodes=1};out=append(out,Drama{ID:providerDramaID(sourceIkanBot,id),Source:sourceIkanBot,SourceID:id,Title:truncate(title,512),Name:truncate(title,512),Cover:cover,CoverURL:cover,CoverCandidates:append([]string(nil),coverCandidates[1:]...),ChannelName:"愛看機器人",CategoryName:kind,TotalEpisode:episodes,EpisodeCount:episodes})
		if len(out)>=500{break}
	}
	return out
}
func ikanbotCategoryKind(category string) string {
	switch strings.TrimSpace(category) {
	case "movie-熱門":
		return "電影"
	case "tv-日本动画":
		return "動漫"
	case "tv-综艺":
		return "綜藝"
	case "tv-纪录片":
		return "紀錄片"
	case "tv-韩剧":
		return "韓劇"
	case "tv-日剧":
		return "日劇"
	case "tv-美剧", "tv-英剧":
		return "劇集"
	case "tv-港剧":
		return "港劇"
	case "tv-国产剧":
		return "陸劇"
	case "tv-热门":
		return "電視劇"
	default:
		if strings.HasPrefix(category, "movie-") {
			return "電影"
		}
		return "電視劇"
	}
}
func ikanbotParseSearch(root *htmlnet.Node,pageURL string)[]Drama{
	if items:=ikanbotParseCards(root,pageURL,"");len(items)>0{return items}
	out:=[]Drama{};seen:=map[string]bool{}
	blocks:=providerHTMLNodes(root,func(n *htmlnet.Node)bool{return n.Type==htmlnet.ElementNode&&providerHTMLClass(n,"media")})
	for _,block:=range blocks{
		var anchor,image *htmlnet.Node
		for _,node:=range providerHTMLNodes(block,func(n *htmlnet.Node)bool{return n.Type==htmlnet.ElementNode&&n.Data=="a"&&providerHTMLClass(n,"title-text")}){if regexp.MustCompile("^/play/[0-9]{1,12}").MatchString(providerHTMLAttr(node,"href")){anchor=node;break}}
		if anchor==nil{continue}
		m:=regexp.MustCompile("^/play/([0-9]{1,12})").FindStringSubmatch(providerHTMLAttr(anchor,"href"));if len(m)<2||seen[m[1]]{continue}
		title:=providerHTMLText(anchor)
		for _,node:=range providerHTMLNodes(block,func(n *htmlnet.Node)bool{return n.Type==htmlnet.ElementNode&&n.Data=="img"}){image=node;break}
		if title==""&&image!=nil{title=providerHTMLAttr(image,"alt")}
		title=providerHTMLPlainText(title);if title==""{continue};seen[m[1]]=true
		coverCandidates := ikanbotImageCandidates(block, pageURL)
		cover := ""
		if len(coverCandidates) > 0 { cover = coverCandidates[0] }
		out=append(out,Drama{ID:providerDramaID(sourceIkanBot,m[1]),Source:sourceIkanBot,SourceID:m[1],Title:truncate(title,512),Name:truncate(title,512),Cover:cover,CoverURL:cover,CoverCandidates:append([]string(nil),coverCandidates[1:]...),ChannelName:"愛看機器人",CategoryName:"電視劇"})
		if len(out)>=100{break}
	}
	return out
}
// fetchIkanbotCatalogPage retries a canonical-title search with
// site-side aliases （搜尋信號2，站方叫第二個訊號） when the
// canonical query finds nothing.
func (d *Downloader) fetchIkanbotCatalogPage(ctx context.Context,page int,category,query string)([]Drama,bool,error){
	items,hasMore,err:=d.fetchIkanbotCatalogQuery(ctx,page,category,query)
	if (err!=nil||len(items)==0)&&page==1&&query!=""{
		for _,alias:=range titleSearchAliases(query){
			aliasItems,aliasMore,aliasErr:=d.fetchIkanbotCatalogQuery(ctx,page,category,alias)
			if aliasErr==nil&&len(aliasItems)>0{return aliasItems,aliasMore,nil}
		}
	}
	return items,hasMore,err
}
func (d *Downloader) fetchIkanbotCatalogQuery(ctx context.Context,page int,category,query string)([]Drama,bool,error){
	var path string;var err error
	if strings.TrimSpace(query)!=""{
		if len([]rune(query))>256{return nil,false,errors.New("愛看機器人搜尋關鍵字過長")}
		path="/search?q="+url.QueryEscape(strings.TrimSpace(query));if page>1{return []Drama{},false,nil}
	}else{path,err=ikanbotCategoryPath(page,category);if err!=nil{return nil,false,err}}
	doc,body,final,err:=fetchIkanbotPage(ctx,d,ikanbotBaseURL+path,ikanbotBaseURL+"/");if err!=nil{return nil,false,fmt.Errorf("愛看機器人目錄讀取失敗：%w",err)}
	var items []Drama
	if strings.TrimSpace(query)!=""{items=ikanbotParseSearch(doc,final)}else{items=ikanbotParseCards(doc,final,category)}
	// Cards carry no count: bounded detail backfill (movie cards
	// already 1; a detail with chapters but display count 0 is a
	// movie whose language choices are not episodes).
	enrichCatalogEpisodeCounts(ctx,sourceIkanBot,items,d.ikanbotDetailEpisodeCount)
	if strings.TrimSpace(query)!=""{return items,false,nil}
	maxPage:=page
	re:=regexp.MustCompile("-p-([0-9]+)\\.html")
	for _,m:=range re.FindAllStringSubmatch(body,-1){if len(m)>1{if n,e:=strconv.Atoi(m[1]);e==nil&&n>maxPage&&n<100000{maxPage=n}}}
	more:=maxPage>page||len(items)>=ikanbotPageSize
	return items,more,nil
}
// ikanbotDetailEpisodeCount proves a card's episode count from
// its detail: the stated total, or 1 for a movie whose chapters
// are language choices (display count 0). Shared by the catalog
// backfill and the cached-catalog background heal; a failure
// keeps the count unknown, never fabricated.
func (d *Downloader) ikanbotDetailEpisodeCount(ctx context.Context,sourceID string)(int,error){
	detail,chapters,err:=d.fetchIkanbotDetail(ctx,sourceID)
	if err!=nil{return 0,err}
	if count:=nunuyyDramaEpisodeCount(detail);count>0{return count,nil}
	if len(chapters)>0{return 1,nil}
	return 0,nil
}
func ikanbotInput(root *htmlnet.Node,id string)string{
	for _,n:=range providerHTMLNodes(root,func(n *htmlnet.Node)bool{return n.Type==htmlnet.ElementNode&&n.Data=="input"&&providerHTMLAttr(n,"id")==id}){return strings.TrimSpace(providerHTMLAttr(n,"value"))}
	return ""
}
func ikanbotSignToken(currentID,token string)string{
	if len(currentID)<4||len(token)<16{return ""}
	tail:=currentID[len(currentID)-4:];rest:=token;var out strings.Builder
	for _,digit:=range tail{if digit<'0'||digit>'9'{return ""};start:=int(digit-'0')%3+1;if start+8>len(rest){return ""};out.WriteString(rest[start:start+8]);rest=rest[start+8:]}
	return out.String()
}
var ikanbotResolutionLabel = regexp.MustCompile("(?i)(?:^|[^0-9])(4320|2160|1440|1080|720|576|540|480|360|240|180|144)(?:[^0-9]|$)")
var ikanbot4KLabel = regexp.MustCompile("(?i)(?:^|[^0-9a-z])4k(?:[^0-9a-z]|$)")

func ikanbotQuality(flag string) int {
	if m := ikanbotResolutionLabel.FindStringSubmatch(flag); len(m)>1 {
		n,_:=strconv.Atoi(m[1])
		return n
	}
	if ikanbot4KLabel.MatchString(flag) { return 2160 }
	return 0
}
func ikanbotQualityOnlyLabel(name string) bool {
	value := strings.ToLower(strings.TrimSpace(name))
	value = strings.NewReplacer(" ", "", "-", "", "_", "").Replace(value)
	if regexp.MustCompile("^(?:(?:標清|标清|高清|超清|超高清|藍光|蓝光|sd|hd|fhd|uhd))?(?:4320|2160|1440|1080|720|576|540|480|360|240|180|144)(?:p|集|話|话|期)?(?:(?:標清|标清|高清|超清|超高清|藍光|蓝光))?$").MatchString(value) {
		return true
	}
	switch value {
	case "標清", "标清", "高清", "超清", "超高清", "藍光", "蓝光", "sd", "hd", "fhd", "uhd", "4k":
		return true
	default:
		return false
	}
}

// ikanbotEpisodeOrder extracts an explicit episode number from a name.
// Date-named variety episodes must not become fake episode numbers:
// "20260905回顾特辑" is not episode 2026, "260905回顾特辑" is not
// episode 2609 and "第20220101期" is not episode 2022. Digit runs
// longer than four digits are dates/serials, and a bare four-digit
// year (1900-2099) is a year, so both fall back to the position.
func ikanbotEpisodeOrder(name string, fallback int) int {
	patterns := []*regexp.Regexp{
		regexp.MustCompile("(?i)第\\s*0*([0-9]+)\\s*[集話话期]"),
		regexp.MustCompile("(?i)\\b(?:ep?|episode)\\s*0*([0-9]+)\\b"),
	}
	for _, pattern := range patterns {
		if match := pattern.FindStringSubmatch(name); len(match) > 1 {
			if len(match[1]) > 4 {
				continue
			}
			if order, err := strconv.Atoi(match[1]); err == nil && order > 0 && order < 100000 {
				return order
			}
		}
	}
	if ikanbotQualityOnlyLabel(name) {
		return fallback
	}
	if match := regexp.MustCompile("([0-9]+)").FindStringSubmatch(name); len(match) > 1 {
		if len(match[1]) > 4 {
			return fallback
		}
		if order, err := strconv.Atoi(match[1]); err == nil && order > 0 && order < 100000 {
			if order >= 1900 && order <= 2099 {
				return fallback
			}
			return order
		}
	}
	return fallback
}

// providerEpisodeIdentity is the cross-line identity of one episode
// for general sources （愛看機器人/多多影視）.
// Plain numbered episodes ("第1集", "01", "EP1") share an identity so
// naming variants across lines merge into one chapter with playback
// variants. Everything else (variety parts like "第1期上"/"第1期下"/
// "第1期加更", date-named specials, 先导片) is identified by its
// canonical name so distinct parts never collapse into one chapter.
// Leading dates are canonicalized (20260905 and 260905 are the same
// day) and dropped when an explicit 第N期/集 marker follows, because
// lines differ on whether they prefix the air date.
func providerEpisodeIdentity(name string, index int) string {
	value := strings.ToLower(strings.TrimSpace(name))
	value = strings.NewReplacer(" ", "", "　", "", "．", ".").Replace(value)
	if value == "" || ikanbotQualityOnlyLabel(value) {
		return fmt.Sprintf("pos:%d", index)
	}
	if match := regexp.MustCompile(`^第?0*([0-9]{1,4})[集話话期回]?$`).FindStringSubmatch(value); len(match) > 1 {
		if order, err := strconv.Atoi(match[1]); err == nil && order > 0 {
			return fmt.Sprintf("ep:%d", order)
		}
	}
	if match := regexp.MustCompile(`^(?:ep?|episode)0*([0-9]{1,4})$`).FindStringSubmatch(value); len(match) > 1 {
		if order, err := strconv.Atoi(match[1]); err == nil && order > 0 {
			return fmt.Sprintf("ep:%d", order)
		}
	}
	if match := regexp.MustCompile(`^第?([0-9]{8}|[0-9]{6})期?(.*)$`).FindStringSubmatch(value); len(match) > 2 {
		date, rest := match[1], match[2]
		if len(date) == 6 {
			date = "20" + date
		}
		if rest == "" {
			return "date:" + date
		}
		if regexp.MustCompile(`^第[0-9]+[集話话期]`).MatchString(rest) {
			return "name:" + rest
		}
		return "date:" + date + rest
	}
	return "name:" + value
}

// providerSingleEntryLineTitles reports whether every line's
// sole entry names the same single feature: a quality/language
// version label （HD / 1080P / TC中字 / 國語版 / 正片）, an empty
// label, or an explicit first episode. Distinct numbered or
// named entries （第1集 on one line, 第2集/下集 on another) are
// different episodes and never collapse. Without this, a film
// whose lines label it differently either showed one fake
// episode per line or silently dropped every backup line, so a
// dead primary had no automatic switch (Chen 2026-12-24).
func providerSingleEntryLineTitles(titles []string) bool {
	if len(titles) < 2 {
		return false
	}
	for _, title := range titles {
		if gimyVersionOnlyLabel(title) {
			continue
		}
		if providerEpisodeIdentity(title, 0) == "ep:1" {
			continue
		}
		return false
	}
	return true
}
type ikanbotResEntry struct {
	Flag string `json:"flag"`
	URL  string `json:"url"`
}

func ikanbotParseResData(raw string) []ikanbotResEntry {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var entries []ikanbotResEntry
	if json.Unmarshal([]byte(raw), &entries) == nil && len(entries) > 0 {
		return entries
	}
	var single ikanbotResEntry
	if json.Unmarshal([]byte(raw), &single) == nil &&
		strings.TrimSpace(single.Flag) != "" && strings.TrimSpace(single.URL) != "" {
		return []ikanbotResEntry{single}
	}

	// Some responses contain a JSON string which is escaped one extra time.
	normalized := strings.NewReplacer(
		`\\\"`, `\"`,
		`\"`, `"`,
		`\/`, `/`,
		`&amp;`, `&`,
	).Replace(raw)
	if normalized != raw {
		if json.Unmarshal([]byte(normalized), &entries) == nil && len(entries) > 0 {
			return entries
		}
		if json.Unmarshal([]byte(normalized), &single) == nil &&
			strings.TrimSpace(single.Flag) != "" && strings.TrimSpace(single.URL) != "" {
			return []ikanbotResEntry{single}
		}
		raw = normalized
	}

	// Fallback to the field-pair structure used by the original IkanBot module.
	pattern := regexp.MustCompile(`(?is)"flag"\s*:\s*"((?:\\.|[^"\\])*)"\s*,\s*"url"\s*:\s*"((?:\\.|[^"\\])*)"`)
	matches := pattern.FindAllStringSubmatch(raw, ikanbotMaxLines)
	for _, match := range matches {
		if len(match) < 3 {
			continue
		}
		flag, flagErr := strconv.Unquote("\"" + match[1] + "\"")
		if flagErr != nil {
			flag = match[1]
		}
		urlValue, urlErr := strconv.Unquote("\"" + match[2] + "\"")
		if urlErr != nil {
			urlValue = match[2]
		}
		entries = append(entries, ikanbotResEntry{Flag: flag, URL: urlValue})
	}
	return entries
}

func ikanbotParseLines(payload map[string]any) []ikanbotLine {
	data, _ := payload["data"].(map[string]any)
	rows, _ := data["list"].([]any)
	lines := make([]ikanbotLine, 0)
	for _, row := range rows {
		obj, _ := row.(map[string]any)
		raw := ""
		switch value := obj["resData"].(type) {
		case string:
			raw = value
		case []any, map[string]any:
			if encoded, err := json.Marshal(value); err == nil {
				raw = string(encoded)
			}
		}
		for _, entry := range ikanbotParseResData(raw) {
			flag := strings.TrimSpace(entry.Flag)
			if flag == "" || strings.TrimSpace(entry.URL) == "" {
				continue
			}
			line := ikanbotLine{Flag: flag}
			for index, piece := range strings.Split(entry.URL, "#") {
				piece = strings.TrimSpace(piece)
				if piece == "" {
					continue
				}
				parts := strings.SplitN(piece, "$", 2)
				name := ""
				media := piece
				if len(parts) == 2 {
					name = strings.TrimSpace(parts[0])
					media = strings.TrimSpace(parts[1])
				}
				if extra := strings.Index(media, "$"); extra >= 0 {
					media = media[:extra]
				}
				media = strings.TrimSpace(strings.ReplaceAll(media, `\/`, "/"))
				u, err := url.Parse(media)
				if err != nil || u.User != nil || !isProviderHTTPMediaURL(media) {
					continue
				}
				if name == "" {
					name = fmt.Sprintf("第 %d 集", index+1)
				}
				line.Episodes = append(line.Episodes, ikanbotEpisode{
					Name: name,
					URL: media,
					Order: ikanbotEpisodeOrder(name, index+1),
				})
			}
			if len(line.Episodes) > 0 {
				lines = append(lines, line)
			}
			if len(lines) >= ikanbotMaxLines {
				break
			}
		}
		if len(lines) >= ikanbotMaxLines {
			break
		}
	}
	sort.SliceStable(lines, func(i, j int) bool {
		leftQuality, rightQuality := ikanbotQuality(lines[i].Flag), ikanbotQuality(lines[j].Flag)
		if leftQuality != rightQuality {
			return leftQuality > rightQuality
		}
		return len(lines[i].Episodes) > len(lines[j].Episodes)
	})
	return lines
}

func ikanbotPlaybackAPIURL(pageURL, videoID, mtype, signedToken string) (string, error) {
	page, err := url.Parse(strings.TrimSpace(pageURL))
	if err != nil || page.Scheme != "https" || page.User != nil {
		return "", errors.New("愛看機器人播放頁網址無效")
	}
	host := strings.ToLower(page.Hostname())
	switch host {
	case "ikanbot.com", "www.ikanbot.com", "v.ikanbot.com", "v.aikanbot.com", "admin-api.aikanbot.com":
	default:
		return "", errors.New("愛看機器人播放頁網域不受信任")
	}
	if !ikanbotNumericID(videoID) || strings.TrimSpace(signedToken) == "" {
		return "", errors.New("愛看機器人播放參數無效")
	}
	if mtype == "" {
		mtype = "1"
	}
	query := url.Values{}
	query.Set("videoId", videoID)
	query.Set("mtype", mtype)
	query.Set("token", signedToken)
	return page.Scheme + "://" + page.Host + "/api/getResN?" + query.Encode(), nil
}

func (d *Downloader) fetchIkanbotLines(ctx context.Context, sourceID, currentID, token, mtype, pageURL string) ([]ikanbotLine, error) {
	signed := ikanbotSignToken(currentID, token)
	if signed == "" {
		return nil, errors.New("愛看機器人播放令牌無效，請重新整理詳情")
	}
	address, err := ikanbotPlaybackAPIURL(pageURL, sourceID, mtype, signed)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ikanbotUserAgent)
	req.Header.Set("Referer", pageURL)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Accept", "*/*")
	resp, err := d.doCatalogRequestWithTimeout(req, providerTimeout)
	if err != nil {
		return nil, fmt.Errorf("愛看機器人播放線路讀取失敗：%w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("愛看機器人播放線路讀取失敗：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("愛看機器人播放線路讀取失敗：HTTP %d", resp.StatusCode)
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil {
		return nil, errors.New("愛看機器人線路回應格式無效")
	}
	if stateValue, exists := payload["state"]; exists {
		state := strings.TrimSpace(fmt.Sprint(stateValue))
		if state != "" && state != "1" && state != "1.0" {
			return nil, fmt.Errorf("愛看機器人線路取得失敗：%v", payload["message"])
		}
	}
	lines := ikanbotParseLines(payload)
	if len(lines) == 0 {
		return nil, errors.New("愛看機器人目前沒有可播放線路")
	}
	return lines, nil
}
// ikanbotMovieLanguageLabel maps audio/dubbing markers to a stable display label.
// It checks both the episode name and the source flag because iKanBot places
// the language in either field depending on the upstream provider.
func ikanbotMovieLanguageLabel(name, lineFlag string) string {
	value := strings.ToLower(strings.TrimSpace(name + " " + lineFlag))
	value = strings.NewReplacer("繁體", "繁体", "台灣", "台湾").Replace(value)
	contains := func(values ...string) bool {
		for _, candidate := range values {
			if strings.Contains(value, candidate) {
				return true
			}
		}
		return false
	}
	switch {
	case contains("雙語", "双语", "dual audio", "bilingual"):
		return "雙語版"
	case contains("粵語", "粤语", "廣東話", "广东话", "粵配", "粤配", "cantonese"):
		return "粵語版"
	case contains("台語", "台语", "閩南語", "闽南语", "taiwanese"):
		return "台語版"
	case contains("國語", "国语", "普通話", "普通话", "國配", "国配", "mandarin"):
		return "國語版"
	case contains("日語", "日语", "日文", "日配", "japanese"):
		return "日語版"
	case contains("英語", "英语", "英文", "英配", "english"):
		return "英語版"
	case contains("韓語", "韩语", "韓文", "韩文", "韓配", "korean"):
		return "韓語版"
	case contains("原聲", "原声", "原音", "原版", "original audio", "original version"):
		return "原聲版"
	default:
		return ""
	}
}

// Movie listings are not episodes. Each distinct non-language source is one
// selectable movie entry, while audio-language variants share one entry and
// retain alternate URLs as playback fallbacks.
func ikanbotMovieSourceFlagBase(flag string) string {
	value := strings.ToLower(strings.TrimSpace(flag))
	value = regexp.MustCompile(`(?i)(2160|1440|1080|720|480)\s*p?`).ReplaceAllString(value, "")
	value = strings.NewReplacer(
		"超高清", "", "超清", "", "高清", "", "標清", "", "标清", "",
		"藍光", "", "蓝光", "", "uhd", "", "fhd", "", "hd", "", "sd", "",
		"4k", "", " ", "", "-", "", "_", "", "．", "", ".", "",
	).Replace(value)
	return strings.TrimSpace(value)
}

// ikanbotDetailPage is the parsed detail page shared by the full
// detail flow and the cover-only repair flow.
type ikanbotDetailPage struct {
	drama     Drama
	currentID string
	token     string
	mtype     string
	finalURL  string
}

// ikanbotSiteCastTag extracts 主演 names from the detail meta rows:
// alias / year / area / "導演/主演,主演" (verified live 2026-12-22).
// Only the exact evidenced shape qualifies — at least four rows and
// a slash+comma last row — so a differently-shaped meta block can
// never invent a cast list.
func ikanbotSiteCastTag(meta []string) string {
	if len(meta) < 4 {
		return ""
	}
	last := strings.TrimSpace(meta[len(meta)-1])
	slash := strings.Index(last, "/")
	if slash < 0 || (!strings.Contains(last[slash:], ",") &&
		!strings.Contains(last[slash:], "，")) {
		return ""
	}
	return siteCastTag(splitSiteCastNames(last[slash+1:]))
}

// fetchIkanbotDetailPage parses title, cover candidates and matching
// metadata (year/tags/category) without touching playback lines.
func (d *Downloader) fetchIkanbotDetailPage(ctx context.Context, sourceID string) (ikanbotDetailPage, error) {
	if !ikanbotNumericID(sourceID) {
		return ikanbotDetailPage{}, errors.New("愛看機器人作品識別碼無效")
	}
	pageURL := ikanbotBaseURL + "/play/" + sourceID
	doc, body, final, err := fetchIkanbotPage(ctx, d, pageURL, ikanbotBaseURL+"/")
	if err != nil {
		return ikanbotDetailPage{}, fmt.Errorf("愛看機器人作品詳情讀取失敗：%w", err)
	}
	title := ""
	for _, n := range providerHTMLNodes(doc, func(n *htmlnet.Node) bool {
		return n.Type == htmlnet.ElementNode && n.Data == "h1" && providerHTMLAttr(n, "id") == "video_title"
	}) {
		title = providerHTMLText(n)
		break
	}
	if title == "" {
		title = providerHTMLPlainText(adultMetaValue(body, "og:title"))
	}
	if title == "" {
		return ikanbotDetailPage{}, errors.New("愛看機器人詳情缺少標題")
	}
	var coverCandidates []string
	seenCover := map[string]bool{}
	addCover := func(address string) {
		address = strings.TrimSpace(address)
		if address == "" || !isProviderHTTPMediaURL(address) ||
			!ikanbotCoverAddressUsable(address) {
			return
		}
		for _, variant := range ikanbotCoverVariants(address) {
			if seenCover[variant] {
				continue
			}
			seenCover[variant] = true
			coverCandidates = append(coverCandidates, variant)
		}
	}
	for _, node := range providerHTMLNodes(doc, func(n *htmlnet.Node) bool {
		if n.Type != htmlnet.ElementNode {
			return false
		}
		return providerHTMLClass(n, "cover") ||
			providerHTMLClass(n, "poster") ||
			providerHTMLClass(n, "video-cover")
	}) {
		for _, address := range ikanbotImageCandidates(node, final) {
			addCover(address)
		}
	}
	for _, key := range []string{"og:image", "twitter:image"} {
		if raw := adultMetaValue(body, key); raw != "" {
			addCover(resolveProviderURL(final, raw))
		}
	}
	for _, node := range providerHTMLNodes(doc, func(n *htmlnet.Node) bool {
		return n.Type == htmlnet.ElementNode && n.Data == "img"
	}) {
		for _, address := range ikanbotImageCandidates(node, final) {
			addCover(address)
		}
	}
	cover := ""
	var coverFallbacks []string
	if len(coverCandidates) > 0 {
		cover = coverCandidates[0]
		if len(coverCandidates) > 1 {
			coverFallbacks = append([]string(nil), coverCandidates[1:]...)
		}
	}
	currentID := ikanbotInput(doc, "current_id")
	if currentID == "" {
		currentID = sourceID
	}
	token := ikanbotInput(doc, "e_token")
	mtype := ikanbotInput(doc, "mtype")
	meta := []string{}
	for _, n := range providerHTMLNodes(doc, func(n *htmlnet.Node) bool {
		return n.Type == htmlnet.ElementNode && n.Data == "h3" && providerHTMLClass(n, "meta")
	}) {
		if v := providerHTMLText(n); v != "" {
			meta = append(meta, v)
		}
	}
	tags := []string{}
	year := ""
	for _, v := range meta {
		if year == "" && regexp.MustCompile("^(19|20)[0-9]{2}$").MatchString(v) {
			year = v
		}
		if strings.Contains(v, "/") {
			tags = append(tags, truncate(v, 64))
		}
	}
	// Site 主演 (verified live 2026-12-22, 8/8 detail pages): the
	// last h3.meta row is unlabeled "導演,導演/主演,主演,…" — no
	// 主演 label exists anywhere on the page. Actors are the
	// comma list after the first slash; they ride the shared
	// 主演 tag for the TMDB→豆瓣→站方 cast fallback.
	if tag := ikanbotSiteCastTag(meta); tag != "" {
		tags = append(tags, tag)
	}
	description := strings.Join(meta, " · ")
	if d.bundledSourceModuleEnabled(sourceIkanBot) {
		if result, moduleErr := sourceMetadataText(ctx, ikanbotMetadataModuleV1, meta, " · "); moduleErr == nil {
			description = result
		} else if ctx.Err() != nil {
			return ikanbotDetailPage{}, ctx.Err()
		}
	}
	categoryName := "電視劇"
	if ikanbotIsMovieMType(mtype) {
		categoryName = "電影"
	}
	drama := Drama{
		ID: providerDramaID(sourceIkanBot, sourceID), Source: sourceIkanBot, SourceID: sourceID,
		Title: truncate(providerHTMLPlainText(title), 512), Name: truncate(providerHTMLPlainText(title), 512),
		Desc: truncate(description, 12000), Intro: truncate(description, 12000),
		Cover: cover, CoverURL: cover, CoverCandidates: coverFallbacks,
		OnlineDate: year, Tags: tags, ChannelName: "愛看機器人", CategoryName: categoryName,
	}
	return ikanbotDetailPage{
		drama: drama, currentID: currentID, token: token, mtype: mtype, finalURL: final,
	}, nil
}

// fetchIkanbotCoverDetail is the cover-repair entry point: it returns
// the detail metadata and poster candidates without requesting the
// playback lines, which poster repair never uses and which can fail
// (or stall) independently of the artwork.
func (d *Downloader) fetchIkanbotCoverDetail(ctx context.Context, sourceID string) (Drama, error) {
	page, err := d.fetchIkanbotDetailPage(ctx, sourceID)
	if err != nil {
		return Drama{}, err
	}
	return page.drama, nil
}

// Movie listings are not episodes. Keep one selectable entry per explicit
// audio language; treat every unlabelled CDN/source row as an automatic fallback.
func (d *Downloader) fetchIkanbotDetail(ctx context.Context, sourceID string) (Drama, []Chapter, error) {
	page, err := d.fetchIkanbotDetailPage(ctx, sourceID)
	if err != nil {
		return Drama{}, nil, err
	}
	if page.token == "" {
		return Drama{}, nil, errors.New("愛看機器人缺少播放驗證資訊")
	}
	lines, err := d.fetchIkanbotLines(ctx, sourceID, page.currentID, page.token, page.mtype, page.finalURL)
	if err != nil {
		return Drama{}, nil, err
	}
	isMovie := ikanbotIsMovieMType(page.mtype)
	chapters := ikanbotBuildChapters(sourceID, page.finalURL, lines, isMovie)
	if len(chapters) == 0 {
		return Drama{}, nil, errors.New("愛看機器人目前沒有可播放分集")
	}
	drama := page.drama
	drama.TotalEpisode = ikanbotDisplayEpisodeCount(isMovie, len(chapters))
	drama.EpisodeCount = ikanbotDisplayEpisodeCount(isMovie, len(chapters))
	return drama, chapters, nil
}
func (d *Downloader) resolveIkanbotMedia(ctx context.Context,task Task)(providerMedia,error){
	source,id,ok:=splitProviderDramaID(task.DramaID);prefix:=providerChapterID(sourceIkanBot,id,"");if !ok||source!=sourceIkanBot||!ikanbotNumericID(id)||!strings.HasPrefix(task.Chapter.ID,prefix){return providerMedia{},errors.New("愛看機器人播放分集資訊無效，請重新整理")}
	mediaURL:=strings.TrimSpace(task.Chapter.VideoURL);if !isProviderHTTPMediaURL(mediaURL){return providerMedia{},errors.New("愛看機器人播放網址無效")}
	ref:=firstNonEmpty(task.Chapter.Referer,task.Chapter.PageURL,ikanbotBaseURL+"/");cred:=&providerMediaCredentials{referer:ref,userAgent:ikanbotUserAgent}
	media:=providerMedia{URL:mediaURL,Referer:ref,credentials:cred,StandardHTTP:runtime.GOOS=="android",Quality:ikanbotQuality(task.Chapter.PlayLine)}
	for _,item:=range task.Chapter.PlaybackVariants{qualityText,address,found:=strings.Cut(item,":");if !found||!isProviderHTTPMediaURL(address){continue};quality,_:=strconv.Atoi(qualityText);media.Variants=append(media.Variants,providerMedia{URL:address,Referer:ref,credentials:cred,Quality:quality})}
	if ikanbotIsHLSURL(mediaURL) {
		prepared, err := d.prepareWebProviderMediaWithFallback(ctx, media, sourceIkanBot, "愛看機器人")
		if err != nil {
			return providerMedia{}, err
		}
		return d.ikanbotPreferHighestHLS(ctx, prepared), nil
	}
	return media,nil
}

func ikanbotBuildMovieChapters(sourceID, pageURL string, lines []ikanbotLine) []Chapter {
	type movieSelection struct {
		episode  ikanbotEpisode
		lineFlag string
		label    string
		variants []string
		seenURLs map[string]bool
	}

	// The upstream movie API commonly returns dozens of CDN/source rows.
	// They are transport fallbacks, not dozens of user-selectable episodes.
	// Sort known qualities first, while keeping upstream order for unnamed
	// routes (which is the only useful preference signal when quality is absent).
	orderedLines := append([]ikanbotLine(nil), lines...)
	sort.SliceStable(orderedLines, func(i, j int) bool {
		left, right := ikanbotQuality(orderedLines[i].Flag), ikanbotQuality(orderedLines[j].Flag)
		return left > right
	})

	selections := make([]movieSelection, 0, len(orderedLines))
	selectionIndexes := make(map[string]int)
	for _, line := range orderedLines {
		for _, episode := range line.Episodes {
			if !isProviderHTTPMediaURL(episode.URL) {
				continue
			}
			language := ikanbotMovieLanguageLabel(episode.Name, line.Flag)
			groupKey := "movie:default"
			label := "電影版"
			if language != "" {
				groupKey = "audio:" + language
				label = language
			}

			if index, found := selectionIndexes[groupKey]; found {
				entry := &selections[index]
				if entry.seenURLs[episode.URL] {
					continue
				}
				entry.seenURLs[episode.URL] = true
				entry.variants = append(entry.variants, fmt.Sprintf("%d:%s", ikanbotQuality(line.Flag), episode.URL))
				continue
			}

			selectionIndexes[groupKey] = len(selections)
			selections = append(selections, movieSelection{
				episode: episode,
				lineFlag: line.Flag,
				label: label,
				seenURLs: map[string]bool{episode.URL: true},
			})
		}
	}

	chapters := make([]Chapter, 0, len(selections))
	for index, entry := range selections {
		order := index + 1
		chapters = append(chapters, Chapter{
			ID: providerChapterID(sourceIkanBot, sourceID, strconv.Itoa(order)),
			Source: sourceIkanBot,
			Title: truncate(entry.label, 128),
			VideoURL: entry.episode.URL,
			PlaybackVariants: entry.variants,
			PlayLine: entry.lineFlag,
			PageURL: pageURL,
			Referer: pageURL,
			CurrentEpisode: json.RawMessage(strconv.Itoa(order)),
		})
	}
	return chapters
}

func ikanbotDisplayEpisodeCount(isMovie bool, choiceCount int) int {
	if isMovie || choiceCount < 0 {
		return 0
	}
	return choiceCount
}

func ikanbotIsMovieMType(mtype string) bool {
	mtype = strings.ToLower(strings.TrimSpace(mtype))
	return mtype == "1" || mtype == "movie" || mtype == "film"
}

// ikanbotBuildChapters builds the selectable episode list. The most
// complete line is primary and keeps the site order; other lines merge
// in as playback variants by episode identity, and plain numbered
// episodes only a secondary line carries are appended. Identity
// is not the bare 期/集 number: variety parts （第1期上/下/加更/花絮）
// and date-named specials are distinct episodes, and numbering them
// by the first digits of their name produced fake episodes such as
// 2026/2609/2610/2626. Plain numbered series keep their real episode
// numbers; mixed lists are numbered sequentially in display order so
// segments (1-30, 31-60, ...) and playback correspondence stay exact.
func ikanbotBuildChapters(sourceID, pageURL string, lines []ikanbotLine, movie ...bool) []Chapter {
	if len(movie) > 0 && movie[0] {
		return ikanbotBuildMovieChapters(sourceID, pageURL, lines)
	}
	type selectedEpisode struct {
		episode  ikanbotEpisode
		lineFlag string
		identity string
		variants []string
		seenURLs map[string]bool
	}
	orderedLines := append([]ikanbotLine(nil), lines...)
	sort.SliceStable(orderedLines, func(i, j int) bool {
		if len(orderedLines[i].Episodes) != len(orderedLines[j].Episodes) {
			return len(orderedLines[i].Episodes) > len(orderedLines[j].Episodes)
		}
		return ikanbotQuality(orderedLines[i].Flag) > ikanbotQuality(orderedLines[j].Flag)
	})
	// Every line carries one entry for the same feature (the
	// site mtype did not call it a movie): one chapter, the
	// other lines ride as automatic-switch variants.
	{
		var titles []string
		single := true
		for _, line := range orderedLines {
			direct := 0
			for _, episode := range line.Episodes {
				if isProviderHTTPMediaURL(episode.URL) {
					direct++
					titles = append(titles, episode.Name)
				}
			}
			if direct != 1 {
				single = false
				break
			}
		}
		if single && providerSingleEntryLineTitles(titles) {
			var primary ikanbotEpisode
			for _, episode := range orderedLines[0].Episodes {
				if isProviderHTTPMediaURL(episode.URL) {
					primary = episode
					break
				}
			}
			var variants []string
			seen := map[string]bool{primary.URL: true}
			for _, line := range orderedLines[1:] {
				for _, episode := range line.Episodes {
					if isProviderHTTPMediaURL(episode.URL) &&
						!seen[episode.URL] {
						seen[episode.URL] = true
						variants = append(variants, fmt.Sprintf(
							"%d:%s", ikanbotQuality(line.Flag), episode.URL))
					}
				}
			}
			name := strings.TrimSpace(primary.Name)
			if name == "" || ikanbotQualityOnlyLabel(name) {
				// Keep the established normalization: a
				// quality label in the episode-name slot
				// renders as episode 1, never as 720/1080.
				name = "1"
			}
			return []Chapter{{
				ID:       providerChapterID(sourceIkanBot, sourceID, "1"),
				Source:   sourceIkanBot,
				Title:    truncate(name, 128),
				VideoURL: primary.URL, PlaybackVariants: variants,
				PlayLine: orderedLines[0].Flag,
				PageURL:  pageURL, Referer: pageURL,
				CurrentEpisode: json.RawMessage("1"),
			}}
		}
	}
	var selected []*selectedEpisode
	byIdentity := make(map[string]*selectedEpisode)
	for lineIndex, line := range orderedLines {
		for index, episode := range line.Episodes {
			if !isProviderHTTPMediaURL(episode.URL) {
				continue
			}
			identity := providerEpisodeIdentity(episode.Name, index)
			if lineIndex > 0 {
				// Secondary lines only contribute episodes the primary
				// line lacks when they are plain numbered episodes
				// (a series' latest episode). Variety naming variants
				// across lines are the same parts under different
				// names; appending them would duplicate the list
				// several times over, so the most complete line
				// defines the variety episode list.
				if !strings.HasPrefix(identity, "ep:") {
					if entry, found := byIdentity[identity]; found {
						if !entry.seenURLs[episode.URL] {
							entry.seenURLs[episode.URL] = true
							entry.variants = append(
								entry.variants,
								fmt.Sprintf("%d:%s", ikanbotQuality(line.Flag), episode.URL),
							)
						}
					}
					continue
				}
				if entry, found := byIdentity[identity]; found {
					if !entry.seenURLs[episode.URL] {
						entry.seenURLs[episode.URL] = true
						entry.variants = append(
							entry.variants,
							fmt.Sprintf("%d:%s", ikanbotQuality(line.Flag), episode.URL),
						)
					}
					continue
				}
			}
			entry := &selectedEpisode{
				episode:  episode,
				lineFlag: line.Flag,
				identity: identity,
				seenURLs: map[string]bool{episode.URL: true},
			}
			selected = append(selected, entry)
			if _, found := byIdentity[identity]; !found {
				byIdentity[identity] = entry
			}
		}
	}
	// A plain numbered series keeps real episode numbers (and sorts by
	// them); anything else is numbered by display position.
	plainSeries := len(selected) > 0
	seenOrders := make(map[int]bool)
	for _, entry := range selected {
		if !strings.HasPrefix(entry.identity, "ep:") {
			plainSeries = false
			break
		}
		order, _ := strconv.Atoi(strings.TrimPrefix(entry.identity, "ep:"))
		if order <= 0 || seenOrders[order] {
			plainSeries = false
			break
		}
		seenOrders[order] = true
	}
	if plainSeries {
		sort.SliceStable(selected, func(i, j int) bool {
			left, _ := strconv.Atoi(strings.TrimPrefix(selected[i].identity, "ep:"))
			right, _ := strconv.Atoi(strings.TrimPrefix(selected[j].identity, "ep:"))
			return left < right
		})
	}
	chapters := make([]Chapter, 0, len(selected))
	for index, entry := range selected {
		order := index + 1
		if plainSeries {
			order, _ = strconv.Atoi(strings.TrimPrefix(entry.identity, "ep:"))
		}
		name := strings.TrimSpace(entry.episode.Name)
		if name == "" || ikanbotQualityOnlyLabel(name) {
			// Some line APIs put a resolution label (e.g. "720") in the
			// episode-name slot. The position is the actual episode.
			name = strconv.Itoa(order)
		}
		chapters = append(chapters, Chapter{
			ID: providerChapterID(sourceIkanBot, sourceID, strconv.Itoa(order)),
			Source: sourceIkanBot,
			Title: truncate(name, 128),
			VideoURL: entry.episode.URL,
			PlaybackVariants: entry.variants,
			PlayLine: entry.lineFlag,
			PageURL: pageURL,
			Referer: pageURL,
			CurrentEpisode: json.RawMessage(strconv.Itoa(order)),
		})
	}
	return chapters
}

// ikanbotPreferHighestHLS locks the master playlist to the resolution
// selected by the source line. Without this step MPV adaptive selection can
// start at a smaller variant even though Auto chose a 1080P source line.
func (d *Downloader) ikanbotPreferHighestHLS(ctx context.Context, media providerMedia) providerMedia {
	if media.Playlist == "" || !ikanbotIsHLSURL(media.URL) {
		return media
	}
	for depth := 0; depth < 6; depth++ {
		lines := strings.Split(strings.ReplaceAll(media.Playlist, "\r\n", "\n"), "\n")
		selectedLines, height, master := nativeHLSSelect(lines, media.Quality)
		if !master {
			return media
		}
		selectedURI := ""
		for _, line := range selectedLines {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "#") {
				selectedURI = line
				break
			}
		}
		base, err := url.Parse(media.URL)
		if err != nil || selectedURI == "" {
			return media
		}
		reference, err := url.Parse(selectedURI)
		if err != nil {
			return media
		}
		nextURL := base.ResolveReference(reference).String()
		if !isProviderHTTPMediaURL(nextURL) {
			return media
		}
		playlist, finalURL, err := d.fetchProviderMediaPlaylist(ctx, media, nextURL)
		if err != nil {
			return media
		}
		media.Playlist, media.URL = playlist, finalURL
		if height > 0 {
			media.Quality = height
		}
	}
	return media
}


func ikanbotIsHLSURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8")
}


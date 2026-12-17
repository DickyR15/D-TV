package core

// Independent native adapters for public 4K影視 and 可可影視 pages.
// The supplied modules are interface/markup references only; no external
// executable code, signing material, browser verification or app-only route
// is used. URLs must be exposed by the public website itself.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const (
	sourceFourKVM = "fourkvm"
	sourceKKYS = "kkys"
	fourkvmBaseURL = "https://www.4kvm.net"
	kkysBaseURL = "https://www.kkys20.com"
)

var (
	fourkvmVideoID = regexp.MustCompile("^[A-Za-z0-9_-]{1,100}$")
	kkysDetailPath = regexp.MustCompile("^/detail/([1-9][0-9]{0,17})[.]html$")
	kkysEpisodePath = regexp.MustCompile("^/play/([1-9][0-9]{0,17})-([1-9][0-9]{0,5})-([1-9][0-9]{0,5})[.]html$")
	publicVideoScriptSrc = regexp.MustCompile("(?s)\\bplaySource\\s*=\\s*\\{[^{}]{0,400}?\\bsrc\\s*:\\s*[\"']([^\"']+)[\"']")
	publicVideoCatalogCats = []nativeCategory{
		{ID:"1",Name:"電影"}, {ID:"2",Name:"電視劇"}, {ID:"3",Name:"動漫"}, {ID:"4",Name:"綜藝"},
	}
)

func publicVideoCategories(source string) []nativeCategory {
	categories := append([]nativeCategory(nil), publicVideoCatalogCats...)
	if source == sourceKKYS {
		categories = append(categories, nativeCategory{ID:"6",Name:"短劇"})
	}
	return categories
}

func publicVideoSourceName(source string) string {
	if source == sourceFourKVM { return "4K影視" }
	return "可可影視"
}

func publicVideoSiteHost(source, host string) bool {
	host = strings.ToLower(host)
	switch source {
	case sourceFourKVM:
		return host == "4kvm.net" || host == "www.4kvm.net"
	case sourceKKYS:
		switch host {
		case "kkys20.com", "www.kkys20.com", "kkys24.com", "www.kkys24.com",
			"kkys25.com", "www.kkys25.com", "kkys26.com", "www.kkys26.com":
			return true
		}
	}
	return false
}

func publicVideoURL(source, base, raw string, media bool) string {
	root, e := url.Parse(base)
	raw = strings.TrimSpace(raw)
	ref, err := url.Parse(raw)
	if e != nil || err != nil || raw == "" || len(raw) > 8192 { return "" }
	u := root.ResolveReference(ref)
	if u.Scheme != "https" || u.User != nil || u.Port() != "" { return "" }
	host := strings.ToLower(u.Hostname())
	if !publicVideoSiteHost(source, host) {
		if !media { return "" }
		switch source {
		case sourceFourKVM:
			if host != "4kvm.staticimgjs.org" && host != "gimg0.baidu.com" && host != "oss.douyinbit.com" { return "" }
		case sourceKKYS:
			if host != "vres.jzxjlj.com" && host != "vf.jzxjlj.com" { return "" }
		default: return ""
		}
	}
	u.Fragment = ""
	return u.String()
}

func publicVideoID(source, path string) string {
	if source == sourceFourKVM {
		id := strings.TrimPrefix(path, "/play/")
		if id != path && fourkvmVideoID.MatchString(id) { return id }
	} else if source == sourceKKYS {
		if m := kkysDetailPath.FindStringSubmatch(path); len(m) == 2 { return m[1] }
	}
	return ""
}

func publicVideoDetailPath(source, id string) string {
	if source == sourceFourKVM && fourkvmVideoID.MatchString(id) {
		return "/play/" + id
	}
	if source == sourceKKYS && webProviderNumericID.MatchString(id) {
		return "/detail/" + id + ".html"
	}
	return ""
}

func publicVideoCategoryValid(source, category string) bool {
	if category == "" { return true }
	for _, c := range publicVideoCategories(source) { if c.ID == category { return true } }
	return false
}

func visiblePublicVideoNode(node *html.Node) bool {
	for n := node; n != nil; n = n.Parent {
		style := strings.ToLower(strings.ReplaceAll(providerHTMLAttr(n,"style"), " ", ""))
		if strings.Contains(style,"display:none") || strings.Contains(style,"visibility:hidden") || providerHTMLAttr(n,"aria-hidden") == "true" { return false }
		for _, a := range n.Attr { if a.Key == "hidden" { return false } }
	}
	return true
}

func publicVideoElements(root *html.Node, tag string) []*html.Node {
	return providerHTMLNodes(root, func(node *html.Node) bool {
		return node.Type == html.ElementNode && node.Data == tag
	})
}

func publicVideoTitle(root *html.Node, names ...string) string {
	for _, name := range names {
		for _, n := range providerHTMLNodes(root,func(n *html.Node)bool{return providerHTMLClass(n,name)}) {
			if visiblePublicVideoNode(n) {
				if title := providerHTMLText(n); title != "" { return title }
			}
		}
	}
	return ""
}

func publicVideoMeta(root *html.Node, name string) string {
	for _, node := range publicVideoElements(root,"meta") {
		if strings.EqualFold(firstNonEmpty(providerHTMLAttr(node,"property"),providerHTMLAttr(node,"name")),name) {
			return strings.TrimSpace(providerHTMLAttr(node,"content"))
		}
	}
	return ""
}

func publicVideoImage(source, base string, root *html.Node) string {
	for _, node := range publicVideoElements(root, "img") {
		for _, attribute := range []string{"data-original","data-src","src"} {
			raw := providerHTMLAttr(node,attribute)
			if raw == "" || strings.Contains(strings.ToLower(raw),"placeholder") { continue }
			if source == sourceKKYS && !strings.Contains(raw,"/vod1/") { continue }
			if address := publicVideoURL(source,base,raw,true); address != "" { return address }
		}
	}
	return ""
}

func parsePublicVideoCards(source, base, category string, root *html.Node) []Drama {
	seen := map[string]bool{}
	items := []Drama{}
	name := "影視"
	for _, c := range publicVideoCategories(source) { if c.ID == category { name=c.Name } }
	for _, anchor := range publicVideoElements(root,"a") {
		if !visiblePublicVideoNode(anchor) { continue }
		if source == sourceKKYS && !providerHTMLClass(anchor,"v-item") && !providerHTMLClass(anchor,"search-result-item") { continue }
		if source == sourceFourKVM && providerHTMLAttr(anchor,"data-episode") != "" { continue }
		u := publicVideoURL(source,base,providerHTMLAttr(anchor,"href"),false)
		if u == "" { continue }
		address, _ := url.Parse(u)
		id := publicVideoID(source,address.Path)
		if id == "" || seen[id] { continue }
		// Some 4K templates put the image/title next to the link inside a
		// data-vod-id card instead of nesting them in the anchor.
		card := anchor
		if source == sourceFourKVM {
			for n,depth:=anchor,0;n!=nil&&depth<4;n,depth=n.Parent,depth+1 {
				if providerHTMLAttr(n,"data-vod-id")!="" { card=n;break }
			}
		}
		title := publicVideoTitle(card,"v-item-title")
		if title == "" {
			for _, node := range publicVideoElements(card,"img") {
				if visiblePublicVideoNode(node) {
					title = strings.TrimSpace(providerHTMLAttr(node,"alt"))
					if title != "" { break }
				}
			}
		}
		if title == "" {
			for _, node := range publicVideoElements(card,"h3") {
				if visiblePublicVideoNode(node) { title = providerHTMLText(node); break }
			}
		}
		if title == "" { title = strings.TrimSpace(providerHTMLAttr(anchor,"title")) }
		if title == "" { continue }
		seen[id] = true
		cover := publicVideoImage(source,base,card)
		items = append(items,Drama{ID:providerDramaID(source,id),Source:source,SourceID:id,
			Title:truncate(title,512),Name:truncate(title,512),Cover:cover,CoverURL:cover,
			CategoryName:name,ChannelName:publicVideoSourceName(source),
			Remark:truncate(publicVideoTitle(anchor,"v-item-bottom","search-result-item-header"),64)})
		if len(items) >= 150 { break }
	}
	return items
}

func publicVideoHasMore(source, base string, page int, root *html.Node) bool {
	for _, anchor := range publicVideoElements(root,"a") {
		address := publicVideoURL(source,base,providerHTMLAttr(anchor,"href"),false)
		if address == "" { continue }
		u, _ := url.Parse(address)
		next, _ := strconv.Atoi(u.Query().Get("page"))
		if next > page { return true }
		if source == sourceKKYS && strings.HasPrefix(u.Path,"/show/") {
			parts := strings.Split(strings.TrimSuffix(u.Path,".html"),"-")
			if len(parts)==7 { n,_ := strconv.Atoi(parts[6]); if n>page { return true } }
		}
	}
	return false
}

func publicVideoBlocked(root *html.Node) bool {
	title := ""
	for _, n := range publicVideoElements(root,"title") { title=providerHTMLText(n);break }
	title = strings.ToLower(title)
	return strings.Contains(title,"cdndefend") || strings.Contains(title,"just a moment") ||
		strings.Contains(title,"access denied") || strings.Contains(title,"安全驗證") || strings.Contains(title,"安全验证")
}

func (d *Downloader) fetchPublicVideoPage(ctx context.Context, source, path string) (*html.Node,string,error) {
	base := d.providerBaseURL(source)
	address := publicVideoURL(source,base,path,false)
	if address=="" { return nil,"",errors.New("片源頁面地址無效") }
	document, actual, err := d.fetchProviderPage(ctx,address,base+"/","")
	if err != nil { return nil,"",err }
	if publicVideoURL(source,base,actual,false)=="" || publicVideoBlocked(document) {
		return nil,"",errors.New("片源要求網頁驗證或已限制存取，請稍後重試")
	}
	requestedURL,_:=url.Parse(address)
	actualURL,_:=url.Parse(actual)
	if (strings.HasPrefix(requestedURL.Path,"/play/") || strings.HasPrefix(requestedURL.Path,"/detail/")) && requestedURL.Path!=actualURL.Path {
		return nil,"",errors.New("片源導向其他影片或驗證頁面，請重新整理")
	}
	return document,actual,nil
}

func (d *Downloader) fetchPublicVideoCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama,bool,error) {
	if page < 1 || page > 10000 || !publicVideoCategoryValid(source,category) || (source!=sourceFourKVM && source!=sourceKKYS) {
		return nil,false,errors.New("片源分類或頁碼無效")
	}
	query=strings.TrimSpace(query)
	path:="/"
	if query!="" {
		params:=url.Values{"page":{strconv.Itoa(page)}}
		if source==sourceFourKVM { params.Set("q",query) } else {
			params.Set("k",query)
			// Use only a search token already present in ordinary published links.
			home,actual,err:=d.fetchPublicVideoPage(ctx,source,"/")
			if err!=nil{return nil,false,err}
			for _, a:=range publicVideoElements(home,"a") {
				address:=publicVideoURL(source,actual,providerHTMLAttr(a,"href"),false)
				if address==""{continue}
				u,_:=url.Parse(address)
				if u.Path=="/search" && u.Query().Get("t")!="" { params.Set("t",u.Query().Get("t"));break }
			}
		}
		path="/search?"+params.Encode()
	} else if source==sourceFourKVM {
		if category!="" { path="/filter?"+url.Values{"classify":{category},"page":{strconv.Itoa(page)}}.Encode() } else if page>1 { return []Drama{},false,nil }
	} else {
		if category=="" {
			if page>1 { return []Drama{},false,nil }
		} else { path=fmt.Sprintf("/show/%s------%d.html",category,page) }
	}
	doc,actual,err:=d.fetchPublicVideoPage(ctx,source,path)
	if err!=nil{return nil,false,err}
	items:=parsePublicVideoCards(source,actual,category,doc)
	more := category!="" || query!=""
	return items,more && len(items)>0 && publicVideoHasMore(source,actual,page,doc),nil
}

func parsePublicVideoDetail(source,id,base string,root *html.Node)(Drama,[]Chapter,error) {
	title:=publicVideoMeta(root,"og:title")
	for _, n:=range publicVideoElements(root,"h1") { if text:=providerHTMLText(n);text!=""{title=text;break} }
	if title=="" {
		for _, n:=range publicVideoElements(root,"title") { title=strings.TrimSpace(strings.SplitN(providerHTMLText(n)," - ",2)[0]);break }
	}
	if title=="" {return Drama{},nil,errors.New("影片詳情缺少名稱")}
	cover:=publicVideoURL(source,base,publicVideoMeta(root,"og:image"),true)
	if cover==""{cover=publicVideoImage(source,base,root)}
	description:=firstNonEmpty(publicVideoTitle(root,"detail-desc"),publicVideoMeta(root,"description"),publicVideoMeta(root,"og:description"))
	drama:=Drama{ID:providerDramaID(source,id),Source:source,SourceID:id,Title:truncate(title,512),Name:truncate(title,512),
		Cover:cover,CoverURL:cover,Desc:truncate(description,12000),Intro:truncate(description,12000),ChannelName:publicVideoSourceName(source)}
	chapters:=[]Chapter{}
	seen:=map[string]bool{}
	episodes:=map[string]int{}
	for _, a:=range publicVideoElements(root,"a"){
		page:=publicVideoURL(source,base,providerHTMLAttr(a,"href"),false)
		if page==""||seen[page]||!visiblePublicVideoNode(a)||publicVideoRestrictedNode(a){continue}
		u,_:=url.Parse(page)
		key:=""
		label:=strings.TrimSpace(providerHTMLText(a))
		if source==sourceFourKVM {
			if providerHTMLAttr(a,"data-episode")==""||providerHTMLAttr(a,"dataid")==""{continue}
			key=publicVideoID(source,u.Path)
			if key==""{continue}
		} else {
			m:=kkysEpisodePath.FindStringSubmatch(u.Path)
			if len(m)!=4||m[1]!=id{continue}
			// Only merge the same explicit episode index AND displayed label.
			// Different cuts/specials on another line remain independent.
			key=m[3]+":"+label
			if existing,ok:=episodes[key];ok {
				chapter:=&chapters[existing]
				if len(chapter.PlaybackVariants)<3{chapter.PlaybackVariants=append(chapter.PlaybackVariants,page)}
				seen[page]=true
				continue
			}
		}
		seen[page]=true
		episodes[key]=len(chapters)
		number:=len(chapters)+1
		if label==""{label=strconv.Itoa(number)}
		chapters=append(chapters,Chapter{ID:providerChapterID(source,id,u.Path),Source:source,Title:truncate(label,128),
			CurrentEpisode:json.RawMessage(strconv.Itoa(number)),PageURL:page,Referer:base})
		if len(chapters)>=500{break}
	}
	if len(chapters)==0 && source==sourceFourKVM && publicVideoID(source,publicVideoDetailPath(source,id))==id {
		// A film may have a single public <video> without episode links.
		if publicVideoMediaURL(source,base,root)!="" {
			chapters=append(chapters,Chapter{ID:providerChapterID(source,id,publicVideoDetailPath(source,id)),Source:source,
				Title:"正片",CurrentEpisode:json.RawMessage("1"),PageURL:base,Referer:base})
		}
	}
	if len(chapters)==0 {return Drama{},nil,errors.New("影片暫無公開播放集數")}
	drama.TotalEpisode,drama.EpisodeCount=len(chapters),len(chapters)
	return drama,chapters,nil
}

func(d *Downloader) fetchPublicVideoDetail(ctx context.Context,source,id string)(Drama,[]Chapter,error){
	path:=publicVideoDetailPath(source,id)
	if path=="" {return Drama{},nil,errors.New("影片識別碼無效")}
	doc,actual,err:=d.fetchPublicVideoPage(ctx,source,path)
	if err!=nil{return Drama{},nil,err}
	return parsePublicVideoDetail(source,id,actual,doc)
}

func publicVideoRestrictedNode(node *html.Node) bool {
	for n:=node;n!=nil;n=n.Parent {
		for _, class:=range []string{"vip-only","paywall","login-required","locked","app-only"} {
			if providerHTMLClass(n,class) { return true }
		}
		for _, attr:=range []string{"data-vip","data-locked","data-app-only"} {
			value:=strings.ToLower(strings.TrimSpace(providerHTMLAttr(n,attr)))
			if value=="1"||value=="true" { return true }
		}
	}
	return false
}

func publicVideoMediaURL(source,base string,root *html.Node) string {
	for _, node:=range providerHTMLNodes(root,func(n *html.Node)bool{
		return providerHTMLClass(n,"player-message")||providerHTMLClass(n,"play-notice")||providerHTMLClass(n,"paywall")||providerHTMLClass(n,"app-only")
	}){
		if !visiblePublicVideoNode(node){continue}
		message:=strings.ToLower(providerHTMLText(node))
		if publicVideoRestrictedNode(node)||strings.Contains(message,"僅供app")||strings.Contains(message,"仅供app")||strings.Contains(message,"付費")||strings.Contains(message,"付费")||strings.Contains(message,"登入後")||strings.Contains(message,"登录后"){return ""}
	}
	accept:=func(raw string)string{
		address:=publicVideoURL(source,base,strings.ReplaceAll(raw,"\\/","/"),true)
		if address==""{return ""}
		u,_:=url.Parse(address)
		p:=strings.ToLower(u.Path)
		if strings.HasSuffix(p,".mp4")||strings.HasSuffix(p,".m3u8"){return address}
		return ""
	}
	// Only the actual HTML video/source elements and the named public player
	// data object are eligible; never scan arbitrary scripts for hidden links.
	for _, video:=range publicVideoElements(root,"video"){
		if !visiblePublicVideoNode(video)||publicVideoRestrictedNode(video){continue}
		if address:=accept(providerHTMLAttr(video,"src"));address!=""{return address}
		for _, node:=range publicVideoElements(video,"source"){if address:=accept(providerHTMLAttr(node,"src"));address!=""{return address}}
	}
	for _, script:=range publicVideoElements(root,"script"){
		if m:=publicVideoScriptSrc.FindStringSubmatch(providerHTMLTextRaw(script));len(m)==2{
			if address:=accept(m[1]);address!=""{return address}
		}
	}
	return ""
}

func providerHTMLTextRaw(node *html.Node)string{
	var out strings.Builder
	for n:=node.FirstChild;n!=nil;n=n.NextSibling{if n.Type==html.TextNode{out.WriteString(n.Data)}}
	return out.String()
}

func(d *Downloader) resolvePublicVideoMedia(ctx context.Context,task Task)(providerMedia,error){
	source,id,ok:=splitProviderDramaID(task.DramaID)
	if !ok||publicVideoDetailPath(source,id)==""||task.Chapter.VIP{return providerMedia{},errors.New("播放身份無效或非公開集數")}
	// Re-read the authoritative detail. Never trust a supplied playback URL
	// or accept a chapter from another title. This also refreshes stale routes.
	_,chapters,err:=d.fetchPublicVideoDetail(ctx,source,id)
	if err!=nil{return providerMedia{},err}
	var selected *Chapter
	for i:=range chapters{if chapters[i].ID==task.Chapter.ID{selected=&chapters[i];break}}
	if selected==nil{return providerMedia{},errors.New("分集已變更，請重新整理詳情")}
	pages:=append([]string{selected.PageURL},selected.PlaybackVariants...)
	var candidates []providerMedia
	for _, page:=range pages{
		if ctx.Err()!=nil{return providerMedia{},ctx.Err()}
		// Bound secondary page discovery; do not delay working primary media
		// on every unavailable route.
		pageCtx:=ctx
		cancel:=func(){}
		if len(candidates)>0 {pageCtx,cancel=context.WithTimeout(ctx,3*time.Second)}
		doc,actual,fetchErr:=d.fetchPublicVideoPage(pageCtx,source,page)
		cancel()
		if fetchErr!=nil{continue}
		if media:=publicVideoMediaURL(source,actual,doc);media!=""{
			candidates=append(candidates,providerMedia{URL:media,Referer:actual,StandardHTTP:true})
		}
		if len(candidates)>=2{break}
	}
	if len(candidates)==0{return providerMedia{},errors.New(publicVideoSourceName(source)+"未提供可直接播放的公開媒體網址，可能需官方播放器或網站驗證")}
	candidate:=candidates[0]
	candidate.Variants=candidates[1:]
	return d.prepareWebProviderMediaWithFallback(ctx,candidate,publicVideoSourceName(source))
}

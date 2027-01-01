package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"

	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"

	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	sourceHuangguoAI      = "huangguoai"
	sourceHuangguoVideo   = "huangguo-video"
	sourceHuangdou        = "huangdou"
	sourceHongguo         = "hongguo"
	sourceHuangju         = "huangju"
	sourceYeguo           = "yeguo"
	sourceDSD             = "dsd"
	sourceCloudFront      = "cloudfront"
	legacyKanmMovieSource = "kanmovie"
	sourceDuoduo          = "duoduo"
	sourceHanxiaoquan     = "hanxiaoquan"
	sourceHeitao          = "heitao"
	sourceGuipian         = "guipian"
	sourceMissAV          = "missav"
	sourceIkanBot         = "ikanbot"
	sourcePPP             = "ppp"
	sourceMadou           = "madou"
	source91Porna         = "91porna"
	sourceChaoliu         = "chaoliu"

	providerMaxBodyBytes = 20 * 1024 * 1024
	providerTimeout      = 12 * time.Second
)

var (
	huangguoAIBaseURL       = "https://huangguoai.com"
	huangguoAIBaseMirrors   = []string{"https://huangguoai.com", "https://thu.lbvrhyir.cc", "https://pku.xxbgwypx.cc", "https://ttvoij.ediayikma.cc", "https://thu.ediayikma.cc", "https://pku.ediayikma.cc", "https://fdu.ediayikma.cc", "https://thu.agdkczeyx.cc"}
	huangguoAIMirrorDomains = []string{"lbvrhyir.cc", "xxbgwypx.cc", "ediayikma.cc", "agdkczeyx.cc"}
	huangguoVideoBaseURL    = "https://huangguo.video"

	huangguoAISlugs = []string{"recommend", "newest", "ai-duanju", "ai-manju", "ranks/hot"}
	// ai-huanlian/ai-mogai entries below are legacy-record name mappings only;
	// those categories are offline upstream and no longer requested.
	huangguoAITypeNames = map[string]string{"recommend": "精选推荐", "newest": "最近上新", "ai-duanju": "AI成人短剧", "ai-manju": "AI成人漫剧", "ai-huanlian": "AI换脸", "ai-mogai": "AI魔改", "ranks/hot": "排行榜"}

	reDetailHref      = regexp.MustCompile(`(?is)<a\b[^>]*href=["']([^"']*/detail/([^"'/?#]+)[^"']*)["'][^>]*>.*?</a>`)
	reDramaCardStart  = regexp.MustCompile(`(?is)<div\b[^>]*class=["'][^"']*\bhg-drama-card\b[^"']*["'][^>]*>`)
	reVideoCard       = regexp.MustCompile(`(?is)<article\b[^>]*class=["'][^"']*\bvideo-card\b[^"']*["'][^>]*>.*?</article>`)
	reAnyArticle      = regexp.MustCompile(`(?is)<article\b[^>]*>.*?</article>`)
	reHuangguoLink    = regexp.MustCompile(`(?is)<a\b[^>]*href=["']([^"']*/(?:series|video)/([^"'/?#]+)[^"']*)["'][^>]*>.*?</a>`)
	reAIEpisodeLink   = regexp.MustCompile(`(?is)<a\b[^>]*href=["']([^"']*/video/[^"']+)["'][^>]*>.*?</a>`)
	reTitleTag        = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reH1Tag           = regexp.MustCompile(`(?is)<h1[^>]*>(.*?)</h1>`)
	reDescMeta        = regexp.MustCompile(`(?is)<meta\b[^>]*(?:name|property)=["'](?:description|og:description)["'][^>]*content=["']([^"']+)["'][^>]*>`)
	reEpisodeNumber   = regexp.MustCompile(`(?i)(?:第\s*0*(\d+)\s*(?:集|话|期)|(?:更新至|共|全)\s*0*(\d+)\s*(?:集|话|期)|(?:episode|ep)\s*#?\s*0*(\d+))`)
	reResolution      = regexp.MustCompile(`(?i)RESOLUTION\s*=\s*(\d+)x(\d+)`)
	reBandwidth       = regexp.MustCompile(`(?i)(?:AVERAGE-)?BANDWIDTH\s*=\s*(\d+)`)
	reDataHLS         = regexp.MustCompile(`(?is)data-hls=["']([^"']+)["']`)
	reDataPlaySrc     = regexp.MustCompile(`(?is)data-play-src=["']([^"']+)["']`)
	reMediaFieldValue = regexp.MustCompile(`(?is)["']?(?:videoSrc|videoUrl|playUrl|src|url)["']?\s*[:=]\s*["']([^"']+\.(?:m3u8|mp4)(?:[^"']*)?)["']`)
	reDateText        = regexp.MustCompile(`\d{4}-\d{1,2}-\d{1,2}`)
	reViewsText       = regexp.MustCompile(`(?i)[0-9]+(?:\.[0-9]+)?\s*[w万]?\s*次播放`)
	reScoreText       = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?\s*分`)
)

type providerEpisode struct {
	Key   string
	Title string
	URL   string
	Index int
	HLS   string
	VIP   bool
}

// huangguoPaidMarker reports an explicit paid/VIP marker in a
// card or episode block. Only unambiguous markers count; a
// title merely containing 付費 as story text still marks —
// the marker classes/text the site renders are the same
// strings, and a false VIP label is safer than hiding paywall.
var huangguoPaidMarker = regexp.MustCompile(`(?i)\bVIP\b|付費|付费|會員專享|会员专享|會員限定|会员限定`)

var huangguoPaidClass = regexp.MustCompile(`(?i)class=["'][^"']*\b(?:vip|paid)\b[^"']*["']`)

var huangguoEpisodeTotal = regexp.MustCompile(`(?:更新至|共|全)\s*0*(\d+)\s*(?:集|话|話|期)`)

func huangguoCardEpisodeTotal(text string) int {
	match := huangguoEpisodeTotal.FindStringSubmatch(text)
	if len(match) < 2 {
		return 0
	}
	count, err := strconv.Atoi(match[1])
	if err != nil || count < 1 || count > 100000 {
		return 0
	}
	return count
}

// huangguoCardTags reads tag chips/links a card itself carries
// (hg-tag classes or /tag/ anchors); nothing is inferred.
func huangguoCardTags(block string) []string {
	tags := extractTags(block)
	seen := map[string]bool{}
	for _, tag := range tags {
		seen[tag] = true
	}
	for _, match := range categoryAnchorPattern.FindAllStringSubmatch(block, -1) {
		href := html.UnescapeString(extractAttr("<a "+match[1]+">", "href"))
		address, err := url.Parse(href)
		if err != nil || !strings.Contains(address.Path, "/tag/") {
			continue
		}
		name := cleanText(match[2])
		if name != "" && len([]rune(name)) <= 24 && !seen[name] && len(tags) < 16 {
			seen[name] = true
			tags = append(tags, name)
		}
	}
	return tags
}

func huangguoBlockVIP(block string) bool {
	return huangguoPaidMarker.MatchString(cleanText(block)) ||
		huangguoPaidClass.MatchString(block)
}

func providerDramaID(source, sourceID string) string {
	return source + ":" + strings.TrimSpace(sourceID)
}

func providerChapterID(source, sourceID, chapterKey string) string {
	return source + ":" + strings.TrimSpace(sourceID) + ":" + strings.TrimSpace(chapterKey)
}

func splitProviderDramaID(id string) (source, sourceID string, ok bool) {
	source, sourceID, ok = strings.Cut(strings.TrimSpace(id), ":")
	source = canonicalProviderSource(source)
	if !ok || strings.TrimSpace(sourceID) == "" {
		return "", "", false
	}
	if !isHuangguoProviderSource(source) {
		return "", "", false
	}
	return source, strings.TrimSpace(sourceID), true
}

func isHuangguoProviderSource(source string) bool {
	switch canonicalProviderSource(source) {
	case sourceHuangguoAI, sourceHuangguoVideo, sourceHuangdou, sourceHongguo, sourceHuangju, sourceYeguo, sourceDSD, sourceCloudFront, sourceDuoduo, sourceHanxiaoquan, sourceHeitao, sourceGuipian, sourceFourKVM, sourceKKYS, sourceJisu, sourceXYKK, sourceNunuyy, sourceMissAV, sourceIkanBot, sourcePPP, sourceMadou, source91Porna, sourceChaoliu, sourceDDYS, sourceCZ, sourceJable, sourcePPNix, sourceGimyAI, sourceKubo, sourceSA, sourceDDMF, sourceHaopian, sourceJuchangTV, sourceHSck123, sourceHSck, sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceGetAV, source5lxtv, sourceJavrate, sourceHuaduys, sourceXO, sourceMaple, sourceShise, sourceJinguo:
		return true
	default:
		return false
	}
}

func canonicalProviderSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "huangguo", "huangguoai", "huangguoai.com":
		return sourceHuangguoAI
	case "huangguo-video", "huangguo.video":
		return sourceHuangguoVideo
	case "huangdou", "tideember.cc", "xqjurgek.top":
		return sourceHuangdou
	case "hongguo", "hongguoduanju.com", "hongguo-js":
		// hongguo-js was the stage-2 pure_core UI source id. The alias
		// exists only so legacy records reuse the cover cache;
		// nativeAuthorizeInput rejects this identity for every other
		// native action.
		return sourceHongguo
	case "huangju", "huangju.net", "api.huangju.net":
		return sourceHuangju
	case "yeguo", "ygdj7.com", "www.ygdj7.com", "ygdj15.com", "www.ygdj15.com", "analyze.buxefaex.cc", "attract.vgbyziuz.cc", "as.vgbyziuz.cc", "anyway.vgbyziuz.cc", "delta.ygrwdsgt.cc", "yeguodj.com", "www.yeguodj.com":
		return sourceYeguo
	case "dsd", "dsd.com.se", "www.dsd.com.se":
		return sourceDSD
	case "cloudfront":
		return sourceCloudFront
	case "kanmovie", "kanmovie.com", "www.kanmovie.com":
		return legacyKanmMovieSource
	case "duoduo", "duoduozhuiju.com", "323433ssdfd.top", "duoduosdf12223234334.top", "xds2435u23422342342u.top", "dduotv01.top":
		return sourceDuoduo
	case "hanxiaoquan", "jennyhow.com", "www.jennyhow.com":
		return sourceHanxiaoquan
	case "heitao", "heitaodj.com", "www.heitaodj.com":
		return sourceHeitao
	case "guipian", "guipianwu.com", "www.guipianwu.com":
		return sourceGuipian
	case "fourkvm", "4kvm.net", "www.4kvm.net":
		return sourceFourKVM
	case "kkys", "kkys01.com", "www.kkys01.com", "kkys20.com", "www.kkys20.com", "kkys24.com", "www.kkys24.com", "kkys25.com", "www.kkys25.com", "kkys26.com", "www.kkys26.com":
		return sourceKKYS
	case "jisuzhuiju", "jisuzhuiju.com", "www.jisuzhuiju.com":
		return sourceJisu
	case "xykk", "gitube.tv", "www.gitube.tv", "xykk.tv", "www.xykk.tv":
		return sourceXYKK
	case "nunuyy", "nnyy", "nnyy.in", "www.nnyy.in":
		return sourceNunuyy
	case "ikanbot", "ikanbot.com", "www.ikanbot.com", "www1.ikanbot.com", "admin-api.aikanbot.com":
		return sourceIkanBot
	case "ppp", "ppp.porn", "www.ppp.porn", "cdnlab.live":
		return sourcePPP
	case "madou", "madou.club", "www.madou.club", "dash.madou.club":
		return sourceMadou
	case "91porna", "91porna.com", "www.91porna.com":
		return source91Porna
	case "chaoliu", "潮流av", "18av", "mjv001.com", "mjv002.com", "mjv003.com", "mjv004.com", "mjv005.com", "mjv006.com", "mjv007.com", "mjv008.com", "mjv009.com", "mjv010.com", "mjv011.com", "mjv012.com", "mjv013.com", "mjv014.com", "mjv015.com":
		return sourceChaoliu
	case "missav", "missav.ai", "www.missav.ai", "missav.ws", "www.missav.ws", "missav.live", "www.missav.live", "missav123.com", "www.missav123.com":
		return sourceMissAV
	case "ddys", "ddys.io", "www.ddys.io", "dduanys.lol", "dduanys.homes", "dduanys.beauty":
		return sourceDDYS
	case "4kcz", "4kcz.com", "www.4kcz.com", "cz01.vip", "www.cz01.vip":
		return sourceCZ
	case "jable", "jable.tv", "www.jable.tv":
		return sourceJable
	case "ppnix", "ppnix.com", "www.ppnix.com":
		return sourcePPNix
	case "sa", "lsjys11.com", "www.lsjys11.com":
		return sourceSA
	case "ddmf", "ddmf.net", "www.ddmf.net":
		return sourceDDMF
	case "haopian", "haopianwang.com", "www.haopianwang.com":
		return sourceHaopian
	case "juchangtv", "juchangtv.cc", "www.juchangtv.cc":
		return sourceJuchangTV
	case "gimyai", "gimyai.tw", "www.gimyai.tw":
		return sourceGimyAI
	case "123kubo", "kubo", "123kubo.net", "www.123kubo.net":
		return sourceKubo
	case "maple", "8maple", "8maple.st", "www.8maple.st", "play.8maple.st":
		return sourceMaple
	case "hsck123", "hsck123.25img.com", "hsck123.26img.com":
		return sourceHSck123
	case "123av", "123av.com", "www.123av.com":
		return sourceAV123
	case "7mmtv", "7mmtv.sx", "www.7mmtv.sx":
		return source7MMTV
	case "rou", "rou.video", "www.rou.video":
		return sourceRou
	case "xmorex", "xmorex.com", "www.xmorex.com", "tw.xmorex.com":
		return sourceXMOREX
	case "sex8zy", "sex8zy1.com", "www.sex8zy1.com", "sex8zy.com", "www.sex8zy.com":
		return sourceSex8zy
	case "hsck", "hsck.la", "www.hsck.la":
		return sourceHSck
	case "getav", "getav.net", "www.getav.net":
		return sourceGetAV
	case "5lxtv", "5lxtv.com", "www.5lxtv.com":
		return source5lxtv
	case "javrate", "javrate.com", "www.javrate.com":
		return sourceJavrate
	case "huaduys", "huaduys.org", "www.huaduys.org", "rb.huaduys.org",
		"long.huaduys.org", "ww.huaduys.org", "rb1.huaduys.org",
		"rb2.huaduys.org", "rb3.huaduys.org", "huaduys.vip",
		"www.huaduys.vip", "skbf.huaduys.vip", "huaduys.com",
		"www.huaduys.com":
		return sourceHuaduys
	case "xo", "xojav.tv", "www.xojav.tv":
		return sourceXO
	case "shise", "shise.me", "www.shise.me", "tw.shise.me":
		return sourceShise
	case "jinguo", "jinguoduanju", "jinguoduanju.app", "www.jinguoduanju.app", "play.jinguoduanju.app", "jgdj.app", "www.jgdj.app":
		return sourceJinguo
	default:
		return strings.TrimSpace(source)
	}
}

func mergeDramaMetadata(base, extra Drama) Drama {
	if base.VIP == nil && extra.VIP != nil {
		value := *extra.VIP
		base.VIP = &value
	}
	if extra.SortMetadata != nil && (base.SortMetadata == nil || extra.SortMetadata.CheckedAt.After(base.SortMetadata.CheckedAt)) {
		base.SortMetadata = extra.SortMetadata
	}
	if strings.TrimSpace(base.ID) == "" {
		base.ID = extra.ID
	}
	if strings.TrimSpace(base.Source) == "" {
		base.Source = extra.Source
	}
	if strings.TrimSpace(base.SourceID) == "" {
		base.SourceID = extra.SourceID
	}
	if strings.TrimSpace(base.Title) == "" {
		base.Title = extra.Title
	}
	if strings.TrimSpace(base.Name) == "" {
		base.Name = extra.Name
	}
	if strings.TrimSpace(base.Desc) == "" {
		base.Desc = extra.Desc
	}
	if strings.TrimSpace(base.Intro) == "" {
		base.Intro = extra.Intro
	}
	if coverPathFromAny(base.Cover) == "" {
		base.Cover = extra.Cover
	}
	if coverPathFromAny(base.CoverURL) == "" {
		base.CoverURL = extra.CoverURL
	}
	if valueEmpty(base.TotalEpisode) {
		base.TotalEpisode = extra.TotalEpisode
	}
	if valueEmpty(base.EpisodeCount) {
		base.EpisodeCount = extra.EpisodeCount
	}
	if strings.TrimSpace(base.ChannelName) == "" {
		base.ChannelName = extra.ChannelName
	}
	if strings.TrimSpace(base.CategoryName) == "" || (base.CategoryName == "首页" && extra.CategoryName != "") {
		base.CategoryName = extra.CategoryName
	}
	if strings.TrimSpace(base.Remark) == "" || base.Remark == "在线观看" {
		base.Remark = extra.Remark
	}
	if strings.TrimSpace(base.Score) == "" {
		base.Score = extra.Score
	}
	if strings.TrimSpace(base.Views) == "" {
		base.Views = extra.Views
	}
	if strings.TrimSpace(base.Heat) == "" {
		base.Heat = extra.Heat
	}
	if strings.TrimSpace(base.OnlineDate) == "" {
		base.OnlineDate = extra.OnlineDate
	}
	if len(base.Tags) == 0 {
		base.Tags = extra.Tags
	}
	if base.ReleaseStatus == "" || base.ReleaseStatus == "unknown" {
		base.ReleaseStatus = extra.ReleaseStatus
	}
	if dramaProvider(base) == sourceHuangguoAI && base.ID == extra.ID {
		_, sourceID, _ := splitProviderDramaID(base.ID)
		if title := firstHuangguoTitle(sourceID, base.Title, base.Name, extra.Title, extra.Name); title != "" {
			base.Title, base.Name = title, title
		}
	}
	return base
}

func valueEmpty(v any) bool {
	if v == nil {
		return true
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	return s == "" || s == "0" || s == "<nil>"
}

func (d *Downloader) GetHuangguoChapters(ctx context.Context, source, sourceID string) (string, []Chapter, error) {
	if retiredCatalogSource(source) {
		return "", nil, retiredSourceError(source)
	}
	switch canonicalProviderSource(source) {
	case sourceHuangguoAI:
		return d.fetchHuangguoAIChapters(ctx, sourceID)
	case sourceHuangguoVideo:
		return d.fetchHuangguoVideoChapters(ctx, sourceID)
	case sourceHongguo:
		return d.fetchHongguoChapters(ctx, sourceID)
	case sourceHuangju:
		drama, chapters, err := d.fetchHuangjuDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceYeguo:
		drama, chapters, err := d.fetchYeguoDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceJinguo:
		drama, chapters, err := d.fetchJinguoDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceDSD:
		drama, chapters, err := d.fetchDSDDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceDuoduo:
		drama, chapters, err := d.fetchDuoduoDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceHanxiaoquan:
		drama, chapters, err := d.fetchHanxiaoquanDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceFourKVM, sourceKKYS, sourceXYKK, sourceNunuyy:
		drama, chapters, err := d.fetchManifestDetail(ctx, canonicalProviderSource(source), sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceChaoliu:
		drama, chapters, err := d.fetchChaoliuDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceShise, source5lxtv:
		drama, chapters, err := d.fetchNewSourceDetail(ctx, canonicalProviderSource(source), sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceMissAV, sourcePPP, sourceMadou:
		drama, chapters, err := d.fetchAdultDetail(ctx, canonicalProviderSource(source), sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceIkanBot:
		drama, chapters, err := d.fetchIkanbotDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourcePPNix, sourceGimyAI, sourceMaple:
		drama, chapters, err := d.fetchGeneralNewDetail(ctx, canonicalProviderSource(source), sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceJable:
		drama, chapters, err := d.fetchJableDetail(ctx, sourceID)
		return drama.DisplayTitle(), chapters, err
	case sourceCloudFront:
		return d.fetchLegacyChapters(ctx, sourceID)
	default:
		return "", nil, fmt.Errorf("unsupported provider source: %s", source)
	}
}

func (d *Downloader) fetchHuangguoAIChapters(ctx context.Context, sourceID string) (string, []Chapter, error) {
	drama, chapters, err := d.fetchHuangguoAIDetail(ctx, sourceID)
	return drama.DisplayTitle(), chapters, err
}

func (d *Downloader) fetchHuangguoVideoChapters(ctx context.Context, sourceID string) (string, []Chapter, error) {
	drama, chapters, err := d.fetchHuangguoVideoDetail(ctx, sourceID)
	return drama.DisplayTitle(), chapters, err
}

func (d *Downloader) fetchHuangguoVideoDetail(ctx context.Context, sourceID string) (Drama, []Chapter, error) {
	sourceID = strings.Trim(strings.TrimSpace(sourceID), "/")
	if sourceID == "" {
		return Drama{}, nil, fmt.Errorf("empty huangguo-video sourceID")
	}
	detailPath := sourceID
	if !strings.HasPrefix(detailPath, "series/") && !strings.HasPrefix(detailPath, "video/") {
		detailPath = "series/" + detailPath
	}
	detailURL := strings.TrimRight(huangguoVideoBaseURL, "/") + "/" + detailPath
	body, err := d.fetchProviderText(ctx, detailURL, huangguoVideoBaseURL+"/")
	if err != nil {
		return Drama{}, nil, err
	}
	drama := huangguoDetailMetadata(body, detailURL, sourceHuangguoVideo, sourceID)
	title := drama.DisplayTitle()
	var episodes []providerEpisode
	if strings.HasPrefix(detailPath, "video/") {
		if hls := parseDataHLS(body, detailURL); hls != "" {
			episodes = []providerEpisode{{Key: "1", Title: title, URL: detailURL, Index: 1, HLS: hls}}
		}
	} else {
		episodes = parseHuangguoVideoEpisodes(body, detailURL)
	}
	if len(episodes) == 0 {
		if hls := parseDataHLS(body, detailURL); hls != "" {
			episodes = []providerEpisode{{Key: "1", Title: title, URL: detailURL, Index: 1, HLS: hls}}
		}
	}
	var chapters []Chapter
	for _, ep := range episodes {
		hlsURL := ep.HLS
		idx := ep.Index
		if idx <= 0 {
			idx = len(chapters) + 1
		}
		chapterTitle := strings.TrimSpace(ep.Title)
		if chapterTitle == "" {
			chapterTitle = fmt.Sprintf("第%d集", idx)
		}
		key := ep.Key
		if key == "" {
			key = strconv.Itoa(idx)
		}
		chapters = append(chapters, Chapter{VIP: ep.VIP, ID: providerChapterID(sourceHuangguoVideo, sourceID, key), Source: sourceHuangguoVideo, Title: chapterTitle, VideoURL: hlsURL, PageURL: ep.URL, CurrentEpisode: rawEpisode(idx)})
	}
	sortProviderChapters(chapters)
	return drama, uniqueChapters(chapters), nil
}

func (d *Downloader) fetchProviderText(ctx context.Context, rawURL, referer string) (string, error) {
	source := providerSourceForURL(rawURL)
	retries := d.cfg.Retries
	if retries <= 0 {
		retries = 3
	}
	if attempts, ok := ctx.Value(providerTextAttemptsKey{}).(int); ok && attempts > 0 {
		retries = attempts
	}
	if referer == "" {
		referer = rawURL
	}
	candidates := d.providerURLCandidates(rawURL)
	var lastErr error
	tried := 0
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		attempts := retries
		if len(candidates) > 1 {
			attempts = 1
		}
		for attempt := 1; attempt <= attempts; attempt++ {
			tried++
			if attempt > 1 {
				select {
				case <-time.After(time.Duration(attempt) * time.Second):
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			started := time.Now()
			recordAttempt := func(requestErr error) {
				// 黃果AI candidates were health-ordered but never
				// recorded, so ordering had no data and the last
				// (possibly slow) success stayed pinned first.
				if source == sourceChaoliu || source == sourceHuangguoAI {
					d.recordProviderEndpoint(source, "site", candidate, time.Since(started), requestErr)
				}
			}
			timeout := providerTimeout
			if budget, ok := ctx.Value(providerTextTimeoutKey{}).(time.Duration); ok && budget > 0 {
				timeout = budget
			}
			if len(candidates) > 1 {
				timeout = 5 * time.Second
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, candidate, nil)
			if err != nil {
				lastErr = err
				recordAttempt(err)
				return "", err
			}
			req.Header.Set("User-Agent", userAgent)
			if agent, ok := ctx.Value(providerTextUserAgentKey{}).(string); ok && agent != "" {
				req.Header.Set("User-Agent", agent)
			}
			if providerSourceForURL(rawURL) != "" {
				req.Header.Set("Referer", providerRefererForURL(candidate, referer))
			} else {
				req.Header.Set("Referer", referer)
			}
			req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
			if cookie, ok := ctx.Value(providerTextCookieKey{}).(string); ok && cookie != "" {
				req.Header.Set("Cookie", cookie)
			}
			// Human-verification session: inject the
			// user-passed Cloudflare cookie with the exact WebView user
			// agent, only for that source's allowlisted hosts and only
			// while the session is fresh. Covers catalog/search/detail
			// and the playback-page fetch, which all come through here.
			applyVerificationSession(req, d.cfg.dataDir, source)
			if noCache, _ := ctx.Value(providerTextNoCacheKey{}).(bool); noCache {
				req.Header.Set("Cache-Control", "no-cache")
			}
			resp, err := d.doCatalogRequestWithTimeout(req, timeout)
			if err != nil {
				lastErr = err
				recordAttempt(err)
				var backoff *requestBackoff
				if errors.As(err, &backoff) {
					break
				}
				continue
			}
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, providerMaxBodyBytes+1))
			closeErr := resp.Body.Close()
			if readErr != nil {
				lastErr = readErr
				recordAttempt(readErr)
				continue
			}
			if closeErr != nil {
				lastErr = closeErr
				recordAttempt(closeErr)
				continue
			}
			if len(body) > providerMaxBodyBytes {
				lastErr = fmt.Errorf("response exceeds %d bytes", providerMaxBodyBytes)
				recordAttempt(lastErr)
				continue
			}
			blockReason := catalogResponseBlockReason(resp, body)
			if resp.StatusCode < 200 || resp.StatusCode >= 300 || blockReason != "" {
				lastErr = d.catalogResponseError(req, resp, body)
				recordAttempt(lastErr)
				// Chaoliu mirrors can differ in availability: retry temporary
				// access denials against the next explicitly allow-listed site.
				temporaryDenial := source == sourceChaoliu &&
					(resp.StatusCode == http.StatusForbidden ||
						resp.StatusCode == http.StatusTooManyRequests ||
						resp.StatusCode == http.StatusServiceUnavailable)
				if blockReason != "" || (resp.StatusCode >= 400 && resp.StatusCode < 500 &&
					resp.StatusCode != http.StatusRequestTimeout && !temporaryDenial) {
					break
				}
				continue
			}
			if validator, ok := ctx.Value(providerTextValidatorKey{}).(providerTextValidator); ok && validator != nil {
				if validationErr := validator(candidate, resp.StatusCode, body); validationErr != nil {
					lastErr = validationErr
					recordAttempt(validationErr)
					continue
				}
			}
			effectiveURL := req.URL
			if resp.Request != nil && resp.Request.URL != nil {
				effectiveURL = resp.Request.URL
			}
			if source == sourceChaoliu && !isChaoliuSiteHost(effectiveURL.Hostname()) {
				lastErr = fmt.Errorf("chaoliu 請求重新導向至未允許的站點：%s", effectiveURL.Hostname())
				recordAttempt(lastErr)
				continue
			}
			if source != "" {
				d.providerMu.Lock()
				if d.providerHosts == nil {
					d.providerHosts = map[string]string{}
				}
				d.providerHosts[source] = effectiveURL.Scheme + "://" + effectiveURL.Host
				d.providerMu.Unlock()
			}
			recordAttempt(nil)
			rememberPlaybackResponseURL(ctx, rawURL, resp)
			return string(body), nil
		}
	}
	if len(candidates) > 1 && lastErr != nil {
		sourceName := "黃果來源"
		if source == sourceChaoliu {
			sourceName = "chaoliu"
		}
		return "", fmt.Errorf("%s 要求失敗：已嘗試 %d 個網域，最後錯誤：%w", sourceName, tried, lastErr)
	}
	return "", lastErr
}

func providerURLCandidates(rawURL string) []string {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Hostname() != "huangguoai.com" && !isHuangguoAIMirrorHost(strings.ToLower(u.Hostname()))) {
		return []string{rawURL}
	}
	out := make([]string, 0, len(huangguoAIBaseMirrors)+8)
	seen := map[string]bool{}
	add := func(candidate string) {
		if candidate == "" || seen[candidate] {
			return
		}
		seen[candidate] = true
		out = append(out, candidate)
	}
	for i, mirror := range huangguoAIBaseMirrors {
		if i == 1 {
			for _, generated := range generatedHuangguoAIMirrors(rawURL, 8) {
				add(rehostProviderURL(u, generated))
			}
		}
		add(rehostProviderURL(u, mirror))
	}
	if len(out) == 0 {
		return []string{rawURL}
	}
	return out
}

func rehostProviderURL(u *url.URL, mirror string) string {
	mu, err := url.Parse(mirror)
	if err != nil || mu.Host == "" {
		return ""
	}
	copyURL := *u
	copyURL.Scheme = mu.Scheme
	copyURL.Host = mu.Host
	return copyURL.String()
}

func generatedHuangguoAIMirrors(seed string, n int) []string {
	if n <= 0 {
		return nil
	}
	out := make([]string, 0, n)
	seen := map[string]bool{}
	for i := 0; len(out) < n && i < n*4; i++ {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", seed, i)))
		hexText := fmt.Sprintf("%x", sum[:])
		sub := strings.TrimLeft(hexText[:6], "0123456789")
		if len(sub) < 4 {
			sub = hexText[6:12]
		}
		if len(sub) > 6 {
			sub = sub[:6]
		}
		if len(sub) < 3 || seen[sub] {
			continue
		}
		seen[sub] = true
		out = append(out, "https://"+sub+"."+huangguoAIMirrorDomains[len(out)%len(huangguoAIMirrorDomains)])
	}
	return out
}

func providerRefererForURL(candidate, fallback string) string {
	target, err := url.Parse(candidate)
	previous, previousErr := url.Parse(fallback)
	if err != nil || target.Host == "" || previousErr != nil || previous.Host == "" {
		return fallback
	}
	if source := providerSourceForURL(fallback); source != "" && (source == providerSourceForURL(candidate) || providerSourceForURL(candidate) == "") {
		previous.Scheme, previous.Host = target.Scheme, target.Host
	}
	previous.Fragment = ""
	return previous.String()
}

var (
	huangguoImageTagPattern = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	huangguoVideoTagPattern = regexp.MustCompile(`(?is)<video\b[^>]*>`)
)

func huangguoPosterCandidates(fragment, pageURL string) []string {
	var addresses []string
	add := func(raw string) {
		addresses = append(addresses, providerCoverAddresses(raw, pageURL)...)
	}
	for _, tag := range huangguoImageTagPattern.FindAllString(fragment, -1) {
		for _, attribute := range []string{
			"data-original", "data-original-src", "data-lazy-src", "data-src",
			"data-lazyload", "data-url", "data-image", "data-srcset", "srcset", "src",
		} {
			raw := extractAttr(tag, attribute)
			if raw == "" {
				continue
			}
			if strings.Contains(attribute, "srcset") {
				for _, entry := range strings.Split(raw, ",") {
					if fields := strings.Fields(strings.TrimSpace(entry)); len(fields) > 0 {
						add(fields[0])
					}
				}
			} else {
				add(raw)
			}
		}
		if style := providerHTMLStyle(tag); style != "" {
			addrs := providerCSSImageAddresses(style, pageURL)
			addresses = append(addresses, addrs...)
		}
	}
	for _, tag := range huangguoVideoTagPattern.FindAllString(fragment, -1) {
		add(firstNonEmpty(extractAttr(tag, "poster"), extractAttr(tag, "data-poster")))
	}
	// Some of the AI cards put the lazy image URL on a picture/source element
	// or directly on the card as a background/data attribute.
	for _, tag := range huangguoHTMLTag.FindAllString(fragment, -1) {
		for _, attribute := range []string{"data-poster", "data-cover", "data-image", "data-background-image", "data-bg"} {
			add(extractAttr(tag, attribute))
		}
		if style := providerHTMLStyle(tag); style != "" {
			addresses = append(addresses, providerCSSImageAddresses(style, pageURL)...)
		}
	}
	return nativeUniqueCoverAddresses(addresses...)
}

func parseHuangguoAIDramaCards(rawHTML, pageURL, category string) []Drama {
	positions := map[string]int{}
	var out []Drama
	add := func(dr Drama) {
		if dr.ID == "" || dr.SourceID == "" {
			return
		}
		if position, found := positions[dr.SourceID]; found {
			out[position] = mergeDramaMetadata(out[position], dr)
			return
		}
		positions[dr.SourceID] = len(out)
		out = append(out, dr)
	}
	markup := huangguoNonContent.ReplaceAllString(rawHTML, "")
	for _, block := range splitHuangguoAICardBlocks(markup) {
		sourceID := cleanID(firstNonEmpty(extractAttr(block, "data-track-id"), detailIDFromString(extractAttr(block, "href"))))
		if sourceID == "" {
			if m := reDetailHref.FindStringSubmatch(block); len(m) > 2 {
				sourceID = cleanID(m[2])
			}
		}
		if sourceID == "" {
			continue
		}
		title := huangguoCardTitle(block, sourceID)
		coverCandidates := huangguoPosterCandidates(block, pageURL)
		cover := firstNonEmpty(coverCandidates...)
		desc := firstNonEmpty(extractByClassText(block, "hg-drama-card__desc"), extractDescription(block))
		score := firstNonEmpty(extractByClassText(block, "hg-drama-card__score"), firstMatchText(reScoreText, block))
		episodeBlock := huangguoClassBlock(block, "hg-drama-card__episode")
		episode := firstNonEmpty(extractAttr(episodeBlock, "data-ep-base"), cleanText(episodeBlock))
		badge := extractByClassText(block, "hg-drama-card__badge")
		remark := strings.TrimSpace(strings.Join(nonEmptyStrings(badge, episode), " "))
		if remark == "" {
			remark = "在线观看"
		}
		views := normalizeViews(firstNonEmpty(firstMatchText(reViewsText, block), extractByClassText(block, "hg-drama-card__views"), extractByClassText(block, "hg-drama-card__play")))
		online := normalizeDate(firstMatchText(reDateText, block))
		tags := extractTags(block)
		typeName := firstNonEmpty(extractAttr(block, "data-track-type-name"), category)
		if title == "" {
			title = sourceID
		}
		dr := Drama{ID: providerDramaID(sourceHuangguoAI, sourceID), Source: sourceHuangguoAI, SourceID: sourceID, Title: title, Name: title, Desc: desc, Intro: desc, Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates), CategoryName: typeName, ChannelName: "huangguoai.com", Remark: remark, Score: score, Views: views, OnlineDate: online, Tags: tags}
		if n := episodeIndex(episode, 0); n > 0 {
			dr.TotalEpisode = n
			dr.EpisodeCount = n
		}
		add(dr)
	}
	for _, m := range reDetailHref.FindAllStringSubmatchIndex(markup, -1) {
		if len(m) < 6 || m[4] < 0 || m[5] < 0 {
			continue
		}
		sourceID := cleanID(markup[m[4]:m[5]])
		block := markup[m[0]:m[1]]
		title := firstHuangguoTitle(sourceID, huangguoCardTitle(block, sourceID), cleanText(block))
		if title == "" {
			continue
		}
		coverCandidates := huangguoPosterCandidates(block, pageURL)
		cover := firstNonEmpty(coverCandidates...)
		add(Drama{ID: providerDramaID(sourceHuangguoAI, sourceID), Source: sourceHuangguoAI, SourceID: sourceID, Title: title, Name: title, Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates), CategoryName: category, ChannelName: "huangguoai.com"})
	}
	for _, dr := range parseHuangguoAIJSONLDDramas(rawHTML, category, pageURL) {
		add(dr)
	}
	return out
}

func splitHuangguoAICardBlocks(raw string) []string {
	starts := reDramaCardStart.FindAllStringIndex(raw, -1)
	blocks := make([]string, 0, len(starts))
	for i, m := range starts {
		end := len(raw)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		blocks = append(blocks, huangguoElementBlock(raw[:end], m[0], m[1], "div"))
	}
	return blocks
}

func parseHuangguoAIJSONLDDramas(raw, category string, pageURLs ...string) []Drama {
	pageURL := ""
	if len(pageURLs) > 0 {
		pageURL = pageURLs[0]
	}
	var out []Drama
	seen := map[string]bool{}
	for _, block := range regexp.MustCompile(`(?is)<script[^>]*type=["']application/ld\+json["'][^>]*>(.*?)</script>`).FindAllStringSubmatch(raw, -1) {
		if len(block) < 2 {
			continue
		}
		var value any
		if json.Unmarshal([]byte(html.UnescapeString(block[1])), &value) != nil {
			continue
		}
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case []any:
				for _, item := range x {
					walk(item)
				}
			case map[string]any:
				name, _ := x["name"].(string)
				itemURL, _ := x["url"].(string)
				id := detailIDFromString(itemURL)
				if id != "" && !huangguoTitleNeedsRepair(name, id) && !seen[id] {
					seen[id] = true
					title := cleanText(name)
					var coverAddresses []string
					for _, key := range []string{"image", "thumbnailUrl", "thumbnail", "poster"} {
						if image, ok := x[key]; ok {
							coverAddresses = append(coverAddresses, providerCoverAddresses(image, pageURL)...)
						}
					}
					coverAddresses = nativeUniqueCoverAddresses(coverAddresses...)
					cover := ""
					var candidates []string
					if len(coverAddresses) > 0 {
						cover = coverAddresses[0]
						candidates = append(candidates, coverAddresses[1:]...)
					}
					out = append(out, Drama{
						ID: providerDramaID(sourceHuangguoAI, id), Source: sourceHuangguoAI, SourceID: id,
						Title: title, Name: title, Cover: cover, CoverURL: cover, CoverCandidates: candidates,
						CategoryName: category, ChannelName: "huangguoai.com",
					})
				}
				for _, child := range x {
					walk(child)
				}
			}
		}
		walk(value)
	}
	return out
}

func parseHuangguoAIJSONCards(raw []byte, pageURL, category string) []Drama {
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []Drama
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, item := range x {
				walk(item)
			}
		case map[string]any:
			if dr, ok := dramaFromAIMap(x, pageURL, category); ok {
				if !seen[dr.SourceID] {
					seen[dr.SourceID] = true
					out = append(out, dr)
				}
				return
			}
			for _, child := range x {
				walk(child)
			}
		}
	}
	walk(decoded)
	return out
}

func dramaFromAIMap(m map[string]any, pageURL, category string) (Drama, bool) {
	sourceID := firstNonEmpty(mapString(m, "id"), mapString(m, "videoId"), mapString(m, "video_id"), mapString(m, "vid"), mapString(m, "slug"))
	if sourceID == "" {
		for _, v := range m {
			if s, ok := v.(string); ok {
				if id := detailIDFromString(s); id != "" {
					sourceID = id
					break
				}
			}
		}
	}
	if detailID := detailIDFromString(sourceID); detailID != "" {
		sourceID = detailID
	}
	sourceID = cleanID(sourceID)
	if sourceID == "" {
		return Drama{}, false
	}
	title := firstNonEmpty(mapString(m, "title"), mapString(m, "name"), mapString(m, "videoTitle"), mapString(m, "video_title"), mapString(m, "videoName"), mapString(m, "video_name"))
	if huangguoTitleNeedsRepair(title, sourceID) {
		return Drama{}, false
	}
	coverCandidates := providerCoverAddresses(m, pageURL)
	cover := firstNonEmpty(coverCandidates...)
	desc := firstNonEmpty(mapString(m, "desc"), mapString(m, "description"), mapString(m, "intro"), mapString(m, "summary"))
	eps := huangguoMapEpisodes(m)
	status := ""
	switch strings.ToLower(mapString(m, "is_finished")) {
	case "true", "1":
		status = "finished"
	case "false", "0":
		status = "ongoing"
	}
	remark := firstNonEmpty(mapString(m, "vod_remarks"), mapString(m, "remark"), mapString(m, "remarks"))
	if remark == "" && eps != "" {
		if strings.EqualFold(mapString(m, "is_finished"), "true") || mapString(m, "is_finished") == "1" {
			remark = "全" + eps + "集"
		} else {
			remark = "更新至 " + eps + " 集"
		}
	}
	score := firstNonEmpty(mapString(m, "score"), mapString(m, "rating"))
	if score != "" && !strings.Contains(score, "分") {
		score += "分"
	}
	views := normalizeViews(firstNonEmpty(mapString(m, "views"), mapString(m, "view_count"), mapString(m, "viewCount"), mapString(m, "view_num"), mapString(m, "viewNum"), mapString(m, "views_text"), mapString(m, "view_count_text"), mapString(m, "play_count"), mapString(m, "playCount"), mapString(m, "play_num"), mapString(m, "playNum"), mapString(m, "play_count_text"), mapString(m, "hits"), mapString(m, "hit_count"), mapString(m, "plays"), mapString(m, "play")))
	online := providerReleaseDate(firstNonEmpty(mapString(m, "onlineDate"), mapString(m, "online_date"), mapString(m, "online_time"), mapString(m, "onlineTime"), mapString(m, "publish_date"), mapString(m, "publishDate"), mapString(m, "publish_time"), mapString(m, "publishTime"), mapString(m, "release_date"), mapString(m, "releaseDate"), mapString(m, "created_at")))
	tags := mapStringSlice(m, "tags", "tag", "categories", "category")
	// is_original=1 is the site's 黃果原創 marker (breadcrumb
	// /original/, verified 2026-12-24); surface it as a tag so
	// detail shows it without displacing the episode badge.
	if mapString(m, "is_original") == "1" || strings.EqualFold(mapString(m, "is_original"), "true") {
		found := false
		for _, tag := range tags {
			if tag == "黃果原創" || tag == "黄果原创" {
				found = true
			}
		}
		if !found {
			tags = append([]string{"黃果原創"}, tags...)
		}
	}
	return Drama{ID: providerDramaID(sourceHuangguoAI, sourceID), Source: sourceHuangguoAI, SourceID: sourceID, Title: title, Name: title, Desc: desc, Intro: desc, Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates), TotalEpisode: eps, EpisodeCount: eps, CategoryName: category, ChannelName: "huangguoai.com", Remark: remark, Score: score, Views: views, Heat: mapString(m, "hot"), OnlineDate: online, Tags: tags, ReleaseStatus: status}, true
}

func parseHuangguoVideoCards(rawHTML, pageURL string) []Drama {
	blocks := reVideoCard.FindAllString(rawHTML, -1)
	if len(blocks) == 0 {
		for _, block := range reAnyArticle.FindAllString(rawHTML, -1) {
			if strings.Contains(strings.ToLower(block), "video-card") {
				blocks = append(blocks, block)
			}
		}
	}
	seen := map[string]bool{}
	var out []Drama
	for _, block := range blocks {
		link := reHuangguoLink.FindStringSubmatch(block)
		if len(link) < 3 {
			continue
		}
		path, sourceID := huangguoVideoSourceID(link[1])
		if sourceID == "" || seen[sourceID] {
			continue
		}
		seen[sourceID] = true
		title := firstNonEmpty(extractClosestAttr(block, 0, len(block), "title", "alt", "aria-label"), cleanText(block))
		coverCandidates := huangguoPosterCandidates(block, pageURL)
		cover := firstNonEmpty(coverCandidates...)
		category := "video"
		if strings.HasPrefix(path, "series/") {
			category = "series"
		}
		desc := firstNonEmpty(extractClosestAttr(block, 0, len(block), "data-description", "description"), extractDescription(block))
		drama := Drama{ID: providerDramaID(sourceHuangguoVideo, sourceID), Source: sourceHuangguoVideo, SourceID: sourceID, Title: title, Name: title, Desc: desc, Intro: desc, Cover: cover, CoverURL: cover, CoverCandidates: nativeCoverBackupAddresses(coverCandidates), CategoryName: category, ChannelName: "huangguo.video", Remark: firstNonEmpty(extractByClassText(block, "bg-black/55"), extractByClassText(block, "text-gold-dim")), Tags: huangguoCardTags(block)}
		// Episode count only when the card itself states a
		// total （共N集/全N集/更新至N集）; a bare 第N集 is an
		// episode label, never a total.
		if category == "video" {
			// A video/ card is a single work (detail is one chapter);
			// series/ cards keep unknown until the card states a total.
			drama.TotalEpisode, drama.EpisodeCount = 1, 1
		}
		if count := huangguoCardEpisodeTotal(cleanText(block)); count > 0 {
			drama.TotalEpisode, drama.EpisodeCount = count, count
			if drama.Remark == "" {
				drama.Remark = fmt.Sprintf("共%d集", count)
			}
		}
		if huangguoBlockVIP(block) {
			vip := true
			drama.VIP = &vip
		}
		out = append(out, drama)
	}
	return out
}

func parseHuangguoAIEpisodes(rawHTML, pageURL, sourceID string) []providerEpisode {
	matches := reAIEpisodeLink.FindAllStringSubmatchIndex(rawHTML, -1)
	seen := map[string]bool{}
	var episodes []providerEpisode
	usedIndex := map[int]bool{}
	for _, m := range matches {
		if len(m) < 4 || m[2] < 0 || m[3] < 0 {
			continue
		}
		href := rawHTML[m[2]:m[3]]
		fullURL := resolveProviderURL(pageURL, href)
		linkHTML := rawHTML[m[0]:m[1]]
		title := firstNonEmpty(extractAttr(linkHTML, "title", "aria-label"), cleanText(linkHTML))
		key, own := aiEpisodeKey(href, sourceID)
		if !own {
			continue
		}
		if key == "" {
			key = fmt.Sprintf("auto-%d", len(episodes)+1)
		}
		if seen[key] || seen[fullURL] {
			continue
		}
		seen[key] = true
		seen[fullURL] = true
		idx := episodeIndex(title, 0)
		if idx <= 0 {
			idx = len(episodes) + 1
		}
		idx = nextUnusedEpisodeIndex(idx, usedIndex)
		usedIndex[idx] = true
		episodes = append(episodes, providerEpisode{Key: key, Title: title, URL: fullURL, Index: idx})
	}
	sortProviderEpisodes(episodes)
	return episodes
}

func parseHuangguoVideoEpisodes(rawHTML, pageURL string) []providerEpisode {
	blocks := reVideoCard.FindAllString(rawHTML, -1)
	if len(blocks) == 0 {
		blocks = reHuangguoLink.FindAllString(rawHTML, -1)
	}
	positions := map[string]int{}
	var episodes []providerEpisode
	numbered := false
	for _, block := range blocks {
		link := reHuangguoLink.FindStringSubmatch(block)
		if len(link) < 2 {
			continue
		}
		path, key := huangguoVideoSourceID(link[1])
		if key == "" || !strings.HasPrefix(path, "video/") {
			continue
		}
		fullURL := resolveProviderURL(pageURL, link[1])
		title := firstNonEmpty(extractAttr(block, "title"), extractAttr(block, "alt"), cleanText(block))
		index := episodeIndex(cleanText(block), episodeIndex(title, 0))
		numbered = numbered || index > 0
		episode := providerEpisode{Key: key, Title: title, URL: fullURL, Index: index, HLS: parseDataHLS(block, pageURL), VIP: huangguoBlockVIP(block)}
		if position, found := positions[fullURL]; found {
			if episodes[position].Index <= 0 && index > 0 {
				episodes[position] = episode
			}
		} else {
			positions[fullURL] = len(episodes)
			episodes = append(episodes, episode)
		}
	}
	var result []providerEpisode
	used := map[int]bool{}
	for _, episode := range episodes {
		if numbered && episode.Index <= 0 {
			continue
		}
		episode.Index = nextUnusedEpisodeIndex(episode.Index, used)
		used[episode.Index] = true
		result = append(result, episode)
	}
	sortProviderEpisodes(result)
	return result
}

func parseAIVideoURL(rawHTML, pageURL string) string {
	if media := parseAIVideoInitialData(rawHTML, pageURL); media != "" {
		return media
	}
	if m := reDataPlaySrc.FindStringSubmatch(rawHTML); len(m) > 1 {
		if media := normalizeProviderMediaURL(pageURL, m[1]); media != "" {
			return media
		}
	}
	for _, m := range reMediaFieldValue.FindAllStringSubmatch(rawHTML, -1) {
		if len(m) > 1 {
			if media := normalizeProviderMediaURL(pageURL, m[1]); media != "" {
				return media
			}
		}
	}
	return ""
}

func parseAIVideoInitialData(rawHTML, pageURL string) string {
	re := regexp.MustCompile(`(?is)<script\b[^>]*id=["']videoInitialData["'][^>]*>(.*?)</script>`)
	m := re.FindStringSubmatch(rawHTML)
	if len(m) < 2 {
		return ""
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &data); err != nil {
		return ""
	}
	if media := normalizeProviderMediaURL(pageURL, mapString(data, "videoSrc", "videoUrl", "playUrl")); media != "" {
		return media
	}
	eps, _ := data["epPlaySrcs"].(map[string]any)
	if len(eps) == 0 {
		return ""
	}
	preferred := firstNonEmpty(mapString(data, "ep", "episode"))
	if m := regexp.MustCompile(`/ep-(\d+)(?:/|$)`).FindStringSubmatch(pageURL); len(m) > 1 {
		preferred = m[1]
	}
	if preferred != "" {
		if media := normalizeProviderMediaURL(pageURL, fmt.Sprint(eps[preferred])); media != "" {
			return media
		}
	}
	keys := make([]string, 0, len(eps))
	for key := range eps {
		keys = append(keys, key)
	}
	sort.SliceStable(keys, func(i, j int) bool { return episodeIndex(keys[i], i+1) < episodeIndex(keys[j], j+1) })
	for _, key := range keys {
		if media := normalizeProviderMediaURL(pageURL, fmt.Sprint(eps[key])); media != "" {
			return media
		}
	}
	return ""
}

func parseDataHLS(rawHTML, pageURL string) string {
	if m := reDataHLS.FindStringSubmatch(rawHTML); len(m) > 1 {
		return normalizeProviderMediaURL(pageURL, m[1])
	}
	return ""
}

func sortProviderEpisodes(episodes []providerEpisode) {
	sort.SliceStable(episodes, func(i, j int) bool {
		if episodes[i].Index != episodes[j].Index {
			return episodes[i].Index < episodes[j].Index
		}
		return episodes[i].Key < episodes[j].Key
	})
}

func sortProviderChapters(chapters []Chapter) {
	sort.SliceStable(chapters, func(i, j int) bool {
		ei := chapterEpisodeNumber(chapters[i], i+1)
		ej := chapterEpisodeNumber(chapters[j], j+1)
		if ei != ej {
			return ei < ej
		}
		return chapters[i].ID < chapters[j].ID
	})
}

func chapterEpisodeNumber(ch Chapter, fallback int) int {
	if len(ch.CurrentEpisode) > 0 && string(ch.CurrentEpisode) != "null" {
		var n int
		if err := json.Unmarshal(ch.CurrentEpisode, &n); err == nil && n > 0 {
			return n
		}
		var s string
		if err := json.Unmarshal(ch.CurrentEpisode, &s); err == nil {
			return episodeIndex(s, fallback)
		}
	}
	return episodeIndex(ch.Title, fallback)
}

func rawEpisode(n int) json.RawMessage {
	if n <= 0 {
		n = 1
	}
	return json.RawMessage(strconv.Itoa(n))
}

func episodeIndex(s string, fallback int) int {
	if m := reEpisodeNumber.FindStringSubmatch(s); len(m) > 1 {
		for _, group := range m[1:] {
			if group == "" {
				continue
			}
			if n, err := strconv.Atoi(group); err == nil && n > 0 {
				return n
			}
		}
	}
	return fallback
}

func nextUnusedEpisodeIndex(preferred int, used map[int]bool) int {
	if preferred <= 0 {
		preferred = 1
	}
	if !used[preferred] {
		return preferred
	}
	for i := 1; ; i++ {
		if !used[i] {
			return i
		}
	}
}

func aiEpisodeKey(href, sourceID string) (string, bool) {
	u, err := url.Parse(html.UnescapeString(href))
	path := href
	if err == nil {
		path = u.Path
	}
	path = strings.Trim(strings.TrimPrefix(path, "/video/"), "/")
	parts := strings.Split(path, "/")
	if parts[0] != sourceID {
		return "", false
	}
	if len(parts) > 1 {
		return cleanID(parts[len(parts)-1]), true
	}
	return "", true
}

func huangguoVideoSourceID(href string) (path, sourceID string) {
	u, err := url.Parse(html.UnescapeString(href))
	if err == nil {
		path = strings.Trim(u.Path, "/")
	} else {
		path = strings.Trim(href, "/")
	}
	parts := strings.Split(path, "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "series" || parts[i] == "video" {
			code := cleanID(parts[i+1])
			if code == "" {
				return "", ""
			}
			return parts[i] + "/" + code, parts[i] + "/" + code
		}
	}
	return "", ""
}

func detailIDFromString(s string) string {
	u, err := url.Parse(html.UnescapeString(s))
	path := s
	if err == nil {
		path = u.Path
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "detail" {
			return cleanID(parts[i+1])
		}
	}
	return ""
}

func cleanID(s string) string {
	s = strings.TrimSpace(html.UnescapeString(s))
	s = strings.Trim(s, " /\t\r\n\"'")
	if q := strings.IndexAny(s, "?#"); q >= 0 {
		s = s[:q]
	}
	return s
}

func extractPageTitle(rawHTML string) string {
	if m := reH1Tag.FindStringSubmatch(rawHTML); len(m) > 1 {
		if t := cleanText(m[1]); t != "" {
			return t
		}
	}
	if m := regexp.MustCompile(`(?is)<meta\b[^>]*property=["']og:title["'][^>]*content=["']([^"']+)["'][^>]*>`).FindStringSubmatch(rawHTML); len(m) > 1 {
		if t := strings.TrimSpace(html.UnescapeString(m[1])); t != "" {
			return t
		}
	}
	if m := reTitleTag.FindStringSubmatch(rawHTML); len(m) > 1 {
		return cleanText(m[1])
	}
	return ""
}

func extractDescription(rawHTML string) string {
	if m := reDescMeta.FindStringSubmatch(rawHTML); len(m) > 1 {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

func extractAttr(block string, names ...string) string {
	for _, name := range names {
		// Require whitespace (or tag open) before the name:
		// \b also matches inside data-src/data-href, so asking
		// for "src" returned the lazy-load placeholder value
		// and the real poster src was never read (chaoliu
		// black-ring logo, Chen 2027-01-01).
		re := regexp.MustCompile(`(?is)(?:^|[\s<])` + regexp.QuoteMeta(name) + `\s*=\s*["']([^"']+)["']`)
		if m := re.FindStringSubmatch(block); len(m) > 1 {
			return strings.TrimSpace(html.UnescapeString(m[1]))
		}
	}
	return ""
}

func extractByClassText(raw, className string) string {
	if className == "" {
		return ""
	}
	re := regexp.MustCompile(`(?is)<[^>]+class=["'][^"']*` + regexp.QuoteMeta(className) + `[^"']*["'][^>]*>(.*?)</[^>]+>`)
	if m := re.FindStringSubmatch(raw); len(m) > 1 {
		return cleanText(m[1])
	}
	return ""
}

func firstMatchText(re *regexp.Regexp, raw string) string {
	if m := re.FindString(raw); m != "" {
		return strings.TrimSpace(m)
	}
	return ""
}

func extractTags(raw string) []string {
	re := regexp.MustCompile(`(?is)<[^>]+class=["'][^"']*hg-tag[^"']*["'][^>]*>(.*?)</[^>]+>`)
	seen := map[string]bool{}
	var out []string
	for _, m := range re.FindAllStringSubmatch(raw, -1) {
		if len(m) < 2 {
			continue
		}
		v := cleanText(m[1])
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func normalizeDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	matches := reDateText.FindAllString(s, -1)
	for _, m := range matches {
		parts := strings.Split(m, "-")
		if len(parts) != 3 {
			continue
		}
		y, yErr := strconv.Atoi(parts[0])
		mo, moErr := strconv.Atoi(parts[1])
		d, dErr := strconv.Atoi(parts[2])
		if yErr == nil && moErr == nil && dErr == nil && y >= 2000 && y <= 2100 && mo >= 1 && mo <= 12 && d >= 1 && d <= 31 {
			return fmt.Sprintf("%04d-%02d-%02d", y, mo, d)
		}
	}
	return ""
}

func normalizeViews(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "次播放") {
		return s
	}
	if strings.ContainsAny(strings.ToLower(s), "w万") {
		return s + "次播放"
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 {
		return s
	}
	return strconv.FormatFloat(n, 'f', -1, 64) + "次播放"
}

func cleanText(s string) string {
	s = regexp.MustCompile(`(?is)<script\b.*?</script>`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`(?is)<style\b.*?</style>`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = spaceChars.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func contextBlock(s string, start, end, padding int) string {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	lo := start - padding
	if lo < 0 {
		lo = 0
	}
	hi := end + padding
	if hi > len(s) {
		hi = len(s)
	}
	return s[lo:hi]
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func nonEmptyStrings(values ...string) []string {
	var out []string
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

func mapString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := m[key]; ok {
			switch x := v.(type) {
			case string:
				if text := strings.TrimSpace(x); text != "" {
					return text
				}
			case bool:
				return strconv.FormatBool(x)
			case float64:
				if x == float64(int64(x)) {
					return strconv.FormatInt(int64(x), 10)
				}
				return strconv.FormatFloat(x, 'f', -1, 64)
			case int:
				return strconv.Itoa(x)
			case json.Number:
				return x.String()
			}
		}
	}
	return ""
}

func mapStringSlice(m map[string]any, keys ...string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, key := range keys {
		v, ok := m[key]
		if !ok {
			continue
		}
		switch x := v.(type) {
		case string:
			for _, part := range strings.FieldsFunc(x, func(r rune) bool { return r == ',' || r == '/' || r == '，' || r == '、' }) {
				add(part)
			}
		case []any:
			for _, item := range x {
				if row, ok := item.(map[string]any); ok {
					// 上游 tags/categoryTags 可能是对象数组（如 [{name:"奇幻",custom:true}]），
					// 直接 fmt.Sprint 会打印成 "map[custom:true name:奇幻]" 这种 Go 内部格式。
					if name := mapString(row, "name", "title", "label", "tag"); name != "" {
						add(name)
					}
					continue
				}
				add(fmt.Sprint(item))
			}
		}
	}
	return out
}

func extractClosestAttr(raw string, start, end int, names ...string) string {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if end > len(raw) {
		end = len(raw)
	}
	for _, value := range []string{raw[start:end], contextBlock(raw, start, end, 600)} {
		if value == "" {
			continue
		}
		if attr := extractAttr(value, names...); attr != "" {
			return attr
		}
	}
	return ""
}

func titleNearDetail(raw, sourceID string) string {
	needle := "/detail/" + sourceID
	idx := strings.Index(raw, needle)
	if idx < 0 {
		return ""
	}
	return extractByClassText(contextBlock(raw, idx, idx+len(needle), 1800), "hg-drama-card__title")
}

func resolveProviderURL(baseURL, ref string) string {
	ref = strings.TrimSpace(html.UnescapeString(ref))
	if ref == "" {
		return ""
	}
	ref = strings.ReplaceAll(ref, `\/`, `/`)
	if strings.HasPrefix(ref, "//") {
		return "https:" + ref
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	if u.IsAbs() {
		if u.Scheme == "http" {
			u.Scheme = "https"
		}
		return u.String()
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return ref
	}
	resolved := base.ResolveReference(u)
	if resolved.Scheme == "http" {
		resolved.Scheme = "https"
	}
	return resolved.String()
}

func normalizeProviderMediaURL(pageURL, raw string) string {
	raw = strings.TrimSpace(html.UnescapeString(raw))
	raw = strings.Trim(raw, " \t\r\n\"'")
	if raw == "" {
		return ""
	}
	if unquoted, err := strconv.Unquote("\"" + strings.ReplaceAll(raw, "\"", "\\\"") + "\""); err == nil {
		raw = unquoted
	}
	raw = strings.ReplaceAll(raw, `\/`, `/`)
	resolved := resolveProviderURL(pageURL, raw)
	if !strings.Contains(strings.ToLower(resolved), ".m3u8") && !strings.Contains(strings.ToLower(resolved), ".mp4") {
		return ""
	}
	return resolved
}

func isProviderHTTPMediaURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != "" && parsed.User == nil
}

// randomHex/uuidLike are shared provider helpers.
func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

func uuidLike() string {
	raw := randomHex(16)
	if len(raw) != 32 {
		return raw
	}
	return raw[:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:]
}

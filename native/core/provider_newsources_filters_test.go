package core

import (
	"strings"
	"testing"
)

// 7MMTV chips in Chen's 2026-12-21 site-nav order, 中字AV and
// 無碼破解 included; 全部 aggregates (no default alias), and
// display names share the slug cache entry.
func Test7MMTVOfficialCategories(t *testing.T) {
	want := []nativeCategory{
		{ID: "reducing-mosaic", Name: "無碼破解"},
		{ID: "chinese", Name: "中字AV"},
		{ID: "censored", Name: "有碼AV"},
		{ID: "amateurjav", Name: "素人AV"},
		{ID: "uncensored", Name: "無碼AV"},
		{ID: "amateur", Name: "國產影片"},
	}
	got := newSourceCategories(source7MMTV)
	if len(got) != len(want) {
		t.Fatalf("7mmtv categories = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] || !validNewSourceCategory(source7MMTV, want[i].ID) {
			t.Fatalf("7mmtv category[%d] = %+v, want %+v", i, got[i], want[i])
		}
		if nativeCatalogKey(source7MMTV, want[i].Name) != source7MMTV+"|"+want[i].ID {
			t.Fatalf("7mmtv name %q must share slug cache key", want[i].Name)
		}
	}
	if newSourceDefaultCategory(source7MMTV) != "" {
		t.Fatal("7MMTV 全部 must aggregate, not alias 中字AV")
	}
	engine := &nativeEngine{}
	chips, err := engine.nativeCategories(t.Context(), source7MMTV, false)
	if err != nil || len(chips) != 7 || chips[0].Name != "全部" ||
		chips[1].Name != "無碼破解" || chips[2].Name != "中字AV" {
		t.Fatalf("7mmtv chips = %+v err=%v", chips, err)
	}
	// 無碼破解 cards parse with poster (shape verified live).
	body := `<div class='video'><a href="https://7mmtv.sx/zh/reducing-mosaic_content/113211/DSOD-166.html"><img data-src='https://img.example/DSOD-166.jpg' alt='DSOD-166 測試'></a></div>`
	items := parseNewSourceCards(source7MMTV, body)
	if len(items) != 1 || items[0].Cover != "https://img.example/DSOD-166.jpg" {
		t.Fatalf("7mmtv reducing-mosaic cards = %+v", items)
	}
}

// XMOREX subcategories live in 排序與篩選 (Chen 2026-12-21):
// 素人 SIRO/LUXU/GANA/PRESTIGE PREMIUM/S-CUTE, 無碼 無碼流出/FC2/
// HEYZO/一本道/Caribbeancom/Caribbeancompr/10musume/Pacopacomama/
// XXX-AV/人妻斬/無碼頑皮4610/無碼頑皮0930, in site order.
func TestXMOREXFilterGroups(t *testing.T) {
	amateurAll := newSourceFilterGroups(sourceXMOREX, "amateur")
	if len(amateurAll) != 2 || amateurAll[0].ID != "sort" {
		t.Fatalf("xmorex amateur groups = %+v", amateurAll)
	}
	amateur := amateurAll[1:]
	wantAmateur := []string{"全部", "SIRO", "LUXU", "GANA", "PRESTIGE PREMIUM", "S-CUTE"}
	if len(amateur[0].Options) != len(wantAmateur) {
		t.Fatalf("xmorex amateur options = %+v", amateur[0].Options)
	}
	for i, name := range wantAmateur {
		if amateur[0].Options[i].Name != name {
			t.Fatalf("xmorex amateur option[%d] = %+v, want %q", i, amateur[0].Options[i], name)
		}
	}
	uncensored := newSourceFilterGroups(sourceXMOREX, "uncensored")[1:]
	wantUncensored := []string{
		"全部", "無碼流出", "FC2", "HEYZO", "一本道", "Caribbeancom",
		"Caribbeancompr", "10musume", "Pacopacomama", "XXX-AV",
		"人妻斬", "無碼頑皮4610", "無碼頑皮0930",
	}
	if len(uncensored) != 1 || len(uncensored[0].Options) != len(wantUncensored) {
		t.Fatalf("xmorex uncensored groups = %+v", uncensored)
	}
	for i, name := range wantUncensored {
		if uncensored[0].Options[i].Name != name {
			t.Fatalf("xmorex uncensored option[%d] = %+v, want %q", i, uncensored[0].Options[i], name)
		}
	}
	// 最近更新 offers both groups; selections validate strictly.
	if groups := newSourceFilterGroups(sourceXMOREX, "recent"); len(groups) != 3 {
		t.Fatalf("xmorex recent groups = %+v", groups)
	}
	if !validNewSourceFilters(sourceXMOREX, map[string]string{"amateur-sub": "siro"}) ||
		!validNewSourceFilters(sourceXMOREX, map[string]string{"uncensored-sub": "uncensored-leak"}) ||
		validNewSourceFilters(sourceXMOREX, map[string]string{"amateur-sub": "fc2"}) ||
		validNewSourceFilters(sourceXMOREX, map[string]string{"bogus": "siro"}) ||
		validNewSourceFilters(sourceXMOREX, map[string]string{"amateur-sub": "../etc"}) {
		t.Fatal("xmorex filter validation wrong")
	}
	if got := xmorexSubcategorySelection("amateur", map[string]string{"amateur-sub": "gana", "uncensored-sub": "fc2"}); got != "gana" {
		t.Fatalf("xmorex selection = %q", got)
	}
}

// XMOREX subcategory paths come from the site's own navigation;
// detail/external links never qualify.
func TestParseXMOREXNavSubcategories(t *testing.T) {
	body := `<nav><a href="/videos/siro">SIRO</a>` +
		`<a href="https://tw.xmorex.com/videos/uncensored-leak">無碼流出</a>` +
		`<a href="/video/0123456789abcdef0123">FC2</a>` +
		`<a href="https://evil.example/videos/heyzo">HEYZO</a>` +
		`<a href="/tag/1pondo">一本道</a></nav>`
	found := parseXMOREXNavSubcategories(body)
	if found["siro"] != "/videos/siro" ||
		found["uncensored-leak"] != "/videos/uncensored-leak" ||
		found["1pondo"] != "/tag/1pondo" {
		t.Fatalf("xmorex nav paths = %+v", found)
	}
	if found["fc2"] != "" || found["heyzo"] != "" {
		t.Fatalf("xmorex nav accepted detail/external path: %+v", found)
	}
}

// sex8zy zone subcategories in 排序與篩選 (Chen 2026-12-21):
// seven per zone with the live-verified MacCMS type ids, 小說專區
// excluded, 全部 offers every zone group.
func TestSex8zyFilterGroups(t *testing.T) {
	wantFirst := map[string][]string{
		"1":  {"日韓無碼", "國產主播", "日韓精品", "歐美勁爆", "自拍偷拍", "倫理影片", "成人黃劇"},
		"69": {"巨乳尤物", "顏射系列", "口交視頻", "自慰系列", "教師學生", "群P換妻", "AI換臉"},
		"56": {"中文字幕", "人妻系列", "制服誘惑", "強姦亂倫", "AV明星", "SM重味", "AV解說"},
		"79": {"吃瓜黑料", "酒店探花", "直播裸聊", "反差母狗", "顏值正義", "熟女少婦", "國產傳媒"},
		"90": {"野戰車震", "SM調教", "家庭亂倫", "百合女同", "學生空姐", "擼管必看", "偷情少婦"},
	}
	for zone, names := range wantFirst {
		groups := newSourceFilterGroups(sourceSex8zy, zone)
		if len(groups) != 1 || groups[0].ID != "sub-"+zone ||
			len(groups[0].Options) != 8 {
			t.Fatalf("sex8zy zone %s groups = %+v", zone, groups)
		}
		for i, name := range names {
			if groups[0].Options[i+1].Name != name {
				t.Fatalf("sex8zy zone %s option[%d] = %+v, want %q",
					zone, i+1, groups[0].Options[i+1], name)
			}
		}
	}
	if groups := newSourceFilterGroups(sourceSex8zy, ""); len(groups) != 5 {
		t.Fatalf("sex8zy 全部 groups = %+v", groups)
	}
	// Live-verified ids: 一區 日韓無碼=54, 五區 偷情少婦=97.
	if !validNewSourceFilters(sourceSex8zy, map[string]string{"sub-1": "54"}) ||
		!validNewSourceFilters(sourceSex8zy, map[string]string{"sub-90": "97"}) ||
		validNewSourceFilters(sourceSex8zy, map[string]string{"sub-1": "97"}) ||
		validNewSourceFilters(sourceSex8zy, map[string]string{"sub-1": "1"}) {
		t.Fatal("sex8zy filter validation wrong")
	}
	if got := sex8zySubcategorySelection("56", map[string]string{"sub-56": "62", "sub-1": "54"}); got != "62" {
		t.Fatalf("sex8zy selection = %q", got)
	}
	if got := sex8zySubcategorySelection("69", map[string]string{"sub-1": "54"}); got != "" {
		t.Fatalf("sex8zy stale zone selection hijacked catalog: %q", got)
	}
	if got := sex8zySubcategorySelection("", map[string]string{"sub-1": "54"}); got != "54" {
		t.Fatalf("sex8zy 全部 selection = %q", got)
	}
	for _, group := range newSourceFilterGroups(sourceSex8zy, "") {
		for _, option := range group.Options {
			if strings.Contains(option.Name, "小說") {
				t.Fatalf("sex8zy 小說專區 must not be offered: %+v", option)
			}
		}
	}
}

// XMOREX posters in srcset / picture>source / video poster /
// data-poster / CSS background shapes must all parse (Chen
// 2026-12-21: every XMOREX poster was invisible), and a card must
// never steal the next card's poster.
func TestParseXMOREXCardCoverShapes(t *testing.T) {
	mk := func(id, inner string) string {
		return `<div class="video"><a href="/video/` + id + `" title="作品` + id[:4] + `">` + inner + `</a></div>`
	}
	body := mk("aaaaaaaaaaaaaaaaaaaa", `<img srcset="https://img.xmorex.com/w_165/media/videos/tmb1/100/default.jpg 320w, https://img.xmorex.com/w_330/media/videos/tmb1/100/default.jpg 640w" alt="甲">`) +
		mk("bbbbbbbbbbbbbbbbbbbb", `<picture><source srcset="https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg"><img alt="乙"></picture>`) +
		mk("cccccccccccccccccccc", `<video poster="https://img.xmorex.com/w_330/media/videos/tmb1/102/default.jpg"></video>`) +
		mk("dddddddddddddddddddd", `<div class="thumb" data-poster="https://img.xmorex.com/w_330/media/videos/tmb1/103/default.jpg"></div>`) +
		mk("eeeeeeeeeeeeeeeeeeee", `<div class="thumb" style="background-image:url('https://img.xmorex.com/w_330/media/videos/tmb1/104/default.jpg')"></div>`) +
		mk("ffffffffffffffffffff", `<span>無海報</span>`)
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 6 {
		t.Fatalf("xmorex cards = %+v", items)
	}
	want := []string{
		"https://img.xmorex.com/w_165/media/videos/tmb1/100/default.jpg",
		"https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg",
		"https://img.xmorex.com/w_330/media/videos/tmb1/102/default.jpg",
		"https://img.xmorex.com/w_330/media/videos/tmb1/103/default.jpg",
		"https://img.xmorex.com/w_330/media/videos/tmb1/104/default.jpg",
		"",
	}
	for i := range want {
		if items[i].Cover != want[i] {
			t.Fatalf("xmorex card[%d] cover = %q, want %q", i, items[i].Cover, want[i])
		}
	}
}

// 123AV 業餘/無碼 subcategories in 排序與篩選 (audit B
// 2026-12-22): the site-nav dropdown entries in site order,
// offered under their big category and both under 全部； chips
// without a group offer none so a pick is never silently
// ignored. 趨勢/新發布 stay deleted.
func TestAV123FilterGroups(t *testing.T) {
	amateur := newSourceFilterGroups(sourceAV123, "amateur")
	if len(amateur) != 1 || amateur[0].ID != "amateur-sub" {
		t.Fatalf("123av amateur groups = %+v", amateur)
	}
	wantAmateur := []string{"全部", "SIRO", "LUXU", "200GANA", "PRESTIGE", "ORECO", "S-CUTE", "ARA", "390JAC"}
	if len(amateur[0].Options) != len(wantAmateur) {
		t.Fatalf("123av amateur options = %+v", amateur[0].Options)
	}
	for i, name := range wantAmateur {
		if amateur[0].Options[i].Name != name {
			t.Fatalf("123av amateur option[%d] = %+v, want %q", i, amateur[0].Options[i], name)
		}
	}
	uncensored := newSourceFilterGroups(sourceAV123, "uncensored")
	wantUncensored := []string{"全部", "FC2", "HEYZO", "1pondo", "Caribbeancom", "10musume", "Pacopacomama", "Tokyo Hot", "XXX-AV"}
	if len(uncensored) != 1 || uncensored[0].ID != "uncensored-sub" ||
		len(uncensored[0].Options) != len(wantUncensored) {
		t.Fatalf("123av uncensored groups = %+v", uncensored)
	}
	for i, name := range wantUncensored {
		if uncensored[0].Options[i].Name != name {
			t.Fatalf("123av uncensored option[%d] = %+v, want %q", i, uncensored[0].Options[i], name)
		}
	}
	if groups := newSourceFilterGroups(sourceAV123, ""); len(groups) != 2 {
		t.Fatalf("123av 全部 groups = %+v", groups)
	}
	for _, category := range []string{"hot", "recent", "censored", "uncensored-leaked"} {
		if groups := newSourceFilterGroups(sourceAV123, category); len(groups) != 0 {
			t.Fatalf("123av %s must offer no panel group: %+v", category, groups)
		}
	}
	if !validNewSourceFilters(sourceAV123, map[string]string{"amateur-sub": "siro"}) ||
		!validNewSourceFilters(sourceAV123, map[string]string{"uncensored-sub": "tokyohot"}) ||
		validNewSourceFilters(sourceAV123, map[string]string{"amateur-sub": "fc2"}) ||
		validNewSourceFilters(sourceAV123, map[string]string{"sort": "hot"}) ||
		validNewSourceFilters(sourceAV123, map[string]string{"amateur-sub": "../etc"}) {
		t.Fatal("123av filter validation wrong")
	}
	// A stale pick from the other big category never hijacks
	// this catalog; 全部 applies either.
	if parent, sub := av123SubcategorySelection("amateur",
		map[string]string{"amateur-sub": "gana", "uncensored-sub": "fc2"}); parent != "amateur" || sub != "gana" {
		t.Fatalf("123av selection = %q %q", parent, sub)
	}
	if _, sub := av123SubcategorySelection("hot",
		map[string]string{"amateur-sub": "siro"}); sub != "" {
		t.Fatalf("123av stale selection hijacked 熱門: %q", sub)
	}
	if parent, sub := av123SubcategorySelection("",
		map[string]string{"uncensored-sub": "heyzo"}); parent != "uncensored" || sub != "heyzo" {
		t.Fatalf("123av 全部 selection = %q %q", parent, sub)
	}
}

// 123AV subcategory paths come from the site's own navigation;
// detail/external links never qualify.
func TestParseAV123NavSubcategoryPaths(t *testing.T) {
	body := `<nav><a href="/tw/tags/siro">SIRO</a>` +
		`<a href="https://123av.com/tw/tags/fc2">FC2</a>` +
		`<a href="/tw/v/abc-123">HEYZO</a>` +
		`<a href="https://evil.example/tw/tags/luxu">LUXU</a>` +
		`<a href="/tw/uncensored">無碼</a></nav>`
	found := parseAV123NavSubcategoryPaths(body)
	if found["siro"] != "/tw/tags/siro" || found["fc2"] != "/tw/tags/fc2" {
		t.Fatalf("123av nav paths = %+v", found)
	}
	if found["heyzo"] != "" || found["luxu"] != "" {
		t.Fatalf("123av nav accepted detail/external path: %+v", found)
	}
}

// rou site sort in 排序與篩選 (audit B 2026-12-22): 時間
// (default) / 觀看 / 點贊 on every chip, strictly validated.
func TestRouFilterGroups(t *testing.T) {
	for _, category := range []string{"", "國產AV", "OnlyFans"} {
		groups := newSourceFilterGroups(sourceRou, category)
		if len(groups) != 1 || groups[0].ID != "sort" ||
			len(groups[0].Options) != 3 {
			t.Fatalf("rou %q groups = %+v", category, groups)
		}
		want := []catalogFilterOption{
			{ID: "", Name: "時間"},
			{ID: "viewCount", Name: "觀看"},
			{ID: "likeCount", Name: "點贊"},
		}
		for i := range want {
			if groups[0].Options[i] != want[i] {
				t.Fatalf("rou option[%d] = %+v, want %+v", i, groups[0].Options[i], want[i])
			}
		}
	}
	if !validNewSourceFilters(sourceRou, map[string]string{"sort": "viewCount"}) ||
		!validNewSourceFilters(sourceRou, map[string]string{"sort": "likeCount"}) ||
		validNewSourceFilters(sourceRou, map[string]string{"sort": "createdAt"}) ||
		validNewSourceFilters(sourceRou, map[string]string{"amateur-sub": "siro"}) {
		t.Fatal("rou filter validation wrong")
	}
	if got := rouSortSelection(map[string]string{"sort": "likeCount"}); got != "likeCount" {
		t.Fatalf("rou sort selection = %q", got)
	}
	if got := rouSortSelection(map[string]string{"sort": "bogus"}); got != "" {
		t.Fatalf("rou bogus sort must fall back to 時間: %q", got)
	}
	// 7MMTV offers no invented panel group (genre ids not
	// evidenced); validation therefore rejects any filter.
	if groups := newSourceFilterGroups(source7MMTV, "chinese"); len(groups) != 0 {
		t.Fatalf("7mmtv groups = %+v", groups)
	}
	if validNewSourceFilters(source7MMTV, map[string]string{"sort": "hot"}) {
		t.Fatal("7mmtv must reject panel filters it does not offer")
	}
}

// Cover Referer for the new restricted / verification sources is
// the detail page, not the homepage (hotlink policy).
func TestNewSourceCoverRefererIsDetail(t *testing.T) {
	d := &Downloader{}
	drama := nativeDrama{ID: "xmorex:0123456789abcdef0123", Source: sourceXMOREX, SourceID: "0123456789abcdef0123"}
	if got := nativeCoverRefererForDrama(d, drama, "https://img.xmorex.com/a.jpg"); got != "https://tw.xmorex.com/video/0123456789abcdef0123" {
		t.Fatalf("xmorex cover referer = %q", got)
	}
	getav := nativeDrama{ID: "getav:zh-TW/videos/snos-525", Source: sourceGetAV, SourceID: "zh-TW/videos/snos-525"}
	if got := nativeCoverRefererForDrama(d, getav, "https://img.example/a.jpg"); got != "https://getav.net/zh-TW/videos/snos-525" {
		t.Fatalf("getav cover referer = %q", got)
	}
}

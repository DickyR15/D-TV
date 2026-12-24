package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Restricted audit 2026-12-22 (group A): older advanced sources
// and restricted short drama. Chips are main sections only, no
// station-name/duplicate chip; subcategories, type/region, studio,
// filter dimensions and sort live in 排序與篩選 and really reload
// the catalog.

func TestRestrictedAuditChipMenus(t *testing.T) {
	engine := &nativeEngine{}
	want := map[string][]string{
		sourceMissAV:     {"中文字幕", "最近更新", "新作上市"},
		sourcePPP:        {"最新上架", "熱門排行", "中國AV", "日本片商", "素人自拍", "中國", "台灣", "日本", "東南亞", "韓國", "香港"},
		sourceMadou:      {"全部", "麻豆傳媒", "麻豆番外篇", "麻豆花絮"},
		sourceChaoliu:    {"中文字幕", "有碼 AV", "無碼 AV", "無碼破解", "素人 AV", "國產自拍", "H 動漫", "H 有碼動漫", "H 無碼動漫", "H 3D 動漫"},
		sourceYeguo:      {"全部"},
		sourceHuangdou:   {"全部"},
		sourceHuangguoAI: {"全部", "AI 短剧", "AI 漫剧", "黃果原創"},
		sourceHuangju:    {"全部"},
	}
	for source, names := range want {
		categories, err := engine.nativeCategories(context.Background(), source, false)
		if err != nil {
			t.Fatalf("%s categories: %v", source, err)
		}
		if len(categories) != len(names) {
			t.Fatalf("%s chips = %#v, want %v", source, categories, names)
		}
		seen := map[string]bool{}
		for index, category := range categories {
			if category.Name != names[index] {
				t.Fatalf("%s chip %d = %q, want %q", source, index, category.Name, names[index])
			}
			if seen[category.Name] {
				t.Fatalf("%s duplicate chip %q", source, category.Name)
			}
			seen[category.Name] = true
			if strings.EqualFold(category.Name, source) {
				t.Fatalf("%s station-name chip %q", source, category.Name)
			}
		}
	}
	// Default-section aliases share one cache entry with 全部.
	if nativeCatalogKey(sourceMissAV, "new") != nativeCatalogKey(sourceMissAV, "") ||
		nativeCatalogKey(sourcePPP, "new") != nativeCatalogKey(sourcePPP, "") ||
		nativeCatalogKey(sourceChaoliu, "chinese") != nativeCatalogKey(sourceChaoliu, "") {
		t.Fatal("default section alias split the catalog cache")
	}
}

func TestRestrictedAuditFilterGroupsAndValidation(t *testing.T) {
	engine := &nativeEngine{}
	// #2993: ppp 主題與衣著 subcategories in the panel, chip
	// listings never duplicated there.
	groups, err := engine.restrictedFilterGroups(context.Background(), sourcePPP)
	if err != nil || len(groups) != 1 || groups[0].Name != "主題與衣著" || len(groups[0].Options) != 4 {
		t.Fatalf("ppp groups = %#v, %v", groups, err)
	}
	if groups[0].Options[1].Name != "角色扮演" || groups[0].Options[3].Name != "第一人稱" {
		t.Fatalf("ppp option order = %#v", groups[0].Options)
	}
	// #2993: madou 原創/企劃 studios in the panel; the three
	// 麻豆 chips are not offered a second time.
	groups, err = engine.restrictedFilterGroups(context.Background(), sourceMadou)
	if err != nil || len(groups) != 1 || groups[0].Name != "原創／企劃" || len(groups[0].Options) != 29 ||
		groups[0].Options[1].Name != "HongKongDoll" {
		t.Fatalf("madou groups = %#v, %v", groups, err)
	}
	for _, option := range groups[0].Options {
		if option.Name == "麻豆傳媒" || option.Name == "麻豆番外篇" || option.Name == "麻豆花絮" {
			t.Fatalf("madou chip duplicated in panel: %#v", groups[0].Options)
		}
	}
	// Chen 2026-12-22: MissAV 無碼影片/亞洲AV/素人 subcategories
	// in the panel in site-nav order; the static groups survive
	// a genre-fetch failure (this engine has no downloader).
	groups, err = engine.restrictedFilterGroups(context.Background(), sourceMissAV)
	if err != nil || len(groups) != 3 ||
		groups[0].ID != "uncensored-sub" || groups[0].Name != "無碼影片" ||
		groups[1].ID != "asian-sub" || groups[1].Name != "亞洲AV" ||
		groups[2].ID != "amateur-sub" || groups[2].Name != "素人" {
		t.Fatalf("missav groups = %#v, %v", groups, err)
	}
	if len(groups[0].Options) != 15 || groups[0].Options[1].ID != "uncensored-leak" ||
		groups[0].Options[2].ID != "fc2" || groups[0].Options[14].ID != "naughty0930" ||
		len(groups[1].Options) != 6 || groups[1].Options[1].Name != "麻豆傳媒" ||
		groups[1].Options[4].ID != "klive" || groups[1].Options[5].ID != "clive" ||
		len(groups[2].Options) != 7 || groups[2].Options[1].ID != "siro" ||
		groups[2].Options[4].ID != "maan" || groups[2].Options[6].ID != "ara" {
		t.Fatalf("missav panel options = %#v", groups)
	}
	groups, err = engine.restrictedFilterGroups(context.Background(), sourceDSD)
	if err != nil || len(groups) != 1 || groups[0].Name != "排序" || len(groups[0].Options) != 4 {
		t.Fatalf("dsd groups = %#v, %v", groups, err)
	}
	groups, err = engine.restrictedFilterGroups(context.Background(), sourceHuangju)
	if err != nil || len(groups) != 1 || groups[0].Options[1].ID != "new" {
		t.Fatalf("huangju groups = %#v, %v", groups, err)
	}
	valid := []struct {
		source  string
		filters map[string]string
	}{
		{sourceMissAV, map[string]string{"genre": "vr"}},
		{sourceMissAV, map[string]string{"uncensored-sub": "fc2"}},
		{sourceMissAV, map[string]string{"uncensored-sub": "uncensored-leak"}},
		{sourceMissAV, map[string]string{"asian-sub": "klive"}},
		{sourceMissAV, map[string]string{"amateur-sub": "siro"}},
		// Legacy genre pick naming a panel subcategory slug.
		{sourceMissAV, map[string]string{"genre": "fc2"}},
		{sourcePPP, map[string]string{"category": "c-cosplay"}},
		// Legacy panel pick that is a chip since #2993.
		{sourcePPP, map[string]string{"category": "c-japan"}},
		// Legacy madou panel pick that is a chip since #2993.
		{sourceMadou, map[string]string{"studio": "麻豆传媒"}},
		{sourceMadou, map[string]string{"studio": "果冻传媒"}},
		{sourceDSD, map[string]string{"sort": "hits"}},
		{sourceYeguo, map[string]string{"theme": "3", "time": "2"}},
		{sourceHuangju, map[string]string{"sort": "new"}},
	}
	for _, entry := range valid {
		if !validRestrictedFilters(entry.source, entry.filters) {
			t.Fatalf("valid filters rejected: %s %#v", entry.source, entry.filters)
		}
	}
	invalid := []struct {
		source  string
		filters map[string]string
	}{
		{sourceMissAV, map[string]string{"genre": "today-hot"}},
		{sourceMissAV, map[string]string{"genre": "chinese-subtitle"}},
		{sourceMissAV, map[string]string{"uncensored-sub": "siro"}},
		{sourceMissAV, map[string]string{"asian-sub": "bogus"}},
		{sourceMissAV, map[string]string{"amateur-sub": "../bad"}},
		{sourceMissAV, map[string]string{"genre": "../bad"}},
		{sourcePPP, map[string]string{"category": "new"}},
		{sourcePPP, map[string]string{"category": "popular"}},
		{sourcePPP, map[string]string{"category": "bogus"}},
		{sourceMadou, map[string]string{"studio": "0"}},
		{sourceDSD, map[string]string{"sort": "by"}},
		{sourceYeguo, map[string]string{"theme": "x"}},
		{sourceHuangju, map[string]string{"sort": "hot"}},
		{sourceChaoliu, map[string]string{"sort": "new"}},
	}
	for _, entry := range invalid {
		if validRestrictedFilters(entry.source, entry.filters) {
			t.Fatalf("invalid filters accepted: %s %#v", entry.source, entry.filters)
		}
	}
	if got := restrictedFilterSelection(sourcePPP, "new", map[string]string{"category": "c-japan"}); got != "c-japan" {
		t.Fatalf("ppp selection = %q", got)
	}
	if got := restrictedFilterSelection(sourceMissAV, "today-hot", nil); got != "today-hot" {
		t.Fatalf("missav selection fallback = %q", got)
	}
	// A panel subcategory pick replaces the chip catalog; panel
	// order breaks a stored multi-pick deterministically.
	if got := restrictedFilterSelection(sourceMissAV, "new",
		map[string]string{"amateur-sub": "siro", "genre": "vr"}); got != "siro" {
		t.Fatalf("missav subcategory selection = %q", got)
	}
	if got := restrictedFilterSelection(sourceMissAV, "new",
		map[string]string{"amateur-sub": "siro", "uncensored-sub": "fc2"}); got != "fc2" {
		t.Fatalf("missav multi-pick selection = %q", got)
	}
}

func TestRestrictedAuditMissAVSectionURLs(t *testing.T) {
	for category, want := range map[string]string{
		"":                 "https://missav.live/cn/new",
		"new":              "https://missav.live/cn/new",
		"today-hot":        "https://missav.live/cn/today-hot",
		"release":          "https://missav.live/cn/release",
		"monthly-hot":      "https://missav.live/cn/monthly-hot",
		"chinese-subtitle": "https://missav.live/cn/chinese-subtitle",
		"uncensored-leak":  "https://missav.live/cn/uncensored-leak",
		"fc2":              "https://missav.live/cn/fc2",
		"tokyohot":         "https://missav.live/cn/tokyohot",
		"madou":            "https://missav.live/cn/madou",
		"klive":            "https://missav.live/cn/klive",
		"clive":            "https://missav.live/cn/clive",
		"siro":             "https://missav.live/cn/siro",
		"maan":             "https://missav.live/cn/maan",
		"vr":               "https://missav.live/cn/genres/vr",
	} {
		if got := adultCategoryURLMust(sourceMissAV, category); got != want {
			t.Fatalf("missav %q URL = %q, want %q", category, got, want)
		}
	}
}

// Panel selections must reach the site listing, not just the UI:
// ppp region/type, madou studio and MissAV genre picks load their
// own catalog paths through nativeCatalog.
func TestRestrictedAuditFilterRouting(t *testing.T) {
	var paths []string
	engine := sourceFixtureEngine(t, func(request *http.Request) (*http.Response, error) {
		paths = append(paths, request.URL.Host+request.URL.EscapedPath())
		switch {
		case strings.Contains(request.URL.Path, "/categories/japan"):
			return sourceFixtureResponse(request, 200, `<div class="item card-video"><a href="https://ppp.porn/v/abc123/"><img data-src="https://cdnlab.live/abc.jpg" alt="PPP 測試作品"></a></div>`), nil
		case strings.Contains(request.URL.Path, "/category/"):
			return sourceFixtureResponse(request, 200, `<article class="excerpt"><a class="thumbnail" href="https://madou.club/sample-123.html"><img data-src="https://madou.club/poster.jpg"></a><h2>麻豆測試作品</h2></article>`), nil
		case strings.Contains(request.URL.Path, "/cn/fc2"):
			return sourceFixtureResponse(request, 200, `<div class="thumbnail group"><a href="/cn/fc2-ppv-123"><img data-src="/covers/fc2.webp" alt="FC2-123"></a><div class="my-2">FC2-123</div></div>`), nil
		case strings.Contains(request.URL.Path, "/cn/genres/vr"):
			return sourceFixtureResponse(request, 200, `<div class="thumbnail group"><a href="/cn/sone-543"><img data-src="/covers/sample.webp" alt="SAMPLE-543"></a><div class="my-2">SAMPLE-543</div></div>`), nil
		}
		return nil, errors.New("unexpected request " + request.URL.String())
	})
	for _, input := range []nativeInput{
		{Source: sourcePPP, Category: "new", Page: 1, Force: true, Filters: map[string]string{"category": "c-japan"}},
		{Source: sourceMadou, Page: 1, Force: true, Filters: map[string]string{"studio": "果冻传媒"}},
		{Source: sourceMissAV, Category: "today-hot", Page: 1, Force: true, Filters: map[string]string{"genre": "vr"}},
		{Source: sourceMissAV, Category: "new", Page: 1, Force: true, Filters: map[string]string{"uncensored-sub": "fc2"}},
	} {
		result, err := engine.nativeCatalog(context.Background(), input)
		if err != nil || len(result.Items) != 1 {
			t.Fatalf("%s filtered catalog = %#v, %v (paths %v)", input.Source, result.Items, err, paths)
		}
	}
	joined := strings.Join(paths, " ")
	for _, want := range []string{"/categories/japan/", "/category/", "/cn/genres/vr", "/cn/fc2"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("filter routing missed %q in %v", want, paths)
		}
	}
	if _, err := engine.nativeCatalog(context.Background(), nativeInput{
		Source: sourcePPP, Page: 1, Filters: map[string]string{"category": "bogus"},
	}); err == nil {
		t.Fatal("invalid panel selection reached the catalog")
	}
}

// #2993 chip/panel routing: ppp chips and 主題與衣著 panel picks
// and madou chips load their own listings (真換目錄）, never the
// default catalog.
func TestFix2993ChipAndPanelRouting(t *testing.T) {
	var paths []string
	engine := sourceFixtureEngine(t, func(request *http.Request) (*http.Response, error) {
		paths = append(paths, request.URL.Host+request.URL.EscapedPath())
		switch {
		case strings.Contains(request.URL.Path, "/pp1/hot/"):
			return sourceFixtureResponse(request, 200, `<div class="item card-video"><a href="https://ppp.porn/v/hot123/"><img data-src="https://cdnlab.live/hot.jpg" alt="PPP 熱門作品"></a></div>`), nil
		case strings.Contains(request.URL.Path, "/categories/china-av/"):
			return sourceFixtureResponse(request, 200, `<div class="item card-video"><a href="https://ppp.porn/v/cnav123/"><img data-src="https://cdnlab.live/cnav.jpg" alt="PPP 中國AV作品"></a></div>`), nil
		case strings.Contains(request.URL.Path, "/categories/cosplay/"):
			return sourceFixtureResponse(request, 200, `<div class="item card-video"><a href="https://ppp.porn/v/cos123/"><img data-src="https://cdnlab.live/cos.jpg" alt="PPP 角色扮演作品"></a></div>`), nil
		case strings.Contains(request.URL.Path, "/category/"):
			return sourceFixtureResponse(request, 200, `<article class="excerpt"><a class="thumbnail" href="https://madou.club/sample-123.html"><img data-src="https://madou.club/poster.jpg"></a><h2>麻豆測試作品</h2></article>`), nil
		}
		return nil, errors.New("unexpected request " + request.URL.String())
	})
	for _, input := range []nativeInput{
		{Source: sourcePPP, Category: "popular", Page: 1, Force: true},
		{Source: sourcePPP, Category: "c-china-av", Page: 1, Force: true},
		{Source: sourcePPP, Category: "new", Page: 1, Force: true, Filters: map[string]string{"category": "c-cosplay"}},
		{Source: sourceMadou, Category: "麻豆番外篇", Page: 1, Force: true},
	} {
		result, err := engine.nativeCatalog(context.Background(), input)
		if err != nil || len(result.Items) != 1 {
			t.Fatalf("%s %q catalog = %#v, %v (paths %v)", input.Source, input.Category, result.Items, err, paths)
		}
	}
	joined := strings.Join(paths, " ")
	for _, want := range []string{"/pp1/hot/", "/categories/china-av/", "/categories/cosplay/", "/category/"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("routing missed %q in %v", want, paths)
		}
	}
}

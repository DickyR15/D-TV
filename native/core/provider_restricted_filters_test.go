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
		sourceMissAV:      {"今日熱門", "本週熱門", "本月熱門", "中文字幕", "最近更新", "新作上市", "無碼流出"},
		sourcePPP:         {"最新上架"},
		sourceMadou:       {"全部"},
		sourceChaoliu:     {"中文字幕", "有碼 AV", "無碼 AV", "無碼破解", "素人 AV", "國產自拍", "H 動畫", "H 有碼動畫", "H 無碼動畫", "H 3D 動畫"},
		sourceYeguo:       {"全部"},
		sourceHuangdou:    {"全部"},
		sourceHuangguoAI:  {"全部", "AI 短剧", "AI 漫剧"},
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
	groups, err := engine.restrictedFilterGroups(context.Background(), sourcePPP)
	if err != nil || len(groups) != 1 || groups[0].Name != "地區與類型" || len(groups[0].Options) != 13 {
		t.Fatalf("ppp groups = %#v, %v", groups, err)
	}
	if groups[0].Options[1].Name != "中國" || groups[0].Options[12].Name != "日本片商" {
		t.Fatalf("ppp option order = %#v", groups[0].Options)
	}
	groups, err = engine.restrictedFilterGroups(context.Background(), sourceMadou)
	if err != nil || len(groups) != 1 || groups[0].Name != "廠牌" || len(groups[0].Options) != 32 ||
		groups[0].Options[1].Name != "麻豆傳媒" {
		t.Fatalf("madou groups = %#v, %v", groups, err)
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
		{sourcePPP, map[string]string{"category": "c-japan"}},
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
		{sourceMissAV, map[string]string{"genre": "../bad"}},
		{sourcePPP, map[string]string{"category": "new"}},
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
}

func TestRestrictedAuditMissAVSectionURLs(t *testing.T) {
	for category, want := range map[string]string{
		"":                 "https://missav.live/cn/new",
		"new":              "https://missav.live/cn/new",
		"today-hot":        "https://missav.live/cn/today-hot",
		"release":          "https://missav.live/cn/release",
		"chinese-subtitle": "https://missav.live/cn/genres/chinese-subtitle",
		"uncensored-leak":  "https://missav.live/cn/genres/uncensored-leak",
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
		case strings.Contains(request.URL.Path, "/cn/genres/vr"):
			return sourceFixtureResponse(request, 200, `<div class="thumbnail group"><a href="/cn/sone-543"><img data-src="/covers/sample.webp" alt="SAMPLE-543"></a><div class="my-2">SAMPLE-543</div></div>`), nil
		}
		return nil, errors.New("unexpected request " + request.URL.String())
	})
	for _, input := range []nativeInput{
		{Source: sourcePPP, Category: "new", Page: 1, Force: true, Filters: map[string]string{"category": "c-japan"}},
		{Source: sourceMadou, Page: 1, Force: true, Filters: map[string]string{"studio": "果冻传媒"}},
		{Source: sourceMissAV, Category: "today-hot", Page: 1, Force: true, Filters: map[string]string{"genre": "vr"}},
	} {
		result, err := engine.nativeCatalog(context.Background(), input)
		if err != nil || len(result.Items) != 1 {
			t.Fatalf("%s filtered catalog = %#v, %v (paths %v)", input.Source, result.Items, err, paths)
		}
	}
	joined := strings.Join(paths, " ")
	for _, want := range []string{"/categories/japan/", "/category/", "/cn/genres/vr"} {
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

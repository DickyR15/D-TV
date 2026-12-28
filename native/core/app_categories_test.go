package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestNativeCategoryPaginationStaysIndependent(t *testing.T) {
	engine := sourceFixtureEngine(t, func(request *http.Request) (*http.Response, error) {
		target := huangguoDirectTarget(t, request)
		if !strings.HasPrefix(target.Path, "/api/videos/category/ai-") {
			return nil, errors.New("only catalog API requests are permitted")
		}
		category := target.Path[strings.LastIndex(target.Path, "/")+1:]
		page := target.Query().Get("page")
		count := 24
		if page != "1" {
			count = 1
		}
		rows := make([]map[string]any, count)
		for index := range rows {
			rows[index] = map[string]any{"id": fmt.Sprintf("%s-%s-%d", category, page, index), "title": "合成分類劇集"}
		}
		return sourceFixtureResponse(request, 200, huangguoEdgeReply(map[string]any{"items": rows})), nil
	})
	for _, input := range []nativeInput{
		{Source: sourceHuangguoAI, Category: "ai-duanju", Page: 1},
		{Source: sourceHuangguoAI, Category: "ai-duanju", Page: 2},
		{Source: sourceHuangguoAI, Category: "ai-manju", Page: 1},
	} {
		if _, err := engine.nativeCatalog(context.Background(), input); err != nil {
			t.Fatal(err)
		}
	}
	short := engine.nativeCached(nativeCatalogKey(sourceHuangguoAI, "ai-duanju"))
	comic := engine.nativeCached(nativeCatalogKey(sourceHuangguoAI, "ai-manju"))
	if short.Page != 2 || short.HasMore || len(short.Items) != 25 || comic.Page != 1 || !comic.HasMore || len(comic.Items) != 24 {
		t.Fatal("category cursors or entries leaked", short.Page, short.HasMore, len(short.Items), comic.Page, comic.HasMore, len(comic.Items))
	}
	for _, row := range comic.Items {
		if !strings.Contains(row.ID, "ai-manju") {
			t.Fatal("another category was merged into the selected list")
		}
	}
	if len(engine.nativeCached(sourceHuangguoAI).Items) != 49 {
		t.Fatal("source management lost categorized titles")
	}
	if err := engine.flushCatalogWrite(); err != nil {
		t.Fatal(err)
	}
	restored := &nativeEngine{directory: engine.directory, catalogs: map[string][]nativeDrama{}, catalogStates: map[string]nativeCatalogState{}}
	restored.loadCatalogCache()
	if restored.nativeCached(nativeCatalogKey(sourceHuangguoAI, "ai-duanju")).Page != 2 {
		t.Fatal("category position was not persisted")
	}
}

func TestNativeCategoryDiscoveryUsesSourceLinks(t *testing.T) {
	categories := parseHuangguoVideoCategories(`<a href="/videos">全部</a><a href="/videos?category=2&amp;sort=hot"><span>合成分类甲</span></a><a href="/videos?category=5">合成分类乙</a><a href="/videos?category=2">重复</a><a href="/other?category=8">无关</a><a href="/videos?category=../bad">无效</a>`)
	if len(categories) != 2 || categories[0].ID != "2" || categories[0].Name != "合成分类甲" || categories[1].ID != "5" {
		t.Fatal("category discovery included unrelated navigation", categories)
	}
	for _, source := range []string{sourceHongguo, sourceHuangju, sourceHuangguoAI, sourceHuangguoVideo, sourceCloudFront, sourceDuoduo} {
		if validNativeCategory(source, "../other|source") {
			t.Fatal("invalid category entered a cache namespace")
		}
		// Phase 16: native Hongguo categories are the 1.0.7 landpage
		// menu again; other sources follow edition availability.
		wantAllowed := nativeSourceAvailable(source)
		if err := nativeAuthorizeInput(nativeInput{Action: "categories", Source: source}); (err == nil) != wantAllowed {
			t.Fatal("categories ignored edition permissions", source, err)
		}
	}
}

func TestLegacyResource404KeepsHealthyEndpoint(t *testing.T) {
	d := legacyFixtureDownloader(t, func(request *http.Request) (*http.Response, error) {
		if strings.Contains(request.URL.Path, "/detail/") {
			return sourceFixtureResponse(request, 404, "removed drama"), nil
		}
		return legacyFixtureResponse(request, []Tab{{ID: "active", Name: "合成分类"}}), nil
	})
	d.cfg.Token = "fixture-session"
	d.cfg.InterfaceKey, d.cfg.ParamKey, d.cfg.ParamIV = fixtureLegacyProtocol.InterfaceKey, fixtureLegacyProtocol.ParamKey, fixtureLegacyProtocol.ParamIV
	d.apiBase = d.cfg.APIBase
	var detail detailResponse
	if err := d.fetchAPI(context.Background(), "/api/app/playlet/detail/removed", nil, &detail); err == nil {
		t.Fatal("a missing drama was treated as available")
	}
	if d.apiBase != d.cfg.APIBase || len(d.apiFailures) != 0 {
		t.Fatal("one removed drama disabled a healthy API host")
	}
	var tabs legacyTabList
	if err := d.fetchAPI(context.Background(), "/api/app/playlet-tab/all", nil, &tabs); err != nil || len(tabs) != 1 {
		t.Fatal("catalog did not remain usable", err)
	}
}

func TestHongguoCategoriesUseCurrentBuiltInList(t *testing.T) {
	engine := &nativeEngine{
		categoryOptions: map[string][]nativeCategory{
			sourceHongguo: {{ID: "obsolete", Name: "舊版分類"}},
		},
	}
	categories, err := engine.nativeCategories(context.Background(), sourceHongguo, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != len(hongguoAppGenres)+1 || categories[0].Name != "全部" {
		t.Fatalf("Red Fruit categories = %#v", categories)
	}
	for index, genre := range hongguoAppGenres {
		got := categories[index+1]
		if got.ID != genre.key || got.Name != genre.name {
			t.Fatalf("Red Fruit category %d = %#v, want %s/%s", index, got, genre.key, genre.name)
		}
	}
}

func TestRetiredSourcesCatalogAndCategoriesFailFormally(t *testing.T) {
	requests := 0
	engine := sourceFixtureEngine(t, func(request *http.Request) (*http.Response, error) {
		requests++
		return nil, errors.New("retired source must not reach the network")
	})
	for _, source := range []string{sourceHeitao, sourceGuipian, sourceJisu, sourceDDYS, sourceCZ, sourceJuchangTV, sourceKubo, source91Porna, sourceHuangdou} {
		if validNativeCategory(source, "") {
			t.Fatalf("%s category still valid", source)
		}
		if _, err := engine.nativeCategories(context.Background(), source, false); err == nil ||
			!strings.Contains(err.Error(), "已停止提供新目錄") {
			t.Fatalf("%s categories error = %v", source, err)
		}
		if _, err := engine.nativeCatalog(context.Background(), nativeInput{Source: source, Page: 1}); err == nil ||
			!strings.Contains(err.Error(), "已停止提供新目錄") {
			t.Fatalf("%s catalog error = %v", source, err)
		}
		// A saved favorite/history record opens to the same formal
		// retired error instead of crashing or reaching the network.
		if _, err := engine.nativeDetail(context.Background(), nativeDrama{ID: source + ":saved-1", Source: source}); err == nil ||
			!strings.Contains(err.Error(), "已停止提供新目錄") {
			t.Fatalf("%s saved-record detail error = %v", source, err)
		}
		if nativePrimarySource(source) || !retiredCatalogSource(source) {
			t.Fatalf("%s must stay out of primary sources as retired", source)
		}
		if _, _, err := engine.downloader.GetHuangguoChapters(context.Background(), source, "1"); err == nil ||
			!strings.Contains(err.Error(), "已停止提供新目錄") {
			t.Fatalf("%s detail error = %v", source, err)
		}
		// Identity stays recognizable for saved records.
		if canonicalProviderSource(source) != source || !isHuangguoProviderSource(source) {
			t.Fatalf("%s identity was dropped", source)
		}
	}
	if requests != 0 {
		t.Fatalf("retired sources reached the network: %d requests", requests)
	}
}

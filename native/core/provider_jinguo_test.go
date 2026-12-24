package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// jinguoFixture serves the site shapes verified live 2026-12-24:
// guest device auth, bare-array /dramas, top-navigation,
// filter-config, {description, drama, episodes} detail and
// allowance-gated play. Titles/ids are invented samples.
func jinguoFixture(t *testing.T, queries *[]string) *Downloader {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/api/v1/auth/device":
			if request.Method != http.MethodPost {
				t.Errorf("auth used %s", request.Method)
			}
			var body map[string]string
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil ||
				!strings.HasPrefix(body["deviceId"], "h5:") {
				t.Errorf("auth body = %v, %v", body, err)
			}
			_, _ = io.WriteString(response, `{"token":"fixture-token","user":{"id":1}}`)
		case "/api/v1/top-navigation":
			if request.Header.Get("Authorization") != "Bearer fixture-token" {
				t.Errorf("missing guest bearer token")
			}
			_, _ = io.WriteString(response, `[
				{"id":2,"targetType":"SYSTEM","targetKey":"FILTER","frontendName":"找剧","active":true},
				{"id":7,"targetType":"CATEGORIES","frontendName":"原创","active":true},
				{"id":6,"targetType":"CATEGORIES","frontendName":"短剧","active":true},
				{"id":9,"targetType":"CATEGORIES","frontendName":"停用","active":false}]`)
		case "/api/v1/filter-config":
			_, _ = io.WriteString(response, `[
				{"id":10,"name":"题材","active":true,"frontendVisible":true,"tags":[
					{"id":22,"name":"古装","active":true,"frontendVisible":true},
					{"id":24,"name":"灵异","active":true,"frontendVisible":true}]},
				{"id":1,"name":"场景","active":true,"frontendVisible":true,"tags":[
					{"id":1,"name":"都市","active":true,"frontendVisible":true}]}]`)
		case "/api/v1/dramas":
			*queries = append(*queries, request.URL.RawQuery)
			rows := make([]string, 0, 35)
			for index := 1; index <= 35; index++ {
				filmType := "FREE"
				if index == 2 {
					filmType = "VIP"
				}
				rows = append(rows, fmt.Sprintf(
					`{"id":%d,"title":"樣本短劇%d","subtitle":"","coverUrl":"/covers/%d.png","episodeCount":3,"freeEpisodeCount":1,"heat":%d,"tags":["都市"],"filmType":"%s"}`,
					1000+index, index, index, index, filmType))
			}
			_, _ = io.WriteString(response, "["+strings.Join(rows, ",")+"]")
		case "/api/v1/dramas/1002":
			_, _ = io.WriteString(response, `{"description":"樣本簡介","drama":
				{"id":1002,"title":"樣本短劇2","coverUrl":"/covers/2.png","episodeCount":3,"heat":2,"tags":["都市"],"filmType":"VIP"},
				"episodes":[
					{"id":501,"number":1,"title":"第1集","locked":false,"unlocked":false,"durationSeconds":60},
					{"id":502,"number":2,"title":"第2集","locked":true,"unlocked":false,"durationSeconds":61},
					{"id":503,"number":3,"title":"第3集","locked":false,"unlocked":false,"durationSeconds":62}]}`)
		case "/api/v1/episodes/501/play":
			_, _ = fmt.Fprintf(response, `{"episodeId":501,"videoUrl":"https://%s/media/501.m3u8","allowance":{"allowed":true}}`, request.Host)
		case "/api/v1/episodes/503/play":
			_, _ = io.WriteString(response, `{"episodeId":503,"videoUrl":"https://media.example.test/503.m3u8","allowance":{"allowed":false}}`)
		case "/media/501.m3u8":
			_, _ = io.WriteString(response, "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg.ts\n#EXT-X-ENDLIST\n")
		default:
			t.Errorf("unexpected route: %s", request.URL.Path)
			response.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	downloader := &Downloader{client: server.Client(), limiter: newRequestLimiter(3, 0)}
	downloader.jinguo = &jinguoAPIClient{downloader: downloader, mirrors: []string{server.URL}}
	downloader.jinguoOnce.Do(func() {})
	return downloader
}

func TestJinguoCategoriesAndFilters(t *testing.T) {
	var queries []string
	downloader := jinguoFixture(t, &queries)
	categories, err := downloader.fetchJinguoCategories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []nativeCategory{
		{ID: "recommend", Name: "推薦"},
		{ID: "heat", Name: "熱度"},
		{ID: "nav:7", Name: "原創"},
		{ID: "nav:6", Name: "短劇"},
	}
	if fmt.Sprint(categories) != fmt.Sprint(want) {
		t.Fatalf("categories = %+v, want %+v", categories, want)
	}
	groups, err := downloader.fetchJinguoFilterGroups(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].ID != "10" || groups[0].Name != "题材" ||
		len(groups[0].Options) != 3 || groups[0].Options[1].ID != "22" ||
		groups[1].Options[1].Name != "都市" {
		t.Fatalf("filter groups = %+v", groups)
	}
	if !isRestrictedFilterSource(sourceJinguo) ||
		!validRestrictedFilters(sourceJinguo, map[string]string{"10": "22", "1": "1"}) ||
		validRestrictedFilters(sourceJinguo, map[string]string{"10": "x"}) {
		t.Fatal("restricted filter routing/validation mismatch")
	}
	if canonicalProviderSource("jinguoduanju") != sourceJinguo ||
		canonicalProviderSource("jgdj.app") != sourceJinguo ||
		!isHuangguoProviderSource(sourceJinguo) ||
		!validNativeCategory(sourceJinguo, "nav:7") ||
		validNativeCategory(sourceJinguo, "nav:x") {
		t.Fatal("source identity/category validation mismatch")
	}
}

func TestJinguoCatalogPagingSearchAndTags(t *testing.T) {
	var queries []string
	downloader := jinguoFixture(t, &queries)
	ctx := context.Background()

	page, more, err := downloader.fetchJinguoCatalogPage(ctx, 1, "", "")
	if err != nil || len(page) != jinguoPageSize || !more {
		t.Fatalf("page1 = %d more=%t err=%v", len(page), more, err)
	}
	if page[0].ID != "jinguo:1001" || page[0].VIP == nil || *page[0].VIP ||
		!strings.HasSuffix(fmt.Sprint(page[0].Cover), "/covers/1.png") {
		t.Fatalf("free row parsed incorrectly: %+v", page[0])
	}
	if page[1].VIP == nil || !*page[1].VIP || page[1].Badge != "VIP" {
		t.Fatalf("VIP row not labelled: %+v", page[1])
	}
	page, more, err = downloader.fetchJinguoCatalogPage(ctx, 2, "", "")
	if err != nil || len(page) != 5 || more {
		t.Fatalf("page2 = %d more=%t err=%v", len(page), more, err)
	}
	if _, _, err := downloader.fetchJinguoCatalogPageFiltered(ctx, 1, "heat", "",
		map[string]string{"10": "22", "1": "1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := downloader.fetchJinguoCatalogPage(ctx, 1, "nav:6", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := downloader.fetchJinguoCatalogPage(ctx, 1, "", "樣本"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(queries, "\n")
	for _, want := range []string{
		"displayArea=HOME_FEED", "sort=latest",
		"sort=heat", "tags=1%2C22",
		"navigationId=6", "q=%E6%A8%A3%E6%9C%AC",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("catalog queries missing %q:\n%s", want, joined)
		}
	}
}

func TestJinguoDetailAndPlaybackGate(t *testing.T) {
	var queries []string
	downloader := jinguoFixture(t, &queries)
	ctx := context.Background()
	drama, chapters, err := downloader.fetchJinguoDetail(ctx, "1002")
	if err != nil {
		t.Fatal(err)
	}
	if drama.ID != "jinguo:1002" || drama.Desc != "樣本簡介" ||
		drama.VIP == nil || !*drama.VIP || len(chapters) != 3 ||
		chapters[0].VIP || !chapters[1].VIP || chapters[2].VIP ||
		chapters[0].ID != "jinguo:1002:501" {
		t.Fatalf("detail = %+v chapters = %+v", drama, chapters)
	}
	// Allowed episode resolves to a verified playlist.
	media, err := downloader.resolveJinguoMedia(ctx, Task{DramaID: drama.ID, Chapter: chapters[0]})
	if err != nil || !strings.HasPrefix(media.Playlist, "#EXTM3U") {
		t.Fatalf("allowed episode media = %+v err=%v", media, err)
	}
	// Locked episode fails formally before any play request.
	task := Task{DramaID: drama.ID, Chapter: chapters[1]}
	if _, err := downloader.resolveJinguoMedia(ctx, task); err == nil ||
		!strings.Contains(err.Error(), "VIP") {
		t.Fatalf("locked episode error = %v", err)
	}
	// allowance.allowed=false fails formally even with a videoUrl.
	task = Task{DramaID: drama.ID, Chapter: chapters[2]}
	if _, err := downloader.resolveJinguoMedia(ctx, task); err == nil ||
		!strings.Contains(err.Error(), "VIP") {
		t.Fatalf("allowance episode error = %v", err)
	}
}

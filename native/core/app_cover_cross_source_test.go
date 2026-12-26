package core

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// 跨片源同名海報必須證明同一作品（2026-12-26 真站：楓林網
// 《諸神之戰3》是第一集海報、可可《讓我來告訴你》是另一部
// 作品）：主演重疊或簡介高度相同才放行；無證據、年份衝突、
// 2030 佔位年份都不能證明。
func TestCrossSourcePosterCorroboration(t *testing.T) {
	drama := nativeDrama{
		ID: "nunuyy:dianying-1", Source: sourceNunuyy,
		Title: "讓我來告訴你", Category: "電影", OnlineDate: "2030",
		Description: "艾米莉亞克拉克飾演英國詩人伊麗莎白巴雷特勃朗寧，" +
			"故事設定在十九世紀中葉，講述她與羅伯特勃朗寧的愛情故事。",
		Tags: []string{"主演：艾米莉亞·克拉克"},
	}
	// Different work, same title (live kkys/maple shape).
	wrong := Drama{
		Title: "让我来告诉你",
		Intro: "主演：加布里埃尔·伯恩 / 茜贝拉·迪恩\n导演：Mitu Misra\n\n" +
			"一个值得信赖的司机必须和他死去的老板的穆斯林情妇打交道。",
		Tags: []string{"主演：加布里埃尔·伯恩/茜贝拉·迪恩"},
	}
	if crossSourcePosterCorroborated(drama, wrong) {
		t.Fatal("different work with same title corroborated")
	}
	// No evidence at all (live maple 諸神之戰3 shape: empty intro).
	if crossSourcePosterCorroborated(drama, Drama{Title: "讓我來告訴你"}) {
		t.Fatal("evidence-free candidate corroborated")
	}
	// Shared cast name corroborates despite the 2030 year.
	sameCast := Drama{
		Title: "让我来告诉你",
		Tags:  []string{"主演：艾米莉亚·克拉克/某演員"},
	}
	if !crossSourcePosterCorroborated(drama, sameCast) {
		t.Fatal("shared cast candidate not corroborated")
	}
	// Substantially identical intro corroborates.
	sameIntro := Drama{
		Title: "让我来告诉你",
		Intro: "艾米莉亚克拉克饰演英国诗人伊丽莎白巴雷特勃朗宁，" +
			"故事设定在十九世纪中叶，讲述她与罗伯特勃朗宁的爱情故事。",
	}
	if !crossSourcePosterCorroborated(drama, sameIntro) {
		t.Fatal("identical intro candidate not corroborated")
	}
	// Plausible same year + compatible category corroborates;
	// a conflicting year vetoes even a shared cast name.
	dated := drama
	dated.OnlineDate = "2026"
	dated.Tags = nil
	dated.Description = ""
	if !crossSourcePosterCorroborated(dated, Drama{
		Title: "讓我來告訴你", OnlineDate: "2026", CategoryName: "電影",
	}) {
		t.Fatal("same-year candidate not corroborated")
	}
	conflicting := sameCast
	conflicting.OnlineDate = "2019"
	if crossSourcePosterCorroborated(dated, conflicting) {
		t.Fatal("year-conflicting candidate corroborated")
	}
}

func TestCrossSourcePosterQueries(t *testing.T) {
	queries := crossSourcePosterQueries(nativeDrama{
		Title:         "讓我來告訴你",
		OriginalTitle: "讓我來告訴你 Let Me Count The Ways",
	})
	want := []string{"讓我來告訴你", "让我来告诉你", "Let Me Count The Ways"}
	if strings.Join(queries, "|") != strings.Join(want, "|") {
		t.Fatalf("queries = %v, want %v", queries, want)
	}
}

// Restricted sources never search across sources.
func TestCrossSourcePosterIneligibleSkips(t *testing.T) {
	downloader := &Downloader{client: &http.Client{Transport: roundTripFunc(
		func(*http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("must not be called")
		})}}
	address, err := downloader.crossSourcePosterAddress(
		context.Background(), nativeDrama{
			ID: "jable:x", Source: "jable", Title: "測試作品",
		})
	if address != "" || err != nil {
		t.Fatalf("ineligible = %q, %v; want silent skip", address, err)
	}
}

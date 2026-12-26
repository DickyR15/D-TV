package core

import (
	"context"
	"errors"
	"testing"
)

func TestResolveCatalogEpisodeBadge(t *testing.T) {
	cases := []struct {
		name                            string
		source, category, remark, badge string
		episodes                        int
		wantEpisodes                    int
		wantBadge                       string
	}{
		{"kkys remark total", sourceKKYS, "連續劇", "全24集", "", 0, 24, ""},
		{"xykk remark latest", sourceXYKK, "電視劇", "更新至第06集", "", 0, 6, ""},
		{"maple bare latest", sourceMaple, "電視劇", "第36集", "", 0, 36, ""},
		{"huangguo-video bare label not total", sourceHuangguoVideo, "series", "第36集", "", 0, 0, ""},
		{"date remark not count", sourceGimyAI, "綜藝", "更新至20261115期", "", 0, 0, ""},
		{"feature film remark", sourceKKYS, "電影", "正片", "", 0, 1, ""},
		{"movie category", sourceDuoduo, "電影", "HD中字", "", 0, 1, ""},
		{"jinguo VIP badge dropped", sourceJinguo, "短劇", "全80集", "VIP", 80, 80, ""},
		{"yeguo status suffix kept", sourceYeguo, "短劇", "", "完結", 60, 60, "共60集 · 完結"},
		{"fourkvm 4k suffix kept", sourceFourKVM, "電視劇", "", "4k", 206, 206, "共206集 · 4k"},
		{"gimyai status count kept", sourceGimyAI, "電視劇", "", "更新至25集", 25, 25, "更新至25集"},
		{"dsd duration dropped with count", sourceDSD, "影片", "", "02:06:38", 1, 1, ""},
		{"unknown status badge", sourceMaple, "電視劇", "已完結", "", 0, 0, "已完結"},
		{"unknown stays unknown", sourceHanxiaoquan, "電視劇", "2026-12-01", "", 0, 0, ""},
		{"adult untouched", sourceGetAV, "", "12:34", "12:34", 1, 1, "12:34"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotEpisodes, gotBadge := resolveCatalogEpisodeBadge(
				tc.source, tc.category, tc.remark, tc.badge, tc.episodes)
			if gotEpisodes != tc.wantEpisodes || gotBadge != tc.wantBadge {
				t.Fatalf("got (%d,%q) want (%d,%q)",
					gotEpisodes, gotBadge, tc.wantEpisodes, tc.wantBadge)
			}
		})
	}
}

func TestEnrichCatalogEpisodeCounts(t *testing.T) {
	items := []Drama{
		{SourceID: "a"},
		{SourceID: "b", TotalEpisode: 3},
		{SourceID: "c"},
	}
	enrichCatalogEpisodeCounts(context.Background(), "testbadge", items,
		func(_ context.Context, sourceID string) (int, error) {
			if sourceID == "c" {
				return 0, errors.New("detail unavailable")
			}
			return 12, nil
		})
	if nunuyyDramaEpisodeCount(items[0]) != 12 {
		t.Fatalf("a not enriched: %+v", items[0])
	}
	if nunuyyDramaEpisodeCount(items[1]) != 3 {
		t.Fatalf("b overwritten: %+v", items[1])
	}
	if nunuyyDramaEpisodeCount(items[2]) != 0 {
		t.Fatalf("c fabricated: %+v", items[2])
	}
}

func TestNativeNormalizeRemarkBadge(t *testing.T) {
	drama := nativeNormalize(Drama{
		ID: providerDramaID(sourceKKYS, "1"), Source: sourceKKYS,
		SourceID: "1", Title: "範例", Remark: "更新至12集",
		CategoryName: "連續劇",
	})
	if drama.Episodes != 12 || drama.Badge != "" {
		t.Fatalf("got episodes=%d badge=%q", drama.Episodes, drama.Badge)
	}
}

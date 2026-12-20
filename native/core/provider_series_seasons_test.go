package core

import (
	"context"
	"errors"
	"testing"
)

var errCZTestSearch = errors.New("廠長資源目錄讀取失敗（HTTP 404），請稍後再試")

func seasonFixtureDrama(source, id, title string) Drama {
	return Drama{ID: source + ":" + id, Source: source, SourceID: id, Title: title, Name: title}
}

func TestGenericSeriesSeasonsIkanbotRealSearchRows(t *testing.T) {
	// Rows captured from the live ikanbot search for 现在就出发
	// (2026-12-19): seasons 1-4 plus unspaced duplicate records for
	// seasons 3 and 4, and a different series （现在就告白） that must not join.
	rows := []Drama{
		seasonFixtureDrama(sourceIkanBot, "812422", "现在就出发"),
		seasonFixtureDrama(sourceIkanBot, "937829", "现在就出发 第三季"),
		seasonFixtureDrama(sourceIkanBot, "1012490", "现在就出发 第四季"),
		seasonFixtureDrama(sourceIkanBot, "881085", "现在就出发 第二季"),
		seasonFixtureDrama(sourceIkanBot, "951810", "现在就出发第三季"),
		seasonFixtureDrama(sourceIkanBot, "1039316", "现在就出发第四季"),
		seasonFixtureDrama(sourceIkanBot, "615861", "现在就告白 第四季"),
	}
	counts := map[string]int{
		"812422": 60, "881085": 80, "937829": 90, "951810": 40,
		"1012490": 113, "1039316": 20,
	}
	current := nativeDrama{
		ID: "ikanbot:1012490", Source: sourceIkanBot, SourceID: "1012490",
		Title: "現在就出發 第四季", Episodes: 113,
	}
	seasons, err := fetchGenericSeriesSeasonsWith(
		context.Background(), current,
		func(_ context.Context, page int, _ string) ([]Drama, bool, error) {
			if page > 1 {
				return nil, false, nil
			}
			return rows, false, nil
		},
		func(_ context.Context, item Drama) (int, error) {
			return counts[item.SourceID], nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 4 {
		t.Fatalf("seasons=%d want 4: %+v", len(seasons), seasons)
	}
	wantIDs := []string{"ikanbot:812422", "ikanbot:881085", "ikanbot:937829", "ikanbot:1012490"}
	for index, season := range seasons {
		if season.Number != index+1 || season.Drama.ID != wantIDs[index] {
			t.Fatalf("season %d = number %d id %s want %s", index, season.Number, season.Drama.ID, wantIDs[index])
		}
		if season.Label == "" || season.Drama.SeriesSeasonNumber != season.Number {
			t.Fatalf("season %d label/group missing: %+v", index, season)
		}
	}
	if seasons[3].Drama.Episodes != 113 {
		t.Fatalf("season 4 episodes=%d want 113", seasons[3].Drama.Episodes)
	}
}

func TestGenericSeriesSeasonsRejectsVariantEdition(t *testing.T) {
	// Live xykk rows: 第四季加更版 is a variant edition, not a season.
	rows := []Drama{
		seasonFixtureDrama(sourceXYKK, "VyRX", "現在就出發第四季加更版"),
		seasonFixtureDrama(sourceXYKK, "VyRg", "現在就出發第四季"),
		seasonFixtureDrama(sourceXYKK, "V9id", "現在就出發第三季"),
		seasonFixtureDrama(sourceXYKK, "Vl2h", "現在就出發第二季"),
		seasonFixtureDrama(sourceXYKK, "VKQM", "現在就出發"),
	}
	current := nativeDrama{
		ID: "xykk:VyRg", Source: sourceXYKK, SourceID: "VyRg",
		Title: "現在就出發第四季", Episodes: 113,
	}
	seasons, err := fetchGenericSeriesSeasonsWith(
		context.Background(), current,
		func(_ context.Context, _ int, _ string) ([]Drama, bool, error) {
			return rows, false, nil
		},
		func(_ context.Context, _ Drama) (int, error) { return 50, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 4 {
		t.Fatalf("seasons=%d want 4", len(seasons))
	}
	for _, season := range seasons {
		if season.Drama.ID == "xykk:VyRX" {
			t.Fatal("variant edition joined as a season")
		}
	}
}

func TestGenericSeriesSeasonsHanxiaoquanFixture(t *testing.T) {
	// 韓小圈 live search is behind the site's browser-verification wall
	// (not bypassed), so this fixture exercises the same code path with
	// representative rows only.
	rows := []Drama{
		seasonFixtureDrama(sourceHanxiaoquan, "11", "現在就出發"),
		seasonFixtureDrama(sourceHanxiaoquan, "12", "現在就出發 第二季"),
		seasonFixtureDrama(sourceHanxiaoquan, "13", "現在就出發 第四季"),
	}
	current := nativeDrama{
		ID: "hanxiaoquan:13", Source: sourceHanxiaoquan, SourceID: "13",
		Title: "現在就出發 第四季",
	}
	seasons, err := fetchGenericSeriesSeasonsWith(
		context.Background(), current,
		func(_ context.Context, _ int, _ string) ([]Drama, bool, error) {
			return rows, false, nil
		},
		func(_ context.Context, _ Drama) (int, error) { return 30, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 3 || seasons[0].Number != 1 || seasons[2].Number != 4 {
		t.Fatalf("seasons=%+v want numbers 1,2,4 (no fabricated season 3)", seasons)
	}
}

func TestGenericSeriesSeasonsSingleSeasonReturnsNil(t *testing.T) {
	rows := []Drama{seasonFixtureDrama(sourceFourKVM, "a", "某部電影")}
	current := nativeDrama{
		ID: "fourkvm:a", Source: sourceFourKVM, SourceID: "a", Title: "某部電影",
	}
	seasons, err := fetchGenericSeriesSeasonsWith(
		context.Background(), current,
		func(_ context.Context, _ int, _ string) ([]Drama, bool, error) {
			return rows, false, nil
		},
		func(_ context.Context, _ Drama) (int, error) { return 1, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	if seasons != nil {
		t.Fatalf("seasons=%+v want nil", seasons)
	}
}

// 廠長資源 season search failure degrades to no seasons (auxiliary
// information, unproven rule endpoint) instead of an error on the
// detail page; other sources keep the error, and a successful CZ
// multi-season search still returns the seasons.
func TestGenericSeriesSeasonsCZSearchFailureDegrades(t *testing.T) {
	current := nativeDrama{
		ID: "4kcz:movie_bt/movie_bt_series/s4.html", Source: sourceCZ,
		SourceID: "movie_bt/movie_bt_series/s4.html", Title: "現在就出發 第四季",
	}
	searchErr := errCZTestSearch
	degraded := false
	seasons, err := fetchGenericSeriesSeasonsMode(
		context.Background(), current,
		func(_ context.Context, _ int, _ string) ([]Drama, bool, error) {
			return nil, false, searchErr
		},
		func(_ context.Context, _ Drama) (int, error) { return 12, nil },
		true,
		func(err error) {
			degraded = err == searchErr
		},
	)
	if err != nil || seasons != nil || !degraded {
		t.Fatalf("CZ degraded seasons = %+v, err=%v, callback=%v; want nil,nil,true",
			seasons, err, degraded)
	}
	// Without degradation the same failure is still an error.
	if _, err := fetchGenericSeriesSeasonsWith(
		context.Background(), current,
		func(_ context.Context, _ int, _ string) ([]Drama, bool, error) {
			return nil, false, searchErr
		},
		func(_ context.Context, _ Drama) (int, error) { return 12, nil },
	); err != searchErr {
		t.Fatalf("non-degraded search error = %v, want %v", err, searchErr)
	}
	// Degradation must not swallow a successful multi-season result.
	rows := []Drama{
		seasonFixtureDrama(sourceCZ, "movie_bt/movie_bt_series/s1.html", "现在就出发"),
		seasonFixtureDrama(sourceCZ, "movie_bt/movie_bt_series/s2.html", "现在就出发 第二季"),
		seasonFixtureDrama(sourceCZ, "movie_bt/movie_bt_series/s4.html", "现在就出发 第四季"),
	}
	seasons, err = fetchGenericSeriesSeasonsMode(
		context.Background(), current,
		func(_ context.Context, page int, _ string) ([]Drama, bool, error) {
			if page > 1 {
				return nil, false, nil
			}
			return rows, false, nil
		},
		func(_ context.Context, _ Drama) (int, error) { return 12, nil },
		true, nil,
	)
	if err != nil || len(seasons) != 3 {
		t.Fatalf("CZ successful seasons = %d, err=%v; want 3 seasons", len(seasons), err)
	}
}

// Chen 2026-12-20: 廠長季別沒顯示 — per-candidate detail hydration
// delayed the answer past the UI budget. Degrade mode must return
// matched seasons without any detail-count request.
func TestGenericSeriesSeasonsCZSkipsDetailHydration(t *testing.T) {
	current := nativeDrama{
		ID: "4kcz:movie_bt/movie_bt_series/s2.html", Source: sourceCZ,
		SourceID: "movie_bt/movie_bt_series/s2.html", Title: "甜豌豆 第二季",
	}
	rows := []Drama{
		seasonFixtureDrama(sourceCZ, "movie_bt/movie_bt_series/s1.html", "甜豌豆"),
		seasonFixtureDrama(sourceCZ, "movie_bt/movie_bt_series/s2.html", "甜豌豆 第二季"),
	}
	detailCalls := 0
	seasons, err := fetchGenericSeriesSeasonsMode(
		context.Background(), current,
		func(_ context.Context, page int, _ string) ([]Drama, bool, error) {
			if page > 1 {
				return nil, false, nil
			}
			return rows, false, nil
		},
		func(_ context.Context, _ Drama) (int, error) {
			detailCalls++
			return 12, nil
		},
		true, nil,
	)
	if err != nil || len(seasons) != 2 {
		t.Fatalf("CZ seasons = %d, err=%v; want 2", len(seasons), err)
	}
	if detailCalls != 0 {
		t.Fatalf("detail hydration calls = %d, want 0", detailCalls)
	}
}

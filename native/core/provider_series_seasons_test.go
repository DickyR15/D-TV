package core

import (
	"context"
	"errors"
	"testing"
)

var errGeneralTestSearch = errors.New("ppnix目錄讀取失敗（HTTP 404），請稍後再試")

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

// General-batch season search failure degrades to no seasons
// (auxiliary information, unproven search endpoint) instead of an
// error on the detail page; other sources keep the error, and a
// successful multi-season search still returns the seasons.
func TestGenericSeriesSeasonsGeneralSearchFailureDegrades(t *testing.T) {
	current := nativeDrama{
		ID: "ppnix:s4", Source: sourcePPNix,
		SourceID: "s4", Title: "現在就出發 第四季",
	}
	searchErr := errGeneralTestSearch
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
		t.Fatalf("degraded seasons = %+v, err=%v, callback=%v; want nil,nil,true",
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
		seasonFixtureDrama(sourcePPNix, "s1", "现在就出发"),
		seasonFixtureDrama(sourcePPNix, "s2", "现在就出发 第二季"),
		seasonFixtureDrama(sourcePPNix, "s4", "现在就出发 第四季"),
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
		t.Fatalf("successful seasons = %d, err=%v; want 3 seasons", len(seasons), err)
	}
}

// Per-candidate detail hydration can delay the answer past the UI
// budget. Degrade mode must return matched seasons without any
// detail-count request (ppnix excepted: its cards carry no count,
// see TestGenericSeriesSeasonsPPNixLiveRows).
func TestGenericSeriesSeasonsGeneralSkipsDetailHydration(t *testing.T) {
	current := nativeDrama{
		ID: "maple:s2", Source: sourceMaple,
		SourceID: "s2", Title: "甜豌豆 第二季",
	}
	rows := []Drama{
		seasonFixtureDrama(sourceMaple, "s1", "甜豌豆"),
		seasonFixtureDrama(sourceMaple, "s2", "甜豌豆 第二季"),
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
		t.Fatalf("seasons = %d, err=%v; want 2", len(seasons), err)
	}
	if detailCalls != 0 {
		t.Fatalf("detail hydration calls = %d, want 0", detailCalls)
	}
}

// ppnix seasons are separate tv/ works titled 「X 第N季」 with
// their own posters; the detail page has no sibling rail, so
// discovery rides title search (rows captured live 2026-12-24
// from /tw/search/無間警探--.html; season 1 = 8 chapters and
// season 4 = 6 chapters verified on their detail pages, the
// middle counts here are fixture values). Movie rows from the
// same search must never join, and degrade mode still hydrates
// ppnix counts because its cards carry none.
func TestGenericSeriesSeasonsPPNixLiveRows(t *testing.T) {
	row := func(id, title, cover string) Drama {
		item := seasonFixtureDrama(sourcePPNix, id, title)
		item.CoverURL = cover
		return item
	}
	rows := []Drama{
		row("tv/9439", "無間警探 第三季", "https://img.example/s3.webp"),
		row("tv/9437", "無間警探 第一季", "https://img.example/s1.webp"),
		row("tv/9438", "無間警探 第二季", "https://img.example/s2.webp"),
		row("tv/9440", "無間警探 第四季", "https://img.example/s4.webp"),
		row("movie/1792", "無間道3：終極無間", "https://img.example/m3.webp"),
		row("movie/2547", "終極警探2", "https://img.example/m2.webp"),
	}
	counts := map[string]int{"tv/9437": 8, "tv/9438": 8, "tv/9439": 8, "tv/9440": 6}
	current := nativeDrama{
		ID: "ppnix:tv/9440", Source: sourcePPNix, SourceID: "tv/9440",
		Title: "無間警探 第四季", Category: "電視劇",
		Cover: "https://img.example/s4.webp",
	}
	detailCalls := 0
	seasons, err := fetchGenericSeriesSeasonsMode(
		context.Background(), current,
		func(_ context.Context, page int, query string) ([]Drama, bool, error) {
			if query != "無間警探" {
				t.Errorf("search query = %q, want base title 無間警探", query)
			}
			if page > 1 {
				return nil, false, nil
			}
			return rows, false, nil
		},
		func(_ context.Context, item Drama) (int, error) {
			detailCalls++
			return counts[item.SourceID], nil
		},
		true, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 4 {
		t.Fatalf("seasons=%d want 4: %+v", len(seasons), seasons)
	}
	wantIDs := []string{"ppnix:tv/9437", "ppnix:tv/9438", "ppnix:tv/9439", "ppnix:tv/9440"}
	for index, season := range seasons {
		if season.Number != index+1 || season.Drama.ID != wantIDs[index] {
			t.Fatalf("season %d = number %d id %s want %s",
				index, season.Number, season.Drama.ID, wantIDs[index])
		}
		if season.Drama.Episodes != counts[season.Drama.SourceID] ||
			!season.Drama.EpisodesVerified {
			t.Fatalf("season %d episodes=%d verified=%v want %d/true",
				index, season.Drama.Episodes, season.Drama.EpisodesVerified,
				counts[season.Drama.SourceID])
		}
		wantCover := "https://img.example/s" + string(rune('1'+index)) + ".webp"
		if season.Drama.Cover != wantCover {
			t.Fatalf("season %d cover=%q want own poster %q",
				index, season.Drama.Cover, wantCover)
		}
		if season.Label == "" || season.Drama.SeriesGroupID == "" {
			t.Fatalf("season %d label/group missing: %+v", index, season)
		}
	}
	if detailCalls == 0 {
		t.Fatal("ppnix degrade mode must hydrate episode counts")
	}
}

// ppnix TV works also carry bare trailing season numbers
// （喜人奇妙夜/2/3, captured live 2026-12-24); the same search's
// movie sequels （博物館驚魂夜2/3) must not join, and a movie
// current work never reads its sequel number as a season.
func TestGenericSeriesSeasonsPPNixBareNumberTV(t *testing.T) {
	rows := []Drama{
		seasonFixtureDrama(sourcePPNix, "tv/9495", "喜人奇妙夜3"),
		seasonFixtureDrama(sourcePPNix, "tv/4061", "喜人奇妙夜"),
		seasonFixtureDrama(sourcePPNix, "tv/4062", "喜人奇妙夜2"),
		seasonFixtureDrama(sourcePPNix, "movie/3618", "博物館驚魂夜2"),
		seasonFixtureDrama(sourcePPNix, "movie/3619", "博物館驚魂夜3"),
		seasonFixtureDrama(sourcePPNix, "movie/3617", "博物館驚魂夜"),
	}
	search := func(_ context.Context, page int, _ string) ([]Drama, bool, error) {
		if page > 1 {
			return nil, false, nil
		}
		return rows, false, nil
	}
	count := func(_ context.Context, _ Drama) (int, error) { return 10, nil }
	current := nativeDrama{
		ID: "ppnix:tv/9495", Source: sourcePPNix, SourceID: "tv/9495",
		Title: "喜人奇妙夜3", Category: "電視劇",
	}
	seasons, err := fetchGenericSeriesSeasonsMode(
		context.Background(), current, search, count, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(seasons) != 3 {
		t.Fatalf("seasons=%d want 3: %+v", len(seasons), seasons)
	}
	wantIDs := []string{"ppnix:tv/4061", "ppnix:tv/4062", "ppnix:tv/9495"}
	for index, season := range seasons {
		if season.Number != index+1 || season.Drama.ID != wantIDs[index] {
			t.Fatalf("season %d = number %d id %s want %s",
				index, season.Number, season.Drama.ID, wantIDs[index])
		}
	}
	movie := nativeDrama{
		ID: "ppnix:movie/3618", Source: sourcePPNix, SourceID: "movie/3618",
		Title: "博物館驚魂夜2", Category: "電影",
	}
	seasons, err = fetchGenericSeriesSeasonsMode(
		context.Background(), movie, search, count, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if seasons != nil {
		t.Fatalf("movie sequel seasons=%+v want nil", seasons)
	}
}

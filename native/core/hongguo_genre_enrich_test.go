package core

import "testing"

// Regression: JS category rows carry only the type in vod_category; the
// genre fields from the module's own App API responses must be restored
// so the 1.0.7 genre chips and card labels appear.
func TestHongguoGenreCollectorEnrichesCategoryRows(t *testing.T) {
	collector := newHongguoGenreCollector()
	collector.observe(`{"data":{"video_data":[
		{"series_id_str":"7716774570706865177","category_name":"古装",
		 "tags":["古装","时空穿梭"],"first_visible_time":"1767225600"},
		{"series_id":7671966197985856536,
		 "category_list":[{"name":"爱情"},{"name":"都市爱情"}]},
		{"series_id_str":"not-numeric","category_name":"悬疑"},
		{"series_id_str":"1234567890"}
	]}}`)
	collector.observe("not json")
	reply := map[string]any{"list": []any{
		map[string]any{"vod_id": "7716774570706865177", "vod_category": "短剧", "vod_tag": ""},
		map[string]any{"vod_id": "7671966197985856536", "vod_category": "真人剧", "vod_tag": ""},
		map[string]any{"vod_id": "9999999999", "vod_category": "漫剧", "vod_tag": ""},
	}}
	if got := collector.enrich(reply); got != 2 {
		t.Fatalf("enriched = %d, want 2", got)
	}
	rows := reply["list"].([]any)
	first := rows[0].(map[string]any)
	if first["vod_category"] != "古装" || first["vod_tag"] != "古装,时空穿梭" {
		t.Fatalf("first row = %v", first)
	}
	if first["vod_year"] == nil || first["vod_year"] == "" {
		t.Fatalf("vod_year missing: %v", first)
	}
	second := rows[1].(map[string]any)
	if second["vod_category"] != "爱情" || second["vod_tag"] != "爱情,都市爱情" {
		t.Fatalf("second row = %v", second)
	}
	third := rows[2].(map[string]any)
	if third["vod_category"] != "漫剧" {
		t.Fatalf("unseen row changed: %v", third)
	}
}

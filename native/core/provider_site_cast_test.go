package core

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

// Site 主演 per general source (Chen 2026-12-21 逐站檢查）: every
// 影視 source that lists actors carries them in the shared
// 主演：a/b detail tag, and the cast row shows them even without
// a staged TMDB key (PR test builds), while the formal order
// stays TMDB → 豆瓣 → 站方.

func TestSiteCastNoKeyStillShowsSiteNames(t *testing.T) {
	previous := tmdbStagedAPIKeyMaterial
	tmdbStagedAPIKeyMaterial = ""
	t.Cleanup(func() { tmdbStagedAPIKeyMaterial = previous })
	var calls atomic.Int32
	engine := tmdbTestEngine(&http.Client{Transport: roundTripFunc(
		func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, context.DeadlineExceeded
		})})
	for _, source := range []string{
		"hanxiaoquan", "duoduo", "ikanbot", "fourkvm", "kkys",
		"xykk", "ppnix", "gimyai", "maple",
	} {
		result := engine.nativeTMDBCast(context.Background(), nativeDrama{
			ID: source + ":1", Source: source, Title: "某作品",
			Tags: []string{"主演：演員甲/演員乙"},
		})
		if result.Status != "ok" || result.Source != "site" ||
			len(result.Items) != 2 || result.Items[0].Name != "演員甲" {
			t.Fatalf("%s no-key site cast = %+v", source, result)
		}
	}
	// 紅果/限制級 never query cast at all.
	for _, source := range []string{"hongguo", "jable"} {
		result := engine.nativeTMDBCast(context.Background(), nativeDrama{
			ID: source + ":1", Source: source, Title: "某作品",
			Tags: []string{"主演：演員甲"},
		})
		if result.Status != "ineligible" || len(result.Items) != 0 {
			t.Fatalf("%s cast = %+v, want ineligible", source, result)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("site cast made %d network calls, want 0", calls.Load())
	}
}

func TestSplitSiteCastNamesShapes(t *testing.T) {
	cases := map[string][]string{
		// ppnix foreign casts: spaces inside names survive.
		"James Stewart / Kim Novak": {"James Stewart", "Kim Novak"},
		// 愛看/多多 comma lists.
		"沈腾,蒋奇明,李治廷": {"沈腾", "蒋奇明", "李治廷"},
		// 韓小圈 legacy space-separated lists.
		"林煐岷 이동건": {"林煐岷", "이동건"},
		// Placeholders never become actors.
		"未知":      nil,
		"內詳":      nil,
		"暫無":      nil,
		"":        nil,
		"演員甲、演員乙": {"演員甲", "演員乙"},
	}
	for input, want := range cases {
		got := splitSiteCastNames(input)
		if strings.Join(got, "/") != strings.Join(want, "/") {
			t.Fatalf("splitSiteCastNames(%q) = %v, want %v", input, got, want)
		}
	}
	if tag := siteCastTag([]string{"未知", "演員甲", "演員甲"}); tag != "主演：演員甲" {
		t.Fatalf("siteCastTag = %q", tag)
	}
}

func TestDuoduoVodActorTag(t *testing.T) {
	drama := duoduoDramaFromRow(map[string]any{
		"vod_id": "123", "vod_name": "某劇", "vod_actor": "演員甲,演員乙,未知",
	})
	if !containsString(drama.Tags, "主演：演員甲/演員乙") {
		t.Fatalf("duoduo tags = %v, want 主演 tag from vod_actor", drama.Tags)
	}
	drama = duoduoDramaFromRow(map[string]any{
		"vod_id": "124", "vod_name": "某劇",
		"vod_actor": []any{"演員甲", "演員乙"},
	})
	if !containsString(drama.Tags, "主演：演員甲/演員乙") {
		t.Fatalf("duoduo list vod_actor tags = %v", drama.Tags)
	}
}

func TestIkanbotMetaCastTag(t *testing.T) {
	// Verified live 2026-12-22 shape: alias/year/area/導演/主演.
	tag := ikanbotSiteCastTag([]string{
		"Ray Gunn", "2026", "美国,加拿大",
		"布拉德·伯德/山姆·洛克威尔,斯嘉丽·约翰逊",
	})
	if tag != "主演：山姆·洛克威尔/斯嘉丽·约翰逊" {
		t.Fatalf("ikanbot cast tag = %q", tag)
	}
	for _, meta := range [][]string{
		{"2026", "美国"},
		{"a", "2026", "美国", "沒有斜線的一列"},
		{"a", "2026", "美国", "導演/只有一位"},
	} {
		if tag := ikanbotSiteCastTag(meta); tag != "" {
			t.Fatalf("ikanbot meta %v invented cast %q", meta, tag)
		}
	}
}

func TestGeneralNewSiteCastTag(t *testing.T) {
	// ppnix verified live 2026-12-22: product-excerpt 主演 links.
	ppnix := `<div class="product-excerpt">主演：<span>` +
		`<a href="/casts/James Stewart--.html">James Stewart</a> / ` +
		`<a href="/casts/Kim Novak--.html">Kim Novak</a></span></div>`
	if tag := generalNewSiteCastTag(sourcePPNix, ppnix); tag !=
		"主演：James Stewart/Kim Novak" {
		t.Fatalf("ppnix cast tag = %q", tag)
	}
}

func TestManifestSiteCastTag(t *testing.T) {
	// 可可/4K/小鴨 preset detail contract cast list.
	tag := manifestSiteCastTag(map[string]any{
		"cast": []any{
			map[string]any{"name": "演員甲"},
			map[string]any{"name": "某導演", "role": "导演"},
			map[string]any{"name": "演員乙", "role": "主演"},
			"演員丙",
		},
	})
	if tag != "主演：演員甲/演員乙/演員丙" {
		t.Fatalf("manifest cast tag = %q", tag)
	}
	if tag := manifestSiteCastTag(map[string]any{}); tag != "" {
		t.Fatalf("manifest empty cast tag = %q", tag)
	}
	// 努努影院 preset lists 导演 and 主演 in one cast array
	// ({name, role, actor}); only 主演 names reach the tag, so the
	// detail row falls back TMDB -> 豆瓣 -> 站方 like other 影視.
	nunuyy := manifestSiteCastTag(map[string]any{
		"cast": []any{
			map[string]any{"name": "努努導演", "role": "导演", "actor": "努努導演"},
			map[string]any{"name": "努努演員甲", "role": "主演", "actor": "努努演員甲"},
			map[string]any{"name": "努努演員乙", "role": "主演", "actor": "努努演員乙"},
		},
	})
	if nunuyy != "主演：努努演員甲/努努演員乙" {
		t.Fatalf("nunuyy cast tag = %q", nunuyy)
	}
}

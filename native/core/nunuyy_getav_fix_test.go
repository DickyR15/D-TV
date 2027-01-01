package core

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

// 努努影院電影版本線摺疊（Chen 2026-12-26 《諸神之戰3》詳情
// 顯示 2 集、只有一線可播）：HD中字／其他是版本不是集數，摺成
// 1 集正片，resolveMedia 合併兩 slug 的線路（其他 slug 回空
// video_plays 不得擋住可用線）。
func TestNunuyyMovieVersionsFoldToOneEpisode(t *testing.T) {
	runtime := goja.New()
	_, err := runtime.RunString(`
var module = { exports: {} };
var host = {
  source: "nunuyy",
  dramaId: function (sid) { return "nunuyy:" + sid; },
  chapterId: function (sid, slug) { return "nunuyy:" + sid + ":" + slug; },
  fetch: function (req) {
    var url = req.url;
    if (url.indexOf("/dianying/20308571.html") >= 0) {
      return { status: 200, body: '<h1 class="product-title">诸神之战3</h1>' +
        '<img src="/nnimg/20308571.jpg" class="thumb detail-img">' +
        '<li class="play-btn" ep_slug="hd"><a>HD中字</a></li>' +
        '<li class="play-btn" ep_slug="other"><a>其他</a></li>' };
    }
    if (url.indexOf("/dongman/200.html") >= 0) {
      return { status: 200, body: '<h1 class="product-title">猫的威尼斯奇旅 Gatto</h1>' +
        '<li class="play-btn" ep_slug="line1"><a>第1集</a></li>' +
        '<li class="play-btn" ep_slug="line2"><a>第2集</a></li>' +
        '<li class="play-btn" ep_slug="trailer"><a>預告片</a></li>' };
    }
    if (url.indexOf("/_gp/200/line1") >= 0) {
      return { status: 200, body: JSON.stringify({ video_plays: [
        { src_site: "a", play_data: "https://cdn.example.invalid/g.m3u8" }
      ] }) };
    }
    if (url.indexOf("/_gp/200/line2") >= 0) {
      return { status: 200, body: JSON.stringify({ video_plays: [] }) };
    }
    if (url.indexOf("/dianshiju/100.html") >= 0) {
      return { status: 200, body: '<h1 class="product-title">剧</h1>' +
        '<li class="play-btn" ep_slug="ep2"><a>第2集</a></li>' +
        '<li class="play-btn" ep_slug="ep1"><a>第1集</a></li>' };
    }
    if (url.indexOf("/_gp/20308571/hd") >= 0) {
      return { status: 200, body: JSON.stringify({ video_plays: [
        { src_site: "a", play_data: "https://cdn.example.invalid/a.m3u8" },
        { src_site: "b", play_data: "https://cdn.example.invalid/b.m3u8" }
      ] }) };
    }
    if (url.indexOf("/_gp/20308571/other") >= 0) {
      return { status: 200, body: JSON.stringify({ video_plays: [] }) };
    }
    return { status: 404, body: "not found" };
  }
};
`)
	if err != nil {
		t.Fatalf("host stub: %v", err)
	}
	if _, err := runtime.RunString(nunuyyPresetScript); err != nil {
		t.Fatalf("load nunuyy preset: %v", err)
	}
	detail, ok := goja.AssertFunction(runtime.Get("detail"))
	if !ok {
		t.Fatal("nunuyy detail missing")
	}
	reply, err := detail(goja.Undefined(), runtime.ToValue("dianying-20308571"))
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	exported := reply.Export().(map[string]any)
	chapters := exported["chapters"].([]any)
	if len(chapters) != 1 {
		t.Fatalf("movie chapters = %d, want 1 folded 正片", len(chapters))
	}
	chapter := chapters[0].(map[string]any)
	if chapter["title"] != "正片" {
		t.Fatalf("folded title = %v, want 正片", chapter["title"])
	}
	// Chen 2027-01-01: the empty 其他 line is deleted at
	// detail, not kept as a dead variant.
	variants, _ := chapter["playbackVariants"].([]any)
	if len(variants) != 0 {
		t.Fatalf("playbackVariants = %v, want empty line deleted", chapter["playbackVariants"])
	}
	drama := exported["drama"].(map[string]any)
	if drama["totalEpisode"] != int64(1) {
		t.Fatalf("totalEpisode = %v, want 1", drama["totalEpisode"])
	}
	candidates, _ := drama["coverCandidates"].([]any)
	if len(candidates) != 1 || !strings.Contains(candidates[0].(string), "/nnimg2/20308571.jpg") {
		t.Fatalf("coverCandidates = %v, want nnimg2 sibling", drama["coverCandidates"])
	}

	resolve, ok := goja.AssertFunction(runtime.Get("resolveMedia"))
	if !ok {
		t.Fatal("nunuyy resolveMedia missing")
	}
	media, err := resolve(goja.Undefined(), runtime.ToValue(map[string]any{
		"dramaId": "nunuyy:dianying-20308571",
		"chapter": map[string]any{
			"id":               chapter["id"],
			"pageUrl":          chapter["pageUrl"],
			"playbackVariants": variants,
		},
	}))
	if err != nil {
		t.Fatalf("resolveMedia: %v", err)
	}
	mediaMap := media.Export().(map[string]any)
	lines, _ := mediaMap["variants"].([]any)
	if len(lines) != 2 {
		t.Fatalf("merged variants = %d, want 2 lines from hd slug", len(lines))
	}

	// Numbered series episodes are never folded.
	seriesReply, err := detail(goja.Undefined(), runtime.ToValue("dianshiju-100"))
	if err != nil {
		t.Fatalf("series detail: %v", err)
	}
	seriesChapters := seriesReply.Export().(map[string]any)["chapters"].([]any)
	if len(seriesChapters) != 2 {
		t.Fatalf("series chapters = %d, want 2", len(seriesChapters))
	}

	// Chen 2027-01-01 《貓的威尼斯奇旅 Gatto》: 動漫共2集 but
	// line 2 has no playable data — the dead line is deleted
	// at detail for every work, not only folded movies; the
	// playable line stays alone.
	gattoReply, err := detail(goja.Undefined(), runtime.ToValue("dongman-200"))
	if err != nil {
		t.Fatalf("gatto detail: %v", err)
	}
	gatto := gattoReply.Export().(map[string]any)
	gattoChapters := gatto["chapters"].([]any)
	if len(gattoChapters) != 1 {
		t.Fatalf("gatto chapters = %d, want 1 playable line", len(gattoChapters))
	}
	if gatto["drama"].(map[string]any)["totalEpisode"] != int64(1) {
		t.Fatalf("gatto totalEpisode = %v, want 1", gatto["drama"])
	}
}

// 目錄卡集數補齊只認真實計數，未知維持 0 不捏造。
func TestNunuyyDramaEpisodeCountShapes(t *testing.T) {
	if got := nunuyyDramaEpisodeCount(Drama{}); got != 0 {
		t.Fatalf("unknown count = %d, want 0", got)
	}
	if got := nunuyyDramaEpisodeCount(Drama{TotalEpisode: float64(30)}); got != 30 {
		t.Fatalf("float count = %d, want 30", got)
	}
	if got := nunuyyDramaEpisodeCount(Drama{EpisodeCount: "24"}); got != 24 {
		t.Fatalf("string count = %d, want 24", got)
	}
}

// 努努佔位海報（150x214 近白灰）必須被拒，真海報（有色）放行。
func TestNunuyyPlaceholderPosterDetection(t *testing.T) {
	encode := func(fill func(x, y int) color.Color) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 150, 214))
		for y := 0; y < 214; y++ {
			for x := 0; x < 150; x++ {
				img.Set(x, y, fill(x, y))
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	placeholder := encode(func(x, y int) color.Color {
		return color.RGBA{242, 242, 242, 255}
	})
	if !nativeNunuyyPlaceholderPoster(placeholder) {
		t.Fatal("near-white gray thumb not detected as nunuyy placeholder")
	}
	real := encode(func(x, y int) color.Color {
		return color.RGBA{uint8(x), uint8(y), 128, 255}
	})
	if nativeNunuyyPlaceholderPoster(real) {
		t.Fatal("colorful poster misdetected as placeholder")
	}
}

// GetAV 外部 AVIF 縮圖的 JPG 形狀備援只改副檔名，不動其他位址。
func TestNativeCoverJPEGVariant(t *testing.T) {
	got := nativeCoverJPEGVariant("https://static.worldstatic.com/thumb/abc.avif?x=1")
	if got != "https://static.worldstatic.com/thumb/abc.jpg?x=1" {
		t.Fatalf("jpeg variant = %q", got)
	}
	if got := nativeCoverJPEGVariant("https://example.com/poster.jpg"); got != "" {
		t.Fatalf("non-avif variant = %q, want empty", got)
	}
	if got := nativeCoverJPEGVariant("https://example.com/avif"); got != "" {
		t.Fatalf("extensionless variant = %q, want empty", got)
	}
}

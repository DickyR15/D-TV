package core

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

// 站方白佔位圖全域形狀（Chen 2026-12-26）：努努影院三部作品仍白圖，
// 佔位偵測不能只靠單一來源或單一路徑。近白灰小海報在任何來源都
// 必須被拒，讓修復鏈/標題備援圖接手；真海報（有色、或小尺寸真
// 縮圖）必須放行。
func encodePlaceholderTestJPEG(t *testing.T, width, height int, fill func(x, y int) color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, fill(x, y))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSitePlaceholderPosterGlobalShape(t *testing.T) {
	// 努努影院佔位形狀：150x214 背景 242、圖示 224。
	placeholder := encodePlaceholderTestJPEG(t, 150, 214, func(x, y int) color.Color {
		if x > 50 && x < 100 && y > 80 && y < 140 {
			return color.RGBA{224, 224, 224, 255}
		}
		return color.RGBA{242, 242, 242, 255}
	})
	if !nativeSitePlaceholderPoster(placeholder) {
		t.Fatal("bright-gray placeholder not detected by the global shape")
	}
	if !nativeNunuyyPlaceholderPoster(placeholder) {
		t.Fatal("bright-gray placeholder not detected for nunuyy")
	}
	// 真海報（有色）放行。
	real := encodePlaceholderTestJPEG(t, 150, 214, func(x, y int) color.Color {
		return color.RGBA{uint8(x), uint8(y), 128, 255}
	})
	if nativeSitePlaceholderPoster(real) || nativeNunuyyPlaceholderPoster(real) {
		t.Fatal("colorful poster misdetected as placeholder")
	}
	// 白底但有明顯深色標題的真海報放行（亮灰比例不到 98%）。
	whiteArtwork := encodePlaceholderTestJPEG(t, 150, 214, func(x, y int) color.Color {
		if y > 60 && y < 150 {
			return color.RGBA{30, 30, 30, 255}
		}
		return color.RGBA{245, 245, 245, 255}
	})
	if nativeSitePlaceholderPoster(whiteArtwork) {
		t.Fatal("white artwork with dark title misdetected as placeholder")
	}
	// 小尺寸真縮圖（64px 以下）不落入形狀。
	tiny := encodePlaceholderTestJPEG(t, 16, 24, func(x, y int) color.Color {
		return color.RGBA{242, 242, 242, 255}
	})
	if nativeSitePlaceholderPoster(tiny) {
		t.Fatal("tiny real thumbnail misdetected as placeholder")
	}
}

// 努努影院小檔形狀備援：解不開的海報尺寸小 JPEG（<=2048B）視為
// 佔位；同尺寸可解碼的真圖、或較大的檔案不誤判。
func TestNunuyyPlaceholderTinyShapeFallback(t *testing.T) {
	// 兩色真圖壓縮後很小，落在小檔形狀範圍內但可解碼、非亮灰。
	real := encodePlaceholderTestJPEG(t, 150, 214, func(x, y int) color.Color {
		if x < 75 {
			return color.RGBA{180, 40, 40, 255}
		}
		return color.RGBA{40, 40, 180, 255}
	})
	if len(real) > 2048 {
		t.Fatalf("fixture too large for the tiny-shape branch: %d bytes", len(real))
	}
	if nativeNunuyyPlaceholderPoster(real) {
		t.Fatal("decodable small real poster misdetected by tiny-shape fallback")
	}
	// 損壞掃描資料：標頭可讀（尺寸在海報範圍）、本體解不開、檔案小。
	corrupt := append([]byte(nil), real...)
	sos := bytes.Index(corrupt, []byte{0xff, 0xda})
	if sos < 0 {
		t.Fatal("fixture has no SOS marker")
	}
	for index := sos + 14; index < len(corrupt); index++ {
		corrupt[index] = 0
	}
	if !nativeNunuyyPlaceholderPoster(corrupt) {
		t.Fatal("undecodable tiny poster-sized JPEG not treated as nunuyy placeholder")
	}
	// 同形狀但檔案超過 2048B：不靠小檔形狀誤判（像素檢查另行把關）。
	padded := append(append([]byte(nil), corrupt...), make([]byte, 4096)...)
	if nativeNunuyyPlaceholderPoster(padded) {
		t.Fatal("large undecodable file misdetected by tiny-shape fallback")
	}
}

// 快取淘汰全域化：舊版快取的白佔位圖在任何來源第一次讀取就淘汰，
// 真海報快取保留。
func TestCoverCachePlaceholderEvictionGlobal(t *testing.T) {
	dir := t.TempDir()
	placeholder := encodePlaceholderTestJPEG(t, 150, 214, func(x, y int) color.Color {
		return color.RGBA{242, 242, 242, 255}
	})
	real := encodePlaceholderTestJPEG(t, 150, 214, func(x, y int) color.Color {
		return color.RGBA{uint8(x), uint8(y), 128, 255}
	})
	placeholderPath := filepath.Join(dir, "placeholder.img")
	realPath := filepath.Join(dir, "real.img")
	if err := os.WriteFile(placeholderPath, placeholder, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(realPath, real, 0600); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{sourceNunuyy, sourceMaple, sourceDuoduo, "kkys"} {
		if nativeCoverCacheImageValid(source, "provider", placeholderPath) {
			t.Fatalf("%s cached placeholder must be evicted", source)
		}
		if !nativeCoverCacheImageValid(source, "provider", realPath) {
			t.Fatalf("%s cached real poster must stay valid", source)
		}
	}
}

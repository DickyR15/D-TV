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

// 努努影院佔位圖的 WebP 形狀（2026-12-26 真站核實）：Accept
// 協商把同一張灰籃子佔位圖重編成 WebP（目錄 150x214/354B、
// 詳情 270x378/576B），Go 解不開 WebP、像素檢查與小 JPEG
// 形狀都漏掉，佔位圖被快取成真海報、修復鏈永遠不跑。海報
// 尺寸的小 WebP 必須被拒（含舊快取淘汰），大檔真 WebP 與
// 小尺寸真縮圖放行。
func nunuyyWebPFixture(width, height, totalBytes int) []byte {
	data := make([]byte, totalBytes)
	copy(data, "RIFF")
	copy(data[8:], "WEBPVP8 ")
	data[23], data[24], data[25] = 0x9d, 0x01, 0x2a
	data[26] = byte(width)
	data[27] = byte(width >> 8)
	data[28] = byte(height)
	data[29] = byte(height >> 8)
	return data
}

func TestNunuyyPlaceholderWebPShape(t *testing.T) {
	for _, fixture := range []struct{ width, height, size int }{
		{150, 214, 354}, // catalog thumb, live shape
		{270, 378, 576}, // detail poster, live shape
		{270, 378, 608},
	} {
		data := nunuyyWebPFixture(fixture.width, fixture.height, fixture.size)
		if !nativeNunuyyPlaceholderPoster(data) {
			t.Fatalf("webp placeholder %dx%d/%dB not detected",
				fixture.width, fixture.height, fixture.size)
		}
	}
	// 真 WebP 海報檔案遠大於佔位形狀，放行。
	if nativeNunuyyPlaceholderPoster(nunuyyWebPFixture(270, 378, 20954)) {
		t.Fatal("large real webp poster misdetected as placeholder")
	}
	// 小尺寸真縮圖（80px 以下）不落入形狀。
	if nativeNunuyyPlaceholderPoster(nunuyyWebPFixture(60, 84, 354)) {
		t.Fatal("tiny webp thumbnail misdetected as placeholder")
	}
	// 舊版快取的 WebP 佔位圖第一次讀取就淘汰，不當真圖顯示。
	dir := t.TempDir()
	path := filepath.Join(dir, "cached.img")
	if err := os.WriteFile(path, nunuyyWebPFixture(150, 214, 354), 0600); err != nil {
		t.Fatal(err)
	}
	if nativeCoverCacheImageValid(sourceNunuyy, "provider", path) {
		t.Fatal("cached nunuyy webp placeholder must be evicted")
	}
	if err := os.WriteFile(path, nunuyyWebPFixture(270, 378, 20954), 0600); err != nil {
		t.Fatal(err)
	}
	if !nativeCoverCacheImageValid(sourceNunuyy, "provider", path) {
		t.Fatal("cached nunuyy real webp poster must stay valid")
	}
}

// chaoliu 站方 logo（黑底白環、無色彩）以每部作品自己的
// 海報位址或舊快取 bytes 出現時，URL 檢查抓不到，必須靠
// 像素形狀拒絕（Chen 2027-01-01 200GANA-3418 等黑環卡）。
// 深色但有色彩/中間調的真海報必須放行。
func TestChaoliuLogoPosterShape(t *testing.T) {
	logo := encodePlaceholderTestJPEG(t, 300, 300, func(x, y int) color.Color {
		dx, dy := x-150, y-150
		if dx*dx+dy*dy > 80*80 && dx*dx+dy*dy < 110*110 {
			return color.RGBA{240, 240, 240, 255}
		}
		return color.RGBA{10, 10, 10, 255}
	})
	if !nativeChaoliuLogoPoster(logo) {
		t.Fatal("chaoliu black-ring logo not detected")
	}
	darkArtwork := encodePlaceholderTestJPEG(t, 300, 300, func(x, y int) color.Color {
		if y > 100 && y < 220 {
			return color.RGBA{120, 60, 40, 255}
		}
		return color.RGBA{15, 15, 20, 255}
	})
	if nativeChaoliuLogoPoster(darkArtwork) {
		t.Fatal("dark colourful poster misdetected as chaoliu logo")
	}
	// og:image-sized copy of the same logo (past the old
	// 800px cap) must still be caught.
	largeLogo := encodePlaceholderTestJPEG(t, 1200, 630, func(x, y int) color.Color {
		dx, dy := x-600, y-315
		if dx*dx+dy*dy > 160*160 && dx*dx+dy*dy < 220*220 {
			return color.RGBA{240, 240, 240, 255}
		}
		return color.RGBA{10, 10, 10, 255}
	})
	if !nativeChaoliuLogoPoster(largeLogo) {
		t.Fatal("large chaoliu black-ring logo not detected")
	}
}

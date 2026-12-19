package core

import (
	"fmt"
	"strings"
	"testing"
)

// adStripProgramme builds a programme block of count 6s segments.
func adStripProgramme(start, count int) string {
	var builder strings.Builder
	for i := 0; i < count; i++ {
		fmt.Fprintf(&builder, "#EXTINF:6.000,\nhttps://cdn.example.com/show/seg-%04d.ts\n", start+i)
	}
	return builder.String()
}

func adStripPlaylist(parts ...string) string {
	return "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:30\n" +
		strings.Join(parts, "") + "#EXT-X-ENDLIST\n"
}

const adStripBase = "https://cdn.example.com/show/index.m3u8"

// Sampled shape: repeated 17.6s blocks from a different host/directory
// inside a long programme (total removed well under 5%).
func TestStripHLSAdsRemovesRepeatedForeignBlocks(t *testing.T) {
	ad := "#EXT-X-DISCONTINUITY\n#EXTINF:17.600,\nhttps://ads.other.example.net/insert/a.ts\n#EXT-X-DISCONTINUITY\n"
	playlist := adStripPlaylist(
		adStripProgramme(0, 200), ad,
		adStripProgramme(200, 200), ad,
		adStripProgramme(400, 200),
	)
	got, blocks, seconds := stripHLSAds(playlist, adStripBase)
	if blocks != 2 || seconds < 35.1 || seconds > 35.3 {
		t.Fatalf("removed %d blocks / %.1fs, want 2 / 35.2", blocks, seconds)
	}
	if strings.Contains(got, "ads.other.example.net") {
		t.Fatalf("ad segments remain:\n%s", got)
	}
	if count := strings.Count(got, "#EXT-X-DISCONTINUITY\n"); count != 2 {
		t.Fatalf("kept %d discontinuities, want one seam per removed block", count)
	}
	if !strings.Contains(got, "seg-0599.ts") || !strings.HasSuffix(got, "#EXT-X-ENDLIST\n") {
		t.Fatalf("programme damaged:\n%s", got[len(got)-200:])
	}
}

// Same-host head/mid/tail inserts (sampled ~86s total): different
// directory plus anomalous segment duration provide the strong signals.
func TestStripHLSAdsRemovesSameHostInserts(t *testing.T) {
	head := "#EXTINF:30.000,\nhttps://cdn.example.com/promo/head.ts\n#EXT-X-DISCONTINUITY\n"
	mid := "#EXT-X-DISCONTINUITY\n#EXTINF:28.000,\nhttps://cdn.example.com/promo/mid.ts\n#EXT-X-DISCONTINUITY\n"
	tail := "#EXT-X-DISCONTINUITY\n#EXTINF:28.000,\nhttps://cdn.example.com/promo/tail.ts\n"
	playlist := adStripPlaylist(head, adStripProgramme(0, 300), mid, adStripProgramme(300, 300), tail)
	got, blocks, seconds := stripHLSAds(playlist, adStripBase)
	if blocks != 3 || seconds != 86 {
		t.Fatalf("removed %d blocks / %.1fs, want 3 / 86", blocks, seconds)
	}
	if strings.Contains(got, "/promo/") {
		t.Fatalf("insert segments remain:\n%s", got)
	}
	if strings.HasPrefix(strings.SplitN(got, "\n", 5)[3], "#EXT-X-DISCONTINUITY") {
		t.Fatalf("leading discontinuity left behind:\n%s", got[:200])
	}
}

// Dense discontinuities (one every ~15s, hundreds of them) are programme
// structure: nothing may be removed even if blocks look ad-like.
func TestStripHLSAdsKeepsDenseDiscontinuities(t *testing.T) {
	var builder strings.Builder
	for i := 0; i < 425; i++ {
		if i > 0 {
			builder.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&builder, "#EXTINF:15.000,\nhttps://ads.other.example.net/insert/%d.ts\n", i)
	}
	playlist := adStripPlaylist(builder.String())
	got, blocks, _ := stripHLSAds(playlist, adStripBase)
	if blocks != 0 || got != playlist {
		t.Fatalf("dense-discontinuity playlist modified: %d blocks removed", blocks)
	}
}

// AES-128 without an explicit IV derives the IV from the media sequence
// number, so removal would corrupt decryption: fail open.
func TestStripHLSAdsKeepsAES128WithoutIV(t *testing.T) {
	ad := "#EXT-X-DISCONTINUITY\n#EXTINF:17.600,\nhttps://ads.other.example.net/insert/a.ts\n#EXT-X-DISCONTINUITY\n"
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:30\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n" +
		adStripProgramme(0, 200) + ad + adStripProgramme(200, 200) +
		"#EXT-X-ENDLIST\n"
	got, blocks, _ := stripHLSAds(playlist, adStripBase)
	if blocks != 0 || got != playlist {
		t.Fatalf("AES-128 without IV modified: %d blocks removed", blocks)
	}
}

// AES-128 with an explicit IV is safe to strip.
func TestStripHLSAdsRemovesWithAES128ExplicitIV(t *testing.T) {
	ad := "#EXT-X-DISCONTINUITY\n#EXTINF:17.600,\nhttps://ads.other.example.net/insert/a.ts\n#EXT-X-DISCONTINUITY\n"
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:30\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\",IV=0x00000000000000000000000000000001\n" +
		adStripProgramme(0, 200) + ad + adStripProgramme(200, 200) +
		"#EXT-X-ENDLIST\n"
	got, blocks, _ := stripHLSAds(playlist, adStripBase)
	if blocks != 1 || strings.Contains(got, "ads.other.example.net") {
		t.Fatalf("AES-128 with IV: removed %d blocks, want 1", blocks)
	}
	if !strings.Contains(got, "#EXT-X-KEY:") {
		t.Fatal("key tag lost")
	}
}

// Planned removal above 5% of total duration removes nothing at all.
func TestStripHLSAdsKeepsWhenRemovalExceedsFivePercent(t *testing.T) {
	ad := "#EXT-X-DISCONTINUITY\n#EXTINF:17.600,\nhttps://ads.other.example.net/insert/a.ts\n#EXT-X-DISCONTINUITY\n"
	// 100 programme segments = 600s; two 17.6s blocks = 35.2s of 635.2s
	// total, which is over the 5% cap.
	playlist := adStripPlaylist(adStripProgramme(0, 50), ad, adStripProgramme(50, 49), ad, adStripProgramme(99, 1))
	got, blocks, _ := stripHLSAds(playlist, adStripBase)
	if blocks != 0 || got != playlist {
		t.Fatalf("over-5%% removal modified playlist: %d blocks removed", blocks)
	}
}

// Live playlists (no ENDLIST) are never touched.
func TestStripHLSAdsKeepsLivePlaylist(t *testing.T) {
	ad := "#EXT-X-DISCONTINUITY\n#EXTINF:17.600,\nhttps://ads.other.example.net/insert/a.ts\n#EXT-X-DISCONTINUITY\n"
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:30\n#EXT-X-MEDIA-SEQUENCE:0\n" +
		adStripProgramme(0, 200) + ad + adStripProgramme(200, 200)
	got, blocks, _ := stripHLSAds(playlist, adStripBase)
	if blocks != 0 || got != playlist {
		t.Fatalf("live playlist modified: %d blocks removed", blocks)
	}
}

// A short same-host/same-directory block with programme-like segment
// durations (e.g. a recap or theme) has only the weak discontinuity
// signal and must be kept.
func TestStripHLSAdsKeepsShortProgrammeBlock(t *testing.T) {
	recap := "#EXT-X-DISCONTINUITY\n" + adStripProgramme(900, 5) + "#EXT-X-DISCONTINUITY\n"
	playlist := adStripPlaylist(adStripProgramme(0, 200), recap, adStripProgramme(200, 200))
	got, blocks, _ := stripHLSAds(playlist, adStripBase)
	if blocks != 0 || got != playlist {
		t.Fatalf("short programme block removed: %d blocks", blocks)
	}
}

// Blocks longer than 40s are never removed (whole pre-rolls untouched).
func TestStripHLSAdsKeepsLongBlock(t *testing.T) {
	ad := "#EXT-X-DISCONTINUITY\n#EXTINF:60.000,\nhttps://ads.other.example.net/insert/long.ts\n#EXT-X-DISCONTINUITY\n"
	playlist := adStripPlaylist(adStripProgramme(0, 400), ad, adStripProgramme(400, 400))
	got, blocks, _ := stripHLSAds(playlist, adStripBase)
	if blocks != 0 || got != playlist {
		t.Fatalf("long block removed: %d blocks", blocks)
	}
}

// The setting off means nativeRewrite passes the playlist through
// (segments are still proxied, ads included).
func TestNativeRewriteStripAdsSettingOff(t *testing.T) {
	ad := "#EXT-X-DISCONTINUITY\n#EXTINF:17.600,\nhttps://ads.other.example.net/insert/a.ts\n#EXT-X-DISCONTINUITY\n"
	playlist := adStripPlaylist(adStripProgramme(0, 200), ad, adStripProgramme(200, 200))
	for _, disabled := range []bool{false, true} {
		downloader := &Downloader{}
		downloader.stripAdsDisabled.Store(disabled)
		stream := &nativeStreamServer{address: "http://127.0.0.1:12345", downloader: downloader}
		session := &nativeStreamSession{origin: stream.address, assets: map[string]nativeStreamAsset{}}
		got, err := stream.nativeRewrite("session", session, playlist, adStripBase)
		if err != nil {
			t.Fatal(err)
		}
		segments := strings.Count(got, ".ts\n")
		want := 400
		if disabled {
			want = 401
		}
		if segments != want {
			t.Fatalf("disabled=%v: rewrote %d segments, want %d", disabled, segments, want)
		}
	}
}

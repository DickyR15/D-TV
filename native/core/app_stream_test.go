package core

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNativeSegmentImagePrefixOffset(t *testing.T) {
	payload := make([]byte, 61+188*4)
	copy(payload, []byte{0x89, 'P', 'N', 'G'})
	for i := 61; i < len(payload); i += 188 {
		payload[i] = 0x47
	}
	if got := nativeSegmentImagePrefixOffset(bufio.NewReader(bytes.NewReader(payload))); got != 61 {
		t.Fatalf("offset = %d, want 61", got)
	}
	clean := make([]byte, 188*4)
	for i := 0; i < len(clean); i += 188 {
		clean[i] = 0x47
	}
	if got := nativeSegmentImagePrefixOffset(bufio.NewReader(bytes.NewReader(clean))); got != 0 {
		t.Fatalf("clean TS offset = %d, want 0", got)
	}
}

// rou PNG-wrapped segments unwrap by PNG magic even when a mirror
// serves them as octet-stream from a non-.png path, and a player
// Range request still receives whole TS bytes, never partial PNG
// (Chen 2026-12-21 rou playback failure).
func TestNativeStreamUnwrapsPNGWrappedSegment(t *testing.T) {
	ts := make([]byte, 188*4)
	for i := 0; i < len(ts); i += 188 {
		ts[i] = 0x47
	}
	var png bytes.Buffer
	png.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	writeChunk := func(kind string, data []byte) {
		var header [4]byte
		binary.BigEndian.PutUint32(header[:], uint32(len(data)))
		png.Write(header[:])
		png.WriteString(kind)
		png.Write(data)
		png.Write([]byte{0, 0, 0, 0})
	}
	writeChunk("IHDR", make([]byte, 13))
	// Flag 0: uncompressed TS payload, as rou serves segments.
	writeChunk("roUd", append([]byte{0}, ts...))
	writeChunk("IEND", nil)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(png.Bytes())
	}))
	defer upstream.Close()
	engine, err := newNativeEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stream, err := newNativeStreamServer(engine.downloader)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.server.Close()
	playlist := "#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:8.0,\n" +
		upstream.URL + "/seg/C-000.png\n#EXT-X-ENDLIST\n"
	address, token := stream.nativeOpen(providerMedia{
		URL: "https://rou.example/api/hls/x", Playlist: playlist,
	})
	defer stream.nativeRelease(token)
	response, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	segment := ""
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, "http") {
			segment = line
		}
	}
	if segment == "" {
		t.Fatalf("no rewritten segment in playlist %q", body)
	}
	request, _ := http.NewRequest(http.MethodGet, segment, nil)
	request.Header.Set("Range", "bytes=0-99")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !bytes.Equal(got, ts) {
		t.Fatalf("segment status=%d bytes=%d sync=%v, want whole TS",
			response.StatusCode, len(got), len(got) > 0 && got[0] == 0x47)
	}
	if ct := response.Header.Get("Content-Type"); ct != "video/mp2t" {
		t.Fatalf("segment content type = %q", ct)
	}
}

package core

import (
	"bufio"
	"bytes"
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

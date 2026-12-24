package core

import (
	"strings"
	"testing"
)

func TestHeitaoPaywallGateError(t *testing.T) {
	_, err := heitaoReadPlayerConfig(`<div class="pw-gate" data-pw-quota-vip="1"></div>`)
	if err == nil || !strings.Contains(err.Error(), "會員專享") {
		t.Fatalf("expected VIP gate error, got %v", err)
	}
}

func TestExtraAdultFramesReturnsAllIframes(t *testing.T) {
	body := `<iframe src="https://supjav.blog/ads/x"></iframe><iframe src="https://playrandom.click/embed/1"></iframe>`
	frames := extraAdultFrames("https://supjav.blog/v/1", body, sourceSupJav)
	if len(frames) < 2 {
		t.Fatalf("expected multiple frames, got %v", frames)
	}
}

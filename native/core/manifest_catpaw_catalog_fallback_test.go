package core

import "testing"

func TestCatPawPublicCategoryFallback(t *testing.T) {
	for _, tt := range []struct {
		category string
		route string
		name string
		ok bool
	}{
		{"", "real-drama", "真人劇", true},
		{"short_play", "real-drama", "真人劇", true},
		{"comic_series", "comic-drama", "漫劇", true},
		{"ai_series", "ai-drama", "AI 劇", true},
		{"listen", "", "", false},
		{"novel", "", "", false},
		{"account", "", "", false},
		{"play", "", "", false},
		{"../../", "", "", false},
	} {
		route, name, ok := hongguoPublicCategoryFallback(tt.category)
		if route != tt.route || name != tt.name || ok != tt.ok {
			t.Fatalf("unexpected public category fallback: %q => %q %q %t", tt.category, route, name, ok)
		}
	}
}

package core

import (
	"fmt"
	"strings"
	"testing"
)

// XMOREX quantity-incomplete (Chen 2026-12-21): a page that
// parsed 11 of 12 cards ended paging under count-only hasMore.
// The site pagination decides; count is only the fallback.
func TestXMOREXHasMoreUsesPagination(t *testing.T) {
	body := `<a href="/videos/japanese?page=2">2</a><a href="/videos/japanese?page=37">37</a>`
	if !xmorexHasMore(body, 1, 11) {
		t.Fatal("11 cards with pagination to 37 must have more")
	}
	if xmorexHasMore(body, 37, 12) {
		t.Fatal("last pagination page must end")
	}
	if !xmorexHasMore("<div>no pager</div>", 1, 12) ||
		xmorexHasMore("<div>no pager</div>", 1, 11) {
		t.Fatal("no-pager fallback must be the 12-card rule")
	}
}

// XMOREX 無碼 posters repeated (Chen 2026-12-21, #2986): one
// cover identity primary on two distinct works is batch-
// rejected for every card (shared ad/sidebar artwork), each
// card promotes its next cover or stays empty for detail
// repair; the site tmb thumbnail outranks other images.
func TestXMOREXBindCoversRejectsSharedPoster(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 3; i++ {
		fmt.Fprintf(&body,
			`<div><a href="/video/%020x" title="作品%d">`+
				`<img src="https://img.xmorex.com/w_330/media/videos/tmb1/%d/default.jpg">`+
				`</a></div>`, i+1, i, 100+i)
	}
	// Card 2 also harvests card 1's poster first (chunk steal).
	steal := strings.Replace(body.String(),
		`tmb1/101/default.jpg`,
		`tmb1/100/default.jpg"><img src="https://img.xmorex.com/w_330/media/videos/tmb1/101/default.jpg`,
		1)
	items := parseNewSourceCards(sourceXMOREX, steal)
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	seen := map[string]bool{}
	for _, item := range items {
		cover, _ := item.Cover.(string)
		if cover != "" && seen[cover] {
			t.Fatalf("shared poster survived: %+v", items)
		}
		seen[cover] = true
	}
	if cover, _ := items[0].Cover.(string); cover != "" {
		t.Fatalf("batch-shared poster kept by first card: %q", cover)
	}
	if !strings.Contains(items[1].Cover.(string), "/101/") {
		t.Fatalf("card1 poster = %v, want its own /101/", items[1].Cover)
	}
}

// Card href shape variants (protocol-relative, uppercase hex,
// trailing slug) must not drop works from the catalog.
func TestXMOREXCardHrefVariants(t *testing.T) {
	body := `<a href="//tw.xmorex.com/video/0123456789ABCDEF0123/some-slug" title="甲">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb2/7/default.jpg"></a>` +
		`<a href="/video/aaaaaaaaaaaaaaaaaaaa.html" title="乙">` +
		`<img src="https://img.xmorex.com/w_330/media/videos/tmb2/8/default.jpg"></a>`
	items := parseNewSourceCards(sourceXMOREX, body)
	if len(items) != 2 || items[0].SourceID != "0123456789abcdef0123" {
		t.Fatalf("href variants dropped: %+v", items)
	}
}

// Site sort tabs live in 排序與篩選 with the verified o values;
// bogus sort values never reach the listing address.
func TestXMOREXSortFilter(t *testing.T) {
	groups := newSourceFilterGroups(sourceXMOREX, "recent")
	if len(groups) == 0 || groups[0].ID != "sort" {
		t.Fatalf("sort group missing: %+v", groups)
	}
	want := []string{"最近更新", "正在觀看", "最多觀看", "最受歡迎", "最長"}
	for i, name := range want {
		if groups[0].Options[i].Name != name {
			t.Fatalf("sort option[%d] = %+v", i, groups[0].Options[i])
		}
	}
	if xmorexSortSelection(map[string]string{"sort": "mv"}) != "mv" ||
		xmorexSortSelection(map[string]string{"sort": "../etc"}) != "" ||
		!validNewSourceFilters(sourceXMOREX, map[string]string{
			"sort": "lg", "uncensored-sub": "fc2", "amateur-sub": "siro",
		}) {
		t.Fatal("xmorex sort selection/validation wrong")
	}
}

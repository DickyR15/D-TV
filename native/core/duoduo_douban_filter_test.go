package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDuoduoFilterGroupsAndValidation(t *testing.T) {
	groups := duoduoFilterGroups()
	if len(groups) != 3 {
		t.Fatalf("groups=%d", len(groups))
	}
	ids := []string{groups[0].ID, groups[1].ID, groups[2].ID}
	if strings.Join(ids, ",") != "class,area,year" {
		t.Fatalf("ids=%v", ids)
	}
	for _, group := range groups {
		if len(group.Options) < 2 || group.Options[0].ID != "" {
			t.Fatalf("group %s options=%v", group.ID, group.Options)
		}
	}
	if !validDuoduoFilters(map[string]string{"year": "2024", "area": "韩国", "class": "动作"}) {
		t.Fatal("valid filters rejected")
	}
	for _, bad := range []map[string]string{
		{"lang": "韩语"},
		{"year": "20x4"},
		{"year": "1800"},
		{"area": "火星"},
		{"class": "不存在的類型"},
	} {
		if validDuoduoFilters(bad) {
			t.Fatalf("invalid filters accepted: %v", bad)
		}
	}
}

func TestDoubanAvatarAllowlist(t *testing.T) {
	if got := doubanAvatarURL("https://img3.doubanio.com/view/celebrity/m/public/p1.jpg"); got == "" {
		t.Fatal("douban avatar rejected")
	}
	for _, bad := range []string{
		"http://img3.doubanio.com/view/celebrity/m/public/p1.jpg",
		"https://evil.example/view/celebrity/m/public/p1.jpg",
		"https://img3.doubanio.com/other/p1.jpg",
		"",
	} {
		if got := doubanAvatarURL(bad); got != "" {
			t.Fatalf("bad avatar accepted: %s -> %s", bad, got)
		}
	}
}

func TestDoubanCastFallbackParse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/j/subject_suggest"):
			_, _ = w.Write([]byte(`[{"title":"凡人修仙传","year":"2025","id":"35861087"},{"title":"凡人修仙传 年番4","year":"2026","id":"37457082"}]`))
		case strings.HasSuffix(r.URL.Path, "/celebrities"):
			_, _ = w.Write([]byte(`{"actors":[{"name":"杨洋","character":"饰 韩立","avatar":{"large":"https://img3.doubanio.com/view/personage/m/public/a.jpg"}},{"name":"金晨","character":"","avatar":{"large":""}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	// Point the fixed hosts at the fake by swapping the transport.
	client := &http.Client{Transport: rewriteTransport{base: server.URL}}
	items := doubanLookupCast(context.Background(), client,
		nativeDrama{Source: sourceKKYS, Title: "凡人修仙傳"},
		"凡人修仙传", "2025")
	if len(items) != 2 || items[0].Name != "杨洋" || items[0].Character != "韩立" ||
		items[0].ProfileURL == "" || items[1].ProfileURL != "" {
		t.Fatalf("items=%+v", items)
	}
}

type rewriteTransport struct{ base string }

func (t rewriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.URL.Scheme = "http"
	clone.URL.Host = strings.TrimPrefix(t.base, "http://")
	return http.DefaultTransport.RoundTrip(clone)
}

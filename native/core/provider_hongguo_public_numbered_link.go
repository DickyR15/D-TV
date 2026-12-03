package core

import (
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Treat a website identifier as an opaque label, never decode, translate,
// generate, or use it to expand access beyond a visibly linked public episode.
func hongguoPublicOpaqueID(value string) bool {
	if len(value) != 30 || !strings.HasPrefix(value, "v1_") {
		return false
	}
	for _, ch := range value[3:] {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}

func hongguoPublicNumberedLink(body, series string, number int) (string, string, bool) {
	if number < 1 || hongguoExactID(series) == "" {
		return "", "", false
	}
	page := routerLoaderMap(parseRouterData(body), "detail_page", "detail_")
	success, _ := page["isSuccess"].(bool)
	detail, _ := page["seriesDetail"].(map[string]any)
	if !success || hongguoExactID(detail["series_id"]) != series {
		return "", "", false
	}
	total, totalOK := hongguoPublicWebCount(detail["episode_cnt"])
	public, publicOK := hongguoPublicWebCount(detail["accessible_episode_cnt"])
	vids := anyList(detail["vid_list"])
	if !totalOK || !publicOK || total < 1 || public > total || number > public ||
		(len(vids) != total && len(vids) != public) || number > len(vids) || len(vids) > 10000 {
		return "", "", false
	}
	// The listed identifiers must be unique. Only opaque IDs in the
	// explicitly public list are eligible for this separate route.
	seen := make(map[string]bool, len(vids))
	for _, raw := range vids {
		id, ok := raw.(string)
		if !ok || !hongguoPublicOpaqueID(id) || seen[id] {
			return "", "", false
		}
		seen[id] = true
	}
	identity := vids[number-1].(string)
	// Require the exact visibly numbered link, not a constructed opaque
	// player URL or an ordinal guess. Episode one may use the series route.
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return "", "", false
	}
	prefix := "/player/" + series
	wanted := prefix + "/" + identity
	label := strconv.Itoa(number)
	path := ""
	ambiguous := false
	var nodeText func(*html.Node) string
	nodeText = func(n *html.Node) string {
		if n.Type == html.TextNode {
			return n.Data
		}
		var out strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			out.WriteString(nodeText(c))
		}
		return out.String()
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" && strings.TrimSpace(nodeText(n)) == label {
			for _, attr := range n.Attr {
				if attr.Key != "href" {
					continue
				}
				u, err := url.Parse(attr.Val)
				if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" {
					continue
				}
				if u.IsAbs() {
					if u.Scheme != "https" || u.Host != "hongguoduanju.com" {
						continue
					}
				} else if u.Host != "" || !strings.HasPrefix(attr.Val, "/player/") {
					continue
				}
				if u.Path != wanted && !(number == 1 && u.Path == prefix) {
					continue
				}
				if path != "" && path != u.Path {
					ambiguous = true
				}
				path = u.Path
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return path, identity, path != "" && !ambiguous
}

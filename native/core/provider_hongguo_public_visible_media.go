package core

import (
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Called only after the public detail scope and the player page's exact
// series/episode identity were independently confirmed. The visible anchor
// is an explicit public offering, not an inferred or generated CDN address.
// Reject other links and any explicit protected/preview player metadata.
func hongguoPublicVisibleMedia(body string, page map[string]any, videoID string) (providerMedia, bool) {
	if !hongguoPublicOpaqueID(videoID) {
		return providerMedia{}, false
	}
	for _, key := range []string{"spade_a", "encrypt_info", "drm", "license_url", "decryptionKey", "cenc", "preview", "is_preview"} {
		if _, exists := page[key]; exists {
			return providerMedia{}, false
		}
	}
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return providerMedia{}, false
	}
	var label func(*html.Node) string
	label = func(n *html.Node) string {
		if n.Type == html.TextNode {
			return n.Data
		}
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			b.WriteString(label(c))
		}
		return b.String()
	}
	var selected providerMedia
	ambiguous := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			text := strings.TrimSpace(label(n))
			if text == "打开视频" || text == "打開影片" {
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
					} else if u.Host != "" || !strings.HasPrefix(attr.Val, "/video/public/") {
						continue
					}
					prefix := "/video/public/" + videoID + "/"
					if !strings.HasPrefix(u.Path, prefix) {
						continue
					}
					filename := strings.TrimPrefix(u.Path, prefix)
					quality := 0
					switch filename {
					case "360p.mp4", "480p.mp4", "540p.mp4", "720p.mp4", "1080p.mp4", "2160p.mp4":
						quality, _ = strconv.Atoi(strings.TrimSuffix(filename, "p.mp4"))
					default:
						continue
					}
					address := u.String()
					if !u.IsAbs() {
						address = hongguoBaseURL + address
					}
					if !isProviderHTTPMediaURL(address) {
						continue
					}
					if selected.URL != "" && selected.URL != address {
						ambiguous = true
					}
					selected = providerMedia{URL: address, Referer: hongguoBaseURL + "/", Quality: quality}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	if ambiguous || selected.URL == "" {
		return providerMedia{}, false
	}
	return selected, true
}

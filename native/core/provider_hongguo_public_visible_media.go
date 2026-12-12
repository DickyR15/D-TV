package core

import (
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Called only after the public detail scope and the player page's exact
// series/episode identity were independently confirmed. Accept the literal
// source of an official public HTML video or explicitly labeled anchor.
// Never synthesize a URL or substitute an episode or a protected stream.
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
	add := func(raw string) bool {
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" {
			return false
		}
		if u.IsAbs() {
			if u.Scheme != "https" || u.Host != "hongguoduanju.com" {
				return false
			}
		} else if u.Host != "" || !strings.HasPrefix(raw, "/video/public/") {
			return false
		}
		prefix := "/video/public/" + videoID + "/"
		if !strings.HasPrefix(u.Path, prefix) {
			return false
		}
		filename := strings.TrimPrefix(u.Path, prefix)
		quality := 0
		switch filename {
		case "360p.mp4", "480p.mp4", "540p.mp4", "720p.mp4", "1080p.mp4", "2160p.mp4":
			quality, _ = strconv.Atoi(strings.TrimSuffix(filename, "p.mp4"))
		default:
			return false
		}
		address := u.String()
		if !u.IsAbs() {
			address = hongguoBaseURL + address
		}
		if !isProviderHTTPMediaURL(address) {
			return false
		}
		if selected.URL != "" && selected.URL != address {
			ambiguous = true
		}
		// A literal same-origin public MP4 uses the standard website HTTP client.
		// Preserve the unverified full-episode marker through native playback.
		selected = providerMedia{URL: address, Referer: hongguoBaseURL + "/", Quality: quality, StandardHTTP: true, fullEpisodeUnverified: true}
		return true
	}
	videoCount := 0
	blocked := false
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, insideVideo bool) {
		if n.Type == html.ElementNode {
			isVideo := n.Data == "video"
			isSource := n.Data == "source" && insideVideo
			if isVideo {
				videoCount++
			}
			if isVideo || isSource {
				for _, attr := range n.Attr {
					switch strings.ToLower(attr.Key) {
					case "data-preview", "data-drm", "data-encrypted", "data-license", "data-key", "data-src", "hidden":
						blocked = true
					case "src":
						if strings.TrimSpace(attr.Val) != "" && !add(attr.Val) {
							blocked = true
						}
					}
				}
			}
			if n.Data == "a" {
				text := strings.TrimSpace(label(n))
				if text == "打开视频" || text == "打開影片" {
					for _, attr := range n.Attr {
						if attr.Key == "href" {
							add(attr.Val)
						}
					}
				}
			}
			insideVideo = insideVideo || isVideo
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, insideVideo)
		}
	}
	walk(root, false)
	if blocked || videoCount > 1 || ambiguous || selected.URL == "" {
		return providerMedia{}, false
	}
	return selected, true
}

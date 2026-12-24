package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var huangguoLinkTag = regexp.MustCompile(`(?is)<link\b[^>]*>`)

func parseHongguoSortDetail(body, id string) (Drama, error) {
	row := nestedMap(routerLoaderMap(parseRouterData(body), "detail_page", "detail_"), "seriesDetail")
	if mapString(row, "series_id", "series_id_str") != id || mapString(row, "series_name", "series_title") == "" {
		return Drama{}, errors.New("红果网页详情与请求剧集不符")
	}
	patch := hongguoDramaFromAny(row, "")
	patch.Title = mapString(row, "series_name", "series_title")
	patch.Name = patch.Title
	patch.OnlineDate = providerTimestampDate(mapString(row, "first_visible_time"))
	if cover := hongguoCoverAddress(mapString(row, "series_cover", "cover")); cover != "" {
		patch.Cover, patch.CoverURL = cover, cover
	}
	return patch, nil
}

func parseHuangguoSortDetail(body, pageURL string, patch Drama) (Drama, error) {
	type entry struct {
		Type      string `json:"@type"`
		ID        string `json:"@id"`
		URL       string `json:"url"`
		Name      string `json:"name"`
		Published string `json:"datePublished"`
		Uploaded  string `json:"uploadDate"`
		Image     any    `json:"image"`
		Thumbnail any    `json:"thumbnailUrl"`
	}
	expected, _ := url.Parse(pageURL)
	// Identity binding: the page must name the requested work.
	// 黃果 AI serves one id under both /detail/<id> and
	// /video/<id> (redirect), so those two spellings bind to
	// the same work; 黃果影片 series/<id> and video/<id> are
	// different works and never equate.
	sameWork := func(actual *url.URL) bool {
		if actual == nil {
			return false
		}
		if strings.TrimRight(actual.Path, "/") == strings.TrimRight(expected.Path, "/") {
			return true
		}
		if patch.Source != sourceHuangguoAI {
			return false
		}
		kindID := func(path string) (string, string) {
			parts := strings.Split(strings.Trim(path, "/"), "/")
			if len(parts) >= 2 {
				return parts[len(parts)-2], parts[len(parts)-1]
			}
			return "", ""
		}
		actualKind, actualID := kindID(actual.Path)
		expectedKind, expectedID := kindID(expected.Path)
		aiKind := func(kind string) bool { return kind == "detail" || kind == "video" }
		return aiKind(actualKind) && aiKind(expectedKind) && actualID != "" && actualID == expectedID
	}
	matched := false
	for _, block := range rankingJSONLD.FindAllStringSubmatch(body, -1) {
		var graph struct {
			Graph []entry `json:"@graph"`
			entry
		}
		if json.Unmarshal([]byte(block[1]), &graph) != nil {
			continue
		}
		for _, row := range append(graph.Graph, graph.entry) {
			if row.Type != "WebPage" && row.Type != "VideoObject" && row.Type != "TVSeries" && row.Type != "Movie" {
				continue
			}
			actual, err := url.Parse(firstNonEmpty(row.URL, row.ID))
			if err != nil || actual.Host != "" && !strings.EqualFold(actual.Host, expected.Host) && providerSourceForURL(actual.String()) != patch.Source || !sameWork(actual) || row.Name == "" || patch.Source == sourceHuangguoAI && huangguoTitleNeedsRepair(row.Name, patch.SourceID) {
				continue
			}
			matched = true
			patch.Title = row.Name
			posterAddresses := append(
				providerCoverAddresses(row.Image, pageURL),
				providerCoverAddresses(row.Thumbnail, pageURL)...,
			)
			posterAddresses = nativeUniqueCoverAddresses(posterAddresses...)
			if len(posterAddresses) > 0 {
				// Cover is intentionally an any value because provider APIs may
				// return a URL string, a nested image object, or a list. Resolve
				// the existing value before replacing it so every valid prior
				// poster remains a string fallback candidate.
				previousCovers := providerCoverAddresses(patch.Cover, pageURL)
				primaryCover := posterAddresses[0]
				patch.Cover, patch.CoverURL = primaryCover, primaryCover
				candidates := nativeCoverBackupAddresses(posterAddresses)
				candidates = append(candidates, patch.CoverCandidates...)
				for _, previousCover := range previousCovers {
					if previousCover != "" && previousCover != primaryCover {
						candidates = append(candidates, previousCover)
					}
				}
				patch.CoverCandidates = nativeUniqueCoverAddresses(candidates...)
			}
			if date := providerReleaseDate(firstNonEmpty(row.Uploaded, row.Published)); date != "" && (patch.OnlineDate == "" || row.Type == "VideoObject") {
				patch.OnlineDate = date
			}
		}
	}
	if !matched {
		// 黃果影片 pages may carry no JSON-LD (audit
		// 2026-12-24, site walled from the build network):
		// bind og:image/og:title by the canonical link naming
		// this exact work instead. A canonical naming another
		// work binds nothing.
		canonical := ""
		for _, tag := range huangguoLinkTag.FindAllString(body, -1) {
			if strings.EqualFold(extractAttr(tag, "rel"), "canonical") {
				canonical = extractAttr(tag, "href")
				break
			}
		}
		actual, err := url.Parse(canonical)
		if canonical == "" || err != nil ||
			actual.Host != "" && !strings.EqualFold(actual.Host, expected.Host) && providerSourceForURL(actual.String()) != patch.Source ||
			!sameWork(actual) {
		return patch, fmt.Errorf("黃果詳情未提供要求劇集的中繼資料")
	}
		for _, tag := range coverMetaTag.FindAllString(body, -1) {
			switch strings.ToLower(extractAttr(tag, "property", "name")) {
			case "og:image":
				if address := providerCoverAddress(extractAttr(tag, "content"), pageURL); address != "" && nativeNormalize(patch).Cover == "" {
					patch.Cover, patch.CoverURL = address, address
				}
			case "og:title":
				if title := strings.TrimSpace(extractAttr(tag, "content")); title != "" &&
					(patch.Title == "" || patch.Title == "短剧") &&
					!(patch.Source == sourceHuangguoAI && huangguoTitleNeedsRepair(title, patch.SourceID)) {
					patch.Title, patch.Name = title, title
				}
			}
		}
		if nativeNormalize(patch).Cover == "" && patch.Title == "" {
			return patch, fmt.Errorf("黃果詳情未提供要求劇集的中繼資料")
		}
	}
	if nativeNormalize(patch).Cover == "" {
		for _, tag := range coverMetaTag.FindAllString(body, -1) {
			if strings.ToLower(extractAttr(tag, "property", "name")) == "og:image" {
				if address := providerCoverAddress(extractAttr(tag, "content"), pageURL); address != "" {
					patch.Cover, patch.CoverURL = address, address
					break
				}
			}
		}
	}
	markup := huangguoNonContent.ReplaceAllString(body, "")
	metaBlock := huangguoClassBlock(markup, "hg-web-detail__meta")
	meta := cleanText(metaBlock)
	patch.Views = normalizeViews(firstMatchText(reViewsText, meta))
	if patch.OnlineDate == "" && strings.Contains(meta, "上线") {
		patch.OnlineDate = providerReleaseDate(firstMatchText(reDateText, meta))
	}
	if patch.Source == sourceHuangguoAI {
		episode := firstNonEmpty(extractAttr(metaBlock, "data-ep-base"), meta)
		if count := episodeIndex(episode, 0); count > 0 {
			patch.TotalEpisode, patch.EpisodeCount = count, count
		}
	}
	return patch, nil
}

func huangguoDetailMetadata(body, pageURL, source, sourceID string) Drama {
	drama := Drama{ID: providerDramaID(source, sourceID), Source: source, SourceID: sourceID,
		Title: firstNonEmpty(extractPageTitle(body), "短剧"), Desc: extractDescription(body), Tags: extractTags(body)}
	if patch, err := parseHuangguoSortDetail(body, pageURL, drama); err == nil {
		drama = patch
	}
	drama.Name, drama.Intro = drama.Title, drama.Desc
	meta := cleanText(huangguoClassBlock(huangguoNonContent.ReplaceAllString(body, ""), "hg-web-detail__meta"))
	drama.ReleaseStatus = releaseStatusFromRemark(meta)
	return drama
}

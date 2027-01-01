package core

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var providerDoubanSubjectPattern = regexp.MustCompile(`(?i)(?:douban\.com/(?:movie/)?subject/|/(?:douban|subject)/)(\d{6,12})(?:\.[a-z0-9]{2,5})?(?:[/?#]|$)`)

// providerCoverLooksLikePlaceholder rejects common CMS loading/default artwork
// so a 1x1 placeholder never outranks a real srcset or CSS poster candidate.
func providerCoverLooksLikePlaceholder(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	value := strings.ToLower(parsed.Path)
	for _, marker := range []string{
		"placeholder", "loading", "no-image", "no_image", "noimage",
		"default-cover", "default_cover", "no-cover", "no_cover",
		"nocover", "transparent", "spacer",
		// chaoliu age-gate artwork (/images/Eighteen_declaration_2023.png)
		// is served on detail routes and must never bind as a poster.
		"eighteen_declaration", "age-declaration", "age_declaration",
	} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	// Site-logo artwork (123AV /assets/123av/logo-square.png is the
	// detail og:image) is placeholder, never a poster. Match logo as
	// a path token so legit names like catalogo.jpg stay usable.
	for _, segment := range strings.FieldsFunc(value, func(r rune) bool {
		return r == '/' || r == '-' || r == '_' || r == '.'
	}) {
		if segment == "logo" || segment == "favicon" {
			return true
		}
	}
	// XMOREX's real poster file is literally named default.jpg
	// under a numeric thumbnail directory
	// (img.xmorex.com/w_330/media/videos/tmb6/{id}/default.jpg,
	// verified live 2026-12-21): the generic default.* rule
	// dropped every XMOREX cover at harvest time, so titles
	// loaded with no image at all (Chen 2026-12-21). A numeric
	// parent directory is a per-work thumbnail, never CMS
	// placeholder artwork.
	if regexp.MustCompile(`/tmb[0-9]*/[0-9]+/default\.(?:jpg|jpeg|png|webp)$`).MatchString(value) {
		return false
	}
	// MacCMS mytheme lazyload artwork （楓林網 detail img src=
	// /template/mytheme/statics/img/load.jpg, real poster in
	// data-original): template-static load* files are the
	// loading placeholder, never a poster. Scoped to template/
	// static paths so a real upload named load.jpg survives.
	if regexp.MustCompile(`/(?:template|statics?|assets?)/.*/(?:load|loading)(?:[_-][a-z0-9]+)?\.(?:jpg|jpeg|png|webp|gif)$`).MatchString(value) {
		return true
	}
	base := value
	if index := strings.LastIndex(base, "/"); index >= 0 {
		base = base[index+1:]
	}
	switch base {
	case "default.jpg", "default.jpeg", "default.png", "default.webp", "default.gif",
		"blank.gif", "blank.jpg", "blank.png", "blank.webp",
		"pixel.gif", "1x1.gif", "1x1.png", "no.jpg", "no.png",
		"1v.jpg", "1v.png": // chaoliu site logo (Chen 2027-01-01)
		return true
	default:
		return false
	}
}

func providerDoubanSubjectID(values ...string) string {
	for _, value := range values {
		for _, match := range providerDoubanSubjectPattern.FindAllStringSubmatch(value, -1) {
			if len(match) > 1 && validDoubanSubjectID(match[1]) {
				return match[1]
			}
		}
	}
	return ""
}

var (
	coverMetaTag        = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	coverStyleAttribute = regexp.MustCompile(`(?is)\bstyle\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	coverCSSImageURL    = regexp.MustCompile(`(?i)url\(\s*['"]?([^'")]+?)['"]?\s*\)`)
)

// providerHTMLStyle reads a complete style attribute even when CSS url() values
// use the opposite quote type inside the HTML attribute.
func providerHTMLStyle(tag string) string {
	match := coverStyleAttribute.FindStringSubmatch(tag)
	if len(match) < 3 {
		return ""
	}
	return firstNonEmpty(match[1], match[2])
}

func providerCSSImageAddresses(style, pageURL string) []string {
	var addresses []string
	for _, match := range coverCSSImageURL.FindAllStringSubmatch(style, 12) {
		if len(match) > 1 {
			raw := strings.Trim(strings.TrimSpace(match[1]), `"'`)
			addresses = append(addresses, providerCoverAddresses(raw, pageURL)...)
		}
	}
	return nativeUniqueCoverAddresses(addresses...)
}

func (d *Downloader) nativeCoverAddress(ctx context.Context, drama nativeDrama) (string, error) {
	addresses, err := d.nativeCoverAddresses(ctx, drama)
	if err != nil || len(addresses) == 0 {
		return "", err
	}
	return addresses[0], nil
}

// nativeCoverBackupAddresses returns fallback posters after the preferred image.
// An empty or single-item list is valid and must never panic.
func nativeCoverBackupAddresses(addresses []string) []string {
	if len(addresses) < 2 {
		return nil
	}
	return append([]string(nil), addresses[1:]...)
}

func nativeCoverAddressesFromDrama(drama Drama) []string {
	normalized := nativeNormalize(drama)
	addresses := append([]string{}, normalized.CoverCandidates...)
	if normalized.Cover != "" {
		addresses = append([]string{normalized.Cover}, addresses...)
	}
	// Logo/placeholder artwork (123AV detail og:image) must never be
	// offered as a poster candidate or saved as a repair result.
	filtered := addresses[:0]
	for _, address := range addresses {
		if !providerCoverLooksLikePlaceholder(address) {
			filtered = append(filtered, address)
		}
	}
	return nativeUniqueCoverAddresses(filtered...)
}

func nativeLegacyCoverAddresses(values ...any) []string {
	var addresses []string
	for _, value := range values {
		for _, raw := range nativeCoverValueStrings(value) {
			if address := legacyCoverURL(raw); address != "" {
				addresses = append(addresses, address)
			}
		}
	}
	return nativeUniqueCoverAddresses(addresses...)
}

// nativeCoverRecoveryMetadata loads provider-native artwork and IDs in one
// detail request. Catalog pages may omit Douban IDs even when the detail API
// exposes them, so fallback recovery must use the authoritative detail row.
func (d *Downloader) nativeCoverRecoveryMetadata(ctx context.Context, drama *nativeDrama) ([]string, string, error) {
	if drama == nil {
		return nil, "", errors.New("海報資料無效")
	}
	source, id, valid := splitProviderDramaID(drama.ID)
	if !valid {
		return nil, drama.DoubanID, errors.New("無效的劇集 ID")
	}

	// The external matcher needs the same authoritative title, work type,
	// release year and provider identifiers that are available on each source's
	// detail page. Earlier implementations merged details for only a subset of providers;
	// other sources discarded the detail row after extracting image URLs, which
	// caused otherwise searchable titles to be rejected as ambiguous or unknown.
	var fresh Drama
	var err error
	switch source {
	case sourceHongguo:
		if !hongguoNumericID.MatchString(id) {
			return nil, drama.DoubanID, errors.New("無效的紅果劇集 ID")
		}
		result, requestErr := d.hongguoAppRequest(
			ctx, http.MethodPost, "/novel/player/video_detail/v1/", nil,
			map[string]any{"series_id": id},
		)
		if requestErr != nil {
			return nil, drama.DoubanID, requestErr
		}
		row := nestedMap(result, "data", "video_data")
		if mapString(row, "series_id_str", "series_id") != id {
			return nil, drama.DoubanID, errors.New("紅果詳情與請求劇集不符")
		}
		fresh = hongguoDramaFromAny(row, "短劇")
	case sourceHuangju:
		fresh, _, err = d.fetchHuangjuDetail(ctx, id)
	case sourceYeguo:
		fresh, _, err = d.fetchYeguoDetail(ctx, id)
	case sourceJinguo:
		fresh, _, err = d.fetchJinguoDetail(ctx, id)
	case sourceDSD:
		fresh, _, err = d.fetchDSDDetail(ctx, id)
	case sourceHanxiaoquan:
		fresh, _, err = d.fetchHanxiaoquanDetail(ctx, id)
	case sourceChaoliu:
		fresh, _, err = d.fetchChaoliuDetail(ctx, id)
	case sourceIkanBot:
		// Cover repair needs only metadata/poster candidates; the
		// playback-lines request can fail independently of artwork.
		fresh, err = d.fetchIkanbotCoverDetail(ctx, id)
	case sourceMissAV:
		fresh, _, err = d.fetchAdultDetail(ctx, source, id)
	case sourcePPNix, sourceGimyAI, sourceMaple:
		fresh, _, err = d.fetchGeneralNewDetail(ctx, source, id)
	case sourceJable:
		fresh, _, err = d.fetchJableDetail(ctx, id)
	case sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceShise:
		fresh, _, err = d.fetchNewSourceDetail(ctx, source, id)
	case sourcePPP, sourceMadou:
		fresh, _, err = d.fetchExtraAdultDetail(ctx, source, id)
	case sourceHeitao:
		// Use the same exact-title stale-ID recovery as the detail/player path.
		// A retired Heitao catalogue ID should not block poster repair when
		// the official search contains one unique exact replacement record.
		lookupID := id
		if candidate := strings.TrimSpace(drama.SourceID); webProviderNumericID.MatchString(candidate) {
			lookupID = candidate
		}
		fresh, _, err = d.fetchHeitaoDetailWithFallback(ctx, id, lookupID, drama.Title)
	case sourceDuoduo:
		fresh, _, _, _, err = d.fetchDuoduoDetailRow(ctx, id)
	case sourceKKYS, sourceFourKVM, sourceXYKK, sourceNunuyy:
		// Manifest preset sources previously fell to the
		// default branch, which returned cover addresses only
		// and discarded the detail row: its cast/intro/year
		// hints never reached the external poster matcher, so
		// a 2030-labelled 努努影院 card could not corroborate
		// any fallback candidate (Chen 2026-12-26).
		fresh, _, err = d.fetchManifestDetail(ctx, source, id)
	case sourceCloudFront:
		if !rankingSourceID.MatchString(id) {
			return nil, drama.DoubanID, errors.New("無效的黃果劇集 ID")
		}
		var raw Drama
		err = d.fetchAPI(ctx, "/api/app/playlet/detail/"+url.PathEscape(id), nil, &raw)
		if err == nil {
			if raw.ID != "" && raw.ID != id && raw.ID != drama.ID {
				return nil, drama.DoubanID, errors.New("黃果詳情與請求劇集不符")
			}
			raw.ID, raw.Source, raw.SourceID = providerDramaID(source, id), source, id
			fresh = raw
		}
	case sourceHuangguoAI, sourceHuangguoVideo:
		// 黃果 AI detail lives at /video/<id>/ (verified
		// 2026-12-24); the old /detail/<id>/ repair route only
		// worked through a redirect whose JSON-LD identity
		// then mismatched the requested path.
		route := "/video/" + url.PathEscape(id) + "/"
		if source == sourceHuangguoAI && !rankingSourceID.MatchString(id) {
			return nil, drama.DoubanID, errors.New("無效的黃果劇集 ID")
		}
		if source == sourceHuangguoVideo {
			parts := strings.Split(id, "/")
			if len(parts) == 1 {
				parts = []string{"series", id}
			}
			if len(parts) != 2 || (parts[0] != "series" && parts[0] != "video") ||
				!rankingSourceID.MatchString(parts[1]) {
				return nil, drama.DoubanID, errors.New("無效的黃果劇集 ID")
			}
			route = "/" + parts[0] + "/" + url.PathEscape(parts[1])
		}
		pageURL := d.providerBaseURL(source) + route
		var body string
		body, err = d.fetchProviderText(ctx, pageURL, d.providerBaseURL(source)+"/")
		if err == nil {
			fresh, err = parseHuangguoSortDetail(
				body, pageURL,
				Drama{ID: drama.ID, Source: source, SourceID: id},
			)
		}
	default:
		addresses, fallbackErr := d.nativeCoverAddresses(ctx, *drama)
		return addresses, strings.TrimSpace(drama.DoubanID), fallbackErr
	}
	if err != nil {
		return nil, strings.TrimSpace(drama.DoubanID), err
	}
	if fresh.ID == "" {
		fresh.ID, fresh.Source, fresh.SourceID = providerDramaID(source, id), source, id
	}
	if normalized := nativeNormalize(fresh); normalized.ID != drama.ID {
		return nil, strings.TrimSpace(drama.DoubanID), errors.New("片源詳情與要求的劇集不符")
	}
	addresses := nativeMergeCoverRecoveryMetadata(drama, fresh)
	return addresses, strings.TrimSpace(drama.DoubanID), nil
}

// nativeMergeCoverRecoveryMetadata propagates matching hints from a provider
// detail row to the same drama used by the external poster matcher. Without
// this, its release year and detail-only identifiers are silently discarded.
func nativeMergeCoverRecoveryMetadata(drama *nativeDrama, fresh Drama) []string {
	if drama == nil {
		return nil
	}
	normalized := nativeNormalize(fresh)
	if (drama.Title == "" || drama.Title == "短劇") && normalized.Title != "" {
		drama.Title = normalized.Title
	}
	freshDoubanID := strings.TrimSpace(fresh.DoubanID)
	if !validDoubanSubjectID(freshDoubanID) {
		freshDoubanID = strings.TrimSpace(normalized.DoubanID)
	}
	if !validDoubanSubjectID(freshDoubanID) {
		var freshCoverValues []string
		for _, value := range []any{fresh.Cover, fresh.CoverURL, fresh.CoverURLSnake, fresh.Image, fresh.ImageURL, fresh.ImageURLSnake} {
			freshCoverValues = append(freshCoverValues, nativeCoverValueStrings(value)...)
		}
		freshDoubanID = providerDoubanSubjectID(freshCoverValues...)
	}
	if !validDoubanSubjectID(drama.DoubanID) && validDoubanSubjectID(freshDoubanID) {
		drama.DoubanID = freshDoubanID
	}
	freshYear := firstNonEmpty(strings.TrimSpace(fresh.OnlineDate), strings.TrimSpace(normalized.OnlineDate))
	if freshYear != "" {
		drama.OnlineDate = providerReleaseDate(freshYear)
		if drama.OnlineDate == "" {
			drama.OnlineDate = freshYear
		}
	}
	if (drama.Category == "" || drama.Category == "影视" || drama.Category == "影視") && normalized.Category != "" {
		drama.Category = normalized.Category
	}
	// Detail intro/cast are identity evidence for the external
	// and cross-source poster matchers; a catalog card rarely
	// carries either (its description is often just the remark,
	// e.g. 努努影院 "2030 · 大陆"), so a longer detail intro
	// replaces it.
	if intro := firstNonEmpty(fresh.Intro, normalized.Description); intro != "" &&
		len([]rune(intro)) > len([]rune(drama.Description)) {
		drama.Description = intro
	}
	if drama.OriginalTitle == "" && normalized.Title != "" &&
		normalized.Title != drama.Title {
		// Detail titles often append the original-language name
		// （諸神之戰3 Clash of the Titans 3); keep it as an alias
		// hint instead of overwriting the catalog title.
		drama.OriginalTitle = normalized.Title
	}
	seenTags := make(map[string]bool, len(drama.Tags)+len(normalized.Tags))
	for _, tag := range drama.Tags {
		seenTags[strings.ToLower(strings.TrimSpace(tag))] = true
	}
	for _, tag := range normalized.Tags {
		tag = strings.TrimSpace(tag)
		key := strings.ToLower(tag)
		if tag != "" && !seenTags[key] {
			drama.Tags = append(drama.Tags, tag)
			seenTags[key] = true
		}
	}
	// A successful detail refresh is newer than the catalogue's cached cover.
	// Prefer the provider's current artwork, but keep the previous URL as a
	// lower-priority candidate in case the refreshed image is temporarily down.
	freshAddresses := nativeCoverAddressesFromDrama(fresh)
	if len(freshAddresses) > 0 {
		previousCover := strings.TrimSpace(drama.Cover)
		drama.Cover = freshAddresses[0]
		candidates := append([]string{}, freshAddresses[1:]...)
		candidates = append(candidates, drama.CoverCandidates...)
		if previousCover != "" && previousCover != drama.Cover &&
			!providerCoverLooksLikePlaceholder(previousCover) {
			candidates = append(candidates, previousCover)
		}
		drama.CoverCandidates = nativeUniqueCoverAddresses(candidates...)
	} else if drama.Cover == "" || providerCoverLooksLikePlaceholder(drama.Cover) {
		// A cached logo placeholder yields to the detail poster (or
		// to empty, so repair continues) instead of sticking.
		if !providerCoverLooksLikePlaceholder(normalized.Cover) {
			drama.Cover = normalized.Cover
		} else if providerCoverLooksLikePlaceholder(drama.Cover) {
			drama.Cover = ""
		}
	}
	// Preserve alternate fields from the refreshed detail row even when the
	// primary cover is already populated by a higher-priority source field.
	drama.CoverCandidates = nativeUniqueCoverAddresses(append(
		drama.CoverCandidates, normalized.CoverCandidates...,
	)...)
	addresses := append([]string{}, drama.CoverCandidates...)
	if drama.Cover != "" {
		addresses = append([]string{drama.Cover}, addresses...)
	}
	filtered := addresses[:0]
	for _, address := range addresses {
		if !providerCoverLooksLikePlaceholder(address) {
			filtered = append(filtered, address)
		}
	}
	return nativeUniqueCoverAddresses(filtered...)
}

func (d *Downloader) nativeCoverAddresses(ctx context.Context, drama nativeDrama) ([]string, error) {
	source, id, valid := splitProviderDramaID(drama.ID)
	if !valid {
		return nil, errors.New("無效的劇集 ID")
	}
	switch source {
	case sourceHongguo:
		if !hongguoNumericID.MatchString(id) {
			return nil, errors.New("無效的紅果劇集 ID")
		}
		result, err := d.hongguoAppRequest(ctx, http.MethodPost, "/novel/player/video_detail/v1/", nil, map[string]any{"series_id": id})
		if err != nil {
			return nil, err
		}
		row := nestedMap(result, "data", "video_data")
		if mapString(row, "series_id_str", "series_id") != id {
			return nil, errors.New("紅果詳情與請求劇集不符")
		}
		address := hongguoCoverAddress(mapString(row, "series_cover", "cover"))
		return nativeUniqueCoverAddresses(address), nil
	case sourceHuangju:
		fresh, _, err := d.fetchHuangjuDetail(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceYeguo:
		fresh, _, err := d.fetchYeguoDetail(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceJinguo:
		fresh, _, err := d.fetchJinguoDetail(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceDSD:
		fresh, _, err := d.fetchDSDDetail(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceDuoduo:
		// Poster repair must not depend on finding a directly playable line.
		// A valid catalogue/detail poster should still be usable when the
		// aggregate playback service is unavailable or the title has no
		// supported direct media URL.
		fresh, _, _, _, err := d.fetchDuoduoDetailRow(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceHanxiaoquan:
		fresh, _, err := d.fetchHanxiaoquanDetail(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceKKYS, sourceFourKVM, sourceXYKK, sourceNunuyy:
		// Manifest preset sources: poster repair goes through the JS
		// module detail export (its coverAddress logic), not a native
		// adapter. Without this case a stale/empty catalogue cover had
		// no recovery path and the card stayed blank.
		fresh, _, err := d.fetchManifestDetail(ctx, source, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceIkanBot:
		fresh, err := d.fetchIkanbotCoverDetail(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceHeitao:
		lookupID := id
		if candidate := strings.TrimSpace(drama.SourceID); webProviderNumericID.MatchString(candidate) {
			lookupID = candidate
		}
		fresh, _, err := d.fetchHeitaoDetailWithFallback(ctx, id, lookupID, drama.Title)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceChaoliu:
		fresh, _, err := d.fetchChaoliuDetail(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceMissAV:
		fresh, _, err := d.fetchAdultDetail(ctx, source, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourcePPNix, sourceGimyAI, sourceMaple:
		fresh, _, err := d.fetchGeneralNewDetail(ctx, source, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceJable:
		fresh, _, err := d.fetchJableDetail(ctx, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceShise:
		fresh, _, err := d.fetchNewSourceDetail(ctx, source, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourcePPP, sourceMadou:
		fresh, _, err := d.fetchExtraAdultDetail(ctx, source, id)
		return nativeCoverAddressesFromDrama(fresh), err
	case sourceGetAV, source5lxtv, sourceJavrate, sourceHuaduys, sourceXO:
		// Human-verification WebView sources have no native
		// detail fetch (it would hit the same wall the WebView
		// session exists for); repair walks the card's own
		// harvested candidates instead of erroring
		// 「不支援補齊海報」, which left a rejected first poster
		// with no fallback at all (GetAV covers partial,
		// Chen 2026-12-21).
		addresses := nativeUniqueCoverAddresses(
			append([]string{drama.Cover}, drama.CoverCandidates...)...)
		filtered := addresses[:0]
		for _, address := range addresses {
			if !providerCoverLooksLikePlaceholder(address) {
				filtered = append(filtered, address)
			}
		}
		if len(filtered) == 0 {
			return nil, errors.New("詳情暫未提供海報網址")
		}
		return filtered, nil
	case sourceCloudFront:
		if !rankingSourceID.MatchString(id) {
			return nil, errors.New("無效的黃果劇集 ID")
		}
		var raw Drama
		if err := d.fetchAPI(ctx, "/api/app/playlet/detail/"+url.PathEscape(id), nil, &raw); err != nil {
			return nil, err
		}
		if raw.ID != "" && raw.ID != id && raw.ID != drama.ID {
			return nil, errors.New("黃果詳情與請求劇集不符")
		}
		addresses := nativeLegacyCoverAddresses(
			raw.Cover, raw.CoverURL, raw.CoverURLSnake,
			raw.Image, raw.ImageURL, raw.ImageURLSnake,
			raw.Img, raw.Pic, raw.Picture, raw.Poster, raw.Thumb, raw.Thumbnail,
		)
		if len(addresses) == 0 {
			return nil, errors.New("詳情暫未提供海報網址")
		}
		return addresses, nil
	case sourceHuangguoAI, sourceHuangguoVideo:
		// 黃果 AI detail lives at /video/<id>/ (verified
		// 2026-12-24); the old /detail/<id>/ repair route only
		// worked through a redirect whose JSON-LD identity
		// then mismatched the requested path.
		route := "/video/" + url.PathEscape(id) + "/"
		if source == sourceHuangguoAI && !rankingSourceID.MatchString(id) {
			return nil, errors.New("無效的黃果劇集 ID")
		}
		if source == sourceHuangguoVideo {
			parts := strings.Split(id, "/")
			if len(parts) == 1 {
				parts = []string{"series", id}
			}
			if len(parts) != 2 || (parts[0] != "series" && parts[0] != "video") || !rankingSourceID.MatchString(parts[1]) {
				return nil, errors.New("無效的黃果劇集 ID")
			}
			route = "/" + parts[0] + "/" + url.PathEscape(parts[1])
		}
		pageURL := d.providerBaseURL(source) + route
		body, err := d.fetchProviderText(ctx, pageURL, d.providerBaseURL(source)+"/")
		if err != nil {
			return nil, err
		}
		fresh, err := parseHuangguoSortDetail(body, pageURL, Drama{ID: drama.ID, Source: source, SourceID: id})
		return nativeCoverAddressesFromDrama(fresh), err
	}
	return nil, errors.New("此片源目前不支援補齊海報")
}

func providerCoverAddresses(value any, pageURL string) []string {
	var addresses []string
	var collect func(any, int)
	collect = func(item any, depth int) {
		if depth > 6 || len(addresses) >= 24 {
			return
		}
		switch typed := item.(type) {
		case []any:
			for _, child := range typed {
				collect(child, depth+1)
			}
		case []string:
			for _, child := range typed {
				collect(child, depth+1)
			}
		case map[string]any:
			for _, key := range []string{
				"url", "contentUrl", "thumbnailUrl", "thumbnail_url", "src",
				"series_cover", "img_y", "img_x", "img", "cover", "coverUrl", "cover_url", "coverHUrl", "cover_h_url",
				"coverImage", "cover_image", "image", "imageUrl", "image_url",
				"pic", "picture", "poster", "posterUrl", "poster_url", "thumb",
				"thumbnail", "large", "medium", "small", "original", "origin", "common", "grid",
			} {
				if child, ok := typed[key]; ok {
					collect(child, depth+1)
				}
			}
		case string:
			raw := strings.TrimSpace(typed)
			if raw == "" || len(raw) > 8192 {
				return
			}
			address, err := url.Parse(raw)
			if err != nil {
				return
			}
			if base, err := url.Parse(pageURL); err == nil && base.IsAbs() {
				address = base.ResolveReference(address)
			}
			if validNativeCoverURL(address) {
				addresses = append(addresses, address.String())
			}
		}
	}
	collect(value, 0)
	return nativeUniqueCoverAddresses(addresses...)
}

func providerCoverAddress(value any, pageURL string) string {
	addresses := providerCoverAddresses(value, pageURL)
	if len(addresses) == 0 {
		return ""
	}
	return addresses[0]
}

func hongguoCoverAddress(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 8192 {
			continue
		}
		if strings.HasPrefix(value, "//") {
			value = "https:" + value
		}
		parsed, err := url.Parse(value)
		if err == nil && validNativeCoverURL(parsed) {
			return value
		}
	}
	return ""
}

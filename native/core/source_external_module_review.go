package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"duanjuapp/native/jsworker"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var _ = jsworker.ApprovedDomainsFromContext

type externalModuleReview struct {
	digest             string
	requested          []string
	confirmed          bool
	requestedDomains   []string
	mediaAuthConfirmed bool
}

type verifiedPlaybackPlan struct {
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Title     string            `json:"title,omitempty"`
	Format    string            `json:"format,omitempty"`
	Quality   int               `json:"quality,omitempty"`
	Qualities []int             `json:"qualities,omitempty"`
	ExpiresAt int64             `json:"expiresAt,omitempty"`
	// DecryptionKey is the CENC content key for encrypted media. It only
	// ever travels inside the plan to the player demuxer, mirroring native
	// plans and THLRedGuo; never logged or displayed.
	DecryptionKey string `json:"decryptionKey,omitempty"`
}

var externalReviewDomainPattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func normalizeApprovedDomains(domains []string) ([]string, error) {
	if len(domains) == 0 || len(domains) > 16 {
		return nil, errors.New("外部模組核准網域數量無效")
	}
	seen := make(map[string]bool, len(domains))
	out := make([]string, 0, len(domains))
	for _, raw := range domains {
		domain := strings.ToLower(strings.TrimSpace(raw))
		domain = strings.TrimPrefix(domain, "*.")
		domain = strings.TrimSuffix(domain, ".")
		if len(domain) > 253 || !externalReviewDomainPattern.MatchString(domain) {
			return nil, errors.New("外部模組網域格式無效")
		}
		for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa", ".onion"} {
			if strings.HasSuffix(domain, suffix) {
				return nil, errors.New("外部模組網域格式無效")
			}
		}
		if !seen[domain] {
			seen[domain] = true
			out = append(out, domain)
		}
	}
	return out, nil
}

func (r externalModuleReview) validateScope() error {
	if !r.confirmed {
		if len(r.requestedDomains) != 0 || r.mediaAuthConfirmed {
			return errors.New("未確認的模組權限範圍無效")
		}
		return nil
	}
	if !r.mediaAuthConfirmed || len(r.requested) == 0 || len(r.requestedDomains) == 0 || len(r.requestedDomains) > 16 {
		return errors.New("外部模組審查資料不完整")
	}
	_, err := normalizeApprovedDomains(r.requestedDomains)
	return err
}

func (r externalModuleReview) validate() error {
	if len(r.digest) != 64 || strings.ToLower(r.digest) != r.digest {
		return errors.New("外部模組識別無效")
	}
	if _, err := hex.DecodeString(r.digest); err != nil {
		return errors.New("外部模組識別無效")
	}
	if len(r.requested) > 3 {
		return errors.New("外部模組權限申請無效")
	}
	seen := map[string]bool{}
	for _, capability := range r.requested {
		switch capability {
		case "network", "media", "playback":
		default:
			return errors.New("未知外部模組權限")
		}
		if seen[capability] {
			return errors.New("重複外部模組權限")
		}
		seen[capability] = true
	}
	return r.validateScope()
}

func readVerifiedExternalModule(root string, review externalModuleReview) (string, error) {
	if err := review.validate(); err != nil {
		return "", err
	}
	if !filepath.IsAbs(root) {
		return "", errors.New("外部模組資料目錄無效")
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", errors.New("外部模組資料目錄無效")
	}
	dir := root
	for _, part := range []string{"D TV", "modules", "external"} {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("外部模組目錄無效")
		}
	}
	path := filepath.Join(dir, review.digest+".js")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > jsworker.ScriptLimit {
		return "", errors.New("外部模組檔案無效")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errors.New("外部模組讀取失敗")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return "", errors.New("外部模組檔案已變更")
	}
	body, err := io.ReadAll(io.LimitReader(file, jsworker.ScriptLimit+1))
	if err != nil || len(body) == 0 || len(body) > jsworker.ScriptLimit || !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return "", errors.New("外部模組內容無效")
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != review.digest {
		return "", errors.New("外部模組 SHA-256 不符，已拒絕執行")
	}
	return string(body), nil
}

// verifiedPlaybackHeaderAllowlist is the complete set of media headers a
// module may contribute. Credential headers (Authorization, Cookie, ...)
// are never forwarded; the controlled fetch is not widened by playback.
var verifiedPlaybackHeaderAllowlist = map[string]string{
	"referer":         "Referer",
	"origin":          "Origin",
	"user-agent":      "User-Agent",
	"accept":          "Accept",
	"accept-language": "Accept-Language",
}

func verifiedPlanNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	default:
		return 0, false
	}
}

var verifiedDecryptionKeyPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func buildVerifiedPlaybackPlan(reply map[string]any, approvedDomains []string, allowDecryptionKey bool) (verifiedPlaybackPlan, error) {
	rawURL, _ := reply["url"].(string)
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return verifiedPlaybackPlan{}, errors.New("外部模組未回傳有效播放網址")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || strings.ToLower(parsed.Scheme) != "https" || parsed.Host == "" {
		return verifiedPlaybackPlan{}, errors.New("播放網址協定或主機無效")
	}
	if parsed.User != nil || parsed.Fragment != "" {
		return verifiedPlaybackPlan{}, errors.New("播放網址不得包含使用者資訊或片段")
	}
	if !jsworker.HostMatchesApprovedDomains(parsed.Hostname(), approvedDomains) {
		return verifiedPlaybackPlan{}, errors.New("播放網址主機不在管理員核准的網域清單內")
	}
	headers := map[string]string{}
	// Modules use either "header" (CatPaw play shape) or "headers".
	for _, key := range []string{"header", "headers"} {
		rawHeaders, ok := reply[key].(map[string]any)
		if !ok {
			continue
		}
		for name, rawValue := range rawHeaders {
			canonical, allowed := verifiedPlaybackHeaderAllowlist[strings.ToLower(strings.TrimSpace(name))]
			value, isString := rawValue.(string)
			value = strings.TrimSpace(value)
			if !allowed || !isString || value == "" || len(value) > 2048 ||
				strings.ContainsAny(value, "\r\n\x00") {
				continue
			}
			headers[canonical] = value
		}
	}
	quality := 0
	if number, ok := verifiedPlanNumber(reply["quality"]); ok &&
		number > 0 && number <= 10000 && number == float64(int(number)) {
		quality = int(number)
	}
	qualities := []int{}
	if rows, ok := reply["qualities"].([]any); ok {
		seen := map[int]bool{}
		for _, row := range rows {
			number, valid := verifiedPlanNumber(row)
			if !valid || number <= 0 || number > 10000 || number != float64(int(number)) {
				continue
			}
			if value := int(number); !seen[value] {
				seen[value] = true
				qualities = append(qualities, value)
			}
		}
		sort.Sort(sort.Reverse(sort.IntSlice(qualities)))
		if len(qualities) > 16 {
			qualities = qualities[:16]
		}
	}
	var expiresAt int64
	if number, ok := verifiedPlanNumber(reply["expiresAt"]); ok &&
		number > 0 && number < 4102444800000 && number == float64(int64(number)) {
		expiresAt = int64(number)
	}
	decryptionKey := ""
	if rawKey, present := reply["decryptionKey"]; present {
		key, isString := rawKey.(string)
		key = strings.ToLower(strings.TrimSpace(key))
		if !isString || (key != "" && !allowDecryptionKey) {
			return verifiedPlaybackPlan{}, errors.New("播放解密金鑰來源不受信任")
		}
		if key != "" && !verifiedDecryptionKeyPattern.MatchString(key) {
			return verifiedPlaybackPlan{}, errors.New("播放解密金鑰格式無效")
		}
		decryptionKey = key
	}
	title, _ := reply["title"].(string)
	format, _ := reply["format"].(string)
	return verifiedPlaybackPlan{
		URL:           parsed.String(),
		Headers:       headers,
		Title:         strings.TrimSpace(title),
		Format:        strings.TrimSpace(format),
		Quality:       quality,
		Qualities:     qualities,
		ExpiresAt:     expiresAt,
		DecryptionKey: decryptionKey,
	}, nil
}

func (engine *nativeEngine) previewVerifiedExternalModule(ctx context.Context, input nativeInput) (map[string]any, error) {
	switch input.CustomMethod {
	case "home", "homeVod", "category", "search", "detail":
	default:
		return nil, errors.New("僅支援離線外部模組預覽")
	}
	if input.CustomScript != "" || input.CustomHost != "" || input.CustomHTTP != "" || len(input.CustomPublicPages) != 0 {
		return nil, errors.New("外部模組預覽不接受額外執行能力")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	review := externalModuleReview{
		digest:             input.CustomModuleDigest,
		requested:          input.CustomRequestedCapabilities,
		confirmed:          input.CustomReviewConfirmed,
		requestedDomains:   input.CustomRequestedDomains,
		mediaAuthConfirmed: input.CustomMediaAuthConfirmed,
	}
	script, err := readVerifiedExternalModule(engine.directory, review)
	if err != nil {
		return nil, err
	}
	reply, err := invokeCustomSourceWorker(ctx, script, input.CustomMethod, input.CustomArgs, "", nil)
	if err != nil {
		return nil, err
	}
	reply["digest"] = review.digest
	reply["capabilityStatus"] = "review_only"
	reply["grantedCapabilities"] = []string{}
	return reply, nil
}

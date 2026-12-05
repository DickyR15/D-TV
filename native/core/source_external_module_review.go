package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"duanjuapp/native/jsworker"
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
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Title   string            `json:"title,omitempty"`
	Format  string            `json:"format,omitempty"`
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

func (r externalModuleReview) validateVerifiedExecution() error {
	if err := r.validate(); err != nil {
		return err
	}
	if !r.confirmed || !r.mediaAuthConfirmed {
		return errors.New("必須先確認網域清單與合法存取授權聲明")
	}
	if len(r.requestedDomains) == 0 {
		return errors.New("請至少提供一個核准網域")
	}
	return nil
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

func buildVerifiedPlaybackPlan(reply map[string]any, approvedDomains []string) (verifiedPlaybackPlan, error) {
	rawURL, _ := reply["url"].(string)
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return verifiedPlaybackPlan{}, errors.New("外部模組未回傳有效播放網址")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || strings.ToLower(parsed.Scheme) != "https" || parsed.Host == "" {
		return verifiedPlaybackPlan{}, errors.New("播放網址協定或主機無效")
	}
	if !jsworker.HostMatchesApprovedDomains(parsed.Hostname(), approvedDomains) {
		return verifiedPlaybackPlan{}, errors.New("播放網址主機不在管理員核准的網域清單內")
	}
	headers := map[string]string{}
	if rawHeaders, ok := reply["headers"].(map[string]any); ok {
		for k, v := range rawHeaders {
			key := strings.TrimSpace(k)
			val, _ := v.(string)
			val = strings.TrimSpace(val)
			if key != "" && val != "" && !strings.ContainsAny(val, "\r\n\x00") {
				headers[key] = val
			}
		}
	}
	title, _ := reply["title"].(string)
	format, _ := reply["format"].(string)
	return verifiedPlaybackPlan{
		URL:     parsed.String(),
		Headers: headers,
		Title:   strings.TrimSpace(title),
		Format:  strings.TrimSpace(format),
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

func (engine *nativeEngine) customSourceVerifiedExecute(ctx context.Context, input nativeInput) (map[string]any, error) {
	switch input.CustomMethod {
	case "home", "category", "detail", "search", "play", "danmaku":
	default:
		return nil, errors.New("不支援的外部模組執行方法")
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
	if err := review.validateVerifiedExecution(); err != nil {
		return nil, err
	}
	approvedDomains, err := normalizeApprovedDomains(review.requestedDomains)
	if err != nil {
		return nil, err
	}
	script, err := readVerifiedExternalModule(engine.directory, review)
	if err != nil {
		return nil, err
	}

	// 將已核准網域清單交由 Goja Runtime 掛載的受控 fetch 與 offline_web_random 執行
	execCtx := jsworker.WithApprovedDomains(ctx, approvedDomains)
	reply, err := invokeVerifiedExternalModuleWorker(execCtx, script, input.CustomMethod, input.CustomArgs, approvedDomains)
	if err != nil {
		return nil, err
	}
	if input.CustomMethod == "play" {
		plan, err := buildVerifiedPlaybackPlan(reply, approvedDomains)
		if err != nil {
			return nil, err
		}
		reply["playbackPlan"] = plan
	}
	reply["digest"] = review.digest
	reply["capabilityStatus"] = "verified_admin_grant"
	reply["grantedCapabilities"] = append([]string(nil), review.requested...)
	reply["approvedDomains"] = append([]string(nil), approvedDomains...)
	return reply, nil
}

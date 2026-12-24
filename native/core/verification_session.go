package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Human-verification sessions (generalized from the supjav prototype,
// feat/supjav-verification-prototype PR #62, cherry-picked --no-commit).
//
// The user personally completes the site's Cloudflare challenge inside the
// app WebView; Dart hands the resulting cookie header and the exact
// WebView user agent to the core, which stores them device-locally
// (0600, never logged, never in the repo) and injects them into provider
// requests for that source's allowlisted hosts only. Without a
// user-passed challenge there is no session and requests fail formally
// as before — nothing here bypasses the verification wall.
//
// Supported sites: supjav, jable, and the 2026-12-20 batch
// (GetAV, 5lxtv, javrate, huaduys, xo). All use the same Chen flow
// (2026-12-20): selecting the source opens in-app verification and the
// catalog auto-loads; selecting 全部站源 prompts for unverified sources;
// there is no settings entry. Catalog/search/detail/playback extraction
// primarily runs inside the WebView (TLS fingerprint); this stored
// session additionally serves native requests for allowlisted hosts.
type verificationSession struct {
	CookieHeader string    `json:"cookieHeader"`
	UserAgent    string    `json:"userAgent"`
	VerifiedAt   time.Time `json:"verifiedAt"`
}

// Cloudflare Challenge Passage defaults to roughly 30 minutes.
const verificationSessionTTL = 30 * time.Minute

type verificationSite struct {
	source   string
	name     string
	probeURL string
	// probeURLs, when set, are mirror probe addresses tried in
	// order on a transport/TLS failure (huaduys); the first
	// HTTP response of any status ends the rotation.
	probeURLs []string
	// domains are matched as exact host or any subdomain.
	domains []string
}

var verificationSites = []verificationSite{
	{
		source:   sourceSupJav,
		name:     "supjav",
		probeURL: "https://supjav.com/zh/",
		domains:  []string{"supjav.com", "supjav.blog", "supremejav.com"},
	},
	{
		source:   sourceJable,
		name:     jableSiteName,
		probeURL: jableBaseURL + "/",
		domains:  []string{"jable.tv"},
	},
	// 2026-12-20 batch: only the site's own domain is allowlisted;
	// catalog/detail/playback extraction runs in the WebView and
	// shapes are untested from the build network.
	{
		source:   sourceGetAV,
		name:     "GetAV",
		probeURL: getavBaseURL + "/zh-TW",
		domains:  []string{"getav.net"},
	},
	{
		source:   source5lxtv,
		name:     "5lxtv",
		probeURL: lxtvBaseURL + "/",
		domains:  []string{"5lxtv.com"},
	},
	{
		source:   sourceJavrate,
		name:     "javrate",
		probeURL: javrateBaseURL + "/",
		domains:  []string{"javrate.com"},
	},
	{
		source:   sourceHuaduys,
		name:     "huaduys",
		probeURL: huaduysBaseURL + "/",
		probeURLs: func() []string {
			urls := make([]string, len(huaduysBaseURLs))
			for i, base := range huaduysBaseURLs {
				urls[i] = base + "/"
			}
			return urls
		}(),
		domains: []string{"huaduys.org", "huaduys.vip", "huaduys.com"},
	},
	// General sources whose Dart registry entry routes
	// catalog/detail/playback through the WebView (ppnix;
	// gimyai since its catalog itself answered native
	// requests with HTTP 403 demanding browser verification,
	// Chen screenshot 2026-12-23). Without a native site
	// entry saveVerificationSession rejected their sessions
	// and cover downloads never carried them.
	{
		source:   sourcePPNix,
		name:     "ppnix",
		probeURL: ppnixBaseURL + "/tw/",
		domains:  []string{"ppnix.com"},
	},
	{
		source:   sourceGimyAI,
		name:     "gimyai劇迷",
		probeURL: gimyAIBaseURL + "/",
		domains:  []string{"gimyai.tw"},
	},
	{
		source:   sourceXO,
		name:     "xo",
		probeURL: xoBaseURL + "/",
		domains:  []string{"xojav.tv"},
	},
	// 黃果影片 (Chen 2026-12-24 screenshot): native detail
	// answered HTTP 403 demanding browser verification with
	// a 50-second retry. Its Dart registry entry routes
	// catalog/detail/playback through the WebView; without a
	// native site entry saveVerificationSession rejected its
	// session and cover downloads never carried it.
	{
		source:   sourceHuangguoVideo,
		name:     "黃果影片",
		probeURL: huangguoVideoBaseURL + "/videos",
		domains:  []string{"huangguo.video"},
	},
}

func verificationSiteFor(source string) (verificationSite, bool) {
	canonical := canonicalProviderSource(source)
	for _, site := range verificationSites {
		if site.source == canonical {
			return site, true
		}
	}
	return verificationSite{}, false
}

func (site verificationSite) hostAllowed(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	for _, domain := range site.domains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func verificationSessionPath(directory, source string) string {
	return filepath.Join(directory, "verification", source+".json")
}

func validVerificationCookieHeader(value string) bool {
	if len(value) == 0 || len(value) > 8192 ||
		strings.ContainsAny(value, "\r\n") {
		return false
	}
	// Not every verification-walled site is Cloudflare: huaduys
	// loads without a challenge and its poster host wants the
	// site's own session cookies, none of them cf_clearance.
	// Requiring cf_clearance rejected every harvested session
	// for those sources, so cover downloads always went out
	// bare (Chen 2026-12-21 blank posters). Any well-formed
	// name=value pair counts; the header is stored device-local
	// (0600) and injected only for allowlisted hosts.
	for _, part := range strings.Split(value, ";") {
		pair := strings.TrimSpace(part)
		name, cookieValue, found := strings.Cut(pair, "=")
		if found && strings.TrimSpace(name) != "" &&
			strings.TrimSpace(cookieValue) != "" {
			return true
		}
	}
	return false
}

func (e *nativeEngine) saveVerificationSession(source, cookieHeader, userAgent string) error {
	site, ok := verificationSiteFor(source)
	if !ok {
		return errors.New("人工驗證 session 不支援此片源")
	}
	cookieHeader = strings.TrimSpace(cookieHeader)
	userAgent = strings.TrimSpace(userAgent)
	if !validVerificationCookieHeader(cookieHeader) {
		return errors.New("驗證 cookie 格式無效，請重新完成驗證")
	}
	if userAgent == "" || len(userAgent) > 512 || strings.ContainsAny(userAgent, "\r\n") {
		return errors.New("驗證 user agent 格式無效")
	}
	session := verificationSession{
		CookieHeader: cookieHeader,
		UserAgent:    userAgent,
		VerifiedAt:   time.Now(),
	}
	body, err := json.Marshal(session)
	if err != nil {
		return err
	}
	path := verificationSessionPath(e.directory, site.source)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// WriteFile only applies the mode on create; chmod so a pre-existing
	// file with looser permissions is tightened back to 0600.
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func (e *nativeEngine) clearVerificationSession(source string) error {
	site, ok := verificationSiteFor(source)
	if !ok {
		return errors.New("人工驗證 session 不支援此片源")
	}
	err := os.Remove(verificationSessionPath(e.directory, site.source))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (e *nativeEngine) loadVerificationSession(source string) (verificationSession, bool) {
	return loadVerificationSessionFromDir(e.directory, source)
}

func loadVerificationSessionFromDir(directory, source string) (verificationSession, bool) {
	site, ok := verificationSiteFor(source)
	if !ok || directory == "" {
		return verificationSession{}, false
	}
	body, err := os.ReadFile(verificationSessionPath(directory, site.source))
	if err != nil {
		return verificationSession{}, false
	}
	var session verificationSession
	if json.Unmarshal(body, &session) != nil ||
		!validVerificationCookieHeader(session.CookieHeader) ||
		session.UserAgent == "" {
		return verificationSession{}, false
	}
	return session, true
}

func (session verificationSession) stale() bool {
	return time.Since(session.VerifiedAt) > verificationSessionTTL
}

// freshVerificationSession returns the stored session only while it is
// inside the Cloudflare passage window; a stale session is treated as
// absent so requests fail formally and the UI prompts re-verification.
func freshVerificationSession(directory, source string) (verificationSession, bool) {
	session, ok := loadVerificationSessionFromDir(directory, source)
	if !ok || session.stale() {
		return verificationSession{}, false
	}
	return session, true
}

// applyVerificationSession injects the user-passed Cloudflare cookie with
// the exact WebView user agent into a provider request, only when the
// request host is on that source's allowlist and a fresh session exists.
// The cookie value is never logged.
func applyVerificationSession(request *http.Request, directory, source string) {
	site, ok := verificationSiteFor(source)
	if !ok || request.URL == nil || !site.hostAllowed(request.URL.Hostname()) {
		return
	}
	if session, ok := freshVerificationSession(directory, site.source); ok {
		request.Header.Set("Cookie", session.CookieHeader)
		request.Header.Set("User-Agent", session.UserAgent)
	}
}

// verificationStatus reports existence/freshness for the UI's
// re-verification prompt; the cookie itself never crosses back.
func (e *nativeEngine) verificationStatus(source string) (map[string]any, error) {
	site, ok := verificationSiteFor(source)
	if !ok {
		return nil, errors.New("人工驗證不支援此片源")
	}
	session, exists := e.loadVerificationSession(site.source)
	if !exists {
		return map[string]any{"exists": false, "stale": true}, nil
	}
	return map[string]any{
		"exists":     true,
		"stale":      session.stale(),
		"verifiedAt": session.VerifiedAt.Format(time.RFC3339),
	}, nil
}

// verificationProbe is the discriminator: with the stored session and the
// exact WebView user agent, fetch the site's home page through the same
// provider HTTP stack and report whether Cloudflare still serves a
// challenge. The cookie value itself never crosses back to the UI.
func (e *nativeEngine) verificationProbe(ctx context.Context, source string) (map[string]any, error) {
	site, ok := verificationSiteFor(source)
	if !ok {
		return nil, errors.New("人工驗證測試不支援此片源")
	}
	session, ok := e.loadVerificationSession(site.source)
	if !ok {
		return nil, errors.New("尚未完成人工驗證，沒有可用的 session")
	}
	probeURLs := site.probeURLs
	if len(probeURLs) == 0 {
		probeURLs = []string{site.probeURL}
	}
	var resp *http.Response
	var lastErr error
	for _, probeURL := range probeURLs {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", session.UserAgent)
		req.Header.Set("Cookie", session.CookieHeader)
		req.Header.Set("Accept-Language", "zh-TW,zh;q=0.9")
		resp, lastErr = e.downloader.doCatalogRequestWithTimeout(req, 20*time.Second)
		if lastErr == nil {
			break
		}
		// Transport/TLS failure on this mirror (huaduys www
		// ERR_SSL_PROTOCOL_ERROR, Chen #2985): try the next
		// mirror. Any HTTP response ends rotation above.
	}
	if lastErr != nil {
		return nil, fmt.Errorf("驗證 session 測試連線失敗：%w", lastErr)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	text := string(body)
	challenge := resp.Header.Get("Cf-Mitigated") == "challenge" ||
		strings.Contains(text, "challenge-platform") ||
		strings.Contains(text, "Just a moment")
	title := ""
	if match := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`).FindStringSubmatch(text); match != nil {
		title = strings.Join(strings.Fields(match[1]), " ")
		if len(title) > 80 {
			title = title[:80]
		}
	}
	return map[string]any{
		"status":    resp.StatusCode,
		"title":     title,
		"challenge": challenge,
		"links":     strings.Count(text, "<a "),
		"stale":     session.stale(),
	}, nil
}

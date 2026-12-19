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

// Human-verification session prototype (supjav).
//
// The user personally completes the site's Cloudflare challenge inside the
// app WebView; Dart hands the resulting cookie header and the exact
// WebView user agent to the core, which stores them device-locally
// (0600, never logged, never in the repo) and injects them into provider
// requests for that source only. Without a user-passed challenge there is
// no session and requests fail formally as before — nothing here bypasses
// the verification wall.
type verificationSession struct {
	CookieHeader string    `json:"cookieHeader"`
	UserAgent    string    `json:"userAgent"`
	VerifiedAt   time.Time `json:"verifiedAt"`
}

// Cloudflare Challenge Passage defaults to roughly 30 minutes.
const verificationSessionTTL = 30 * time.Minute

func verificationSessionPath(directory, source string) string {
	return filepath.Join(directory, "verification", source+".json")
}

func validVerificationCookieHeader(value string) bool {
	if len(value) == 0 || len(value) > 8192 {
		return false
	}
	for _, part := range strings.Split(value, ";") {
		pair := strings.TrimSpace(part)
		if strings.HasPrefix(pair, "cf_clearance=") && len(pair) > len("cf_clearance=") {
			return true
		}
	}
	return false
}

// verificationSourceIDs are the sources behind a browser verification
// wall that the user passes personally in the in-app WebView. Adding a
// source here plus the Dart registry entry gives it the same flow.
var verificationSourceIDs = map[string]string{
	sourceSupJav: "https://supjav.com/zh/",
	"jable":      "https://jable.tv/",
}

func verificationSource(source string) (string, bool) {
	id := canonicalProviderSource(source)
	if id == "" {
		id = strings.TrimSpace(source)
	}
	_, ok := verificationSourceIDs[id]
	return id, ok
}

func (e *nativeEngine) saveVerificationSession(source, cookieHeader, userAgent string) error {
	sourceID, ok := verificationSource(source)
	if !ok {
		return errors.New("此片源不支援人工驗證 session")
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
	path := verificationSessionPath(e.directory, sourceID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o600)
}

func (e *nativeEngine) loadVerificationSession(source string) (verificationSession, bool) {
	return loadVerificationSessionFromDir(e.directory, source)
}

func loadVerificationSessionFromDir(directory, source string) (verificationSession, bool) {
	sourceID, ok := verificationSource(source)
	if !ok || directory == "" {
		return verificationSession{}, false
	}
	body, err := os.ReadFile(verificationSessionPath(directory, sourceID))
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

// verificationProbe is gate 2's discriminator: with the stored session and
// the exact WebView user agent, fetch the supjav home page through the
// same provider HTTP stack and report whether Cloudflare still serves a
// challenge. The cookie value itself never crosses back to the UI.
func (e *nativeEngine) verificationProbe(ctx context.Context, source string) (map[string]any, error) {
	sourceID, ok := verificationSource(source)
	if !ok {
		return nil, errors.New("此片源不支援人工驗證測試")
	}
	session, ok := e.loadVerificationSession(source)
	if !ok {
		return nil, errors.New("尚未完成人工驗證，沒有可用的 session")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, verificationSourceIDs[sourceID], nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", session.UserAgent)
	req.Header.Set("Cookie", session.CookieHeader)
	req.Header.Set("Accept-Language", "zh-TW,zh;q=0.9")
	resp, err := e.downloader.doCatalogRequestWithTimeout(req, 20*time.Second)
	if err != nil {
		return nil, fmt.Errorf("驗證 session 測試連線失敗：%w", err)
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

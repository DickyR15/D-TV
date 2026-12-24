package jsworker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	HTTPBodyLimit = 12 << 20 // 12 MiB
	// Matches THLRedGuo's host fetch: shim default 12s, host clamp 30s.
	maxFetchTimeoutMS = 30000
	defaultFetchMS    = 12000
)

// fetchCodedError classifies a host fetch failure with a stable code that
// is safe to surface to JS/UI (no URL, header value or credential data).
type fetchCodedError struct{ code string }

func (e *fetchCodedError) Error() string {
	return "網路請求不符合公開宿主限制（" + e.code + "）"
}

func fetchFail(code string) error { return &fetchCodedError{code: code} }

type approvedDomainsKey struct{}

type signedRequestHeadersKey struct{}

// signedRequestHeaders are the single-value App API signing headers the
// trusted bundled pure_core module's signer produces. They are allowed
// only when the host explicitly marks the context (trusted invoke) and
// the request stays inside approved-domains mode; the general public
// fetch path keeps rejecting them.
var signedRequestHeaders = map[string]bool{
	"x-gorgon": true, "x-khronos": true, "x-ladon": true, "x-argus": true,
	"x-helios": true, "x-medusa": true, "x-ss-stub": true,
	"x-ss-req-ticket": true, "x-xs-from-web": true, "x-tt-request-tag": true,
	"x-tt-dt": true, "sdk-version": true, "passport-sdk-version": true,
	"x-vc-bdturing-sdk-version": true, "lc": true,
}

// WithSignedRequestHeaders marks a context whose fetch calls may carry
// signedRequestHeaders. Only the host sets this, for the trusted bundled
// pure_core module invoke; scripts cannot set it themselves.
func WithSignedRequestHeaders(ctx context.Context) context.Context {
	return context.WithValue(ctx, signedRequestHeadersKey{}, true)
}

func signedRequestHeadersAllowed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	allowed, _ := ctx.Value(signedRequestHeadersKey{}).(bool)
	return allowed && len(ApprovedDomainsFromContext(ctx)) > 0
}

type publicFetchRequest struct {
	URL       string          `json:"url"`
	Method    string          `json:"method"`
	Headers   json.RawMessage `json:"headers"`
	Body      *string         `json:"body"`
	Redirect  string          `json:"redirect"`
	TimeoutMS int             `json:"timeoutMs"`
}

func WithApprovedDomains(ctx context.Context, domains []string) context.Context {
	clean := make([]string, 0, len(domains))
	for _, d := range domains {
		item := strings.ToLower(strings.TrimSpace(d))
		item = strings.TrimPrefix(item, "*.")
		item = strings.TrimSuffix(item, ".")
		if item != "" {
			clean = append(clean, item)
		}
	}
	return context.WithValue(ctx, approvedDomainsKey{}, clean)
}

func ApprovedDomainsFromContext(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	domains, _ := ctx.Value(approvedDomainsKey{}).([]string)
	return append([]string(nil), domains...)
}

func HostMatchesApprovedDomains(hostname string, approvedDomains []string) bool {
	host := strings.ToLower(strings.TrimSpace(hostname))
	host = strings.TrimSuffix(host, ".")
	if host == "" || net.ParseIP(host) != nil {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa", ".onion"} {
		if host == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(host, suffix) {
			return false
		}
	}
	for _, allowed := range approvedDomains {
		d := strings.ToLower(strings.TrimSpace(allowed))
		d = strings.TrimPrefix(d, "*.")
		d = strings.TrimSuffix(d, ".")
		if d == "" {
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func allowedApprovedURL(rawURL string, approvedDomains []string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed == nil {
		return nil, errors.New("無效的目標網址")
	}
	if strings.ToLower(parsed.Scheme) != "https" {
		return nil, errors.New("僅允許 HTTPS 連線")
	}
	if parsed.User != nil {
		return nil, errors.New("不允許包含認證資訊的網址")
	}
	if !HostMatchesApprovedDomains(parsed.Hostname(), approvedDomains) {
		return nil, errors.New("目標網域未獲管理員核准")
	}
	return parsed, nil
}

func buildPublicFetch(parent context.Context, host, raw string) (*http.Request, context.CancelFunc, error) {
	fail := func(code string) (*http.Request, context.CancelFunc, error) {
		return nil, func() {}, fetchFail(code)
	}
	if len(raw) > 16<<10 {
		return fail("DTV_FETCH_REQUEST_TOO_LARGE")
	}
	var opts publicFetchRequest
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&opts) != nil || dec.Decode(new(any)) != io.EOF {
		return fail("DTV_FETCH_REQUEST_INVALID")
	}

	domains := ApprovedDomainsFromContext(parent)
	if len(domains) == 0 && strings.TrimSpace(host) != "" {
		domains = []string{strings.TrimSpace(host)}
	}
	u, err := allowedApprovedURL(opts.URL, domains)
	if err != nil {
		return fail("DTV_FETCH_DOMAIN_NOT_APPROVED")
	}

	method := strings.ToUpper(opts.Method)
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodPost {
		return fail("DTV_FETCH_METHOD_NOT_ALLOWED")
	}
	if opts.Redirect != "" && opts.Redirect != "manual" && opts.Redirect != "error" {
		return fail("DTV_FETCH_REDIRECT_NOT_ALLOWED")
	}

	var body io.Reader
	if method == http.MethodPost {
		if opts.Body == nil || len(*opts.Body) > 8<<10 || !json.Valid([]byte(*opts.Body)) {
			return fail("DTV_FETCH_BODY_INVALID")
		}
		body = strings.NewReader(*opts.Body)
	} else if opts.Body != nil {
		return fail("DTV_FETCH_BODY_INVALID")
	}

	if opts.TimeoutMS < 0 {
		return fail("DTV_FETCH_TIMEOUT_INVALID")
	}
	timeoutMS := defaultFetchMS
	if opts.TimeoutMS > 0 {
		if opts.TimeoutMS > maxFetchTimeoutMS {
			timeoutMS = maxFetchTimeoutMS
		} else {
			timeoutMS = opts.TimeoutMS
		}
	}
	timeout := time.Duration(timeoutMS) * time.Millisecond

	ctx, cancel := context.WithTimeout(parent, timeout)
	request, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		cancel()
		return fail("DTV_FETCH_REQUEST_INVALID")
	}
	request.Header.Set("Accept", "application/json, text/plain, text/html")
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json; charset=utf-8")
	}

	headers, err := decodePublicHeaders(opts.Headers)
	if err != nil {
		cancel()
		return fail("DTV_FETCH_HEADER_INVALID")
	}
	allowSigned := signedRequestHeadersAllowed(parent)
	for key, values := range headers {
		for _, value := range values {
			if allowSigned && signedRequestHeaders[key] {
				if len(values) != 1 {
					cancel()
					return fail("DTV_FETCH_HEADER_NOT_APPROVED:" + key)
				}
				continue
			}
			switch key {
			case "accept", "accept-language", "cache-control", "pragma", "if-none-match", "if-modified-since":
			case "user-agent":
				if len(values) != 1 {
					cancel()
					return fail("DTV_FETCH_HEADER_NOT_APPROVED:" + key)
				}
			case "content-type":
				media, params, e := mime.ParseMediaType(value)
				// Signed App API GETs also carry Content-Type: application/json; inert without a body.
				if len(values) != 1 || e != nil || media != "application/json" ||
					(params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
					cancel()
					return fail("DTV_FETCH_HEADER_NOT_APPROVED:" + key)
				}
			case "referer":
				if len(values) != 1 {
					cancel()
					return fail("DTV_FETCH_HEADER_NOT_APPROVED:" + key)
				}
				ref, e := allowedApprovedURL(value, domains)
				if e != nil || ref.RawQuery != "" || ref.ForceQuery {
					cancel()
					return fail("DTV_FETCH_HEADER_NOT_APPROVED:" + key)
				}
			case "range":
				if method == http.MethodPost || len(values) != 1 || !regexp.MustCompile(`^bytes=[0-9]{1,12}-[0-9]{0,12}$`).MatchString(value) {
					cancel()
					return fail("DTV_FETCH_HEADER_NOT_APPROVED:" + key)
				}
			default:
				cancel()
				return fail("DTV_FETCH_HEADER_NOT_APPROVED:" + key)
			}
		}
		request.Header.Del(key)
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	return request, cancel, nil
}

func performPublicFetch(parent context.Context, client *http.Client, host, raw string) (fetchResult, error) {
	return performPublicFetchMode(parent, client, host, raw, false, false)
}

// exposeLocationQuery is only for the manifest module host, which follows
// redirects itself and re-validates every hop against approved domains.
// The CatPaw fetch surface keeps query-bearing locations hidden.
func performPublicFetchMode(parent context.Context, client *http.Client, host, raw string, exposeLocationQuery, tolerateTruncated bool) (fetchResult, error) {
	var out fetchResult
	request, cancel, err := buildPublicFetch(parent, host, raw)
	defer cancel()
	if err != nil {
		return out, err
	}

	domains := ApprovedDomainsFromContext(parent)
	if len(domains) == 0 && strings.TrimSpace(host) != "" {
		domains = []string{strings.TrimSpace(host)}
	}

	bounded := *client
	bounded.Jar = nil
	bounded.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	response, err := bounded.Do(request)
	if err != nil {
		return out, classifyFetchTransportError(err)
	}
	defer response.Body.Close()

	var options publicFetchRequest
	_ = json.Unmarshal([]byte(raw), &options)
	redirect := response.StatusCode >= 300 && response.StatusCode < 400 && response.StatusCode != 304
	if redirect && options.Redirect != "manual" {
		return out, fetchFail("DTV_FETCH_REDIRECT_NOT_ALLOWED")
	}

	out.Status = response.StatusCode
	out.Headers = map[string]string{}
	for _, name := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Content-Encoding", "Cache-Control", "ETag", "Last-Modified", "Expires", "Date", "Vary", "Retry-After", "Content-Language"} {
		value := strings.Join(response.Header.Values(name), ", ")
		if value != "" && len(value) <= 4096 {
			out.Headers[strings.ToLower(name)] = value
		}
	}
	if redirect {
		if location, e := response.Location(); e == nil {
			if u, e := allowedApprovedURL(location.String(), domains); e == nil &&
				(exposeLocationQuery || u.RawQuery == "" && !u.ForceQuery) {
				out.Headers["location"] = u.String()
			}
		}
		return out, nil
	}
	if request.Method == http.MethodHead {
		return out, nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, HTTPBodyLimit+1))
	if err != nil {
		if !(tolerateTruncated && errors.Is(err, io.ErrUnexpectedEOF) && len(body) > 0) {
			return fetchResult{}, fetchFail("DTV_FETCH_RESPONSE_INVALID")
		}
		// Truncation can land mid-rune; keep the valid UTF-8 prefix.
		for len(body) > 0 && !utf8.Valid(body) {
			body = body[:len(body)-1]
		}
		if len(body) == 0 {
			return fetchResult{}, fetchFail("DTV_FETCH_RESPONSE_INVALID")
		}
	}
	if len(body) > HTTPBodyLimit || !utf8.Valid(body) {
		return fetchResult{}, fetchFail("DTV_FETCH_RESPONSE_INVALID")
	}
	out.Body = string(body)
	return out, nil
}

// classifyFetchTransportError maps transport failures to safe codes. The
// underlying error (which embeds the full URL) never crosses to JS/UI.
func classifyFetchTransportError(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "禁止非公開網路"):
		return fetchFail("DTV_FETCH_DNS_NONPUBLIC")
	case strings.Contains(msg, "主機解析失敗"), strings.Contains(msg, "no such host"):
		return fetchFail("DTV_FETCH_DNS_FAILED")
	case strings.Contains(msg, "網路目的地未核准"):
		return fetchFail("DTV_FETCH_DOMAIN_NOT_APPROVED")
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(msg, "Timeout"), strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline"):
		return fetchFail("DTV_FETCH_TIMEOUT")
	case strings.Contains(msg, "certificate"), strings.Contains(msg, "tls"), strings.Contains(msg, "TLS"):
		return fetchFail("DTV_FETCH_TLS_FAILED")
	default:
		return fetchFail("DTV_FETCH_NETWORK_FAILED")
	}
}

func FetchPublic(ctx context.Context, host, raw string) (any, error) {
	domains := ApprovedDomainsFromContext(ctx)
	if len(domains) == 0 {
		if !hostPattern.MatchString(host) || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") {
			return nil, errors.New("網路主機未核准")
		}
		domains = []string{host}
	}
	client := publicClient(domains[0])
	defer client.CloseIdleConnections()
	return performPublicFetch(ctx, client, domains[0], raw)
}

func decodePublicHeaders(raw json.RawMessage) (map[string][]string, error) {
	out := map[string][]string{}
	if len(raw) == 0 || string(raw) == "null" {
		return out, nil
	}
	bad := errors.New("HTTP 標頭格式無效")
	token := regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_|~\x60-]+$")
	count, total := 0, 0
	add := func(key, value string) bool {
		count++
		total += len(key) + len(value)
		if count > 32 || total > 8192 || len(key) > 128 || !token.MatchString(key) || len(value) > 2048 || (strings.ContainsAny(value, "\r\n\x00") || strings.IndexFunc(value, func(r rune) bool { return (r < 0x20 && r != '\t') || r == 0x7f }) >= 0) {
			return false
		}
		key = strings.ToLower(key)
		out[key] = append(out[key], strings.TrimSpace(value))
		return true
	}
	var record map[string]json.RawMessage
	if json.Unmarshal(raw, &record) == nil {
		for key, value := range record {
			var single string
			if len(value) > 0 && value[0] == '"' && json.Unmarshal(value, &single) == nil {
				if !add(key, single) {
					return nil, bad
				}
				continue
			}
			var values []string
			if len(value) == 0 || value[0] != '[' || json.Unmarshal(value, &values) != nil || len(values) == 0 {
				return nil, bad
			}
			for _, v := range values {
				if !add(key, v) {
					return nil, bad
				}
			}
		}
		return out, nil
	}
	var pairs [][]string
	if json.Unmarshal(raw, &pairs) != nil {
		return nil, bad
	}
	for _, pair := range pairs {
		if len(pair) != 2 || !add(pair[0], pair[1]) {
			return nil, bad
		}
	}
	return out, nil
}

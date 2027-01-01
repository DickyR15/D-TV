package core

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

const (
	yeguoBaseURL    = "https://attract.vgbyziuz.cc"
	yeguoTransitURL = "https://ygdj15.com"
)

var (
	yeguoBackupSites      = []string{"https://as.vgbyziuz.cc", "https://anyway.vgbyziuz.cc", "https://analyze.buxefaex.cc"}
	errYeguoDecode        = errors.New("野果介面回應驗證或解碼失敗")
	yeguoModuleImport     = regexp.MustCompile(`(?s)import\s*\{([^{};]+)\}\s*from\s*["'\x60]([^"'\x60]+)["'\x60]`)
	yeguoScriptBaseCall   = regexp.MustCompile(`baseURL:([a-zA-Z_$][a-zA-Z0-9_$]*)\([a-zA-Z_$]?[a-zA-Z0-9_$]*\)`)
	yeguoPublicField      = regexp.MustCompile(`\b(version|mode|padding|key|iv|sign_key)\s*:\s*(?:[a-zA-Z_$][a-zA-Z0-9_$]*\(\s*)?["'\x60]([^"'\x60\\\r\n]{1,512})["'\x60]`)
	yeguoTransitBase64    = regexp.MustCompile(`Base64\.decode\(["']([A-Za-z0-9+/=]{128,})["']\)`)
	yeguoTransitSuffix    = regexp.MustCompile(`(?i)\+\s*["']\.([a-z0-9-]+(?:\.[a-z0-9-]+)+)["']`)
	yeguoTransitWords     = regexp.MustCompile(`(?s)\bwords\s*=\s*["']([^"']+)["']\s*\.split\(["'],["']\)`)
	yeguoTransitLiteral   = regexp.MustCompile(`https?://[a-z0-9-]+(?:\.[a-z0-9-]+)+/?`)
	yeguoTransitHostLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

type yeguoAccess struct {
	base       string
	site       string
	key        []byte
	iv         []byte
	signKey    []byte
	identifier string
	loadedAt   time.Time
}

type yeguoAccessCall struct {
	done   chan struct{}
	access *yeguoAccess
	err    error
}

type yeguoAPIClient struct {
	downloader *Downloader
	site       string
	mu         sync.Mutex
	access     *yeguoAccess
	pending    *yeguoAccessCall
	httpOnce   sync.Once
	httpClient *http.Client
}

func (d *Downloader) yeguoClient() *yeguoAPIClient {
	d.yeguoOnce.Do(func() {
		d.yeguo = &yeguoAPIClient{downloader: d, site: d.providerBaseURL(sourceYeguo)}
	})
	return d.yeguo
}

func (client *yeguoAPIClient) siteURL() string {
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.access != nil && client.access.site != "" {
		return client.access.site
	}
	if client.site != "" {
		return client.site
	}
	return yeguoBaseURL
}

func validYeguoSite(raw string) string {
	address, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !isProviderHTTPMediaURL(raw) || address.User != nil || address.RawQuery != "" || address.Fragment != "" || address.Host == "" {
		return ""
	}
	source := providerSourceForURL(address.String())
	if source != sourceYeguo {
		return ""
	}
	address.Path = strings.TrimRight(address.EscapedPath(), "/")
	if address.Path != "" {
		return ""
	}
	return strings.TrimRight(address.String(), "/")
}

func isYeguoActiveSite(raw string) bool {
	address, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(address.Hostname())
	return host == "analyze.buxefaex.cc" ||
		strings.HasSuffix(host, ".buxefaex.cc") ||
		strings.HasSuffix(host, ".fzchosdi.cc") ||
		strings.HasSuffix(host, ".lwblvxvy.cc") ||
		strings.HasSuffix(host, ".vgbyziuz.cc")
}

func yeguoTransitDecodedText(body string) string {
	var parts []string
	parts = append(parts, body)
	for _, match := range yeguoTransitBase64.FindAllStringSubmatch(body, 4) {
		decoded, err := base64.StdEncoding.DecodeString(match[1])
		if err == nil {
			parts = append(parts, string(decoded))
		}
	}
	return strings.Join(parts, "\n")
}

func yeguoTransitSeedWords(text string) []string {
	var words []string
	seen := map[string]bool{}
	add := func(word string) {
		word = strings.ToLower(strings.TrimSpace(word))
		if yeguoTransitHostLabel.MatchString(word) && !seen[word] && len(words) < 4 {
			seen[word] = true
			words = append(words, word)
		}
	}
	var all []string
	if match := yeguoTransitWords.FindStringSubmatch(text); len(match) > 1 {
		if len(match[1]) > 20000 {
			return []string{"analyze"}
		}
		for _, word := range strings.Split(match[1], ",") {
			cleaned := strings.ToLower(strings.TrimSpace(word))
			if yeguoTransitHostLabel.MatchString(cleaned) {
				all = append(all, cleaned)
			}
		}
	}
	available := map[string]bool{}
	for _, word := range all {
		available[word] = true
	}
	for _, preferred := range []string{"analyze", "ability", "abandon"} {
		if len(all) == 0 || available[preferred] {
			add(preferred)
		}
	}
	for _, word := range all {
		add(word)
	}
	if len(words) == 0 {
		words = []string{"analyze"}
	}
	return words
}

func yeguoTransitSites(body string) []string {
	text := yeguoTransitDecodedText(body)
	var sites []string
	seen := map[string]bool{}
	add := func(site string) {
		if site = validYeguoSite(site); site != "" && site != yeguoTransitURL && !seen[site] {
			seen[site] = true
			sites = append(sites, site)
		}
	}
	for _, match := range yeguoTransitLiteral.FindAllString(text, 32) {
		if parsed, err := url.Parse(match); err == nil {
			host := strings.ToLower(parsed.Hostname())
			if strings.HasSuffix(host, ".buxefaex.cc") || strings.HasSuffix(host, ".fzchosdi.cc") || strings.HasSuffix(host, ".lwblvxvy.cc") || strings.HasSuffix(host, ".vgbyziuz.cc") {
				add(match)
			}
		}
	}
	words := yeguoTransitSeedWords(text)
	for _, match := range yeguoTransitSuffix.FindAllStringSubmatch(text, 8) {
		suffix := strings.ToLower(strings.Trim(match[1], "."))
		if suffix == "" {
			continue
		}
		for _, word := range words {
			add("https://" + word + "." + suffix)
		}
	}
	return sites
}

func (client *yeguoAPIClient) discoverTransitSites(ctx context.Context) []string {
	body, err := client.downloader.fetchProviderText(context.WithValue(ctx, providerTextNoCacheKey{}, true), yeguoTransitURL+"/", yeguoTransitURL+"/")
	if err != nil {
		return nil
	}
	return yeguoTransitSites(body)
}

func (client *yeguoAPIClient) configuration(ctx context.Context) (*yeguoAccess, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client.mu.Lock()
	if access := client.access; access != nil && time.Since(access.loadedAt) >= 0 && time.Since(access.loadedAt) < time.Hour {
		client.mu.Unlock()
		return access, nil
	}
	if pending := client.pending; pending != nil {
		client.mu.Unlock()
		select {
		case <-pending.done:
			if (errors.Is(pending.err, context.Canceled) || errors.Is(pending.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				return client.configuration(ctx)
			}
			return pending.access, pending.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	pending := &yeguoAccessCall{done: make(chan struct{})}
	client.pending = pending
	client.mu.Unlock()

	// Cold start used to redo the whole discovery (page + entry
	// script + up to 20 import scripts) before the first catalog
	// could load, every app launch (Chen 2027-01-01: 野果首次
	// 目錄載入等很久). The discovered configuration is public
	// site config; persist it in the app data dir and reuse it
	// across launches. A stale copy fails response decoding,
	// which clears it and rediscovers (see call).
	access := client.loadPersistedAccess()
	var err error
	if access == nil {
		access, err = client.discoverConfiguration(ctx)
		if err == nil {
			client.persistAccess(access)
		}
	}
	client.mu.Lock()
	if err == nil {
		client.access = access
	}
	pending.access, pending.err = access, err
	client.pending = nil
	close(pending.done)
	client.mu.Unlock()
	return access, err
}

type yeguoPersistedAccess struct {
	Base     string `json:"base"`
	Site     string `json:"site"`
	Key      []byte `json:"key"`
	IV       []byte `json:"iv"`
	SignKey  []byte `json:"signKey"`
	LoadedAt int64  `json:"loadedAt"`
}

func (client *yeguoAPIClient) persistedAccessPath() string {
	if client.downloader == nil || client.downloader.cfg.dataDir == "" {
		return ""
	}
	return filepath.Join(client.downloader.cfg.dataDir, "yeguo-access.json")
}

func (client *yeguoAPIClient) loadPersistedAccess() *yeguoAccess {
	path := client.persistedAccessPath()
	if path == "" {
		return nil
	}
	body, err := os.ReadFile(path)
	if err != nil || len(body) > 64<<10 {
		return nil
	}
	var stored yeguoPersistedAccess
	if json.Unmarshal(body, &stored) != nil {
		return nil
	}
	age := time.Since(time.Unix(stored.LoadedAt, 0))
	if age < 0 || age > 24*time.Hour {
		return nil
	}
	base, err := yeguoValidAPIBase(stored.Base)
	if err != nil || validYeguoSite(stored.Site) == "" || !isYeguoActiveSite(stored.Site) ||
		(len(stored.Key) != 16 && len(stored.Key) != 24 && len(stored.Key) != 32) ||
		len(stored.IV) != aes.BlockSize || len(stored.SignKey) == 0 || len(stored.SignKey) > 128 {
		return nil
	}
	var identifier [16]byte
	if _, err := rand.Read(identifier[:]); err != nil {
		return nil
	}
	return &yeguoAccess{base: base, site: stored.Site, key: stored.Key, iv: stored.IV,
		signKey: stored.SignKey, identifier: hex.EncodeToString(identifier[:]), loadedAt: time.Now()}
}

func (client *yeguoAPIClient) persistAccess(access *yeguoAccess) {
	path := client.persistedAccessPath()
	if path == "" || access == nil {
		return
	}
	body, err := json.Marshal(yeguoPersistedAccess{
		Base: access.base, Site: access.site, Key: access.key, IV: access.iv,
		SignKey: access.signKey, LoadedAt: access.loadedAt.Unix(),
	})
	if err == nil {
		_ = writeNativeCacheFile(path, body)
	}
}

func (client *yeguoAPIClient) clearPersistedAccess() {
	if path := client.persistedAccessPath(); path != "" {
		_ = os.Remove(path)
	}
}

func (client *yeguoAPIClient) requestClient() *http.Client {
	client.httpOnce.Do(func() {
		if client.downloader.client != nil && client.downloader.client.Transport != nil {
			if _, production := client.downloader.client.Transport.(*huangguoBrowserTransport); !production {
				client.httpClient = &http.Client{Transport: client.downloader.client.Transport}
				return
			}
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		if client.downloader.cfg.InsecureTLS {
			transport.TLSClientConfig = transport.TLSClientConfig.Clone()
			transport.TLSClientConfig.InsecureSkipVerify = true
		}
		if client.downloader.proxyRouter != nil {
			transport.Proxy = client.downloader.proxyRouter.proxy
		}
		client.httpClient = &http.Client{
			Transport: transport,
			CheckRedirect: func(request *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("野果介面重新導向次數過多")
				}
				return nil
			},
		}
	})
	return client.httpClient
}

func (client *yeguoAPIClient) do(ctx context.Context, request *http.Request, timeout time.Duration) (*http.Response, error) {
	release := func() {}
	var err error
	if client.downloader.limiter != nil {
		release, err = client.downloader.limiter.acquire(ctx, request)
		if err != nil {
			return nil, err
		}
	}
	cancel := func() {}
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		request = request.WithContext(ctx)
	}
	response, err := client.requestClient().Do(request)
	if err != nil {
		cancel()
		release()
		return nil, err
	}
	if client.downloader.limiter != nil {
		client.downloader.limiter.observe(request, response)
	}
	response.Body = &limitedResponseBody{ReadCloser: response.Body, release: func() { cancel(); release() }}
	return response, nil
}

func yeguoAPIBase(document *html.Node, configured string) (string, error) {
	base := strings.TrimRight(configured, "/")
	if base == "" {
		for _, node := range providerHTMLNodes(document, func(node *html.Node) bool {
			return node.Data == "script" && providerHTMLAttr(node, "id") == "__NUXT_DATA__"
		}) {
			if node.FirstChild == nil {
				continue
			}
			var table []json.RawMessage
			if json.Unmarshal([]byte(node.FirstChild.Data), &table) != nil || len(table) > 100000 {
				continue
			}
			for _, raw := range table {
				var fields map[string]json.RawMessage
				if json.Unmarshal(raw, &fields) != nil || fields["apiBaseURL"] == nil {
					continue
				}
				var reference int
				if json.Unmarshal(fields["apiBaseURL"], &reference) == nil && reference >= 0 && reference < len(table) {
					_ = json.Unmarshal(table[reference], &base)
				}
				if base != "" {
					break
				}
			}
		}
	}
	return yeguoValidAPIBase(base)
}

func yeguoValidAPIBase(base string) (string, error) {
	address, err := url.Parse(base)
	if err != nil || !isProviderHTTPMediaURL(base) || address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return "", errors.New("野果頁面未提供有效的介面入口")
	}
	return strings.TrimRight(base, "/"), nil
}

func yeguoScriptAPIBase(script, origin string) string {
	for _, call := range yeguoScriptBaseCall.FindAllStringSubmatch(script, 16) {
		definition := `(?:^|[^a-zA-Z0-9_$.])` + regexp.QuoteMeta(call[1]) + `=`
		literal, err := regexp.Compile(definition + `\(\)=>["'\x60](https?://[^"'\x60\s]{1,512})["'\x60]`)
		if err != nil {
			continue
		}
		if match := literal.FindStringSubmatch(script); match != nil {
			if base, err := yeguoValidAPIBase(match[1]); err == nil {
				return base
			}
		}
		sameOrigin, err := regexp.Compile(definition + `\([^()]{0,40}\)=>\{[\s\S]{0,400}?origin:([a-zA-Z_$][a-zA-Z0-9_$]*)[\s\S]{0,400}?\x60\$\{([a-zA-Z_$][a-zA-Z0-9_$]*)\}/api\.php\x60`)
		if err != nil || origin == "" {
			continue
		}
		if match := sameOrigin.FindStringSubmatch(script); match != nil && match[1] == match[2] {
			if base, err := yeguoValidAPIBase(origin + "/api.php"); err == nil {
				return base
			}
		}
	}
	return ""
}

func yeguoScriptURL(base, reference string) string {
	page, err := url.Parse(base)
	if err != nil {
		return ""
	}
	address, err := url.Parse(reference)
	if err != nil {
		return ""
	}
	address = page.ResolveReference(address)
	if address.User != nil || providerMediaOrigin(address) != providerMediaOrigin(page) ||
		!strings.HasPrefix(address.Path, "/_nuxt/") || !strings.HasSuffix(address.Path, ".js") {
		return ""
	}
	address.Fragment = ""
	return address.String()
}

func yeguoPublicBytes(value string) []byte {
	if !strings.Contains(value, "_") {
		return []byte(value)
	}
	var decoded []byte
	for _, part := range strings.Split(value, "_") {
		number, err := strconv.ParseUint(part, 10, 8)
		if err != nil {
			return nil
		}
		decoded = append(decoded, byte(number))
	}
	return decoded
}

func parseYeguoPublicConfiguration(script string) *yeguoAccess {
	fields := map[string]string{}
	for _, match := range yeguoPublicField.FindAllStringSubmatch(script, 32) {
		fields[match[1]] = match[2]
	}
	if fields["version"] != "v0" || fields["mode"] != "CBC" || fields["padding"] != "Pkcs7" {
		return nil
	}
	access := &yeguoAccess{key: yeguoPublicBytes(fields["key"]), iv: yeguoPublicBytes(fields["iv"]),
		signKey: yeguoPublicBytes(fields["sign_key"])}
	if (len(access.key) != 16 && len(access.key) != 24 && len(access.key) != 32) ||
		len(access.iv) != aes.BlockSize || len(access.signKey) == 0 || len(access.signKey) > 128 {
		return nil
	}
	return access
}

func (client *yeguoAPIClient) discoverConfiguration(ctx context.Context) (*yeguoAccess, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	seen := map[string]bool{}
	var sites []string
	add := func(site string) {
		if site = validYeguoSite(site); site != "" && isYeguoActiveSite(site) && !seen[site] {
			seen[site] = true
			sites = append(sites, site)
		}
	}
	add(client.site)
	add(yeguoBaseURL)
	for _, site := range yeguoBackupSites {
		add(site)
	}
	// Hedge the candidate sites instead of trying them one by
	// one: a slow first site used to hold the first catalog
	// hostage for its full retry/timeout budget before a backup
	// was even tried (Chen 2027-01-01). Later sites start
	// staggered so a fast primary is not flooded, first success
	// cancels the rest.
	race := func(candidates []string) (*yeguoAccess, error) {
		raceCtx, cancelRace := context.WithCancel(ctx)
		defer cancelRace()
		type outcome struct {
			access *yeguoAccess
			err    error
		}
		results := make(chan outcome, len(candidates))
		for index, site := range candidates {
			go func() {
				if index > 0 {
					select {
					case <-time.After(time.Duration(index) * 1200 * time.Millisecond):
					case <-raceCtx.Done():
						results <- outcome{err: raceCtx.Err()}
						return
					}
				}
				access, err := client.discoverConfigurationAt(raceCtx, site)
				results <- outcome{access: access, err: err}
			}()
		}
		var lastErr error
		for range candidates {
			result := <-results
			if result.access != nil {
				return result.access, nil
			}
			if result.err != nil && !errors.Is(result.err, context.Canceled) {
				lastErr = result.err
			}
		}
		return nil, lastErr
	}
	access, lastErr := race(sites)
	if access != nil {
		return access, nil
	}
	if ctx.Err() == nil {
		var transit []string
		for _, site := range client.discoverTransitSites(ctx) {
			if site = validYeguoSite(site); site != "" && isYeguoActiveSite(site) && !seen[site] {
				seen[site] = true
				transit = append(transit, site)
			}
		}
		if len(transit) > 0 {
			if access, err := race(transit); access != nil {
				return access, nil
			} else if err != nil {
				lastErr = err
			}
		}
	}
	return nil, errors.Join(errors.New("野果线路暂不可用，请稍后重试"), lastErr)
}

func (client *yeguoAPIClient) discoverConfigurationAt(ctx context.Context, site string) (*yeguoAccess, error) {
	// Discovery fetches are single-attempt with a tight budget:
	// the default 3 retries x 12s let one hanging page/script
	// eat most of the first-catalog wait. The hedged site race
	// and the next catalog retry are the recovery path.
	ctx = context.WithValue(ctx, providerTextAttemptsKey{}, 1)
	ctx = context.WithValue(ctx, providerTextTimeoutKey{}, 6*time.Second)
	d := client.downloader
	document, pageURL, err := d.fetchProviderPage(ctx, site+"/", site+"/", "")
	if err != nil {
		return nil, err
	}
	apiBase, baseErr := yeguoAPIBase(document, d.cfg.YeguoAPIURL)
	pageAddress, _ := url.Parse(pageURL)
	origin := providerMediaOrigin(pageAddress)
	entry := ""
	for _, script := range providerHTMLNodes(document, func(node *html.Node) bool {
		return node.Data == "script" && providerHTMLAttr(node, "type") == "module"
	}) {
		if entry = yeguoScriptURL(pageURL, providerHTMLAttr(script, "src")); entry != "" {
			break
		}
	}
	if entry == "" {
		return nil, errors.New("野果頁面未提供介面設定指令碼")
	}
	entryBody, err := d.fetchProviderText(ctx, entry, pageURL)
	if err != nil {
		return nil, err
	}
	if apiBase == "" {
		apiBase = yeguoScriptAPIBase(entryBody, origin)
	}
	// The entry script itself may already carry the public
	// configuration; when it does, skip the import walk.
	if access := parseYeguoPublicConfiguration(entryBody); access != nil && apiBase != "" {
		var identifier [16]byte
		if _, err := rand.Read(identifier[:]); err != nil {
			return nil, errors.New("无法初始化野果请求会话")
		}
		access.base, access.site, access.identifier, access.loadedAt = apiBase, site, hex.EncodeToString(identifier[:]), time.Now()
		return access, nil
	}
	imports := yeguoModuleImport.FindAllStringSubmatch(entryBody, 64)
	sort.SliceStable(imports, func(i, j int) bool {
		return !strings.Contains(imports[i][1], ",") && strings.Contains(imports[j][1], ",")
	})
	// First catalog was slow (Chen 2026-12-31): imports were
	// fetched serially, up to 20 scripts, before the first API
	// call could even start. Fetch bounded-parallel (6), then
	// parse in site order so the result matches the serial walk.
	var addresses []string
	seen := map[string]bool{}
	for _, imported := range imports {
		if len(imported[1]) > 2400 {
			continue
		}
		address := yeguoScriptURL(entry, imported[2])
		if address == "" || seen[address] {
			continue
		}
		if len(addresses) >= 20 {
			break
		}
		seen[address] = true
		addresses = append(addresses, address)
	}
	// Parse in site order as results land and stop as soon as
	// the configuration is complete: waiting for every one of
	// up to 20 parallel fetches let one slow tail script hold
	// the first catalog hostage (Chen 2026-12-31: faster one
	// build, slow again the next). Remaining fetches cancel.
	type yeguoScriptResult struct {
		index int
		body  string
		err   error
	}
	fetchCtx, cancelFetches := context.WithCancel(ctx)
	defer cancelFetches()
	results := make(chan yeguoScriptResult, len(addresses))
	{
		sem := make(chan struct{}, 12)
		for index, address := range addresses {
			go func() {
				select {
				case sem <- struct{}{}:
				case <-fetchCtx.Done():
					results <- yeguoScriptResult{index: index, err: fetchCtx.Err()}
					return
				}
				defer func() { <-sem }()
				body, err := d.fetchProviderText(fetchCtx, address, pageURL)
				results <- yeguoScriptResult{index: index, body: body, err: err}
			}()
		}
	}
	// Parse each script as it lands, not in site order: a slow
	// script ahead in the list held already-landed configuration
	// hostage (Chen 2026-12-31: first catalog slow again). Stop
	// and cancel the rest as soon as the configuration is
	// complete; errors only decide the outcome when nothing
	// completed.
	var lastErr error
	var access *yeguoAccess
	for received := 0; received < len(addresses); received++ {
		result := <-results
		if result.err != nil {
			lastErr = result.err
			continue
		}
		if apiBase == "" {
			apiBase = yeguoScriptAPIBase(result.body, origin)
		}
		if access == nil {
			access = parseYeguoPublicConfiguration(result.body)
		}
		if access != nil && apiBase != "" {
			break
		}
	}
	if access == nil {
		return nil, errors.Join(errors.New("野果介面設定已變更，目前無法解碼，請稍後重試"), lastErr)
	}
	if apiBase == "" {
		return nil, baseErr
	}
	var identifier [16]byte
	if _, err := rand.Read(identifier[:]); err != nil {
		return nil, errors.New("无法初始化野果请求会话")
	}
	access.base, access.site, access.identifier, access.loadedAt = apiBase, site, hex.EncodeToString(identifier[:]), time.Now()
	return access, nil
}

func decodeYeguoJSONObject(body []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var value map[string]any
	if decoder.Decode(&value) != nil || value == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errYeguoDecode
	}
	return value, nil
}

func yeguoResponseSignature(value map[string]any, key []byte) (string, error) {
	var fields []string
	for name, field := range value {
		if name != "sign" && name != "_ver" && field != nil {
			fields = append(fields, name)
		}
	}
	sort.Strings(fields)
	var pieces []string
	for _, name := range fields {
		var field string
		switch value := value[name].(type) {
		case string:
			field = value
		case json.Number:
			field = value.String()
		case bool:
			field = strconv.FormatBool(value)
		default:
			return "", errYeguoDecode
		}
		if name == "data" {
			field = strings.ReplaceAll(field, " ", "+")
		}
		pieces = append(pieces, name+"="+field)
	}
	digest := sha256.Sum256(append([]byte(strings.Join(pieces, "&")), key...))
	signature := md5.Sum([]byte(hex.EncodeToString(digest[:])))
	return hex.EncodeToString(signature[:]), nil
}

func decodeYeguoResponse(body []byte, access *yeguoAccess) (map[string]any, error) {
	envelope, err := decodeYeguoJSONObject(body)
	if err != nil {
		return nil, err
	}
	if signature := mapString(envelope, "sign"); signature != "" {
		expected, err := yeguoResponseSignature(envelope, access.signKey)
		if err != nil || subtle.ConstantTimeCompare([]byte(expected), []byte(strings.ToLower(signature))) != 1 {
			return nil, errYeguoDecode
		}
	}
	if encoded, encrypted := envelope["data"].(string); encrypted {
		if access == nil || len(access.iv) != aes.BlockSize {
			return nil, errYeguoDecode
		}
		ciphertext, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.TrimSpace(encoded), " ", "+"))
		if err != nil || len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
			return nil, errYeguoDecode
		}
		block, err := aes.NewCipher(access.key)
		if err != nil {
			return nil, errYeguoDecode
		}
		plain := make([]byte, len(ciphertext))
		cipher.NewCBCDecrypter(block, access.iv).CryptBlocks(plain, ciphertext)
		plain, err = pkcs7Unpad(plain, aes.BlockSize)
		if err != nil {
			return nil, errYeguoDecode
		}
		return decodeYeguoJSONObject(plain)
	}
	return envelope, nil
}

func (client *yeguoAPIClient) call(ctx context.Context, route string, parameters url.Values) (map[string]any, error) {
	for attempt := 0; attempt < 2; attempt++ {
		access, err := client.configuration(ctx)
		if err != nil {
			return nil, err
		}
		values := url.Values{"bundleId": {"com.pwa.mater"}, "version": {"1.3.2"}, "oauth_type": {"web"},
			"language": {"zh"}, "via": {"pwa"}, "oauth_id": {access.identifier}, "trace_id": {access.identifier}, "token": {""}}
		for key, value := range parameters {
			values[key] = append([]string(nil), value...)
		}
		method := http.MethodPost
		if route == "/api/home/contentOptions" {
			method = http.MethodGet
		}
		address := access.base + route
		var requestBody io.Reader
		if method == http.MethodGet {
			address += "?" + values.Encode()
		} else {
			requestBody = strings.NewReader(values.Encode())
		}
		request, err := http.NewRequestWithContext(ctx, method, address, requestBody)
		if err != nil {
			return nil, errors.New("野果介面網址無效")
		}
		request.Header.Set("User-Agent", userAgent)
		if method == http.MethodPost {
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		request.Header.Set("Accept", "application/json, text/plain, */*")
		site := firstNonEmpty(access.site, client.site, yeguoBaseURL)
		request.Header.Set("Origin", site)
		request.Header.Set("Referer", site+"/")
		timeout := 30 * time.Second
		if background, _ := ctx.Value(backgroundCatalogKey{}).(bool); background {
			timeout = 8 * time.Second
		}
		response, err := client.do(ctx, request, timeout)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
		response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 || catalogResponseBlockReason(response, body) != "" {
			return nil, client.downloader.catalogResponseError(request, response, body)
		}
		if readErr != nil || len(body) > 8<<20 {
			return nil, errors.New("野果介面資料過大或讀取失敗")
		}
		payload, err := decodeYeguoResponse(body, access)
		if errors.Is(err, errYeguoDecode) && attempt == 0 {
			client.mu.Lock()
			if client.access == access {
				client.access = nil
			}
			client.mu.Unlock()
			client.clearPersistedAccess()
			continue
		}
		if err != nil {
			return nil, err
		}
		if mapString(payload, "status") != "1" {
			if mapString(payload, "status") == "-1" {
				return nil, errors.New("野果目前內容需要片源授權")
			}
			return nil, fmt.Errorf("野果请求未完成：%s", firstNonEmpty(truncate(cleanText(mapString(payload, "msg")), 180), "请稍后重试"))
		}
		data, valid := payload["data"].(map[string]any)
		if !valid {
			return nil, errors.New("野果回傳的資料格式無效")
		}
		return data, nil
	}
	return nil, errYeguoDecode
}

package core

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Config struct {
	dataDir          string
	MaxPagesPerSort  int
	PageSize         int
	Retries          int
	InsecureTLS      bool
	HuangguoAIURL    string
	HuangguoVideoURL string
	HongguoURL       string
	HuangjuURL       string
	HuangjuAPIURL    string
	YeguoURL         string
	YeguoAPIURL      string
	DSDURL           string
	GuipianURL       string
	HanxiaoquanURL   string
	HeitaoURL        string
	Token            string
	AESKeyHex        string
	InterfaceKey     string
	ParamKey         string
	ParamIV          string
	APIBase          string
	CDNURL           string
}

type Downloader struct {
	rankings                     rankingCache
	cfg                          Config
	client                       *http.Client
	streamClient                 *http.Client
	streamHostMu                 sync.Mutex
	streamHostFailures           map[string]nativeStreamHostFailureState
	providerMu                   sync.Mutex
	providerHosts                map[string]string
	duoduoSignMu                 sync.Mutex
	duoduoSign                   string
	duoduoSignRefreshMu          sync.Mutex
	duoduoSignRefreshAt          time.Time
	providerHealthMu             sync.Mutex
	providerHealth               map[string]providerEndpointHealth
	huangguoEdgeMu               sync.Mutex
	huangguoEdgeSession          *huangguoEdgeSession
	limiter                      *requestLimiter
	proxyRouter                  *proxyRouter
	hongguoOnce                  sync.Once
	hongguo                      *hongguoAppClient
	hongguoSDKOnce               sync.Once
	hongguoSDKSession            hongguoSDKClientSession
	huangjuOnce                  sync.Once
	huangju                      *huangjuAPIClient
	yeguoOnce                    sync.Once
	yeguo                        *yeguoAPIClient
	jinguoOnce                   sync.Once
	jinguo                       *jinguoAPIClient
	dsdCatalog                   dsdCatalogState
	diagnostics                  *diagnosticLog
	apiMu                        sync.Mutex
	apiBase                      string
	apiFailures                  map[string]time.Time
	legacyOnce                   sync.Once
	legacy                       *legacyAPIClient
	previewMu                    sync.Mutex
	previewSessions              map[string]*huangguoPreviewSession
	compatibilityMu              sync.RWMutex
	compatibilityRefreshMu       sync.Mutex
	compatibilityRefreshOnce     sync.Once
	compatibilityManifest        *providerCompatibilityManifest
	compatibilityLastFetch       time.Time
	compatibilityLastError       string
	compatibilityOrigin          string
	compatibilityStartupVerified atomic.Bool
	// stripAdsDisabled is set from the playback preference on every
	// resolve/preload/handoff/cast request; the zero value keeps the
	// default (stripping enabled) before the first request arrives.
	stripAdsDisabled              atomic.Bool
	hongguoRemoteMu               sync.RWMutex
	hongguoRemoteRefreshMu        sync.Mutex
	hongguoRemotePackage          hongguoSignedPublicPackage
	hongguoRemoteError            string
	hongguoCandidateMu            sync.Mutex
	hongguoCandidateStartup       sync.Once
	hongguoPlaybackMu             sync.Mutex
	hongguoPlaybackPreferredRoute string
	hongguoPlaybackPreferredUntil time.Time
	hongguoPlaybackModels         map[string]hongguoPlaybackModelCacheEntry
}

func defaultConfig() Config { return Config{MaxPagesPerSort: 50, PageSize: 30, Retries: 2} }

type nativeDrama struct {
	MetadataSchema     int    `json:"metadataSchema"`
	ID                 string `json:"id"`
	Source             string `json:"source"`
	SourceID           string `json:"sourceId"`
	SeriesGroupID      string `json:"seriesGroupId,omitempty"`
	SeriesSeasonNumber int    `json:"seriesSeasonNumber,omitempty"`
	SeriesSeasonUnit   string `json:"seriesSeasonUnit,omitempty"`
	DoubanID           string `json:"doubanId,omitempty"`
	IMDbID             string `json:"imdbId,omitempty"`
	Title              string `json:"title"`
	// OriginalTitle keeps the site-side name when Title was
	// corrected to the canonical work name (title_correction.go).
	OriginalTitle         string   `json:"originalTitle,omitempty"`
	Description           string   `json:"description"`
	Cover                 string   `json:"cover"`
	CoverCandidates       []string `json:"coverCandidates,omitempty"`
	FallbackCover         string   `json:"fallbackCover,omitempty"`
	ProviderFallbackCover string   `json:"providerFallbackCover,omitempty"`
	Episodes              int      `json:"episodes"`
	EpisodesVerified      bool     `json:"episodesVerified,omitempty"`
	Category              string   `json:"category"`
	VIP                   *bool    `json:"vip"`
	Heat                  string   `json:"heat,omitempty"`
	Views                 string   `json:"views,omitempty"`
	Score                 string   `json:"score,omitempty"`
	OnlineDate            string   `json:"onlineDate,omitempty"`
	Tags                  []string `json:"tags,omitempty"`
	ReleaseStatus         string   `json:"releaseStatus,omitempty"`
	Badge                 string   `json:"badge,omitempty"`
	DurationSec           int      `json:"durationSec,omitempty"`
}

type nativeInput struct {
	PrivateSourceToken          string                  `json:"privateSourceToken"`
	CustomModuleDigest          string                  `json:"customModuleDigest"`
	CustomRequestedCapabilities []string                `json:"customRequestedCapabilities"`
	CustomReviewConfirmed       bool                    `json:"customReviewConfirmed"`
	CustomRequestedDomains      []string                `json:"customRequestedDomains"`
	CustomMediaAuthConfirmed    bool                    `json:"customMediaAuthConfirmed"`
	CustomScript                string                  `json:"customScript"`
	ImportedHongguoURL          string                  `json:"importedHongguoURL"`
	CustomMethod                string                  `json:"customMethod"`
	CustomArgs                  []any                   `json:"customArgs"`
	CustomHost                  string                  `json:"customHost"`
	CustomHTTP                  string                  `json:"customHTTP"`
	CustomPublicPages           map[string]string       `json:"customPublicPages"`
	LAN                         json.RawMessage         `json:"lan"`
	ExpectedVersions            map[string]string       `json:"expectedVersions"`
	SystemProxy                 nativeSystemProxy       `json:"systemProxy"`
	Settings                    nativeResourceSettings  `json:"settings"`
	JobIDs                      []string                `json:"jobIds"`
	Board                       string                  `json:"board"`
	Entries                     []nativeDownloadEpisode `json:"entries"`
	JobID                       string                  `json:"jobId"`
	Command                     string                  `json:"command"`
	Action                      string                  `json:"action"`
	Directory                   string                  `json:"directory"`
	Source                      string                  `json:"source"`
	Page                        int                     `json:"page"`
	Query                       string                  `json:"query"`
	Category                    string                  `json:"category"`
	Sort                        string                  `json:"sort"`
	Filters                     map[string]string       `json:"filters"`
	Drama                       nativeDrama             `json:"drama"`
	Chapter                     Chapter                 `json:"chapter"`
	Index                       int                     `json:"index"`
	Quality                     int                     `json:"quality"`
	StripAds                    *bool                   `json:"stripAds"`
	Session                     string                  `json:"session"`
	Sequence                    int64                   `json:"sequence"`
	Device                      string                  `json:"device"`
	StartMS                     int64                   `json:"startMs"`
	Force                       bool                    `json:"force"`
	CacheOnly                   bool                    `json:"cacheOnly"`
	EpisodeCountIDs             []string                `json:"episodeCountIds"`
	VerificationCookie          string                  `json:"verificationCookie"`
	VerificationUserAgent       string                  `json:"verificationUserAgent"`
}

type nativeCatalogResult struct {
	Items       []nativeDrama `json:"items"`
	HasMore     bool          `json:"hasMore"`
	Page        int           `json:"page"`
	Warning     string        `json:"warning,omitempty"`
	LocalSearch bool          `json:"localSearch"`
	Fresh       bool          `json:"fresh"`
	hongguo     *hongguoCatalogState
	saveError   error
}

type nativePlan struct {
	FullEpisodeUnverified bool              `json:"fullEpisodeUnverified,omitempty"`
	ExpiresAt             int64             `json:"expiresAt,omitempty"`
	PrefetchedBytes       int64             `json:"prefetchedBytes,omitempty"`
	Local                 bool              `json:"local"`
	URL                   string            `json:"url"`
	Headers               map[string]string `json:"headers"`
	Key                   string            `json:"decryptionKey,omitempty"`
	Quality               int               `json:"quality"`
	Qualities             []int             `json:"qualities"`
	Session               string            `json:"session,omitempty"`
	RouteIndex            int               `json:"routeIndex"`
	RouteCount            int               `json:"routeCount"`
	RouteLabel            string            `json:"routeLabel,omitempty"`
}

type nativeDetailCacheEntry struct {
	Drama     nativeDrama
	Chapters  []Chapter
	Warning   string
	ExpiresAt time.Time
}

const nativeDetailCacheTTL = 5 * time.Minute
const nativeStaleDetailTTL = 30 * time.Second

type nativeEngine struct {
	manifestCatalogState     *manifestStateStore
	manifestMetadataCache    *manifestMetadataCache
	hongguoManifestCloud     hongguoManifestCloudState
	hongguoPrivateReviewOnce sync.Once
	privateSourceMu          sync.Mutex
	lanMu                    sync.Mutex
	lan                      *nativeLANServer
	settingsMu               sync.Mutex
	settings                 nativeResourceSettings
	readMu                   sync.Mutex
	reads                    map[string]nativeReadRequest
	readCount                int
	work                     map[string]bool
	downloads                *nativeDownloads
	downloader               *Downloader
	directory                string
	mu                       sync.Mutex
	catalogs                 map[string][]nativeDrama
	catalogStates            map[string]nativeCatalogState
	categoryOptions          map[string][]nativeCategory
	hongguoCatalog           *hongguoCatalogState
	recommendations          map[string]nativeRecommendationState
	catalogSaveError         error
	catalogWriteTimer        *time.Timer
	catalogWritePending      bool
	catalogWriteProtected    map[string]bool
	sourceSaveError          error
	covers                   *nativeCoverCache
	stream                   *nativeStreamServer
	cast                     nativeCast
	playbacks                map[string]nativePlaybackChoice
	playbackMu               sync.Mutex
	playbackSequence         int64
	playbackCancel           context.CancelFunc
	sourceTasks              map[string]*nativeSourceTask
	sourceRecords            map[string]nativeSourceRecord
	sourceCatalogMu          sync.Mutex
	sourceCatalogs           map[string]chan struct{}
	// 愛看 next-page prefetch (provider_ikanbot_speed.go):
	// one advisory background fetch at a time, cancelled by
	// any foreground 愛看 catalog/search request.
	ikanbotPrefetchMu     sync.Mutex
	ikanbotPrefetchKey    string
	ikanbotPrefetchCancel context.CancelFunc
	detailCache           map[string]nativeDetailCacheEntry
	// Set by deleteAllData before the data directory is wiped. Later
	// dispatches fail closed so nothing recreates data before the process
	// exits; a delete retry stays allowed.
	dataDeleted atomic.Bool
}

var nativeState struct {
	sync.Mutex
	engine *nativeEngine
}

func nativeText(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		for _, key := range []string{"url", "src", "cover", "image", "pic"} {
			if text := nativeText(v[key]); text != "" {
				return text
			}
		}
	case []any:
		for _, entry := range v {
			if text := nativeText(entry); text != "" {
				return text
			}
		}
	case json.Number:
		return string(v)
	case float64:
		return strconv.Itoa(int(v))
	case int:
		return strconv.Itoa(v)
	}
	return ""
}

func nativeCoverValueStrings(value any) []string {
	switch item := value.(type) {
	case string:
		// Duoduo sometimes HTML-escapes query separators inside image URLs,
		// even though the value is already inside JSON. Decode entities before
		// validating or extracting wrapped image CDN source URLs.
		value := html.UnescapeString(strings.TrimSpace(item))
		if value != "" {
			return []string{value}
		}
	case []any:
		var values []string
		for _, child := range item {
			values = append(values, nativeCoverValueStrings(child)...)
		}
		return values
	case []string:
		var values []string
		for _, child := range item {
			values = append(values, nativeCoverValueStrings(child)...)
		}
		return values
	case map[string]any:
		var result []string
		// Read only known artwork keys; do not treat arbitrary metadata URLs as posters.
		for _, key := range []string{
			"url", "src", "cover", "coverUrl", "cover_url",
			"image", "imageUrl", "image_url", "img", "pic", "picture",
			"poster", "posterUrl", "poster_url", "thumb", "thumbnail",
			"thumbnailUrl", "contentUrl", "large", "medium", "small",
			"original", "origin", "common", "grid",
		} {
			if child, ok := item[key]; ok {
				result = append(result, nativeCoverValueStrings(child)...)
			}
		}
		return result
	case map[string]string:
		var values []string
		for _, key := range []string{
			"url", "src", "cover", "coverUrl", "cover_url",
			"image", "imageUrl", "image_url", "img", "pic", "picture",
			"poster", "posterUrl", "poster_url", "thumb", "thumbnail",
			"thumbnailUrl", "contentUrl", "large", "medium", "small",
			"original", "origin", "common", "grid",
		} {
			if child, ok := item[key]; ok {
				values = append(values, nativeCoverValueStrings(child)...)
			}
		}
		return values
	}
	return nil
}

func nativeUniqueCoverAddresses(values ...string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func nativeNormalize(drama Drama) nativeDrama {
	source, sourceID, valid := splitProviderDramaID(drama.ID)
	id := strings.TrimSpace(drama.ID)
	if !valid {
		// Older provider parsers and persisted catalogue rows may keep the raw
		// numeric ID in ID while storing the provider identity separately.
		// Build the canonical source:id key so the Flutter poster widget does
		// not silently skip the image request because ID is empty/non-canonical.
		source = canonicalProviderSource(drama.Source)
		sourceID = strings.TrimSpace(drama.SourceID)
		if sourceID == "" {
			sourceID = id
		}
		valid = isHuangguoProviderSource(source) && sourceID != ""
		if valid {
			id = providerDramaID(source, sourceID)
		}
	} else {
		id = providerDramaID(source, sourceID)
	}

	var addresses []string
	for _, value := range []any{
		drama.Cover, drama.CoverURL, drama.CoverURLSnake,
		drama.Image, drama.ImageURL, drama.ImageURLSnake,
		drama.Img, drama.Pic, drama.Picture, drama.Poster,
		drama.Thumb, drama.Thumbnail, drama.CoverCandidates,
	} {
		for _, raw := range nativeCoverValueStrings(value) {
			address := ""
			if source == sourceCloudFront {
				address = legacyCoverURL(raw)
			} else {
				if strings.HasPrefix(raw, "//") {
					raw = "https:" + raw
				}
				if isProviderHTTPMediaURL(raw) {
					address = raw
				}
			}
			if address != "" {
				addresses = append(addresses, address)
			}
		}
	}
	addresses = nativeUniqueCoverAddresses(addresses...)
	cover := ""
	var candidates []string
	if len(addresses) > 0 {
		cover = addresses[0]
		candidates = append(candidates, addresses[1:]...)
	}

	episodes := 0
	for _, value := range []any{drama.TotalEpisode, drama.TotalEpisodeSnake, drama.EpisodeCount, drama.EpisodeCountSnake, drama.ChapterCount, drama.ChapterCountSnake, drama.Total, drama.Episodes} {
		if count, _ := strconv.Atoi(nativeText(value)); count > episodes {
			episodes = count
		}
	}
	durationSec := 0
	if value, err := strconv.Atoi(nativeText(drama.Duration)); err == nil && value > 0 && value <= 604800 {
		durationSec = value
	}
	episodes, badge := resolveCatalogEpisodeBadge(source, nativeDramaCategory(drama), drama.Remark, drama.Badge, episodes)
	displayTitle := drama.DisplayTitle()
	onlineDate := providerReleaseDate(drama.OnlineDate)
	if onlineDate == "" {
		onlineDate = strings.TrimSpace(drama.OnlineDate)
	}
	normalized := nativeDrama{MetadataSchema: 1, ID: id, Source: source, SourceID: sourceID,
		SeriesGroupID:      strings.TrimSpace(drama.SeriesGroupID),
		SeriesSeasonNumber: drama.SeriesSeasonNumber,
		SeriesSeasonUnit:   strings.TrimSpace(drama.SeriesSeasonUnit),
		DoubanID:           strings.TrimSpace(drama.DoubanID), IMDbID: duoduoNormalizeIMDbID(drama.IMDbID), Title: displayTitle,
		Description: cleanNewSourceDescription(firstNonEmpty(drama.Desc, drama.Intro)), Cover: cover, CoverCandidates: candidates, Episodes: episodes,
		EpisodesVerified: drama.EpisodesVerified || episodes > 0,
		Category:         nativeDramaCategory(drama), VIP: drama.VIP,
		Heat: drama.Heat, Views: drama.Views, Score: strings.TrimSpace(drama.Score), OnlineDate: onlineDate,
		Tags: append([]string(nil), drama.Tags...), ReleaseStatus: drama.ReleaseStatus, Badge: badge, DurationSec: durationSec}
	applyTitleCorrection(&normalized)
	return normalized
}

func nativeDramaCategory(drama Drama) string {
	category := firstNonEmpty(drama.CategoryName, drama.CategoryNameSnake, drama.TypeName, drama.TypeNameSnake, drama.SortName, drama.SortNameSnake, drama.Category)
	if category != "" {
		return category
	}
	switch drama.ChannelName {
	case "真人剧", "短剧", "漫剧", "AI 剧", "AI剧", "AI 短剧", "AI 漫剧", "AI 换脸", "AI 魔改":
		return drama.ChannelName
	}
	return ""
}

func newNativeEngine(directory string) (*nativeEngine, error) {
	if !filepath.IsAbs(directory) {
		return nil, errors.New("應用程式資料目錄無效")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	cfg := defaultConfig()
	cfg.dataDir = directory
	router := &proxyRouter{}
	d := &Downloader{cfg: cfg, providerHosts: map[string]string{}, proxyRouter: router,
		limiter: newRequestLimiter(4, 250*time.Millisecond), diagnostics: newDiagnosticLog(directory)}
	d.loadProviderCompatibilityCache()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	transport.MaxIdleConnsPerHost = 8
	transport.ResponseHeaderTimeout = 20 * time.Second
	transport.Proxy = router.proxy
	resolver := newDNSResolver(transport)
	cdn := newCDNTransport(transport, resolver)
	// Media requests may be redirected to a DNS-RPZ landing IP by the system
	// resolver. Only requests marked by doMediaRequestWithClient retry unknown-
	// authority TLS failures via public DoH, without weakening certificate checks.
	cdn.fallbackOnUnknownAuthority = true
	// Registration is a POST, so route only the two known Redfruit aliases
	// through a host-scoped verified DoH fallback. All other requests keep the
	// normal CDN-aware transport and proxy behaviour.
	providerTransport := &hostDoHTransport{
		base: transport, resolver: resolver, router: router,
		hosts: hongguoHTTPRegistrationHosts(), upstream: cdn,
	}
	checkRedirect := func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("片源重新導向次數過多")
		}
		if len(via) > 0 && !strings.EqualFold(request.URL.Host, via[0].URL.Host) {
			request.Header.Del("X-Preview-Token")
		}
		return nil
	}
	d.client = &http.Client{
		Transport:     newHuangguoBrowserTransport(providerTransport, d),
		Timeout:       45 * time.Second,
		CheckRedirect: checkRedirect,
	}
	streamTransport := newNativeStreamTransport(transport)
	streamCDN := newCDNTransport(streamTransport, newDNSResolver(streamTransport))
	streamCDN.fallbackOnUnknownAuthority = true
	d.streamClient = &http.Client{
		Transport:     newHuangguoBrowserTransport(streamCDN, d),
		Timeout:       45 * time.Second,
		CheckRedirect: checkRedirect,
	}
	engine := &nativeEngine{manifestMetadataCache: newManifestMetadataCache(), manifestCatalogState: &manifestStateStore{directory: directory}, downloader: d, directory: directory, catalogs: map[string][]nativeDrama{}, catalogStates: map[string]nativeCatalogState{}}
	engine.loadResourceSettings()
	d.loadRankingCache()
	engine.loadCatalogCache()
	engine.loadSourceRecords()
	engine.covers = newNativeCoverCache(directory, d)
	engine.downloads = newNativeDownloads(engine)
	// Background episode-count backfill persists proven counts
	// into this engine's catalog rows when its tail finishes.
	setCatalogCountPersistHook(engine.persistProvenCatalogCounts)
	return engine, nil
}

func NativeRequest(raw string) (result string) {
	defer func() {
		if recover() != nil {
			result = `{"ok":false,"error":"本機核心處理失敗，請重試"}`
		}
	}()
	var input nativeInput
	if len(raw) > 1<<20 || json.Unmarshal([]byte(raw), &input) != nil {
		return `{"ok":false,"error":"要求格式無效"}`
	}
	data, err := nativeDispatch(input)
	envelope := map[string]any{"ok": err == nil}
	if err != nil {
		envelope["error"] = publicError(err).Error()
		if errors.Is(err, errNativeLocalFile) {
			envelope["code"] = "local_media"
		}
		var backoff *requestBackoff
		if errors.As(err, &backoff) {
			envelope["code"] = "source_blocked"
			envelope["retryAt"] = backoff.until
		}
		source := canonicalProviderSource(input.Source)
		if source == "" {
			source = sourceFromDramaID(input.Drama.ID)
		}
		if source == sourceHongguo && (input.Action == "resolve" || input.Action == "prepareHandoff" || input.Action == "preload") {
			if code := hongguoAuthorizationFailureCode(err); code != "" {
				envelope["code"] = code
				// Only a fixed, redacted explanation crosses the UI boundary.
				_, explanation := hongguoPlaybackAccessStatus(err)
				envelope["error"] = explanation
			}
		}
		if !errors.Is(err, context.Canceled) && (input.Action == "catalog" || input.Action == "detail" || input.Action == "resolve") {
			nativeState.Lock()
			engine := nativeState.engine
			nativeState.Unlock()
			if engine != nil && nativeSourceAvailable(source) {
				engine.changeSourceRecord(source, func(record *nativeSourceRecord) {
					record.Error = publicError(err).Error()
					if backoff != nil {
						record.RetryAt = backoff.until
					}
					if !record.Running {
						record.Stage, record.FinishedAt = "存取失敗", time.Now()
					}
				})
			}
		}
	} else {
		envelope["data"] = data
	}
	body, marshalErr := json.Marshal(envelope)
	if marshalErr != nil {
		return `{"ok":false,"error":"無法讀取片源回傳的資料"}`
	}
	return string(body)
}

func nativeDispatch(input nativeInput) (any, error) {
	if err := nativeAuthorizeInput(input); err != nil {
		return nil, err
	}
	nativeState.Lock()
	if input.Action == "initialize" {
		if nativeState.engine == nil {
			engine, err := newNativeEngine(input.Directory)
			if err != nil {
				nativeState.Unlock()
				return nil, err
			}
			nativeState.engine = engine
		}
		engine := nativeState.engine
		nativeState.Unlock()

		// D-TV blocks the main application until a fresh, signed compatibility
		// manifest has been downloaded from the owner's GitHub repository.
		// A cached manifest never bypasses this startup check.
		refreshContext, cancel := context.WithTimeout(context.Background(), 24*time.Second)
		defer cancel()
		if err := engine.downloader.refreshProviderCompatibility(refreshContext); err != nil {
			return nil, fmt.Errorf("必須先更新 D-TV 片源相容性設定才能繼續使用：%w", err)
		}
		pureCoreStatus := importPureCorePresets(engine.directory)
		// The JS module is the Hongguo source; the retired native module
		// update machinery no longer runs at startup.
		engine.hongguoPrivateReviewOnce.Do(func() {
			// Optional cache updates get their own bounded context. A failed
			// download must not block the other sources from opening.
			updateCtx, stop := context.WithTimeout(context.Background(), 8*time.Second)
			defer stop()
			engine.checkAuthorizedSourceFeed(updateCtx)
		})
		return map[string]any{
			"version":               "0.2.17",
			"standalone":            true,
			"allSources":            buildAllSources == "true",
			"providerCompatibility": engine.downloader.providerCompatibilityStatus(),
			"pureCoreSources":       pureCoreStatus,
		}, nil
	}
	engine := nativeState.engine
	nativeState.Unlock()
	if engine == nil {
		return nil, errors.New("应用核心尚未就绪，请重新打开应用")
	}
	if engine.dataDeleted.Load() {
		switch input.Action {
		case "deleteAllData", "release", "cancelPlayback", "cancelRead":
			// A delete retry and teardown-style actions stay available.
		default:
			return nil, errors.New("全部資料已刪除，請重新開啟程式")
		}
	}
	if buildStreamingOnly == "true" {
		switch input.Action {
		case "downloads":
			return map[string]any{"jobs": []nativeDownloadJob{}}, nil
		case "enqueueDownloads", "controlDownloads", "controlDownloadBatch", "moveDownloads", "downloadDirectory", "storage", "localPlayback":
			return nil, errors.New("D-TV 僅支援線上播放")
		}
	}
	if !engine.downloader.compatibilityStartupVerified.Load() {
		return nil, errors.New("必須先完成 D-TV GitHub 片源相容性設定更新，才能使用片源與播放功能")
	}
	duration := 60 * time.Second
	if input.Action == "moveDownloads" {
		duration = 10 * time.Minute
	} else if input.Action == "preload" {
		duration = 15 * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	if input.Action == "preload" || input.Action == "prepareHandoff" || input.Session != "" && (input.Action == "catalog" || input.Action == "cached" || input.Action == "cachedPreview" || input.Action == "categories" || input.Action == "suggestions" || input.Action == "recommendations" || input.Action == "metadata" || input.Action == "seasons" || input.Action == "pureCoreInvoke") {
		work, finish, err := engine.beginRead(ctx, input)
		if err != nil {
			return nil, err
		}
		defer finish()
		ctx = work
	}
	switch input.Action {
	case "resolve", "fallback", "preload", "prepareHandoff", "cast":
		if input.StripAds != nil {
			engine.downloader.stripAdsDisabled.Store(!*input.StripAds)
		}
	}
	switch input.Action {
	case "catPawRuntimeProbe":
		return catPawRuntimeProbe(ctx)
	case "hongguoUpdateStatus":
		return engine.hongguoManifestCloud.updateStatus.snapshot(), nil
	case "authorizedSourceFeedStatus":
		return engine.authorizedSourceFeedStatus(), nil
	case "privateSourceCache":
		if developerPrivateSourceAccess != "true" {
			return nil, errors.New("僅開發測試版本提供私有庫管理")
		}
		switch input.Command {
		case "status":
			return engine.privateSourceStatus(), nil
		case "refresh":
			return engine.refreshPrivateSourceCache(ctx, input.PrivateSourceToken), nil
		default:
			return nil, errors.New("不支援的私有模組快取操作")
		}
	case "customSourcePreview":
		return previewCustomSource(ctx, input.CustomScript)
	case "customSourceInvoke":
		return invokeCustomSourceWorker(ctx, input.CustomScript, input.CustomMethod, input.CustomArgs, input.CustomHost, input.CustomPublicPages)
	case "customSourceVerifiedPreview":
		return engine.previewVerifiedExternalModule(ctx, input)
	case "pureCoreSources":
		return importPureCorePresets(engine.directory), nil
	case "pureCoreInvoke":
		var transport http.RoundTripper
		if engine.downloader != nil && engine.downloader.client != nil {
			transport = engine.downloader.client.Transport
		}
		return invokePureCoreModuleWithTransport(ctx, engine.directory, input.Source, input.CustomMethod, input.CustomArgs, transport)
	case "pureCoreSetEnabled":
		return pureCoreSetEnabledCommand(engine.directory, input.Source, input.Command)
	case "hongguoManifestCategories":
		return verifiedHongguoManifestCategories(ctx, input.CustomScript)
	case "providerCompatibility":
		if input.Command == "refresh" {
			if err := engine.downloader.refreshProviderCompatibility(ctx); err != nil {
				return engine.downloader.providerCompatibilityStatus(), err
			}
		}
		return engine.downloader.providerCompatibilityStatus(), nil
	case "lan":
		return engine.nativeLAN(ctx, input.Command, input.LAN)
	case "cast":
		return engine.nativeCast(ctx, input)
	case "updateSystemProxy":
		return true, engine.updateSystemProxy(input.SystemProxy)
	case "resourceSettings":
		return engine.resourceSettings(), nil
	case "saveResourceSettings":
		return engine.saveResourceSettings(input.Settings)
	case "testResourceConnection":
		return engine.testResourceConnection(ctx)
	case "setVerificationSession":
		if err := engine.saveVerificationSession(input.Source, input.VerificationCookie, input.VerificationUserAgent); err != nil {
			return nil, err
		}
		return map[string]bool{"saved": true}, nil
	case "verificationProbe":
		return engine.verificationProbe(ctx, input.Source)
	case "verificationStatus":
		return engine.verificationStatus(input.Source)
	case "clearVerificationSession":
		if err := engine.clearVerificationSession(input.Source); err != nil {
			return nil, err
		}
		return map[string]bool{"cleared": true}, nil
	case "clearSourceCache":
		return map[string]bool{"cleared": true}, engine.clearSourceCache()
	case "deleteAllData":
		return map[string]bool{"deleted": true}, engine.deleteAllData()
	case "controlDownloadBatch":
		return engine.downloads.controlBatchExpected(ctx, input.JobIDs, input.Command, input.ExpectedVersions)
	case "preload":
		return engine.nativePreload(ctx, input)
	case "prepareHandoff":
		return engine.nativeResolve(ctx, input)
	case "cancelRead":
		engine.cancelRead(input)
		return true, nil
	case "hongguoDevices":
		return engine.hongguoDevices(ctx, input.Force)
	case "recommendations":
		return engine.nativeRecommendations(ctx, input)
	case "cachedRecommendations":
		return engine.cachedRecommendations(input.Category)
	case "rankingBoards":
		boards := []rankingBoard{}
		for _, board := range rankingBoards {
			if nativeSourceAvailable(board.Source) {
				boards = append(boards, board)
			}
		}
		return map[string]any{"items": boards}, nil
	case "rankings":
		return engine.nativeRanking(ctx, input)
	case "suggestions":
		items, err := engine.suggestions(ctx, input.Query)
		return map[string]any{"items": items}, err
	case "downloadDirectory":
		engine.downloads.mu.Lock()
		root := engine.downloads.root
		engine.downloads.mu.Unlock()
		return map[string]string{"directory": root}, nil
	case "storage":
		return engine.storage()
	case "moveDownloads":
		return true, engine.moveDownloads(ctx, input.Directory)
	case "workLease":
		count, err := engine.workLease(input.JobID, input.Command)
		return map[string]int{"count": count}, err
	case "downloads":
		jobs, err := engine.downloads.snapshot()
		return map[string]any{"jobs": jobs}, err
	case "enqueueDownloads":
		added, err := engine.downloads.enqueueContext(ctx, input)
		return map[string]int{"added": added}, err
	case "controlDownloads":
		return true, engine.downloads.control(input.JobID, input.Command)
	case "localPlayback":
		plan, _, err := engine.downloads.localPlan(input.Drama.ID, input.Index)
		return plan, err
	case "catalogEpisodeCounts":
		// First-paint episode badges for the ppnix WebView
		// catalog (single-source ppnix never runs the native
		// catalog enrich): prove unknown TV counts from detail,
		// bounded wait behind the already-painted grid. Movie
		// ids are proven one work and never fetched; unknown
		// counts are absent, never fabricated.
		return map[string]any{"counts": engine.downloader.catalogEpisodeCounts(
			ctx, input.Source, input.EpisodeCountIDs)}, nil
	case "flushCatalogCache":
		return map[string]bool{"flushed": true}, engine.flushCatalogWrite()
	case "catalog":
		return engine.nativeCatalog(ctx, input)
	case "cached":
		if !validNativeCategory(canonicalProviderSource(input.Source), input.Category) {
			return nil, errors.New("內容分類無效")
		}
		return engine.nativeCached(nativeCatalogKey(input.Source, input.Category)), nil
	case "cachedPreview":
		if !validNativeCategory(canonicalProviderSource(input.Source), input.Category) {
			return nil, errors.New("內容分類無效")
		}
		return engine.nativeCachedPreview(nativeCatalogKey(input.Source, input.Category)), nil
	case "categories":
		items, err := engine.nativeCategories(ctx, input.Source, input.Force)
		return map[string]any{"items": items}, err
	case "catalogFilters":
		// Manifest preset sources expose the module's remote groups and
		// Duoduo exposes its verified year/area/class groups; other
		// native sources sort/filter locally over loaded metadata, so
		// they return no groups instead of inventing site parameters
		// that were not verified (hanxiaoquan's site sort/year lives
		// behind a browser-verification wall and is not bypassed).
		source := canonicalProviderSource(input.Source)
		if source == sourceDuoduo {
			return map[string]any{"items": duoduoFilterGroups()}, nil
		}
		if source == sourceXMOREX || source == sourceSex8zy ||
			source == sourceAV123 || source == sourceRou ||
			source == sourceShise {
			// XMOREX 素人/無碼 and sex8zy zone subcategories for
			// the 排序與篩選 panel (Chen 2026-12-21), plus
			// 123AV 業餘/無碼 subcategories and rou site sort
			// (audit B 2026-12-22); they are never chips or
			// work cards.
			if !validNativeCategory(source, strings.TrimSpace(input.Category)) {
				return nil, errors.New("內容分類無效")
			}
			category := strings.TrimSpace(input.Category)
			groups := newSourceFilterGroups(source, category)
			if source == sourceShise &&
				!shiseSubcategoriesHarvested() &&
				engine.downloader != nil {
				// The panel shows Chen's seed list either way;
				// read the navigation once so seed picks have
				// their real same-name paths harvested before
				// one is chosen. A failed read keeps the seed
				// panel and local sort sheet usable, and the
				// catalog load retries the harvest formally.
				_, _ = engine.downloader.fetchShiseCategories(ctx)
				groups = newSourceFilterGroups(source, category)
			}
			return map[string]any{"items": groups}, nil
		}
		if isRestrictedFilterSource(source) {
			// Older restricted sources (MissAV/ppp/madou/帝果）
			// and restricted short drama （野果/劇果） panel
			// groups (Chen 2026-12-22): subcategories, type/
			// region, studio, filter dimensions and sort.
			if !validNativeCategory(source, strings.TrimSpace(input.Category)) {
				return nil, errors.New("內容分類無效")
			}
			groups, err := engine.restrictedFilterGroups(ctx, source)
			return map[string]any{"items": groups}, err
		}
		if isGeneralNewSource(source) {
			// gimyai 類型/地區/年份/排序 groups for the
			// 排序與篩選 panel (Chen 2026-12-21); ppnix offers
			// none natively (WebView catalog).
			if !validNativeCategory(source, strings.TrimSpace(input.Category)) {
				return nil, errors.New("內容分類無效")
			}
			return map[string]any{"items": generalNewFilterGroups(
				source, strings.TrimSpace(input.Category))}, nil
		}
		if !isManifestPresetSource(source) {
			return map[string]any{"items": []catalogFilterGroup{}}, nil
		}
		if !validNativeCategory(source, strings.TrimSpace(input.Category)) {
			return nil, errors.New("內容分類無效")
		}
		groups, err := engine.downloader.manifestFilters(ctx, source, strings.TrimSpace(input.Category))
		return map[string]any{"items": groups}, err
	case "sourceStatus":
		return engine.sourceStatus(input.Source), nil
	case "sourceJob":
		return engine.startSourceTask(input.Source, input.Command, input.Drama)
	case "cancelSourceJob":
		return engine.cancelSourceTask(input.Source), nil
	case "cover":
		return engine.loadCover(ctx, input.Drama, input.Force)
	case "prepareCover":
		return engine.prepareCover(ctx, input.Drama)
	case "detail":
		if input.Drama.Source == sourceHongguo {
			ctx = engine.manifestModuleContext(ctx, input.CustomScript)
		}
		return engine.nativeDetail(ctx, input.Drama)
	case "seasons":
		return engine.nativeSeasons(ctx, input.Drama)
	case "metadata":
		return engine.nativeMetadata(ctx, input.Drama)
	case "tmdbCast":
		// Detail-page cast row for general sources. Fail-closed without
		// a staged TMDB credential; never blocks detail or playback.
		return engine.nativeTMDBCast(ctx, input.Drama), nil
	case "followCheck":
		return engine.nativeFollowCheck(ctx, input.Drama)
	case "resolve", "fallback":
		playback, finish, err := engine.nativeBeginPlayback(ctx, input.Sequence)
		if err != nil {
			return nil, err
		}
		defer finish()
		if input.Action == "fallback" {
			return engine.nativeNextPlayback(playback, input.Session)
		}
		return engine.nativeResolve(playback, input)
	case "cancelPlayback":
		engine.nativeCancelPlayback(input.Sequence)
		return true, nil
	case "release":
		engine.nativeReleasePlayback(input.Session)
		return true, nil
	default:
		return nil, errors.New("不支持的应用操作")
	}
}

func (engine *nativeEngine) nativeCatalog(ctx context.Context, input nativeInput) (nativeCatalogResult, error) {
	source := canonicalProviderSource(input.Source)
	if !isHuangguoProviderSource(source) {
		return nativeCatalogResult{}, errors.New("請選擇有效的片源")
	}
	if retiredCatalogSource(source) {
		return nativeCatalogResult{}, retiredSourceError(source)
	}
	category := strings.TrimSpace(input.Category)
	if !validNativeCategory(source, category) {
		return nativeCatalogResult{}, errors.New("內容分類無效")
	}
	cacheKey := nativeCatalogKey(source, category)
	if err := ctx.Err(); err != nil {
		return nativeCatalogResult{}, err
	}
	page := max(1, input.Page)
	query := strings.TrimSpace(input.Query)
	if source == sourceIkanBot && !isIkanbotPrefetch(ctx) {
		// Foreground 愛看 request takes the catalog lock /
		// host back from any advisory next-page prefetch.
		engine.cancelIkanbotPrefetch()
	}
	duoduoSort := ""
	if source == sourceDuoduo && query == "" {
		duoduoSort = strings.TrimSpace(input.Sort)
		if duoduoSort == "" {
			duoduoSort = "hits"
		}
		switch duoduoSort {
		case "hits", "time", "score", "year":
		default:
			return nativeCatalogResult{}, errors.New("多多影視排序選項無效")
		}
	}
	// Manifest preset sources (kkys/fourkvm) take the module's own
	// sort/filter selection; validate it against the per-source allowlist
	// and bypass the unfiltered catalog cache while any filter is active
	// (same treatment as Duoduo's non-default remote sort).
	manifestFilters := map[string]string{}
	if isManifestPresetSource(source) && query == "" {
		for key, value := range input.Filters {
			if strings.TrimSpace(value) != "" {
				manifestFilters[key] = strings.TrimSpace(value)
			}
		}
		if !validManifestFilters(source, manifestFilters) {
			return nativeCatalogResult{}, errors.New(manifestSourceName(source) + "篩選選項無效")
		}
	}
	newSourceFilters := map[string]string{}
	if (source == sourceXMOREX || source == sourceSex8zy ||
		source == sourceAV123 || source == sourceRou ||
		source == sourceShise) && query == "" {
		for key, value := range input.Filters {
			if strings.TrimSpace(value) != "" {
				newSourceFilters[key] = strings.TrimSpace(value)
			}
		}
		if !validNewSourceFilters(source, newSourceFilters) {
			return nativeCatalogResult{}, errors.New(newSourceName(source) + "篩選選項無效")
		}
	}
	generalFilters := map[string]string{}
	if isGeneralNewSource(source) && query == "" {
		for key, value := range input.Filters {
			if strings.TrimSpace(value) != "" {
				generalFilters[key] = strings.TrimSpace(value)
			}
		}
		if !validGeneralNewFilters(source, generalFilters) {
			return nativeCatalogResult{}, errors.New(generalNewName(source) + "篩選選項無效")
		}
	}
	restrictedFilters := map[string]string{}
	if isRestrictedFilterSource(source) && query == "" {
		for key, value := range input.Filters {
			if strings.TrimSpace(value) != "" {
				restrictedFilters[key] = strings.TrimSpace(value)
			}
		}
		if !validRestrictedFilters(source, restrictedFilters) {
			return nativeCatalogResult{}, errors.New("排序與篩選選項無效")
		}
	}
	duoduoFilters := map[string]string{}
	if source == sourceDuoduo && query == "" {
		for key, value := range input.Filters {
			if strings.TrimSpace(value) != "" {
				duoduoFilters[key] = strings.TrimSpace(value)
			}
		}
		if !validDuoduoFilters(duoduoFilters) {
			return nativeCatalogResult{}, errors.New("多多影視篩選選項無效")
		}
	}
	bypassUnsortedDuoduoCache :=
		source == sourceDuoduo && query == "" && (duoduoSort != "hits" || len(duoduoFilters) > 0) ||
			len(manifestFilters) > 0 || len(generalFilters) > 0 ||
			len(newSourceFilters) > 0 || len(restrictedFilters) > 0
	if query == "" && !bypassUnsortedDuoduoCache {
		if retried, err := engine.retryCatalogSave(); retried {
			cached := engine.nativeCached(cacheKey)
			if err != nil || len(cached.Items) > 0 {
				return cached, nil
			}
		}
	}
	if query == "" && page == 1 && !input.Force && !bypassUnsortedDuoduoCache {
		if cached := engine.nativeCached(cacheKey); cached.Fresh {
			if source == sourceIkanBot && cached.HasMore {
				engine.scheduleIkanbotPrefetch(category, cached.Page+1)
			}
			return cached, nil
		}
	}
	// 愛看 load-more cache serve: the next page prefetched in
	// the background (or loaded earlier this TTL) is already
	// merged into the cached catalog, so load-more returns it
	// instantly instead of re-fetching the page. The UI merges
	// by id and continues from result.Page+1.
	if source == sourceIkanBot && query == "" && page > 1 && !input.Force {
		if cached := engine.nativeCached(cacheKey); cached.Fresh &&
			cached.Page >= page && len(cached.Items) > 0 {
			if cached.HasMore {
				engine.scheduleIkanbotPrefetch(category, cached.Page+1)
			}
			return cached, nil
		}
	}
	if source == sourceHongguo && query == "" {
		ctx = engine.catPawPublicCatalogContext(ctx)
	}
	d := engine.downloader
	result := nativeCatalogResult{Items: []nativeDrama{}, Page: page}
	if query != "" && source == sourceHongguo {
		ctx = engine.manifestModuleContext(ctx, input.CustomScript)
		var entry hongguoSearchEntry
		var err error
		if page == 1 {
			entry, err = d.searchHongguoDramas(ctx, query)
		} else if keyword, keywordErr := hongguoSearchKeyword(query); keywordErr != nil {
			err = keywordErr
		} else {
			entry, err = d.fetchHongguoSearchPage(ctx, keyword, page)
		}
		if err != nil {
			return result, err
		}
		for _, drama := range entry.Dramas {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.Warning, result.HasMore = entry.Warning, entry.HasMore
		return result, nil
	}
	if query != "" && source == sourceHuangguoAI {
		items, more, err := d.searchHuangguoAI(ctx, page, query)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && source == sourceHuangju {
		items, more, err := d.fetchHuangjuCatalogPage(ctx, page, "", query)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && source == sourceDuoduo {
		items, more, err := d.fetchDuoduoCatalogPage(ctx, page, "", query)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && source == sourceHanxiaoquan {
		items, more, err := d.fetchHanxiaoquanCatalogPage(ctx, page, "", query)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && source == sourceHeitao {
		items, more, err := d.fetchHeitaoCatalogPage(ctx, page, "", query)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && isManifestPresetSource(source) {
		items, more, err := d.fetchManifestCatalog(ctx, source, page, "", query, nil)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && source == sourceIkanBot {
		items, more, err := d.fetchIkanbotCatalogPage(ctx, page, "", query)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && source == sourceChaoliu {
		items, more, err := d.fetchChaoliuCatalogPage(ctx, page, "", query)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && (source == sourceJable || isGeneralNewSource(source)) {
		items, more, err := d.fetchBlockedSourceCatalog(ctx, source, page, "", query)
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && (source == sourceMissAV || source == sourcePPP || source == sourceMadou || isNewRestrictedSource(source)) {
		var items []Drama
		var more bool
		var err error
		if isNewRestrictedSource(source) {
			items, more, err = d.fetchNewSourceCatalog(ctx, source, page, "", query)
		} else {
			items, more, err = d.fetchAdultCatalog(ctx, source, page, "", query)
		}
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" && (source == sourceYeguo || source == sourceDSD || source == sourceJinguo) {
		var items []Drama
		var more bool
		var err error
		if source == sourceYeguo {
			items, more, err = d.fetchYeguoCatalogPage(ctx, page, "", query)
		} else if source == sourceJinguo {
			items, more, err = d.fetchJinguoCatalogPage(ctx, page, "", query)
		} else {
			items, more, err = d.fetchDSDCatalogPage(ctx, page, "", query)
		}
		if err != nil {
			return result, err
		}
		for _, drama := range items {
			result.Items = append(result.Items, nativeNormalize(drama))
		}
		result.HasMore = more
		return result, nil
	}
	if query != "" {
		engine.mu.Lock()
		items := append([]nativeDrama{}, engine.catalogs[source]...)
		engine.mu.Unlock()
		for _, item := range items {
			text := hongguoSearchText(item.Title + " " + item.Description + " " + strings.Join(item.Tags, " "))
			matches := true
			for _, word := range strings.Fields(query) {
				matches = matches && strings.Contains(text, hongguoSearchText(word))
			}
			if matches {
				result.Items = append(result.Items, item)
			}
		}
		result.LocalSearch = true
		return result, nil
	}
	unlock, lockErr := engine.lockSourceCatalog(ctx, source)
	if lockErr != nil {
		return nativeCatalogResult{}, lockErr
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	var items []Drama
	var err error
	var hongguoWebsiteErr error
	switch source {
	case sourceHongguo:
		engine.mu.Lock()
		known := make(map[string]bool, len(engine.catalogs[cacheKey]))
		for _, drama := range engine.catalogs[cacheKey] {
			known[drama.ID] = true
		}
		engine.mu.Unlock()
		ctx = context.WithValue(ctx, libraryKnownKey{}, known)
		if page > 1 {
			ctx = context.WithValue(ctx, libraryMoreKey{}, true)
		}
		items, err = d.fetchHongguoAppCatalogCategory(ctx, category)
		state := d.hongguoCatalogSnapshot()
		if shouldFetchHongguoWebsiteHistory(ctx, category, state) {
			// The App API may exhaust at a much smaller catalog size than the
			// public website. Continue with independent, resumable website cursors.
			var websiteItems []Drama
			websiteItems, hongguoWebsiteErr = d.fetchHongguoWebsiteCatalogPage(ctx)
			items = append(items, websiteItems...)
			if hongguoWebsiteErr != nil {
				err = errors.Join(err, hongguoWebsiteErr)
			}
			state = d.hongguoCatalogSnapshot()
		}
		result.hongguo = state
		result.HasMore = hongguoCatalogHasMoreForContext(ctx, category, state)
		// No silent public-website fallback when the App landpage fails:
		// the error surfaces formally (stale cache paints first in the
		// UI). The website history continuation above only runs after
		// the App cursor is exhausted, as in 1.0.7.
	case sourceHuangguoAI:
		items, result.HasMore, err = d.fetchHuangguoAICatalogPageFiltered(ctx, page, category, restrictedFilters)
	case sourceHuangju:
		items, result.HasMore, err = d.fetchHuangjuCatalogPageFiltered(ctx, page, category, "", restrictedFilters)
	case sourceYeguo:
		items, result.HasMore, err = d.fetchYeguoCatalogPageFiltered(ctx, page, category, "", restrictedFilters)
	case sourceJinguo:
		items, result.HasMore, err = d.fetchJinguoCatalogPageFiltered(ctx, page, category, "", restrictedFilters)
	case sourceDSD:
		items, result.HasMore, err = d.fetchDSDCatalogPageFiltered(ctx, page, category, "", restrictedFilters)
	case sourceDuoduo:
		items, result.HasMore, err = d.fetchDuoduoCatalogFiltered(ctx, page, category, "", duoduoFilters, duoduoSort)
	case sourceHanxiaoquan:
		items, result.HasMore, err = d.fetchHanxiaoquanCatalogPage(ctx, page, category, "")
	case sourceHeitao:
		items, result.HasMore, err = d.fetchHeitaoCatalogPage(ctx, page, category, "")
	case sourceFourKVM, sourceKKYS, sourceXYKK, sourceNunuyy:
		items, result.HasMore, err = d.fetchManifestCatalog(ctx, source, page, category, "", manifestFilters)
	case sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceShise:
		items, result.HasMore, err = d.fetchNewSourceCatalogFiltered(ctx, source, page, category, "", newSourceFilters)
	case sourceMissAV, sourcePPP, sourceMadou:
		items, result.HasMore, err = d.fetchAdultCatalogFiltered(ctx, source, page, category, "", restrictedFilters)
	case sourceIkanBot:
		items, result.HasMore, err = d.fetchIkanbotCatalogPage(ctx, page, category, "")
	case sourceJable:
		items, result.HasMore, err = d.fetchBlockedSourceCatalog(ctx, source, page, category, "")
	case sourcePPNix, sourceGimyAI, sourceMaple:
		items, result.HasMore, err = d.fetchGeneralNewCatalog(ctx, source, page, category, "", generalFilters)
	case sourceChaoliu:
		items, result.HasMore, err = d.fetchChaoliuCatalogPage(ctx, page, category, "")
	case sourceHuangguoVideo:
		address := fmt.Sprintf("%s/videos?page=%d", d.providerBaseURL(source), page)
		if category != "" {
			address += "&category=" + url.QueryEscape(category)
		}
		// Harvested Sort/Tags selections reload through the
		// site's own query keys (validated in
		// validRestrictedFilters; device-pending behind the
		// site's 403 wall).
		for _, entry := range huangguoVideoFilterKeys {
			if value := restrictedFilters[entry.key]; value != "" {
				address += "&" + entry.key + "=" + url.QueryEscape(value)
			}
		}
		var body string
		body, err = d.fetchProviderText(ctx, address, d.providerBaseURL(source)+"/")
		if err == nil {
			items = parseHuangguoVideoCards(body, address)
		}
		result.HasMore = len(items) >= 20
	case sourceCloudFront:
		items, result.HasMore, err = d.fetchLegacyCatalogCategoryPage(ctx, page, category)
	}
	if err != nil && len(items) == 0 {
		// Remote-listing update failure (Chen #2993, generalized
		// 2026-12-22): show the last
		// complete listing with the failure as a retryable
		// warning instead of an empty error screen. Only the
		// unfiltered chip listing has a saved complete catalog
		// under this key; a filtered fetch must not be answered
		// with the unfiltered listing spliced in its place.
		if nativeRemoteListingSource(source) && query == "" &&
			len(generalFilters) == 0 && len(newSourceFilters) == 0 &&
			len(restrictedFilters) == 0 && ctx.Err() == nil {
			if cached, ok := engine.gimyLastCatalog(
				cacheKey, publicError(err).Error()); ok {
				return cached, nil
			}
		}
		return result, err
	}
	if len(items) == 0 && page == 1 && source != sourceHuangju && source != sourceYeguo && source != sourceJinguo && source != sourceDSD && source != sourceDuoduo && source != sourceHanxiaoquan && source != sourceHeitao {
		if nativeRemoteListingSource(source) && query == "" &&
			len(generalFilters) == 0 && len(newSourceFilters) == 0 &&
			len(restrictedFilters) == 0 && ctx.Err() == nil {
			if cached, ok := engine.gimyLastCatalog(
				cacheKey, "片源尚未提供劇集，請稍後重新整理"); ok {
				return cached, nil
			}
		}
		return result, errors.New("片源尚未提供劇集，請稍後重新整理")
	}
	if err != nil {
		result.Warning = publicError(err).Error()
	}
	seen := map[string]bool{}
	for _, drama := range items {
		if drama.ID == "" || seen[drama.ID] {
			continue
		}
		seen[drama.ID] = true
		result.Items = append(result.Items, nativeNormalize(drama))
	}
	if !bypassUnsortedDuoduoCache {
		engine.saveCatalogCache(cacheKey, &result)
	}
	if hongguoWebsiteErr != nil {
		return result, hongguoWebsiteErr
	}
	if source == sourceIkanBot && query == "" && result.HasMore &&
		result.Warning == "" && !isIkanbotPrefetch(ctx) {
		engine.scheduleIkanbotPrefetch(category, result.Page+1)
	}
	return result, nil
}


// Trailers are not episodes on any film/TV source (Chen
// 2027-01-01, first 努努 Gatto then all film sources): a
// 預告片/先導片/片花/trailer entry is deleted, never numbered
// or kept as a playable line.
func isTrailerChapterTitle(title string) bool {
	t := strings.TrimSpace(title)
	for _, marker := range []string{"預告", "预告", "先導", "先导", "片花", "花絮", "花絮"} {
		if strings.Contains(t, marker) {
			return true
		}
	}
	switch strings.ToLower(t) {
	case "trailer", "teaser", "preview":
		return true
	}
	return false
}

func filmSourceTrailersRemoved(source string, chapters []Chapter) []Chapter {
	switch source {
	case sourceDuoduo, sourceHanxiaoquan, sourceIkanBot, sourceFourKVM,
		sourceKKYS, sourceXYKK, sourceNunuyy, sourcePPNix, sourceGimyAI,
		sourceMaple:
	default:
		return chapters
	}
	kept := chapters[:0]
	for _, chapter := range chapters {
		if isTrailerChapterTitle(chapter.Title) ||
			isTrailerChapterTitle(chapter.EpisodeString(0)) {
			continue
		}
		kept = append(kept, chapter)
	}
	return kept
}

func (engine *nativeEngine) nativeDetail(ctx context.Context, drama nativeDrama) (any, error) {
	source, sourceID, valid := splitProviderDramaID(drama.ID)
	if !valid {
		return nil, errors.New("劇集資訊無效，請重新整理片庫")
	}
	drama.ID = providerDramaID(source, sourceID)
	drama.Source, drama.SourceID = source, sourceID
	if retiredCatalogSource(source) {
		return nil, retiredSourceError(source)
	}

	now := time.Now()
	engine.mu.Lock()
	cached, hasCached := engine.detailCache[drama.ID]
	if hasCached && source == sourceHongguo && !hongguoChaptersValid(sourceID, cached.Chapters) {
		delete(engine.detailCache, drama.ID)
		hasCached = false
	}
	if hasCached && source == sourceGimyAI &&
		!gimyTitlesMatch(drama.Title, cached.Drama.Title) {
		// A cached detail naming another work than the card
		// that opened it (spliced card identity, Chen:
		// 《快樂老家第二季》 poster -> 《東張西望》粵語） must
		// never serve; drop it and re-parse below, where the
		// fresh detail is identity-checked the same way.
		delete(engine.detailCache, drama.ID)
		hasCached = false
	}
	if hasCached && now.Before(cached.ExpiresAt) {
		cachedDrama := mergeNativeDrama(cached.Drama, drama)
		chapters := filmSourceTrailersRemoved(source, append([]Chapter(nil), cached.Chapters...))
		warning := cached.Warning
		engine.mu.Unlock()
		// The opened detail proves the count; heal its catalog
		// card on return instead of leaving episodes=0 frozen.
		rememberDetailEpisodeCount(source, sourceID,
			Drama{TotalEpisode: cachedDrama.Episodes, CategoryName: cachedDrama.Category}, chapters)
		applyTitleCorrection(&cachedDrama)
		return map[string]any{"drama": cachedDrama, "chapters": chapters, "warning": warning}, nil
	}
	stale, hasStale := cached, hasCached && len(cached.Chapters) > 0
	if hasCached {
		delete(engine.detailCache, drama.ID)
	}
	engine.mu.Unlock()

	var title string
	var raw Drama
	var chapters []Chapter
	var err error
	switch source {
	case sourceHuangguoAI:
		raw, chapters, err = engine.downloader.fetchHuangguoAIDetail(ctx, sourceID)
	case sourceHuangguoVideo:
		raw, chapters, err = engine.downloader.fetchHuangguoVideoDetail(ctx, sourceID)
	case sourceCloudFront:
		raw, chapters, err = engine.downloader.fetchLegacyDetail(ctx, sourceID)
	case sourceHuangju:
		raw, chapters, err = engine.downloader.fetchHuangjuDetail(ctx, sourceID)
	case sourceYeguo:
		raw, chapters, err = engine.downloader.fetchYeguoDetail(ctx, sourceID)
	case sourceJinguo:
		raw, chapters, err = engine.downloader.fetchJinguoDetail(ctx, sourceID)
	case sourceDSD:
		raw, chapters, err = engine.downloader.fetchDSDDetail(ctx, sourceID)
	case sourceDuoduo:
		raw, chapters, err = engine.downloader.fetchDuoduoDetailWithCategory(ctx, sourceID, drama.Category)
	case sourceHanxiaoquan:
		raw, chapters, err = engine.downloader.fetchHanxiaoquanDetail(ctx, sourceID)
	case sourceHeitao:
		lookupSourceID := sourceID
		if webProviderNumericID.MatchString(strings.TrimSpace(drama.SourceID)) {
			lookupSourceID = strings.TrimSpace(drama.SourceID)
		}
		raw, chapters, err = engine.downloader.fetchHeitaoDetailWithFallback(
			ctx, sourceID, lookupSourceID, drama.Title,
		)
	case sourceFourKVM, sourceKKYS, sourceXYKK, sourceNunuyy:
		raw, chapters, err = engine.downloader.fetchManifestDetail(ctx, source, sourceID)
	case sourceAV123, source7MMTV, sourceRou, sourceXMOREX, sourceSex8zy, sourceShise, source5lxtv:
		raw, chapters, err = engine.downloader.fetchNewSourceDetail(ctx, source, sourceID)
	case sourceMissAV, sourcePPP, sourceMadou:
		raw, chapters, err = engine.downloader.fetchAdultDetail(ctx, source, sourceID)
	case sourceIkanBot:
		raw, chapters, err = engine.downloader.fetchIkanbotDetail(ctx, sourceID)
	case sourcePPNix, sourceGimyAI, sourceMaple:
		raw, chapters, err = engine.downloader.fetchGeneralNewDetail(ctx, source, sourceID)
	case sourceJable:
		raw, chapters, err = engine.downloader.fetchJableDetail(ctx, sourceID)
	default:
		title, chapters, err = engine.downloader.GetHuangguoChapters(ctx, source, sourceID)
	}
	if err != nil {
		// A Duoduo item can have valid official metadata and complete season
		// information even when this particular season has no public direct
		// playback line. Return the metadata instead of aborting the detail
		// request, so the UI can still load the series selector and switch seasons.
		if source == sourceDuoduo && errors.Is(err, errDuoduoNoDirectPlayback) {
			if raw.ID == drama.ID && raw.SourceID == sourceID {
				drama = mergeNativeDrama(drama, nativeNormalize(raw))
				if episodeCount := duoduoDramaEpisodeCount(raw); episodeCount > 0 {
					drama.Episodes = episodeCount
				}
			}
			return map[string]any{
				"drama":    drama,
				"chapters": []Chapter{},
				"warning":  publicError(err).Error(),
			}, nil
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			if hasStale {
				stale.Drama = mergeNativeDrama(stale.Drama, drama)
				stale.Warning = "片源回應逾時，暫時顯示上次載入的劇集清單。"
				stale.ExpiresAt = time.Now().Add(nativeStaleDetailTTL)
				engine.mu.Lock()
				if engine.detailCache == nil {
					engine.detailCache = make(map[string]nativeDetailCacheEntry)
				}
				engine.detailCache[drama.ID] = stale
				engine.mu.Unlock()
				return map[string]any{
					"drama":    stale.Drama,
					"chapters": append([]Chapter(nil), stale.Chapters...),
					"warning":  stale.Warning,
				}, nil
			}
			return nil, errors.New("取得劇集清單逾時；請重試，若持續發生請改用其他片源。")
		}
		return nil, err
	}
	chapters = filmSourceTrailersRemoved(source, chapters)
	if len(chapters) == 0 {
		return nil, errors.New("该剧暂时没有可播放的分集")
	}
	if source == sourceGimyAI && !gimyTitlesMatch(drama.Title, raw.Title) {
		// Card identity spliced upstream (cache/catalog): the
		// detail page is a different work than the poster that
		// was tapped. Fail formally for a catalog refresh
		// instead of displaying (and persisting) the wrong
		// work under this card.
		return nil, errors.New("作品身分不一致，請重新整理目錄後重試")
	}
	if title != "" && title != "短剧" {
		drama.Title = title
	}
	if raw.ID == drama.ID {
		fresh := nativeNormalize(raw)
		if source == sourceHeitao && webProviderNumericID.MatchString(strings.TrimSpace(raw.SourceID)) {
			// Keep the app's original identity (favorites/watch history) while
			// persisting the replacement provider ID used for future requests.
			fresh.ID = drama.ID
			fresh.Source = sourceHeitao
			fresh.SourceID = strings.TrimSpace(raw.SourceID)
		}
		drama = mergeNativeDrama(drama, fresh)
	}
	if source == sourceHongguo {
		raw := engine.downloader.hongguoCachedDrama(Drama{ID: drama.ID, Title: drama.Title, Source: source})
		drama = mergeNativeDrama(drama, nativeNormalize(raw))
	}
	resolvedSourceID := sourceID
	if source == sourceHeitao && webProviderNumericID.MatchString(strings.TrimSpace(raw.SourceID)) {
		resolvedSourceID = strings.TrimSpace(raw.SourceID)
	}
	drama.Source, drama.SourceID, drama.Episodes = source, resolvedSourceID, len(chapters)
	if source == sourceDuoduo {
		if episodeCount := duoduoChapterEpisodeCount(chapters); episodeCount > 0 {
			drama.Episodes = episodeCount
		}
	}
	if source == sourceHuangju || source == sourceYeguo || source == sourceJinguo {
		drama.Episodes = max(drama.Episodes, nativeNormalize(raw).Episodes)
	}
	rememberDetailEpisodeCount(source, resolvedSourceID, raw, chapters)
	// 片名校正：known alias / cached first, else 豆瓣/TMDB/維基
	// exact-or-alias unique consensus (bounded, detail-time
	// only); ambiguity keeps the site title.
	engine.downloader.correctDetailTitle(ctx, &drama)
	warning := ""
	if err := engine.saveDetailMetadata(drama); err != nil {
		warning = err.Error()
	}

	entry := nativeDetailCacheEntry{
		Drama:     drama,
		Chapters:  append([]Chapter(nil), chapters...),
		Warning:   warning,
		ExpiresAt: time.Now().Add(nativeDetailCacheTTL),
	}
	engine.mu.Lock()
	if engine.detailCache == nil {
		engine.detailCache = make(map[string]nativeDetailCacheEntry)
	}
	if len(engine.detailCache) >= 256 {
		cacheNow := time.Now()
		for key, value := range engine.detailCache {
			if !cacheNow.Before(value.ExpiresAt) {
				delete(engine.detailCache, key)
			}
		}
		if len(engine.detailCache) >= 256 {
			oldestKey := ""
			var oldest time.Time
			for key, value := range engine.detailCache {
				if oldestKey == "" || value.ExpiresAt.Before(oldest) {
					oldestKey, oldest = key, value.ExpiresAt
				}
			}
			if oldestKey != "" {
				delete(engine.detailCache, oldestKey)
			}
		}
	}
	engine.detailCache[drama.ID] = entry
	engine.mu.Unlock()
	return map[string]any{
		"drama":    drama,
		"chapters": append([]Chapter(nil), chapters...),
		"warning":  warning,
	}, nil
}

func (engine *nativeEngine) nativeResolve(ctx context.Context, input nativeInput) (nativePlan, error) {
	legacySource, legacySourceID, _ := strings.Cut(strings.TrimSpace(input.Drama.ID), ":")
	source, sourceID, valid := splitProviderDramaID(input.Drama.ID)
	if !valid {
		return nativePlan{}, errors.New("劇集資訊無效")
	}
	if canonicalProviderSource(legacySource) == legacyKanmMovieSource && canonicalProviderSource(input.Chapter.Source) == legacyKanmMovieSource {
		oldPrefix := providerChapterID(legacyKanmMovieSource, legacySourceID, "")
		if strings.HasPrefix(input.Chapter.ID, oldPrefix) {
			episodeKey := strings.TrimPrefix(input.Chapter.ID, oldPrefix)
			input.Chapter.ID = providerChapterID(source, sourceID, episodeKey)
			input.Chapter.Source = source
		}
	}
	input.Drama.ID = providerDramaID(source, sourceID)
	input.Drama.Source, input.Drama.SourceID = source, sourceID
	if buildStreamingOnly != "true" && !input.Force && engine.downloads != nil {
		if plan, found, err := engine.downloads.localPlan(input.Drama.ID, input.Index); found || err != nil {
			if input.Action != "prepareHandoff" || !errors.Is(err, errNativeLocalFile) {
				return plan, err
			}
		}
	}
	task := Task{DramaID: input.Drama.ID, DramaTitle: input.Drama.Title, Chapter: input.Chapter, Index: input.Index, Total: input.Drama.Episodes, ReleaseStatus: input.Drama.ReleaseStatus}
	if source == sourceHongguo {
		ctx = context.WithValue(ctx, hongguoPlaybackOriginKey{}, input.Action)
	}
	if input.Command == "importedHongguoPublic" {
		return nativePlan{}, errors.New("舊版紅果模組已停用")
	}
	ctx = engine.manifestPlaybackActionContext(ctx, source, input.Action, input.CustomScript)
	resolveStart := time.Now()
	media, err := engine.downloader.resolveProviderMedia(ctx, task)
	if source == sourceHongguo {
		engine.downloader.recordHongguoPlaybackStage("provider_resolve", err, time.Since(resolveStart))
	}
	if err != nil {
		return nativePlan{}, err
	}
	choice := nativeInitialPlaybackChoice(media, input.Quality, task)
	if source == sourceHongguo {
		choice.manifestScript, _ = ctx.Value(manifestRankingScriptKey{}).(string)
	}
	if nativePlaybackRouteProbeEnabled(source) {
		// Supported sources, including Red Fruit, may return multiple
		// same-quality CDN routes. Probe concurrently before MPV opens,
		// so an unresponsive first URL is less likely to trigger repeated
		// loading overlays and serial player restarts.
		choice = engine.rankNativePlaybackRoutes(ctx, choice, task)
	}
	planStart := time.Now()
	plan, err := engine.nativeOpenPlayback(ctx, choice)
	if source == sourceHongguo {
		engine.downloader.recordHongguoPlaybackStage("native_plan", err, time.Since(planStart))
	}
	return plan, err
}

// Use the same verified module for every interactive media resolution entry.
// The verification and media-access boundaries are unchanged.
func (engine *nativeEngine) manifestPlaybackActionContext(ctx context.Context, source, action, script string) context.Context {
	if source != sourceHongguo {
		return ctx
	}
	switch action {
	case "resolve", "prepareHandoff", "preload":
		selected := engine.manifestModuleContext(ctx, script)
		if verified, _ := selected.Value(manifestRankingScriptKey{}).(string); verified == "" {
			engine.hongguoManifestCloud.waitRefresh(ctx)
			selected = engine.manifestModuleContext(ctx, script)
		}
		if engine.downloader != nil {
			message := "status=missing origin=none"
			if verified, _ := selected.Value(manifestRankingScriptKey{}).(string); verified != "" {
				active := engine.hongguoManifestCloud.current()
				if active.script != "" && active.script == verified {
					message = "status=verified origin=signed_cloud_or_cache version=" + active.release.Version
				} else {
					message = "status=verified origin=legacy_pair version=" + hongguoManifestBaseVersion
				}
			}
			if verified, _ := selected.Value(manifestRankingScriptKey{}).(string); verified != "" {
				message += " " + hongguoModuleFingerprint(verified) + " execution=not_started"
			}
			engine.downloader.recordDiagnostic(diagnosticEvent{Level: "info", Event: "hongguo.manifest_playback_module", Source: sourceHongguo, Message: message})
		}
		return selected
	default:
		return ctx
	}
}

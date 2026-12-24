// Package jsworker implements a narrowly scoped CatPaw/CatVod-style adapter.
// It is used by disposable workers, not by the application's main Go runtime.
package jsworker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"time"

	"duanjuapp/native/internal/catpawhtml"
	"duanjuapp/native/internal/catpawjson"
	"github.com/dop251/goja"
)

const InputLimit = 1 << 20
const ScriptLimit = 512 << 10

// ResultLimit bounds a module reply. Detail replies for long series
// (1000+ episodes) legitimately exceed the old 256 KiB cap.
const ResultLimit = 4 << 20

type Request struct {
	Script          string            `json:"script"`
	Method          string            `json:"method"`
	Args            []any             `json:"args"`
	AllowedHost     string            `json:"allowedHost,omitempty"`
	ApprovedDomains []string          `json:"approvedDomains,omitempty"`
	PublicPages     map[string]string `json:"publicPages,omitempty"`
	// AggregateRankings makes a rankings page-1 invoke fetch pages
	// sequentially inside the same VM (reusing the module's in-memory
	// pagination cursor) until ~100 rows or hasMore == false, returning
	// one merged reply. Only the trusted pure-core host sets it.
	AggregateRankings bool `json:"aggregateRankings,omitempty"`
	// AggregateCategory makes a category invoke fetch raw pages
	// sequentially inside the same VM until the requested chunk holds
	// at least 48 unique rows (raw pages are ~6 rows), replaying
	// earlier chunks to rebuild the module cursor. Chunk 1 is the
	// module's initialBatch page alone so the first screen is not
	// delayed by aggregation. Only the trusted pure-core host sets it.
	AggregateCategory bool `json:"aggregateCategory,omitempty"`
}

// Keep failure classes stable without exposing arbitrary JS rejection data.
var (
	errWorkerPromisePending  = errors.New("片源 JS 非同步工作尚未完成")
	errWorkerPromiseRejected = errors.New("片源 JS 非同步工作遭拒或執行失敗")
)

var hostPattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, p := range nonPublicPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

func validPublicHost(host string) bool {
	if len(host) > 253 || !hostPattern.MatchString(host) {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa", ".onion"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return true
}

func publicDialIP(ips []netip.Addr) (netip.Addr, error) {
	if len(ips) == 0 {
		return netip.Addr{}, errors.New("主機解析失敗")
	}
	for _, ip := range ips {
		if ip.Zone() != "" || !publicIP(ip) {
			return netip.Addr{}, errors.New("禁止非公開網路")
		}
	}
	return ips[0].Unmap(), nil
}

func allowedURL(raw, host string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if !validPublicHost(host) || err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Host != host || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("只允許核准主機的 HTTPS 公開網址")
	}
	return u, nil
}

func publicClient(allowedDomains ...string) *http.Client {
	transport := &http.Transport{
		Proxy:                  nil,
		DisableKeepAlives:      true,
		ResponseHeaderTimeout:  3 * time.Second,
		TLSHandshakeTimeout:    3 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			name, port, err := net.SplitHostPort(address)
			if err != nil || port != "443" || !HostMatchesApprovedDomains(name, allowedDomains) {
				return nil, errors.New("網路目的地未核准")
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", name)
			if err != nil {
				return nil, errors.New("主機解析失敗")
			}
			ip, err := publicDialIP(ips)
			if err != nil {
				return nil, err
			}
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		},
	}
	return &http.Client{Transport: transport, Timeout: 16 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type fetchResult struct {
	Status  int               `json:"status"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers"`
}

// Console calls are intentionally inert: arbitrary JS values may contain
// account data or URLs. Never stringify them or write them to the worker's
// result stream. Native error classifications remain the diagnostic surface.
func installWorkerConsole(vm *goja.Runtime) error {
	_, err := vm.RunString(`(function(){
		const discard = function(){};
		Object.defineProperty(globalThis, "console", {
			value: Object.freeze({log:discard, info:discard, warn:discard,
				error:discard, debug:discard, trace:discard}),
			writable:false, configurable:false
		});
	})()`)
	return err
}

func Evaluate(parent context.Context, input []byte, networkEnabled bool) (string, error) {
	return EvaluateWithBroker(parent, input, networkEnabled, nil)
}

func EvaluateWithBroker(parent context.Context, input []byte, networkEnabled bool, broker func(string) (string, error)) (string, error) {
	return EvaluateWithHost(parent, input, networkEnabled, broker, nil)
}

// HostBridge carries the trusted-module host session into one evaluation,
// mirroring THLRedGuo's _injectGlobals/_syncDeviceSession: the guest device
// session is preloaded as __hongguoCachedDevice, entropy is provided, and a
// device the module registers itself is captured through
// __native_save_device for the host to persist. Callers must only pass a
// bridge for a script whose hash matches the bundled preset (trusted);
// untrusted or newer local scripts never receive a session.
type HostBridge struct {
	DeviceJSON    string
	AccountActive bool
	SavedDevice   string
	// Transport, when set by the host, performs approved-domain fetch
	// requests through the application's own network stack (system/manual
	// proxy routing and DNS fallback), exactly like native providers.
	// Without it the worker falls back to a pinned public-IP dialer, which
	// cannot work behind a proxy or fake-IP/RPZ DNS. URL, header, domain,
	// redirect and size validation still happen in buildPublicFetch /
	// performPublicFetch regardless of transport.
	Transport http.RoundTripper
	// OnFetchBody, when set by the host, observes each approved-domain
	// fetch response body (e.g. to restore metadata the module drops
	// from its reply). It must not log or forward the body.
	OnFetchBody func(body string)
	// OnFetchSummary is an optional native-only diagnostic callback. No
	// request headers, query string or response body are provided.
	OnFetchSummary func(FetchSummary)
}

// FetchSummary reports bounded response metadata to the trusted native host.
// Path is for classification only; callers must not persist arbitrary paths.
type FetchSummary struct {
	Path       string
	Status     int
	BodyBytes  int
	BlankBody  bool
	ErrorCode  string
}

func summarizeFetch(raw string, reply fetchResult, err error) FetchSummary {
	summary := FetchSummary{Status: reply.Status, BodyBytes: len(reply.Body),
		BlankBody: strings.TrimSpace(reply.Body) == ""}
	var request struct {
		URL string `json:"url"`
	}
	if json.Unmarshal([]byte(raw), &request) == nil {
		if address, parseErr := url.Parse(request.URL); parseErr == nil {
			summary.Path = address.Path
		}
	}
	if err != nil {
		summary.ErrorCode = "DTV_FETCH_FAILED"
		var coded *fetchCodedError
		if errors.As(err, &coded) {
			summary.ErrorCode = coded.code
		}
	}
	return summary
}

func EvaluateWithHost(parent context.Context, input []byte, networkEnabled bool, broker func(string) (string, error), host *HostBridge) (result string, err error) {
	var req Request
	if len(input) == 0 || len(input) > InputLimit {
		return "", errors.New("JS 工作輸入大小無效")
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || len(req.Script) == 0 || len(req.Script) > ScriptLimit || len(req.Args) > 4 {
		return "", errors.New("JS 工作輸入無效")
	}

	hasApprovedDomains := len(req.ApprovedDomains) > 0
	if hasApprovedDomains && req.AllowedHost != "" {
		return "", errors.New("網路設定衝突")
	}

	if req.AggregateRankings && req.Method != "rankings" {
		return "", errors.New("榜單聚合僅支援 rankings")
	}
	if req.AggregateCategory && req.Method != "category" {
		return "", errors.New("分類聚合僅支援 category")
	}
	switch req.Method {
	case "home", "homeVod", "category", "detail", "search", "play", "player", "suggestions", "rankingBoards", "rankings", "recommendations", "seriesSeasons", "danmaku", "feed", "accountRequest":
	case "meta", "accountParse":
		if req.AllowedHost != "" || hasApprovedDomains || len(req.PublicPages) > 0 {
			return "", errors.New("此片源函式僅支援離線資料解析")
		}
	default:
		return "", errors.New("不支援的片源函式")
	}

	var activeDomains []string
	if hasApprovedDomains {
		if len(req.ApprovedDomains) > 16 || (!networkEnabled && broker == nil) {
			return "", errors.New("網路網域未核准")
		}
		for _, d := range req.ApprovedDomains {
			clean := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(d), "*."), "."))
			if !validPublicHost(clean) {
				return "", errors.New("核准網域格式無效")
			}
			activeDomains = append(activeDomains, clean)
		}
	} else if req.AllowedHost != "" {
		if (!networkEnabled && broker == nil) || !validPublicHost(req.AllowedHost) {
			return "", errors.New("網路主機未核准")
		}
		activeDomains = []string{req.AllowedHost}
	}

	if len(req.PublicPages) > 1 || (len(req.PublicPages) > 0 && (len(activeDomains) > 0 || req.Method != "play")) {
		return "", errors.New("公開網頁橋接用途無效")
	}
	for address, body := range req.PublicPages {
		if !regexp.MustCompile(`^https://hongguoduanju\.com/player/[0-9]{10,}/[0-9]{10,}$`).MatchString(address) || len(body) == 0 || len(body) > 32<<10 {
			return "", errors.New("公開網頁橋接資料無效")
		}
	}
	if req.Args == nil {
		req.Args = []any{}
	}
	args, err := json.Marshal(req.Args)
	if err != nil || len(args) > 64<<10 {
		return "", errors.New("片源參數無效")
	}
	replayPages := 0
	if req.AggregateRankings {
		// Up to ~10 sequential pages in one VM.
		replayPages = 9
	}
	if req.AggregateCategory {
		// One chunk is ~4 raw pages; earlier chunks replay first
		// (served by the host fetch cache, phase 15).
		replayPages = 8
	}
	switch req.Method {
	case "rankings", "category", "recommendations":
		if len(req.Args) > 1 {
			if page, ok := req.Args[1].(float64); ok && page > 1 {
				needed := int(page) - 1
				if req.AggregateCategory {
					needed = int(page) * 6
				}
				if needed > replayPages {
					replayPages = needed
				}
				if replayPages > 49 {
					replayPages = 49
				}
			}
		}
	}
	limit := 2 * time.Second
	if len(activeDomains) > 0 {
		limit = 32*time.Second + time.Duration(replayPages)*15*time.Second
		if limit > 240*time.Second {
			limit = 240 * time.Second
		}
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	if len(activeDomains) > 0 {
		ctx = WithApprovedDomains(ctx, activeDomains)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); vm.Interrupt(ctx.Err()) })
	defer func() {
		if !stop() {
			<-done
		}
		if ctx.Err() != nil {
			result, err = "", ctx.Err()
		}
	}()
	if err = installWorkerConsole(vm); err != nil {
		return "", errors.New("片源 JS 診斷介面初始化失敗")
	}
	if err = installHostShims(ctx, vm); err != nil {
		return "", err
	}
	if _, err = vm.RunString("var module={exports:{}};var exports=module.exports;"); err != nil {
		return "", err
	}
	if _, err = vm.RunString("function dtvResponse(r,url){const values=Object.create(null);for(const [name,value] of Object.entries(r.headers||{})){if(typeof value==='string')values[String(name).toLowerCase()]=value;}const headers=Object.assign(Object.create(null),values);Object.defineProperties(headers,{get:{value:n=>values[String(n).toLowerCase()]??null,enumerable:false},has:{value:n=>Object.prototype.hasOwnProperty.call(values,String(n).toLowerCase()),enumerable:false},entries:{value:()=>Object.entries(values)[Symbol.iterator](),enumerable:false},keys:{value:()=>Object.keys(values)[Symbol.iterator](),enumerable:false},values:{value:()=>Object.values(values)[Symbol.iterator](),enumerable:false},forEach:{value:(fn,self)=>Object.entries(values).forEach(([k,v])=>fn.call(self,v,k,headers)),enumerable:false},[Symbol.iterator]:{value:()=>Object.entries(values)[Symbol.iterator](),enumerable:false}});return {status:r.status,ok:r.status>=200&&r.status<300,url:String(url),redirected:false,headers,text:async()=>r.body,json:async()=>JSON.parse(r.body)};}function dtvProjectionOptions(opts){if(!opts||typeof opts!=='object'||Array.isArray(opts))throw Error('unsupported fetch options');if(Object.keys(opts).some(k=>!['method','headers','timeoutMs','redirect'].includes(k))||String(opts.method||'GET').toUpperCase()!=='GET')throw Error('public GET only');if(opts.redirect!==undefined&&!['manual','error'].includes(opts.redirect))throw Error('redirect not approved');if(opts.timeoutMs!==undefined&&(!Number.isFinite(opts.timeoutMs)||opts.timeoutMs<=0))throw Error('invalid timeout');if(opts.headers!==undefined&&opts.headers!==null){if(typeof opts.headers!=='object')throw Error('invalid headers');const pairs=Array.isArray(opts.headers)?opts.headers:Object.entries(opts.headers);if(pairs.length>32||pairs.some(p=>!Array.isArray(p)||p.length!==2||typeof p[0]!=='string'||!['user-agent','referer','accept'].includes(p[0].toLowerCase())||typeof p[1]!=='string'||p[1].length>2048||/[\\r\\n\\x00]/.test(p[1])))throw Error('header not approved');}}"); err != nil {
		return "", err
	}

	if len(activeDomains) > 0 {
		client := publicClient(activeDomains...)
		if host != nil && host.Transport != nil {
			client = &http.Client{Transport: host.Transport, Timeout: 16 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		}
		defer client.CloseIdleConnections()
		calls, total := 0, 0
		maxCalls := 8
		maxTotalBytes := 768 << 10
		if hasApprovedDomains {
			maxCalls = 16 + replayPages*8
			if maxCalls > 256 {
				maxCalls = 256
			}
			maxTotalBytes = HTTPBodyLimit
			if req.AggregateCategory || req.AggregateRankings {
				// Phase 15: aggregate invokes replay earlier raw pages
				// in the same VM, so cumulative catalog bodies grow
				// with chunk depth. Scale the cumulative cap with
				// the replay budget (each body is still capped
				// individually in performPublicFetch).
				maxTotalBytes = HTTPBodyLimit + replayPages*(2<<20)
				if maxTotalBytes > 96<<20 {
					maxTotalBytes = 96 << 20
				}
			}
		}
		if err = vm.Set("__dtvFetch", func(raw string) string {
			calls++
			if calls > maxCalls || ctx.Err() != nil {
				panic(vm.NewTypeError("網路請求超過限制"))
			}
			if len(raw) > 16<<10 {
				panic(vm.NewTypeError("網路請求過大"))
			}
			var reply fetchResult
			var e error
			if broker != nil {
				var payload string
				payload, e = broker(raw)
				if e == nil && (len(payload) > maxTotalBytes || json.Unmarshal([]byte(payload), &reply) != nil) {
					e = errors.New("網路回應格式無效")
				}
			} else {
				reply, e = performPublicFetch(ctx, client, activeDomains[0], raw)
			}
			if host != nil && host.OnFetchSummary != nil {
				host.OnFetchSummary(summarizeFetch(raw, reply, e))
			}
			if e != nil {
				panic(fetchFailureValue(vm, e))
			}
			total += len(reply.Body)
			if total > maxTotalBytes || ctx.Err() != nil {
				panic(vm.NewTypeError("網路回應超過限制"))
			}
			if host != nil && host.OnFetchBody != nil {
				host.OnFetchBody(reply.Body)
			}
			payload, _ := json.Marshal(reply)
			return string(payload)
		}); err != nil {
			return "", err
		}
		if _, err = vm.RunString("globalThis.fetch=async function(url, opts) {\n" +
			" opts=opts||{};\n" +
			" if(typeof opts!==\"object\"||Object.keys(opts).some(k=>![\"method\",\"headers\",\"body\",\"redirect\",\"timeoutMs\"].includes(k)))throw Error(\"網路請求參數不受支援\");\n" +
			" const r=JSON.parse(__dtvFetch(JSON.stringify({url:String(url),...opts})));\n" +
			" return dtvResponse(r,url);\n" +
			"};"); err != nil {
			return "", err
		}
	}
	if len(req.PublicPages) > 0 {
		if err = vm.Set("__dtvPublicPage", func(address string) string {
			body, ok := req.PublicPages[address]
			if !ok {
				panic(vm.NewTypeError("未核准的公開網頁"))
			}
			return body
		}); err != nil {
			return "", err
		}
		if _, err = vm.RunString("globalThis.fetch=async function(url,opts){\n" +
			" opts=opts||{};\n" +
			" dtvProjectionOptions(opts);\n" +
			" const body=__dtvPublicPage(String(url));\n" +
			" return dtvResponse({status:200,headers:{\"content-type\":\"text/html\"},body},url);\n" +
			"};"); err != nil {
			return "", err
		}
	}
	if (len(activeDomains) == 0 && len(req.PublicPages) == 0 && req.Method != "play" && req.Method != "player") || hasApprovedDomains {
		randomCalls, randomBytes := 64, 256<<10
		if req.AggregateCategory || req.AggregateRankings {
			randomCalls = 64 + replayPages*16
			if randomCalls > 4096 {
				randomCalls = 4096
			}
			randomBytes = (256 << 10) + replayPages*(64<<10)
			if randomBytes > 8<<20 {
				randomBytes = 8 << 20
			}
		}
		if err = installOfflineWebRandomBudget(ctx, vm, randomCalls, randomBytes); err != nil {
			return "", err
		}
		if err = catpawhtml.Install(ctx, vm); err != nil {
			return "", err
		}
		if err = catpawjson.Install(vm); err != nil {
			return "", err
		}
	}
	if host != nil {
		if err = installHostBridge(vm, host); err != nil {
			return "", err
		}
	}
	if _, err = vm.RunString(req.Script); err != nil {
		return "", errors.New("片源 JS 初始化失敗")
	}
	// Paged methods (rankings/category/recommendations) keep their cursor
	// state in JS memory (THLRedGuo keeps one runtime alive). Each D-TV
	// invoke is a disposable VM, so page>1 replays earlier pages in the
	// same VM first to rebuild the cursor chain; otherwise page>=3
	// silently returns an empty list.
	fn, err := vm.RunString("(async function(method,raw,aggregate){const candidates=[module.exports,module.exports&&module.exports.default,typeof spider===\"undefined\"?null:spider,globalThis];if(method===\"meta\"){const value=typeof spider!==\"undefined\"&&spider&&spider.meta!=null?spider.meta:(typeof meta!==\"undefined\"?meta:(candidates.find(item=>item&&item.meta!=null)||{}).meta);if(!value||typeof value!==\"object\"||Array.isArray(value))throw Error(\"invalid metadata\");return JSON.stringify(value);}const names=({home:[\"home\",\"homeContent\"],homeVod:[\"homeVod\",\"homeVideoContent\"],category:[\"category\",\"categoryContent\"],detail:[\"detail\",\"detailContent\"],search:[\"search\",\"searchContent\"],play:[\"play\",\"player\",\"playerContent\"],player:[\"player\",\"play\",\"playerContent\"]})[method]||[method];let api=null,selected=\"\";for(const name of names){api=candidates.find(x=>x&&typeof x[name]===\"function\");if(api){selected=name;break;}}if(!api)throw Error(\"缺少片源函式\");if(typeof api.init===\"function\"&&await api.init({})===false)throw Error(\"初始化失敗\");const args=JSON.parse(raw);if(selected===\"detailContent\"&&typeof args[0]===\"string\")args[0]=[args[0]];if(selected===\"homeContent\"&&args.length===0)args.push(true);const pagedMethods={rankings:1,category:1,categoryContent:1,recommendations:1};let value;if(aggregate===\"rankings\"&&selected===\"rankings\"){const rows=new Map();let last=null;for(let p=1;p<=20;p++){const pageArgs=args.slice();pageArgs[1]=p;let pageValue=await api[selected](...pageArgs);if(typeof pageValue===\"string\")pageValue=JSON.parse(pageValue);last=pageValue;const list=Array.isArray(pageValue&&pageValue.list)?pageValue.list:[];for(const row of list){const rank=Number(row&&row.vod_rank);rows.set(Number.isFinite(rank)&&rank>0?rank:rows.size+1,row);}if(rows.size>=100||!pageValue||pageValue.hasMore!==true||list.length===0)break;}const merged=Object.assign({},last||{});merged.list=[...rows.entries()].sort((a,b)=>a[0]-b[0]).slice(0,100).map(entry=>entry[1]);merged.hasMore=merged.list.length<100&&!!(last&&last.hasMore);value=merged;}else if(aggregate===\"category\"&&(selected===\"category\"||selected===\"categoryContent\")){const target=Math.max(1,Math.min(Number(args[1])||1,50));const seen=new Set();let rawPage=0;let last=null;let chunk=[];let reached=false;for(let c=1;c<=target;c++){chunk=[];const need=c===1?1:24;while(chunk.length<need&&rawPage<500){rawPage++;const a=args.slice();a[1]=rawPage;if(rawPage>1&&a[3]&&typeof a[3]===\"object\")a[3]={};let v=await api[selected](...a);if(typeof v===\"string\")v=JSON.parse(v);last=v;const list=Array.isArray(v&&v.list)?v.list:[];for(const row of list){const id=row&&row.vod_id;if(id&&!seen.has(id)){seen.add(id);chunk.push(row);}}if(!v||v.hasMore!==true||list.length===0)break;}if(c===target){reached=true;break;}if(!last||last.hasMore!==true)break;}const merged=Object.assign({},last||{});merged.list=reached?chunk:[];merged.page=target;merged.hasMore=!!(last&&last.hasMore)&&merged.list.length>0;merged.pagecount=merged.hasMore?target+1:target;value=merged;}else if(pagedMethods[selected]&&Number.isInteger(args[1])&&args[1]>1){const target=Math.min(args[1],50);for(let p=1;p<target;p++){const replayArgs=args.slice();replayArgs[1]=p;await api[selected](...replayArgs);}const finalArgs=args.slice();finalArgs[1]=target;value=await api[selected](...finalArgs);}else{value=await api[selected](...args);}return typeof value===\"string\"?value:JSON.stringify(value);})")
	if err != nil {
		return "", err
	}
	call, ok := goja.AssertFunction(fn)
	if !ok {
		return "", errors.New("片源介面無效")
	}
	v, err := call(goja.Undefined(), vm.ToValue(req.Method), vm.ToValue(string(args)), vm.ToValue(map[bool]string{true: "rankings"}[req.AggregateRankings]+map[bool]string{true: "category"}[req.AggregateCategory]))
	if err != nil {
		return "", errors.New("片源 JS 執行失敗")
	}
	if obj, ok := v.(*goja.Object); ok && obj.ExportType() == reflect.TypeOf((*goja.Promise)(nil)) {
		p, ok := obj.Export().(*goja.Promise)
		if !ok || p == nil {
			return "", errors.New("片源 JS 非同步回傳格式無效")
		}
		switch p.State() {
		case goja.PromiseStatePending:
			return "", errWorkerPromisePending
		case goja.PromiseStateRejected:
			if req.Method == "accountParse" || req.Method == "accountRequest" {
				if code := accountErrorCode(p.Result()); code != "" {
					return "", errors.New(code)
				}
			}
			return "", promiseRejectedError(p.Result())
		case goja.PromiseStateFulfilled:
			v = p.Result()
		default:
			return "", errors.New("片源 JS 非同步狀態無效")
		}
	}
	str, ok := v.(goja.String)
	if !ok {
		return "", errors.New("片源結果格式無效")
	}
	if str.Length() > ResultLimit {
		return "", &codedError{base: errors.New("片源回傳超過上限"), code: "DTV_RESULT_TOO_LARGE"}
	}
	result = str.String()
	if len(result) > ResultLimit {
		return "", &codedError{base: errors.New("片源回傳超過上限"), code: "DTV_RESULT_TOO_LARGE"}
	}
	if !json.Valid([]byte(result)) {
		return "", errors.New("片源回傳非 JSON 或超過上限")
	}
	switch req.Method {
	case "meta", "feed", "home", "homeVod", "category", "detail", "search", "play", "player", "danmaku", "accountRequest", "accountParse":
		var envelope map[string]json.RawMessage
		if json.Unmarshal([]byte(result), &envelope) != nil || envelope == nil {
			return "", errors.New("片源模組必須回傳 JSON 物件")
		}
	}
	return result, nil
}

var accountErrorCodePattern = regexp.MustCompile(`ACCOUNT_(?:SECONDARY_VERIFICATION_REQUIRED|CHALLENGE_REQUIRED|BUSINESS_-?[0-9]{1,9})`)

// accountErrorCode extracts only the stable account failure class from a JS
// rejection, mirroring THLRedGuo's accountParse mapping. Arbitrary JS error
// text never crosses the boundary.
func accountErrorCode(value goja.Value) string {
	if value == nil {
		return ""
	}
	text := value.String()
	if len(text) > 4096 {
		text = text[:4096]
	}
	return accountErrorCodePattern.FindString(text)
}

var jsErrorCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
var jsErrorCodeSearch = regexp.MustCompile(`\b(?:ACCOUNT_[A-Z0-9_]+|SOURCE_[A-Z0-9_]+|LOCAL_[A-Z0-9_]+|DTV_FETCH_[A-Z0-9_]+|INVALID_RESPONSE|SECURITY_BLOCKED|GUEST_REGISTRATION_FAILED|DETAIL_REJECTED|DISCOVERY_REJECTED|SEARCH_REJECTED|EMPTY_RESPONSE|ETIMEDOUT|CANCELLED)\b`)

// rejectionCode extracts only a stable, sanitized error code from a JS
// rejection: the error's own `code` property when it is a plain uppercase
// token, otherwise a known code mentioned in the message. Arbitrary JS
// error text (which may embed URLs, tokens or account data) never crosses.
// RejectionCode exposes rejectionCode for the shared source-module runtime.
func RejectionCode(value goja.Value) string { return rejectionCode(value) }

func rejectionCode(value goja.Value) string {
	if value == nil {
		return ""
	}
	if obj, ok := value.(*goja.Object); ok {
		if code := obj.Get("code"); code != nil {
			if text, ok := code.Export().(string); ok && jsErrorCodePattern.MatchString(text) {
				return text
			}
		}
	}
	text := value.String()
	if len(text) > 4096 {
		text = text[:4096]
	}
	return jsErrorCodeSearch.FindString(text)
}

// promiseRejectedError keeps the stable failure class and appends the
// sanitized JS error code when one is available, so UI/diagnostics show
// e.g. 片源 JS 非同步工作遭拒或執行失敗（GUEST_REGISTRATION_FAILED）
// instead of an undiagnosable generic message.
func promiseRejectedError(value goja.Value) error {
	if code := rejectionCode(value); code != "" {
		return &codedError{base: errWorkerPromiseRejected, code: code}
	}
	return errWorkerPromiseRejected
}

type codedError struct {
	base error
	code string
}

func (e *codedError) Error() string { return e.base.Error() + "（" + e.code + "）" }
func (e *codedError) Unwrap() error { return e.base }

// fetchFailureValue turns a host fetch failure into a JS TypeError carrying
// only the sanitized DTV_FETCH_* classification code.
func fetchFailureValue(vm *goja.Runtime, err error) goja.Value {
	code := "DTV_FETCH_FAILED"
	var coded *fetchCodedError
	if errors.As(err, &coded) {
		code = coded.code
	}
	obj := vm.NewTypeError("公開網路請求失敗或不符合宿主限制（" + code + "）")
	_ = obj.Set("code", code)
	return obj
}

func installHostBridge(vm *goja.Runtime, host *HostBridge) error {
	entropy := make([]byte, 64)
	if _, err := rand.Read(entropy); err != nil {
		return errors.New("宿主熵來源不可用")
	}
	if err := vm.Set("__dtvHostEntropy", hex.EncodeToString(entropy)); err != nil {
		return errors.New("宿主橋接初始化失敗")
	}
	if err := vm.Set("__native_save_device", func(raw string) {
		if len(raw) > 0 && len(raw) <= 8192 {
			host.SavedDevice = raw
		}
	}); err != nil {
		return errors.New("宿主橋接初始化失敗")
	}
	device := "null"
	if host.DeviceJSON != "" && len(host.DeviceJSON) <= 8192 && json.Valid([]byte(host.DeviceJSON)) {
		device = host.DeviceJSON
	}
	accountActive := "false"
	if host.AccountActive {
		accountActive = "true"
	}
	_, err := vm.RunString("globalThis.__hongguoEntropy=__dtvHostEntropy;delete globalThis.__dtvHostEntropy;" +
		"globalThis.__hongguoAccountActive=" + accountActive + ";" +
		"globalThis.__hongguoCachedDevice=" + device + ";" +
		"if(globalThis.__hongguoCachedDevice===null)delete globalThis.__hongguoCachedDevice;")
	if err != nil {
		return errors.New("宿主橋接初始化失敗")
	}
	return nil
}

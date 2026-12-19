package jsworker

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
)

// Manifest API 1 (guoapp-modules shape) host for bundled preset modules:
// synchronous module.exports functions plus a global `host` object. This is
// the same contract the uploaded guipian/kkys/fourkvm modules use. Network
// access stays inside the preset's approved domains and reuses the public
// fetch validation (HTTPS only, header allowlist, size/timeout clamps);
// redirects are followed only within approved domains. The host never
// exposes filesystem, process, cookie or credential access.

type ModuleCache interface {
	Get(key string) (string, bool)
	Set(key, value string, ttl time.Duration)
}

type ModuleRequest struct {
	Script          string
	Source          string
	Method          string
	Args            []any
	ApprovedDomains []string
	Transport       http.RoundTripper
	Cache           ModuleCache
}

var moduleMethods = map[string]bool{
	"categories": true, "filters": true, "validCategory": true,
	"catalogPage": true, "search": true, "detail": true,
	"resolveMedia": true, "suggestions": true, "recommendations": true,
	"validRecommendation": true, "coverAddress": true,
	"needsExtraMetadata": true, "extraMetadata": true,
}

const (
	moduleMaxFetchCalls = 32
	moduleMaxTotalBytes = 32 << 20
	moduleMaxBodyBytes  = 8 << 20
)

// EvaluateManifestModule runs one synchronous manifest-module export in a
// disposable VM and returns its JSON result.
func EvaluateManifestModule(parent context.Context, req ModuleRequest) (string, error) {
	if len(req.Script) == 0 || len(req.Script) > ScriptLimit {
		return "", errors.New("模組檔案無效")
	}
	if !moduleMethods[req.Method] {
		return "", errors.New("不支援的模組函式")
	}
	if len(req.Args) > 4 {
		return "", errors.New("模組參數無效")
	}
	domains := make([]string, 0, len(req.ApprovedDomains))
	for _, d := range req.ApprovedDomains {
		clean := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(d), "*."), "."))
		if !validPublicHost(clean) {
			return "", errors.New("核准網域格式無效")
		}
		domains = append(domains, clean)
	}
	if len(domains) == 0 || len(domains) > 16 {
		return "", errors.New("網路網域未核准")
	}
	args, err := json.Marshal(req.Args)
	if err != nil || len(args) > 64<<10 {
		return "", errors.New("模組參數無效")
	}

	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	ctx = WithApprovedDomains(ctx, domains)

	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); vm.Interrupt(ctx.Err()) })
	defer func() {
		if !stop() {
			<-done
		}
	}()
	if err := installWorkerConsole(vm); err != nil {
		return "", errors.New("模組診斷介面初始化失敗")
	}
	if err := installHostShims(ctx, vm); err != nil {
		return "", err
	}

	client := publicClient(domains...)
	if req.Transport != nil {
		client = &http.Client{Transport: req.Transport, Timeout: 32 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	defer client.CloseIdleConnections()

	calls, total := 0, 0
	fetch := func(call goja.FunctionCall) goja.Value {
		calls++
		if calls > moduleMaxFetchCalls || ctx.Err() != nil {
			panic(vm.NewTypeError("網路請求超過限制"))
		}
		obj, ok := call.Argument(0).(*goja.Object)
		if !ok {
			panic(vm.NewTypeError("request object required"))
		}
		field := func(key string) goja.Value {
			v := obj.Get(key)
			if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
				return nil
			}
			return v
		}
		address := field("url")
		if address == nil {
			panic(vm.NewTypeError("URL required"))
		}
		headers := map[string]string{}
		if v := field("headers"); v != nil {
			o, ok := v.(*goja.Object)
			if !ok {
				panic(vm.NewTypeError("invalid headers"))
			}
			for _, key := range o.Keys() {
				headers[key] = o.Get(key).String()
			}
		}
		if v := field("referer"); v != nil {
			headers["Referer"] = v.String()
		}
		if v := field("userAgent"); v != nil {
			headers["User-Agent"] = v.String()
		}
		timeoutMS := 0
		if v := field("timeoutMs"); v != nil {
			timeoutMS = int(v.ToInteger())
		}
		limit := moduleMaxBodyBytes
		if v := field("limit"); v != nil {
			if n := int(v.ToInteger()); n > 0 && n < limit {
				limit = n
			}
		}
		current := address.String()
		for hop := 0; ; hop++ {
			payload, _ := json.Marshal(map[string]any{
				"url": current, "method": "GET", "headers": headers,
				"redirect": "manual", "timeoutMs": timeoutMS,
			})
			reply, err := performPublicFetchMode(ctx, client, domains[0], string(payload), true, true)
			if err != nil {
				panic(fetchFailureValue(vm, err))
			}
			if reply.Status >= 300 && reply.Status < 400 && reply.Status != 304 {
				location := reply.Headers["location"]
				if location == "" || hop >= 5 {
					panic(fetchFailureValue(vm, fetchFail("DTV_FETCH_REDIRECT_NOT_ALLOWED")))
				}
				next, err := url.Parse(location)
				if err != nil || !HostMatchesApprovedDomains(next.Hostname(), domains) ||
					strings.ToLower(next.Scheme) != "https" || next.User != nil {
					panic(fetchFailureValue(vm, fetchFail("DTV_FETCH_REDIRECT_NOT_ALLOWED")))
				}
				// Referer must stay query-free for the next hop validation.
				if ref, ok := headers["Referer"]; ok {
					if parsed, err := url.Parse(ref); err == nil && parsed.RawQuery != "" {
						parsed.RawQuery = ""
						parsed.ForceQuery = false
						headers["Referer"] = parsed.String()
					}
				}
				current = next.String()
				continue
			}
			if len(reply.Body) > limit {
				panic(fetchFailureValue(vm, fetchFail("DTV_FETCH_RESPONSE_TOO_LARGE")))
			}
			total += len(reply.Body)
			if total > moduleMaxTotalBytes {
				panic(vm.NewTypeError("網路回應超過限制"))
			}
			return vm.ToValue(map[string]any{
				"status": reply.Status, "body": reply.Body,
				"url": current, "headers": reply.Headers,
			})
		}
	}

	bytesOf := func(v goja.Value) []byte {
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			panic(vm.NewTypeError("byte array required"))
		}
		b, ok := v.Export().([]uint8)
		if !ok || len(b) > 128<<10 {
			panic(vm.NewTypeError("invalid byte array or size"))
		}
		return b
	}
	bytesValue := func(b []byte) goja.Value {
		v, err := vm.New(vm.Get("Uint8Array"), vm.ToValue(vm.NewArrayBuffer(b)))
		if err != nil {
			panic(vm.NewTypeError("byte conversion failed"))
		}
		return v
	}

	host := vm.NewObject()
	members := map[string]any{
		"source": req.Source,
		"dramaId": func(id string) string {
			return req.Source + ":" + id
		},
		"chapterId": func(series, key string) string {
			return req.Source + ":" + series + ":" + key
		},
		"fetch":     fetch,
		"fetchText": fetch,
		"cacheGet": func(key string) goja.Value {
			if req.Cache == nil || len(key) > 256 {
				return goja.Null()
			}
			if value, ok := req.Cache.Get(req.Source + ":" + key); ok {
				return vm.ToValue(value)
			}
			return goja.Null()
		},
		"cacheSet": func(key, value string, ttlMS int64) {
			if req.Cache == nil || len(key) > 256 || len(value) > 256<<10 {
				return
			}
			ttl := time.Duration(ttlMS) * time.Millisecond
			if ttl <= 0 || ttl > 24*time.Hour {
				ttl = time.Hour
			}
			req.Cache.Set(req.Source+":"+key, value, ttl)
		},
		"parseUrl": func(raw string) map[string]any {
			if len(raw) > 16<<10 {
				panic(vm.NewTypeError("URL limit"))
			}
			u, err := url.Parse(raw)
			if err != nil {
				panic(vm.NewTypeError("invalid URL"))
			}
			return map[string]any{
				"scheme": u.Scheme, "host": u.Host, "hostname": u.Hostname(),
				"port": u.Port(), "path": u.Path, "query": u.RawQuery,
				"fragment": u.Fragment, "userInfo": u.User != nil, "href": u.String(),
			}
		},
		"prepareWebMedia": func(call goja.FunctionCall) goja.Value {
			// D-TV's playback plan already handles HLS with referer headers;
			// no proxy wrapping is needed, so the media passes through.
			return call.Argument(0)
		},
		"sha256": func(v goja.Value) goja.Value {
			sum := sha256.Sum256(bytesOf(v))
			return bytesValue(sum[:])
		},
		"utf8Encode": func(s string) goja.Value {
			if len(s) > 128<<10 {
				panic(vm.NewTypeError("text limit"))
			}
			return bytesValue([]byte(s))
		},
		"utf8Decode": func(v goja.Value) string {
			return strings.ToValidUTF8(string(bytesOf(v)), "�")
		},
		"hexEncode": func(v goja.Value) string {
			return hex.EncodeToString(bytesOf(v))
		},
		"base64Decode": func(text string) goja.Value {
			if len(text) > 128<<10 {
				panic(vm.NewTypeError("text limit"))
			}
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
			if err != nil {
				decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(text))
			}
			if err != nil {
				panic(vm.NewTypeError("invalid base64"))
			}
			return bytesValue(decoded)
		},
		"hexDecode": func(text string) goja.Value {
			if len(text) > 256<<10 {
				panic(vm.NewTypeError("text limit"))
			}
			decoded, err := hex.DecodeString(strings.TrimSpace(text))
			if err != nil {
				panic(vm.NewTypeError("invalid hex"))
			}
			return bytesValue(decoded)
		},
		"finishMedia": func(call goja.FunctionCall) goja.Value {
			// Identity: D-TV validates the returned media host-side
			// (manifestProviderMedia + playlist preparation), so no
			// wrapping is needed here.
			return call.Argument(0)
		},
	}
	for name, member := range members {
		if err := host.Set(name, member); err != nil {
			return "", errors.New("模組宿主介面初始化失敗")
		}
	}
	if err := vm.Set("host", host); err != nil {
		return "", errors.New("模組宿主介面初始化失敗")
	}
	if _, err := vm.RunString("var module={exports:{}};var exports=module.exports;"); err != nil {
		return "", errors.New("模組初始化失敗")
	}
	if _, err := vm.RunString(req.Script); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("模組初始化失敗")
	}
	fn, err := vm.RunString(`(function(method,raw){
		const target = module.exports && module.exports[method];
		if (typeof target !== "function") throw new Error("missing module export");
		const value = target.apply(module.exports, JSON.parse(raw));
		if (value && typeof value.then === "function") throw new Error("async module export unsupported");
		return JSON.stringify(value === undefined ? null : value);
	})`)
	if err != nil {
		return "", errors.New("模組介面無效")
	}
	call, ok := goja.AssertFunction(fn)
	if !ok {
		return "", errors.New("模組介面無效")
	}
	v, err := call(goja.Undefined(), vm.ToValue(req.Method), vm.ToValue(string(args)))
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if strings.Contains(err.Error(), "CF_CHALLENGE") {
			return "", &codedError{base: errors.New("站點要求人機驗證，請完成驗證後重試"), code: "CF_CHALLENGE"}
		}
		// Module error messages are site-facing Chinese strings (e.g.
		// CF_CHALLENGE challenge notice); surface a bounded, URL-free form.
		return "", moduleError(err)
	}
	str, ok := v.(goja.String)
	if !ok || str.Length() > ResultLimit {
		return "", errors.New("模組回傳格式無效")
	}
	result := str.String()
	if len(result) > ResultLimit || !json.Valid([]byte(result)) || !utf8.ValidString(result) {
		return "", errors.New("模組回傳格式無效")
	}
	return result, nil
}

var moduleErrorURLPattern = regexp.MustCompile(`https?://[^\s"']+`)

// Goja appends a JS stack trace (" at catalogPage (<eval>:299:11(10))" or
// " at duanjuapp/native/jsworker.EvaluateManifestModule.func4 (native)") to
// thrown errors. That is diagnostics, never user-facing copy: cut the
// message at the first stack frame.
var moduleErrorFramePattern = regexp.MustCompile(`\s+at\s+[\w.$/]+\s+\((?:<eval>|native)`)

func moduleError(err error) error {
	text := err.Error()
	for _, prefix := range []string{"Error: ", "TypeError: ", "RangeError: ", "ReferenceError: ", "SyntaxError: "} {
		if strings.HasPrefix(text, prefix) {
			text = text[len(prefix):]
			break
		}
	}
	if frame := moduleErrorFramePattern.FindStringIndex(text); frame != nil {
		text = text[:frame[0]]
	}
	text = moduleErrorURLPattern.ReplaceAllString(text, "")
	text = strings.Join(strings.Fields(text), " ")
	if len([]rune(text)) > 200 {
		text = string([]rune(text)[:200])
	}
	if text == "" {
		return errors.New("模組執行失敗")
	}
	return errors.New(text)
}

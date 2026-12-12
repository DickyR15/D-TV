package jsworker

import (
	"context"
	"encoding/base64"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
)

// Generic host shims for CatPawOpen/CatVodOpen spider scripts. THLRedGuo
// provides only fetch/console on QuickJS/JavaScriptCore; D-TV's Goja host
// additionally supplies the small web-platform surface modules commonly
// probe for, without granting filesystem, process or credential access.
// Buffer/crypto are bundled by modules themselves and are not re-implemented
// here. Timers are bounded and synchronous: Goja has no event loop, so a
// timer callback runs after a capped sleep inside the invocation deadline.
func installHostShims(ctx context.Context, vm *goja.Runtime) error {
	var slept time.Duration
	const maxSleep = 5 * time.Second
	timers := map[int64]bool{}
	var nextID int64
	setTimeout := func(call goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("setTimeout callback required"))
		}
		delay := call.Argument(1).ToInteger()
		if delay < 0 {
			delay = 0
		}
		if delay > 5000 {
			delay = 5000
		}
		nextID++
		id := nextID
		timers[id] = true
		wait := time.Duration(delay) * time.Millisecond
		if slept+wait > maxSleep {
			wait = maxSleep - slept
			if wait < 0 {
				wait = 0
			}
		}
		slept += wait
		select {
		case <-ctx.Done():
			panic(vm.NewTypeError("cancelled"))
		case <-time.After(wait):
		}
		if timers[id] {
			delete(timers, id)
			args := make([]goja.Value, 0, len(call.Arguments)-2)
			if len(call.Arguments) > 2 {
				args = append(args, call.Arguments[2:]...)
			}
			if _, err := fn(goja.Undefined(), args...); err != nil {
				panic(err)
			}
		}
		return vm.ToValue(id)
	}
	clearTimeout := func(call goja.FunctionCall) goja.Value {
		delete(timers, call.Argument(0).ToInteger())
		return goja.Undefined()
	}
	for name, fn := range map[string]func(goja.FunctionCall) goja.Value{
		"setTimeout":   setTimeout,
		"clearTimeout": clearTimeout,
		// Interval timers would never yield in Goja; treat as one-shot.
		"setInterval":   setTimeout,
		"clearInterval": clearTimeout,
	} {
		if err := vm.Set(name, fn); err != nil {
			return err
		}
	}
	if err := vm.Set("__dtvB64Encode", func(s string) string {
		return base64.StdEncoding.EncodeToString([]byte(s))
	}); err != nil {
		return err
	}
	if err := vm.Set("__dtvB64Decode", func(s string) string {
		raw, err := base64.StdEncoding.DecodeString(s)
		if err != nil || !utf8.Valid(raw) {
			panic(vm.NewTypeError("invalid base64"))
		}
		return string(raw)
	}); err != nil {
		return err
	}
	_, err := vm.RunString(`
(function () {
  if (typeof globalThis.atob !== "function") globalThis.atob = __dtvB64Decode;
  if (typeof globalThis.btoa !== "function") globalThis.btoa = __dtvB64Encode;
  if (typeof globalThis.TextEncoder !== "function") {
    globalThis.TextEncoder = class {
      encode(input) {
        const s = unescape(encodeURIComponent(String(input == null ? "" : input)));
        const out = new Uint8Array(s.length);
        for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i) & 0xff;
        return out;
      }
    };
  }
  if (typeof globalThis.TextDecoder !== "function") {
    globalThis.TextDecoder = class {
      decode(input) {
        const bytes = input instanceof Uint8Array ? input : new Uint8Array(input || []);
        let s = "";
        for (let i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
        try { return decodeURIComponent(escape(s)); } catch (_) { return s; }
      }
    };
  }
  if (typeof globalThis.URLSearchParams !== "function") {
    globalThis.URLSearchParams = class {
      constructor(init) {
        this.map = new Map();
        if (typeof init === "string") {
          for (const pair of init.replace(/^\?/, "").split("&")) {
            if (!pair) continue;
            const i = pair.indexOf("=");
            const k = decodeURIComponent((i < 0 ? pair : pair.slice(0, i)).replace(/\+/g, " "));
            const v = i < 0 ? "" : decodeURIComponent(pair.slice(i + 1).replace(/\+/g, " "));
            this.append(k, v);
          }
        } else if (init && typeof init === "object") {
          for (const [k, v] of Object.entries(init)) this.append(k, v);
        }
      }
      append(k, v) { const a = this.map.get(String(k)) || []; a.push(String(v)); this.map.set(String(k), a); }
      set(k, v) { this.map.set(String(k), [String(v)]); }
      get(k) { const a = this.map.get(String(k)); return a ? a[0] : null; }
      getAll(k) { return (this.map.get(String(k)) || []).slice(); }
      has(k) { return this.map.has(String(k)); }
      delete(k) { this.map.delete(String(k)); }
      toString() {
        const parts = [];
        for (const [k, values] of this.map) for (const v of values)
          parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(v));
        return parts.join("&");
      }
      [Symbol.iterator]() {
        const rows = [];
        for (const [k, values] of this.map) for (const v of values) rows.push([k, v]);
        return rows[Symbol.iterator]();
      }
    };
  }
  if (typeof globalThis.URL !== "function") {
    globalThis.URL = class {
      constructor(url, base) {
        let raw = String(url);
        if (base && !/^[a-z][a-z0-9+.-]*:/i.test(raw)) {
          const b = new globalThis.URL(String(base));
          raw = raw.startsWith("//") ? b.protocol + raw
            : raw.startsWith("/") ? b.origin + raw
            : b.origin + b.pathname.replace(/[^/]*$/, "") + raw;
        }
        const m = /^([a-z][a-z0-9+.-]*:)\/\/([^/?#]*)([^?#]*)(\?[^#]*)?(#.*)?$/i.exec(raw);
        if (!m) throw new TypeError("Invalid URL");
        this.protocol = m[1].toLowerCase();
        this.host = m[2];
        const colon = this.host.lastIndexOf(":");
        this.hostname = colon > 0 ? this.host.slice(0, colon) : this.host;
        this.port = colon > 0 ? this.host.slice(colon + 1) : "";
        this.pathname = m[3] || "/";
        this.search = m[4] || "";
        this.hash = m[5] || "";
        this.origin = this.protocol + "//" + this.host;
        this.searchParams = new globalThis.URLSearchParams(this.search);
      }
      get href() {
        const q = this.searchParams.toString();
        return this.origin + this.pathname + (q ? "?" + q : "") + this.hash;
      }
      toString() { return this.href; }
    };
  }
})();`)
	if err != nil {
		return errors.New("宿主相容介面初始化失敗")
	}
	return nil
}

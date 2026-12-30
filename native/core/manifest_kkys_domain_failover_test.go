package core

import (
	"testing"

	"github.com/dop251/goja"
)

// Multi-domain real-time failover (Chen 2026-12-30): a busy kkys
// domain (transport failure / 5xx / challenge) retries the same
// path at once on the next approved domain; a definitive 404 does
// not walk domains, and all-challenge still surfaces CF_CHALLENGE.
func TestKKYSDomainFailover(t *testing.T) {
	vm := goja.New()
	_, _ = vm.RunString(`
		var module = { exports: {} };
		var calls = [];
		var mode = "busy";
		var cache = {};
		var host = {
			fetch: function (req) {
				calls.push(req.url);
				if (mode === "busy" && req.url.indexOf("kkys20") >= 0) {
					throw new Error("DTV_FETCH_TIMEOUT");
				}
				if (mode === "challenge" && req.url.indexOf("kkys24") < 0) {
					return { status: 850, body: "cdndefend" };
				}
				if (mode === "missing") {
					return { status: 404, body: "nope" };
				}
				return { status: 200, body: "ok:" + req.url };
			},
			cacheGet: function (k) { return cache[k]; },
			cacheSet: function (k, v) { cache[k] = v; }
		};
	`)
	if _, err := vm.RunString(kkysPresetScript); err != nil {
		t.Fatalf("load kkys preset: %v", err)
	}
	run := func(script string) goja.Value {
		value, err := vm.RunString(script)
		if err != nil {
			t.Fatalf("%s: %v", script, err)
		}
		return value
	}
	body := run(`fetchHtml("https://www.kkys20.com/detail/1.html")`).String()
	if body != "ok:https://www.kkys25.com/detail/1.html" {
		t.Fatalf("busy-domain failover body = %q", body)
	}
	// Remembered domain goes first next time.
	run(`calls = []`)
	_ = run(`fetchHtml("https://www.kkys20.com/detail/2.html")`)
	if got := run(`calls[0]`).String(); got != "https://www.kkys25.com/detail/2.html" {
		t.Fatalf("preferred domain not first: %q", got)
	}
	// Definitive 404: one call only.
	run(`mode = "missing"; calls = []; delete cache["kkys:site-domain"]`)
	if _, err := vm.RunString(`fetchHtml("https://www.kkys20.com/detail/3.html")`); err == nil {
		t.Fatal("404 must throw")
	}
	if got := run(`calls.length`).ToInteger(); got != 1 {
		t.Fatalf("404 walked %d domains, want 1", got)
	}
	// Challenge on earlier domains, plain answer on kkys24.
	run(`mode = "challenge"; calls = []`)
	body = run(`fetchHtml("https://www.kkys20.com/detail/4.html")`).String()
	if body != "ok:https://www.kkys24.com/detail/4.html" {
		t.Fatalf("challenge failover body = %q", body)
	}
}

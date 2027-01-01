package core

import (
	"strings"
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

// Detail shape (Chen 2027-01-01): a 200 page without an
// episode-list on the first domain retries the same numeric id
// on the next domain; a real detail page with no play lines
// anywhere reports 尚無播放線路， never 找不到這部影片.
func TestKKYSDetailShapeFailover(t *testing.T) {
	vm := goja.New()
	_, _ = vm.RunString(`
		var module = { exports: {} };
		var mode = "shape";
		var host = {
			source: "kkys",
			dramaId: function (sid) { return "kkys:" + sid; },
			chapterId: function (sid, x) { return "kkys:" + sid + ":" + x; },
			cacheGet: function () { return null; },
			cacheSet: function () {},
			fetch: function (req) {
				if (mode === "apponly") {
					return { status: 200, body: "<title>温馨提示</title>" +
						"你访问的影视请下载安装手机APP观看" +
						"页面将自动跳转,等待时间: 0" };
				}
				if (mode === "apponly-then-playable" &&
					req.url.indexOf("kkys25") >= 0) {
					return { status: 200, body: "<title>温馨提示</title>" +
						"你访问的影视请下载安装手机APP观看" };
				}
				if (mode === "nolines") {
					return { status: 200, body: "<title>片名</title>" +
						'<div class="detail-desc">簡介</div>' };
				}
				if (req.url.indexOf("kkys25") >= 0) {
					return { status: 200, body: "<title>片名</title>" +
						'<div class="detail-desc">簡介</div>' };
				}
				return { status: 200, body: "<title>片名-可可</title>" +
					'<div class="detail-desc">簡介</div>' +
					'<div class="episode-list">' +
					'<a href="/play/431957-1-1.html" class="episode-item"><span>正片</span></a>' +
					"</div>" };
			}
		};
	`)
	if _, err := vm.RunString(kkysPresetScript); err != nil {
		t.Fatalf("load kkys preset: %v", err)
	}
	value, err := vm.RunString(`detail("431957").chapters.length`)
	if err != nil {
		t.Fatalf("detail shape failover: %v", err)
	}
	if value.ToInteger() != 1 {
		t.Fatalf("chapters = %v, want 1 from next domain", value)
	}
	_, _ = vm.RunString(`mode = "nolines"`)
	_, err = vm.RunString(`detail("431957")`)
	if err == nil || !strings.Contains(err.Error(), "尚無播放線路") {
		t.Fatalf("no-lines detail error = %v, want 尚無播放線路", err)
	}
	// Official app-only redirect page on every domain (Chen
	// 2027-01-01 kkys01 screenshot): report the restriction
	// formally, never 找不到這部影片.
	_, _ = vm.RunString(`mode = "apponly"`)
	_, err = vm.RunString(`detail("396063")`)
	if err == nil || !strings.Contains(err.Error(), "僅供手機 APP 觀看") {
		t.Fatalf("app-only detail error = %v, want 僅供手機 APP 觀看", err)
	}
	// App-only on the first domain still tries the next domain,
	// where a playable detail page wins.
	_, _ = vm.RunString(`mode = "apponly-then-playable"`)
	value, err = vm.RunString(`detail("396063").chapters.length`)
	if err != nil {
		t.Fatalf("app-only then playable detail: %v", err)
	}
	if value.ToInteger() != 1 {
		t.Fatalf("chapters = %v, want 1 from next domain", value)
	}
}


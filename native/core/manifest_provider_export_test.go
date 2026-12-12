package core

import (
	"context"
	"strings"
	"testing"
)

func TestManifestProviderExportContract(t *testing.T) {
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	script := `module.exports = {
		categories: function(force) { return {items:[], incomplete:force}; },
		catalogPage: function(page, category) { return {page,category}; },
		search: function(page, query) { return {page,query}; },
		detail: function(id) { return {id}; },
		rankingPage: function(board, page) { return {board,page}; },
		resolveMedia: function(task) { return {url:task.url}; },
		unlisted: function() { throw Error("unexpected execution"); }
	}`
	if err := r.load(script); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ method, input, want string }{
		{"categories", "[true]", `{"items":[],"incomplete":true}`},
		{"catalogPage", `[2,"short_play"]`, `{"page":2,"category":"short_play"}`},
		{"search", `[1,"測試"]`, `{"page":1,"query":"測試"}`},
		{"detail", `["123"]`, `{"id":"123"}`},
		{"rankingPage", `["hot",1]`, `{"board":"hot","page":1}`},
		{"resolveMedia", `[{"url":"https://example.invalid/fixture.mp4"}]`, `{"url":"https://example.invalid/fixture.mp4"}`},
	} {
		raw, err := r.callProviderExport(tc.method, []byte(tc.input))
		if err != nil || string(raw) != tc.want {
			t.Fatalf("%s: got %s, %v", tc.method, raw, err)
		}
	}
	for _, tc := range []struct{ method, input string }{
		{"unlisted", "[]"}, {"search", "[1]"}, {"detail", "null"},
		{"categories", "not-json"}, {"search", `[1,"` + strings.Repeat("x", 16<<10) + `"]`},
	} {
		if _, err := r.callProviderExport(tc.method, []byte(tc.input)); err == nil {
			t.Fatalf("invalid invocation accepted: %s", tc.method)
		}
	}
}

func TestManifestProviderExportBoundedResult(t *testing.T) {
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := r.load(`module.exports.categories=()=>({value:"x".repeat(17000)});module.exports.detail=()=>null;module.exports.resolveMedia=()=>{if(typeof host.fetch!=="undefined")throw Error("unexpected host");return {url:"https://example.invalid/fixture.mp4"}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.callProviderExport("categories", []byte("[false]")); err == nil {
		t.Fatal("oversized result accepted")
	}
	if _, err := r.callProviderExport("detail", []byte(`["123"]`)); err == nil {
		t.Fatal("null result accepted")
	}
	if _, err := r.callProviderExport("resolveMedia", []byte("[{}]")); err != nil {
		t.Fatal(err)
	}
}

func TestManifestMetadataSettledPromiseContract(t *testing.T) {
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := r.load(`module.exports={
 base:"1234567890123456789",
 categories:async function(){return {items:[],id:await Promise.resolve(this.base)}},
 search:async function(page,q){return {page,query:await Promise.resolve(q)}},
 detail:()=>new Promise(()=>{}),
 catalogPage:()=>({then:()=>{throw Error("thenable should not be invoked")}}),
 rankingPage:async()=>{throw Error("fixture rejected")},
 resolveMedia:async()=>({url:"https://example.invalid/fixture.mp4"})
 }`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ method, input, want string }{
		{"categories", "[false]", `{"items":[],"id":"1234567890123456789"}`},
		{"search", `[2,"測試"]`, `{"page":2,"query":"測試"}`},
	} {
		raw, err := r.callProviderExport(tc.method, []byte(tc.input))
		if err != nil || string(raw) != tc.want {
			t.Fatalf("%s: %s %v", tc.method, raw, err)
		}
	}
	for _, tc := range []struct{ method, input string }{
		{"detail", `["123"]`}, {"catalogPage", `[1,"test"]`}, {"rankingPage", `["hot",1]`}, {"resolveMedia", `[{}]`},
	} {
		if _, err := r.callProviderExport(tc.method, []byte(tc.input)); err == nil {
			t.Fatalf("unsupported Promise or thenable accepted: %s", tc.method)
		}
	}
}

func TestManifestValidCategoryContract(t *testing.T) {
	r, err := newManifestV1Runtime(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	if err := r.load(`module.exports.validCategory = id => id === "short_play";`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ input, want string }{
		{`["short_play"]`, "true"},
		{`["unknown"]`, "false"},
	} {
		raw, err := r.callProviderExport("validCategory", []byte(tc.input))
		if err != nil || string(raw) != tc.want {
			t.Fatalf("category=%s result=%s err=%v", tc.input, raw, err)
		}
	}
	for _, input := range []string{`[null]`, `[1]`, `[{}]`, `[]`, `["a","b"]`, `["` + strings.Repeat("x", 257) + `"]`} {
		if _, err := r.callProviderExport("validCategory", []byte(input)); err == nil {
			t.Fatal("invalid category input accepted")
		}
	}
	for _, body := range []string{`"true"`, `1`, `null`, `Promise.resolve(true)`} {
		if err := r.load("module.exports.validCategory=()=>" + body); err != nil {
			t.Fatal(err)
		}
		if _, err := r.callProviderExport("validCategory", []byte(`["short_play"]`)); err == nil {
			t.Fatal("invalid category result accepted")
		}
	}
}

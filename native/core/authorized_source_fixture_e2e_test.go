package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// This is an original, synthetic fixture. It contains no provider code,
// credentials, network host bindings, or real media URLs. The temporary
// signing key is valid only for this test, never for a production client.
func TestAuthorizedSourceFixtureTLSDownloadVerifyAndExecute(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const script = `module.exports = {
		categories: function() { return ["Fixture"]; },
		search: function(q) { return q === "demo" ? [{id:"demo",title:"Demo"}] : []; },
		detail: function(id) { return {id:id,episodes:[{id:"ep1",title:"Episode 1"}]}; }
	};`
	rel := privateSourceRelease{
		Schema: 1, Kind: "private-source-cache", ID: "hongguo",
		Revision: 24, Version: "fixture.1", SHA256: hongguoModuleDigest(script),
	}
	release, err := json.Marshal(rel)
	if err != nil {
		t.Fatal(err)
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, release))
	index, err := json.Marshal(authorizedSourceIndex{Release: string(release), Signature: signature})
	if err != nil {
		t.Fatal(err)
	}
	archive, err := json.Marshal(privateSourceEnvelope{Release: string(release), Signature: signature, Script: script})
	if err != nil {
		t.Fatal(err)
	}

	var archiveRequests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/cache/release-index.json":
			_, _ = w.Write(index)
		case "/cache/release-24.json":
			archiveRequests.Add(1)
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	// The httptest certificate includes example.com; its trust anchor is
	// supplied by server.Client(). Only the test TCP destination is mapped
	// to loopback. Certificate verification remains enabled.
	client := server.Client()
	transport := client.Transport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "example.com:443" {
			return nil, &net.AddrError{Err: "unexpected fixture destination", Addr: addr}
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	client.Transport = transport
	client.Timeout = 4 * time.Second

	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const base = "https://example.com/cache"
	check := func(want string) {
		t.Helper()
		status, err := updateAuthorizedSourceFeed(ctx, client, base, root, pub)
		if err != nil || status != want {
			t.Fatalf("update = %q, %v; want %q", status, err, want)
		}
	}
	check("updated")
	check("up_to_date")
	if archiveRequests.Load() != 1 {
		t.Fatal("unchanged revision downloaded again")
	}

	path := filepath.Join(privateReleaseDirectory(root), strconv.FormatInt(rel.Revision, 10)+".json")
	// Reverify the exact bytes immediately before execution. This loader
	// is deliberately test-only and never exposes host/network capabilities.
	load := func() (*goja.Runtime, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		body, err := io.ReadAll(io.LimitReader(f, privateReleaseLimit+1))
		if err != nil {
			return nil, err
		}
		if _, err := decodePrivateSourceRelease(body, pub); err != nil {
			return nil, err
		}
		var pkg privateSourceEnvelope
		if err := json.Unmarshal(body, &pkg); err != nil {
			return nil, err
		}
		vm := goja.New()
		if err := vm.Set("module", vm.NewObject()); err != nil {
			return nil, err
		}
		timer := time.AfterFunc(time.Second, func() { vm.Interrupt("fixture execution deadline") })
		defer timer.Stop()
		if _, err := vm.RunString(pkg.Script); err != nil {
			return nil, err
		}
		return vm, nil
	}
	exercise := func() {
		t.Helper()
		vm, err := load()
		if err != nil {
			t.Fatal(err)
		}
		timer := time.AfterFunc(time.Second, func() { vm.Interrupt("fixture execution deadline") })
		defer timer.Stop()
		for _, tc := range []struct{ expression, want string }{
			{`module.exports.categories()[0]`, "Fixture"},
			{`module.exports.search("demo")[0].id`, "demo"},
			{`module.exports.detail("demo").episodes[0].id`, "ep1"},
			{`typeof fetch`, "undefined"},
		} {
			value, err := vm.RunString(tc.expression)
			if err != nil || value.String() != tc.want {
				t.Fatalf("expression %q: %v, %v; want %q", tc.expression, value, err, tc.want)
			}
		}
	}
	exercise()
	bad, err := json.Marshal(privateSourceEnvelope{Release: string(release), Signature: signature, Script: "throw new Error('tampered')"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if vm, err := load(); err == nil || vm != nil {
		t.Fatal("tampered fixture passed verification")
	}
	check("cache_repaired")
	if archiveRequests.Load() != 2 {
		t.Fatal("damaged revision not downloaded again")
	}
	exercise()
}

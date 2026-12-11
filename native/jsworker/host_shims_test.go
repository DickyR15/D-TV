package jsworker

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestHostShims(t *testing.T) {
	script := `module.exports={home:async()=>{
		const enc=new TextEncoder().encode("紅果");
		const dec=new TextDecoder().decode(enc);
		const u=new URL("https://example.com/a/b?x=1&x=2");
		const waited=await new Promise(r=>setTimeout(()=>r("ok"),1));
		return {dec,host:u.hostname,path:u.pathname,x:u.searchParams.getAll("x"),
			b64:btoa("hi"),plain:atob("aGk="),waited};
	}}`
	input, _ := json.Marshal(Request{Script: script, Method: "home"})
	raw, err := Evaluate(context.Background(), input, false)
	if err != nil {
		t.Fatal(err)
	}
	var reply map[string]any
	if json.Unmarshal([]byte(raw), &reply) != nil {
		t.Fatalf("raw = %s", raw)
	}
	if reply["dec"] != "紅果" || reply["host"] != "example.com" ||
		reply["path"] != "/a/b" || reply["b64"] != "aGk=" ||
		reply["plain"] != "hi" || reply["waited"] != "ok" {
		t.Fatalf("reply = %v", reply)
	}
}

func TestHostBridgePreloadsAndSavesDevice(t *testing.T) {
	script := `var spider={home:function(){` +
		`var d=globalThis.__hongguoCachedDevice||{};` +
		`if(typeof __native_save_device==="function")__native_save_device(JSON.stringify({iid:"12345678901",device_id:"12345678902",cdid:"x"}));` +
		`return {iid:d.iid||"",entropy:typeof globalThis.__hongguoEntropy,account:globalThis.__hongguoAccountActive};}};`
	input, _ := json.Marshal(Request{Script: script, Method: "home"})
	host := &HostBridge{DeviceJSON: `{"iid":"11111111111","device_id":"22222222222"}`}
	raw, err := EvaluateWithHost(context.Background(), input, true, nil, host)
	if err != nil {
		t.Fatal(err)
	}
	var reply map[string]any
	if json.Unmarshal([]byte(raw), &reply) != nil || reply["iid"] != "11111111111" ||
		reply["entropy"] != "string" || reply["account"] != false {
		t.Fatalf("unexpected reply %s", raw)
	}
	if !strings.Contains(host.SavedDevice, "12345678901") {
		t.Fatalf("saved device not captured: %q", host.SavedDevice)
	}
	// Without a bridge (untrusted script) no session globals exist.
	raw, err = Evaluate(context.Background(), input, true)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal([]byte(raw), &reply) != nil || reply["iid"] != "" {
		t.Fatalf("untrusted evaluation leaked a session: %s", raw)
	}
}

func TestAccountErrorCodeExtraction(t *testing.T) {
	script := `var spider={accountParse:function(){throw new Error("ACCOUNT_SECONDARY_VERIFICATION_REQUIRED");}};`
	input, _ := json.Marshal(Request{Script: script, Method: "accountParse"})
	_, err := Evaluate(context.Background(), input, true)
	if err == nil || err.Error() != "ACCOUNT_SECONDARY_VERIFICATION_REQUIRED" {
		t.Fatalf("expected stable account code, got %v", err)
	}
}

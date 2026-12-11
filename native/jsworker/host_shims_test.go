package jsworker

import (
	"context"
	"encoding/json"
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

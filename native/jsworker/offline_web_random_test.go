package jsworker

import (
	"context"
	"encoding/json"
	"testing"
)

func TestOfflineWebRandomContract(t *testing.T) {
	const script = `module.exports={
		init:async function(){
			const data=new Uint8Array(34);data.fill(255);
			const sub=data.subarray(1,33);
			this.result={
				alias:window===globalThis,
				identity:crypto.getRandomValues(sub)===sub,
				edges:data[0]===255&&data[33]===255,
				changed:sub.some(v=>v!==255),
				hidden:typeof dtvOfflineRandomBytes==="undefined",
				network:typeof fetch==="undefined"
			};
			return true;
		},
		home:function(){return this.result;}
	}`
	raw,_:=json.Marshal(Request{Script:script,Method:"home"})
	got,err:=Evaluate(context.Background(),raw,false)
	if err!=nil || got!=`{"alias":true,"identity":true,"edges":true,"changed":true,"hidden":true,"network":true}` {
		t.Fatalf("offline random contract failed: %v",err)
	}
	for _,expr:=range []string{
		"crypto.getRandomValues(new Uint8Array(65537))",
		"crypto.getRandomValues(new Float32Array(2))",
		"crypto.getRandomValues({byteLength:1})",
		"(()=>{for(let i=0;i<65;i++)crypto.getRandomValues(new Uint8Array(0))})()",
	} {
		raw,_:=json.Marshal(Request{Script:"module.exports.home=()=>{"+expr+";return {}}",Method:"home"})
		if _,err:=Evaluate(context.Background(),raw,false);err==nil {
			t.Fatal("invalid entropy request accepted")
		}
	}
}

func TestOfflineWebRandomDoesNotExpandWorkerCapabilities(t *testing.T) {
	for _,req:=range []Request{
		{Script:`module.exports.play=()=>({crypto:typeof crypto})`,Method:"play"},
		{Script:`module.exports.player=()=>({crypto:typeof crypto})`,Method:"player"},
		{Script:`module.exports.home=()=>({crypto:typeof crypto})`,Method:"home",AllowedHost:"example.test"},
	} {
		raw,_:=json.Marshal(req)
		got,err:=Evaluate(context.Background(),raw,req.AllowedHost!="")
		if err!=nil||got!=`{"crypto":"undefined"}`{
			t.Fatalf("entropy capability escaped offline display mode: %s %v",req.Method,err)
		}
	}
}

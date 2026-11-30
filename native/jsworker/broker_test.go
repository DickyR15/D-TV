package jsworker
import("context";"encoding/json";"strings";"testing")
func TestIsolatedHTTPBroker(t *testing.T){
 calls:=0
 req:=Request{Method:"search",AllowedHost:"example.com",Script:`module.exports={search:async()=>{const r=await fetch("https://example.com/search",{method:"POST",headers:{"Content-Type":"application/json"},body:"{}"});return {status:r.status,kind:r.headers.get("content-type"),value:await r.json()}}}`}
 raw,_:=json.Marshal(req)
 result,err:=EvaluateWithBroker(context.Background(),raw,false,func(payload string)(string,error){
  calls++
  if !strings.Contains(payload,`"method":"POST"`){t.Fatal("POST not forwarded")}
  return `{"status":200,"body":"{\"ok\":true}","headers":{"content-type":"application/json"}}`,nil
 })
 if err!=nil||calls!=1||!strings.Contains(result,`"ok":true`){t.Fatalf("broker failed: %v",err)}
 if _,err:=Evaluate(context.Background(),raw,false);err==nil{t.Fatal("isolated network opened without broker")}
}

func TestPublicPlaybackHTTPContractFixture(t *testing.T){
 // Synthetic media provider: no real provider endpoint, signature, token
 // or decryption material. Exercise the POST -> HEAD -> result contract.
 script:=`module.exports={play:async(flag,id,flags)=>{
   const response=await fetch("https://example.com/model",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({id})});
   if(!response.ok)throw Error("model failed");
   const model=await response.json();
   const probe=await fetch(model.url,{method:"HEAD",headers:{"Accept":"video/*"},timeoutMs:5000});
   if(!probe.ok||probe.headers.get("Content-Type")!=="video/mp4")throw Error("media rejected");
   return {parse:0,url:model.url,episodeId:id,quality:model.quality,qualities:[model.quality],expiresAt:model.expiresAt};
 }}`
 req:=Request{Method:"play",AllowedHost:"example.com",Script:script,Args:[]any{"public","12345678901",[]any{}}}
 raw,_:=json.Marshal(req)
 calls:=0
 result,err:=EvaluateWithBroker(context.Background(),raw,false,func(payload string)(string,error){
  calls++
  if calls==1 {
   if !strings.Contains(payload,`"method":"POST"`){t.Fatal("expected POST")}
   return `{"status":200,"body":"{\"url\":\"https://example.com/fixture.mp4\",\"quality\":1080,\"expiresAt\":2000000000000}","headers":{"content-type":"application/json"}}`,nil
  }
  if calls!=2||!strings.Contains(payload,`"method":"HEAD"`){t.Fatal("expected one HEAD")}
  return `{"status":200,"body":"","headers":{"content-type":"video/mp4"}}`,nil
 })
 if err!=nil||calls!=2||!strings.Contains(result,`"episodeId":"12345678901"`)||!strings.Contains(result,`"quality":1080`){t.Fatalf("fixture contract failed: %v",err)}
}

func TestFetchResponseCaseAndIteration(t *testing.T){
 script:=`module.exports={search:async()=>{const r=await globalThis.fetch("https://example.com/fixture",{method:"GET",redirect:"manual"});const h=r.headers;return {type:h.get("Content-Type"),has:h.has("CONTENT-TYPE"),keys:[...h.keys()],entries:[...h],url:r.url,redirected:r.redirected,value:await r.json()}}}`
 req:=Request{Method:"search",AllowedHost:"example.com",Script:script}
 raw,_:=json.Marshal(req)
 result,err:=EvaluateWithBroker(context.Background(),raw,false,func(string)(string,error){
  return `{"status":200,"body":"{\"fixture\":true}","headers":{"Content-Type":"application/json"}}`,nil
 })
 if err!=nil{t.Fatal(err)}
 var v struct{Type string;Has bool;Keys []string;Entries [][]string;URL string;Redirected bool;Value map[string]bool}
 if json.Unmarshal([]byte(result),&v)!=nil||v.Type!="application/json"||!v.Has||len(v.Keys)!=1||v.Keys[0]!="content-type"||len(v.Entries)!=1||v.URL!="https://example.com/fixture"||v.Redirected||!v.Value["fixture"]{t.Fatal("response contract mismatch")}
}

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

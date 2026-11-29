package jsworker
import("context";"encoding/json";"testing")
func TestPublicPageProjectionFetch(t *testing.T){
 const address="https://hongguoduanju.com/player/12345678901/12345678902"
 for _,tc:=range []struct{script string;ok bool}{
  {`module.exports={play:async()=>({body:await (await fetch("`+address+`",{headers:{"Referer":"ignored"},timeoutMs:1000})).text()})}`,true},
  {`module.exports={play:async()=>({type:(await fetch("`+address+`")).headers["content-type"]})}`,true},
  {`module.exports={play:async()=>fetch("`+address+`",{timeoutMs:-1})}`,false},
  {`module.exports={play:async()=>fetch("https://example.com")}`,false},
  {`module.exports={play:async()=>fetch("`+address+`",{method:"POST"})}`,false},
  {`module.exports={play:async()=>fetch("`+address+`",{headers:{"Cookie":"fixture"}})}`,false},
 }{
  input,_:=json.Marshal(Request{Script:tc.script,Method:"play",PublicPages:map[string]string{address:"public fixture"}})
  _,err:=Evaluate(context.Background(),input,false)
  if (err==nil)!=tc.ok{t.Fatalf("expected %v, got %v",tc.ok,err)}
 }
}

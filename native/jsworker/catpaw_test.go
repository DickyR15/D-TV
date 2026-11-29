package jsworker
import("context";"encoding/json";"net/netip";"testing")

func TestGenericMethods(t *testing.T){
 script:=`module.exports={init:async()=>true,home:()=>({class:[]}),category:(id,page,filter,ext)=>({id,page}),detail:id=>({id}),search:(key,quick,page)=>({key,page}),play:(flag,id,flags)=>({parse:0,url:"https://example.test/sample.mp4"})}`
 for _,tc:=range []Request{
  {Script:script,Method:"home"},{Script:script,Method:"category",Args:[]any{"a",1,false,map[string]any{}}},
  {Script:script,Method:"detail",Args:[]any{"1"}},{Script:script,Method:"search",Args:[]any{"test",false,1}},
  {Script:script,Method:"play",Args:[]any{"direct","1",[]any{}}},
 }{b,_:=json.Marshal(tc);v,e:=Evaluate(context.Background(),b,false);if e!=nil||!json.Valid([]byte(v)){t.Fatalf("%s: %v",tc.Method,e)}}
}
func TestNetworkGuards(t *testing.T){
 for _,s:=range []string{"127.0.0.1","10.0.0.1","100.64.0.1","169.254.169.254","::1","::ffff:127.0.0.1","64:ff9b::a00:1","192.0.2.1"}{if publicIP(netip.MustParseAddr(s)){t.Fatal("nonpublic accepted",s)}}
 for _,s:=range []string{"http://example.com/","https://example.com:443/","https://example.com.evil.test/","https://user@example.com/","https://example.com/#a"}{if _,e:=allowedURL(s,"example.com");e==nil{t.Fatal("invalid url accepted",s)}}
 for _,tc:=range []Request{
  {Script:`module.exports={home:()=>fetch("https://example.com")}`,Method:"home"},
  {Script:`module.exports={home:()=>require("fs")}`,Method:"home"},
  {Script:`module.exports={home:()=>({})}`,Method:"home",AllowedHost:"example.com"},
 }{b,_:=json.Marshal(tc);if _,e:=Evaluate(context.Background(),b,false);e==nil{t.Fatal("offline restriction failed")}}
}

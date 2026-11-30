package jsworker

import ("context";"io";"net/http";"strings";"testing")

func TestPublicHeadersInitAndManualRedirect(t *testing.T){
 calls:=0
 client:=&http.Client{Transport:hostTestTransport(func(r *http.Request)(*http.Response,error){
  calls++
  if got:=r.Header.Values("Accept");len(got)!=2||got[0]!="application/json"||got[1]!="text/plain"{t.Fatal("multi-value headers lost",got)}
  if r.Header.Get("Referer")!="https://example.com/detail"{t.Fatal("referer lost")}
  return &http.Response{StatusCode:302,Header:http.Header{"Location":[]string{"/public"},"Cache-Control":[]string{"no-cache","max-age=0"}},Request:r,Body:io.NopCloser(strings.NewReader(""))},nil
 })}
 raw:=`{"url":"https://example.com/resource","redirect":"manual","headers":[["Accept","application/json"],["accept","text/plain"],["Referer","https://example.com/detail"]]}`
 out,err:=performPublicFetch(context.Background(),client,"example.com",raw)
 if calls!=1||err!=nil||out.Status!=302||out.Headers["location"]!="https://example.com/public"||out.Headers["cache-control"]!="no-cache, max-age=0"{t.Fatalf("manual redirect: %v %#v",err,out)}
 for _,raw:=range []string{
  `{"url":"https://example.com/","headers":[["Cookie","fixture"]]}`,
  `{"url":"https://example.com/","headers":{"Referer":"https://example.com/?token=fixture"}}`,
  `{"url":"https://example.com/","headers":[["User-Agent","a"],["user-agent","b"]]}`,
 }{_,cancel,err:=buildPublicFetch(context.Background(),"example.com",raw);cancel();if err==nil{t.Fatal("invalid header accepted")}}
}

func TestPublicRedirectDoesNotExposeOtherOriginOrQuery(t *testing.T){
 for _,location:=range []string{"https://other.example/path","/path?token=fixture"}{
  calls:=0
  client:=&http.Client{Transport:hostTestTransport(func(r *http.Request)(*http.Response,error){
   calls++
   return &http.Response{StatusCode:302,Header:http.Header{"Location":[]string{location}},Request:r,Body:io.NopCloser(strings.NewReader(""))},nil
  })}
  out,err:=performPublicFetch(context.Background(),client,"example.com",`{"url":"https://example.com/resource","redirect":"manual"}`)
  if err!=nil||calls!=1||out.Status!=302||out.Headers["location"]!=""{t.Fatal("unsafe redirect exposed or followed")}
 }
}

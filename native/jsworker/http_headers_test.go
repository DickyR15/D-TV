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

func TestSignedRequestHeadersRequireTrustedFlag(t *testing.T){
 headers:=`{"x-gorgon":"synthetic","x-khronos":"123","x-ladon":"synthetic","x-argus":"synthetic","x-helios":"synthetic","x-medusa":"synthetic","x-ss-stub":"synthetic","x-ss-req-ticket":"123","x-xs-from-web":"1","x-tt-request-tag":"synthetic","x-tt-dt":"synthetic","sdk-version":"1","passport-sdk-version":"1","x-vc-bdturing-sdk-version":"1","lc":"1"}`
 raw:=`{"url":"https://example.com/resource","method":"POST","headers":`+headers+`,"body":"{}"}`
 // No flag: the general public path rejects signing headers.
 if _,cancel,err:=buildPublicFetch(WithApprovedDomains(context.Background(),[]string{"example.com"}),"example.com",raw);err==nil{cancel();t.Fatal("signed headers accepted without trusted flag")}else{cancel()}
 // Flag without approved-domains mode is not enough.
 if _,cancel,err:=buildPublicFetch(WithSignedRequestHeaders(context.Background()),"example.com",raw);err==nil{cancel();t.Fatal("signed headers accepted outside approved-domains mode")}else{cancel()}
 // Trusted flag + approved domains: single-value signing headers pass.
 ctx:=WithSignedRequestHeaders(WithApprovedDomains(context.Background(),[]string{"example.com"}))
 request,cancel,err:=buildPublicFetch(ctx,"example.com",raw)
 if err!=nil{cancel();t.Fatal(err)}
 if request.Header.Get("X-Gorgon")!="synthetic"||request.Header.Get("X-Medusa")!="synthetic"||request.Header.Get("Lc")!="1"{cancel();t.Fatal("signed headers missing",request.Header)}
 cancel()
 // Multi-value signing headers stay rejected even with the flag.
 multi:=`{"url":"https://example.com/resource","headers":[["x-gorgon","a"],["x-gorgon","b"]]}`
 if _,cancel,err:=buildPublicFetch(ctx,"example.com",multi);err==nil{cancel();t.Fatal("multi-value signed header accepted")}else{cancel()}
 // Unrelated headers stay rejected even with the flag.
 other:=`{"url":"https://example.com/resource","headers":{"Cookie":"synthetic"}}`
 if _,cancel,err:=buildPublicFetch(ctx,"example.com",other);err==nil{cancel();t.Fatal("cookie accepted with signed-header flag")}else{cancel()}
}

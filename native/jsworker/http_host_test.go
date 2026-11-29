package jsworker
import("context";"io";"net/http";"strings";"testing")

type hostTestTransport func(*http.Request)(*http.Response,error)
func(f hostTestTransport) RoundTrip(r *http.Request)(*http.Response,error){return f(r)}
func TestPublicFetchHTTPContract(t *testing.T){
 calls:=0
 client:=&http.Client{Transport:hostTestTransport(func(r *http.Request)(*http.Response,error){
  calls++
  if r.URL.Host!="example.com"||r.Header.Get("Accept")!="application/json"{t.Fatal("unexpected request")}
  if _,ok:=r.Context().Deadline();!ok{t.Fatal("missing timeout")}
  return &http.Response{StatusCode:200,Header:http.Header{"Content-Type":[]string{"application/json"}},Body:io.NopCloser(strings.NewReader(`{"ok":true}`))},nil
 })}
 for _,method:=range []string{"GET","HEAD"}{
  reply,err:=performPublicFetch(context.Background(),client,"example.com",`{"url":"https://example.com/resource","method":"`+method+`","headers":{"Accept":"application/json"},"timeoutMs":500,"redirect":"manual"}`)
  if err!=nil||reply.Status!=200||reply.Headers["content-type"]!="application/json"{t.Fatalf("bad response: %v",err)}
  if method=="HEAD"&&reply.Body!=""{t.Fatal("HEAD returned body")}
  if method=="GET"&&reply.Body!=`{"ok":true}`{t.Fatal("GET body lost")}
 }
 for _,raw:=range []string{
  `{"url":"https://example.com/","method":"POST","body":"not-json"}`,
  `{"url":"https://example.com/","method":"POST","body":"{}","headers":{"Content-Type":"text/plain"}}`,
  `{"url":"https://other.example/"}`,
  `{"url":"https://example.com/","headers":{"Authorization":"fixture"}}`,
  `{"url":"https://example.com/","headers":{"Cookie":"fixture"}}`,
  `{"url":"https://example.com/","headers":{"Referer":"https://other.example/"}}`,
  `{"url":"https://example.com/","timeoutMs":-1}`,
  `{"url":"https://example.com/","redirect":"follow"}`,
 }{if _,err:=performPublicFetch(context.Background(),client,"example.com",raw);err==nil{t.Fatal("restricted request accepted")}}
 if calls!=2{t.Fatalf("rejected request reached transport: %d",calls)}
}

func TestPublicJSONPost(t *testing.T){
 calls:=0
 client:=&http.Client{Transport:hostTestTransport(func(r *http.Request)(*http.Response,error){
  calls++
  body,_:=io.ReadAll(r.Body)
  if r.Method!="POST"||string(body)!=`{"query":"fixture"}`||!strings.HasPrefix(r.Header.Get("Content-Type"),"application/json"){t.Fatal("POST contract mismatch")}
  return &http.Response{StatusCode:200,Header:http.Header{"Content-Type":[]string{"application/json"}},Body:io.NopCloser(strings.NewReader(`{"ok":true}`))},nil
 })}
 reply,err:=performPublicFetch(context.Background(),client,"example.com",`{"url":"https://example.com/search","method":"POST","headers":{"Content-Type":"application/json"},"body":"{\"query\":\"fixture\"}"}`)
 if err!=nil||reply.Status!=200||calls!=1{t.Fatalf("POST failed: %v",err)}
}

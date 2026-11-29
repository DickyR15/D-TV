package jsworker

import (
 "context"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "strings"
 "time"
 "unicode/utf8"
)

type publicFetchRequest struct {
 URL string `json:"url"`
 Method string `json:"method"`
 Headers map[string]string `json:"headers"`
 Body *string `json:"body"`
 Redirect string `json:"redirect"`
 TimeoutMS int `json:"timeoutMs"`
}

// The administrator-approved public host preview is read-only. Production
// signed API calls require a separate authorized endpoint contract.
func buildPublicFetch(parent context.Context, host, raw string)(*http.Request, context.CancelFunc,error){
 fail:=func()(*http.Request,context.CancelFunc,error){return nil,func(){},errors.New("網路請求不符合公開宿主限制")}
 if len(raw)>16<<10{return fail()}
 var opts publicFetchRequest
 dec:=json.NewDecoder(strings.NewReader(raw));dec.DisallowUnknownFields()
 if dec.Decode(&opts)!=nil||dec.Decode(new(any))!=io.EOF{return fail()}
 u,err:=allowedURL(opts.URL,host);if err!=nil{return fail()}
 method:=strings.ToUpper(opts.Method)
 if method==""{method=http.MethodGet}
 if method!=http.MethodGet&&method!=http.MethodHead{return fail()}
 if opts.Body!=nil|| (opts.Redirect!=""&&opts.Redirect!="manual"&&opts.Redirect!="error"){return fail()}
 if opts.TimeoutMS<0{return fail()}
 timeout:=4*time.Second
 if opts.TimeoutMS>0&&opts.TimeoutMS<4000{timeout=time.Duration(opts.TimeoutMS)*time.Millisecond}
 ctx,cancel:=context.WithTimeout(parent,timeout)
 request,err:=http.NewRequestWithContext(ctx,method,u.String(),nil)
 if err!=nil{cancel();return fail()}
 request.Header.Set("Accept","application/json, text/plain, text/html")
 for key,value:=range opts.Headers{
  if len(value)>1024||strings.ContainsAny(value,"\r\n\x00"){cancel();return fail()}
  switch strings.ToLower(key){
  case "accept","accept-language","user-agent":
   request.Header.Set(key,value)
  case "referer":
   // Do not send a token-bearing or cross-origin referrer.
   if value!="https://"+host+"/"{cancel();return fail()}
   request.Header.Set(key,value)
  default:
   cancel();return fail()
  }
 }
 return request,cancel,nil
}

func performPublicFetch(parent context.Context,client *http.Client,host,raw string)(fetchResult,error){
 var out fetchResult
 request,cancel,err:=buildPublicFetch(parent,host,raw)
 defer cancel()
 if err!=nil{return out,err}
 response,err:=client.Do(request)
 if err!=nil{return out,err}
 defer response.Body.Close()
 // The client never follows redirects. Do not return an untrusted Location
 // value, which may include session tokens or point at an internal service.
 if response.StatusCode>=300&&response.StatusCode<400{return out,errors.New("不允許重新導向")}
 out.Status=response.StatusCode
 out.Headers=map[string]string{}
 for _,name:=range []string{"Content-Type","Content-Length","Content-Range","Accept-Ranges","Content-Encoding"}{
  if value:=response.Header.Get(name);value!=""&&len(value)<=1024{out.Headers[strings.ToLower(name)]=value}
 }
 if request.Method==http.MethodHead{return out,nil}
 body,err:=io.ReadAll(io.LimitReader(response.Body,ResultLimit+1))
 if err!=nil||len(body)>ResultLimit||!utf8.Valid(body){return fetchResult{},errors.New("網路回應無效或超過限制")}
 out.Body=string(body)
 return out,nil
}

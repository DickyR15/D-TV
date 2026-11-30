package jsworker

import (
 "context"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "mime"
 "regexp"
 "strings"
 "time"
 "unicode/utf8"
)

type publicFetchRequest struct {
 URL string `json:"url"`
 Method string `json:"method"`
 Headers json.RawMessage `json:"headers"`
 Body *string `json:"body"`
 Redirect string `json:"redirect"`
 TimeoutMS int `json:"timeoutMs"`
}

// The administrator explicitly approves a single public HTTPS host for a job.
// Ordinary JSON POST is supported without ambient credentials. Provider-specific
// signing, login and protected playback remain separate concerns.
func buildPublicFetch(parent context.Context, host, raw string)(*http.Request, context.CancelFunc,error){
 fail:=func()(*http.Request,context.CancelFunc,error){return nil,func(){},errors.New("網路請求不符合公開宿主限制")}
 if len(raw)>16<<10{return fail()}
 var opts publicFetchRequest
 dec:=json.NewDecoder(strings.NewReader(raw));dec.DisallowUnknownFields()
 if dec.Decode(&opts)!=nil||dec.Decode(new(any))!=io.EOF{return fail()}
 u,err:=allowedURL(opts.URL,host);if err!=nil{return fail()}
 method:=strings.ToUpper(opts.Method)
 if method==""{method=http.MethodGet}
 if method!=http.MethodGet&&method!=http.MethodHead&&method!=http.MethodPost{return fail()}
 if opts.Redirect!=""&&opts.Redirect!="manual"&&opts.Redirect!="error"{return fail()}
 var body io.Reader
 if method==http.MethodPost{
  if opts.Body==nil||len(*opts.Body)>8<<10||!json.Valid([]byte(*opts.Body)){return fail()}
  body=strings.NewReader(*opts.Body)
 }else if opts.Body!=nil{return fail()}
 if opts.TimeoutMS<0{return fail()}
 timeout:=4*time.Second
 if opts.TimeoutMS>0&&opts.TimeoutMS<4000{timeout=time.Duration(opts.TimeoutMS)*time.Millisecond}
 ctx,cancel:=context.WithTimeout(parent,timeout)
 request,err:=http.NewRequestWithContext(ctx,method,u.String(),body)
 if err!=nil{cancel();return fail()}
 request.Header.Set("Accept","application/json, text/plain, text/html")
 if method==http.MethodPost{request.Header.Set("Content-Type","application/json; charset=utf-8")}
 headers,err:=decodePublicHeaders(opts.Headers)
 if err!=nil{cancel();return fail()}
 for key,values:=range headers{
  for _,value:=range values{
   switch key {
   case "accept","accept-language","cache-control","pragma","if-none-match","if-modified-since":
   case "user-agent":
    if len(values)!=1{cancel();return fail()}
   case "content-type":
    media,params,e:=mime.ParseMediaType(value)
    if method!=http.MethodPost||len(values)!=1||e!=nil||media!="application/json"||
       (params["charset"]!=""&&!strings.EqualFold(params["charset"],"utf-8")){cancel();return fail()}
   case "referer":
    if len(values)!=1{cancel();return fail()}
    // A same-origin referrer may include a public path but not tokens.
    ref,e:=allowedURL(value,host)
    if e!=nil||ref.RawQuery!=""||ref.ForceQuery{cancel();return fail()}
   case "range":
    if method==http.MethodPost||len(values)!=1||!regexp.MustCompile(`^bytes=[0-9]{1,12}-[0-9]{0,12}$`).MatchString(value){cancel();return fail()}
   default:
    cancel();return fail()
   }
  }
  request.Header.Del(key)
  for _,value:=range values{request.Header.Add(key,value)}
 }
 return request,cancel,nil
}

func performPublicFetch(parent context.Context,client *http.Client,host,raw string)(fetchResult,error){
 var out fetchResult
 request,cancel,err:=buildPublicFetch(parent,host,raw)
 defer cancel()
 if err!=nil{return out,err}
 // Enforce this contract even if a caller provides a client with a
 // different redirect policy. Do not mutate a shared client or use its jar.
 bounded:=*client
 bounded.Jar=nil
 bounded.CheckRedirect=func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}
 response,err:=bounded.Do(request)
 if err!=nil{return out,err}
 defer response.Body.Close()
 // Expose manual redirect status only, never follow automatically. The
 // Location is visible only if it is an approved same-origin public path.
 var options publicFetchRequest
 _=json.Unmarshal([]byte(raw),&options)
 redirect:=response.StatusCode>=300&&response.StatusCode<400&&response.StatusCode!=304
 if redirect&&options.Redirect!="manual"{return out,errors.New("不允許重新導向")}
 out.Status=response.StatusCode
 out.Headers=map[string]string{}
 for _,name:=range []string{"Content-Type","Content-Length","Content-Range","Accept-Ranges","Content-Encoding","Cache-Control","ETag","Last-Modified","Expires","Date","Vary","Retry-After","Content-Language"}{
  value:=strings.Join(response.Header.Values(name),", ")
  if value!=""&&len(value)<=4096{out.Headers[strings.ToLower(name)]=value}
 }
 if redirect{
  if location,e:=response.Location();e==nil {
   if u,e:=allowedURL(location.String(),host);e==nil&&u.RawQuery==""&&!u.ForceQuery{out.Headers["location"]=u.String()}
  }
  return out,nil
 }
 if request.Method==http.MethodHead{return out,nil}
 body,err:=io.ReadAll(io.LimitReader(response.Body,HTTPBodyLimit+1))
 if err!=nil||len(body)>HTTPBodyLimit||!utf8.Valid(body){return fetchResult{},errors.New("網路回應無效或超過限制")}
 out.Body=string(body)
 return out,nil
}

// FetchPublic is the main-process network broker used by mobile isolated
// workers. The caller binds the host to the administrator's current job.
func FetchPublic(ctx context.Context, host, raw string)(any,error){
 if !hostPattern.MatchString(host)||strings.HasSuffix(host,".local")||strings.HasSuffix(host,".localhost"){return nil,errors.New("網路主機未核准")}
 client:=publicClient(host)
 defer client.CloseIdleConnections()
 return performPublicFetch(ctx,client,host,raw)
}

const HTTPBodyLimit = 384 << 10

// HeadersInit supports a record or an array of name/value pairs. Preserve
// repeated values and normalize names before applying the request policy.
func decodePublicHeaders(raw json.RawMessage)(map[string][]string,error){
 out:=map[string][]string{}
 if len(raw)==0||string(raw)=="null"{return out,nil}
 bad:=errors.New("HTTP 標頭格式無效")
 token:=regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_|~\x60-]+$")
 count,total:=0,0
 add:=func(key,value string)bool{
  count++;total+=len(key)+len(value)
  if count>32||total>8192||len(key)>128||!token.MatchString(key)||len(value)>2048||strings.ContainsAny(value,"\r\n\x00"){return false}
  key=strings.ToLower(key)
  out[key]=append(out[key],strings.TrimSpace(value))
  return true
 }
 var record map[string]json.RawMessage
 if json.Unmarshal(raw,&record)==nil{
  for key,value:=range record{
   var single string
   if len(value)>0&&value[0]=='"'&&json.Unmarshal(value,&single)==nil{
    if !add(key,single){return nil,bad};continue
   }
   var values []string
   if len(value)==0||value[0]!='['||json.Unmarshal(value,&values)!=nil||len(values)==0{return nil,bad}
   for _,v:=range values{if !add(key,v){return nil,bad}}
  }
  return out,nil
 }
 var pairs [][]string
 if json.Unmarshal(raw,&pairs)!=nil{return nil,bad}
 for _,pair:=range pairs{if len(pair)!=2||!add(pair[0],pair[1]){return nil,bad}}
 return out,nil
}

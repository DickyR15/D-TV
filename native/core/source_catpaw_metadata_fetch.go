package core

import (
 "context"
 "encoding/json"
 "errors"
 "strings"
 "time"
 "unicode/utf8"

 "github.com/dop251/goja"
)

// The caller, not JavaScript, chooses the network budget. Existing
// callers keep the two-second limit. A trusted native test caller can
// explicitly grant a longer budget without extending URL or header grants.
func catPawMetadataTimeoutPolicy(broker *manifestHTTPHost)(time.Duration,time.Duration){
 limit:=broker.catPawMetadataTimeoutLimit
 if limit<catPawExecutionLimit||limit>30*time.Second{return catPawExecutionLimit,catPawExecutionLimit}
 defaultTimeout:=12*time.Second
 if defaultTimeout>limit{defaultTimeout=limit}
 return defaultTimeout,limit
}

// A narrow Fetch-shaped adapter over the existing exact-grant HTTP broker.
// This deliberately does not implement browser sessions, general fetch,
// playback network access, or concurrent host IO. JSON POST is limited
// to an exact native-approved metadata query payload; never a login,
// registration, signing or media endpoint.
func installReviewedCatPawMetadataFetch(ctx context.Context, vm *goja.Runtime, broker *manifestHTTPHost) error {
 if broker==nil || broker.client==nil || broker.limit<1 || broker.limit>4 {
  return errors.New("中繼資料網路介面未授權")
 }
 defaultTimeout,limit:=catPawMetadataTimeoutPolicy(broker)
 if err:=vm.Set("dtvMetadataTimeoutPolicy",map[string]int64{"defaultMs":defaultTimeout.Milliseconds(),"limitMs":limit.Milliseconds()});err!=nil{return err}
 calls:=0
 if err:=vm.Set("dtvReviewedMetadataRead",func(call goja.FunctionCall) goja.Value {
  calls++
  if calls>broker.limit {panic(vm.NewTypeError("metadata request limit"))}
  address,ok:=call.Argument(0).(goja.String)
  if !ok {panic(vm.NewTypeError("metadata URL must be a string"))}
  method:=call.Argument(1).String()
  headers:=map[string]string{}
  rawHeaders,ok:=call.Argument(3).(goja.String)
  if !ok || rawHeaders.Length()>16<<10 || json.Unmarshal([]byte(rawHeaders.String()),&headers)!=nil || headers==nil {
   panic(vm.NewTypeError("invalid metadata headers"))
  }
  for name:=range headers {
   switch strings.ToLower(name) {
   case "accept","accept-language","cache-control","pragma","if-none-match","if-modified-since":
   default:panic(vm.NewTypeError("metadata header not approved"))
   }
  }
  timeoutMs:=call.Argument(4).ToInteger()
  if timeoutMs<1 || timeoutMs>limit.Milliseconds() {panic(vm.NewTypeError("invalid metadata timeout"))}
  var body []byte
  switch method {
  case "GET","HEAD":
   if !goja.IsUndefined(call.Argument(2)) {panic(vm.NewTypeError("metadata read body not allowed"))}
  case "POST":
   payload,ok:=call.Argument(2).(goja.String)
   if !ok {panic(vm.NewTypeError("metadata JSON body required"))}
   text:=payload.String()
   approved,granted:=broker.catPawMetadataPOST[address.String()]
   if !granted || text!=approved || len(text)>32<<10 || !utf8.ValidString(text) ||
    !strings.HasPrefix(strings.TrimSpace(text),"{") || !json.Valid([]byte(text)) {
    panic(vm.NewTypeError("metadata JSON payload not approved"))
   }
   headers["Content-Type"]="application/json"
   body=[]byte(text)
  default:
   panic(vm.NewTypeError("unsupported metadata method"))
  }
  if err:=ctx.Err();err!=nil {panic(vm.NewGoError(err))}
  reply,err:=broker.requestWithTimeoutLimit(ctx,address.String(),method,headers,body,time.Duration(timeoutMs)*time.Millisecond,limit)
  if err!=nil {panic(vm.NewTypeError("metadata request failed"))}
  if reply.status<200 || reply.status>=300 {
   // Return a status without exposing provider denial bodies or redirect
   // targets. The adapter never follows redirects or retries this response.
   return vm.ToValue(map[string]any{"status":reply.status,"body":"","headers":map[string]string{}})
  }
  if !utf8.Valid(reply.body) {panic(vm.NewTypeError("invalid metadata text"))}
  return vm.ToValue(map[string]any{"status":reply.status,"body":string(reply.body),"headers":reply.headers})
 });err!=nil{return err}
 _,err:=vm.RunString(`(function(){
 const read=dtvReviewedMetadataRead;
 const defaultTimeout=dtvMetadataTimeoutPolicy.defaultMs,limit=dtvMetadataTimeoutPolicy.limitMs;
 delete globalThis.dtvReviewedMetadataRead;
 delete globalThis.dtvMetadataTimeoutPolicy;
 Object.defineProperty(globalThis,"fetch",{configurable:false,writable:false,value:async function(address,options){
  if(typeof address!=="string")throw Error("metadata URL required");
  if(options!==undefined&&(options===null||typeof options!=="object"||Array.isArray(options)))throw Error("invalid options");
  options=options||{};
  if(Object.keys(options).some(k=>!["method","body","headers","redirect","timeoutMs"].includes(k)))throw Error("unsupported metadata option");
  if(options.redirect!==undefined&&options.redirect!=="manual")throw Error("unsupported metadata redirect");
  const timeout=options.timeoutMs===undefined?defaultTimeout:options.timeoutMs;
  if(!Number.isInteger(timeout)||timeout<1||timeout>limit)throw Error("invalid metadata timeout");
  const requestHeaders=Object.create(null);
  if(options.headers!==undefined){
    if(options.headers===null||typeof options.headers!=="object"||Array.isArray(options.headers))throw Error("invalid metadata headers");
    for(const name of Object.keys(options.headers)){
      const key=name.toLowerCase(),value=options.headers[name];
      if(!["accept","accept-language","cache-control","pragma","if-none-match","if-modified-since"].includes(key)||
         typeof value!=="string"||Object.prototype.hasOwnProperty.call(requestHeaders,key))throw Error("metadata header not approved");
      requestHeaders[key]=value;
    }
  }
  const method=options.method===undefined?"GET":String(options.method).toUpperCase();
  if(method==="POST"&&typeof options.body!=="string")throw Error("metadata JSON body required");
  if(method!=="POST"&&Object.prototype.hasOwnProperty.call(options,"body"))throw Error("metadata read body not allowed");
  const result=read(address,method,options.body,JSON.stringify(requestHeaders),timeout);
  const status=result.status;
  const body=result.body;
  const ok=status>=200&&status<300;
  const responseHeaders=Object.create(null);
  for(const key of Object.keys(result.headers))responseHeaders[key]=result.headers[key];
  Object.defineProperty(responseHeaders,"get",{value:(name)=>{
    const key=String(name).toLowerCase();
    return Object.prototype.hasOwnProperty.call(responseHeaders,key)&&key!=="get"?responseHeaders[key]:null;
  }});
  Object.freeze(responseHeaders);
  return Object.freeze({status,ok,url:address,headers:responseHeaders,
    text:async()=>{if(!ok)throw Error("metadata response rejected");return body;},
    json:async()=>{
      if(!ok)throw Error("metadata response rejected");
      if(body.trim().length===0)throw Error("metadata JSON empty");
      try{return JSON.parse(body);}catch(e){throw Error("metadata JSON invalid");}
    }
  });
 }});
 })()`)
 return err
}

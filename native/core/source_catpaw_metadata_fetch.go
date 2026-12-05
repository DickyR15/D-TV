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

// A narrow Fetch-shaped adapter over the existing exact-grant HTTP broker.
// This deliberately does not implement browser sessions, general fetch,
// playback network access, or concurrent host IO. JSON POST is limited
// to an exact native-approved metadata query payload; never a login,
// registration, signing or media endpoint.
func installReviewedCatPawMetadataFetch(ctx context.Context, vm *goja.Runtime, broker *manifestHTTPHost) error {
 if broker==nil || broker.client==nil || broker.limit<1 || broker.limit>4 {
  return errors.New("中繼資料網路介面未授權")
 }
 calls:=0
 if err:=vm.Set("dtvReviewedMetadataRead",func(call goja.FunctionCall) goja.Value {
  calls++
  if calls>broker.limit {panic(vm.NewTypeError("metadata request limit"))}
  address,ok:=call.Argument(0).(goja.String)
  if !ok {panic(vm.NewTypeError("metadata URL must be a string"))}
  method:=call.Argument(1).String()
  var headers map[string]string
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
   headers=map[string]string{"Content-Type":"application/json"}
   body=[]byte(text)
  default:
   panic(vm.NewTypeError("unsupported metadata method"))
  }
  if err:=ctx.Err();err!=nil {panic(vm.NewGoError(err))}
  reply,err:=broker.request(ctx,address.String(),method,headers,body,2*time.Second)
  if err!=nil {panic(vm.NewTypeError("metadata request failed"))}
  if reply.status<200 || reply.status>=300 {
   // Return a status without exposing provider denial bodies or redirect
   // targets. The adapter never follows redirects or retries this response.
   return vm.ToValue(map[string]any{"status":reply.status,"body":""})
  }
  if !utf8.Valid(reply.body) {panic(vm.NewTypeError("invalid metadata text"))}
  return vm.ToValue(map[string]any{"status":reply.status,"body":string(reply.body)})
 });err!=nil{return err}
 _,err:=vm.RunString(`(function(){
 const read=dtvReviewedMetadataRead;
 delete globalThis.dtvReviewedMetadataRead;
 Object.defineProperty(globalThis,"fetch",{configurable:false,writable:false,value:async function(address,options){
  if(typeof address!=="string")throw Error("metadata URL required");
  if(options!==undefined&&(options===null||typeof options!=="object"||Array.isArray(options)))throw Error("invalid options");
  options=options||{};
  if(Object.keys(options).some(k=>k!=="method"&&k!=="body"))throw Error("unsupported metadata option");
  const method=options.method===undefined?"GET":String(options.method).toUpperCase();
  if(method==="POST"&&typeof options.body!=="string")throw Error("metadata JSON body required");
  if(method!=="POST"&&Object.prototype.hasOwnProperty.call(options,"body"))throw Error("metadata read body not allowed");
  const result=read(address,method,options.body);
  const status=result.status;
  const body=result.body;
  const ok=status>=200&&status<300;
  return Object.freeze({status,ok,url:address,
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

package core

import (
 "context"
 "errors"
 "time"
 "unicode/utf8"

 "github.com/dop251/goja"
)

// A narrow Fetch-shaped adapter over the existing exact-grant HTTP broker.
// This deliberately does not implement browser sessions, general fetch,
// playback network access, or concurrent host IO.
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
  if method!="GET" && method!="HEAD" {panic(vm.NewTypeError("metadata read only"))}
  if err:=ctx.Err();err!=nil {panic(vm.NewGoError(err))}
  reply,err:=broker.request(ctx,address.String(),method,nil,nil,2*time.Second)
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
  if(Object.keys(options).some(k=>k!=="method"))throw Error("unsupported metadata option");
  const method=options.method===undefined?"GET":String(options.method).toUpperCase();
  const result=read(address,method);
  const status=result.status;
  const body=result.body;
  const ok=status>=200&&status<300;
  return Object.freeze({status,ok,url:address,
    text:async()=>{if(!ok)throw Error("metadata response rejected");return body;},
    json:async()=>{if(!ok)throw Error("metadata response rejected");return JSON.parse(body);}
  });
 }});
 })()`)
 return err
}

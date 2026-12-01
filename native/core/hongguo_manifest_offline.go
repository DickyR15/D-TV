package core

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "strings"
 "time"

 "github.com/dop251/goja"
)

const manifestHongguoDigest = "0feea9eddcda0d1b662daa3d38e29d70db88f78d7d1b2771dbd07b8afae0e4df"

type manifestOfflineCategory struct {
 ID string `json:"id"`
 Name string `json:"name"`
}
type manifestOfflineCategories struct {
 Items []manifestOfflineCategory `json:"items"`
 Incomplete bool `json:"incomplete"`
}

// Only the exact reviewed script may enter this native, offline diagnostic.
// No network, persistent state, cryptographic signing, media or device host.
func verifiedHongguoManifestCategories(ctx context.Context, script string) (manifestOfflineCategories, error) {
 if len(script) == 0 || len(script) > 512<<10 {
  return manifestOfflineCategories{}, errors.New("紅果模組大小無效")
 }
 sum := sha256.Sum256([]byte(script))
 if hex.EncodeToString(sum[:]) != manifestHongguoDigest {
  return manifestOfflineCategories{}, errors.New("紅果模組 SHA-256 不符")
 }
 return offlineManifestCategoriesWithExports(ctx, script, true)
}

// Private test seam for synthetic CommonJS fixtures. Never exposed through FFI.
func offlineManifestCategories(parent context.Context, script string) (result manifestOfflineCategories, err error) {
 return offlineManifestCategoriesWithExports(parent, script, false)
}

func offlineManifestCategoriesWithExports(parent context.Context, script string, requireExports bool) (result manifestOfflineCategories, err error) {
 ctx, cancel := context.WithTimeout(parent, 2*time.Second)
 defer cancel()
 vm := goja.New()
 vm.SetMaxCallStackSize(256)
 done := make(chan struct{})
 stop := context.AfterFunc(ctx, func(){ defer close(done); vm.Interrupt(ctx.Err()) })
 defer func(){
  if !stop(){<-done}
  if ctx.Err()!=nil { result,err=manifestOfflineCategories{},ctx.Err() }
 }()
 // Standard byte conversion only. API operations are deliberately absent.
 host := vm.NewObject()
 if err := host.Set("hexDecode", func(raw string) goja.Value {
  if len(raw)>64<<10 {panic(vm.NewTypeError("offline byte limit"))}
  b,e:=hex.DecodeString(raw)
  if e!=nil{panic(vm.NewTypeError("invalid hex"))}
  v,e:=vm.New(vm.Get("Uint8Array"), vm.ToValue(vm.NewArrayBuffer(b)))
  if e!=nil{panic(vm.NewTypeError("byte conversion failed"))}
  return v
 });err!=nil{return result,errors.New("紅果離線宿主初始化失敗")}
 if err := vm.Set("host",host);err!=nil{return result,errors.New("紅果離線宿主初始化失敗")}
 if _,err:=vm.RunString("var module={exports:{}};var exports=module.exports;");err!=nil{return result,errors.New("紅果離線宿主初始化失敗")}
 if _,err:=vm.RunString(script);err!=nil{return result,errors.New("紅果新版 JS 離線初始化失敗")}
 if requireExports {
  if _,err:=vm.RunString(`(function(){
   for (const name of ['categories','catalogPage','search','detail','rankingPage','resolveMedia']) {
    if (typeof module.exports[name] !== 'function') throw Error('missing required export');
   }
  })()`);err!=nil{return result,errors.New("紅果 Manifest API 1 必要介面不完整")}
 }
 value,err:=vm.RunString(`(function(){
  if(typeof module.exports.categories!=="function")throw Error("missing categories");
  const result=module.exports.categories(false);
  if(!result||typeof result.then==="function")throw Error("synchronous result required");
  return JSON.stringify(result);
 })()`)
 if err!=nil{return result,errors.New("紅果新版離線分類執行失敗")}
 raw:=value.String()
 if len(raw)>16<<10||json.Unmarshal([]byte(raw),&result)!=nil||!result.Incomplete||len(result.Items)!=5 {
  return manifestOfflineCategories{},errors.New("紅果離線分類結果不相容")
 }
 allowed:=map[string]string{"short_play":"真人劇","comic_series":"漫劇","ai_series":"AI 劇","listen":"聽書","novel":"小說"}
 for i,row:=range result.Items {
  name,ok:=allowed[row.ID]
  if !ok||strings.TrimSpace(row.Name)==""||len(row.Name)>128{return manifestOfflineCategories{},errors.New("紅果離線分類識別無效")}
  result.Items[i].Name=name
  delete(allowed,row.ID)
 }
 return result,nil
}

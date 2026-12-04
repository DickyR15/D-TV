package core

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "strings"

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
 Compatibility *manifestOfflineCompatibility `json:"compatibility,omitempty"`
}

// Inventory the fixed contract without executing additional exports or granting
// capabilities. Presence is not evidence of functional or playback compatibility.
type manifestOfflineCompatibility struct {
 ExportsPresent []string `json:"exportsPresent"`
 ExportsMissing []string `json:"exportsMissing"`
 HostAvailable []string `json:"hostAvailable"`
 HostUnavailable []string `json:"hostUnavailable"`
 Progress manifestProgressSummary `json:"progress"`
}

func manifestOfflineInventory(r *manifestV1Runtime)(*manifestOfflineCompatibility,error){
 result:=&manifestOfflineCompatibility{
  ExportsPresent:[]string{},ExportsMissing:[]string{},
  HostAvailable:[]string{},HostUnavailable:[]string{},Progress:r.progress,
 }
 module,ok:=r.vm.Get("module").(*goja.Object)
 if !ok{return nil,errors.New("module exports unavailable")}
 exports,ok:=module.Get("exports").(*goja.Object)
 if !ok{return nil,errors.New("module exports unavailable")}
 for _,name:=range []string{"categories","validCategory","catalogPage","search","detail","resolveMedia","suggestions","validRecommendation","recommendations","danmakuIds","danmaku","devices","rankingPage","seasons","coverAddress","needsExtraMetadata","extraMetadata","catalogState","restoreCatalogState"}{
  if _,ok:=goja.AssertFunction(exports.Get(name));ok{result.ExportsPresent=append(result.ExportsPresent,name)}else{result.ExportsMissing=append(result.ExportsMissing,name)}
 }
 for _,name:=range []string{"source","dramaId","chapterId","catalogContext","isKnown","maxPages","retries","sleep","utf8Encode","utf8Decode","hexEncode","hexDecode","base64Encode","base64Decode","parseHtml","parseUrl","preserveIntegers","resolveUrl","fetch","fetchText","fetchPlaylist","reserve","preferredSite","cacheGet","cacheSet","exclusive","loadState","saveState","reportProgress","finishMedia","randomBytes","md5","sha256","sha512","aesCbcEncrypt","aesCbcDecrypt"}{
  value:=r.host.Get(name)
  if value!=nil&&!goja.IsUndefined(value)&&!goja.IsNull(value){
   result.HostAvailable=append(result.HostAvailable,name)
  }else{result.HostUnavailable=append(result.HostUnavailable,name)}
 }
 return result,nil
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
 runtime,e:=newManifestV1Runtime(parent)
 if e!=nil{return result,e}
 defer func(){if e:=runtime.close();e!=nil{result,err=manifestOfflineCategories{},e}}()
 vm:=runtime.vm
 if e:=runtime.load(script);e!=nil{return result,errors.New("紅果新版 JS 離線初始化失敗")}
 if requireExports {
  if _,err:=vm.RunString(`(function(){
   for (const name of ['categories','catalogPage','search','detail','rankingPage','resolveMedia']) {
    if (typeof module.exports[name] !== 'function') throw Error('missing required export');
   }
  })()`);err!=nil{return result,errors.New("紅果 Manifest API 1 必要介面不完整")}
  // The automatic update route is anonymous only. Do not activate a signed
  // module that exposes the upstream account API or QR login entry.
  if _,err:=vm.RunString(`(function(){
   for (const name of ['accountRequest','accountParse','login','qrLogin','qrcodeLogin','syncAccount']) {
    if (Object.prototype.hasOwnProperty.call(module.exports,name)) throw Error('account export forbidden');
   }
   if (Array.isArray(module.exports.meta?.features) && module.exports.meta.features.includes('account')) throw Error('account feature forbidden');
  })()`);err!=nil{return result,errors.New("紅果匿名模組不得包含帳號登入或同步介面")}
 }
 raw,err:=runtime.callProviderExport("categories",[]byte("[false]"))
 if err!=nil{return result,errors.New("紅果新版離線分類執行失敗")}
 if len(raw)>16<<10||json.Unmarshal(raw,&result)!=nil||!result.Incomplete||len(result.Items)!=5 {
  return manifestOfflineCategories{},errors.New("紅果離線分類結果不相容")
 }
 allowed:=map[string]string{"short_play":"真人劇","comic_series":"漫劇","ai_series":"AI 劇","listen":"聽書","novel":"小說"}
 for i,row:=range result.Items {
  name,ok:=allowed[row.ID]
  if !ok||strings.TrimSpace(row.Name)==""||len(row.Name)>128{return manifestOfflineCategories{},errors.New("紅果離線分類識別無效")}
  result.Items[i].Name=name
  delete(allowed,row.ID)
 }
 result.Compatibility,e=manifestOfflineInventory(runtime)
 if e!=nil{return manifestOfflineCategories{},e}
 // Upstream Provider.ValidCategory is synchronous. When the module
 // advertises it, verify its returned offline categories against it.
 // Older API 1 modules without the optional export remain compatible.
 if e:=manifestCheckOfflineCategoryAgreement(runtime,result);e!=nil{return manifestOfflineCategories{},e}
 return result,nil
}

func manifestCheckOfflineCategoryAgreement(runtime *manifestV1Runtime,result manifestOfflineCategories)error{
 hasValidator:=false
 for _,name:=range result.Compatibility.ExportsPresent{if name=="validCategory"{hasValidator=true;break}}
 if !hasValidator{return nil}
 for _,row:=range result.Items{
  input,e:=json.Marshal([]string{row.ID});if e!=nil{return e}
  raw,e:=runtime.callProviderExport("validCategory",input)
  if e!=nil||string(raw)!="true"{return errors.New("紅果分類驗證與離線分類結果不一致")}
 }
 return nil
}

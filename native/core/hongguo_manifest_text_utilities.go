package core

import (
 "context"
 "encoding/base64"
 "encoding/hex"
 "strings"
 "github.com/dop251/goja"
)

// Pure encoding utilities shared by metadata and playback adapters.
// No request signing, credentials, network or media decryption.
func installManifestTextUtilities(r *manifestV1Runtime)error{
 vm:=r.vm
 const limit=128<<10
 bytesOf:=func(v goja.Value)[]byte{
  if v==nil||goja.IsUndefined(v)||goja.IsNull(v){panic(vm.NewTypeError("byte array required"))}
  b,ok:=v.Export().([]uint8)
  if !ok||len(b)>limit{panic(vm.NewTypeError("invalid byte array or size"))}
  return b
 }
 valueOf:=func(b []byte)goja.Value{
  if len(b)>limit{panic(vm.NewTypeError("byte limit"))}
  v,e:=vm.New(vm.Get("Uint8Array"),vm.ToValue(vm.NewArrayBuffer(b)))
  if e!=nil{panic(vm.NewTypeError("byte conversion failed"))}
  return v
 }
 for name,member:=range map[string]any{
  "utf8Encode":func(s string)goja.Value{if len(s)>limit{panic(vm.NewTypeError("text limit"))};return valueOf([]byte(s))},
  "utf8Decode":func(v goja.Value)string{return strings.ToValidUTF8(string(bytesOf(v)),"�")},
  "hexEncode":func(v goja.Value)string{return hex.EncodeToString(bytesOf(v))},
  "base64Encode":func(v goja.Value)string{return base64.StdEncoding.EncodeToString(bytesOf(v))},
  "base64Decode":func(s string)goja.Value{
   if len(s)>2*limit{panic(vm.NewTypeError("base64 limit"))}
   s=strings.TrimSpace(s)
   b,e:=base64.StdEncoding.Strict().DecodeString(s)
   if e!=nil{b,e=base64.RawStdEncoding.Strict().DecodeString(s)}
   if e!=nil{panic(vm.NewTypeError("Base64 內容無效"))}
   return valueOf(b)
  },
 }{if e:=r.host.Set(name,member);e!=nil{return e}}
 return nil
}

// Preserve only the trusted in-memory script captured by nativeResolve.
// The current request retains its cancellation/deadline, and no old context,
// provider credentials or HTTP state are copied. Re-resolve the same episode.
func (engine *nativeEngine) manifestPlaybackRefreshContext(ctx context.Context,previous nativePlaybackChoice)context.Context{
 if sourceFromDramaID(previous.task.DramaID)!=sourceHongguo{return ctx}
 // A session which used the legacy backend should retain legacy behavior.
 if previous.manifestScript==""{return ctx}
 if engine.downloader!=nil{ctx=withManifestHostConfig(ctx,engine.downloader.cfg)}
 if engine.manifestMetadataCache!=nil{ctx=context.WithValue(ctx,manifestMetadataCacheKey{},engine.manifestMetadataCache)}
 ctx=context.WithValue(ctx,hongguoPlaybackOriginKey{},"resolve")
 if engine.manifestCatalogState!=nil{ctx=context.WithValue(ctx,manifestStateStoreKey{},engine.manifestCatalogState)}
 return context.WithValue(ctx,manifestRankingScriptKey{},previous.manifestScript)
}

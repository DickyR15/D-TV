package core

import(
 "context"
 "errors"
 "github.com/dop251/goja"
)

var errManifestPlaybackLogin=errors.New("紅果模組回報需要登入或授權")
var errManifestPlaybackInvocation=errors.New("紅果 JS 播放解析未完成；需要支援的授權宿主")

// Preserve an explicit module login request without logging arbitrary JS
// exception messages or interpreting a missing host as a successful request.
func manifestPlaybackInvocationError(ctx context.Context,err error)error{
 if e:=ctx.Err();e!=nil{return e}
 var ex *goja.Exception
 if errors.As(err,&ex){
  if obj,ok:=ex.Value().(*goja.Object);ok{
   if v:=obj.Get("loginRequired");v!=nil&&!goja.IsUndefined(v)&&!goja.IsNull(v)&&v.Export()==true{return errManifestPlaybackLogin}
  }
 }
 return errManifestPlaybackInvocation
}
func manifestPlaybackErrorCode(err error)string{
 switch{
 case errors.Is(err,context.Canceled):return "canceled"
 case errors.Is(err,context.DeadlineExceeded):return "timeout"
 case errors.Is(err,errManifestPlaybackLogin):return "module_login_required"
 case errors.Is(err,errManifestPlaybackInvocation):return "module_invocation_failed"
 default:return "media_contract_rejected"
 }
}

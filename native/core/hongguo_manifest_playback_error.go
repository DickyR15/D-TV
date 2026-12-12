package core

import(
 "context"
 "errors"
 "github.com/dop251/goja"
)

var errManifestPlaybackLogin=errors.New("此分集不支援目前的匿名播放介接；D-TV 不提供紅果官方帳號或 QRCode 登入")
var errManifestPlaybackInvocation=errors.New("紅果 JS 播放解析未完成；需要支援的授權宿主")

// Preserve an explicit module login request without logging arbitrary JS
// exception messages or interpreting a missing host as a successful request.
func manifestPlaybackInvocationError(ctx context.Context,err error)error{
 if e:=ctx.Err();e!=nil{return e}
 var ex *goja.Exception
 if errors.Is(err,errManifestPlaybackLogin){return errManifestPlaybackLogin}
 if errors.As(err,&ex)&&manifestExplicitLoginRequest(ex.Value()){return errManifestPlaybackLogin}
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

// Treat only a literal boolean flag as an explicit authorization denial.
// An exception getter must never turn a failed module into a successful
// playback or propagate arbitrary JS text outside the runtime.
func manifestExplicitLoginRequest(value goja.Value)(required bool){
 defer func(){if recover()!=nil{required=false}}()
 obj,ok:=value.(*goja.Object)
 if !ok{return false}
 v:=obj.Get("loginRequired")
 return v!=nil&&!goja.IsUndefined(v)&&!goja.IsNull(v)&&v.Export()==true
}

package core

import(
 "context"
 "testing"
)
func TestManifestTextUtilities(t *testing.T){
 r,e:=newManifestV1Runtime(context.Background());if e!=nil{t.Fatal(e)};defer r.close()
 v,e:=r.vm.RunString(`(function(){const b=host.utf8Encode("繁體中文");return b instanceof Uint8Array && host.utf8Decode(host.base64Decode(host.base64Encode(b)))==="繁體中文" && host.hexEncode(host.base64Decode("AAE"))==="0001" && host.utf8Decode(host.hexDecode("ff"))==="�";})()`)
 if e!=nil||!v.ToBoolean(){t.Fatal("encoding contract failed",e)}
 for _,s:=range []string{`host.base64Decode("!!!")`,`host.hexEncode("bad")`,`host.utf8Encode("a".repeat(131073))`}{
  if _,e=r.vm.RunString(s);e==nil{t.Fatal("invalid input accepted")}
 }
}
func TestManifestRefreshPreservesModuleSnapshot(t *testing.T){
 task,approved:=manifestV1PlaybackFixture()
 previous:=nativeInitialPlaybackChoice(approved.Media,720,task)
 previous.manifestScript="verified fixture"
 engine:=&nativeEngine{}
 ctx,cancel:=context.WithCancel(context.Background());defer cancel()
 resolveCtx:=engine.manifestPlaybackRefreshContext(ctx,previous)
 if resolveCtx.Value(manifestRankingScriptKey{})!=previous.manifestScript||hongguoPlaybackRequestOrigin(resolveCtx)!="resolve"{t.Fatal("module route lost on refresh")}
 merged:=nativeMergeRefreshedPlaybackChoice(previous,nativePlaybackChoice{},nil)
 if merged.manifestScript!=previous.manifestScript{t.Fatal("module snapshot lost")}
 cancel()
 if resolveCtx.Err()!=context.Canceled{t.Fatal("request cancellation lost")}
 previous.task.DramaID="other:1"
 if engine.manifestPlaybackRefreshContext(context.Background(),previous).Value(manifestRankingScriptKey{})!=nil{t.Fatal("module leaked to another provider")}
}

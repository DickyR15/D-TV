package core

import(
 "context"
 "crypto/ed25519"
 "crypto/rand"
 "encoding/base64"
 "encoding/json"
 "testing"
 "path/filepath"
 "time"
)
func TestHongguoManifestCloudSignatureAndVersion(t *testing.T){
 pub,priv,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)}
 script:="module.exports={};"
 manifest:=`{"id":"hongguo","version":"1.0.10","runtime":"js","api":1,"adult":false}`
 release:=hongguoManifestRelease{Schema:1,ID:"hongguo",API:1,Version:"1.0.10",ManifestSHA256:hongguoModuleDigest(manifest),ScriptSHA256:hongguoModuleDigest(script)}
 raw,_:=json.Marshal(release)
 pkg:=hongguoManifestEnvelope{Release:string(raw),Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw)),Manifest:manifest,Script:script}
 body,_:=json.Marshal(pkg)
 candidate,e:=decodeHongguoManifestCloud(body,pub)
 if e!=nil||candidate.release.Version!="1.0.10"{t.Fatal("valid signed update rejected",e)}
 state:=&hongguoManifestCloudState{}
 if e=state.install(candidate);e!=nil{t.Fatal(e)}
 older:=candidate;older.release.Version="1.0.9"
 if e=state.install(older);e==nil{t.Fatal("rollback accepted")}
 conflict:=candidate;conflict.release.ScriptSHA256="other"
 if e=state.install(conflict);e==nil{t.Fatal("same version conflict accepted")}
 pkg.Script+="tamper";body,_=json.Marshal(pkg)
 if _,e=decodeHongguoManifestCloud(body,pub);e==nil{t.Fatal("modified script accepted")}
 if compareHongguoModuleVersion("1.0.10","1.0.9")<=0{t.Fatal("incorrect numeric ordering")}
}

func TestHongguoManifestStartupRefreshWait(t *testing.T){
 state:=&hongguoManifestCloudState{}
 state.waitRefresh(context.Background())
 ready:=state.beginRefresh()
 ctx,cancel:=context.WithCancel(context.Background())
 cancel()
 state.waitRefresh(ctx)
 close(ready)
 ctx,done:=context.WithTimeout(context.Background(),time.Second)
 defer done()
 state.waitRefresh(ctx)
}
func TestHongguoManifestSignedCacheDirectory(t *testing.T){
 root:=t.TempDir()
 want:=filepath.Join(root,"D TV","modules","hongguo","hongguo-manifest-api1.signed.json")
 if got:=hongguoManifestSignedCachePath(root);got!=want{t.Fatalf("module cache path = %q",got)}
}

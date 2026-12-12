package core

import(
 "context"
 "crypto/ed25519"
 "crypto/rand"
 "encoding/base64"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "os"
 "path/filepath"
 "testing"
)
func TestPrivateSignedReleaseRecovery(t *testing.T){
 pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 makeRelease:=func(rev int64,script string)[]byte{
  raw,_:=json.Marshal(privateSourceRelease{Schema:1,Kind:"private-source-cache",ID:"hongguo",Revision:rev,Version:"1.2.0",SHA256:hongguoModuleDigest(script)})
  body,_:=json.Marshal(privateSourceEnvelope{Release:string(raw),Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw)),Script:script})
  return body
 }
 root:=t.TempDir();ctx:=context.Background()
 first:=makeRelease(24,"fixture A");second:=makeRelease(25,"fixture B")
 for _,body:=range [][]byte{first,second,second}{
  if _,err:=installPrivateRelease(ctx,root,pub,body);err!=nil{t.Fatal(err)}
 }
 for _,body:=range [][]byte{first,makeRelease(25,"conflict"),[]byte("tampered")}{
  if _,err:=installPrivateRelease(ctx,root,pub,body);err==nil{t.Fatal("unsafe update accepted")}
 }
 state,err:=scanPrivateReleases(root,pub)
 if err!=nil||state.valid.Revision!=25||state.damaged{t.Fatal("latest verified state missing",err)}
 if err:=os.WriteFile(filepath.Join(privateReleaseDirectory(root),"25.json"),[]byte("tampered"),0600);err!=nil{t.Fatal(err)}
 state,err=scanPrivateReleases(root,pub)
 if err!=nil||state.high!=25||state.valid.Revision!=24||!state.damaged{t.Fatal("recovery lost previous revision",err)}
 if _,err:=installPrivateRelease(ctx,root,pub,first);err==nil{t.Fatal("damaged cache allowed downgrade")}
 if _,err:=installPrivateRelease(ctx,root,pub,second);err!=nil{t.Fatal("signed same revision repair failed",err)}
 state,err=scanPrivateReleases(root,pub)
 if err!=nil||state.damaged||state.valid.Revision!=25{t.Fatal("repair not verified",err)}
}

func TestPrivateSignedReleaseDownloadContract(t *testing.T){
 pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 script:="module.exports={home:()=>({class:[]})}"
 release,_:=json.Marshal(privateSourceRelease{Schema:1,Kind:"private-source-cache",ID:"hongguo",Revision:24,Version:"1.2.0",SHA256:hongguoModuleDigest(script)})
 pkg,_:=json.Marshal(privateSourceEnvelope{Release:string(release),Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,release)),Script:script})
 status:=http.StatusOK;payload:=string(pkg);calls:=0
 client:=&http.Client{Transport:privateSourceTestTransport(func(r *http.Request)(*http.Response,error){
  calls++
  if r.URL.String()!=privateReleaseURL||r.Header.Get("Authorization")!="Bearer synthetic-token"||r.Header.Get("Accept")!="application/vnd.github.raw+json"{t.Fatal("request contract mismatch")}
  return &http.Response{StatusCode:status,Header:http.Header{"Location":{"https://other.example/"}},Body:io.NopCloser(strings.NewReader(payload))},nil
 })}
 ctx:=context.Background()
 root:=t.TempDir()
 body,err:=fetchPrivateRelease(ctx,client,"synthetic-token");if err!=nil{t.Fatal(err)}
 if _,err=installPrivateRelease(ctx,root,pub,body);err!=nil{t.Fatal(err)}
 for _,bad:=range []int{302,401,404}{
  status=bad
  if _,err:=fetchPrivateRelease(ctx,client,"synthetic-token");err==nil{t.Fatal("invalid HTTP response accepted")}
 }
 status=200;payload=strings.Repeat("x",privateReleaseLimit+1)
 if _,err:=fetchPrivateRelease(ctx,client,"synthetic-token");err==nil{t.Fatal("oversized response accepted")}
 if _,err:=fetchPrivateRelease(ctx,client,"");err==nil||calls!=5{t.Fatal("missing token or redirect contacted transport")}
 state,err:=scanPrivateReleases(root,pub)
 if err!=nil||state.valid.Revision!=24||state.damaged{t.Fatal("valid release not retained",err)}
}

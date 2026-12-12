package core
import (
 "crypto/ed25519"
 "crypto/rand"
 "crypto/sha256"
 "encoding/base64"
 "encoding/json"
 "fmt"
 "strings"
 "testing"
)
func TestHongguoCandidatePreservesWholeFileAndSeparatesPurpose(t *testing.T){
 pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 script:=[]byte("// 原始碼\r\n"+strings.Repeat("x",451000)+"\r\n")
 manifest:=fmt.Sprintf(`{"schema":1,"source":"hongguo","purpose":"review-only","sequence":1,"version":"1.1.0-dev.23","sha256":"%x"}`,sha256.Sum256(script))
 p:=hongguoCandidatePackage{Manifest:manifest,Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,[]byte(manifest))),ScriptBase64:base64.StdEncoding.EncodeToString(script)}
 raw,_:=json.Marshal(p)
 m,out,err:=decodeHongguoCandidate(raw,pub)
 if err!=nil||m.Version!="1.1.0-dev.23"||string(out)!=string(script){t.Fatalf("byte preservation failed: %v",err)}
 p.ScriptBase64=base64.StdEncoding.EncodeToString([]byte("changed"))
 raw,_=json.Marshal(p)
 if _,_,err=decodeHongguoCandidate(raw,pub);err==nil{t.Fatal("tampering accepted")}
 p.ScriptBase64=base64.StdEncoding.EncodeToString(script)
 p.Manifest=strings.ReplaceAll(manifest,"review-only","executable")
 p.Signature=base64.StdEncoding.EncodeToString(ed25519.Sign(priv,[]byte(p.Manifest)))
 raw,_=json.Marshal(p)
 if _,_,err=decodeHongguoCandidate(raw,pub);err==nil{t.Fatal("wrong purpose accepted")}
}

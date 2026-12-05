// Offline owner-side tool for signed source archives, not playback grants.
// The private signing key must never be uploaded to the repository or CI.
package main

import (
 "crypto/ed25519"
 "crypto/sha256"
 "crypto/x509"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "encoding/pem"
 "errors"
 "flag"
 "fmt"
 "io"
 "os"
 "regexp"
 "strings"
 "unicode/utf8"
)

const ownerKeyHex = "6f6a51adb7bbff60284a140573cca567e711ed7b6e6ffff584f73da6f7cb2950"
const scriptLimit = 512 << 10
type release struct {
 Schema int `json:"schema"`
 Kind string `json:"kind"`
 ID string `json:"id"`
 Revision int64 `json:"revision"`
 Version string `json:"version"`
 SHA256 string `json:"sha256"`
}
type envelope struct {
 Release string `json:"release"`
 Signature string `json:"signature"`
 Script string `json:"script"`
}
func buildRelease(key ed25519.PrivateKey, rev int64, version string, script []byte)([]byte,error){
 if len(key)!=ed25519.PrivateKeySize||rev<24||rev>999999999||
  !regexp.MustCompile("^[A-Za-z0-9.+-]{1,64}$").MatchString(version)||
  len(script)==0||len(script)>scriptLimit||!utf8.Valid(script)||strings.ContainsRune(string(script),0){
  return nil,errors.New("invalid release input")
 }
 digest:=sha256.Sum256(script)
 raw,err:=json.Marshal(release{1,"private-source-cache","hongguo",rev,version,hex.EncodeToString(digest[:])})
 if err!=nil{return nil,err}
 return json.MarshalIndent(envelope{string(raw),base64.StdEncoding.EncodeToString(ed25519.Sign(key,raw)),string(script)},"","  ")
}
func readBounded(path string,limit int64)([]byte,error){
 info,err:=os.Lstat(path);if err!=nil||!info.Mode().IsRegular()||info.Size()>limit{return nil,errors.New("input file invalid")}
 f,err:=os.Open(path);if err!=nil{return nil,err};defer f.Close()
 b,err:=io.ReadAll(io.LimitReader(f,limit+1));if err!=nil||int64(len(b))>limit{return nil,errors.New("input size invalid")}
 return b,nil
}
func loadKey(path string)(ed25519.PrivateKey,error){
 raw,err:=readBounded(path,8192);if err!=nil{return nil,errors.New("cannot read local key")}
 block,rest:=pem.Decode(raw)
 if block==nil||block.Type!="PRIVATE KEY"||strings.TrimSpace(string(rest))!=""{return nil,errors.New("expected PKCS8 Ed25519 PEM key")}
 parsed,err:=x509.ParsePKCS8PrivateKey(block.Bytes)
 if err!=nil{return nil,errors.New("invalid PKCS8 key")}
 key,ok:=parsed.(ed25519.PrivateKey)
 if !ok||hex.EncodeToString(key.Public().(ed25519.PublicKey))!=ownerKeyHex{return nil,errors.New("key does not match trusted owner public key")}
 return key,nil
}
func run()error{
 scriptPath:=flag.String("script","","original JS file")
 keyPath:=flag.String("key","","local PKCS8 private key PEM (never commit)")
 outPath:=flag.String("out","","new release.json output path")
 rev:=flag.Int64("revision",0,"monotonic revision (>=24)")
 version:=flag.String("version","","release version")
 flag.Parse()
 if *scriptPath==""||*keyPath==""||*outPath==""{return errors.New("script, key and out are required")}
 script,err:=readBounded(*scriptPath,scriptLimit);if err!=nil{return errors.New("cannot read source")}
 key,err:=loadKey(*keyPath);if err!=nil{return err}
 body,err:=buildRelease(key,*rev,*version,script);if err!=nil{return err}
 if len(body)>2<<20{return errors.New("release exceeds cache limit")}
 f,err:=os.OpenFile(*outPath,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
 if err!=nil{return errors.New("output exists or cannot be created")}
 success:=false
 defer func(){f.Close();if !success{os.Remove(*outPath)}}()
 if _,err=f.Write(body);err!=nil{return err}
 if err=f.Sync();err!=nil{return err}
 if err=f.Close();err!=nil{return err}
 success=true
 fmt.Println("Signed cache-only release written; upload only release.json to private repository.")
 return nil
}
func main(){if err:=run();err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}}

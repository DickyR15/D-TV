package main

import(
 "crypto/ed25519"
 "crypto/rand"
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "testing"
)
func TestBuildReleaseExactBytes(t *testing.T){
 pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 script:=[]byte("// fixture\r\nmodule.exports={};\n")
 body,err:=buildRelease(priv,24,"1.2.0",script);if err!=nil{t.Fatal(err)}
 var pkg envelope;var meta release
 if json.Unmarshal(body,&pkg)!=nil||json.Unmarshal([]byte(pkg.Release),&meta)!=nil{t.Fatal("invalid envelope")}
 sig,err:=base64.StdEncoding.DecodeString(pkg.Signature)
 sum:=sha256.Sum256(script)
 if err!=nil||!ed25519.Verify(pub,[]byte(pkg.Release),sig)||pkg.Script!=string(script)||meta.SHA256!=hex.EncodeToString(sum[:])||meta.Kind!="private-source-cache"{t.Fatal("invalid signed source")}
 for _,rev:=range []int64{0,23,1000000000}{
  if _,err:=buildRelease(priv,rev,"1.2.0",script);err==nil{t.Fatal("invalid revision accepted")}
 }
}

package core

import (
 "context"
 "crypto/ed25519"
 "crypto/rand"
 "encoding/base64"
 "encoding/json"
 "io"
 "net/http"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestAuthorizedSourceFeedLifecycle(t *testing.T){
 pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 makePair:=func(revision int64,script string)(string,string){
  rel,_:=json.Marshal(privateSourceRelease{Schema:1,Kind:"private-source-cache",ID:"hongguo",Revision:revision,Version:"fixture.1",SHA256:hongguoModuleDigest(script)})
  sig:=base64.StdEncoding.EncodeToString(ed25519.Sign(priv,rel))
  index,_:=json.Marshal(authorizedSourceIndex{Release:string(rel),Signature:sig})
  body,_:=json.Marshal(privateSourceEnvelope{Release:string(rel),Signature:sig,Script:script})
  return string(index),string(body)
 }
 base:="https://distribution.example.org/cache"
 index,archive:=makePair(24,"module.exports={fixture:1}")
 revision:="24"
 status:=200;indexCalls,archiveCalls:=0,0
 client:=&http.Client{Transport:privateSourceTestTransport(func(req *http.Request)(*http.Response,error){
  if req.Header.Get("Authorization")!=""||req.Header.Get("Cookie")!=""{t.Fatal("credential attached")}
  payload:=""
  switch req.URL.String(){
  case base+"/release-index.json":indexCalls++;payload=index
  case base+"/release-"+revision+".json":archiveCalls++;payload=archive
  default:t.Fatal("unexpected URL")
  }
  return &http.Response{StatusCode:status,Header:make(http.Header),Body:io.NopCloser(strings.NewReader(payload))},nil
 })}
 root:=t.TempDir();ctx:=context.Background()
 check:=func(want string){
  t.Helper();got,err:=updateAuthorizedSourceFeed(ctx,client,base,root,pub)
  if err!=nil||got!=want{t.Fatalf("got %s, err %v want %s",got,err,want)}
 }
 check("updated");check("up_to_date")
 if indexCalls!=2||archiveCalls!=1{t.Fatal("same version downloaded twice")}
 index,archive=makePair(25,"module.exports={fixture:2}");revision="25"
 check("updated")
 path:=filepath.Join(privateReleaseDirectory(root),"25.json")
 if err:=os.WriteFile(path,[]byte("corrupted"),0600);err!=nil{t.Fatal(err)}
 check("cache_repaired")
 index,archive=makePair(24,"module.exports={fixture:1}");revision="24"
 if got,err:=updateAuthorizedSourceFeed(ctx,client,base,root,pub);err==nil||got!="rollback_rejected"{t.Fatal("rollback accepted")}
 status=503
 if _,err:=updateAuthorizedSourceFeed(ctx,client,base,root,pub);err==nil{t.Fatal("network failure accepted")}
 s,err:=scanPrivateReleases(root,pub);if err!=nil||s.valid.Revision!=25||s.damaged{t.Fatal("last verified release lost")}
 status=200;index,archive=makePair(26,"module.exports={fixture:3}");revision="26";archive="tampered"
 if got,err:=updateAuthorizedSourceFeed(ctx,client,base,root,pub);err==nil||got!="archive_rejected"{t.Fatal("tampered archive accepted")}
 s,err=scanPrivateReleases(root,pub);if err!=nil||s.valid.Revision!=25{t.Fatal("valid release lost")}
}

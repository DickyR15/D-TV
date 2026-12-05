package core

import (
 "crypto/ed25519"
 "crypto/rand"
 "os"
 "path/filepath"
 "testing"
)

func TestRetiredHongguoCleanupPreservesUnknownFiles(t *testing.T){
 root:=t.TempDir()
 pub,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 dir:=filepath.Join(root,"modules","hongguo")
 if err=os.MkdirAll(dir,0700);err!=nil{t.Fatal(err)}
 for _,name:=range []string{"main.js","manifest.json",hongguoManifestUpdateCache,"hongguo.js"}{
  if err=os.WriteFile(filepath.Join(dir,name),[]byte("unknown content"),0600);err!=nil{t.Fatal(err)}
 }
 removed,failed:=removeRetiredHongguoFiles(root,pub)
 if removed!=0||failed!=0{t.Fatal("unknown files must be preserved")}
 for _,name:=range []string{"main.js","manifest.json",hongguoManifestUpdateCache,"hongguo.js"}{
  if _,err=os.Stat(filepath.Join(dir,name));err!=nil{t.Fatal(err)}
 }
}

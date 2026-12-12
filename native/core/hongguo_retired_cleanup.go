package core

import (
 "crypto/ed25519"
 "io"
 "os"
 "path/filepath"
 "strings"
)

// Delete only authenticated retired release files, never unknown files,
// directories, source-review scripts, or anything behind a symlink.
func removeRetiredHongguoFiles(root string,key ed25519.PublicKey)(removed,failed int){
 if root=="" {return}
 root=filepath.Clean(root)
 for _,dir:=range []string{filepath.Join("modules","hongguo"),filepath.Join("D TV","modules","hongguo"),"."}{
  for _,name:=range []string{hongguoManifestUpdateCache,"manifest.json","main.js"}{
   if dir=="." && name!=hongguoManifestUpdateCache {continue}
   rel:=filepath.Join(dir,name)
   path:=filepath.Join(root,rel)
   cur:=root
   safe:=true
   for _,part:=range strings.Split(rel,string(filepath.Separator)){
    cur=filepath.Join(cur,part)
    info,err:=os.Lstat(cur)
    if err!=nil||info.Mode()&os.ModeSymlink!=0 {safe=false;break}
   }
   if !safe {continue}
   info,err:=os.Lstat(path)
   if err!=nil||!info.Mode().IsRegular()||info.Size()>hongguoManifestUpdateLimit{continue}
   f,err:=os.Open(path);if err!=nil{failed++;continue}
   body,err:=io.ReadAll(io.LimitReader(f,hongguoManifestUpdateLimit+1));f.Close()
   if err!=nil{failed++;continue}
   matched:=false
   switch name{
   case "manifest.json": matched=hongguoModuleDigest(string(body))==hongguoManifestBaseDigest
   case "main.js": matched=hongguoModuleDigest(string(body))==manifestHongguoDigest
   default:
    candidate,e:=decodeHongguoManifestCloud(body,key)
    matched=e==nil&&candidate.release.Version==hongguoManifestBaseVersion
   }
   if matched{
    if err:=os.Remove(path);err!=nil{failed++}else{removed++}
   }
  }
 }
 return
}

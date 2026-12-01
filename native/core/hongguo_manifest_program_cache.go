package core

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "sync"
 "github.com/dop251/goja"
)

// A compiled Program is immutable. Reuse only code, not VM globals, request
// state, host objects or credentials. Keep at most two signed/pinned versions.
type manifestProgramCache struct{
 mu sync.Mutex
 order []string
 programs map[string]*goja.Program
}
var verifiedManifestPrograms manifestProgramCache
func (c *manifestProgramCache) compile(script string)(*goja.Program,error){
 sum:=sha256.Sum256([]byte(script));key:=hex.EncodeToString(sum[:])
 c.mu.Lock();defer c.mu.Unlock()
 if p:=c.programs[key];p!=nil{return p,nil}
 p,e:=goja.Compile("manifest-module.js",script,false);if e!=nil{return nil,e}
 if c.programs==nil{c.programs=map[string]*goja.Program{}}
 if len(c.order)>=2{delete(c.programs,c.order[0]);c.order=c.order[1:]}
 c.order=append(c.order,key);c.programs[key]=p
 return p,nil
}
func manifestRuntimeProgram(ctx context.Context,script string)(*goja.Program,error){
 if e:=ctx.Err();e!=nil{return nil,e}
 trusted,_:=ctx.Value(manifestRankingScriptKey{}).(string)
 sum:=sha256.Sum256([]byte(script))
 if script==trusted||hex.EncodeToString(sum[:])==manifestHongguoDigest{
  return verifiedManifestPrograms.compile(script)
 }
 return goja.Compile("manifest-module.js",script,false)
}

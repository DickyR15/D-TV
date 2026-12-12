package core

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "os"
 "path/filepath"
 "strconv"
 "strings"
 "time"
 "unicode/utf8"
)

// Separate signed archive contract, never installed into a runtime registry.
// Use the owner's separate module signing key, not the compatibility key.
// Repository access is not a signing authority. Keep immutable versions.
const privateReleaseURL="https://api.github.com/repos/DickyR15/hongguo-private/contents/hongguo/release.json?ref=main"
const privateReleasePublicKeyHex="ec0e339af992857899cd5636185cdfcfc00356f1ab2506217d84e10a33b2e894"
const privateReleaseLimit=2<<20
const privateReleaseMaxVersions=32

type privateSourceRelease struct{
 Schema int `json:"schema"`
 Kind string `json:"kind"`
 ID string `json:"id"`
 Revision int64 `json:"revision"`
 Version string `json:"version"`
 SHA256 string `json:"sha256"`
}
type privateSourceEnvelope struct{
 Release string `json:"release"`
 Signature string `json:"signature"`
 Script string `json:"script"`
}
func decodePrivateSourceRelease(body []byte,key ed25519.PublicKey)(privateSourceRelease,error){
 var rel privateSourceRelease
 fail:=errors.New("private release invalid")
 if len(body)==0||len(body)>privateReleaseLimit{return rel,fail}
 var pkg privateSourceEnvelope
 dec:=json.NewDecoder(bytes.NewReader(body));dec.DisallowUnknownFields()
 if dec.Decode(&pkg)!=nil||dec.Decode(new(any))!=io.EOF||len(pkg.Release)>4096||
  verifyProviderCompatibilitySignatureWithKey([]byte(pkg.Release),pkg.Signature,key)!=nil{return rel,fail}
 dec=json.NewDecoder(strings.NewReader(pkg.Release));dec.DisallowUnknownFields()
 if dec.Decode(&rel)!=nil||dec.Decode(new(any))!=io.EOF||rel.Schema!=1||rel.Kind!="private-source-cache"||rel.ID!="hongguo"||
  rel.Revision<24||rel.Revision>999999999||len(rel.Version)==0||len(rel.Version)>64||
  strings.IndexFunc(rel.Version,func(r rune)bool{return !(r>='0'&&r<='9'||r>='a'&&r<='z'||r>='A'&&r<='Z'||r=='.'||r=='-'||r=='+')})>=0||
  !utf8.ValidString(pkg.Script)||strings.ContainsRune(pkg.Script,0)||!verifyPrivateSourceBytes([]byte(pkg.Script),rel.SHA256){return privateSourceRelease{},fail}
 return rel,nil
}
func privateReleaseDirectory(root string)string{return filepath.Join(root,"private-source-cache","hongguo","signed-versions")}
type privateReleaseState struct{
 high int64
 valid privateSourceRelease
 count int
 damaged bool
}
func scanPrivateReleases(root string,key ed25519.PublicKey)(privateReleaseState,error){
 var s privateReleaseState
 dir:=privateReleaseDirectory(root)
 info,err:=os.Lstat(dir)
 if errors.Is(err,os.ErrNotExist){return s,nil}
 if err!=nil||!info.IsDir()||info.Mode()&os.ModeSymlink!=0{return s,errors.New("private release directory invalid")}
 f,err:=os.Open(dir);if err!=nil{return s,err};defer f.Close()
 entries,err:=f.ReadDir(privateReleaseMaxVersions+1)
 if err!=nil&&err!=io.EOF{return s,err}
 if len(entries)>privateReleaseMaxVersions{return s,errors.New("private release capacity exceeded")}
 for _,e:=range entries{
  name:=e.Name()
  if !strings.HasSuffix(name,".json"){continue}
  raw:=strings.TrimSuffix(name,".json");rev,err:=strconv.ParseInt(raw,10,64)
  if err!=nil||rev<24||rev>999999999||strconv.FormatInt(rev,10)!=raw{return s,errors.New("private revision filename invalid")}
  s.count++
  if rev>s.high{s.high=rev}
  info,err:=e.Info()
  if err!=nil||!info.Mode().IsRegular()||info.Size()>privateReleaseLimit{continue}
  f,err:=os.Open(filepath.Join(dir,name));if err!=nil{continue}
  body,err:=io.ReadAll(io.LimitReader(f,privateReleaseLimit+1));f.Close()
  if err!=nil{continue}
  rel,err:=decodePrivateSourceRelease(body,key)
  if err==nil&&rel.Revision==rev&&rel.Revision>s.valid.Revision{s.valid=rel}
 }
 s.damaged=s.high!=s.valid.Revision
 return s,nil
}
func installPrivateRelease(ctx context.Context,root string,key ed25519.PublicKey,body []byte)(privateSourceRelease,error){
 rel,err:=decodePrivateSourceRelease(body,key);if err!=nil{return rel,err}
 state,err:=scanPrivateReleases(root,key);if err!=nil{return privateSourceRelease{},err}
 if rel.Revision<state.high{return privateSourceRelease{},errors.New("rollback rejected")}
 if rel.Revision==state.high&&!state.damaged{
  if rel==state.valid{return rel,nil}
  return privateSourceRelease{},errors.New("same revision conflict")
 }
 repair:=state.damaged&&rel.Revision==state.high
 if state.count>=privateReleaseMaxVersions&&!repair{return privateSourceRelease{},errors.New("private release capacity exceeded")}
 if err=ctx.Err();err!=nil{return privateSourceRelease{},err}
 dir:=privateReleaseDirectory(root)
 if err=os.MkdirAll(dir,0700);err!=nil{return privateSourceRelease{},err}
 path:=filepath.Join(dir,strconv.FormatInt(rel.Revision,10)+".json")
 if repair{
  info,statErr:=os.Lstat(path)
  if statErr!=nil||!info.Mode().IsRegular(){return privateSourceRelease{},errors.New("invalid repair target")}
 }else if _,err=os.Lstat(path);!errors.Is(err,os.ErrNotExist){return privateSourceRelease{},errors.New("revision already exists")}
 if err=writeNativeCacheFile(path,body);err!=nil{return privateSourceRelease{},err}
 verified,err:=scanPrivateReleases(root,key)
 if err!=nil||verified.valid!=rel||verified.damaged{return privateSourceRelease{},errors.New("cache verification after write failed")}
 return rel,nil
}
func fetchPrivateRelease(ctx context.Context,client *http.Client,token string)([]byte,error){
 if client==nil||token==""||len(token)>1024||strings.IndexFunc(token,func(r rune)bool{return r<=32||r>=127})>=0{return nil,catPawReviewFailure("invalid_credentials",0)}
 req,err:=http.NewRequestWithContext(ctx,http.MethodGet,privateReleaseURL,nil);if err!=nil{return nil,catPawReviewFailure("invalid_request",0)}
 req.Header.Set("Authorization","Bearer "+token)
 req.Header.Set("Accept","application/vnd.github.raw+json")
 req.Header.Set("X-GitHub-Api-Version","2022-11-28")
 req.Header.Set("User-Agent","D-TV-Private-Source-Cache/1")
 safe:=*client;safe.Jar=nil;safe.CheckRedirect=func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}
 resp,err:=safe.Do(req);if err!=nil{return nil,catPawReviewFailure("network_failed",0)}
 defer resp.Body.Close()
 if resp.StatusCode!=http.StatusOK{return nil,catPawReviewFailure("http_rejected",resp.StatusCode)}
 body,err:=io.ReadAll(io.LimitReader(resp.Body,privateReleaseLimit+1))
 if err!=nil||len(body)>privateReleaseLimit{return nil,catPawReviewFailure("response_read_failed",0)}
 return body,nil
}
func privateReleaseKey()ed25519.PublicKey{
 raw,_:=hex.DecodeString(privateReleasePublicKeyHex)
 return ed25519.PublicKey(raw)
}
func(engine *nativeEngine) privateSourceStatusLocked()map[string]any{
 result:=map[string]any{"status":"not_cached","active":false}
 state,err:=scanPrivateReleases(engine.directory,privateReleaseKey())
 if err!=nil{result["status"]="cache_invalid";return result}
 if state.valid.Revision>0{
  result["version"]=state.valid.Version;result["sha256"]=state.valid.SHA256;result["revision"]=state.valid.Revision
  result["status"]="signed_cache_verified"
  if state.damaged{result["status"]="previous_verified_newest_damaged"}
  return result
 }
 if state.damaged{result["status"]="cache_invalid";return result}
 if validPrivateSourceCache(privateHongguoSourcePath(engine.directory),privateHongguoSourceDigest){
  result["status"]="pinned_cache_verified";result["version"]="1.1.0-dev.23";result["sha256"]=privateHongguoSourceDigest
 }
 return result
}
func(engine *nativeEngine) privateSourceStatus()map[string]any{
 engine.privateSourceMu.Lock();defer engine.privateSourceMu.Unlock()
 return engine.privateSourceStatusLocked()
}
func(engine *nativeEngine) refreshPrivateSourceCache(parent context.Context,token string)map[string]any{
 engine.privateSourceMu.Lock();defer engine.privateSourceMu.Unlock()
 result:=engine.privateSourceStatusLocked()
 if token==""{token=os.Getenv("DTV_PRIVATE_MODULE_TOKEN")}
 if token==""{result["status"]="credentials_not_configured";return result}
 ctx,cancel:=context.WithTimeout(parent,8*time.Second);defer cancel()
 client:=&http.Client{Timeout:5*time.Second}
 body,err:=fetchPrivateRelease(ctx,client,token)
 if err==nil{
  if _,err=installPrivateRelease(ctx,engine.directory,privateReleaseKey(),body);err!=nil{result["status"]="signed_release_rejected";return result}
  result=engine.privateSourceStatusLocked();result["status"]="signed_release_verified";return result
 }
 var failure *catPawReviewDownloadError
 // Missing signed release can use the pinned baseline, never unsigned latest.
 if !errors.As(err,&failure)||failure.status!=404{result["status"]=catPawReviewFailureCode(err);return result}
 if result["status"]!="not_cached"{return result}
 if err=updatePrivatePinnedSource(ctx,client,token,engine.directory,privateHongguoSourceDigest);err!=nil{result["status"]=fmt.Sprintf("pinned_%s",catPawReviewFailureCode(err));return result}
 result=engine.privateSourceStatusLocked();result["status"]="pinned_downloaded";return result
}

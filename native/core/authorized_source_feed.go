package core

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/json"
 "errors"
 "io"
 "net"
 "net/http"
 "net/url"
 "path/filepath"
 "strconv"
 "strings"
 "time"
)

// Explicit owner-approved distribution origin, supplied at build time only.
// Empty by default; never publish or proxy a private repository automatically.
// Only archives independently authorized for redistribution may be hosted here.
// Cache only: no registry activation or media authorization.
var authorizedSourceFeedBase string
var developerPrivateSourceAccess = "false"
const authorizedIndexLimit=8192
type authorizedSourceIndex struct{
 Release string `json:"release"`
 Signature string `json:"signature"`
}
func decodeAuthorizedSourceIndex(body []byte,key ed25519.PublicKey)(privateSourceRelease,error){
 var idx authorizedSourceIndex
 var rel privateSourceRelease
 fail:=errors.New("invalid signed index")
 if len(body)==0||len(body)>authorizedIndexLimit{return rel,fail}
 dec:=json.NewDecoder(bytes.NewReader(body));dec.DisallowUnknownFields()
 if dec.Decode(&idx)!=nil||dec.Decode(new(any))!=io.EOF||len(idx.Release)>4096||
  verifyProviderCompatibilitySignatureWithKey([]byte(idx.Release),idx.Signature,key)!=nil{return rel,fail}
 dec=json.NewDecoder(strings.NewReader(idx.Release));dec.DisallowUnknownFields()
 if dec.Decode(&rel)!=nil||dec.Decode(new(any))!=io.EOF||rel.Schema!=1||rel.Kind!="private-source-cache"||rel.ID!="hongguo"||
  rel.Revision<24||rel.Revision>999999999||len(rel.Version)==0||len(rel.Version)>64||len(rel.SHA256)!=64||
  strings.IndexFunc(rel.SHA256,func(r rune)bool{return !(r>='0'&&r<='9'||r>='a'&&r<='f')})>=0||
  strings.IndexFunc(rel.Version,func(r rune)bool{return !(r>='0'&&r<='9'||r>='a'&&r<='z'||r>='A'&&r<='Z'||r=='.'||r=='-'||r=='+')})>=0{return privateSourceRelease{},fail}
 return rel,nil
}
func validAuthorizedFeedBase(raw string)bool{
 u,err:=url.Parse(raw)
 if err!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.RawQuery!=""||u.ForceQuery||u.Fragment!=""||u.RawPath!=""||u.Opaque!=""||
  (u.Port()!=""&&u.Port()!="443")||net.ParseIP(u.Hostname())!=nil||!strings.Contains(u.Hostname(),".")||
  strings.EqualFold(u.Hostname(),"api.github.com")||strings.EqualFold(u.Hostname(),"localhost")||strings.HasSuffix(strings.ToLower(u.Hostname()),".local"){return false}
 for _,seg:=range strings.Split(u.Path,"/"){if seg=="."||seg==".."{return false}}
 return true
}
func authorizedFeedGet(ctx context.Context,client *http.Client,base,name string,limit int64)([]byte,error){
 if client==nil||!validAuthorizedFeedBase(base){return nil,errors.New("invalid feed configuration")}
 req,err:=http.NewRequestWithContext(ctx,http.MethodGet,strings.TrimRight(base,"/")+"/"+name,nil)
 if err!=nil{return nil,errors.New("invalid feed request")}
 req.Header.Set("Accept","application/json")
 req.Header.Set("User-Agent","D-TV-Authorized-Source-Cache/1")
 safe:=*client;safe.Jar=nil;safe.CheckRedirect=func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}
 resp,err:=safe.Do(req)
 if err!=nil{return nil,errors.New("feed unavailable")}
 defer resp.Body.Close()
 if resp.StatusCode!=http.StatusOK{return nil,errors.New("feed response rejected")}
 b,err:=io.ReadAll(io.LimitReader(resp.Body,limit+1))
 if err!=nil||int64(len(b))>limit{return nil,errors.New("feed response too large")}
 return b,nil
}
func updateAuthorizedSourceFeed(ctx context.Context,client *http.Client,base,root string,key ed25519.PublicKey)(string,error){
 state,err:=scanPrivateReleases(root,key);if err!=nil{return "cache_invalid",err}
 idx,err:=authorizedFeedGet(ctx,client,base,"release-index.json",authorizedIndexLimit)
 if err!=nil{return "index_unavailable",err}
 rel,err:=decodeAuthorizedSourceIndex(idx,key)
 if err!=nil{return "index_rejected",err}
 if rel.Revision<state.high{return "rollback_rejected",errors.New("index downgrade")}
 if !state.damaged&&rel.Revision==state.high{
  if rel!=state.valid{return "revision_conflict",errors.New("index conflicts with installed release")}
  return "up_to_date",nil
 }
 body,err:=authorizedFeedGet(ctx,client,base,"release-"+strconv.FormatInt(rel.Revision,10)+".json",privateReleaseLimit)
 if err!=nil{return "download_failed",err}
 actual,err:=decodePrivateSourceRelease(body,key)
 if err!=nil||actual!=rel{return "archive_rejected",errors.New("archive does not match signed index")}
 if _,err=installPrivateRelease(ctx,root,key,body);err!=nil{return "install_failed",err}
 if state.damaged&&rel.Revision==state.high{return "cache_repaired",nil}
 return "updated",nil
}
func (engine *nativeEngine) authorizedFeedRoot()string{
 return filepath.Join(engine.directory,"authorized-distribution-cache")
}
func (engine *nativeEngine) authorizedSourceFeedStatus()map[string]any{
 engine.privateSourceMu.Lock();defer engine.privateSourceMu.Unlock()
 return describeAuthorizedSourceFeed(engine.authorizedFeedRoot(),authorizedSourceFeedBase,privateReleaseKey())
}
// Keep configuration state separate from the cache state, so an offline or
// unconfigured build can still inspect its previously verified cache.
func describeAuthorizedSourceFeed(root,base string,key ed25519.PublicKey)map[string]any{
 config:="configured"
 if base==""{config="feed_not_configured"}else if !validAuthorizedFeedBase(base){config="feed_config_invalid"}
 out:=map[string]any{"status":config,"configuration":config,"cacheStatus":"not_cached","active":false}
 state,err:=scanPrivateReleases(root,key)
 if err!=nil{
  out["cacheStatus"]="cache_invalid"
  if config=="configured"{out["status"]="cache_invalid"}
  return out
 }
 if state.valid.Revision>0{
  out["cacheStatus"]="verified_cache";out["version"]=state.valid.Version;out["revision"]=state.valid.Revision;out["sha256"]=state.valid.SHA256
 }
 if state.damaged{out["cacheStatus"]="latest_cache_damaged"}
 if config=="configured"{out["status"]=out["cacheStatus"]}
 return out
}
func(engine *nativeEngine) checkAuthorizedSourceFeed(ctx context.Context){
 if engine.downloader==nil{return}
 engine.privateSourceMu.Lock();defer engine.privateSourceMu.Unlock()
 status:="feed_not_configured"
 if authorizedSourceFeedBase!=""&&!validAuthorizedFeedBase(authorizedSourceFeedBase){
  status="feed_config_invalid"
 }else if authorizedSourceFeedBase!=""{
  client:=&http.Client{Timeout:4*time.Second}
  status,_=updateAuthorizedSourceFeed(ctx,client,authorizedSourceFeedBase,engine.authorizedFeedRoot(),privateReleaseKey())
 }
 engine.downloader.recordDiagnostic(diagnosticEvent{Level:"info",Event:"authorized_source_feed.startup",Message:"status="+status+" active=false"})
}

package core

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "os"
 "path/filepath"
 "regexp"
 "time"
 "unicode/utf8"
)

// A signed *review-only* release is deliberately a different protocol from
// an executable public adapter. Never execute a script from this channel.
const hongguoCandidateMaxScript=512<<10
const hongguoCandidateMaxPackage=800<<10
const hongguoCandidateCache="hongguo-review-candidate.release.json"
const hongguoCandidateURL="https://raw.githubusercontent.com/DickyR15/D-TV/release/v1.0.8-candidate/config/hongguo-review-candidate.release.json"

type hongguoCandidateManifest struct {
 Schema int `json:"schema"`
 Source string `json:"source"`
 Purpose string `json:"purpose"`
 Sequence int `json:"sequence"`
 Version string `json:"version"`
 SHA256 string `json:"sha256"`
}
type hongguoCandidatePackage struct {
 Manifest string `json:"manifest"`
 Signature string `json:"signature"`
 ScriptBase64 string `json:"scriptBase64"`
}
var hongguoCandidateVersionPattern=regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,80}$`)

func decodeHongguoCandidate(body []byte,key ed25519.PublicKey)(hongguoCandidateManifest,[]byte,error){
 var m hongguoCandidateManifest
 var p hongguoCandidatePackage
 if len(body)==0||len(body)>hongguoCandidateMaxPackage{return m,nil,errors.New("紅果完整候選更新檔大小無效")}
 d:=json.NewDecoder(bytes.NewReader(body));d.DisallowUnknownFields()
 if d.Decode(&p)!=nil||d.Decode(new(any))!=io.EOF||len(p.Manifest)==0||len(p.Manifest)>4096{return m,nil,errors.New("紅果完整候選更新格式無效")}
 if err:=verifyProviderCompatibilitySignatureWithKey([]byte(p.Manifest),p.Signature,key);err!=nil{return m,nil,err}
 d=json.NewDecoder(bytes.NewReader([]byte(p.Manifest)));d.DisallowUnknownFields()
 if d.Decode(&m)!=nil||d.Decode(new(any))!=io.EOF||m.Schema!=1||m.Source!="hongguo"||m.Purpose!="review-only"||m.Sequence<1||!hongguoCandidateVersionPattern.MatchString(m.Version){
  return hongguoCandidateManifest{},nil,errors.New("紅果完整候選識別或用途無效")
 }
 script,err:=base64.StdEncoding.Strict().DecodeString(p.ScriptBase64)
 if err!=nil||len(script)==0||len(script)>hongguoCandidateMaxScript||!utf8.Valid(script)||bytes.IndexByte(script,0)>=0 {
  return hongguoCandidateManifest{},nil,errors.New("紅果完整候選原始檔格式無效")
 }
 if sum:=sha256.Sum256(script);m.SHA256!=hex.EncodeToString(sum[:]){return hongguoCandidateManifest{},nil,errors.New("紅果完整候選 SHA-256 不符")}
 return m,script,nil
}

func readHongguoCandidate(path string,key ed25519.PublicKey)(hongguoCandidateManifest,[]byte,error){
 info,err:=os.Lstat(path)
 if err!=nil{return hongguoCandidateManifest{},nil,err}
 if !info.Mode().IsRegular()||info.Size()>hongguoCandidateMaxPackage{return hongguoCandidateManifest{},nil,errors.New("候選快取無效")}
 file,err:=os.Open(path);if err!=nil{return hongguoCandidateManifest{},nil,err};defer file.Close()
 body,err:=io.ReadAll(io.LimitReader(file,hongguoCandidateMaxPackage+1))
 if err!=nil{return hongguoCandidateManifest{},nil,err}
 return decodeHongguoCandidate(body,key)
}

// Only fixed owner GitHub URL, ordinary TLS, no redirects, cookies, source
// credentials or caller-controlled destinations. Missing releases are normal.
func (d *Downloader) refreshHongguoCandidate(ctx context.Context) error {
 d.hongguoCandidateMu.Lock();defer d.hongguoCandidateMu.Unlock()
 if d.cfg.dataDir==""{return errors.New("紅果候選快取目錄無效")}
 keyBytes,err:=hex.DecodeString(providerCompatibilityPublicKeyHex);if err!=nil{return err}
 key:=ed25519.PublicKey(keyBytes)
 path:=filepath.Join(d.cfg.dataDir,hongguoCandidateCache)
 cached,_,cacheErr:=readHongguoCandidate(path,key)
 client:=&http.Client{Timeout:5*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 req,err:=http.NewRequestWithContext(ctx,http.MethodGet,hongguoCandidateURL,nil);if err!=nil{return err}
 req.Header.Set("Accept","application/json")
 response,err:=client.Do(req);if err!=nil{return err};defer response.Body.Close()
 if response.StatusCode==404{return errors.New("尚未發布已簽章的紅果完整候選更新")}
 if response.StatusCode!=200{return fmt.Errorf("紅果候選更新服務 HTTP %d",response.StatusCode)}
 body,err:=io.ReadAll(io.LimitReader(response.Body,hongguoCandidateMaxPackage+1));if err!=nil{return err}
 m,_,err:=decodeHongguoCandidate(body,key);if err!=nil{return err}
 if cacheErr==nil {
  if m.Sequence<cached.Sequence||(m.Sequence==cached.Sequence&&m.SHA256!=cached.SHA256){return errors.New("拒絕舊版或同版本不同內容的紅果候選")}
  if m.Sequence==cached.Sequence{return nil}
 }
 if err=os.MkdirAll(d.cfg.dataDir,0700);err!=nil{return err}
 return writeNativeCacheFile(path,body)
}

func (d *Downloader) checkHongguoCandidateOnce(){
 d.hongguoCandidateStartup.Do(func(){
  // Optional update must never block app initialization or enable playback.
  go func(){
   ctx,cancel:=context.WithTimeout(context.Background(),6*time.Second);defer cancel()
   _=d.refreshHongguoCandidate(ctx)
  }()
 })
}

func (d *Downloader) hongguoCandidateForReview(ctx context.Context,refresh bool)(map[string]any,error){
 var refreshMessage string
 if refresh{
  if err:=d.refreshHongguoCandidate(ctx);err!=nil{refreshMessage=publicError(err).Error()}
 }
 d.hongguoCandidateMu.Lock();defer d.hongguoCandidateMu.Unlock()
 if d.cfg.dataDir==""{return nil,errors.New("紅果候選快取目錄無效")}
 key,err:=hex.DecodeString(providerCompatibilityPublicKeyHex);if err!=nil{return nil,err}
 m,script,err:=readHongguoCandidate(filepath.Join(d.cfg.dataDir,hongguoCandidateCache),ed25519.PublicKey(key))
 if err!=nil{
  if refreshMessage!=""{return nil,errors.New(refreshMessage)}
  return nil,errors.New("目前沒有通過驗證的紅果完整候選更新")
 }
 return map[string]any{"version":m.Version,"sequence":m.Sequence,"sha256":m.SHA256,"scriptBase64":base64.StdEncoding.EncodeToString(script),"purpose":"review-only","updateWarning":refreshMessage},nil
}

package core

import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "io"
 "os"
 "path/filepath"
 "sync"
)

const manifestCatalogStateLimit=16<<10

// Stable API-1 storage for non-credential catalog progress. Never import an
// external provider-states.json or persist identities, sessions or signatures.
// Module versions share this schema, not an authentication/session namespace.
type manifestCatalogFeedState struct {
 Offset int `json:"offset"`
 Initialized bool `json:"initialized"`
 Exhausted bool `json:"exhausted"`
}
type manifestCatalogState struct {
 Version int `json:"version"`
 Feeds map[string]manifestCatalogFeedState `json:"feeds"`
}
type manifestStateStore struct {
 directory string
 mu sync.Mutex
}
type manifestStateStoreKey struct{}

func decodeManifestCatalogState(raw string)([]byte,error){
 fail:=errors.New("invalid module catalog state")
 if len(raw)==0||len(raw)>manifestCatalogStateLimit{return nil,fail}
 var state manifestCatalogState
 d:=json.NewDecoder(bytes.NewReader([]byte(raw)));d.DisallowUnknownFields()
 if d.Decode(&state)!=nil||d.Decode(new(any))!=io.EOF||state.Version!=1||state.Feeds==nil||len(state.Feeds)>3{return nil,fail}
 for key,feed:=range state.Feeds{
  switch key{case "short_play","comic_series","ai_series":default:return nil,fail}
  if feed.Offset<0||feed.Offset>1000000{return nil,fail}
 }
 return json.Marshal(state)
}

func (s *manifestStateStore) file(name string)(string,error){
 if s==nil||s.directory==""||name!="catalog"{return "",errors.New("module state namespace not approved")}
 return filepath.Join(s.directory,"module-state","hongguo","api-1","catalog.json"),nil
}
func (s *manifestStateStore) load(ctx context.Context,name string)(string,error){
 path,e:=s.file(name);if e!=nil{return "",e}
 s.mu.Lock();defer s.mu.Unlock()
 if e=ctx.Err();e!=nil{return "",e}
 info,e:=os.Lstat(path)
 if errors.Is(e,os.ErrNotExist){return "",nil}
 if e!=nil||!info.Mode().IsRegular()||info.Size()>manifestCatalogStateLimit{return "",errors.New("invalid stored catalog state")}
 f,e:=os.Open(path);if e!=nil{return "",e};defer f.Close()
 raw,e:=io.ReadAll(io.LimitReader(f,manifestCatalogStateLimit+1));if e!=nil{return "",e}
 canonical,e:=decodeManifestCatalogState(string(raw));return string(canonical),e
}
func (s *manifestStateStore) save(ctx context.Context,name,value string)error{
 path,e:=s.file(name);if e!=nil{return e}
 raw,e:=decodeManifestCatalogState(value);if e!=nil{return e}
 s.mu.Lock();defer s.mu.Unlock()
 if e=ctx.Err();e!=nil{return e}
 if e=os.MkdirAll(filepath.Dir(path),0700);e!=nil{return e}
 return writeNativeCacheFile(path,raw)
}
func installManifestCatalogState(r *manifestV1Runtime,store *manifestStateStore)error{
 if store==nil{return nil}
 if e:=r.host.Set("loadState",func(name string)(string,error){
  return store.load(r.ctx,name)
 });e!=nil{return e}
 return r.host.Set("saveState",func(name,value string)error{
  return store.save(r.ctx,name,value)
 })
}

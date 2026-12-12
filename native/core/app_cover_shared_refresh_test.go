package core

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "net/http"
 "net/http/httptest"
 "os"
 "sync"
 "testing"
 "time"
)

func TestCoverSharedStaleRefreshPreservesFailure(t *testing.T) {
 plain,_:=syntheticNativeCover(t)
 entered:=make(chan struct{})
 release:=make(chan struct{})
 var once sync.Once
 unblock:=func(){once.Do(func(){close(release)})}
 upstream:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path=="/seed"{_,_=w.Write(plain);return}
  if r.URL.Path=="/poster"{
   select{case <-release: w.WriteHeader(http.StatusServiceUnavailable);return;default:}
   select{case <-entered:default:close(entered)}
   <-release
   w.WriteHeader(http.StatusServiceUnavailable);return
  }
  w.WriteHeader(http.StatusNotFound)
 }))
 defer upstream.Close()
 defer unblock()
 engine,err:=newNativeEngine(t.TempDir());if err!=nil{t.Fatal(err)}
 drama:=nativeDrama{Source:sourceHuangguoAI,Cover:upstream.URL+"/poster"}
 // Seed the exact cache key directly, with a verified but expired image.
 seed:=drama;seed.Cover=upstream.URL+"/seed"
 seedPath,err:=engine.covers.loadAddress(context.Background(),seed,false);if err!=nil{t.Fatal(err)}
 if _,err=os.ReadFile(seedPath);err!=nil{t.Fatal(err)}
 // Use the normal cache key derivation, not a fake result.
 referer:=nativeCoverRefererForDrama(engine.downloader,drama,drama.Cover)
 digest:=sha256.Sum256([]byte(sourceHuangguoAI+"\x00"+drama.Cover+"\x00"+referer))
 key:=hex.EncodeToString(digest[:])
 path:=filepathJoinCover(engine.covers.directory,key+".img")
 if err=os.WriteFile(path,plain,0600);err!=nil{t.Fatal(err)}
 old:=time.Now().Add(-nativeCoverTTL-time.Hour)
 engine.covers.mu.Lock()
 engine.covers.entries[key]=nativeCoverEntry{size:int64(len(plain)),updatedAt:old,usedAt:old}
 engine.covers.size+=int64(len(plain))
 engine.covers.mu.Unlock()
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 if got,err:=engine.covers.loadAddress(ctx,drama,false);err!=nil||got!=path{t.Fatal(got,err)}
 select{case <-entered:case <-ctx.Done():t.Fatal(ctx.Err())}
 engine.covers.mu.Lock()
 pending:=engine.covers.pending[key]
 engine.covers.mu.Unlock()
 if pending==nil{t.Fatal("missing refresh")}
 unblock()
 select{case <-pending.done:case <-ctx.Done():t.Fatal(ctx.Err())}
 if pending.err==nil||pending.path!=""{t.Fatal("shared refresh concealed upstream failure",pending.path,pending.err)}
 if _,err:=os.Stat(path);err!=nil{t.Fatal("temporary failure removed stale image",err)}
}

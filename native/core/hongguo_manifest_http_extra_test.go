package core

import (
 "context"
 "io"
 "net/http"
 "strings"
 "testing"
)

func TestManifestHTTPExtraCapabilities(t *testing.T){
 const primary="https://metadata.example.test/primary"
 const backup="https://backup.example.test/metadata"
 const playlist="https://media.example.test/playlist.m3u8"
 count:=0
 status:=502
 client:=&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
  count++
  body:="ok";code:=200
  if req.URL.String()==primary{code=status}
  if req.URL.String()==playlist{body="#EXTM3U\n#EXTINF:2.5,\nsegment.ts\n#EXT-X-ENDLIST\n"}
  return &http.Response{StatusCode:code,Body:io.NopCloser(strings.NewReader(body)),Header:http.Header{}},nil
 })}
 r,e:=newManifestV1Runtime(context.Background());if e!=nil{t.Fatal(e)};defer r.close()
 grant:=manifestHTTPGrant{methods:map[string]bool{"GET":true}}
 h:=&manifestHTTPHost{client:client,grants:map[string]manifestHTTPGrant{primary:grant,backup:grant,playlist:grant},playlistGrants:map[string]bool{playlist:true},limit:20}
 if e=h.install(r);e!=nil{t.Fatal(e)}
 v,e:=r.vm.RunString(`host.fetchText({url:"https://metadata.example.test/primary",mirrors:["https://backup.example.test/metadata"]}).url`)
 if e!=nil||v.String()!=backup||count!=2{t.Fatal("mirror fallback failed",e,count)}
 status=403
 if _,e=r.vm.RunString(`host.fetchText({url:"https://metadata.example.test/primary",mirrors:["https://backup.example.test/metadata"]})`);e==nil||count!=3{t.Fatal("authorization rejection retried",e,count)}
 if _,e=r.vm.RunString(`host.fetchText({url:"https://metadata.example.test/primary",mirrors:["https://other.example.test/"]})`);e==nil||count!=3{t.Fatal("unapproved mirror accepted",e,count)}
 v,e=r.vm.RunString(`var ticket=host.reserve({url:"https://backup.example.test/metadata",lane:"public",background:false});host.fetch({url:"https://backup.example.test/metadata",ticket}).body`)
 if e!=nil||v.String()!="ok"||count!=4{t.Fatal("reservation failed",e,count)}
 if _,e=r.vm.RunString(`host.fetch({url:"https://backup.example.test/metadata",ticket})`);e==nil||count!=4{t.Fatal("reservation reused",e,count)}
 v,e=r.vm.RunString(`host.fetchPlaylist({url:"https://media.example.test/playlist.m3u8"}).durationMs`)
 if e!=nil||v.ToInteger()!=2500||count!=5{t.Fatal("clear playlist contract failed",e,count)}
 if _,e=r.vm.RunString(`host.fetchPlaylist({url:"https://backup.example.test/metadata"})`);e==nil||count!=5{t.Fatal("unapproved playlist accepted",e,count)}
}
func TestManifestClearPlaylistRejectsProtected(t *testing.T){
 for _,body:=range []string{
  "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"key\"\n#EXTINF:2,\nsegment.ts",
  "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=100\nvariant.m3u8",
  "#EXTM3U\n#EXTINF:NaN,\nsegment.ts",
  "#EXTM3U\n#EXTINF:2,\nhttp://example.test/segment.ts",
 }{if _,e:=manifestClearPlaylist([]byte(body));e==nil{t.Fatal("unsupported playlist accepted")}}
}

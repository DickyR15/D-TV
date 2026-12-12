package core

import (
 "context"
 "crypto/ed25519"
 "crypto/rand"
 "encoding/base64"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "testing"
)

func TestHongguoCloudProbeIsSeparate(t *testing.T){
 pub,priv,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)}
 release:=hongguoManifestRelease{Schema:1,ID:"dtv-probe",API:1,Version:"1.0.0",ManifestSHA256:hongguoModuleDigest(hongguoProbeManifest),ScriptSHA256:hongguoModuleDigest(hongguoProbeScript)}
 raw,_:=json.Marshal(release)
 pkg:=hongguoManifestEnvelope{Release:string(raw),Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw)),Manifest:hongguoProbeManifest,Script:hongguoProbeScript}
 body,_:=json.Marshal(pkg)
 if e=verifyHongguoCloudProbe(body,pub);e!=nil{t.Fatal(e)}
 if _,e=decodeHongguoManifestCloud(body,pub);e==nil{t.Fatal("probe accepted as production module")}
 client:=&http.Client{Transport:manifestV1FixtureTransport(func(req *http.Request)(*http.Response,error){
  if req.URL.Path!="/v1/modules/probe/latest.json"{t.Fatal("wrong diagnostic path")}
  return &http.Response{StatusCode:200,Body:io.NopCloser(strings.NewReader(string(body))),Header:http.Header{}},nil
 })}
 if e=runHongguoCloudProbe(context.Background(),client,pub,"https://modules.example.test/v1/modules/hongguo/latest.json");e!=nil{t.Fatal(e)}
 pkg.Script+=" ";modified,_:=json.Marshal(pkg)
 if verifyHongguoCloudProbe(modified,pub)==nil{t.Fatal("modified probe accepted")}
}

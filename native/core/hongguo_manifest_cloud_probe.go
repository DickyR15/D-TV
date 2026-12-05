package core

import (
 "context"
 "crypto/ed25519"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "net/url"
 "strings"
 "time"
)

// The diagnostic package is distinct from the production module. It must
// never be installed, written to the module cache or used for media requests.
const hongguoProbeManifest = `{"id":"dtv-probe","version":"1.0.0","runtime":"js","api":1,"adult":false}`
const hongguoProbeScript = `module.exports = {probe: function(){return "ok";}};`

func verifyHongguoCloudProbe(body []byte,key ed25519.PublicKey)error{
 fail:=errors.New("invalid signed diagnostic package")
 if len(body)==0||len(body)>16<<10{return fail}
 var pkg hongguoManifestEnvelope
 d:=json.NewDecoder(strings.NewReader(string(body)));d.DisallowUnknownFields()
 if d.Decode(&pkg)!=nil||d.Decode(new(any))!=io.EOF||pkg.Manifest!=hongguoProbeManifest||pkg.Script!=hongguoProbeScript{return fail}
 if verifyProviderCompatibilitySignatureWithKey([]byte(pkg.Release),pkg.Signature,key)!=nil{return fail}
 var release hongguoManifestRelease
 d=json.NewDecoder(strings.NewReader(pkg.Release));d.DisallowUnknownFields()
 if d.Decode(&release)!=nil||d.Decode(new(any))!=io.EOF||release.Schema!=1||release.ID!="dtv-probe"||release.API!=1||release.Version!="1.0.0"||
 release.ManifestSHA256!=hongguoModuleDigest(pkg.Manifest)||release.ScriptSHA256!=hongguoModuleDigest(pkg.Script){return fail}
 return nil
}

func runHongguoCloudProbe(ctx context.Context,client *http.Client,key ed25519.PublicKey,address string)error{
 u,e:=url.Parse(address)
 if e!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.Fragment!=""||u.RawQuery!=""||u.Path!="/v1/modules/hongguo/latest.json"{return errors.New("invalid diagnostic endpoint")}
 u.Path="/v1/modules/probe/latest.json";u.RawPath=""
 req,e:=http.NewRequestWithContext(ctx,http.MethodGet,u.String(),nil);if e!=nil{return e}
 req.Header.Set("Accept","application/json")
 req.Header.Set("User-Agent","D-TV-Module-Update/1")
 res,e:=client.Do(req);if e!=nil{return e}
 defer res.Body.Close()
 if res.StatusCode!=200{return errors.New("diagnostic HTTP response rejected")}
 body,e:=io.ReadAll(io.LimitReader(res.Body,(16<<10)+1));if e!=nil{return e}
 if e=verifyHongguoCloudProbe(body,key);e!=nil{return e}
 runtime,e:=newManifestV1Runtime(ctx);if e!=nil{return e}
 defer runtime.close()
 if e=runtime.load(hongguoProbeScript);e!=nil{return e}
 value,e:=runtime.vm.RunString("module.exports.probe()")
 if e!=nil||value.String()!="ok"{return errors.New("diagnostic JS runtime rejected")}
 return nil
}

func (engine *nativeEngine) checkHongguoCloudProbe(key ed25519.PublicKey,address string){
 ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second);defer cancel()
 client:=&http.Client{Timeout:5*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 message:="status=verified signature=ok sha256=ok js_runtime=ok activated=false"
 level:="info"
 status:="verified"
 if runHongguoCloudProbe(ctx,client,key,address)!=nil{message="status=failed activated=false";level="warn";status="failed"}
 engine.hongguoManifestCloud.updateStatus.setProbe(status)
 engine.downloader.recordDiagnostic(diagnosticEvent{Level:level,Event:"hongguo.manifest_cloud_probe",Source:sourceHongguo,Message:message})
}

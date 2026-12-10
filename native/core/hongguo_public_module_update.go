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
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Signed, owner-published public-media adapters are separate from the built-in
// SDK and the required compatibility manifest. Never run downloaded scripts
// inside the application process. Mobile continues using bundled adapters.
const hongguoOnlineModuleMinVersion = 3
const hongguoOnlineModuleCache = "hongguo-public-module.release.json"
const hongguoOnlineModuleMaxBytes = providerCompatibilityMaxBytes

// The local sources directory holds the signed data-only adapter package,
// not executable private source scripts. Never trust an extracted raw JS.
func hongguoPublicModuleCachePath(root string) string {
	return filepath.Join(root, "pure_core", "sources", hongguoOnlineModuleCache)
}

func writeHongguoPublicModuleCache(root string, body []byte) error {
	path := hongguoPublicModuleCachePath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return writeNativeCacheFile(path, body)
}

var hongguoOnlineModuleURLs = []string{
	"https://raw.githubusercontent.com/DickyR15/D-TV/release/v1.0.8-candidate/config/hongguo-public-module.release.json",
	"https://raw.githubusercontent.com/DickyR15/D-TV/main/config/hongguo-public-module.release.json",
}

type hongguoSignedPublicPackage struct {
	Manifest string `json:"manifest"`
	Signature string `json:"signature"`
	Script string `json:"script"`
	version int
	digest string
}

func decodeHongguoSignedPublicPackage(body []byte, key ed25519.PublicKey, minimum int) (hongguoSignedPublicPackage, error) {
	var p hongguoSignedPublicPackage
	if len(body)==0 || len(body)>hongguoOnlineModuleMaxBytes {
		return p, errors.New("紅果線上模組大小無效")
	}
	dec:=json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err:=dec.Decode(&p); err!=nil || dec.Decode(new(any))!=io.EOF {
		return hongguoSignedPublicPackage{}, errors.New("紅果線上模組格式無效")
	}
	release,err:=verifyBundledSourceModuleRelease([]byte(p.Manifest),p.Signature,key,sourceHongguo,minimum,p.Script)
	if err!=nil { return hongguoSignedPublicPackage{},err }
	p.version,p.digest=release.Version,release.SHA256
	return p,nil
}

func hongguoPublicWorkerPath() (string,error) {
	var name string
	switch runtime.GOOS {
	case "windows": name="DTV-JSWorker.exe"
	case "darwin": name="DTV-JSWorker"
	default: return "",errors.New("此平台目前使用內建紅果模組")
	}
	exe,err:=os.Executable()
	if err!=nil{return "",err}
	path:=filepath.Join(filepath.Dir(exe),name)
	info,err:=os.Lstat(path)
	if err!=nil || !info.Mode().IsRegular() {
		return "",errors.New("找不到隨程式封裝的 JS 工作程序")
	}
	return path,nil
}

type hongguoWorkerInput struct {
	Script string `json:"script"`
	SeriesID string `json:"seriesId"`
	VideoID string `json:"videoId"`
	Data string `json:"data"`
}

type hongguoBoundedWorkerOutput struct { bytes.Buffer }
func (b *hongguoBoundedWorkerOutput) Write(p []byte) (int,error) {
	if b.Len()+len(p)>hongguoModuleResultLimit {
		return 0,errors.New("JS 工作程序輸出超過上限")
	}
	return b.Buffer.Write(p)
}

func runIsolatedHongguoPublicModule(parent context.Context, req hongguoPlaybackRequest, script, raw string) (providerMedia,error) {
	path,err:=hongguoPublicWorkerPath()
	if err!=nil{return providerMedia{},err}
	ctx,cancel:=context.WithTimeout(parent,3*time.Second)
	defer cancel()
	input,err:=json.Marshal(hongguoWorkerInput{Script:script,SeriesID:req.seriesID,VideoID:req.videoID,Data:raw})
	if err!=nil || len(input)>1<<20 {return providerMedia{},errors.New("JS 工作程序輸入無效")}
	cmd:=exec.CommandContext(ctx,path)
	cmd.Dir=filepath.Dir(path)
	// No inherited application secrets. Go's memory limit is advisory, not an
	// operating-system memory quota. This is separate-process fault isolation.
	cmd.Env=[]string{"GOMEMLIMIT=64MiB","GOMAXPROCS=2"}
	cmd.Stdin=bytes.NewReader(input)
	var output hongguoBoundedWorkerOutput
	cmd.Stdout=&output
	cmd.Stderr=io.Discard
	if err:=cmd.Run();err!=nil{
		if ctx.Err()!=nil{return providerMedia{},ctx.Err()}
		return providerMedia{},errors.New("獨立 JS 工作程序執行失敗")
	}
	result,err:=decodeHongguoJSModuleResult(output.String())
	if err!=nil{return providerMedia{},err}
	return hongguoModuleMedia(req,result)
}

func probeIsolatedHongguoPublicModule(ctx context.Context, p hongguoSignedPublicPackage) error {
	req:=hongguoPlaybackRequest{seriesID:"7710822671759461438",videoID:"7710822671759461439"}
	first:=providerMedia{URL:"https://example.test/sample.mp4",Quality:1080,Duration:90*time.Second}
	second:=providerMedia{URL:"https://example.test/backup.mp4",Quality:720,Duration:90*time.Second}
	approved:=first
	approved.Variants=[]providerMedia{first,second}
	_,err:=hongguoPublicModuleMediaWithRunner(ctx,req,approved,p.Script,runIsolatedHongguoPublicModule)
	return err
}

func (d *Downloader) hongguoPublicModuleUpdateStatus() (int,string) {
	d.hongguoRemoteMu.RLock()
	defer d.hongguoRemoteMu.RUnlock()
	return d.hongguoRemotePackage.version,d.hongguoRemoteError
}

func (d *Downloader) setHongguoPublicModuleUpdateError(err error) {
	d.hongguoRemoteMu.Lock()
	defer d.hongguoRemoteMu.Unlock()
	d.hongguoRemoteError=""
	if err!=nil {d.hongguoRemoteError=err.Error()}
}

func (d *Downloader) activeHongguoOnlineModule() hongguoSignedPublicPackage {
	d.hongguoRemoteMu.RLock()
	defer d.hongguoRemoteMu.RUnlock()
	return d.hongguoRemotePackage
}

func (d *Downloader) activateHongguoOnlineModule(p hongguoSignedPublicPackage) {
	d.hongguoRemoteMu.Lock()
	defer d.hongguoRemoteMu.Unlock()
	d.hongguoRemotePackage=p
}

// Optional app startup/update check; never blocks the required compatibility
// check or removes the bundled source. No external provider request is made.
func (d *Downloader) checkHongguoPublicModuleUpdate() {
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	if err:=d.refreshHongguoPublicModule(ctx);err!=nil {
		d.setHongguoPublicModuleUpdateError(err)
	} else { d.setHongguoPublicModuleUpdateError(nil) }
}

func (d *Downloader) refreshHongguoPublicModule(ctx context.Context) error {
	d.hongguoRemoteRefreshMu.Lock()
	defer d.hongguoRemoteRefreshMu.Unlock()
	if _,err:=hongguoPublicWorkerPath();err!=nil{return err}
	key,err:=hex.DecodeString(providerCompatibilityPublicKeyHex)
	if err!=nil{return err}
	if d.cfg.dataDir=="" {return errors.New("紅果模組快取目錄無效")}
	cachePath:=hongguoPublicModuleCachePath(d.cfg.dataDir)
	legacyCachePath:=filepath.Join(d.cfg.dataDir,hongguoOnlineModuleCache)
	active:=d.activeHongguoOnlineModule()
	// Verify cached content again on every launch; never trust a raw local JS.
	if active.version==0 {
		var selectedBody []byte
		var selectedPath string
		for _,candidatePath:=range []string{cachePath,legacyCachePath} {
			info,statErr:=os.Lstat(candidatePath)
			if statErr!=nil || !info.Mode().IsRegular() || info.Size()>hongguoOnlineModuleMaxBytes {continue}
			file,openErr:=os.Open(candidatePath)
			if openErr!=nil {continue}
			body,readErr:=io.ReadAll(io.LimitReader(file,hongguoOnlineModuleMaxBytes+1))
			_ = file.Close()
			if readErr!=nil {continue}
			cached,verifyErr:=decodeHongguoSignedPublicPackage(body,ed25519.PublicKey(key),hongguoOnlineModuleMinVersion)
			if verifyErr!=nil || cached.version<=active.version {continue}
			if probeIsolatedHongguoPublicModule(ctx,cached)!=nil {continue}
			active=cached
			selectedBody=body
			selectedPath=candidatePath
		}
		if active.version!=0 {
			d.activateHongguoOnlineModule(active)
			if selectedPath==legacyCachePath {
				// Preserve the verified legacy cache, even if migration fails.
				if err:=writeHongguoPublicModuleCache(d.cfg.dataDir,selectedBody);err!=nil {
					d.recordDiagnostic(diagnosticEvent{Level:"warn",Event:"hongguo.online_public_module",Source:sourceHongguo,Message:"已驗證模組快取搬移失敗；保留原始快取"})
				}
			}
		}
	}
	// Prefer a verified cached update; otherwise activate the exact reviewed
	// public-data adapter bundled with this executable before remote refresh.
	if active.version==0 {
		if bundled,verifyErr:=decodeBundledHongguoPublicPackage(ed25519.PublicKey(key));verifyErr==nil {
			if probeIsolatedHongguoPublicModule(ctx,bundled)==nil {
				d.activateHongguoOnlineModule(bundled)
				active=bundled
				// Bundled package has already passed signature, hash and worker checks.
				if err:=writeHongguoPublicModuleCache(d.cfg.dataDir,bundledHongguoPublicPackage);err!=nil {
					d.recordDiagnostic(diagnosticEvent{Level:"warn",Event:"hongguo.online_public_module",Source:sourceHongguo,Message:"內建簽章模組快取寫入失敗；繼續使用內建模組"})
				}
			}
		}
	}
	minimum:=hongguoOnlineModuleMinVersion
	if active.version>minimum { minimum=active.version }
	// Dedicated TLS client; no account/device/session headers or cookies.
	client:=&http.Client{Timeout:4*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
	var lastErr error
	for _,address:=range hongguoOnlineModuleURLs {
		body,fetchErr:=fetchProviderCompatibilityResource(ctx,client,address)
		if fetchErr!=nil {lastErr=fetchErr;continue}
		p,verifyErr:=decodeHongguoSignedPublicPackage(body,ed25519.PublicKey(key),minimum)
		if verifyErr!=nil {lastErr=verifyErr;continue}
		if p.version==active.version {
			if p.digest!=active.digest {lastErr=errors.New("紅果模組同版本內容不符，已保留舊版");continue}
			return nil
		}
		if err:=probeIsolatedHongguoPublicModule(ctx,p);err!=nil {lastErr=err;continue}
		if err:=writeHongguoPublicModuleCache(d.cfg.dataDir,body);err!=nil {lastErr=err;continue}
		d.activateHongguoOnlineModule(p)
		return nil
	}
	if lastErr==nil {lastErr=errors.New("沒有可用的紅果線上模組更新")}
	return lastErr
}

func (d *Downloader) hongguoSelectedPublicModuleMedia(ctx context.Context, req hongguoPlaybackRequest, approved providerMedia, bundled, version string) (providerMedia,string,error) {
	// An explicit native/v1 selection in the signed compatibility manifest
	// remains authoritative. Only the default v2 path opts into online updates.
	if version=="bundled-v2" {
		p:=d.activeHongguoOnlineModule()
		if p.version>=hongguoOnlineModuleMinVersion {
			start:=time.Now()
			media,err:=hongguoPublicModuleMediaWithRunner(ctx,req,approved,p.Script,runIsolatedHongguoPublicModule)
			d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.adapter_selection",Source:sourceHongguo,Message:fmt.Sprintf("origin=signed_public_adapter version=%d %s result=%s elapsedMs=%d",p.version,hongguoModuleFingerprint(p.Script),hongguoStageResult(err),time.Since(start).Milliseconds())})
			if err==nil{return media,fmt.Sprintf("online-v%d",p.version),nil}
			if ctx.Err()!=nil{return providerMedia{},version,ctx.Err()}
			d.recordDiagnostic(diagnosticEvent{Level:"warn",Event:"hongguo.online_public_module",Source:sourceHongguo,Message:"線上 JS 模組未通過播放資料驗證；保留內建模組及原始授權資料"})
		}
	}
	start:=time.Now()
	media,err:=hongguoPublicModuleMedia(ctx,req,approved,bundled)
	d.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.adapter_selection",Source:sourceHongguo,Message:fmt.Sprintf("origin=bundled_adapter %s result=%s elapsedMs=%d",hongguoModuleFingerprint(bundled),hongguoStageResult(err),time.Since(start).Milliseconds())})
	return media,version,err
}

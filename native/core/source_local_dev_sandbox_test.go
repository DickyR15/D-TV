package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This sandbox is compiled only by go test. It has no runtime application
// registration path and never accepts a user-supplied URL, key or script file.
// Both the plugin bytes and the expected media originate in this test.
type localDevSandboxFixture struct {
	script string
	digest [32]byte
	address string
	key []byte
}

func (f localDevSandboxFixture) resolve(ctx context.Context, script string) (providerMedia,error) {
	if os.Getenv("DTV_LOCAL_DEV_SANDBOX")!="1" {
		return providerMedia{},errors.New("local test sandbox disabled")
	}
	if sha256.Sum256([]byte(script))!=f.digest || script!=f.script {
		return providerMedia{},errors.New("fixture digest mismatch")
	}
	raw,err:=callReviewedCatPaw(ctx,script,"play",[]any{"fixture",f.address,[]any{}},nil)
	if err!=nil{return providerMedia{},err}
	// Treat the result as a selection of the already-known fixture, not
	// as permission to acquire another media URL or decryption key.
	var result struct {
		Parse *int `json:"parse"`
		URL string `json:"url"`
		Header map[string]string `json:"header"`
		Key string `json:"decryptionKey"`
	}
	dec:=json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err:=dec.Decode(&result);err!=nil || result.Parse==nil || *result.Parse!=0 ||
		result.URL!=f.address || len(result.Header)!=1 || result.Header["User-Agent"]!=userAgent ||
		len(f.key)!=16 || result.Key!=hex.EncodeToString(f.key) {
		return providerMedia{},errors.New("fixture playback contract rejected")
	}
	return providerMedia{URL:f.address,StandardHTTP:true,CENCKey:append([]byte(nil),f.key...),Quality:120},nil
}

func newLocalDevSandboxFixture(address string,key []byte) localDevSandboxFixture {
	result:=map[string]any{"parse":0,"url":address,"header":map[string]string{"User-Agent":userAgent},"decryptionKey":hex.EncodeToString(key)}
	data,_:=json.Marshal(result)
	script:="const spider={play:async()=>("+string(data)+")};"
	return localDevSandboxFixture{script:script,digest:sha256.Sum256([]byte(script)),address:address,key:key}
}

func TestLocalDevSandboxGate(t *testing.T) {
	f:=newLocalDevSandboxFixture("https://fixture.example.test/generated.mp4",make([]byte,16))
	ctx:=context.Background()
	for _,value:=range []string{"","0","true"} {
		t.Setenv("DTV_LOCAL_DEV_SANDBOX",value)
		if _,err:=f.resolve(ctx,f.script);err==nil{t.Fatal("disabled sandbox accepted")}
	}
	t.Setenv("DTV_LOCAL_DEV_SANDBOX","1")
	if _,err:=f.resolve(ctx,f.script+" ");err==nil{t.Fatal("modified fixture accepted")}
	media,err:=f.resolve(ctx,f.script)
	if err!=nil||media.URL!=f.address||!bytes.Equal(media.CENCKey,f.key){t.Fatal("fixture mapping failed",err)}
	for _,modified:=range []string{
		strings.Replace(f.script,f.address,"https://other.example.test/other.mp4",1),
		strings.Replace(f.script,hex.EncodeToString(f.key),strings.Repeat("a",32),1),
		strings.Replace(f.script,`"parse":0`,`"parse":1`,1),
		strings.Replace(f.script,`"User-Agent":`,`"Referer":`,1),
	} {
		// Even a changed script with a matching digest cannot select
		// another fixture or transport field.
		bad:=f
		bad.script=modified
		bad.digest=sha256.Sum256([]byte(modified))
		if _,err:=bad.resolve(ctx,modified);err==nil{t.Fatal("unapproved playback result accepted")}
	}
}

func TestLocalDevSandboxGeneratedMedia(t *testing.T) {
	if os.Getenv("DTV_LOCAL_DEV_SANDBOX")!="1"{t.Skip("explicit local media sandbox not enabled")}
	for _,tool:=range []string{"ffmpeg","mpv"} {
		if _,err:=exec.LookPath(tool);err!=nil{t.Fatalf("sandbox tool missing: %s",tool)}
	}
	key,kid:=make([]byte,16),make([]byte,16)
	if _,err:=rand.Read(key);err!=nil{t.Fatal(err)}
	if _,err:=rand.Read(kid);err!=nil{t.Fatal(err)}
	dir:=t.TempDir()
	file:=filepath.Join(dir,"generated.mp4")
	ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second)
	defer cancel()
	// Produce the entire one-second test clip locally with a fresh
	// test-only key. No external assets or keys can enter this test.
	cmd:=exec.CommandContext(ctx,"ffmpeg","-hide_banner","-loglevel","error","-y","-f","lavfi","-i","testsrc2=size=160x120:rate=25","-t","1","-c:v","mpeg4","-pix_fmt","yuv420p","-encryption_scheme","cenc-aes-ctr","-encryption_key",hex.EncodeToString(key),"-encryption_kid",hex.EncodeToString(kid),file)
	if err:=cmd.Run();err!=nil{t.Fatal("generated encrypted fixture creation failed",err)}
	body,err:=os.ReadFile(file)
	if err!=nil||len(body)==0{t.Fatal("generated fixture unavailable",err)}
	server:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/generated.mp4" {http.NotFound(w,r);return}
		w.Header().Set("Content-Type","video/mp4")
		http.ServeContent(w,r,"generated.mp4",time.Time{},bytes.NewReader(body))
	}))
	defer server.Close()
	f:=newLocalDevSandboxFixture(server.URL+"/generated.mp4",key)
	media,err:=f.resolve(ctx,f.script)
	if err!=nil{t.Fatal(err)}
	engine,err:=newNativeEngine(t.TempDir())
	if err!=nil{t.Fatal(err)}
	engine.downloader.client=server.Client()
	engine.downloader.streamClient=server.Client()
	plan,err:=engine.nativeOpenPlayback(ctx,nativeInitialPlaybackChoice(media,0,Task{}))
	if err!=nil{t.Fatal(err)}
	defer engine.stream.server.Close()
	defer engine.nativeReleasePlayback(plan.Session)
	if !strings.HasPrefix(plan.URL,"http://127.0.0.1:")||plan.Key!=hex.EncodeToString(key)||
		plan.Headers["User-Agent"]!=userAgent||plan.Headers["Referer"]!="" {
		t.Fatal("generated media plan mismatch")
	}
	encoded,err:=json.Marshal(plan)
	if err!=nil{t.Fatal(err)}
	var wire struct {
		URL string `json:"url"`
		Headers map[string]string `json:"headers"`
		Key string `json:"decryptionKey"`
	}
	if json.Unmarshal(encoded,&wire)!=nil||wire.URL!=plan.URL||wire.Key!=plan.Key||wire.Headers["User-Agent"]!=userAgent{
		t.Fatal("native playback wire format mismatch")
	}
	frames:=filepath.Join(dir,"frames")
	if err:=os.Mkdir(frames,0700);err!=nil{t.Fatal(err)}
	// Headless MPV uses only the generated loopback fixture and its
	// fresh native test key. Do not include arguments or key in logs.
	cmd=exec.CommandContext(ctx,"mpv","--no-config","--vo=image","--vo-image-format=png","--vo-image-outdir="+frames,"--no-audio","--untimed","--msg-level=all=error","--demuxer-lavf-o=decryption_key="+wire.Key,wire.URL)
	if err:=cmd.Run();err!=nil{t.Fatal("generated fixture MPV decode failed",err)}
	files,err:=filepath.Glob(filepath.Join(frames,"*.png"))
	if err!=nil||len(files)!=25{t.Fatalf("expected 25 decoded frames, got %d",len(files))}
	for _,name:=range files{
		fd,err:=os.Open(name)
		if err!=nil{t.Fatal(err)}
		img,err:=png.Decode(fd)
		fd.Close()
		if err!=nil||img.Bounds().Dx()!=160||img.Bounds().Dy()!=120{t.Fatal("invalid generated frame",err)}
	}
	t.Log("DTV_LOCAL_SANDBOX_GENERATED_MEDIA: 25 decoded frames, 160x120, 1s")
}

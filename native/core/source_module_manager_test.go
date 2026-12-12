package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"testing"
	"time"
)

func TestHongguoBundledModuleManagerActivation(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	script := func(quality int) string {
		return fmt.Sprintf(`let calls=0; function resolveMedia(seriesId,videoId) {
			return JSON.stringify({version:1,seriesId,videoId,durationSeconds:++calls,
			streams:[{url:"https://example.test/full.mp4",quality:%d}]});
		}`, quality)
	}
	v1, v2 := script(480), script(1080)
	broken := "function resolveMedia() { throw Error('fixture'); }"
	manifest := func(version int, script string) ([]byte,string) {
		body := []byte(fmt.Sprintf(`{"schema":1,"source":"hongguo","version":%d,"sha256":"%x"}`,version,sha256.Sum256([]byte(script))))
		return body,base64.StdEncoding.EncodeToString(ed25519.Sign(priv,body))
	}
	initial,err := newHongguoJSModuleBackend(v1)
	if err != nil { t.Fatal(err) }
	m,err := newHongguoBundledModuleManager(pub,map[int]string{1:v1,2:v2,3:broken},1,initial)
	if err != nil { t.Fatal(err) }
	ctx := context.Background()
	req := hongguoPlaybackRequest{seriesID:"1",videoID:"2"}
	check := func(version,quality int, duration time.Duration) {
		t.Helper()
		media,err := m.resolve(ctx,req)
		if err != nil || m.activeVersion()!=version || media.Quality!=quality || media.Duration!=duration {
			t.Fatalf("version=%d quality=%d duration=%v err=%v",m.activeVersion(),media.Quality,media.Duration,err)
		}
	}
	check(1,480,time.Second)
	body,sig := manifest(2,v2)
	if err := m.activate(ctx,2,body,"invalid",req); err==nil { t.Fatal("bad signature accepted") }
	check(1,480,2*time.Second)
	if err := m.activate(ctx,2,body,sig,req); err!=nil { t.Fatal(err) }
	check(2,1080,time.Second)
	body,sig=manifest(3,broken)
	if err := m.activate(ctx,3,body,sig,req); err==nil { t.Fatal("broken candidate accepted") }
	check(2,1080,2*time.Second)
	body,sig=manifest(1,v1)
	if err := m.activate(ctx,1,body,sig,req); err==nil { t.Fatal("rollback attack accepted") }
	check(2,1080,3*time.Second)
}

package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type privateSourceTestTransport func(*http.Request)(*http.Response,error)
func(f privateSourceTestTransport)RoundTrip(r *http.Request)(*http.Response,error){return f(r)}

func TestPrivatePinnedSourceCache(t *testing.T){
	const fixture="module.exports={home:()=>({class:[]})}"
	sum:=sha256.Sum256([]byte(fixture))
	digest:=hex.EncodeToString(sum[:])
	root:=t.TempDir()
	path:=filepath.Join(root,"private-source-cache","hongguo",digest+".js")
	status:=200
	payload:=fixture
	calls:=0
	client:=&http.Client{Transport:privateSourceTestTransport(func(r *http.Request)(*http.Response,error){
		calls++
		if r.URL.String()!=privateHongguoSourceURL||r.Header.Get("Authorization")!="Bearer fixture-token"||
			r.Header.Get("Accept")!="application/vnd.github.raw+json"{
			t.Fatal("request contract mismatch")
		}
		return &http.Response{StatusCode:status,Header:http.Header{"Location":{"https://other.example/"}},Body:io.NopCloser(strings.NewReader(payload))},nil
	})}
	if err:=updatePrivatePinnedSource(context.Background(),client,"fixture-token",root,digest);err!=nil{t.Fatal(err)}
	if !validPrivateSourceCache(path,digest){t.Fatal("verified bytes not cached")}
	for _,tc:=range []struct{status int;payload string}{
		{302,fixture},{401,fixture},{404,fixture},{200,"tampered"},{200,strings.Repeat("x",privateHongguoSourceLimit+1)},
	}{
		status,payload=tc.status,tc.payload
		if err:=updatePrivatePinnedSource(context.Background(),client,"fixture-token",root,digest);err==nil{t.Fatal("invalid update accepted")}
		if !validPrivateSourceCache(path,digest){t.Fatal("valid cache overwritten")}
	}
	if calls!=6{t.Fatal("unexpected transport request count",calls)}
	if _,err:=fetchPrivatePinnedSource(context.Background(),client,"",digest);err==nil{t.Fatal("missing token accepted")}
	if calls!=6{t.Fatal("missing token reached transport")}
	if err:=os.WriteFile(path,[]byte("changed"),0600);err!=nil{t.Fatal(err)}
	if validPrivateSourceCache(path,digest){t.Fatal("tampered cache accepted")}
}

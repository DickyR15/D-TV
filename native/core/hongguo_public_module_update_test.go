package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
)

func TestHongguoOnlineModulePackageRejectsTamperingAndRollback(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil{t.Fatal(err)}
	script:=hongguoPublicModuleV2
	manifest:=fmt.Sprintf(`{"schema":1,"source":"hongguo","version":3,"sha256":"%x"}`,sha256.Sum256([]byte(script)))
	p:=hongguoSignedPublicPackage{Manifest:manifest,Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,[]byte(manifest))),Script:script}
	body,_:=json.Marshal(p)
	got,err:=decodeHongguoSignedPublicPackage(body,pub,3)
	if err!=nil||got.version!=3{t.Fatalf("signed package rejected: %v",err)}
	if _,err:=decodeHongguoSignedPublicPackage(body,pub,4);err==nil{t.Fatal("rollback accepted")}
	p.Script+="\n"
	body,_=json.Marshal(p)
	if _,err:=decodeHongguoSignedPublicPackage(body,pub,3);err==nil{t.Fatal("tampered script accepted")}
}

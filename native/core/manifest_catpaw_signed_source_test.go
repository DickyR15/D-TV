package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

func TestOriginalHongguoCatPawSignedSource(t *testing.T) {
	path := os.Getenv("DTV_HONGGUO_CATPAW_REVIEW_FILE")
	if path == "" {
		t.Skip("owner source file not configured")
	}
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("owner source unavailable")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	release := hongguoCatPawSourceRelease{Schema:1,ID:sourceHongguo,Kind:"catpaw-source-review",Version:"1.1.0-dev.23",ScriptSHA256:hongguoCatPawReviewDigest}
	raw, _ := json.Marshal(release)
	pkg := hongguoCatPawSourceEnvelope{Release:string(raw),Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw)),Script:string(script)}
	body, _ := json.Marshal(pkg)
	rows, err := verifyHongguoCatPawSourceEnvelope(context.Background(),body,pub)
	if err != nil || len(rows) != 3 {
		t.Fatal("signed original source review failed",err)
	}
	if _, err := decodeHongguoManifestCloud(body,pub); err == nil {
		t.Fatal("source review package accepted as active playback module")
	}
	pkg.Script += "\n"
	body,_ = json.Marshal(pkg)
	if _,err:=verifyHongguoCatPawSourceEnvelope(context.Background(),body,pub);err==nil {
		t.Fatal("modified original accepted")
	}
	t.Log("signed original single-file review verified; active playback registry rejects review envelope")
}

func TestCatPawSignedSourceRejectsInvalidPackages(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	release:=hongguoCatPawSourceRelease{Schema:1,ID:sourceHongguo,Kind:"catpaw-source-review",Version:"1.1.0-dev.23",ScriptSHA256:hongguoCatPawReviewDigest}
	raw,_:=json.Marshal(release)
	pkg:=hongguoCatPawSourceEnvelope{Release:string(raw),Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw)),Script:"module.exports={}"}
	body,_:=json.Marshal(pkg)
	for _,bad:=range [][]byte{nil,[]byte("{}"),body,append(append([]byte(nil),body...),[]byte("{}")...)} {
		if _,err:=verifyHongguoCatPawSourceEnvelope(context.Background(),bad,pub);err==nil {
			t.Fatal("invalid source review envelope accepted")
		}
	}
}

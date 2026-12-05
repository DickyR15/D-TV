package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func installedExternalFixture(t *testing.T)(string,string,string){
	t.Helper()
	root:=t.TempDir()
	body:=`module.exports.home=()=>({class:[]})`
	sum:=sha256.Sum256([]byte(body))
	digest:=hex.EncodeToString(sum[:])
	dir:=filepath.Join(root,"D TV","modules","external")
	if err:=os.MkdirAll(dir,0700);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(dir,digest+".js"),[]byte(body),0600);err!=nil{t.Fatal(err)}
	return root,digest,body
}

func TestExternalModuleReviewVerifiesInstalledBytes(t *testing.T){
	root,digest,body:=installedExternalFixture(t)
	review:=externalModuleReview{digest:digest,requested:[]string{"network","media","playback"}}
	got,err:=readVerifiedExternalModule(root,review)
	if err!=nil||got!=body{t.Fatal("verified snapshot unavailable",err)}
	path:=filepath.Join(root,"D TV","modules","external",digest+".js")
	if err:=os.WriteFile(path,[]byte(body+" "),0600);err!=nil{t.Fatal(err)}
	if _,err:=readVerifiedExternalModule(root,review);err==nil{t.Fatal("changed bytes accepted")}
	// No fallback to executing an altered or unverified script.
	if err:=os.Remove(path);err!=nil{t.Fatal(err)}
	if _,err:=readVerifiedExternalModule(root,review);err==nil{t.Fatal("missing module accepted")}
}

func TestExternalModuleReviewRejectsMalformedRequests(t *testing.T){
	root,digest,_:=installedExternalFixture(t)
	for _,review:=range []externalModuleReview{
		{digest:"../outside"},
		{digest:strings.ToUpper(digest)},
		{digest:strings.Repeat("g",64)},
		{digest:strings.Repeat("0",64)},
		{digest:digest,requested:[]string{"unknown"}},
		{digest:digest,requested:[]string{"network","network"}},
	}{
		if _,err:=readVerifiedExternalModule(root,review);err==nil{t.Fatal("invalid review accepted")}
	}
}

func TestExternalModuleReviewCannotGrantNetworkOrPlayback(t *testing.T){
	root,digest,_:=installedExternalFixture(t)
	engine:=&nativeEngine{directory:root}
	for _,input:=range []nativeInput{
		{CustomMethod:"play",CustomRequestedCapabilities:[]string{"media","playback"}},
		{CustomMethod:"player"},
		{CustomMethod:"home",CustomHost:"example.test",CustomRequestedCapabilities:[]string{"network"}},
		{CustomMethod:"home",CustomScript:"module.exports={}"},
		{CustomMethod:"detail",CustomHTTP:"{}"},
		{CustomMethod:"search",CustomPublicPages:map[string]string{"x":"y"}},
	}{
		// Even valid installed bytes and every requested capability cannot
		// turn an offline preview into network or playback authorization.
		input.CustomModuleDigest=digest
		input.CustomRequestedCapabilities=[]string{"network","media","playback"}
		if _,err:=engine.previewVerifiedExternalModule(context.Background(),input);err==nil{
			t.Fatal("non-preview capability accepted")
		}
	}
}

func TestExternalModuleReviewScopeIsNotRuntimeGrant(t *testing.T){
	root,digest,body:=installedExternalFixture(t)
	valid:=externalModuleReview{digest:digest,requested:[]string{"network","media","playback"},
		confirmed:true,requestedDomains:[]string{"example.com"},mediaAuthConfirmed:true}
	if got,err:=readVerifiedExternalModule(root,valid);err!=nil||got!=body{t.Fatal("valid review scope rejected",err)}
	for _,domains:=range [][]string{nil,{"localhost"},{"127.0.0.1"},{"https://example.com"},{"*.example.com"},{"service.internal"},{"example.com","example.com"}}{
		bad:=valid;bad.requestedDomains=domains
		if _,err:=readVerifiedExternalModule(root,bad);err==nil{t.Fatal("invalid review scope accepted")}
	}
	bad:=valid;bad.mediaAuthConfirmed=false
	if _,err:=readVerifiedExternalModule(root,bad);err==nil{t.Fatal("missing attestation accepted")}
	bad=valid;bad.confirmed=false
	if _,err:=readVerifiedExternalModule(root,bad);err==nil{t.Fatal("unconfirmed scope accepted")}
	engine:=&nativeEngine{directory:root}
	input:=nativeInput{CustomModuleDigest:digest,CustomRequestedCapabilities:valid.requested,
		CustomReviewConfirmed:true,CustomRequestedDomains:valid.requestedDomains,CustomMediaAuthConfirmed:true,
		CustomMethod:"play"}
	if _,err:=engine.previewVerifiedExternalModule(context.Background(),input);err==nil{t.Fatal("self-attestation granted playback")}
	input.CustomMethod="home";input.CustomHost="example.com"
	if _,err:=engine.previewVerifiedExternalModule(context.Background(),input);err==nil{t.Fatal("self-attestation granted network")}
}

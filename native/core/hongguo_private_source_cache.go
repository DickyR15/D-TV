package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An optional owner-authorized GitHub read, pinned to exact reviewed bytes.
// This cache is deliberately not a playback registry, import or discovery path.
const privateHongguoSourceRevision = "daf080dddac0ed41fb1090d05d342a5d37a09ee8"
const privateHongguoSourceURL = "https://api.github.com/repos/DickyR15/hongguo-private/contents/hongguo/hongguo.js?ref="+privateHongguoSourceRevision
const privateHongguoSourceLimit = 512 << 10

func privateHongguoSourcePath(root string)string{
	return filepath.Join(root,"private-source-cache","hongguo",hongguoCatPawReviewDigest+".js")
}

func verifyPrivateSourceBytes(body []byte,digest string)bool{
	if len(body)==0||len(body)>privateHongguoSourceLimit{return false}
	sum:=sha256.Sum256(body)
	return hex.EncodeToString(sum[:])==digest
}

func fetchPrivatePinnedSource(ctx context.Context,client *http.Client,token,digest string)([]byte,error){
	if client==nil||token==""||len(token)>1024||strings.IndexFunc(token,func(r rune)bool{return r<=32||r>=127})>=0{
		return nil,catPawReviewFailure("invalid_credentials",0)
	}
	req,err:=http.NewRequestWithContext(ctx,http.MethodGet,privateHongguoSourceURL,nil)
	if err!=nil{return nil,catPawReviewFailure("invalid_request",0)}
	req.Header.Set("Accept","application/vnd.github.raw+json")
	req.Header.Set("Authorization","Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version","2022-11-28")
	req.Header.Set("User-Agent","D-TV-Private-Source-Cache/1")
	safe:=*client
	safe.Jar=nil
	safe.CheckRedirect=func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}
	resp,err:=safe.Do(req)
	if err!=nil{
		if ctx.Err()!=nil{return nil,ctx.Err()}
		return nil,catPawReviewFailure("network_failed",0)
	}
	defer resp.Body.Close()
	if resp.StatusCode!=http.StatusOK{return nil,catPawReviewFailure("http_rejected",resp.StatusCode)}
	body,err:=io.ReadAll(io.LimitReader(resp.Body,privateHongguoSourceLimit+1))
	if err!=nil{return nil,catPawReviewFailure("response_read_failed",0)}
	if !verifyPrivateSourceBytes(body,digest){return nil,catPawReviewFailure("sha256_mismatch",0)}
	return body,nil
}

func validPrivateSourceCache(path,digest string)bool{
	info,err:=os.Lstat(path)
	if err!=nil||!info.Mode().IsRegular()||info.Size()>privateHongguoSourceLimit{return false}
	f,err:=os.Open(path)
	if err!=nil{return false}
	defer f.Close()
	body,err:=io.ReadAll(io.LimitReader(f,privateHongguoSourceLimit+1))
	return err==nil&&verifyPrivateSourceBytes(body,digest)
}

func updatePrivatePinnedSource(ctx context.Context,client *http.Client,token,root,digest string)error{
	if !filepath.IsAbs(root)||len(digest)!=64{return errors.New("invalid private cache configuration")}
	if _,err:=hex.DecodeString(digest);err!=nil{return errors.New("invalid private cache digest")}
	body,err:=fetchPrivatePinnedSource(ctx,client,token,digest)
	if err!=nil{return err}
	if err=ctx.Err();err!=nil{return err}
	dir:=filepath.Join(root,"private-source-cache","hongguo")
	if err=os.MkdirAll(dir,0700);err!=nil{return catPawReviewFailure("cache_directory_failed",0)}
	// The verified source stays separate from executable modules.
	if err=writeNativeCacheFile(filepath.Join(dir,digest+".js"),body);err!=nil{return catPawReviewFailure("cache_write_failed",0)}
	return nil
}

func(engine *nativeEngine) checkPrivateHongguoSourceCache(parent context.Context){
	if engine.downloader==nil{return}
	log:=func(message string){
		engine.downloader.recordDiagnostic(diagnosticEvent{Level:"info",Event:"hongguo.private_source_cache",Source:sourceHongguo,Message:message+" active=false"})
	}
	path:=privateHongguoSourcePath(engine.directory)
	if validPrivateSourceCache(path,hongguoCatPawReviewDigest){
		log("status=cache_verified version=1.1.0-dev.23 sha256="+hongguoCatPawReviewDigest)
		return
	}
	// No embedded token or credential file. Only the local operator may
	// supply an explicitly scoped read-only token through the app environment.
	token:=os.Getenv("DTV_PRIVATE_MODULE_TOKEN")
	if token==""{log("status=credentials_not_configured");return}
	ctx,cancel:=context.WithTimeout(parent,5*time.Second)
	defer cancel()
	client:=&http.Client{Timeout:5*time.Second}
	if err:=updatePrivatePinnedSource(ctx,client,token,engine.directory,hongguoCatPawReviewDigest);err!=nil{
		log("status=download_failed reason="+catPawReviewFailureCode(err));return
	}
	log("status=downloaded version=1.1.0-dev.23 sha256="+hongguoCatPawReviewDigest)
}

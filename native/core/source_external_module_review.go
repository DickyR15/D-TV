package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"duanjuapp/native/jsworker"
)

// The digest binds the exact installed bytes. Review requests sent through
// FFI are untrusted metadata, never native network or media grants.
type externalModuleReview struct {
	digest string
	requested []string
	confirmed bool
	requestedDomains []string
	mediaAuthConfirmed bool
}

var externalReviewDomainPattern=regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func (r externalModuleReview) validateScope()error{
	if !r.confirmed {
		if len(r.requestedDomains)!=0||r.mediaAuthConfirmed{return errors.New("未確認的模組權限範圍無效")}
		return nil
	}
	if !r.mediaAuthConfirmed||len(r.requested)==0||len(r.requestedDomains)==0||len(r.requestedDomains)>16{
		return errors.New("外部模組審查資料不完整")
	}
	seen:=map[string]bool{}
	for _,domain:=range r.requestedDomains{
		if len(domain)>253||!externalReviewDomainPattern.MatchString(domain)||seen[domain]{
			return errors.New("外部模組網域格式無效")
		}
		for _,suffix:=range []string{".localhost",".local",".internal",".home.arpa",".onion"}{
			if strings.HasSuffix(domain,suffix){return errors.New("外部模組網域格式無效")}
		}
		seen[domain]=true
	}
	return nil
}

func (r externalModuleReview) validate() error {
	if len(r.digest)!=64 || strings.ToLower(r.digest)!=r.digest {
		return errors.New("外部模組識別無效")
	}
	if _,err:=hex.DecodeString(r.digest);err!=nil {
		return errors.New("外部模組識別無效")
	}
	if len(r.requested)>3 {return errors.New("外部模組權限申請無效")}
	seen:=map[string]bool{}
	for _,capability:=range r.requested {
		switch capability {
		case "network","media","playback":
		default:return errors.New("未知外部模組權限")
		}
		if seen[capability] {return errors.New("重複外部模組權限")}
		seen[capability]=true
	}
	return r.validateScope()
}

func readVerifiedExternalModule(root string, review externalModuleReview) (string,error) {
	if err:=review.validate();err!=nil{return "",err}
	if !filepath.IsAbs(root){return "",errors.New("外部模組資料目錄無效")}
	// Derive the only permitted path from the host's data directory.
	// Never take an arbitrary filesystem path from a plugin or FFI input.
	root,err:=filepath.EvalSymlinks(root)
	if err!=nil{return "",errors.New("外部模組資料目錄無效")}
	dir:=root
	for _,part:=range []string{"D TV","modules","external"} {
		dir=filepath.Join(dir,part)
		info,err:=os.Lstat(dir)
		if err!=nil||!info.IsDir()||info.Mode()&os.ModeSymlink!=0 {
			return "",errors.New("外部模組目錄無效")
		}
	}
	path:=filepath.Join(dir,review.digest+".js")
	info,err:=os.Lstat(path)
	if err!=nil||!info.Mode().IsRegular()||info.Size()<1||info.Size()>jsworker.ScriptLimit {
		return "",errors.New("外部模組檔案無效")
	}
	file,err:=os.Open(path)
	if err!=nil{return "",errors.New("外部模組讀取失敗")}
	defer file.Close()
	opened,err:=file.Stat()
	if err!=nil||!opened.Mode().IsRegular()||!os.SameFile(info,opened){
		return "",errors.New("外部模組檔案已變更")
	}
	body,err:=io.ReadAll(io.LimitReader(file,jsworker.ScriptLimit+1))
	if err!=nil||len(body)==0||len(body)>jsworker.ScriptLimit||!utf8.Valid(body)||bytes.IndexByte(body,0)>=0 {
		return "",errors.New("外部模組內容無效")
	}
	sum:=sha256.Sum256(body)
	if hex.EncodeToString(sum[:])!=review.digest {
		return "",errors.New("外部模組 SHA-256 不符，已拒絕執行")
	}
	// Execute this same verified byte snapshot, never reopen the path.
	return string(body),nil
}

func (engine *nativeEngine) previewVerifiedExternalModule(ctx context.Context,input nativeInput)(map[string]any,error){
	switch input.CustomMethod {
	case "home","homeVod","category","search","detail":
	default:return nil,errors.New("僅支援離線外部模組預覽")
	}
	if input.CustomScript!=""||input.CustomHost!=""||input.CustomHTTP!=""||len(input.CustomPublicPages)!=0 {
		return nil,errors.New("外部模組預覽不接受額外執行能力")
	}
	if err:=ctx.Err();err!=nil{return nil,err}
	review:=externalModuleReview{digest:input.CustomModuleDigest,requested:input.CustomRequestedCapabilities,
		confirmed:input.CustomReviewConfirmed,requestedDomains:input.CustomRequestedDomains,
		mediaAuthConfirmed:input.CustomMediaAuthConfirmed}
	script,err:=readVerifiedExternalModule(engine.directory,review)
	if err!=nil{return nil,err}
	reply,err:=invokeCustomSourceWorker(ctx,script,input.CustomMethod,input.CustomArgs,"",nil)
	if err!=nil{return nil,err}
	reply["digest"]=review.digest
	reply["capabilityStatus"]="review_only"
	reply["grantedCapabilities"]=[]string{}
	return reply,nil
}

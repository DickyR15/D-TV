package core

import (
	"context"
	"testing"
)

func TestHanxiaoquanBundledMetadataModule(t *testing.T) {
	fields := map[string]string{"剧情":"故事","简介":"備援","更新":"更新至第2集","状态":"連載"}
	got,err := hanxiaoquanModuleMetadata(context.Background(),fields,hanxiaoquanMetadataModuleV1)
	if err != nil || got.Description != "故事" || got.Remark != "更新至第2集" { t.Fatalf("metadata=%+v err=%v",got,err) }
	delete(fields,"剧情")
	delete(fields,"更新")
	got,err=hanxiaoquanModuleMetadata(context.Background(),fields,hanxiaoquanMetadataModuleV1)
	if err != nil || got.Description!="備援" || got.Remark!="連載" { t.Fatalf("fallback metadata=%+v err=%v",got,err) }
	for _, script := range []string{
		"function transform(){return JSON.stringify({description:'unknown',remark:'連載'})}",
		"function transform(){return JSON.stringify({description:'',remark:''})}",
		"function transform(){return new Promise(function(){})}",
	} {
		if _,err:=hanxiaoquanModuleMetadata(context.Background(),fields,script);err==nil { t.Fatal("bad metadata accepted") }
	}
}

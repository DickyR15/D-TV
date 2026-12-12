package core

import (
	"context"
	"testing"
)

func TestAdditionalBundledMetadataModules(t *testing.T) {
	for _,tc:=range []struct{script,sep,want string}{
		{ikanbotMetadataModuleV1," · ","2026 · 劇情"},
		{chaoliuMetadataModuleV1,"\n","2026\n劇情"},
	} {
		got,err:=sourceMetadataText(context.Background(),tc.script,[]string{"2026","","劇情","2026"},tc.sep)
		if err!=nil||got!=tc.want{t.Fatalf("metadata=%q err=%v",got,err)}
	}
	for _,script:=range []string{
		"function transform(){return JSON.stringify(['other'])}",
		"function transform(){return JSON.stringify([])}",
		"function transform(){return new Promise(function(){})}",
	} {
		if _,err:=sourceMetadataText(context.Background(),script,[]string{"original"}," ");err==nil{t.Fatal("invalid metadata accepted")}
	}
}

func TestIkanbotExtendedQualityRecognition(t *testing.T) {
	for label,want:=range map[string]int{"线路 4K":2160,"线路 360P":360,"1080p":1080,"4320p":4320,"12310801":0,"unknown":0}{
		if got:=ikanbotQuality(label);got!=want{t.Errorf("quality %q=%d want %d",label,got,want)}
	}
	if !ikanbotQualityOnlyLabel("360P")||!ikanbotQualityOnlyLabel("4320P"){t.Fatal("quality labels misclassified as episodes")}
}

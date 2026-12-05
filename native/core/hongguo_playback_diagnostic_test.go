package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestHongguoModuleDiagnosticFingerprint(t *testing.T){
	if got:=hongguoModuleFingerprint("abc");got!="sha256=ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad scriptBytes=3"{t.Fatal(got)}
	if hongguoModuleFingerprint("")!="sha256=none scriptBytes=0"{t.Fatal("missing module misidentified")}
	if hongguoModuleFingerprint("abc")==hongguoModuleFingerprint("abc "){t.Fatal("changed module misidentified")}
}

func TestHongguoStageDiagnosticRedactsErrors(t *testing.T){
	for _,tc:=range []struct{err error;want string}{
		{nil,"ok"},{fmt.Errorf("wrapped: %w",context.Canceled),"canceled"},
		{context.DeadlineExceeded,"timeout"},{errors.New("https://example.test/?token=secret"),"failed"},
	}{
		got:=hongguoStageResult(tc.err)
		if got!=tc.want||strings.Contains(got,"secret"){t.Fatal("unsafe diagnostic status")}
	}
}

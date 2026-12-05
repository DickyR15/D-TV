package core

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
)

// A fingerprint identifies the exact script bytes, not its authorization.
func hongguoModuleFingerprint(script string) string {
	if script=="" {return "sha256=none scriptBytes=0"}
	sum:=sha256.Sum256([]byte(script))
	return fmt.Sprintf("sha256=%x scriptBytes=%d",sum,len(script))
}

// Do not log provider error bodies, URLs, credentials or session tokens.
func hongguoStageResult(err error)string{
	switch {
	case err==nil:return "ok"
	case errors.Is(err,context.Canceled):return "canceled"
	case errors.Is(err,context.DeadlineExceeded):return "timeout"
	default:return "failed"
	}
}

func(d *Downloader) recordHongguoPlaybackStage(stage string,err error,elapsed time.Duration){
	level:="info"
	if err!=nil{level="warn"}
	d.recordDiagnostic(diagnosticEvent{Level:level,Event:"hongguo.playback_stage",Source:sourceHongguo,Message:fmt.Sprintf("stage=%s result=%s elapsedMs=%d",stage,hongguoStageResult(err),elapsed.Milliseconds())})
}

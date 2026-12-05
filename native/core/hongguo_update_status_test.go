package core

import "testing"

func TestHongguoUpdateStatusSeparatesTransportFromActivation(t *testing.T){
 var s hongguoUpdateStatus
 if got:=s.snapshot();got["probe"]!="not_checked"||got["active"]!=false{t.Fatal(got)}
 s.configure("checking",2,1)
 s.setProbe("verified")
 s.setReview("unavailable_or_rejected","http_rejected http_status=404")
 got:=s.snapshot()
 if got["probe"]!="verified"||got["review"]!="unavailable_or_rejected"||got["active"]!=false||got["legacyRemoved"]!=2||got["legacyCleanupFailed"]!=1||got["playbackMode"]!="review_only"||got["playbackReason"]!="no_active_playback_module"{t.Fatal(got)}
 s.setReview("review_cache_verified","http_rejected http_status=404")
 if got:=s.snapshot();got["active"]!=false||got["review"]!="review_cache_verified"{t.Fatal(got)}
}

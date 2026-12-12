package core

import "sync"

// Read-only startup diagnostics. A signed transport probe or review result
// is not proof of authorization or an active playback module.
type hongguoUpdateStatus struct {
 mu sync.Mutex
 configuration, probe, review, reason string
 removed, failed int
}
func (s *hongguoUpdateStatus) configure(state string,removed,failed int){
 s.mu.Lock();defer s.mu.Unlock()
 s.configuration=state;s.removed=removed;s.failed=failed
 if state=="checking"{s.probe="checking";s.review="checking"}
}
func (s *hongguoUpdateStatus) setProbe(state string){
 s.mu.Lock();defer s.mu.Unlock()
 s.probe=state
}
func (s *hongguoUpdateStatus) setReview(state,reason string){
 s.mu.Lock();defer s.mu.Unlock()
 s.review=state;s.reason=reason
}
func (s *hongguoUpdateStatus) snapshot()map[string]any{
 s.mu.Lock();defer s.mu.Unlock()
 value:=func(v string)string{if v==""{return "not_checked"};return v}
 return map[string]any{
 "configuration":value(s.configuration),
 "probe":value(s.probe),"review":value(s.review),"reason":s.reason,
 "legacyRemoved":s.removed,"legacyCleanupFailed":s.failed,
 "active":false,"legacyRetired":true,
 "playbackMode":"review_only","playbackReason":"no_active_playback_module",
 }
}

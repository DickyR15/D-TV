package core

import (
	"context"
	"fmt"
	"testing"
)

// Chen 2026-12-26: switching sources failed with
// 正在處理的請求較多 until restart once the session registry
// filled past 128 entries. Completed registrations must evict,
// never reject a new session.
func TestBeginReadRegistryEvictsCompleted(t *testing.T) {
	engine := &nativeEngine{}
	for i := 0; i < 200; i++ {
		_, finish, err := engine.beginRead(context.Background(), nativeInput{
			Session: fmt.Sprintf("catalog-src%d", i), Sequence: int64(i + 1),
		})
		if err != nil {
			t.Fatalf("session %d rejected: %v", i, err)
		}
		finish()
		finish() // idempotent: must not drive readCount negative
	}
	if engine.readCount != 0 {
		t.Fatalf("readCount=%d want 0", engine.readCount)
	}
	if len(engine.reads) > 128 {
		t.Fatalf("registry=%d want <=128", len(engine.reads))
	}
}

func TestBeginReadConcurrencyCapStillApplies(t *testing.T) {
	engine := &nativeEngine{}
	finishes := []func(){}
	for i := 0; i < 16; i++ {
		_, finish, err := engine.beginRead(context.Background(), nativeInput{
			Session: fmt.Sprintf("s%d", i), Sequence: 1,
		})
		if err != nil {
			t.Fatalf("session %d: %v", i, err)
		}
		finishes = append(finishes, finish)
	}
	if _, _, err := engine.beginRead(context.Background(), nativeInput{
		Session: "overflow", Sequence: 1,
	}); err == nil {
		t.Fatal("17th concurrent read must be rejected")
	}
	for _, finish := range finishes {
		finish()
	}
	if _, finish, err := engine.beginRead(context.Background(), nativeInput{
		Session: "overflow", Sequence: 2,
	}); err != nil {
		t.Fatalf("after drain: %v", err)
	} else {
		finish()
	}
}

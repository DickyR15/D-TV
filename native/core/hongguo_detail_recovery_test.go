package core

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"duanjuapp/native/jsworker"
)

func TestHongguoEmptyDetailRecovery(t *testing.T) {
	empty := errors.New("片源 JS 非同步工作遭拒或執行失敗（EMPTY_RESPONSE）")
	denied := errors.New("片源 JS 非同步工作遭拒或執行失敗（HTTP_403）")
	ok := func(context.Context) bool { return true }
	t.Run("reuse renewed session on final retry", func(t *testing.T) {
		current := "original"
		var sessions []string
		invalidations := 0
		raw, err := retryHongguoEmptyDetail(context.Background(), "", empty, current,
			func() string { return current },
			func(expected string) bool {
				invalidations++
				if current == expected {
					current = ""
					return true
				}
				return false
			},
			func(session string) (string, error) {
				sessions = append(sessions, session)
				if len(sessions) == 1 {
					current = "renewed"
					return "", empty
				}
				return "verified", nil
			}, ok)
		if err != nil || raw != "verified" || invalidations != 1 ||
			!reflect.DeepEqual(sessions, []string{"", "renewed"}) {
			t.Fatalf("recovery: raw=%q err=%v invalidations=%d calls=%d", raw, err, invalidations, len(sessions))
		}
	})
	t.Run("fresh or concurrently renewed session is retained", func(t *testing.T) {
		for _, initial := range []string{"", "older"} {
			current := "newer"
			raw, err := retryHongguoEmptyDetail(context.Background(), "", empty, initial,
				func() string { return current },
				func(string) bool { t.Fatal("new session must not be invalidated"); return false },
				func(session string) (string, error) {
					if session != current {
						t.Fatal("expected current validated session")
					}
					return "verified", nil
				}, ok)
			if err != nil || raw != "verified" {
				t.Fatalf("recovery failed: %v", err)
			}
		}
	})
	t.Run("no second registration after failed renewal", func(t *testing.T) {
		current := "old"
		calls := 0
		_, err := retryHongguoEmptyDetail(context.Background(), "", empty, current,
			func() string { return current },
			func(string) bool { current = ""; return true },
			func(string) (string, error) { calls++; return "", empty }, ok)
		if err != empty || calls != 1 {
			t.Fatalf("expected one recovery attempt: %v calls=%d", err, calls)
		}
	})
	t.Run("empty registration without session is not retried", func(t *testing.T) {
		_, err := retryHongguoEmptyDetail(context.Background(), "", empty, "",
			func() string { return "" },
			func(string) bool { t.Fatal("unexpected invalidation"); return false },
			func(string) (string, error) { t.Fatal("unexpected registration retry"); return "", nil }, ok)
		if err != empty {
			t.Fatal(err)
		}
	})
	t.Run("access rejection stops recovery", func(t *testing.T) {
		current := "fresh"
		calls := 0
		_, err := retryHongguoEmptyDetail(context.Background(), "", empty, "",
			func() string { return current },
			func(string) bool { t.Fatal("unexpected invalidation"); return false },
			func(string) (string, error) { calls++; return "", denied }, ok)
		if err != denied || calls != 1 {
			t.Fatalf("must respect denial: %v calls=%d", err, calls)
		}
	})
	t.Run("cancelled request does not touch session", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := retryHongguoEmptyDetail(ctx, "", empty, "old",
			func() string { t.Fatal("unexpected session load"); return "" },
			func(string) bool { t.Fatal("unexpected invalidation"); return false },
			func(string) (string, error) { t.Fatal("unexpected network call"); return "", nil }, ok)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	})
}

func TestHongguoDetailFetchDiagnosticRedaction(t *testing.T) {
	event := hongguoDetailFetchDiagnostic(2, jsworker.FetchSummary{
		Path: "/private-path/secret-identifier", Status: 200, BodyBytes: 0, BlankBody: true,
	})
	if event.Event != "hongguo.detail_http" || event.Attempt != 2 || event.HTTPStatus != 200 ||
		event.Level != "warning" || !strings.Contains(event.Message, "stage=other") ||
		strings.Contains(event.Message, "secret-identifier") {
		t.Fatalf("unexpected sanitized metadata: %+v", event)
	}
	event = hongguoDetailFetchDiagnostic(1, jsworker.FetchSummary{
		Path: "/novel/player/video_detail/v1/", Status: 200, BodyBytes: 1234,
	})
	if event.Level != "info" || !strings.Contains(event.Message, "stage=detail body_bytes=1234") {
		t.Fatalf("detail metadata: %+v", event)
	}
}

func TestHongguoSessionCompareAndClear(t *testing.T) {
	dir := t.TempDir()
	saveGuestDeviceSession(dir, sourceHongguo, `{"iid":"12345678901","device_id":"12345678902"}`)
	older := loadGuestDeviceSession(dir, sourceHongguo)
	saveGuestDeviceSession(dir, sourceHongguo, `{"iid":"12345678903","device_id":"12345678904"}`)
	newer := loadGuestDeviceSession(dir, sourceHongguo)
	if older == "" || newer == "" || older == newer {
		t.Fatal("fixture session failed to save")
	}
	clearGuestDeviceSessionIfMatches(dir, sourceHongguo, older)
	if loadGuestDeviceSession(dir, sourceHongguo) != newer {
		t.Fatal("a stale request removed the newer session")
	}
	clearGuestDeviceSessionIfMatches(dir, sourceHongguo, newer)
	if loadGuestDeviceSession(dir, sourceHongguo) != "" {
		t.Fatal("matching session should clear")
	}
}

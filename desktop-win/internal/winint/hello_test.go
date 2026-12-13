package winint

import (
	"errors"
	"testing"
	"time"
)

func TestHelloLockerCacheExpiryAndNegativeControls(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	// Negative control 1: admin policy disabled
	locker := NewHelloLocker(func(_, _ string) (bool, error) { return true, nil })
	locker.availableFn = func() bool { return true }
	locker.nowFn = func() time.Time { return now }

	if _, err := locker.Unlock(false, 15, "Title", "Msg"); !errors.Is(err, ErrHelloDisabled) {
		t.Fatalf("expected ErrHelloDisabled when policy disallows Hello, got %v", err)
	}

	// Negative control 2: user cancels prompt
	cancelLocker := NewHelloLocker(func(_, _ string) (bool, error) { return false, nil })
	cancelLocker.availableFn = func() bool { return true }
	cancelLocker.nowFn = func() time.Time { return now }
	if _, err := cancelLocker.Unlock(true, 15, "Title", "Msg"); !errors.Is(err, ErrHelloCanceled) {
		t.Fatalf("expected ErrHelloCanceled, got %v", err)
	}
	if cancelLocker.Status(true, 15).Unlocked {
		t.Fatalf("expected locked state after canceled prompt")
	}

	// Success -> cached for 15 minutes -> expires cleanly
	st, err := locker.Unlock(true, 15, "Title", "Msg")
	if err != nil || !st.Unlocked {
		t.Fatalf("expected unlocked status, got st=%+v err=%v", st, err)
	}
	now = now.Add(14 * time.Minute)
	if !locker.Status(true, 15).Unlocked {
		t.Fatalf("expected still unlocked at 14m")
	}
	now = now.Add(2 * time.Minute)
	if locker.Status(true, 15).Unlocked {
		t.Fatalf("expected auto-locked after 15m TTL")
	}

	// Manual lock
	_, _ = locker.Unlock(true, 15, "Title", "Msg")
	locker.Lock()
	if locker.Status(true, 15).Unlocked {
		t.Fatalf("expected locked after explicit Lock()")
	}
}

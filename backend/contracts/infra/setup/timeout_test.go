package setup

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

func TestSetupBudget(t *testing.T) {
	policy, err := ParseTimeoutPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stores int
		want   time.Duration
	}{
		{0, 330 * time.Second}, {6, 7 * time.Minute}, {math.MaxInt, 15 * time.Minute},
	} {
		got, err := policy.Budget(tc.stores, nil)
		if err != nil || got != tc.want {
			t.Fatalf("stores=%d: got %s %v", tc.stores, got, err)
		}
	}
	for _, n := range []int64{0, -1, 901, math.MaxInt64} {
		if _, err := policy.Budget(6, &n); err == nil {
			t.Fatalf("accepted %d", n)
		}
	}
	for _, n := range []int64{1, 22, 900} {
		got, err := policy.Budget(6, &n)
		if err != nil || got != time.Duration(n)*time.Second {
			t.Fatalf("override %d: %s %v", n, got, err)
		}
	}
	for _, key := range TimeoutPolicyKeys() {
		for _, val := range []string{"-1s", "0s", "broken", ""} {
			if _, err := ParseTimeoutPolicy(map[string]string{key: val}); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("%s=%q: %v", key, val, err)
			}
		}
	}
	policy, err = ParseTimeoutPolicy(map[string]string{"KANRI_SETUP_MAX_TIMEOUT": "32.5s"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := policy.Budget(6, nil)
	if got != 32500*time.Millisecond {
		t.Fatalf("cap %v", got)
	}
}

func TestSharedCleanupDeadline(t *testing.T) {
	parent, stop := context.WithCancel(t.Context())
	ctx := WithCleanupBudget(parent, time.Minute)
	stop()
	a, finishA := CleanupContext(ctx, time.Minute)
	defer finishA()
	b, finishB := CleanupContext(ctx, time.Minute)
	defer finishB()
	da, _ := a.Deadline()
	db, _ := b.Deadline()
	if a.Err() != nil || b.Err() != nil || !da.Equal(db) || !da.After(time.Now()) {
		t.Fatalf("cleanup deadlines %s %s", da, db)
	}
}

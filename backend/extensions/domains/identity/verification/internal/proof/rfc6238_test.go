package proof

import (
	"context"
	"encoding/base32"
	"math"
	"strings"
	"testing"
	"time"
)

func TestFactorRFC6238(t *testing.T) {
	secret := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	for _, test := range []struct {
		ts   int64
		code string
	}{{59, "287082"}, {1111111109, "081804"}, {1234567890, "005924"}} {
		if !validTOTP(t.Context(), secret, test.code, time.Unix(test.ts, 0), 0) {
			t.Fatalf("RFC 6238 mismatch at %d", test.ts)
		}
	}
	if validTOTP(t.Context(), secret, "287082", time.Unix(89, 0), 0) || !validTOTP(t.Context(), secret, "287082", time.Unix(89, 0), 1) {
		t.Fatal("incorrect TOTP window")
	}
	if !validTOTP(t.Context(), strings.ToLower(secret)+"====", "287082", time.Unix(59, 0), 0) {
		t.Fatal("stored lowercase, padded secret rejected")
	}
	for _, invalid := range []string{"", "====", " " + secret, secret + " "} {
		if validTOTP(t.Context(), invalid, "287082", time.Unix(59, 0), 0) {
			t.Fatal("malformed secret accepted")
		}
	}
}

func TestLargeTOTPWindowYieldsToCallerDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		done <- validTOTP(ctx, "JBSWY3DPEHPK3PXP", "------", time.Unix(1234567890, 0), math.MaxInt)
	}()
	select {
	case ok := <-done:
		if ok || ctx.Err() != context.DeadlineExceeded {
			t.Fatal("window completed without the caller deadline")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("TOTP computation continued after caller deadline")
	}
}

// Cancel after a known number of window probes, without depending on scheduler timing.
type cancelAfterChecks struct {
	context.Context
	cancel context.CancelFunc
	checks int
}

func (c *cancelAfterChecks) Err() error {
	c.checks++
	if c.checks == 9 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestTOTPStopsAtCancellationDuringScan(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := &cancelAfterChecks{Context: parent, cancel: cancel}
	if validTOTP(ctx, "JBSWY3DPEHPK3PXP", "------", time.Unix(1234567890, 0), math.MaxInt) || ctx.checks != 9 {
		t.Fatalf("large window continued beyond cancellation: checks=%d", ctx.checks)
	}
}

func validTOTP(ctx context.Context, secret, code string, now time.Time, window int) bool {
	_, ok, _ := checkTOTP(ctx, secret, code, now, window, 0)
	return ok
}

func TestTOTPRejectsReplayedTimeStep(t *testing.T) {
	now := time.Unix(1234567890, 0).UTC()
	secret := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	code := "005924"
	step, ok, err := checkTOTP(t.Context(), secret, code, now, 1, 0)
	if err != nil || !ok || step != now.Unix()/30 {
		t.Fatalf("first TOTP verification failed: ok=%v step=%d err=%v", ok, step, err)
	}
	_, okReplay, err := checkTOTP(t.Context(), secret, code, now, 1, step)
	if err != nil {
		t.Fatalf("unexpected error on replay check: %v", err)
	}
	if okReplay {
		t.Fatalf("expected replayed TOTP code for step %d to be rejected", step)
	}
}

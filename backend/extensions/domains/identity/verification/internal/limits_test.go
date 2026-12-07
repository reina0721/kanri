package settings

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }
func TestVerificationConfig(t *testing.T) {
	values := section{"DATABASE_NAME": "test", "DATABASE_URI": "mongodb://localhost", "GENERAL_2FA_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS": "32", "GENERAL_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS": "90000", "GENERAL_2FA_TOTP_VERIFICATION_CODE_MAX_VERIFIER_COOLINGDOWN_MILLISECONDS": "3600000", "TOTP_ADDITIONAL_WINDOWS": "0"}
	v, err := Load(t.Context(), values)

	if err != nil || v.Email.Creates != 3 || v.FactorEmail.Creates != 5 || v.Email.TTL != 90*time.Second || v.FactorEmail.Cooldown != 32*time.Second || v.TOTPLock != time.Hour || v.TOTPWindow != 1 {
		t.Fatal(v, err)
	}
	values["GENERAL_EMAIL_VERIFICATION_CODE_DAILY_MAX_VERIFIER_ATTEMPTS"] = "invalid"
	if _, err := Load(t.Context(), values); err == nil {
		t.Fatal("invalid verification setting accepted")
	}
}

func TestPrefixedErrors(t *testing.T) {
	for _, k := range []string{"GENERAL_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS", "GENERAL_2FA_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS", "TOTP_ADDITIONAL_WINDOWS"} {
		for _, value := range []string{"private-invalid-input", "-2"} {
			_, err := Load(t.Context(), section{k: value})
			var f *configport.FieldError
			if !errors.As(err, &f) || f.Field != k || strings.Contains(err.Error(), value) {
				t.Error(k)
			}
		}
	}
}

func TestVerificationDurationUnitsAndBounds(t *testing.T) {
	for _, tc := range []struct {
		key   string
		unit  time.Duration
		value func(Verification) time.Duration
	}{
		{"GENERAL_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS", time.Second, func(v Verification) time.Duration { return v.Email.Cooldown }},
		{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS", time.Second, func(v Verification) time.Duration { return v.FactorEmail.Cooldown }},
		{"GENERAL_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS", time.Millisecond, func(v Verification) time.Duration { return v.Email.TTL }},
		{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS", time.Millisecond, func(v Verification) time.Duration { return v.FactorEmail.TTL }},
		{"GENERAL_2FA_TOTP_VERIFICATION_CODE_MAX_VERIFIER_COOLINGDOWN_MILLISECONDS", time.Millisecond, func(v Verification) time.Duration { return v.TOTPLock }},
	} {
		t.Run(tc.key, func(t *testing.T) {
			maxValue := min(int64(math.MaxInt), math.MaxInt64/int64(tc.unit))
			v, err := Load(t.Context(), section{tc.key: strconv.FormatInt(maxValue, 10)})
			if err != nil || tc.value(v) != time.Duration(maxValue)*tc.unit {
				t.Fatal("largest representable positive duration rejected or changed", err)
			}
			_, err = Load(t.Context(), section{tc.key: strconv.FormatInt(maxValue+1, 10)})
			f, ok := errors.AsType[*configport.FieldError](err)
			if !ok || f.Field != tc.key || err.Error() != "invalid configuration field "+tc.key {
				t.Fatal("did not reject the overflowing field safely", err)
			}
		})
	}
}

func TestOptionalTOTPWindowBudget(t *testing.T) {
	const window, budget = "TOTP_ADDITIONAL_WINDOWS", "TOTP_MAX_ADDITIONAL_WINDOWS"
	for _, tc := range []struct {
		values    section
		effective int
		bad       string
	}{
		{section{}, 1, ""},
		{section{window: "0", budget: "1"}, 1, ""},
		{section{window: "9", budget: "9"}, 9, ""},
		{section{window: "9", budget: "8"}, 0, window},
		{section{window: "9", budget: "-1"}, 0, budget},
		{section{budget: "fixture-invalid"}, 0, budget},
		{section{window: strconv.Itoa(math.MaxInt)}, math.MaxInt, ""},
		{section{window: strconv.Itoa(math.MaxInt), budget: ""}, math.MaxInt, ""},
		{section{window: strconv.Itoa(math.MaxInt), budget: "0"}, math.MaxInt, ""},
		{section{window: strconv.Itoa(math.MaxInt), budget: "3"}, 0, window},
	} {
		v, err := Load(t.Context(), tc.values)
		if tc.bad != "" {
			f, ok := errors.AsType[*configport.FieldError](err)
			if !ok || f.Field != tc.bad || err.Error() != "invalid configuration field "+tc.bad {
				t.Fatalf("expected field %s, got %v", tc.bad, err)
			}
		} else if err != nil || v.TOTPWindow != tc.effective {
			t.Fatalf("expected effective window %d, got %d: %v", tc.effective, v.TOTPWindow, err)
		}
	}
}

func TestVerificationCounterInputs(t *testing.T) {
	for _, tc := range []struct {
		key      string
		fallback int
		value    func(Verification) int
	}{
		{"GENERAL_EMAIL_VERIFICATION_CODE_DAILY_MAX_CREATE_ATTEMPTS", 3, func(v Verification) int { return v.Email.Creates }},
		{"GENERAL_EMAIL_VERIFICATION_CODE_DAILY_MAX_VERIFIER_ATTEMPTS", 5, func(v Verification) int { return v.Email.Attempts }},
		{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_DAILY_MAX_CREATE_ATTEMPTS", 5, func(v Verification) int { return v.FactorEmail.Creates }},
		{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_DAILY_MAX_VERIFIER_ATTEMPTS", 5, func(v Verification) int { return v.FactorEmail.Attempts }},
		{"GENERAL_2FA_TOTP_VERIFICATION_CODE_DAILY_MAX_VERIFIER_ATTEMPTS", 5, func(v Verification) int { return v.TOTPAttempts }},
	} {
		for _, raw := range []string{"", "0", strconv.Itoa(math.MaxInt)} {
			want := tc.fallback
			if raw == strconv.Itoa(math.MaxInt) {
				want = math.MaxInt
			}
			v, err := Load(t.Context(), section{tc.key: raw})
			if err != nil || tc.value(v) != want {
				t.Fatalf("unexpected quota for %s: got %d, want %d", tc.key, tc.value(v), want)
			}
		}
		_, err := Load(t.Context(), section{tc.key: "9223372036854775808"})
		if f, ok := errors.AsType[*configport.FieldError](err); !ok || f.Field != tc.key {
			t.Fatalf("integer overflow lost %s", tc.key)
		}
	}
}

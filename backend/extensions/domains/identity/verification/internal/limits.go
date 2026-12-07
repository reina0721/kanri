package settings

import (
	"cmp"
	"context"
	"math"
	"strconv"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

type CodeLimits struct {
	Creates, Attempts int
	Cooldown, TTL     time.Duration
}
type Verification struct {
	Email, FactorEmail       CodeLimits
	TOTPAttempts, TOTPWindow int
	TOTPLock                 time.Duration
}

type codeSettings struct {
	Creates         int
	Attempts        int
	CooldownSeconds int
	TTLMillis       int
}

type verificationSettings struct {
	Email          codeSettings
	FactorEmail    codeSettings
	TOTPAttempts   int
	TOTPWindow     int
	TOTPLockMillis int
}

func (s codeSettings) limits() CodeLimits {
	return CodeLimits{Creates: s.Creates, Attempts: s.Attempts, Cooldown: time.Duration(s.CooldownSeconds) * time.Second, TTL: time.Duration(s.TTLMillis) * time.Millisecond}
}

func (s verificationSettings) limits() Verification {
	v := Verification{Email: s.Email.limits(), FactorEmail: s.FactorEmail.limits(), TOTPAttempts: s.TOTPAttempts, TOTPWindow: s.TOTPWindow, TOTPLock: time.Duration(s.TOTPLockMillis) * time.Millisecond}
	return v.WithDefaults()
}

// WithDefaults also accepts the partial verification settings supplied by embedders.
func (v Verification) WithDefaults() Verification {
	v.Email.Creates = cmp.Or(max(0, v.Email.Creates), 3)
	v.FactorEmail.Creates = cmp.Or(max(0, v.FactorEmail.Creates), 5)
	for _, c := range []*CodeLimits{&v.Email, &v.FactorEmail} {
		c.Attempts = cmp.Or(max(0, c.Attempts), 5)
		c.Cooldown = cmp.Or(max(0, c.Cooldown), 55*time.Second)
		c.TTL = cmp.Or(max(0, c.TTL), 30*time.Minute)
	}
	v.TOTPAttempts = cmp.Or(max(0, v.TOTPAttempts), 5)
	v.TOTPWindow = cmp.Or(max(0, v.TOTPWindow), 1)
	v.TOTPLock = cmp.Or(max(0, v.TOTPLock), 30*time.Minute)
	return v
}

func Load(ctx context.Context, s configport.Section) (Verification, error) {
	if err := ctx.Err(); err != nil {
		return Verification{}, err
	}
	const maxSeconds = math.MaxInt64 / int64(time.Second)
	const maxMillis = math.MaxInt64 / int64(time.Millisecond)
	var in verificationSettings
	var maxWindow int
	for _, field := range []struct {
		key  string
		dest *int
		max  int64
	}{
		{"GENERAL_EMAIL_VERIFICATION_CODE_DAILY_MAX_CREATE_ATTEMPTS", &in.Email.Creates, math.MaxInt},
		{"GENERAL_EMAIL_VERIFICATION_CODE_DAILY_MAX_VERIFIER_ATTEMPTS", &in.Email.Attempts, math.MaxInt},
		{"GENERAL_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS", &in.Email.CooldownSeconds, maxSeconds},
		{"GENERAL_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS", &in.Email.TTLMillis, maxMillis},
		{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_DAILY_MAX_CREATE_ATTEMPTS", &in.FactorEmail.Creates, math.MaxInt},
		{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_DAILY_MAX_VERIFIER_ATTEMPTS", &in.FactorEmail.Attempts, math.MaxInt},
		{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_COOLINGDOWN_SECONDS", &in.FactorEmail.CooldownSeconds, maxSeconds},
		{"GENERAL_2FA_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS", &in.FactorEmail.TTLMillis, maxMillis},
		{"GENERAL_2FA_TOTP_VERIFICATION_CODE_DAILY_MAX_VERIFIER_ATTEMPTS", &in.TOTPAttempts, math.MaxInt},
		{"TOTP_ADDITIONAL_WINDOWS", &in.TOTPWindow, math.MaxInt},
		{"TOTP_MAX_ADDITIONAL_WINDOWS", &maxWindow, math.MaxInt},
		{"GENERAL_2FA_TOTP_VERIFICATION_CODE_MAX_VERIFIER_COOLINGDOWN_MILLISECONDS", &in.TOTPLockMillis, maxMillis},
	} {
		n, err := readLimit(s, field.key, field.max)
		if err != nil {
			return Verification{}, err
		}
		*field.dest = n
	}
	cfg := in.limits()
	if maxWindow > 0 && cfg.TOTPWindow > maxWindow {
		return Verification{}, &configport.FieldError{Field: "TOTP_ADDITIONAL_WINDOWS"}
	}
	return cfg, nil
}

func readLimit(s configport.Section, key string, max int64) (int, error) {
	value, ok := s.Lookup(key)
	if !ok || value == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 || int64(n) > max {
		return 0, &configport.FieldError{Field: key}
	}
	return n, nil
}

// RetentionTTLs borrows only the two settings governing persisted challenge expiry.
func RetentionTTLs(ctx context.Context, s configport.Section) (time.Duration, time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	limit := int64(math.MaxInt64 / int64(time.Millisecond))
	general, err := readLimit(s, "GENERAL_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS", limit)
	if err != nil {
		return 0, 0, err
	}
	factor, err := readLimit(s, "GENERAL_2FA_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS", limit)
	if err != nil {
		return 0, 0, err
	}
	applied := Verification{Email: CodeLimits{TTL: time.Duration(general) * time.Millisecond}, FactorEmail: CodeLimits{TTL: time.Duration(factor) * time.Millisecond}}.WithDefaults()
	return applied.Email.TTL, applied.FactorEmail.TTL, nil
}

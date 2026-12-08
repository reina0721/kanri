package proof

import (
	"context"
	"encoding/base32"
	"errors"
	"strings"
	"time"

	"github.com/pquerna/otp/hotp"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
)

func (s *Service) CheckTOTP(ctx context.Context, uuid, pendingURI, code string, allowBackup, allowRecovery bool) (api.VerifiedTOTP, error) {
	var proof api.VerifiedTOTP
	if err := ctx.Err(); err != nil {
		return proof, FromStore(err)
	}
	if uuid == "" || code == "" {
		return proof, invalidFactor
	}
	now := s.Now()
	device, err := s.Store.ClaimTOTP(ctx, uuid, pendingURI, now, s.Limits.TOTPAttempts, s.Limits.TOTPLock)
	if err != nil {
		return proof, FromStore(err)
	}
	if err := ctx.Err(); err != nil {
		return proof, FromStore(err)
	}
	proof.Device = device
	if len(code) > 6 {
		if !allowRecovery {
			return proof, invalidFactor
		}
		if !VerifySaltedCode(device.Recovery, code) {
			return proof, invalidFactor
		}
		proof.Recovery = true
		return proof, nil
	}
	matchedStep, ok, checkErr := checkTOTP(ctx, device.Secret, code, now, s.Limits.TOTPWindow, device.LastUsedStep)
	if ok {
		proof.MatchedStep = matchedStep
		return proof, nil
	}
	if allowBackup {
		for _, hash := range device.Backups {
			if err := ctx.Err(); err != nil {
				return proof, FromStore(err)
			}
			if VerifySaltedCode(hash, code) {
				proof.BackupHash = hash
				return proof, nil
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return proof, FromStore(err)
	}
	if checkErr != nil {
		return proof, FromStore(checkErr)
	}
	return proof, invalidFactor
}

// RFC 6238, six decimal digits, HMAC-SHA1 and 30-second periods.
// Rejects any TOTP time step <= lastUsedStep to prevent code replay within the validity window.
func checkTOTP(ctx context.Context, secret, code string, now time.Time, window int, lastUsedStep int64) (int64, bool, error) {
	if len(code) != 6 || window < 0 {
		return 0, false, nil
	}
	encoding := base32.StdEncoding.WithPadding(base32.NoPadding)
	key, err := encoding.DecodeString(strings.TrimRight(strings.ToUpper(secret), "="))
	if err != nil || len(key) == 0 {
		return 0, false, errors.New("invalid stored TOTP secret")
	}
	secret = encoding.EncodeToString(key)
	step := now.Unix() / 30
	for offset := -window; ; offset++ {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		candidate := step + int64(offset)
		if candidate > 0 && candidate > lastUsedStep && hotp.Validate(code, uint64(candidate), secret) {
			return candidate, true, nil
		}
		if offset == window {
			return 0, false, nil
		}
	}
}

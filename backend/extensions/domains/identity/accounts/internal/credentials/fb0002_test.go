package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/security"
)

type fb0002Store struct {
	api.CredentialStore
	account          api.Credentials
	setPasswordCalls int
	revokeCalls      int
	mustChangeCalls  int
	lastMustChange   bool
}

func (f *fb0002Store) ByAccountID(context.Context, string) (api.Credentials, error) {
	return f.account, nil
}
func (f *fb0002Store) ByEmail(context.Context, string) (api.Credentials, error) {
	return f.account, nil
}
func (f *fb0002Store) ByUID(context.Context, int64) (api.Credentials, error) {
	return f.account, nil
}
func (f *fb0002Store) ByPasswordChangeToken(context.Context, string, int64) (api.Credentials, error) {
	return f.account, nil
}
func (f *fb0002Store) SetPassword(_ context.Context, _ api.Credentials, hash, _, _ string, _ int64) error {
	f.setPasswordCalls++
	f.account.Password = hash
	f.account.MustChangePassword = false
	return nil
}
func (f *fb0002Store) SetMustChangePassword(_ context.Context, _ string, required bool, _ int64) error {
	f.mustChangeCalls++
	f.lastMustChange = required
	f.account.MustChangePassword = required
	return nil
}
func (f *fb0002Store) RevokeAllSessions(context.Context, string, string, int64) error {
	f.revokeCalls++
	return nil
}

type fb0002Proofs struct {
	accountCalls int
	emailCalls   int
	err          error
}

func (p *fb0002Proofs) VerifyAccount(context.Context, string, string, string, string) error {
	p.accountCalls++
	return p.err
}
func (p *fb0002Proofs) VerifyEmail(context.Context, string, string, string) error {
	p.emailCalls++
	return p.err
}

type mapRuntimeCfg struct {
	raw map[string]any
}

func (m mapRuntimeCfg) GetRaw(_ context.Context, _ string) ([]byte, int64, bool, error) {
	b, err := json.Marshal(m.raw)
	return b, 1, true, err
}

func TestFB0002ChangePasswordConditional2FAAndNoSMTP(t *testing.T) {
	light, err := NewPasswords(PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	if err != nil {
		t.Fatalf("NewPasswords: %v", err)
	}
	oldHash, err := light.Hash(t.Context(), "OldPassword123!")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	t.Run("no 2FA and no SMTP succeeds without verification code", func(t *testing.T) {
		st := &fb0002Store{
			account: api.Credentials{
				UUID:               "u-no-mfa",
				Email:              "u@example.test",
				EmailLower:         "u@example.test",
				Password:           oldHash,
				Factor:             "none",
				MustChangePassword: true,
			},
		}
		s := Accounts{Store: st, Proofs: nil, Passwords: light}
		res := s.ChangePassword(t.Context(), "u-no-mfa", "sess-1", security.PasswordChange{
			Old: "OldPassword123!",
			New: "NewPassword456!",
		})
		if res.Code != security.PasswordChanged {
			t.Fatalf("expected PasswordChanged, got %v (cause=%v)", res.Code, res.Cause)
		}
		if st.setPasswordCalls != 1 || st.revokeCalls != 1 {
			t.Fatalf("expected 1 write and 1 session revoke, got writes=%d rev=%d", st.setPasswordCalls, st.revokeCalls)
		}
		if st.account.MustChangePassword {
			t.Fatal("expected mustChangePassword to be cleared")
		}
	})

	t.Run("same password rejected with PasswordUnchanged", func(t *testing.T) {
		st := &fb0002Store{account: api.Credentials{UUID: "u-same", Password: oldHash, Factor: "none"}}
		s := Accounts{Store: st, Passwords: light}
		res := s.ChangePassword(t.Context(), "u-same", "sess-1", security.PasswordChange{
			Old: "OldPassword123!",
			New: "OldPassword123!",
		})
		if res.Code != security.PasswordUnchanged {
			t.Fatalf("expected PasswordUnchanged, got %v", res.Code)
		}
	})

	t.Run("TOTP account requires 6-digit totp code when requireMfaOnPasswordChange=true", func(t *testing.T) {
		st := &fb0002Store{account: api.Credentials{UUID: "u-totp", Password: oldHash, Factor: "totp", Token: "tok"}}
		proofs := &fb0002Proofs{}
		s := Accounts{Store: st, Proofs: proofs, Passwords: light}

		missing := s.ChangePassword(t.Context(), "u-totp", "sess-1", security.PasswordChange{
			Old: "OldPassword123!",
			New: "NewPassword456!",
		})
		if missing.Code != security.PasswordTotpCodeRequired {
			t.Fatalf("expected PasswordTotpCodeRequired, got %v", missing.Code)
		}
		if proofs.accountCalls != 0 {
			t.Fatalf("expected 0 proof calls when code missing, got %d", proofs.accountCalls)
		}

		okRes := s.ChangePassword(t.Context(), "u-totp", "sess-1", security.PasswordChange{
			Old:  "OldPassword123!",
			New:  "NewPassword456!",
			Code: "123456",
		})
		if okRes.Code != security.PasswordChanged || proofs.accountCalls != 1 {
			t.Fatalf("expected PasswordChanged with 1 proof call, got code=%v calls=%d", okRes.Code, proofs.accountCalls)
		}
	})

	t.Run("email 2FA account requires verification code", func(t *testing.T) {
		st := &fb0002Store{account: api.Credentials{UUID: "u-email", Password: oldHash, Factor: "email", Token: "tok"}}
		proofs := &fb0002Proofs{}
		s := Accounts{Store: st, Proofs: proofs, Passwords: light}

		missing := s.ChangePassword(t.Context(), "u-email", "sess-1", security.PasswordChange{
			Old: "OldPassword123!",
			New: "NewPassword456!",
		})
		if missing.Code != security.PasswordVerificationCodeRequired {
			t.Fatalf("expected PasswordVerificationCodeRequired, got %v", missing.Code)
		}
	})

	t.Run("non-MFA account requires email code when requireEmailVerificationOnPasswordChange=true", func(t *testing.T) {
		st := &fb0002Store{account: api.Credentials{UUID: "u-strict", Password: oldHash, Factor: "none", Token: "tok"}}
		proofs := &fb0002Proofs{}
		s := Accounts{
			Store:      st,
			Proofs:     proofs,
			Passwords:  light,
			RuntimeCfg: mapRuntimeCfg{raw: map[string]any{"requireEmailVerificationOnPasswordChange": true}},
		}
		missing := s.ChangePassword(t.Context(), "u-strict", "sess-1", security.PasswordChange{
			Old: "OldPassword123!",
			New: "NewPassword456!",
		})
		if missing.Code != security.PasswordVerificationCodeRequired {
			t.Fatalf("expected PasswordVerificationCodeRequired, got %v", missing.Code)
		}
	})

	t.Run("policy enforced even when RuntimeCfg is nil across password flows", func(t *testing.T) {
		st := &fb0002Store{account: api.Credentials{UUID: "u-pol", Password: oldHash, Factor: "none"}}
		proofs := &fb0002Proofs{}
		s := Accounts{Store: st, Proofs: proofs, Passwords: light}

		if r := s.ChangePassword(t.Context(), "u-pol", "sess-1", security.PasswordChange{Old: "OldPassword123!", New: "short"}); r.Code != security.PasswordPolicyFailed {
			t.Fatalf("ChangePassword: expected PasswordPolicyFailed, got %v", r.Code)
		}
		if r := s.RecoverPassword(t.Context(), security.PasswordRecovery{Email: "u@example.test", New: "short", Code: "123456"}); r.Code != security.PasswordPolicyFailed {
			t.Fatalf("RecoverPassword: expected PasswordPolicyFailed, got %v", r.Code)
		}
		if _, _, _, r := s.AdminResetPasswordWithOptions(t.Context(), access.Principal{AccountID: "admin"}, 1, "short", nil, nil); r.Code != security.PasswordPolicyFailed {
			t.Fatalf("AdminResetPasswordWithOptions: expected PasswordPolicyFailed, got %v", r.Code)
		}
		if r := s.CompleteForcedPasswordChange(t.Context(), "pwd_u.secret", "short"); r.Code != security.PasswordPolicyFailed {
			t.Fatalf("CompleteForcedPasswordChange: expected PasswordPolicyFailed, got %v", r.Code)
		}
	})

	t.Run("RecoverPassword blocks soft_deleted and AdminReset blocks deactivating", func(t *testing.T) {
		stDeleted := &fb0002Store{account: api.Credentials{UUID: "u-del", LifecycleState: access.LifecycleSoftDeleted}}
		proofs := &fb0002Proofs{}
		sDel := Accounts{Store: stDeleted, Proofs: proofs, Passwords: light}
		if r := sDel.RecoverPassword(t.Context(), security.PasswordRecovery{Email: "u@example.test", New: "ValidPass123!", Code: "123456"}); r.Code != security.AccountFrozen {
			t.Fatalf("RecoverPassword soft_deleted: expected AccountFrozen, got %v", r.Code)
		}

		stDeact := &fb0002Store{account: api.Credentials{UUID: "u-deact", LifecycleState: access.LifecycleDeactivating}}
		sDeact := Accounts{Store: stDeact, Proofs: proofs, Passwords: light}
		if _, _, _, r := sDeact.AdminResetPasswordWithOptions(t.Context(), access.Principal{AccountID: "admin"}, 42, "ValidPass123!", nil, nil); r.Code != security.AccountFrozen {
			t.Fatalf("AdminResetPasswordWithOptions deactivating: expected AccountFrozen, got %v", r.Code)
		}
	})

	t.Run("optional code provided is still verified", func(t *testing.T) {
		st := &fb0002Store{account: api.Credentials{UUID: "u-opt", Password: oldHash, Factor: "none"}}
		proofs := &fb0002Proofs{err: errors.New("bad code")}
		s := Accounts{Store: st, Proofs: proofs, Passwords: light}
		r := s.ChangePassword(t.Context(), "u-opt", "sess-1", security.PasswordChange{
			Old:  "OldPassword123!",
			New:  "NewPassword456!",
			Code: "999999",
		})
		if r.Code != security.PasswordProofFailed || proofs.accountCalls != 1 {
			t.Fatalf("expected PasswordProofFailed when optional code fails verification, got code=%v calls=%d", r.Code, proofs.accountCalls)
		}
	})

	_ = time.Now()
}

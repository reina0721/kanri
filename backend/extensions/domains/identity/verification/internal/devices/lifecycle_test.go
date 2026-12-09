package devices_test

import (
	"bytes"
	"context"
	"encoding/base32"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/verificationtest"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type fakePasswordCheck struct{}

func (fakePasswordCheck) Compare(_ context.Context, stored, value string) error {
	if stored != value {
		return rejectedPasswordError{}
	}
	return nil
}

type rejectedPasswordError struct{}

func (rejectedPasswordError) Error() string          { return "password mismatch" }
func (rejectedPasswordError) BusinessRejected() bool { return true }

func TestFactorAuthenticatorLifecycle(t *testing.T) {
	for _, split := range []bool{false, true} {
		name := "colocated"
		if split {
			name = "split_saga"
		}
		t.Run(name, func(t *testing.T) {
			var s *verificationtest.Fixture
			if split {
				s, _ = verificationtest.NewSplit(t)
			} else {
				s, _ = verificationtest.New(t)
			}
			s.Passwords = fakePasswordCheck{}
			s.Mail.Passwords = s.Passwords
			ctx := t.Context()
			now := time.Now()
			s.Now = func() time.Time { return now }
			in := action.Input{UUID: "test-user", Token: "session", Email: "test@example.test", Password: "password-proof"}
			s.Account.UUID, s.Account.Token, s.Account.Email, s.Account.Method, s.Account.Password = in.UUID, in.Token, in.Email, "none", in.Password
			for _, r := range []api.FactorState{s.StateByEmail(ctx, in.Email), s.StateBySession(ctx, in.UUID, in.Token)} {
				if r.Condition != api.FactorDisabled || r.Cause != nil {
					t.Fatal("initial factor status")
				}
			}
			if !s.Mail.PrepareEnrollment(ctx, in).Applied() || s.Account.Method != "none" {
				t.Fatal("preparation must only send a code")
			}
			in.Code = "wrong"
			if s.ConfirmEmail(ctx, in).Applied() {
				t.Fatal("wrong proof accepted")
			}
			in.Code = s.Capture.Code
			if !s.ConfirmEmail(ctx, in).Applied() || s.PrepareTOTP(ctx, in).ExistingType != "email" {
				t.Fatal("email enrollment")
			}
			sink := s.Capture
			in.Purpose = "delete-email-2fa"
			if !s.Mail.SendCode(ctx, in, true).Applied() {
				t.Fatal("bound email delivery")
			}
			in.Code = sink.Code
			if !s.DeleteFactor(ctx, in, false).Applied() {
				t.Fatal("email removal")
			}
			enroll := func() action.MethodData {
				t.Helper()
				r := s.PrepareTOTP(ctx, in)
				if !r.Applied() || r.Data == nil {
					t.Fatal("could not start TOTP enrollment")
				}
				u, err := url.Parse(r.Data.OTPAuth)
				if err != nil || u.Query().Get("issuer") != "Kanri" {
					t.Fatal("bad OTP URI")
				}
				in.OTPAuth = r.Data.OTPAuth
				in.OTP = "not-an-otp"
				if s.ConfirmTOTP(ctx, in).Applied() {
					t.Fatal("invalid proof bound authenticator")
				}
				code, err := totp.GenerateCode(u.Query().Get("secret"), now)
				if err != nil {
					t.Fatal(err)
				}
				in.OTP = code
				r = s.ConfirmTOTP(ctx, in)
				if !r.Applied() || r.Data == nil || len(r.Data.Backup) != 5 || len(r.Data.Recovery) != 24 {
					t.Fatal("recovery credentials missing")
				}
				if state := s.StateByEmail(ctx, in.Email); state.Condition != api.FactorTOTPEnabled || state.Created == nil {
					t.Fatal("TOTP state missing")
				}
				return *r.Data
			}
			capture := new(auditCapture)
			s.Audit = capture
			credentials := enroll()
			if denied := s.Mail.SendCode(ctx, in, true); denied.Code != action.OtherFactor {
				t.Fatal("TOTP did not block bound email method")
			}
			if err := s.VerifyLoginTOTP(ctx, in.UUID, in.Token, credentials.Backup[0]); err != nil {
				t.Fatal(err)
			}
			if s.VerifyLoginTOTP(ctx, in.UUID, in.Token, credentials.Backup[0]) == nil {
				t.Fatal("used backup code accepted twice")
			}
			in.OTP = "wrong-code"
			if s.DeleteFactor(ctx, in, true).Applied() {
				t.Fatal("removed TOTP without valid proof")
			}
			in.OTP = credentials.Backup[1]
			if !s.DeleteFactor(ctx, in, true).Applied() {
				t.Fatal("backup code + password did not remove TOTP")
			}
			credentials = enroll()
			if s.VerifyLoginTOTP(ctx, in.UUID, "stale", credentials.Recovery) == nil {
				t.Fatal("recovery removed factor after credential rotation")
			}
			if err := s.VerifyLoginTOTP(ctx, in.UUID, in.Token, credentials.Recovery); err != nil {
				t.Fatal(err)
			}
			if r := s.StateBySession(ctx, in.UUID, in.Token); r.Condition != api.FactorDisabled {
				t.Fatal("recovery did not remove TOTP")
			}
			if s.VerifyLoginTOTP(ctx, in.UUID, in.Token, credentials.Recovery) == nil {
				t.Fatal("used recovery verified twice")
			}
			confirmed := map[string]int{}
			for _, event := range capture.events {
				act := event.Action.String()
				if act != "verification.totp.recover" && act != "verification.totp.backup.consume" {
					continue
				}
				if event.Outcome == audit.Succeeded {
					if event.Actor != audit.UUID(in.UUID) || event.Object != audit.Ref("account", in.UUID) {
						t.Fatal("missing matched account on committed proof")
					}
					confirmed[act]++
				} else if event.Actor != (audit.Reference{}) {
					t.Fatal("attributed a recovery rejected by the session check")
				}
			}
			if confirmed["verification.totp.recover"] != 1 || confirmed["verification.totp.backup.consume"] != 1 {
				t.Fatal("unexpected committed proofs", confirmed)
			}
		})
	}
}

func TestDeviceConfirmationDistinguishesStaleProofFromInvalidStorage(t *testing.T) {
	f, db := verificationtest.New(t)
	in := action.Input{UUID: "owner", Token: "session", OTPAuth: "otpauth://pending", OTP: "123456"}
	f.Account.UUID, f.Account.Token, f.Account.Method = in.UUID, in.Token, "none"
	for _, tc := range []struct {
		name string
		seed bool
		want transport.Result
	}{
		{"no_pending_device", false, transport.BusinessFailure},
		{"malformed_secret", true, transport.DependencyFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := transport.BeginRequest(t.Context(), operation.Info{})
			if tc.seed {
				err := db.Collection("user-totp-authenticators").Insert(ctx, map[string]any{
					"UUID": in.UUID, "enabled": false, "otpAuth": in.OTPAuth, "secret": "!invalid!",
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			r := f.ConfirmTOTP(ctx, in)
			result := transport.FailureKind(r.Disposition)
			if r.Applied() || r.Data != nil || r.Code != action.ConfirmProofFailed || result != tc.want {
				t.Fatalf("device confirmation changed its wire result or lost its disposition: %+v %d", r, result)
			}
		})
	}
}

func TestInjectedEntropyNeverPersistsPartialEnrollmentOrSendsOTP(t *testing.T) {
	f, db := verificationtest.New(t)
	ctx := t.Context()
	at := time.Date(2025, 12, 31, 23, 59, 59, 0, time.FixedZone("fixture", 3*60*60))
	f.Now = func() time.Time { return at }
	f.Account.UUID, f.Account.Token, f.Account.Method, f.Account.Email = "subject", "session", "none", "factor@example.test"
	in := action.Input{UUID: f.Account.UUID, Token: f.Account.Token, Email: f.Account.Email, Purpose: "registration"}
	storage := func(collection string, where datastore.Filter, want int64) {
		t.Helper()
		count, err := db.Collection(collection).Count(ctx, where)
		if err != nil || count != want {
			t.Fatalf("%s row count=%d, want %d", collection, count, want)
		}
	}
	f.Mail.Random = entropy.GenerateFunc(func(string, int) (string, error) { return "", errors.New("unavailable") })
	if r := f.Mail.SendCode(ctx, in, false); r.Applied() || f.Capture.Count != 0 {
		t.Fatal("failed OTP reached mail delivery")
	}
	storage("general-email-verification-codes", datastore.All(), 0)
	f.Bytes = bytes.NewReader(make([]byte, 19))
	if r := f.PrepareTOTP(ctx, in); r.Applied() || r.Data != nil {
		t.Fatal("short entropy created a device")
	}
	storage("user-totp-authenticators", datastore.All(), 0)
	seed := bytes.Repeat([]byte{0x4d}, 20)
	f.Bytes = bytes.NewReader(seed)
	r := f.PrepareTOTP(ctx, in)
	if !r.Applied() || r.Data == nil {
		t.Fatal("valid seed rejected")
	}
	u, err := url.Parse(r.Data.OTPAuth)
	if err != nil || u.Query().Get("secret") != base32.StdEncoding.EncodeToString(seed) {
		t.Fatal("configured TOTP byte reader not used")
	}
	in.OTPAuth = r.Data.OTPAuth
	in.OTP, err = totp.GenerateCode(u.Query().Get("secret"), at)
	if err != nil {
		t.Fatal(err)
	}
	draws := 0
	f.Random = entropy.GenerateFunc(func(alphabet string, n int) (string, error) {
		draws++
		if alphabet != "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
			t.Fatal("changed recovery alphabet")
		}
		if draws == 1 && n == 24 {
			return strings.Repeat("A", n), nil
		}
		if draws == 2 && n == 6 {
			return strings.Repeat("B", n), nil
		}
		return "", errors.New("short backup set")
	})
	r = f.ConfirmTOTP(ctx, in)
	if r.Applied() || r.Data != nil || draws != 3 || f.Account.Method != "none" {
		t.Fatal("incomplete recovery set enabled factor")
	}
	storage("user-totp-authenticators", datastore.Eq("enabled", true), 0)
}

type mailAvailability bool

func (m mailAvailability) Ready(context.Context) (bool, error) { return bool(m), nil }

type testDelivery struct {
	*verificationtest.MailCapture
	enabled bool
}

func (d testDelivery) Ready(context.Context) (bool, error) { return d.enabled, nil }

type adminRole bool

func (r adminRole) IsBuiltinSuperAdmin(context.Context, string) (bool, error) { return bool(r), nil }

func TestEmailEnrollmentRequiresAcceptedDeliveryPasswordAndCurrentMailbox(t *testing.T) {
	f, _ := verificationtest.New(t)
	in := action.Input{UUID: "employee", Token: "session", Password: "proof"}
	f.Account.UUID, f.Account.Token, f.Account.Method, f.Account.Email, f.Account.Password = in.UUID, in.Token, "none", "owner@example.test", in.Password
	f.Mail.Passwords = fakePasswordCheck{}
	f.Mail.Mailer = testDelivery{f.Capture, false}
	if r := f.Mail.PrepareEnrollment(t.Context(), in); r.Code != action.MailNotConfigured || f.Capture.Count != 0 {
		t.Fatal(r.Code)
	}
	f.Mail.Mailer = testDelivery{f.Capture, true}
	in.Password = "wrong"
	if r := f.Mail.PrepareEnrollment(t.Context(), in); r.Code != action.SendPasswordInvalid || f.Capture.Count != 0 {
		t.Fatal(r.Code)
	}
	in.Password = "proof"
	f.Capture.Fail = true
	if r := f.Mail.PrepareEnrollment(t.Context(), in); r.Applied() || f.Account.Method != "none" {
		t.Fatal("failed delivery enabled email")
	}
	f.Capture.Fail = false
	if r := f.Mail.PrepareEnrollment(t.Context(), in); !r.Applied() || f.Capture.To != f.Account.Email {
		t.Fatal("delivery", r.Code)
	}
	in.Code = f.Capture.Code
	f.MailReadiness = mailAvailability(false)
	if r := f.ConfirmEmail(t.Context(), in); r.Code != action.FactorMailUnavailable {
		t.Fatal("disabled in between stages", r.Code)
	}
	f.MailReadiness = mailAvailability(true)
	f.Account.Email = "different@example.test"
	if r := f.ConfirmEmail(t.Context(), in); r.Applied() {
		t.Fatal("proof for old mailbox accepted")
	}
	f.Account.Email = "owner@example.test"
	if r := f.ConfirmEmail(t.Context(), in); !r.Applied() {
		t.Fatal("confirmation rejected", r.Code)
	}
	if r := f.ConfirmEmail(t.Context(), in); r.Applied() {
		t.Fatal("confirmation replay")
	}
}
func TestResetClearsPendingFactorProofsAcrossStores(t *testing.T) {
	for _, split := range []bool{false, true} {
		f, _ := verificationtest.New(t)
		if split {
			f, _ = verificationtest.NewSplit(t)
		}
		in := action.Input{UUID: "employee", Token: "session", Password: "proof"}
		f.Account.UUID, f.Account.Token, f.Account.Method, f.Account.Email, f.Account.Password = in.UUID, in.Token, "none", "e@example.test", in.Password
		f.Mail.Passwords = fakePasswordCheck{}
		admin := access.Principal{AccountID: "admin", UID: 100, AuthMethod: access.AuthBearer}
		f.AdminRoles = adminRole(false)
		if err := f.ResetEmployee(t.Context(), admin, 1, "reset"); err == nil {
			t.Fatal("wildcard or ordinary role reset employee")
		}
		f.AdminRoles = adminRole(true)
		if err := f.ResetEmployee(t.Context(), admin, admin.UID, "reset"); err == nil {
			t.Fatal("self reset")
		}
		pending := f.PrepareTOTP(t.Context(), in)
		if !pending.Applied() {
			t.Fatal(pending.Code)
		}
		if r := f.Mail.PrepareEnrollment(t.Context(), in); !r.Applied() {
			t.Fatal(r.Code)
		}
		in.Code = f.Capture.Code
		if err := f.ResetEmployee(t.Context(), admin, 1, "reset"); err != nil {
			t.Fatal(err)
		}
		if f.ConfirmEmail(t.Context(), in).Applied() {
			t.Fatal("pending email accepted after reset")
		}
		in.OTPAuth = pending.Data.OTPAuth
		uri, _ := url.Parse(in.OTPAuth)
		in.OTP, _ = totp.GenerateCode(uri.Query().Get("secret"), f.Now())
		if f.ConfirmTOTP(t.Context(), in).Applied() {
			t.Fatal("pending TOTP accepted after reset")
		}
		if err := f.ResetEmployee(t.Context(), admin, 1, "reset"); err != nil || f.Account.Revision != 1 {
			t.Fatal("duplicate reset", err, f.Account.Revision)
		}
	}
}

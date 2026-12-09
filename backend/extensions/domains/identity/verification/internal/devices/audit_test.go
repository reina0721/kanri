package devices_test

import (
	"context"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/devices"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/proof"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/verificationtest"
)

type auditCapture struct{ events []audit.Event }

func (c *auditCapture) Record(_ context.Context, e audit.Event) error {
	c.events = append(c.events, e)
	return audit.ErrUnconfirmed
}

func TestAuthenticatorAuditAttributesOnlyTheVerifiedSession(t *testing.T) {
	f, _ := verificationtest.New(t)
	capture := new(auditCapture)
	f.Audit = capture
	f.Account.UUID, f.Account.Token, f.Account.Email, f.Account.Method = "verified", "session", "fixture@example.test", "none"
	in := action.Input{UUID: "forged", Token: "no-session"}
	reply := f.ConfirmEmail(t.Context(), in)
	if reply.Applied() || len(capture.events) != 1 || capture.events[0].Actor != (audit.Reference{}) || capture.events[0].Object != (audit.Reference{}) {
		t.Fatal("unverified actor was attributed")
	}
	in.UUID, in.Token = f.Account.UUID, f.Account.Token
	f.Account.Password, in.Password = "correct", "correct"
	f.Mail.Passwords = fakePasswordCheck{}
	if !f.Mail.PrepareEnrollment(t.Context(), in).Applied() {
		t.Fatal("prepare email enrollment")
	}
	in.Code = f.Capture.Code
	reply = f.ConfirmEmail(t.Context(), in)
	if !reply.Applied() || len(capture.events) != 2 || capture.events[1] != (audit.Event{
		Action: audit.Define("verification.email.enable"), Actor: audit.UUID(in.UUID), Object: audit.Ref("account", in.UUID), Outcome: audit.Succeeded,
	}) {
		t.Fatal("missing verified enrollment fact", capture.events)
	}
	reply = f.ConfirmEmail(t.Context(), in)
	if reply.Applied() || len(capture.events) != 3 || capture.events[2].Outcome != audit.Denied || capture.events[2].Actor != audit.UUID(in.UUID) {
		t.Fatal("already enabled was counted as a new enrollment")
	}
}

type interruptedDeviceStore struct {
	devices.Repository
	verified bool
}

func (s interruptedDeviceStore) Session(context.Context, string, string) (api.FactorAccount, error) {
	if !s.verified {
		panic("interrupted fixture")
	}
	return api.FactorAccount{UUID: "verified", EmailLower: "owner@example.test"}, nil
}

type validEnrollmentProof struct{ api.FactorRepository }

func (validEnrollmentProof) ClaimEmail(context.Context, bool, string, string, time.Time, int, time.Duration) (api.EmailChallenge, error) {
	return api.EmailChallenge{Recipient: "owner@example.test", Code: "123456"}, nil
}
func (interruptedDeviceStore) ConfirmEmail(context.Context, api.FactorAccount, string, api.EmailChallenge, int64) error {
	panic("interrupted fixture")
}

func TestInterruptedFactorDecisionPreservesRecoveryAndAudit(t *testing.T) {
	in := action.Input{UUID: "untrusted-input", Token: "secret", Password: "password", Code: "123456"}
	create := func(s *devices.Actions, ctx context.Context) { s.ConfirmEmail(ctx, in) }
	for _, tc := range []struct {
		name, action string
		verified     bool
		run          func(*devices.Actions, context.Context)
	}{
		{"create session", "verification.email.enable", false, create},
		{"confirm session", "verification.totp.enable", false, func(s *devices.Actions, ctx context.Context) { s.ConfirmTOTP(ctx, in) }},
		{"delete session", "verification.email.disable", false, func(s *devices.Actions, ctx context.Context) { s.DeleteFactor(ctx, in, false) }},
		{"interrupted write", "verification.email.enable", true, create},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := new(auditCapture)
			s := devices.Actions{MailReadiness: &verificationtest.MailCapture{}, Devices: interruptedDeviceStore{verified: tc.verified}, Service: &proof.Service{Store: validEnrollmentProof{}, Audit: capture, Now: time.Now}}
			defer func() {
				if recovered := recover(); recovered != "interrupted fixture" {
					t.Fatal("caller did not receive original panic")
				}
				want := audit.Event{Action: audit.Define(tc.action), Outcome: audit.Failed}
				if tc.verified {
					want.Actor = audit.UUID("verified")
					want.Object = audit.Ref("account", "verified")
					want.Outcome = audit.Unconfirmed
				}
				if len(capture.events) != 1 || capture.events[0] != want {
					t.Fatal("wrong decision after interrupted callback", capture.events)
				}
			}()
			tc.run(&s, t.Context())
		})
	}
}

package email_test

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/verificationtest"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

func TestSendCodeTreatsEmptyAuthenticatorTypeAsNone(t *testing.T) {
	s, _ := verificationtest.New(t)
	s.Account.UUID = "acc-legacy"
	s.Account.Token = "sess-tok"
	s.Account.Email = "legacy@example.test"
	s.Account.Method = ""

	ctx := transport.BeginRequest(t.Context(), operation.Info{})
	reply := s.Mail.SendCode(ctx, action.Input{
		UUID:    s.Account.UUID,
		Token:   s.Account.Token,
		Purpose: "update-password",
	}, true)
	if reply.Code == action.MailAccountIncomplete {
		t.Fatalf("legacy account with empty authenticatorType must not fail with MailAccountIncomplete")
	}
	if reply.Code != action.Sent {
		t.Fatalf("expected Sent, got code=%v cause=%v", reply.Code, reply.Cause)
	}
}

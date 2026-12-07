package security

import (
	"encoding/json"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
)

func TestSecurityChangeAuditIsTiedToCommittedWrite(t *testing.T) {
	for _, code := range []ChangeCode{EmailChanged, PasswordChanged, PasswordRecovered} {
		change := Change{Code: code}
		if !change.Committed() || change.AuditOutcome() != audit.Succeeded {
			t.Fatalf("successful change %d lost its committed outcome", code)
		}
	}
	for _, tc := range []struct {
		change  Change
		outcome audit.Outcome
	}{
		{Change{Code: EmailOriginDenied, Disposition: fault.Rejected}, audit.Denied},
		{Change{Code: PasswordWriteFailed}, audit.Failed},
	} {
		if tc.change.Committed() || tc.change.AuditOutcome() != tc.outcome {
			t.Fatalf("change %d reported outcome %v", tc.change.Code, tc.change.AuditOutcome())
		}
	}
	for _, command := range []any{
		EmailChange{Old: "address", New: "new", Password: "secret", OldCode: "once", NewCode: "twice"},
		PasswordChange{Old: "old", New: "new", Code: "code"},
		PasswordRecovery{Email: "address", New: "password", Code: "code"},
	} {
		body, err := json.Marshal(command)
		if err != nil || string(body) != "{}" {
			t.Fatalf("%T exposed input fields in JSON", command)
		}
	}
}

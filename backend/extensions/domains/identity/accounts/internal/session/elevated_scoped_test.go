package session

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

func TestIssueElevatedBearerRejectsAllScopedTokens(t *testing.T) {
	s := Accounts{}
	for _, method := range []access.AuthMethod{access.AuthPAT, access.AuthServiceAccount} {
		out := s.IssueElevatedBearerWithCode(t.Context(), access.Principal{
			AccountID:  "acc-1",
			SessionID:  "sess-1",
			AuthMethod: method,
		}, "ValidPassword123!", "", api.SessionMeta{})
		if out.Status != ElevatedBearerInvalidInput {
			t.Fatalf("method=%s: expected ElevatedBearerInvalidInput, got %v", method, out.Status)
		}
	}
}

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
)

func TestScopedServiceAccountCannotCreateOrRevokeOtherPATs(t *testing.T) {
	h := Handlers{Responder: testResponder{}}
	saPrincipal := access.Principal{
		AccountID:  "sa:bot-1",
		TokenID:    "tok-self",
		AuthMethod: access.AuthServiceAccount,
		ScopeList:  "spaces:read",
	}

	recCreate := httptest.NewRecorder()
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/me/tokens", strings.NewReader(`{"name":"nested","scopes":["spaces:read"]}`))
	h.createMyToken(recCreate, reqCreate, saPrincipal)
	if recCreate.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for service account creating PAT, got %d", recCreate.Code)
	}

	recRevoke := httptest.NewRecorder()
	reqRevoke := httptest.NewRequest(http.MethodDelete, "/api/v1/me/tokens/tok-other", nil)
	reqRevoke.SetPathValue("tokenId", "tok-other")
	h.revokeMyToken(recRevoke, reqRevoke, saPrincipal)
	if recRevoke.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for service account revoking other token, got %d", recRevoke.Code)
	}
}

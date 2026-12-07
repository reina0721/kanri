package api_test

import (
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	"testing"
)

func TestClaimsRejectInvalidCodeBeforeMongoStartup(t *testing.T) {
	c, err := invitations.BindClaim(nil)
	if err != nil {
		t.Fatal(err)
	}
	var claim api.Claims = c
	if ok, err := claim.Available(t.Context(), "not-an-invite"); err != nil || ok {
		t.Fatal(ok, err)
	}
}

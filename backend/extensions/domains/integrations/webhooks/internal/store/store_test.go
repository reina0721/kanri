package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/api"
)

type testACL struct {
	allowSpace string
}

func (a testACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	if in.SpaceID == a.allowSpace {
		return ACLDecision{Capabilities: []string{"manage_acl"}}, nil
	}
	return ACLDecision{}, nil
}

func TestMatchesEventPatterns(t *testing.T) {
	if !matchesEvent([]string{"node.*"}, "node.created") {
		t.Fatalf("expected prefix wildcard match")
	}
	if matchesEvent([]string{"node.*"}, "acl.changed") {
		t.Fatalf("unexpected match for non-matching prefix")
	}
	if !matchesEvent([]string{"*"}, "approval.approved") {
		t.Fatalf("expected star wildcard match")
	}
}

func TestListWithFilterAuthorizationAndValidation(t *testing.T) {
	ctx := t.Context()
	router := memstore.NewRouter(memstore.New("webhooks-store-test"), nil)
	st := New(Deps{
		Handle: router.For(OwnerID),
		ACL:    testACL{allowSpace: "sp-1"},
	})
	super := api.Actor{AccountID: "admin", SuperAdmin: true}
	spaceMgr := api.Actor{AccountID: "mgr", SuperAdmin: false}

	if _, err := st.Create(ctx, api.CreateInput{Name: "Global", URL: "https://example.com/g", Actor: super}); err != nil {
		t.Fatalf("create global: %v", err)
	}
	if _, err := st.Create(ctx, api.CreateInput{SpaceID: "sp-1", Name: "Space1", URL: "https://example.com/s1", Actor: spaceMgr}); err != nil {
		t.Fatalf("create space1: %v", err)
	}

	// Non-superadmin cannot list global, all, or cross-space scopes.
	for _, flt := range []api.ListFilter{
		{},
		{Scope: api.ScopeGlobal},
		{Scope: api.ScopeAll},
		{Scope: api.ScopeSpace},
		{Scope: api.ScopeSpace, SpaceID: "sp-other"},
		{Scope: "unknown"},
	} {
		if _, err := st.ListWithFilter(ctx, flt, spaceMgr); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("ListWithFilter(%+v) as non-superadmin = %v, want ErrForbidden", flt, err)
		}
	}

	// Space manager can list their own space.
	own, err := st.ListWithFilter(ctx, api.ListFilter{Scope: api.ScopeSpace, SpaceID: "sp-1"}, spaceMgr)
	if err != nil || len(own) != 1 || own[0].Name != "Space1" {
		t.Fatalf("ListWithFilter own space = %+v, %v", own, err)
	}

	// SuperAdmin gets ErrInvalidInput for unsupported scope.
	if _, err := st.ListWithFilter(ctx, api.ListFilter{Scope: "bogus"}, super); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bogus scope, got %v", err)
	}
}

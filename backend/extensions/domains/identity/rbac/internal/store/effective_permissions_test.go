package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

type permissionAccount struct {
	AccountDirectory
	exists      bool
	canonicalID string
}

func (a *permissionAccount) ByAccountID(_ context.Context, id string) (AccountSummary, bool, error) {
	if a.canonicalID != "" {
		id = a.canonicalID
	}
	return AccountSummary{AccountID: id, Roles: []string{SuperAdminRoleName}}, a.exists, nil
}

func TestEffectivePermissionsReadCurrentAssignmentsAndAccount(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	account := &permissionAccount{exists: true}
	r := RBAC{Handle: memstore.NewRouter(st, nil).For(OwnerID), Accounts: account}
	for _, role := range []roleDoc{
		{Name: SuperAdminRoleName, Permissions: []string{"*"}},
		{Name: "editor", Permissions: []string{"edit"}},
	} {
		if err := st.Collection(rbacRoles).Insert(ctx, role); err != nil {
			t.Fatal(err)
		}
	}
	check := func(ctx context.Context, want []string, admin bool) {
		t.Helper()
		got, err := r.GetAccountEffectivePermissions(ctx, "account")
		if err != nil || !slices.Equal(got.Permissions, want) || got.IsSuperAdmin != admin {
			t.Fatalf("effective permissions %+v, error %v", got, err)
		}
	}
	check(ctx, []string{"*"}, true)
	if err := st.Collection(rbacAssignments).Insert(ctx, roleAssignmentDoc{AccountID: "account", RoleName: "editor"}); err != nil {
		t.Fatal(err)
	}
	check(ctx, []string{"edit"}, false)
	if _, err := st.Collection(rbacRoles).UpdateOne(ctx, datastore.Eq("roleName", "editor"), datastore.NewUpdate().Set("apiPathPermissions", []string{"read"})); err != nil {
		t.Fatal(err)
	}
	if err := st.WithinTx(ctx, func(tx context.Context) error {
		check(tx, []string{"read"}, false)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	account.canonicalID = "account"
	if err := st.Collection(rbacAssignments).Insert(ctx, roleAssignmentDoc{AccountID: "alias", RoleName: SuperAdminRoleName}); err != nil {
		t.Fatal(err)
	}
	aliased, err := r.GetAccountEffectivePermissions(ctx, "alias")
	if err != nil || aliased.AccountID != "account" || aliased.IsSuperAdmin || !slices.Equal(aliased.Permissions, []string{"read"}) {
		t.Fatalf("canonical account permissions %+v, error %v", aliased, err)
	}
	account.exists = false
	if _, err := r.GetAccountEffectivePermissions(ctx, "account"); !errors.Is(err, api.ErrAbsent) {
		t.Fatalf("removed account with existing assignment: %v", err)
	}
}

package httpapi

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
)

type capturePermCheck struct {
	checkedPerm string
	allow       bool
}

func (c *capturePermCheck) AllowedPermission(_ context.Context, _ access.Principal, permission string) (bool, error) {
	c.checkedPerm = permission
	return c.allow, nil
}

func TestIsSuperAdminChecksOverrideACLPermission(t *testing.T) {
	pc := &capturePermCheck{allow: true}
	h := Handlers{PermCheck: pc}
	p := access.Principal{AccountID: "admin-1", AuthMethod: access.AuthCookie}
	if !h.isSuperAdmin(context.Background(), p) {
		t.Fatalf("expected isSuperAdmin true")
	}
	if pc.checkedPerm != "admin.spaces.override-acl" {
		t.Fatalf("checked permission = %q, want %q", pc.checkedPerm, "admin.spaces.override-acl")
	}
	// Scoped token (PAT / OAuth2 SA) must never be superAdmin.
	pc.checkedPerm = ""
	if h.isSuperAdmin(context.Background(), access.Principal{AccountID: "sa-1", AuthMethod: access.AuthServiceAccount}) {
		t.Fatalf("expected scoped OAuth2 token not to be superAdmin")
	}
	if pc.checkedPerm != "" {
		t.Fatalf("expected PermCheck not called for scoped token, got %q", pc.checkedPerm)
	}
}

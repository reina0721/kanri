package access_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
)

func TestSessionResolverAndPermissionCheck(t *testing.T) {
	ctx := t.Context()
	want := access.Principal{AccountID: "0194a1b2-0000-7000-8000-000000000001", UID: 42, SessionID: "sess-1", AuthMethod: access.AuthBearer}
	resolver := access.SessionResolver(func(got context.Context, raw string) (access.Principal, bool, error) {
		if got != ctx || raw != "opaque-token" {
			return access.Principal{}, false, nil
		}
		return want, true, nil
	})
	closed := errors.New("permission store unavailable")
	perm := access.PermissionCheck(func(got context.Context, p access.Principal, code string) (bool, error) {
		if got != ctx {
			return false, errors.New("wrong context")
		}
		if p.AccountID == want.AccountID && code == "admin.secrets.read" {
			return true, nil
		}
		return false, closed
	})

	p, ok, err := resolver(ctx, "opaque-token")
	if err != nil || !ok || p != want {
		t.Fatalf("unexpected resolver result: p=%+v ok=%v err=%v", p, ok, err)
	}
	if ok, err := perm(ctx, p, "admin.secrets.read"); !ok || err != nil {
		t.Fatalf("expected permission granted, got ok=%v err=%v", ok, err)
	}
	if ok, err := perm(ctx, access.Principal{}, "admin.secrets.read"); ok || !errors.Is(err, closed) {
		t.Fatalf("expected error on missing principal, got ok=%v err=%v", ok, err)
	}
}

package rbac

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

type descriptorSink struct{ got storage.DomainDescriptor }

func (s *descriptorSink) AddDescriptor(d storage.DomainDescriptor) error { s.got = d; return nil }

type accountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

type stubDirectory struct{}

func (stubDirectory) ByAccountID(_ context.Context, id string) (accountSummary, bool, error) {
	return accountSummary{AccountID: id, Roles: []string{"admin"}}, true, nil
}
func (stubDirectory) ByUID(context.Context, int64) (accountSummary, bool, error) {
	return accountSummary{}, false, nil
}
func (stubDirectory) BatchByAccountIDs(context.Context, []string) (map[string]accountSummary, error) {
	return map[string]accountSummary{}, nil
}
func (stubDirectory) BatchByUIDs(context.Context, []int64) (map[int64]accountSummary, error) {
	return map[int64]accountSummary{}, nil
}

type unavailableHandle struct{ owner string }

func (h unavailableHandle) OwnerID() string { return h.owner }
func (h unavailableHandle) StoreID() string { return "offline" }
func (h unavailableHandle) Store() (datastore.Store, error) {
	return nil, datastore.ErrUnavailable
}
func (h unavailableHandle) OnSwitch(func()) func() { return func() {} }

type unavailableRouter struct{}

func (unavailableRouter) For(ownerID string) datastore.Handle {
	return unavailableHandle{owner: ownerID}
}
func (unavailableRouter) StoreByID(string) (datastore.Store, bool) { return nil, false }
func (unavailableRouter) SameStore(...string) bool                 { return true }
func (unavailableRouter) WithinCoLocatedTx(context.Context, []string, func(context.Context) error) error {
	return datastore.ErrUnavailable
}

func TestSetupDeclaresDescriptorAndPermissionUsesRouter(t *testing.T) {
	var s descriptorSink
	if err := RegisterSetup(SetupInputs{Descriptors: &s}); err != nil || s.got.OwnerID != "domains.rbac" || s.got.Order != 10 || s.got.Group != "identity" || s.got.Prepare == nil {
		t.Fatalf("wrong passive descriptor: %+v err=%v", s.got, err)
	}
	pathsOut, err := OpenPath(PermissionInputs{
		Router:   unavailableRouter{},
		Accounts: stubDirectory{},
	})
	if err != nil {
		t.Fatal(err)
	}
	paths := pathsOut.EffectivePaths
	selected := &observedPaths{EffectivePaths: paths}
	p, err := RegisterDecision(DecisionInputs{Paths: selected})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := p.AllowedPermission(t.Context(), access.Principal{AccountID: "actor"}, "admin.rbac.roles.read")
	if ok || !selected.called || !errors.Is(err, datastore.ErrUnavailable) {
		t.Fatalf("wrong permission result ok=%v called=%v err=%v", ok, selected.called, err)
	}
}

type observedPaths struct {
	EffectivePaths
	called bool
}

func (s *observedPaths) LookupPermission(ctx context.Context, principal access.Principal, perm string) (bool, error) {
	s.called = principal.AccountID == "actor"
	return s.EffectivePaths.LookupPermission(ctx, principal, perm)
}

var _ func(RouteInputs) (MyPermissionsProvider, error) = RegisterRoutes

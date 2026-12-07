package rbac

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type sink struct{ got dbconn.Preparation }

func (s *sink) AddSetup(v dbconn.Preparation) error { s.got = v; return nil }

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

func TestSetupWaitsForMongoAndPermissionUsesDirectory(t *testing.T) {
	var s sink
	if err := RegisterSetup(SetupInputs{Setups: &s}); err != nil || s.got.ID != "rbac" || s.got.Order != 10 || s.got.Suborder != 0 || s.got.Ensure == nil {
		t.Fatal("wrong passive setup", err)
	}
	client, err := mongo.Connect()
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	paths, err := OpenPath(PermissionInputs{
		Database: mongoadapters.ForDatabase(client.Database("permission_test")).Connection(),
		Accounts: stubDirectory{},
	})
	if err != nil {
		t.Fatal(err)
	}
	selected := &observedPaths{EffectivePaths: paths}
	p, err := RegisterDecision(DecisionInputs{Paths: selected})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := p.AllowedPermission(t.Context(), access.Principal{AccountID: "actor"}, "admin.rbac.roles.read")
	if ok || !selected.called || !errors.Is(err, mongo.ErrClientDisconnected) {
		t.Fatal("wrong permission result", err)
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

var _ func(RouteInputs) error = RegisterRoutes

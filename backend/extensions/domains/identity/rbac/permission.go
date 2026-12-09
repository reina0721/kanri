package rbac

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type EffectivePaths interface {
	IsBuiltinSuperAdmin(context.Context, string) (bool, error)
	internal.Lookup
	store.CacheInvalidator
}
type DecisionInputs struct{ Paths EffectivePaths }

func RegisterDecision(in DecisionInputs) (result api.Permission, err error) {
	return internal.Decision{Roles: in.Paths}, nil
}

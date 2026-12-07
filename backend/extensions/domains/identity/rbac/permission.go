package rbac

import (
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type EffectivePaths interface {
	internal.Lookup
	store.CacheInvalidator
}
type DecisionInputs struct{ Paths EffectivePaths }

func RegisterDecision(in DecisionInputs) (result api.Permission, err error) {
	return internal.Decision{Roles: in.Paths}, nil
}

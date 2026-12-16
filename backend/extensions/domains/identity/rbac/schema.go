package rbac

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/config"
)

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.rbac.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

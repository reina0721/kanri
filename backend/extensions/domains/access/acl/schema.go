package acl

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/config"
)

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.acl.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

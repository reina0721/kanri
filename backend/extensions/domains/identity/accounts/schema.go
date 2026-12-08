package accounts

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.accounts.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(credentials.LoginSecuritySchema())
}

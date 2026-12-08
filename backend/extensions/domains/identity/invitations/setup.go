package invitations

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetups(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.invitations.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.invitations.schema requires runtimecfg schema receiver")
	}
	return in.Schemas.AddSchema(store.SchemaSpec())
}

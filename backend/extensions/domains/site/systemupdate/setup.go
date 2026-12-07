package systemupdate

import (
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetups(in SetupInputs) error {
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

package verification

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

type InspectionInputs struct {
	Router datastore.Router
	Out    port.InspectionSink
}

func RegisterIndexInspections(in InspectionInputs) error {
	if in.Router == nil {
		return errors.New("domains.verification.index-inspections requires datastore router")
	}
	return in.Out.AddInspection(storage.Inspection(in.Router.For(store.OwnerID)))
}

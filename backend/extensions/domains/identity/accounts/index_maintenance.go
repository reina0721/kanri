package accounts

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
)

type InspectionInputs struct {
	Router datastore.Router
	Out    port.InspectionSink
}

func RegisterIndexInspections(in InspectionInputs) error {
	var handle datastore.Handle
	if in.Router != nil {
		handle = in.Router.For(store.OwnerID)
	}
	return in.Out.AddInspection(storage.Inspection(handle))
}

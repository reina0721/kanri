package systemupdate

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/store"
)

type InspectionInputs struct {
	Router datastore.Router
	Out    port.InspectionSink
}

func RegisterIndexInspections(in InspectionInputs) error {
	return in.Out.AddInspection(maintenance.Inspection(in.Router.For(store.OwnerID)))
}

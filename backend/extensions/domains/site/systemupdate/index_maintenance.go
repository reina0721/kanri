package systemupdate

import (
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type InspectionInputs struct {
	Connection dbconn.Connection
	Out        port.InspectionSink
}

func RegisterIndexInspections(in InspectionInputs) error {
	return in.Out.AddInspection(maintenance.Inspection(in.Connection))
}

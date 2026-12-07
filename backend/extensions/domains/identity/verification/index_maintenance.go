package verification

import (
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type InspectionInputs struct {
	Connection dbconn.Connection
	Out        port.InspectionSink
}

func RegisterIndexInspections(in InspectionInputs) error {
	return in.Out.AddInspection(storage.Inspection(in.Connection))
}

package accounts

import (
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type RepairSink interface{ AddRepair(port.Repair) error }
type RepairInputs struct {
	Connection dbconn.Connection
	Out        RepairSink
}

func RegisterRepair(in RepairInputs) error {
	action, err := storage.Repair(in.Connection)
	if err != nil {
		return err
	}
	return in.Out.AddRepair(action)
}

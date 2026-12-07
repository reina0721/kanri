package accounts

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
)

type RepairSink interface{ AddRepair(port.Repair) error }

type RepairInputs struct {
	Router datastore.Router
	Out    RepairSink
}

func RegisterRepair(in RepairInputs) error {
	var handle datastore.Handle
	if in.Router != nil {
		handle = in.Router.For(store.OwnerID)
	}
	action, err := storage.Repair(handle)
	if err != nil {
		return err
	}
	return in.Out.AddRepair(action)
}

package accounts

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	storage "github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
)

type RetentionInputs struct {
	Router  datastore.Router
	Reports port.RetentionSink
}

func RegisterRetention(in RetentionInputs) error {
	var handle datastore.Handle
	if in.Router != nil {
		handle = in.Router.For(store.OwnerID)
	}
	return in.Reports.AddReport(storage.Retention(handle))
}

package verification

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/factor"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
)

type AccountState = store.Accounts

type FactorStorageInputs struct {
	Router  datastore.Router
	Factors AccountState
	Waiter  clock.Waiter
}

func BindFactorStorage(in FactorStorageInputs) (repo api.FactorStorage, err error) {
	return factor.New(in.Router, in.Factors).WithDelivery(in.Waiter, nil), nil
}

type MailStorageInputs struct {
	Router datastore.Router
	Waiter clock.Waiter
}

func BindDeliveryStore(in MailStorageInputs) (delivery api.DeliveryStorage, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.verification.committed-delivery requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	return factor.New(in.Router, nil).WithDelivery(in.Waiter, statement.New(handle)), nil
}

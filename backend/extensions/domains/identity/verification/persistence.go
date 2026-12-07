package verification

import (
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/factor"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/statement"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type AccountState = store.Accounts
type Connection = dbconn.Connection

type FactorStorageInputs struct {
	Database     Connection
	Transactions transaction.Transactor
	Factors      AccountState
	Waiter       clock.Waiter
}

func BindFactorStorage(in FactorStorageInputs) (repo api.FactorStorage, err error) {
	return factor.New(in.Database, in.Transactions, in.Factors).WithDelivery(in.Waiter, nil), nil
}

type MailStorageInputs struct {
	Database     Connection
	Transactions transaction.Transactor
	Waiter       clock.Waiter
}

func BindDeliveryStore(in MailStorageInputs) (delivery api.DeliveryStorage, err error) {
	return factor.New(in.Database, in.Transactions, nil).WithDelivery(in.Waiter, statement.New(in.Database)), nil
}

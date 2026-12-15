package verification

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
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

type CleanupInputs struct {
	Router  datastore.Router
	Cleanup content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil || in.Cleanup == nil {
		return errors.New("domains.verification.cleanup requires datastore router and cleanup sink")
	}
	handle := in.Router.For(store.OwnerID)
	clean := func(ctx context.Context, accountID string) error {
		if accountID == "" {
			return nil
		}
		st, err := handle.Store()
		if err != nil {
			return err
		}
		if _, err := st.Collection(store.ColTOTP).DeleteMany(ctx, datastore.Eq("UUID", accountID)); err != nil {
			return err
		}
		if _, err := st.Collection(store.ColFactorEmail).DeleteMany(ctx, datastore.Eq("uuid", accountID)); err != nil {
			return err
		}
		if _, err := st.Collection(store.ColMagicLink).DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
			return err
		}
		return nil
	}
	return in.Cleanup.AddCleanupHook(content.CleanupHook{
		ID:               "verification",
		AnonymizeAccount: clean,
		PurgeAccount:     clean,
	})
}

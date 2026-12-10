package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
)

type failingReadBatchStore struct {
	datastore.Store
	batchErr error
}

func (f failingReadBatchStore) ExecuteReadBatch(context.Context, []datastore.ReadOp) error {
	return f.batchErr
}

var _ datastore.ReadBatcher = failingReadBatchStore{}

type stubProfileHandle struct{ st datastore.Store }

func (h stubProfileHandle) OwnerID() string                 { return OwnerID }
func (h stubProfileHandle) StoreID() string                 { return "profiles-fail" }
func (h stubProfileHandle) Store() (datastore.Store, error) { return h.st, nil }
func (h stubProfileHandle) OnSwitch(func()) func()          { return func() {} }

func TestProfilesGetMePropagatesReadBatchError(t *testing.T) {
	sentinel := errors.New("primary connection reset")
	ops := &OperationsStore{
		Handle: stubProfileHandle{
			st: failingReadBatchStore{
				Store:    memstore.New("profiles-fail"),
				batchErr: sentinel,
			},
		},
	}

	_, _, err := ops.GetMe(context.Background(), "acc-1")
	if !errors.Is(err, sentinel) {
		t.Fatalf("P1-17 regression: expected ReadBatch error %v, got %v (must not misreport ErrNotFound=%v)", sentinel, err, errors.Is(err, api.ErrNotFound))
	}
}

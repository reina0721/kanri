package store

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
)

type profileReadGate struct {
	datastore.Store
	AccountsDirectory
	started chan string
	release chan struct{}
}

func (g *profileReadGate) ByAccountID(ctx context.Context, id string) (AccountSummary, bool, error) {
	g.started <- "account"
	<-g.release
	return AccountSummary{AccountID: id, Email: "reader@example.test"}, true, nil
}

func (g *profileReadGate) Collection(name string) datastore.Collection {
	return profileReadCollection{g.Store.Collection(name), name, g}
}

type profileReadCollection struct {
	datastore.Collection
	name string
	gate *profileReadGate
}

func (c profileReadCollection) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	c.gate.started <- c.name
	<-c.gate.release
	return c.Collection.FindOne(ctx, filter, out, opts...)
}

func TestGetMeIndependentReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := memstore.New("data")
		if err := st.Collection(colUserInfos).Insert(t.Context(), infoDoc{UUID: "id", Username: "reader"}); err != nil {
			t.Fatal(err)
		}
		gate := &profileReadGate{Store: st, started: make(chan string, 3), release: make(chan struct{})}
		s := OperationsStore{Handle: memstore.NewRouter(gate, nil).For(OwnerID), Accounts: gate}
		type result struct {
			profile  api.Profile
			settings api.Settings
			err      error
		}
		done := make(chan result, 1)
		go func() {
			profile, settings, err := s.GetMe(t.Context(), "id")
			done <- result{profile, settings, err}
		}()
		synctest.Wait()
		started := len(gate.started)
		close(gate.release)
		got := <-done
		if started != 3 || got.err != nil || got.profile.Email != "reader@example.test" || got.profile.Username != "reader" || got.settings.Timezone != "UTC" || got.settings.EditorMode != "wysiwyg" {
			t.Fatalf("started %d independent reads, result %+v", started, got)
		}
	})
}

func TestGetMeMissingProfileInsideTransaction(t *testing.T) {
	st := memstore.New("data")
	s := OperationsStore{Handle: memstore.NewRouter(st, nil).For(OwnerID)}
	err := st.WithinTx(t.Context(), func(tx context.Context) error {
		_, _, err := s.GetMe(tx, "absent")
		return err
	})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing profile: %v", err)
	}
}

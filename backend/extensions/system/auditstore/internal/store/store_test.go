package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

type staticHandle struct{ ds datastore.Store }

func (h staticHandle) OwnerID() string                 { return OwnerID }
func (h staticHandle) Store() (datastore.Store, error) { return h.ds, nil }
func (h staticHandle) StoreID() string                 { return h.ds.ID() }
func (h staticHandle) OnSwitch(func()) func()          { return func() {} }

func fact(n int) audit.Fact {
	return audit.Fact{ID: fmt.Sprintf("%032x", n), CorrelationID: strings.Repeat("a", 32), Action: "secrets.read", Actor: audit.UUID("owner").String(), Outcome: "succeeded", OccurredAt: time.Now().UTC().Truncate(time.Millisecond)}
}

type unavailable struct{}

func (unavailable) put(context.Context, audit.Fact) error {
	return errors.New("synthetic secret error")
}

func local(t *testing.T, cfg Settings, where destination, log *slog.Logger) *Store {
	t.Helper()
	j, err := openJournal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, log, nil)
	s.primary = where
	s.journal = j
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	startWriter(t, s)
	return s
}

func startWriter(t *testing.T, s *Store) {
	t.Helper()
	worker, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = s.RunJournal(worker) }()
	t.Cleanup(func() { stop(); <-done })
}

func TestJournalRecovery(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("audit-recovery")
	p := &primary{handle: staticHandle{ds: ds}, days: 30}
	cfg := Settings{Database: "audit_recovery", Journal: filepath.Join(mongotest.PrivateDir(t), "retry.db"), Capacity: 2, Days: 30}
	var out bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&out, nil))
	s := local(t, cfg, unavailable{}, log)
	one, two, three := fact(1), fact(2), fact(3)
	one.OccurredAt = one.OccurredAt.AddDate(-1, 0, 0)
	for _, f := range []audit.Fact{one, one, two} {
		if err := s.Store(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Store(ctx, three); !errors.Is(err, audit.ErrUnconfirmed) {
		t.Fatal("full journal issued confirmation")
	}
	if err := s.Store(ctx, three); !errors.Is(err, audit.ErrUnconfirmed) {
		t.Fatal("second full journal issued confirmation")
	}
	if strings.Count(out.String(), "audit journal full") != 1 || strings.Count(out.String(), "audit fact queued") != 1 || strings.Contains(out.String(), "synthetic secret") || strings.Contains(out.String(), one.ID) {
		t.Fatal("unsafe or missing capacity transition alarm")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = local(t, cfg, p, log)
	batch, err := s.journal.batch("", 10)
	if err != nil || len(batch) != 2 || !batch[0].fact.OccurredAt.Equal(one.OccurredAt) {
		t.Fatal("restart lost pending fact")
	}
	// Confirm on the datastore but lose the response before deleting the journal entry.
	if err := p.put(ctx, one); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = local(t, cfg, p, log)
	if _, err := s.replay(ctx, ""); err != nil {
		t.Fatal(err)
	}
	rows, err := s.journal.batch("", 10)
	if err != nil || len(rows) != 0 {
		t.Fatal("acknowledged records remained pending")
	}
	col := ds.Collection(factsCollection)
	if n, err := col.Count(ctx, datastore.All()); err != nil || n != 2 {
		t.Fatalf("replay count = (%d, %v), want 2", n, err)
	}
	var saved document
	ok, err := col.FindOne(ctx, datastore.Eq("_id", one.ID), &saved)
	if err != nil || !ok || !saved.Occurred.Equal(one.OccurredAt) || !saved.Expires.Equal(saved.Confirmed.AddDate(0, 0, 30)) || saved.Confirmed.Before(time.Now().Add(-time.Minute)) {
		t.Fatal("retention shortened while pending")
	}
	conflict := one
	conflict.Outcome = "denied"
	if err := s.Store(ctx, conflict); !errors.Is(err, audit.ErrUnconfirmed) {
		t.Fatal("collision was acknowledged")
	}
	if err := s.Store(ctx, three); err != nil {
		t.Fatal(err)
	}
	if n, err := col.Count(ctx, datastore.All()); err != nil || n != 3 {
		t.Fatal("recovery did not restore admission")
	}
}

func TestTransactionReplay(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("audit-tx")
	cfg := Settings{Database: "audit_tx", Journal: filepath.Join(mongotest.PrivateDir(t), "audit.db"), Capacity: 3, Days: 30}
	s := local(t, cfg, &primary{handle: staticHandle{ds: ds}, days: 30}, nil)

	rollback := errors.New("synthetic business rollback")
	f := fact(41)
	write := func(txCtx context.Context) error {
		if err := ds.Collection("business").Insert(txCtx, map[string]any{"_id": 41}); err != nil {
			return err
		}
		return s.Store(txCtx, f)
	}
	err := ds.WithinTx(ctx, func(txCtx context.Context) error {
		if err := write(txCtx); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("unexpected transaction result: %v", err)
	}
	for _, name := range []string{factsCollection, "business"} {
		if n, err := ds.Collection(name).Count(ctx, datastore.All()); err != nil || n != 0 {
			t.Fatalf("rollback left persistent data in %s: n=%d err=%v", name, n, err)
		}
	}
	err = ds.WithinTx(ctx, func(txCtx context.Context) error {
		if err := write(txCtx); err != nil {
			return err
		}
		return s.Store(txCtx, f)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{factsCollection, "business"} {
		if n, err := ds.Collection(name).Count(ctx, datastore.All()); err != nil || n != 1 {
			t.Fatalf("committed transaction missing data in %s: n=%d err=%v", name, n, err)
		}
	}

	s.primary = txLabeledFailure{ds: ds}
	err = ds.WithinTx(ctx, func(txCtx context.Context) error {
		return s.Store(txCtx, fact(42))
	})
	var cause transientErr
	if !errors.Is(err, audit.ErrUnconfirmed) || !errors.As(err, &cause) || !cause.transient || strings.Contains(err.Error(), "private") {
		t.Fatalf("strong failure lost retry cause or leaked text: %v", err)
	}
	pending, err := s.journal.batch("", 10)
	if err != nil || len(pending) != 0 {
		t.Fatal("failed transaction wrote a journal item")
	}
}

type transientErr struct {
	transient bool
	secret    string
}

func (e transientErr) Error() string { return e.secret }

type txLabeledFailure struct{ ds datastore.Store }

func (txLabeledFailure) put(context.Context, audit.Fact) error {
	return transientErr{transient: true, secret: "synthetic-private-text"}
}

func (f txLabeledFailure) inTx(ctx context.Context) bool {
	return f.ds.InTx(ctx)
}

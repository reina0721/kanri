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
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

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

func testJournalRecovery(t *testing.T, ctx context.Context, db *mongo.Database) {
	coll := db.Collection(factsCollection, options.Collection().SetWriteConcern(writeconcern.Majority()))
	p := &primary{facts: coll, days: 30}
	cfg := Settings{Database: db.Name(), Journal: filepath.Join(mongotest.PrivateDir(t), "retry.db"), Capacity: 2, Days: 30}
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
	// Confirm on the server but lose the response before deleting the journal entry.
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
	if n, err := coll.CountDocuments(ctx, bson.M{}); err != nil || n != 2 {
		t.Fatal("replay duplicated a fact")
	}
	var saved document
	if err := coll.FindOne(ctx, bson.M{"_id": one.ID}).Decode(&saved); err != nil || !saved.Occurred.Equal(one.OccurredAt) || !saved.Expires.Equal(saved.Confirmed.AddDate(0, 0, 30)) || saved.Confirmed.Before(time.Now().Add(-time.Minute)) {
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
	if n, err := coll.CountDocuments(ctx, bson.M{}); err != nil || n != 3 {
		t.Fatal("recovery did not restore admission")
	}
}
func testTransactionReplay(t *testing.T, ctx context.Context, db *mongo.Database) {
	coll := db.Collection(factsCollection)
	if err := db.Client().Database("business_fixture").CreateCollection(ctx, "business"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCollection(ctx, factsCollection); err != nil {
		t.Fatal(err)
	}
	cfg := Settings{Database: db.Name(), Journal: filepath.Join(mongotest.PrivateDir(t), "audit.db"), Capacity: 3, Days: 30}
	s := local(t, cfg, &primary{facts: coll, days: 30}, nil)
	sess, err := db.Client().StartSession()
	if err != nil {
		t.Fatal(err)
	}
	defer sess.EndSession(ctx)
	rollback := errors.New("synthetic business rollback")
	f := fact(41)
	write := func(ctx context.Context) error {
		if _, err := db.Client().Database("business_fixture").Collection("business").InsertOne(ctx, bson.M{"_id": 41}); err != nil {
			return err
		}
		return s.Store(ctx, f)
	}
	_, err = sess.WithTransaction(ctx, func(tx context.Context) (any, error) {
		if err := write(tx); err != nil {
			return nil, err
		}
		return nil, rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal("unexpected transaction result")
	}
	for _, c := range []*mongo.Collection{coll, db.Client().Database("business_fixture").Collection("business")} {
		if n, err := c.CountDocuments(ctx, bson.M{}); err != nil || n != 0 {
			t.Fatal("rollback left persistent data")
		}
	}
	_, err = sess.WithTransaction(ctx, func(tx context.Context) (any, error) {
		if err := write(tx); err != nil {
			return nil, err
		}
		return nil, s.Store(tx, f)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []*mongo.Collection{coll, db.Client().Database("business_fixture").Collection("business")} {
		if n, err := c.CountDocuments(ctx, bson.M{}); err != nil || n != 1 {
			t.Fatal("committed transaction missing data")
		}
	}
	s.primary = labeledFailure{}
	if err := sess.StartTransaction(); err != nil {
		t.Fatal(err)
	}
	tx := mongo.NewSessionContext(ctx, sess)
	var cause mongo.CommandError
	if err := s.Store(tx, fact(42)); !errors.Is(err, audit.ErrUnconfirmed) || !errors.As(err, &cause) || !cause.HasErrorLabel("TransientTransactionError") || strings.Contains(err.Error(), "private") {
		t.Fatal("strong failure lost driver retry information")
	}
	if err := sess.AbortTransaction(ctx); err != nil {
		t.Fatal(err)
	}
	s.primary = unavailable{}
	_, err = sess.WithTransaction(ctx, func(tx context.Context) (any, error) { return nil, s.Store(tx, fact(42)) })
	if err == nil {
		t.Fatal("strong transaction received a journal confirmation")
	}
	pending, err := s.journal.batch("", 10)
	if err != nil || len(pending) != 0 {
		t.Fatal("rollback wrote a journal item")
	}
}

type labeledFailure struct{}

func (labeledFailure) put(context.Context, audit.Fact) error {
	return mongo.CommandError{Code: 91, Message: "synthetic-private-text", Labels: []string{"TransientTransactionError"}}
}

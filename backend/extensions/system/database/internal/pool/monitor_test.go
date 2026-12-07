package pool

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/setup"
	"github.com/reina0721/kanri/backend/kernel/operation"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
)

type sampleKey struct{ signal, operation, outcome string }
type mongoRecorder struct {
	telemetry.Observer
	mu                     sync.Mutex
	samples                map[sampleKey]int
	active, started, ended int
	lastEnd                error
}

func (r *mongoRecorder) Record(_ context.Context, s telemetry.Sample) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.samples[sampleKey{s.Signal, s.Operation, s.Outcome}]++
}

func (r *mongoRecorder) Active(_ context.Context, signal string, delta int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if signal != "database.checkout" {
		panic("unexpected signal")
	}
	r.active += int(delta)
}

func (r *mongoRecorder) Start(ctx context.Context, name string) (context.Context, func(error)) {
	if name != "database.transaction" {
		panic("unexpected span")
	}
	r.mu.Lock()
	r.started++
	r.mu.Unlock()
	return ctx, func(e error) { r.mu.Lock(); defer r.mu.Unlock(); r.ended++; r.lastEnd = e }
}

func TestOptionalMongoObservationOnReplicaSet(t *testing.T) {
	cfg := testConfig(t)
	if opts := New(cfg, &setup.Collection{}).options(); opts.PoolMonitor != nil || opts.Monitor != nil {
		t.Fatal("unobserved client installed a driver hook")
	}
	rec := &mongoRecorder{samples: map[sampleKey]int{}}
	p := NewObserved(cfg, &setup.Collection{}, rec)
	app := appFor(t, p)
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	db := p.Database()
	defer func() {
		if err := db.Drop(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	if err := p.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	const private = "private-fixture-bson"
	if _, err := db.Collection(private).InsertOne(t.Context(), bson.M{"_id": 1}); err != nil {
		t.Fatal(err)
	}
	info := operation.Info{Owner: "videos", Name: "review", CorrelationID: operation.NewCorrelationID()}
	ctx := operation.With(t.Context(), info)
	if err := p.Within(ctx, func(tx context.Context) error {
		if got, _ := operation.From(tx); got != info {
			t.Fatal("transaction replaced the domain operation")
		}
		return p.Within(tx, func(nested context.Context) error {
			return db.Collection(private).FindOne(nested, bson.M{"_id": 1}).Err()
		})
	}); err != nil {
		t.Fatal(err)
	}
	original := errors.New(private)
	if err := p.Within(ctx, func(context.Context) error { return original }); err != original {
		t.Fatal("transaction replaced the caller error")
	}
	if err := db.RunCommand(ctx, bson.D{{Key: private, Value: 1}}).Err(); err == nil {
		t.Fatal("expected command failure")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, key := range []sampleKey{{"database.command", "startup", "ok"}, {"database.command", "probe", "ok"}, {"database.command", "write", "ok"},
		{"database.command", "transaction.read", "ok"}, {"database.command", "commit", "ok"}, {"database.command", "other", "error"}, {"database.pool", "checkout", "ok"}} {
		if rec.samples[key] == 0 {
			t.Errorf("missing driver observation %+v", key)
		}
	}
	if rec.active != 0 || rec.started != 2 || rec.ended != 2 || rec.lastEnd != errObservedTransaction {
		t.Fatal("connection balance, transaction ownership or projected failure changed", rec.active, rec.started, rec.ended)
	}
}

func TestDriverCallbacksProjectBeforeObserving(t *testing.T) {
	rec := &mongoRecorder{samples: map[sampleKey]int{}}
	commands := commandMonitor(rec)
	if commands.Started != nil {
		t.Fatal("started monitor unnecessarily captures BSON")
	}
	finished := event.CommandFinishedEvent{CommandName: "private-name", DatabaseName: "private-db", ConnectionID: "private-address", Duration: time.Millisecond}
	commands.Succeeded(t.Context(), &event.CommandSucceededEvent{CommandFinishedEvent: finished, Reply: bson.Raw("private-reply")})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	commands.Failed(ctx, &event.CommandFailedEvent{CommandFinishedEvent: finished, Failure: errors.New("private-server-thought")})
	expired, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer stop()
	commands.Failed(expired, &event.CommandFailedEvent{CommandFinishedEvent: finished})
	pool := checkoutMonitor(rec)
	for _, reason := range []string{event.ReasonPoolClosed, event.ReasonTimedOut, "private-reason"} {
		pool.Event(&event.PoolEvent{Type: event.ConnectionCheckOutFailed, Reason: reason, Address: "private-address", Error: errors.New("private-pool")})
	}
	want := []sampleKey{{"database.command", "other", "ok"}, {"database.command", "other", "canceled"}, {"database.command", "other", "timeout"},
		{"database.pool", "checkout", "closed"}, {"database.pool", "checkout", "timeout"}, {"database.pool", "checkout", "error"}}
	if len(rec.samples) != len(want) {
		t.Fatal("unexpected number of safe observations")
	}
	for _, key := range want {
		if rec.samples[key] != 1 {
			t.Fatalf("wrong safe observation %+v", key)
		}
	}
}

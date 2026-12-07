package pool

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type poolSection map[string]string

func (s poolSection) Lookup(key string) (string, bool) { v, ok := s[key]; return v, ok }

func TestConfiguredPoolBoundsRealCheckoutBehindSlowCursor(t *testing.T) {
	ctx, fixture := mongotest.MongoDatabase(t, 0)
	cfg, err := Parse(ctx, poolSection{"DATABASE_URI": os.Getenv("KANRI_TEST_MONGODB_URI"), "DATABASE_NAME": fixture.Name()})
	if err != nil {
		t.Fatal(err)
	}
	opt := clientOptions(cfg)
	if *opt.MaxPoolSize != 100 || *opt.MinPoolSize != 0 || *opt.MaxConnecting != 2 || *opt.MaxConnIdleTime != 90*time.Second || *opt.Timeout != 8*time.Second {
		t.Fatal("unexpected pool defaults")
	}
	cfg.MaxPoolSize = 1
	started := make(chan struct{})
	var once sync.Once
	opt = clientOptions(cfg).SetMonitor(&event.CommandMonitor{Started: func(_ context.Context, e *event.CommandStartedEvent) {
		if e.CommandName == "getMore" {
			once.Do(func() { close(started) })
		}
	}})
	c, err := mongo.Connect(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect(context.Background()) })
	db := c.Database(fixture.Name())
	if err := db.CreateCollection(ctx, "slow", options.CreateCollection().SetCapped(true).SetSizeInBytes(65536)); err != nil {
		t.Fatal(err)
	}
	coll := db.Collection("slow")
	if _, err := coll.InsertOne(ctx, bson.M{"marker": true}); err != nil {
		t.Fatal(err)
	}
	cur, err := coll.Find(ctx, bson.D{}, options.Find().SetCursorType(options.TailableAwait).SetMaxAwaitTime(700*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer cur.Close(ctx)
	if !cur.Next(ctx) {
		t.Fatal("missing capped collection seed")
	}
	slow, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); cur.TryNext(slow) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slow getMore did not reach the pool")
	}
	fast, release := context.WithTimeout(ctx, 40*time.Millisecond)
	err = c.Ping(fast, nil)
	release()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("second request did not respect saturated checkout budget", err)
	}
	cancel()
	<-done
	if err := c.Ping(ctx, nil); err != nil {
		t.Fatal("connection did not recover", err)
	}
}

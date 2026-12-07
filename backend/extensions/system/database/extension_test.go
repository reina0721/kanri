package database_test

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/transport"
	extension "github.com/reina0721/kanri/backend/extensions/system/database"
	"github.com/reina0721/kanri/backend/kernel/host"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type registration struct {
	unit  host.Unit
	probe transport.Probe
}

func (r *registration) Add(u host.Unit) error            { r.unit = u; return nil }
func (r *registration) AddProbe(p transport.Probe) error { r.probe = p; return nil }

func TestPoolAndOptionalReadinessShareThePublishedDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping MongoDB-backed test in -short (L1) mode")
	}
	uri := os.Getenv("KANRI_TEST_MONGODB_URI")
	if uri == "" {
		t.Fatal("dedicated replica set required")
	}
	cfg, err := extension.Load(t.Context(), config.Values{"DATABASE_URI": uri, "DATABASE_NAME": "kanri_test_" + bson.NewObjectID().Hex(), "DATABASE_TIMEOUT": "4s"})
	if err != nil {
		t.Fatal(err)
	}
	var record registration
	bound, err := extension.RegisterPool(extension.PoolInputs{Units: &record, Settings: cfg, Setups: extension.NewSetups()})
	native, transaction := bound.Connection, bound.Transactor
	if err != nil || transaction == nil || record.probe.Check != nil {
		t.Fatal("pool acquired an HTTP dependency", err)
	}
	// An independently supplied database capability need not expose the pool's methods.
	check, err := extension.RegisterWriteReadiness(native)
	if err != nil || check == nil || check(t.Context()) == nil {
		t.Fatal("unstarted socket reported ready", err)
	}
	app, err := host.New(host.Plan{Units: []host.Unit{record.unit}}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	if err := check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if check(t.Context()) == nil {
		t.Fatal("readiness retained a released pool")
	}
}

func TestPassiveSetupNativeFacetsAndPrimaryProbe(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping MongoDB-backed test in -short (L1) mode")
	}
	uri := os.Getenv("KANRI_TEST_MONGODB_URI")
	if uri == "" {
		t.Fatal("dedicated test replica set is required")
	}
	cfg, err := extension.Load(t.Context(), config.Values{"DATABASE_URI": uri, "DATABASE_NAME": "kanri_test_" + bson.NewObjectID().Hex(), "DATABASE_TIMEOUT": "4s"})
	if err != nil {
		t.Fatal(err)
	}
	recv := extension.NewSetups()
	var fixture registration
	bound, err := extension.RegisterPool(extension.PoolInputs{Units: &fixture, Settings: cfg, Setups: recv})
	native, tx := bound.Connection, bound.Transactor
	check, probeErr := extension.RegisterWriteReadiness(native)
	if err != nil || dbconn.Database(native) != nil || fixture.unit.ID != "system.database.pool" || probeErr != nil || check(t.Context()) == nil {
		t.Fatal("invalid unstarted binding", err)
	}
	if err := tx.Within(t.Context(), func(context.Context) error { t.Fatal("invoked before publication"); return nil }); err == nil {
		t.Fatal("unstarted transaction accepted")
	}
	// A consumer binds after its provider and can still declare a passive setup.
	var setups int
	err = recv.AddSetup(extension.Preparation{ID: "input", Order: 1, Ensure: func(ctx context.Context, conn dbconn.Connection) error {
		db := dbconn.Database(conn)
		setups++
		coll := db.Collection("samples")
		_, err := coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "name", Value: -1}}, Options: options.Index().SetName("alias_desc").SetUnique(true)})
		if err != nil {
			return err
		}
		return (dbconn.Adapters{}).EnsureUniqueFields(ctx, coll, "name")
	}})
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(host.Plan{Units: []host.Unit{fixture.unit}}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	db := dbconn.Database(native)
	var users sync.WaitGroup
	for range 12 {
		users.Go(func() {
			if got := dbconn.Database(native); got == nil || got != db {
				t.Error("consumer did not borrow the published database")
			}
		})
	}
	users.Wait()
	if setups != 1 || len(app.Resources()) != 1 {
		t.Fatal("consumers must share one initialized pool", setups, app.Resources())
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	// The database must be dropped before the pool releases its only client.
	t.Cleanup(func() {
		if err := db.Drop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	if err = check(t.Context()); err != nil {
		t.Fatal(err)
	}
	coll := (dbconn.Adapters{}).Documents(db, "samples")
	if err = tx.Within(t.Context(), func(ctx context.Context) error {
		_, e := coll.InsertOne(ctx, bson.M{"name": "one", "object": bson.M{"value": 1}})
		return e
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := (dbconn.Adapters{}).AggregateRows(t.Context(), coll, bson.A{bson.M{"$project": bson.M{"object": 1, "_id": 0}}}, (dbconn.Adapters{}).SimpleCollation())
	if err != nil || len(rows) != 1 {
		t.Fatal("missing aggregate rows", err)
	}
	if _, ok := rows[0]["object"].(bson.M); !ok {
		t.Fatalf("unexpected nested document type %T", rows[0]["object"])
	}
	var indexes []struct{ Name string }
	cursor, err := coll.Indexes().List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = cursor.All(t.Context(), &indexes); err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 2 || indexes[1].Name != "alias_desc" {
		t.Fatal("equivalent index replaced or duplicated", indexes)
	}
	if _, err = coll.Indexes().CreateOne(t.Context(), mongo.IndexModel{Keys: bson.D{{Key: "conflict", Value: 1}}, Options: options.Index().SetName("existing_nonunique")}); err != nil {
		t.Fatal(err)
	}
	if err = (dbconn.Adapters{}).EnsureUniqueFields(t.Context(), coll, "conflict"); err == nil || !strings.Contains(err.Error(), "existing_nonunique") {
		t.Fatal("existing conflict not reported", err)
	}
	if _, err = coll.InsertOne(t.Context(), bson.M{"name": "two"}); err != nil {
		t.Fatal("existing conflicting index was modified", err)
	}
	var unexpected bool
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err = tx.Within(canceled, func(context.Context) error { unexpected = true; return nil }); !errors.Is(err, context.Canceled) || unexpected {
		t.Fatal("canceled caller invoked", err)
	}
}

package pool

import (
	"context"
	"crypto/tls"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/system/database/internal/setup"
	"github.com/reina0721/kanri/backend/kernel/host"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

func testConfig(t *testing.T) Config {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping MongoDB-backed test in -short (L1) mode")
	}
	uri := os.Getenv("KANRI_TEST_MONGODB_URI")
	if uri == "" {
		t.Fatal("dedicated test replica set is required")
	}
	return Config{URI: uri, Name: "kanri_test_" + bson.NewObjectID().Hex(), Timeout: 4 * time.Second}
}

func appFor(t *testing.T, p *Pool) *host.App {
	t.Helper()
	app, err := host.New(host.Plan{Units: []host.Unit{{ID: "system.database.pool", Init: p.Init}}}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestSetupRollbackAndPublication(t *testing.T) {
	var store *Pool
	var opened *mongo.Database
	var borrowed dbconn.Connection
	var order []string
	sentinel := errors.New("incompatible index")
	setupFailure := sentinel
	cfg := testConfig(t)
	first := func(ctx context.Context, conn dbconn.Connection) error {
		borrowed = conn
		db := dbconn.Database(conn)
		if store.Database() != nil {
			t.Error("database exposed during setup")
		}
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 3*cfg.Timeout {
			t.Error("missing shared startup budget")
		}
		opened = db
		order = append(order, "first")
		return nil
	}
	last := func(ctx context.Context, conn dbconn.Connection) error {
		if dbconn.Database(borrowed) != nil || dbconn.Database(conn) != opened {
			t.Fatal("candidate lifetime crossed preparation boundary")
		}
		order = append(order, "last")
		return setupFailure
	}
	list := &setup.Collection{}
	for _, item := range []setup.Entry{{ID: "last", Order: 2, Ensure: last}, {ID: "first", Order: 1, Ensure: first}} {
		if err := list.AddSetup(item); err != nil {
			t.Fatal(err)
		}
	}
	store = New(cfg, list)
	failed := appFor(t, store)
	if store.Database() != nil || store.Probe(t.Context()) == nil {
		t.Fatal("database available before startup")
	}
	if err := failed.Start(t.Context()); !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "last") {
		t.Fatalf("setup failure: %v", err)
	}
	if opened == nil || store.Database() != nil || dbconn.Database(borrowed) != nil {
		t.Fatal("failed startup published the database")
	}
	if err := opened.Client().Ping(t.Context(), readpref.Primary()); !errors.Is(err, mongo.ErrClientDisconnected) {
		t.Fatalf("partial pool was not disconnected: %v", err)
	}
	if rs := failed.Resources(); len(rs) != 1 || rs[0].Status != "released" || rs[0].Phase != "Init" {
		t.Fatal(rs)
	}
	setupFailure = nil
	retry := appFor(t, store)
	if err := retry.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if store.Database() != opened || !slices.Equal(order, []string{"first", "last", "first", "last"}) {
		t.Fatalf("unexpected database or setup order %v", order)
	}
	if err := store.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := retry.Stop(t.Context()); err != nil || store.Database() != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := retry.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rs := retry.Resources(); len(rs) != 1 || rs[0].Status != "released" || store.Probe(t.Context()) == nil {
		t.Fatal(rs)
	}
}

func TestSetupPanicAndCanceledStartupNeverPublish(t *testing.T) {
	for _, kind := range []string{"panic", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			cfg := testConfig(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var candidate *mongo.Database
			var borrowed dbconn.Connection
			list := &setup.Collection{}
			if err := list.AddSetup(setup.Entry{ID: "partial", Order: 1, Ensure: func(_ context.Context, conn dbconn.Connection) error {
				borrowed = conn
				candidate = dbconn.Database(conn)
				if kind == "panic" {
					panic("private setup data")
				}
				cancel()
				return nil
			}}); err != nil {
				t.Fatal(err)
			}
			p := New(cfg, list)
			app := appFor(t, p)
			if err := app.Start(ctx); err == nil || strings.Contains(err.Error(), "private setup data") {
				t.Fatal(err)
			}
			if app.Ready() || p.Database() != nil || candidate == nil || dbconn.Database(borrowed) != nil {
				t.Fatal("published unsuccessful setup")
			}
			if err := candidate.Client().Ping(t.Context(), readpref.Primary()); !errors.Is(err, mongo.ErrClientDisconnected) {
				t.Fatal("candidate was not closed", err)
			}
		})
	}
}

func TestClientOptionsAndUnavailablePrimary(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cfg := Config{URI: "mongodb://" + ln.Addr().String() + "/", Name: "unused", Username: "user", Password: "fixture", AppName: "example", Timeout: 80 * time.Millisecond, MaxPoolSize: 19, TLS: &tls.Config{MinVersion: tls.VersionTLS12}}
	opts := clientOptions(cfg)
	if opts.ReadPreference.Mode() != readpref.SecondaryPreferredMode || opts.Auth.AuthSource != "admin" || opts.Auth.Username != cfg.Username || opts.Auth.Password != cfg.Password || opts.TLSConfig != cfg.TLS || *opts.AppName != cfg.AppName ||
		*opts.MaxPoolSize != cfg.MaxPoolSize || *opts.MinPoolSize != 0 || *opts.MaxConnIdleTime != 90*time.Second || *opts.Timeout != cfg.Timeout || *opts.ConnectTimeout != cfg.Timeout || *opts.ServerSelectionTimeout != cfg.Timeout {
		t.Fatal("client options differ from the deployed configuration")
	}
	called := false
	list := &setup.Collection{}
	if err := list.AddSetup(setup.Entry{ID: "requires-primary", Ensure: func(context.Context, dbconn.Connection) error { called = true; return nil }}); err != nil {
		t.Fatal(err)
	}
	p := New(cfg, list)
	app := appFor(t, p)
	if err := app.Start(t.Context()); err == nil || strings.Contains(err.Error(), cfg.Password) || !strings.Contains(err.Error(), "primary") {
		t.Fatalf("unavailable primary diagnostic: %v", err)
	}
	if called || p.Database() != nil || app.Ready() {
		t.Fatal("setup ran without a primary")
	}
	if rs := app.Resources(); len(rs) != 1 || rs[0].Status != "released" {
		t.Fatal(rs)
	}
}

// Package pool owns the candidate client, its preparations and the published read-only database handle.
package pool

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/embedded"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/session"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/setup"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

type Pool struct {
	config   Config
	setups   *setup.Collection
	observer telemetry.Observer
	ready    atomic.Pointer[mongo.Database]
}

func New(cfg Config, setups *setup.Collection) *Pool {
	if cfg.TLS != nil {
		cfg.TLS = cfg.TLS.Clone()
	}
	return &Pool{config: cfg, setups: setups}
}

func NewObserved(cfg Config, setups *setup.Collection, observer telemetry.Observer) *Pool {
	p := New(cfg, setups)
	p.observer = observer
	return p
}

func (p *Pool) Database() *mongo.Database { return p.ready.Load() }

func (p *Pool) InitBudget() (time.Duration, error) { return p.config.initBudget() }

func (p *Pool) Within(ctx context.Context, fn func(context.Context) error) error {
	db := p.Database()
	if p.observer == nil {
		return session.Within(ctx, db, fn)
	}
	s := mongo.SessionFromContext(ctx)
	if s != nil && db != nil && s.Client() == db.Client() && s.TransactionRunning() {
		return session.Within(ctx, db, fn)
	}
	traced, end := p.observer.Start(ctx, "database.transaction")
	err := session.Within(traced, db, fn)
	if err != nil && ctx.Err() != nil {
		end(ctx.Err())
	} else if err != nil {
		end(errObservedTransaction)
	} else {
		end(nil)
	}
	return err
}

var errObservedTransaction = errors.New("transaction failed")

func (p *Pool) sourceContext(ctx context.Context, name string) context.Context {
	if p.observer == nil {
		return ctx
	}
	info, _ := operation.From(ctx)
	info.Owner, info.Name = "system.database.pool", name
	return operation.With(ctx, info)
}

func (p *Pool) Probe(ctx context.Context) error {
	return CheckPrimary(ctx, p.Database())
}

func CheckPrimary(ctx context.Context, db *mongo.Database) error {
	if db == nil {
		return session.ErrUnavailable
	}
	info, _ := operation.From(ctx)
	info.Owner, info.Name = "system.database.pool", "probe"
	return db.Client().Ping(operation.With(ctx, info), readpref.Primary())
}

func (p *Pool) Init(ctx context.Context, resources host.ResourceScope, _ host.TaskScope) (err error) {
	budget, err := p.InitBudget()
	if err != nil {
		return err
	}
	entries := p.setups.Freeze()
	startup, cancel := context.WithTimeout(p.sourceContext(ctx, "startup"), budget)
	defer cancel()
	opts := p.options()
	var embeddedEngine *embedded.Engine
	if p.config.Mode == ModeEmbedded {
		eng, openErr := embedded.Open(p.config.EmbeddedPath)
		if openErr != nil {
			return openErr
		}
		embeddedEngine = eng
		opts.SetDialer(eng.Dialer())
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		if embeddedEngine != nil {
			_ = embeddedEngine.Close(context.WithoutCancel(ctx)) // primary connect error is returned
		}
		return p.config.endpointError()
	}
	transferred := false
	defer func() {
		if !transferred {
			err = errors.Join(err, disconnect(context.WithoutCancel(ctx), client))
			if embeddedEngine != nil {
				err = errors.Join(err, embeddedEngine.Close(context.WithoutCancel(ctx)))
			}
		}
	}()
	db := client.Database(p.config.Name)
	if err := resources.Defer("client", func(stop context.Context) error {
		p.ready.CompareAndSwap(db, nil)
		closeErr := disconnect(stop, client)
		if embeddedEngine != nil {
			closeErr = errors.Join(closeErr, embeddedEngine.Close(stop))
		}
		return closeErr
	}); err != nil {
		return err
	}
	transferred = true
	if err := client.Ping(startup, readpref.Primary()); err != nil {
		return errors.New("MongoDB primary is unavailable or authentication failed")
	}
	if err := setup.Run(startup, db, entries); err != nil {
		return err
	}
	p.ready.Store(db)
	return nil
}

func PrimaryProbe(conn dbconn.Connection) func(context.Context) error {
	return func(ctx context.Context) error { return CheckPrimary(ctx, dbconn.Database(conn)) }
}

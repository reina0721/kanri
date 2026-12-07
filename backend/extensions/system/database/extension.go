// Package database owns the selected database pool, transaction boundary and write readiness.
package database

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/pool"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/probe"
	dbsetup "github.com/reina0721/kanri/backend/extensions/system/database/internal/setup"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Connection = dbconn.Connection
type Preparation = dbconn.Preparation

type Setups struct{ collection dbsetup.Collection }

func NewSetups() *Setups                           { return &Setups{} }
func (s *Setups) AddSetup(item Preparation) error  { return s.collection.AddSetup(item) }
func (s *Setups) Identity(item Preparation) string { return item.ID }

// Settings holds the validated configuration of a selected pool.
type Settings struct{ parameters pool.Config }

// Load parses this unit's declared database settings.
func Load(ctx context.Context, s config.Section) (Settings, error) {
	out, err := pool.Parse(ctx, s)
	if err != nil {
		return Settings{}, err
	}
	return Settings{parameters: out}, nil
}

type PoolInputs struct {
	Units    spi.UnitSink
	Settings Settings
	Setups   *Setups
	Observer telemetry.Observer
}

type PoolOutputs struct {
	Connection Connection
	Transactor transaction.Transactor
}

func RegisterPool(in PoolInputs) (result PoolOutputs, err error) {
	if in.Setups == nil || in.Units == nil {
		return result, errors.New("missing database pool dependencies")
	}
	p := pool.NewObserved(in.Settings.parameters, &in.Setups.collection, in.Observer)
	budget, err := p.InitBudget()
	if err != nil {
		return result, err
	}
	if err := in.Units.Add(host.Unit{ID: "system.database.pool", InitBudget: budget, Init: p.Init}); err != nil {
		return result, err
	}
	return PoolOutputs{Connection: dbconn.New(p.Database), Transactor: p}, nil
}

// RegisterWriteReadiness resolves the current publication at probe time.
func RegisterWriteReadiness(connection Connection) (check func(context.Context) error, err error) {
	if connection == nil {
		return nil, errors.New("missing database connection")
	}
	return pool.PrimaryProbe(connection), nil
}

// RegisterSetupProbe provides the database connectivity tester used during Setup Mode.
func RegisterSetupProbe() (tester setup.DatabaseTester, err error) {
	return probe.New(), nil
}

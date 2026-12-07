// Package migrations executes domain-declared sequence repairs on the primary.
package migrations

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

var (
	ErrBusy       = maintenance.ErrBusy
	ErrLost       = maintenance.ErrLost
	errDefinition = maintenance.ErrRepairDefinition
	errRun        = errors.New("maintenance database operation failed")
)

func result(r maintenance.Repair, p progress) maintenance.RepairResult {
	state := "clean"
	switch {
	case p.Invalid > 0:
		state = "invalid"
	case p.Changed > 0:
		state = "applied"
	case p.Pending > 0:
		state = "pending"
	}
	return maintenance.RepairResult{ID: r.ID, Version: r.Version, State: state, Checked: p.Checked, Pending: p.Pending, Changed: p.Changed, Invalid: p.Invalid}
}

func (p progress) portable(r maintenance.Repair) maintenance.Checkpoint {
	return maintenance.Checkpoint{Owner: r.ID, Version: r.Version, Phase: p.Stage, Cursor: p.Cursor, Token: p.PageAfter, Checked: p.Checked, Pending: p.Pending, Changed: p.Changed, Invalid: p.Invalid}
}
func page(ctx context.Context, r maintenance.Repair, apply bool, p *progress) (bool, error) {
	next, done, err := r.Step(ctx, p.portable(r), maintenance.Batch{Apply: apply, Limit: maintenance.MaxRepairBatch})
	if err == nil {
		*p = progress{Stage: next.Phase, Cursor: next.Cursor, PageAfter: next.Token, Checked: next.Checked, Pending: next.Pending, Changed: next.Changed, Invalid: next.Invalid}
	}
	return done, err
}

func inspect(ctx context.Context, tx transaction.Transactor, r maintenance.Repair) (progress, error) {
	var p progress
	for {
		var committed progress
		var done bool
		err := tx.Within(ctx, func(sc context.Context) error {
			next := p
			end, err := page(sc, r, false, &next)
			if err == nil {
				committed, done = next, end
			}
			return err
		})
		if err != nil {
			return p, err
		}
		p = committed
		if done {
			return p, nil
		}
	}
}
func apply(ctx context.Context, db *mongo.Database, tx transaction.Transactor, r maintenance.Repair) (progress, error) {
	prior, err := current(ctx, db, r)
	if err != nil {
		return progress{}, err
	}
	if prior != nil && prior.Status == "complete" && prior.Version == r.Version {
		p, err := inspect(ctx, tx, r)
		if err != nil {
			return p, err
		}
		if p.Invalid == prior.Progress.Invalid && p.Pending == 0 {
			return p, nil
		}
	}
	c, err := claim(ctx, db, tx, r)
	if err != nil {
		return progress{}, err
	}
	finished := false
	defer func() {
		if !finished {
			release(ctx, db, c)
		}
	}()
	for {
		end, err := advance(ctx, db, tx, r, &c)
		// A concurrent native allocator can win the insert for a missing counter.
		// Retry once in a fresh snapshot. A different unique-index conflict stays visible.
		if mongo.IsDuplicateKeyError(err) || dbconn.SequenceRace(err) {
			end, err = advance(ctx, db, tx, r, &c)
		}
		if err != nil {
			return c.Progress, err
		}
		if end {
			finished = true
			return c.Progress, nil
		}
	}
}

func Run(ctx context.Context, db *mongo.Database, tx transaction.Transactor, mode string, repairs []maintenance.Repair) ([]maintenance.RepairResult, error) {
	if db == nil || tx == nil || mode != "plan" && mode != "apply" && mode != "verify" {
		return nil, errDefinition
	}
	seen := map[string]bool{}
	for _, r := range repairs {
		if !r.Valid() || seen[r.ID] {
			return nil, errDefinition
		}
		seen[r.ID] = true
	}
	results := make([]maintenance.RepairResult, 0, len(repairs))
	for _, r := range repairs {
		var p progress
		var err error
		if mode == "apply" {
			p, err = apply(ctx, db, tx, r)
		} else {
			p, err = inspect(ctx, tx, r)
		}
		if err != nil {
			if ctx.Err() != nil {
				return results, ctx.Err()
			}
			for _, known := range []error{ErrBusy, ErrLost, errDefinition, context.Canceled, context.DeadlineExceeded} {
				if errors.Is(err, known) {
					return results, known
				}
			}
			return results, errRun
		}
		results = append(results, result(r, p))
	}
	return results, nil
}

type Runner struct {
	Handle dbconn.Connection
	Tx     transaction.Transactor
}

func (r Runner) RunRepairs(ctx context.Context, mode string, actions []maintenance.Repair) ([]maintenance.RepairResult, error) {
	active := dbconn.Database(r.Handle)
	if active == nil {
		return nil, errors.New("maintenance database unavailable")
	}
	db := active.Client().Database(active.Name(), options.Database().SetReadPreference(readpref.Primary()))
	return Run(ctx, db, r.Tx, mode, actions)
}

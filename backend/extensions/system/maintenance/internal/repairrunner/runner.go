// Package repairrunner executes domain-declared maintenance repairs using an
// engine-agnostic datastore checkpoint ledger with monotonic fencing leases.
package repairrunner

import (
	"context"
	"crypto/rand"
	"errors"
	"math"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID           = "system.maintenance"
	ledgerName        = "maintenance-checkpoints"
	reportsCollection = "maintenance-reports"
	leaseDuration     = time.Minute
)

var (
	ErrBusy       = maintenance.ErrBusy
	ErrLost       = maintenance.ErrLost
	errDefinition = maintenance.ErrRepairDefinition
	errRun        = errors.New("maintenance datastore operation failed")
)

// Schemas declares the maintenance checkpoint and diagnostic report collections.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: ledgerName,
		},
		{
			Collection: reportsCollection,
			Indexes: []datastore.IndexSpec{
				{Name: "reportId_unique", Keys: []datastore.IndexKey{{Field: "reportId"}}, Unique: true},
				{Name: "created_desc", Keys: []datastore.IndexKey{{Field: "createdAt", Desc: true}}},
			},
		},
	}
}

// Descriptor registers system.maintenance on the control-plane config role.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "system",
		DefaultRole: storage.RoleConfig,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{ledgerName, reportsCollection},
		Order:       9,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

type checkpoint struct {
	ID         string    `json:"_id"`
	Version    int       `json:"version"`
	Digest     string    `json:"digest"`
	Fence      int64     `json:"fence"`
	Owner      string    `json:"owner"`
	LeaseUntil time.Time `json:"leaseUntil"`
	Status     string    `json:"status"`
	PageAfter  []byte    `json:"pageAfter,omitempty"`
	Stage      int       `json:"stage"`
	Cursor     int64     `json:"cursor"`
	Checked    int64     `json:"checked"`
	Pending    int64     `json:"pending"`
	Changed    int64     `json:"changed"`
	Invalid    int64     `json:"invalid"`
}

type progress struct {
	PageAfter []byte
	Stage     int
	Cursor    int64
	Checked   int64
	Pending   int64
	Changed   int64
	Invalid   int64
}

func (c checkpoint) progress() progress {
	return progress{
		PageAfter: c.PageAfter,
		Stage:     c.Stage,
		Cursor:    c.Cursor,
		Checked:   c.Checked,
		Pending:   c.Pending,
		Changed:   c.Changed,
		Invalid:   c.Invalid,
	}
}

func (c *checkpoint) setProgress(p progress) {
	c.PageAfter = p.PageAfter
	c.Stage = p.Stage
	c.Cursor = p.Cursor
	c.Checked = p.Checked
	c.Pending = p.Pending
	c.Changed = p.Changed
	c.Invalid = p.Invalid
}

func (p progress) portable(r maintenance.Repair) maintenance.Checkpoint {
	return maintenance.Checkpoint{
		Owner:   r.ID,
		Version: r.Version,
		Phase:   p.Stage,
		Cursor:  p.Cursor,
		Token:   p.PageAfter,
		Checked: p.Checked,
		Pending: p.Pending,
		Changed: p.Changed,
		Invalid: p.Invalid,
	}
}

func toResult(r maintenance.Repair, p progress) maintenance.RepairResult {
	state := "clean"
	switch {
	case p.Invalid > 0:
		state = "invalid"
	case p.Changed > 0:
		state = "applied"
	case p.Pending > 0:
		state = "pending"
	}
	return maintenance.RepairResult{
		ID:      r.ID,
		Version: r.Version,
		State:   state,
		Checked: p.Checked,
		Pending: p.Pending,
		Changed: p.Changed,
		Invalid: p.Invalid,
	}
}

// Runner implements maintenance.RepairRunner backed by datastore.Router.
type Runner struct {
	Handle datastore.Handle
	Clock  clock.Source
}

func (r Runner) now() time.Time {
	return clock.Now(r.Clock).UTC()
}

func (r Runner) RunRepairs(ctx context.Context, mode string, repairs []maintenance.Repair) ([]maintenance.RepairResult, error) {
	if r.Handle == nil {
		return nil, errors.New("maintenance datastore handle unavailable")
	}
	ds, err := r.Handle.Store()
	if err != nil {
		return nil, errors.New("maintenance datastore unavailable")
	}
	if mode != "plan" && mode != "apply" && mode != "verify" {
		return nil, errDefinition
	}
	seen := map[string]bool{}
	for _, rep := range repairs {
		if !rep.Valid() || seen[rep.ID] {
			return nil, errDefinition
		}
		seen[rep.ID] = true
	}
	results := make([]maintenance.RepairResult, 0, len(repairs))
	for _, rep := range repairs {
		var p progress
		var runErr error
		if mode == "apply" {
			p, runErr = r.apply(ctx, ds, rep)
		} else {
			p, runErr = r.inspect(ctx, ds, rep)
		}
		if runErr != nil {
			if ctx.Err() != nil {
				return results, ctx.Err()
			}
			for _, known := range []error{ErrBusy, ErrLost, errDefinition, context.Canceled, context.DeadlineExceeded} {
				if errors.Is(runErr, known) {
					return results, known
				}
			}
			return results, errRun
		}
		results = append(results, toResult(rep, p))
	}
	return results, nil
}

func stepPage(ctx context.Context, rep maintenance.Repair, apply bool, p *progress) (bool, error) {
	next, done, err := rep.Step(ctx, p.portable(rep), maintenance.Batch{Apply: apply, Limit: maintenance.MaxRepairBatch})
	if err == nil {
		*p = progress{
			Stage:     next.Phase,
			Cursor:    next.Cursor,
			PageAfter: next.Token,
			Checked:   next.Checked,
			Pending:   next.Pending,
			Changed:   next.Changed,
			Invalid:   next.Invalid,
		}
	}
	return done, err
}

func (r Runner) inspect(ctx context.Context, ds datastore.Store, rep maintenance.Repair) (progress, error) {
	var p progress
	for {
		var committed progress
		var done bool
		err := ds.WithinTx(ctx, func(sc context.Context) error {
			next := p
			end, err := stepPage(sc, rep, false, &next)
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

func (r Runner) current(ctx context.Context, ds datastore.Store, rep maintenance.Repair) (*checkpoint, error) {
	var c checkpoint
	ok, err := ds.Collection(ledgerName).FindOne(ctx, datastore.Eq("_id", rep.ID), &c, datastore.WithOnePrimaryRead())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	if c.Version < 1 || c.Version > rep.Version || c.Fence < 1 || c.Fence == math.MaxInt64 || c.Owner == "" || c.LeaseUntil.IsZero() || (c.Status != "complete" && c.Status != "running") {
		return nil, errDefinition
	}
	if c.Version == rep.Version && (c.Digest != rep.Definition || !rep.Accepts(c.progress().portable(rep))) {
		return nil, errDefinition
	}
	return &c, nil
}

func (r Runner) claim(ctx context.Context, ds datastore.Store, rep maintenance.Repair) (checkpoint, error) {
	owner := rand.Text()
	var claimed checkpoint
	now := r.now()
	until := now.Add(leaseDuration)

	err := ds.WithinTx(ctx, func(sc context.Context) error {
		prev, err := r.current(sc, ds, rep)
		if err != nil {
			return err
		}
		col := ds.Collection(ledgerName)
		if prev == nil {
			c := checkpoint{
				ID:         rep.ID,
				Version:    rep.Version,
				Digest:     rep.Definition,
				Fence:      1,
				Owner:      owner,
				Status:     "running",
				LeaseUntil: until,
			}
			if err := col.Insert(sc, c); err != nil {
				return err
			}
			claimed = c
			return nil
		}
		c := checkpoint{
			ID:         rep.ID,
			Version:    rep.Version,
			Digest:     rep.Definition,
			Fence:      prev.Fence + 1,
			Owner:      owner,
			Status:     "running",
			LeaseUntil: until,
		}
		conds := []datastore.Filter{
			datastore.Eq("_id", rep.ID),
			datastore.Eq("fence", prev.Fence),
			datastore.Eq("digest", prev.Digest),
			datastore.Eq("version", prev.Version),
			datastore.Eq("status", prev.Status),
		}
		if prev.Status == "running" {
			conds = append(conds, datastore.Lte("leaseUntil", now))
			if prev.Version == rep.Version {
				c.setProgress(prev.progress())
			}
		}
		matched, err := col.Replace(sc, datastore.And(conds...), c)
		if err != nil {
			return err
		}
		if matched != 1 {
			return ErrBusy
		}
		claimed = c
		return nil
	})
	if errors.Is(err, datastore.ErrDuplicateKey) {
		return checkpoint{}, ErrBusy
	}
	if err != nil {
		return checkpoint{}, err
	}
	return claimed, nil
}

func (r Runner) advance(ctx context.Context, ds datastore.Store, rep maintenance.Repair, c *checkpoint) (bool, error) {
	var committed checkpoint
	var done bool
	err := ds.WithinTx(ctx, func(sc context.Context) error {
		p := c.progress()
		end, err := stepPage(sc, rep, true, &p)
		if err != nil {
			return err
		}
		now := r.now()
		next := *c
		next.setProgress(p)
		if end {
			next.Status = "complete"
			next.LeaseUntil = now
		} else {
			next.LeaseUntil = now.Add(leaseDuration)
		}
		guard := datastore.And(
			datastore.Eq("_id", c.ID),
			datastore.Eq("owner", c.Owner),
			datastore.Eq("fence", c.Fence),
			datastore.Eq("version", c.Version),
			datastore.Eq("digest", c.Digest),
			datastore.Eq("status", "running"),
			datastore.Eq("stage", c.Stage),
			datastore.Eq("cursor", c.Cursor),
			datastore.Gt("leaseUntil", now),
		)
		matched, err := ds.Collection(ledgerName).Replace(sc, guard, next)
		if err != nil {
			return err
		}
		if matched != 1 {
			return ErrLost
		}
		committed, done = next, end
		return nil
	})
	if err == nil {
		*c = committed
	}
	return done, err
}

func (r Runner) release(ctx context.Context, ds datastore.Store, c checkpoint) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_, _ = ds.Collection(ledgerName).UpdateOne(cleanup,
		datastore.And(
			datastore.Eq("_id", c.ID),
			datastore.Eq("owner", c.Owner),
			datastore.Eq("fence", c.Fence),
			datastore.Eq("status", "running"),
		),
		datastore.NewUpdate().Set("leaseUntil", r.now()),
	)
}

func (r Runner) apply(ctx context.Context, ds datastore.Store, rep maintenance.Repair) (progress, error) {
	prior, err := r.current(ctx, ds, rep)
	if err != nil {
		return progress{}, err
	}
	if prior != nil && prior.Status == "complete" && prior.Version == rep.Version {
		p, err := r.inspect(ctx, ds, rep)
		if err != nil {
			return p, err
		}
		if p.Invalid == prior.Invalid && p.Pending == 0 {
			return p, nil
		}
	}
	c, err := r.claim(ctx, ds, rep)
	if err != nil {
		return progress{}, err
	}
	finished := false
	defer func() {
		if !finished {
			r.release(ctx, ds, c)
		}
	}()
	for {
		end, err := r.advance(ctx, ds, rep, &c)
		if errors.Is(err, datastore.ErrDuplicateKey) {
			end, err = r.advance(ctx, ds, rep, &c)
		}
		if err != nil {
			return c.progress(), err
		}
		if end {
			finished = true
			return c.progress(), nil
		}
	}
}

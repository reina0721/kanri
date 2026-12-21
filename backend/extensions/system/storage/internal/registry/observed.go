package registry

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type latencyReporter interface {
	EWMALatencyMs() int64
}

type dsTrafficReporter interface {
	LiveTrafficStats() storage.LiveTrafficStats
}

type observerHolder struct {
	obs telemetry.Observer
}

// observedStore wraps any physical datastore.Store to measure per-store EWMA wire RTT,
// accumulate request-scoped DB round-trip counts onto transport request contexts, and emit
// datastore.rtt telemetry samples while preserving only the optional capabilities that the
// underlying driver genuinely implements.
type observedStore struct {
	inner     datastore.Store
	observer  atomic.Pointer[observerHolder]
	ewmaNs    atomic.Int64
	calls     atomic.Int64
	readOps   atomic.Int64
	writeOps  atomic.Int64
	deleteOps atomic.Int64
	errOps    atomic.Int64
}

// observedPlain exposes only datastore.Store so fallback helpers execute through
// observedCollection and record true per-operation RTTs without recursing into
// native batch wrappers.
type observedPlain struct {
	s *observedStore
}

func (p observedPlain) ID() string                                          { return p.s.ID() }
func (p observedPlain) Driver() string                                      { return p.s.Driver() }
func (p observedPlain) Collection(name string) datastore.Collection         { return p.s.Collection(name) }
func (p observedPlain) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	return p.s.WithinTx(ctx, fn)
}
func (p observedPlain) InTx(ctx context.Context) bool { return p.s.InTx(ctx) }
func (p observedPlain) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error {
	return p.s.EnsureSchema(ctx, spec)
}
func (p observedPlain) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	return p.s.InspectSchema(ctx, spec)
}
func (p observedPlain) CollectionStats(ctx context.Context, names []string) ([]datastore.CollectionStat, error) {
	return p.s.CollectionStats(ctx, names)
}
func (p observedPlain) Ping(ctx context.Context) error       { return p.s.Ping(ctx) }
func (p observedPlain) Capabilities() datastore.Capabilities { return p.s.Capabilities() }
func (p observedPlain) Close(ctx context.Context) error      { return p.s.Close(ctx) }

type obsGuardedAdapter struct {
	base  *observedStore
	inner datastore.GuardedInserter
}

func (a obsGuardedAdapter) InsertIfPresent(ctx context.Context, target string, doc any, guardCol string, guard datastore.Filter) (bool, error) {
	started := time.Now()
	okIns, err := a.inner.InsertIfPresent(ctx, target, doc, guardCol, guard)
	a.base.record(ctx, "InsertIfPresent", target, 1, started, true, err)
	return okIns, err
}

type obsReadBatchAdapter struct {
	base  *observedStore
	inner datastore.ReadBatcher
}

func (a obsReadBatchAdapter) ExecuteReadBatch(ctx context.Context, ops []datastore.ReadOp) error {
	if len(ops) == 0 {
		return nil
	}
	started := time.Now()
	err := a.inner.ExecuteReadBatch(ctx, ops)
	a.base.record(ctx, "ReadBatch", fmt.Sprintf("n=%d", len(ops)), 1, started, true, err)
	return err
}

type observedWithGuarded struct {
	*observedStore
	obsGuardedAdapter
}

type observedWithReadBatch struct {
	*observedStore
	obsReadBatchAdapter
}

type observedWithGuardedAndReadBatch struct {
	*observedStore
	obsGuardedAdapter
	obsReadBatchAdapter
}

var (
	_ datastore.Store         = (*observedStore)(nil)
	_ datastore.SchemaBatcher = (*observedStore)(nil)
	_ datastore.SeedBatcher   = (*observedStore)(nil)
	_ datastore.GroupCounter  = (*observedStore)(nil)
	_ datastore.BatchInserter = (*observedStore)(nil)
	_ datastore.EngineStatser = (*observedStore)(nil)
	_ latencyReporter         = (*observedStore)(nil)
	_ dsTrafficReporter       = (*observedStore)(nil)

	_ datastore.GuardedInserter = (*observedWithGuarded)(nil)
	_ datastore.ReadBatcher     = (*observedWithReadBatch)(nil)
	_ datastore.GuardedInserter = (*observedWithGuardedAndReadBatch)(nil)
	_ datastore.ReadBatcher     = (*observedWithGuardedAndReadBatch)(nil)
)

func wrapObservedStore(s datastore.Store, obs telemetry.Observer) datastore.Store {
	if s == nil {
		return nil
	}
	if existing, ok := unwrapObservedStore(s); ok {
		if obs != nil && existing.observer.Load() == nil {
			existing.observer.CompareAndSwap(nil, &observerHolder{obs: obs})
		}
		return s
	}
	base := &observedStore{inner: s}
	if obs != nil {
		base.observer.Store(&observerHolder{obs: obs})
	}
	gi, hasGI := s.(datastore.GuardedInserter)
	rb, hasRB := s.(datastore.ReadBatcher)
	switch {
	case hasGI && hasRB:
		return &observedWithGuardedAndReadBatch{
			observedStore:       base,
			obsGuardedAdapter:   obsGuardedAdapter{base: base, inner: gi},
			obsReadBatchAdapter: obsReadBatchAdapter{base: base, inner: rb},
		}
	case hasGI:
		return &observedWithGuarded{
			observedStore:     base,
			obsGuardedAdapter: obsGuardedAdapter{base: base, inner: gi},
		}
	case hasRB:
		return &observedWithReadBatch{
			observedStore:       base,
			obsReadBatchAdapter: obsReadBatchAdapter{base: base, inner: rb},
		}
	default:
		return base
	}
}

func unwrapObservedStore(s datastore.Store) (*observedStore, bool) {
	switch v := s.(type) {
	case *observedStore:
		return v, true
	case *observedWithGuarded:
		return v.observedStore, true
	case *observedWithReadBatch:
		return v.observedStore, true
	case *observedWithGuardedAndReadBatch:
		return v.observedStore, true
	default:
		return nil, false
	}
}

func (s *observedStore) Unwrap() datastore.Store { return s.inner }

func (s *observedStore) EngineStats(ctx context.Context) (datastore.EngineStats, error) {
	if es, ok := datastore.AsEngineStatser(s.inner); ok {
		return es.EngineStats(ctx)
	}
	return datastore.EngineStats{Driver: s.inner.Driver(), Supported: false}, nil
}

func (s *observedStore) LiveTrafficStats() storage.LiveTrafficStats {
	return storage.LiveTrafficStats{
		ReadOpsTotal:   s.readOps.Load(),
		WriteOpsTotal:  s.writeOps.Load(),
		DeleteOpsTotal: s.deleteOps.Load(),
		ErrorTotal:     s.errOps.Load(),
		EWMALatencyMs:  s.EWMALatencyMs(),
	}
}

func (s *observedStore) record(ctx context.Context, op, col string, rtts int64, started time.Time, updateEWMA bool, opErr error) {
	dur := time.Since(started)
	transport.RecordDatastoreRTT(ctx, rtts, dur)
	s.calls.Add(rtts)
	switch op {
	case "FindOne", "Find", "Count", "GroupCount", "ReadBatch", "CollectionStats", "Ping", "InspectSchema":
		s.readOps.Add(1)
	case "DeleteOne", "DeleteMany":
		s.deleteOps.Add(1)
	default:
		s.writeOps.Add(1)
	}
	if opErr != nil && !errors.Is(opErr, context.Canceled) && !errors.Is(opErr, datastore.ErrDuplicateKey) {
		s.errOps.Add(1)
	}
	if h := s.observer.Load(); h != nil && h.obs != nil && rtts > 0 {
		operation := op
		if col != "" {
			operation = col + ":" + op
		}
		h.obs.Record(ctx, telemetry.Sample{
			Signal:    "datastore.rtt",
			Operation: operation,
			Outcome:   strconv.FormatInt(rtts, 10),
			Duration:  dur,
		})
	}
	if !updateEWMA || rtts <= 0 {
		return
	}
	perRTT := dur.Nanoseconds() / rtts
	if perRTT < 0 {
		perRTT = 0
	}
	for {
		prev := s.ewmaNs.Load()
		var next int64
		if prev == 0 {
			next = perRTT
		} else {
			// 25% alpha EWMA keeps latency responsive without single-spike jitter.
			next = (prev*3 + perRTT) / 4
		}
		if s.ewmaNs.CompareAndSwap(prev, next) {
			break
		}
	}
}

// EWMALatencyMs returns the smoothed per-RTT latency in milliseconds observed for this store.
func (s *observedStore) EWMALatencyMs() int64 {
	return s.ewmaNs.Load() / int64(time.Millisecond)
}

func (s *observedStore) ID() string     { return s.inner.ID() }
func (s *observedStore) Driver() string { return s.inner.Driver() }
func (s *observedStore) Collection(name string) datastore.Collection {
	return &observedCollection{inner: s.inner.Collection(name), name: name, store: s}
}
func (s *observedStore) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	outer := s.inner.InTx(ctx)
	var beforeDur time.Duration
	var started time.Time
	if !outer {
		_, beforeDur = transport.DatastoreRTTStats(ctx)
		started = time.Now()
	}
	err := s.inner.WithinTx(ctx, fn)
	if !outer {
		// Record transaction boundary overhead (BEGIN + COMMIT/ROLLBACK) excluding inner op durations.
		totalDur := time.Since(started)
		_, afterDur := transport.DatastoreRTTStats(ctx)
		innerDur := afterDur - beforeDur
		txOverhead := totalDur - innerDur
		if txOverhead < 0 {
			txOverhead = 0
		}
		transport.RecordDatastoreRTT(ctx, 2, txOverhead)
		s.calls.Add(2)
		if h := s.observer.Load(); h != nil && h.obs != nil {
			h.obs.Record(ctx, telemetry.Sample{
				Signal:    "datastore.rtt",
				Operation: "WithinTx",
				Outcome:   "2",
				Duration:  txOverhead,
			})
		}
	}
	return err
}
func (s *observedStore) InTx(ctx context.Context) bool { return s.inner.InTx(ctx) }
func (s *observedStore) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error {
	started := time.Now()
	err := s.inner.EnsureSchema(ctx, spec)
	s.record(ctx, "EnsureSchema", spec.Collection, 1, started, false, err)
	return err
}
func (s *observedStore) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	started := time.Now()
	rep, err := s.inner.InspectSchema(ctx, spec)
	s.record(ctx, "InspectSchema", spec.Collection, 1, started, false, err)
	return rep, err
}
func (s *observedStore) CollectionStats(ctx context.Context, names []string) ([]datastore.CollectionStat, error) {
	started := time.Now()
	stats, err := s.inner.CollectionStats(ctx, names)
	s.record(ctx, "CollectionStats", "", 1, started, true, err)
	return stats, err
}
func (s *observedStore) Ping(ctx context.Context) error {
	started := time.Now()
	err := s.inner.Ping(ctx)
	s.record(ctx, "Ping", "", 1, started, true, err)
	return err
}
func (s *observedStore) Capabilities() datastore.Capabilities { return s.inner.Capabilities() }
func (s *observedStore) Close(ctx context.Context) error      { return s.inner.Close(ctx) }

func (s *observedStore) EnsureSchemas(ctx context.Context, specs []datastore.SchemaSpec) error {
	if sb, ok := s.inner.(datastore.SchemaBatcher); ok {
		started := time.Now()
		err := sb.EnsureSchemas(ctx, specs)
		s.record(ctx, "EnsureSchemas", "", 1, started, false, err)
		return err
	}
	return datastore.EnsureSchemas(ctx, observedPlain{s}, specs)
}

func (s *observedStore) EnsureSeeds(ctx context.Context, col string, recs []datastore.SeedRecord) error {
	if sb, ok := s.inner.(datastore.SeedBatcher); ok {
		started := time.Now()
		err := sb.EnsureSeeds(ctx, col, recs)
		s.record(ctx, "EnsureSeeds", col, 1, started, false, err)
		return err
	}
	return datastore.EnsureSeeds(ctx, observedPlain{s}, col, recs)
}

func (s *observedStore) GroupCount(ctx context.Context, spec datastore.GroupCountSpec) ([]datastore.GroupBucket, error) {
	if gc, ok := s.inner.(datastore.GroupCounter); ok {
		started := time.Now()
		buckets, err := gc.GroupCount(ctx, spec)
		s.record(ctx, "GroupCount", spec.Collection, 1, started, true, err)
		return buckets, err
	}
	return datastore.GroupCount(ctx, observedPlain{s}, spec)
}

func (s *observedStore) InsertBatch(ctx context.Context, col string, docs []any) error {
	if len(docs) == 0 {
		return nil
	}
	if bi, ok := s.inner.(datastore.BatchInserter); ok {
		started := time.Now()
		err := bi.InsertBatch(ctx, col, docs)
		s.record(ctx, "InsertBatch", col, 1, started, true, err)
		return err
	}
	return datastore.InsertBatch(ctx, observedPlain{s}, col, docs)
}

type observedCollection struct {
	inner datastore.Collection
	name  string
	store *observedStore
}

func (c *observedCollection) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	started := time.Now()
	found, err := c.inner.FindOne(ctx, filter, out, opts...)
	c.store.record(ctx, "FindOne", c.name, 1, started, true, err)
	return found, err
}
func (c *observedCollection) Find(ctx context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	started := time.Now()
	cur, err := c.inner.Find(ctx, filter, opts...)
	c.store.record(ctx, "Find", c.name, 1, started, true, err)
	return cur, err
}
func (c *observedCollection) Count(ctx context.Context, filter datastore.Filter) (int64, error) {
	started := time.Now()
	n, err := c.inner.Count(ctx, filter)
	c.store.record(ctx, "Count", c.name, 1, started, true, err)
	return n, err
}
func (c *observedCollection) Insert(ctx context.Context, doc any) error {
	started := time.Now()
	err := c.inner.Insert(ctx, doc)
	c.store.record(ctx, "Insert", c.name, 1, started, true, err)
	return err
}
func (c *observedCollection) Replace(ctx context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	started := time.Now()
	n, err := c.inner.Replace(ctx, filter, doc, opts...)
	c.store.record(ctx, "Replace", c.name, 1, started, true, err)
	return n, err
}
func (c *observedCollection) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
	started := time.Now()
	n, err := c.inner.UpdateOne(ctx, filter, update, opts...)
	c.store.record(ctx, "UpdateOne", c.name, 1, started, true, err)
	return n, err
}
func (c *observedCollection) UpdateMany(ctx context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	started := time.Now()
	n, err := c.inner.UpdateMany(ctx, filter, update)
	c.store.record(ctx, "UpdateMany", c.name, 1, started, true, err)
	return n, err
}
func (c *observedCollection) FindOneAndUpdate(ctx context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	started := time.Now()
	found, err := c.inner.FindOneAndUpdate(ctx, filter, update, out, opts...)
	c.store.record(ctx, "FindOneAndUpdate", c.name, 1, started, true, err)
	return found, err
}
func (c *observedCollection) DeleteOne(ctx context.Context, filter datastore.Filter) (int64, error) {
	started := time.Now()
	n, err := c.inner.DeleteOne(ctx, filter)
	c.store.record(ctx, "DeleteOne", c.name, 1, started, true, err)
	return n, err
}
func (c *observedCollection) DeleteMany(ctx context.Context, filter datastore.Filter) (int64, error) {
	started := time.Now()
	n, err := c.inner.DeleteMany(ctx, filter)
	c.store.record(ctx, "DeleteMany", c.name, 1, started, true, err)
	return n, err
}
func (c *observedCollection) LockForUpdate(ctx context.Context, filter datastore.Filter) error {
	started := time.Now()
	err := c.inner.LockForUpdate(ctx, filter)
	c.store.record(ctx, "LockForUpdate", c.name, 1, started, true, err)
	return err
}

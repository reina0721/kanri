package registry

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

type replicaSlot struct {
	storeID string
	store   datastore.Store
}

type activeDatastoreSlot struct {
	storeID      string
	primary      datastore.Store
	readReplicas []replicaSlot
	readPref     string // "" | "primary" | "prefer_replica" | "replica_only_fallback_primary"
}

type dsHandle struct {
	ownerID   string
	slot      atomic.Pointer[activeDatastoreSlot]
	rrCounter atomic.Uint64

	mu        sync.Mutex
	nextCBID  uint64
	callbacks map[uint64]func()
}

func newDSHandle(ownerID string) *dsHandle {
	return &dsHandle{ownerID: ownerID, callbacks: map[uint64]func(){}}
}

func (h *dsHandle) OwnerID() string { return h.ownerID }

func (h *dsHandle) StoreID() string {
	if s := h.slot.Load(); s != nil {
		return s.storeID
	}
	return ""
}

func (h *dsHandle) Store() (datastore.Store, error) {
	s := h.slot.Load()
	if s == nil || s.primary == nil {
		return nil, datastore.ErrUnavailable
	}
	if len(s.readReplicas) > 0 && (s.readPref == "prefer_replica" || s.readPref == "replica_only_fallback_primary") {
		return &routedDatastore{slot: s, rr: &h.rrCounter}, nil
	}
	return s.primary, nil
}

func (h *dsHandle) OnSwitch(fn func()) func() {
	if fn == nil {
		return func() {}
	}
	h.mu.Lock()
	h.nextCBID++
	id := h.nextCBID
	h.callbacks[id] = fn
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		delete(h.callbacks, id)
		h.mu.Unlock()
	}
}

func (h *dsHandle) swap(storeID string, st datastore.Store) []func() {
	return h.swapSlot(&activeDatastoreSlot{storeID: storeID, primary: st})
}

func (h *dsHandle) swapSlot(next *activeDatastoreSlot) []func() {
	prev := h.slot.Swap(next)
	changed := prev != nil && next != nil && (prev.storeID != next.storeID || prev.primary != next.primary)
	if !changed {
		return nil
	}
	h.mu.Lock()
	cbs := make([]func(), 0, len(h.callbacks))
	for _, fn := range h.callbacks {
		cbs = append(cbs, fn)
	}
	h.mu.Unlock()
	return cbs
}

// routedDatastore sends all writes, transactions, and WithPrimaryRead queries strictly to
// primary, while round-robining non-primary reads across configured readReplicas with
// automatic fallback to primary on replica errors.
type routedDatastore struct {
	slot *activeDatastoreSlot
	rr   *atomic.Uint64
}

var (
	_ datastore.Store         = (*routedDatastore)(nil)
	_ datastore.GroupCounter  = (*routedDatastore)(nil)
	_ datastore.BatchInserter = (*routedDatastore)(nil)
	_ datastore.SchemaBatcher = (*routedDatastore)(nil)
	_ datastore.SeedBatcher   = (*routedDatastore)(nil)
)

func (d *routedDatastore) Unwrap() datastore.Store { return d.slot.primary }
func (d *routedDatastore) ID() string              { return d.slot.primary.ID() }
func (d *routedDatastore) Driver() string          { return d.slot.primary.Driver() }
func (d *routedDatastore) Collection(name string) datastore.Collection {
	return &routedCollection{name: name, ds: d}
}
func (d *routedDatastore) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	return d.slot.primary.WithinTx(ctx, fn)
}
func (d *routedDatastore) InTx(ctx context.Context) bool {
	return d.slot.primary.InTx(ctx)
}
func (d *routedDatastore) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error {
	return d.slot.primary.EnsureSchema(ctx, spec)
}
func (d *routedDatastore) EnsureSchemas(ctx context.Context, specs []datastore.SchemaSpec) error {
	return datastore.EnsureSchemas(ctx, d.slot.primary, specs)
}
func (d *routedDatastore) EnsureSeeds(ctx context.Context, col string, recs []datastore.SeedRecord) error {
	return datastore.EnsureSeeds(ctx, d.slot.primary, col, recs)
}
func (d *routedDatastore) InsertBatch(ctx context.Context, col string, docs []any) error {
	return datastore.InsertBatch(ctx, d.slot.primary, col, docs)
}
func (d *routedDatastore) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	return d.slot.primary.InspectSchema(ctx, spec)
}
func (d *routedDatastore) CollectionStats(ctx context.Context, names []string) ([]datastore.CollectionStat, error) {
	return d.slot.primary.CollectionStats(ctx, names)
}
func (d *routedDatastore) Ping(ctx context.Context) error {
	return d.slot.primary.Ping(ctx)
}
func (d *routedDatastore) Capabilities() datastore.Capabilities {
	return d.slot.primary.Capabilities()
}
func (d *routedDatastore) Close(ctx context.Context) error {
	return d.slot.primary.Close(ctx)
}

func (d *routedDatastore) replicaOrder() []replicaSlot {
	n := len(d.slot.readReplicas)
	if n <= 1 {
		return d.slot.readReplicas
	}
	start := int((d.rr.Add(1) - 1) % uint64(n))
	out := make([]replicaSlot, n)
	for i := 0; i < n; i++ {
		out[i] = d.slot.readReplicas[(start+i)%n]
	}
	return out
}

func (d *routedDatastore) GroupCount(ctx context.Context, spec datastore.GroupCountSpec) ([]datastore.GroupBucket, error) {
	if !d.slot.primary.InTx(ctx) {
		for _, rep := range d.replicaOrder() {
			if rep.store == nil {
				continue
			}
			res, err := datastore.GroupCount(ctx, rep.store, spec)
			if err == nil {
				return res, nil
			}
		}
	}
	return datastore.GroupCount(ctx, d.slot.primary, spec)
}

type routedCollection struct {
	name string
	ds   *routedDatastore
}

func (c *routedCollection) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	var cfg datastore.FindOneOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if !cfg.PrimaryRead && !c.ds.slot.primary.InTx(ctx) {
		for _, rep := range c.ds.replicaOrder() {
			if rep.store == nil {
				continue
			}
			found, err := rep.store.Collection(c.name).FindOne(ctx, filter, out, opts...)
			if err == nil {
				return found, nil
			}
		}
	}
	return c.ds.slot.primary.Collection(c.name).FindOne(ctx, filter, out, opts...)
}

func (c *routedCollection) Find(ctx context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var cfg datastore.FindOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if !cfg.PrimaryRead && !c.ds.slot.primary.InTx(ctx) {
		for _, rep := range c.ds.replicaOrder() {
			if rep.store == nil {
				continue
			}
			cur, err := rep.store.Collection(c.name).Find(ctx, filter, opts...)
			if err == nil {
				return cur, nil
			}
		}
	}
	return c.ds.slot.primary.Collection(c.name).Find(ctx, filter, opts...)
}

func (c *routedCollection) Count(ctx context.Context, filter datastore.Filter) (int64, error) {
	if !c.ds.slot.primary.InTx(ctx) {
		for _, rep := range c.ds.replicaOrder() {
			if rep.store == nil {
				continue
			}
			n, err := rep.store.Collection(c.name).Count(ctx, filter)
			if err == nil {
				return n, nil
			}
		}
	}
	return c.ds.slot.primary.Collection(c.name).Count(ctx, filter)
}

func (c *routedCollection) Insert(ctx context.Context, doc any) error {
	return c.ds.slot.primary.Collection(c.name).Insert(ctx, doc)
}
func (c *routedCollection) Replace(ctx context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	return c.ds.slot.primary.Collection(c.name).Replace(ctx, filter, doc, opts...)
}
func (c *routedCollection) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
	return c.ds.slot.primary.Collection(c.name).UpdateOne(ctx, filter, update, opts...)
}
func (c *routedCollection) UpdateMany(ctx context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	return c.ds.slot.primary.Collection(c.name).UpdateMany(ctx, filter, update)
}
func (c *routedCollection) FindOneAndUpdate(ctx context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	return c.ds.slot.primary.Collection(c.name).FindOneAndUpdate(ctx, filter, update, out, opts...)
}
func (c *routedCollection) DeleteOne(ctx context.Context, filter datastore.Filter) (int64, error) {
	return c.ds.slot.primary.Collection(c.name).DeleteOne(ctx, filter)
}
func (c *routedCollection) DeleteMany(ctx context.Context, filter datastore.Filter) (int64, error) {
	return c.ds.slot.primary.Collection(c.name).DeleteMany(ctx, filter)
}
func (c *routedCollection) LockForUpdate(ctx context.Context, filter datastore.Filter) error {
	return c.ds.slot.primary.Collection(c.name).LockForUpdate(ctx, filter)
}

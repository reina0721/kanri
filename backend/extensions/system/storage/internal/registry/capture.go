package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

var _ storage.DatastoreCaptureCoordinator = (*Registry)(nil)

type dsCaptureState struct {
	fence sync.RWMutex

	mu      sync.Mutex
	closed  bool
	events  []storage.DatastoreChangeEvent
	handles []*dsHandle
	storeID string
	reg     *Registry
}

func (s *dsCaptureState) record(ev storage.DatastoreChangeEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	// Cap in-memory queue growth by collapsing to per-collection full rescan when a single
	// collection accumulates excessive individual change events.
	const maxQueuedEvents = 50000
	if len(s.events) >= maxQueuedEvents {
		s.events = append(s.events[:0], storage.DatastoreChangeEvent{
			Collection: ev.Collection,
			FullRescan: true,
		})
		return
	}
	s.events = append(s.events, ev)
}

func (s *dsCaptureState) Drain() []storage.DatastoreChangeEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) == 0 {
		return nil
	}
	out := s.events
	s.events = nil
	return out
}

func (s *dsCaptureState) AcquireWriteFence(ctx context.Context, timeout time.Duration) (func(), error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	acquired := make(chan struct{})
	var released atomic.Bool
	go func() {
		s.fence.Lock()
		close(acquired)
	}()

	select {
	case <-acquired:
		return func() {
			if released.CompareAndSwap(false, true) {
				s.fence.Unlock()
			}
		}, nil
	case <-waitCtx.Done():
		go func() {
			<-acquired
			if released.CompareAndSwap(false, true) {
				s.fence.Unlock()
			}
		}()
		return nil, fmt.Errorf("acquire datastore write fence: %w", waitCtx.Err())
	}
}

func (s *dsCaptureState) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	handles := append([]*dsHandle(nil), s.handles...)
	s.handles = nil
	s.events = nil
	s.mu.Unlock()

	if s.reg == nil {
		return
	}
	s.reg.mu.Lock()
	for _, h := range handles {
		slot := h.slot.Load()
		if slot == nil || slot.storeID != s.storeID {
			continue
		}
		if cs, ok := unwrapCapturingStore(slot.primary); ok && cs.state == s {
			h.slot.Store(&activeDatastoreSlot{
				storeID:      slot.storeID,
				primary:      cs.inner,
				readReplicas: slot.readReplicas,
				readPref:     slot.readPref,
			})
		}
	}
	s.reg.mu.Unlock()
}

// BeginDatastoreCapture attaches a live write-capture and write-fence interceptor to all
// datastore handles currently bound to storeID. Steady-state traffic outside active online
// migrations pays zero overhead.
func (r *Registry) BeginDatastoreCapture(storeID string) (storage.DatastoreCaptureSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.opened[storeID]; !ok {
		return nil, fmt.Errorf("%w: %q", ErrStoreNotFound, storeID)
	}
	st := &dsCaptureState{
		storeID: storeID,
		reg:     r,
	}
	for _, h := range r.dsHandles {
		slot := h.slot.Load()
		if slot == nil || slot.storeID != storeID || slot.primary == nil {
			continue
		}
		base := slot.primary
		if existing, ok := unwrapCapturingStore(base); ok {
			base = existing.inner
		}
		wrapped := wrapCapturingStore(base, st)
		h.slot.Store(&activeDatastoreSlot{
			storeID:      storeID,
			primary:      wrapped,
			readReplicas: slot.readReplicas,
			readPref:     slot.readPref,
		})
		st.handles = append(st.handles, h)
	}
	return st, nil
}

type capturingStore struct {
	inner datastore.Store
	state *dsCaptureState
}

type capGuardedAdapter struct {
	base  *capturingStore
	inner datastore.GuardedInserter
}

func (a capGuardedAdapter) InsertIfPresent(ctx context.Context, target string, doc any, guardCol string, guard datastore.Filter) (bool, error) {
	a.base.state.fence.RLock()
	defer a.base.state.fence.RUnlock()
	ok, err := a.inner.InsertIfPresent(ctx, target, doc, guardCol, guard)
	if err == nil && ok {
		a.base.recordDocWrite(target, doc, false)
	}
	return ok, err
}

type capReadBatchAdapter struct {
	inner datastore.ReadBatcher
}

func (a capReadBatchAdapter) ExecuteReadBatch(ctx context.Context, ops []datastore.ReadOp) error {
	return a.inner.ExecuteReadBatch(ctx, ops)
}

type capturingWithGuarded struct {
	*capturingStore
	capGuardedAdapter
}

type capturingWithReadBatch struct {
	*capturingStore
	capReadBatchAdapter
}

type capturingWithGuardedAndReadBatch struct {
	*capturingStore
	capGuardedAdapter
	capReadBatchAdapter
}

func wrapCapturingStore(inner datastore.Store, state *dsCaptureState) datastore.Store {
	base := &capturingStore{inner: inner, state: state}
	gi, hasGI := inner.(datastore.GuardedInserter)
	rb, hasRB := inner.(datastore.ReadBatcher)
	switch {
	case hasGI && hasRB:
		return &capturingWithGuardedAndReadBatch{
			capturingStore:      base,
			capGuardedAdapter:   capGuardedAdapter{base: base, inner: gi},
			capReadBatchAdapter: capReadBatchAdapter{inner: rb},
		}
	case hasGI:
		return &capturingWithGuarded{
			capturingStore:    base,
			capGuardedAdapter: capGuardedAdapter{base: base, inner: gi},
		}
	case hasRB:
		return &capturingWithReadBatch{
			capturingStore:      base,
			capReadBatchAdapter: capReadBatchAdapter{inner: rb},
		}
	default:
		return base
	}
}

func unwrapCapturingStore(s datastore.Store) (*capturingStore, bool) {
	switch v := s.(type) {
	case *capturingStore:
		return v, true
	case *capturingWithGuarded:
		return v.capturingStore, true
	case *capturingWithReadBatch:
		return v.capturingStore, true
	case *capturingWithGuardedAndReadBatch:
		return v.capturingStore, true
	default:
		return nil, false
	}
}

func (s *capturingStore) Unwrap() datastore.Store { return s.inner }
func (s *capturingStore) ID() string              { return s.inner.ID() }
func (s *capturingStore) Driver() string          { return s.inner.Driver() }
func (s *capturingStore) InTx(ctx context.Context) bool {
	return s.inner.InTx(ctx)
}
func (s *capturingStore) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	s.state.fence.RLock()
	defer s.state.fence.RUnlock()
	return s.inner.WithinTx(ctx, fn)
}
func (s *capturingStore) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error {
	return s.inner.EnsureSchema(ctx, spec)
}
func (s *capturingStore) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	return s.inner.InspectSchema(ctx, spec)
}
func (s *capturingStore) CollectionStats(ctx context.Context, names []string) ([]datastore.CollectionStat, error) {
	return s.inner.CollectionStats(ctx, names)
}
func (s *capturingStore) Ping(ctx context.Context) error       { return s.inner.Ping(ctx) }
func (s *capturingStore) Capabilities() datastore.Capabilities { return s.inner.Capabilities() }
func (s *capturingStore) Close(ctx context.Context) error      { return s.inner.Close(ctx) }

func (s *capturingStore) EnsureSchemas(ctx context.Context, specs []datastore.SchemaSpec) error {
	if sb, ok := s.inner.(datastore.SchemaBatcher); ok {
		return sb.EnsureSchemas(ctx, specs)
	}
	return datastore.EnsureSchemas(ctx, s.inner, specs)
}

func (s *capturingStore) EnsureSeeds(ctx context.Context, col string, recs []datastore.SeedRecord) error {
	s.state.fence.RLock()
	defer s.state.fence.RUnlock()
	err := datastore.EnsureSeeds(ctx, s.inner, col, recs)
	if err == nil && len(recs) > 0 {
		s.state.record(storage.DatastoreChangeEvent{Collection: col, FullRescan: true})
	}
	return err
}

func (s *capturingStore) GroupCount(ctx context.Context, spec datastore.GroupCountSpec) ([]datastore.GroupBucket, error) {
	if gc, ok := s.inner.(datastore.GroupCounter); ok {
		return gc.GroupCount(ctx, spec)
	}
	return datastore.GroupCount(ctx, s.inner, spec)
}

func (s *capturingStore) EngineStats(ctx context.Context) (datastore.EngineStats, error) {
	if es, ok := datastore.AsEngineStatser(s.inner); ok {
		return es.EngineStats(ctx)
	}
	return datastore.EngineStats{Driver: s.inner.Driver(), Supported: false}, nil
}

func (s *capturingStore) InsertBatch(ctx context.Context, col string, docs []any) error {
	s.state.fence.RLock()
	defer s.state.fence.RUnlock()
	err := datastore.InsertBatch(ctx, s.inner, col, docs)
	if err == nil {
		for _, doc := range docs {
			s.recordDocWrite(col, doc, false)
		}
	}
	return err
}

func (s *capturingStore) Collection(name string) datastore.Collection {
	return &capturingCollection{
		inner: s.inner.Collection(name),
		name:  name,
		store: s,
	}
}

func (s *capturingStore) recordDocWrite(col string, doc any, deleted bool) {
	if id, ok := extractDocID(doc); ok {
		s.state.record(storage.DatastoreChangeEvent{Collection: col, DocID: id, Deleted: deleted})
		return
	}
	s.state.record(storage.DatastoreChangeEvent{Collection: col, FullRescan: true, Deleted: deleted})
}

func (s *capturingStore) recordFilterWrite(col string, filter datastore.Filter, deleted bool) {
	if id, ok := extractFilterID(filter); ok {
		s.state.record(storage.DatastoreChangeEvent{Collection: col, DocID: id, Deleted: deleted})
		return
	}
	s.state.record(storage.DatastoreChangeEvent{Collection: col, FullRescan: true, Deleted: deleted})
}

func extractDocID(doc any) (any, bool) {
	switch m := doc.(type) {
	case map[string]any:
		if id, ok := m["_id"]; ok && id != nil && id != "" {
			return id, true
		}
		return nil, false
	default:
		raw, err := json.Marshal(doc)
		if err != nil {
			return nil, false
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, false
		}
		if id, ok := obj["_id"]; ok && id != nil && id != "" {
			return id, true
		}
		return nil, false
	}
}

func extractFilterID(f datastore.Filter) (any, bool) {
	switch f.Op {
	case datastore.OpEq:
		if f.Field == "_id" && f.Value != nil {
			return f.Value, true
		}
	case datastore.OpAnd:
		for _, child := range f.Children {
			if id, ok := extractFilterID(child); ok {
				return id, true
			}
		}
	}
	return nil, false
}

type capturingCollection struct {
	inner datastore.Collection
	name  string
	store *capturingStore
}

func (c *capturingCollection) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	return c.inner.FindOne(ctx, filter, out, opts...)
}

func (c *capturingCollection) Find(ctx context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	return c.inner.Find(ctx, filter, opts...)
}

func (c *capturingCollection) Count(ctx context.Context, filter datastore.Filter) (int64, error) {
	return c.inner.Count(ctx, filter)
}

func (c *capturingCollection) Insert(ctx context.Context, doc any) error {
	c.store.state.fence.RLock()
	defer c.store.state.fence.RUnlock()
	err := c.inner.Insert(ctx, doc)
	if err == nil {
		c.store.recordDocWrite(c.name, doc, false)
	}
	return err
}

func (c *capturingCollection) Replace(ctx context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	c.store.state.fence.RLock()
	defer c.store.state.fence.RUnlock()
	n, err := c.inner.Replace(ctx, filter, doc, opts...)
	if err == nil && n > 0 {
		if id, ok := extractDocID(doc); ok {
			c.store.state.record(storage.DatastoreChangeEvent{Collection: c.name, DocID: id})
		} else {
			c.store.recordFilterWrite(c.name, filter, false)
		}
	}
	return n, err
}

func (c *capturingCollection) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
	c.store.state.fence.RLock()
	defer c.store.state.fence.RUnlock()
	n, err := c.inner.UpdateOne(ctx, filter, update, opts...)
	if err == nil && n > 0 {
		c.store.recordFilterWrite(c.name, filter, false)
	}
	return n, err
}

func (c *capturingCollection) UpdateMany(ctx context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	c.store.state.fence.RLock()
	defer c.store.state.fence.RUnlock()
	n, err := c.inner.UpdateMany(ctx, filter, update)
	if err == nil && n > 0 {
		c.store.state.record(storage.DatastoreChangeEvent{Collection: c.name, FullRescan: true})
	}
	return n, err
}

func (c *capturingCollection) FindOneAndUpdate(ctx context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	c.store.state.fence.RLock()
	defer c.store.state.fence.RUnlock()
	found, err := c.inner.FindOneAndUpdate(ctx, filter, update, out, opts...)
	if err == nil && found {
		if out != nil {
			c.store.recordDocWrite(c.name, out, false)
		} else {
			c.store.recordFilterWrite(c.name, filter, false)
		}
	}
	return found, err
}

func (c *capturingCollection) DeleteOne(ctx context.Context, filter datastore.Filter) (int64, error) {
	c.store.state.fence.RLock()
	defer c.store.state.fence.RUnlock()
	n, err := c.inner.DeleteOne(ctx, filter)
	if err == nil && n > 0 {
		c.store.recordFilterWrite(c.name, filter, true)
	}
	return n, err
}

func (c *capturingCollection) DeleteMany(ctx context.Context, filter datastore.Filter) (int64, error) {
	c.store.state.fence.RLock()
	defer c.store.state.fence.RUnlock()
	n, err := c.inner.DeleteMany(ctx, filter)
	if err == nil && n > 0 {
		c.store.state.record(storage.DatastoreChangeEvent{Collection: c.name, FullRescan: true, Deleted: true})
	}
	return n, err
}

func (c *capturingCollection) LockForUpdate(ctx context.Context, filter datastore.Filter) error {
	return c.inner.LockForUpdate(ctx, filter)
}

var _ = errors.Is

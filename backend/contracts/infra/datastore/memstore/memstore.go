// Package memstore provides a zero-dependency in-memory datastore.Store and Router
// passing the full datastore conformance suite for fast deterministic unit tests.
package memstore

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

type Store struct {
	id string

	txMu    sync.Mutex
	mu      sync.Mutex
	cols    map[string]map[string]map[string]any
	schemas map[string]datastore.SchemaSpec
	closed  bool
}

func New(id string) *Store {
	if id == "" {
		id = "mem"
	}
	return &Store{
		id:      id,
		cols:    map[string]map[string]map[string]any{},
		schemas: map[string]datastore.SchemaSpec{},
	}
}

type txKey struct{ store *Store }

type txState struct {
	snapshot map[string]map[string]map[string]any
}

func (s *Store) ID() string     { return s.id }
func (s *Store) Driver() string { return "memory" }

func (s *Store) Capabilities() datastore.Capabilities {
	return datastore.Capabilities{
		Driver:               "memory",
		EngineVersion:        "memstore-1",
		NativeTransactions:   true,
		NativePartialUnique:  true,
		ManagedTTLSweeper:    true,
		ReadWriteConcurrency: "mutex",
	}
}

func (s *Store) Ping(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return datastore.ErrUnavailable
	}
	return nil
}

func (s *Store) Close(context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func (s *Store) InTx(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Value(txKey{store: s}).(*txState)
	return ok
}

func (s *Store) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.InTx(ctx) {
		return fn(ctx)
	}
	var scope datastore.CommitScope
	err := func() error {
		s.txMu.Lock()
		defer s.txMu.Unlock()

		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return datastore.ErrUnavailable
		}
		snap := cloneCols(s.cols)
		s.mu.Unlock()

		var txCtx context.Context
		txCtx, scope = datastore.BeginCommitScope(ctx)
		txCtx = context.WithValue(txCtx, txKey{store: s}, &txState{snapshot: snap})
		if err := fn(txCtx); err != nil {
			s.mu.Lock()
			s.cols = snap
			s.mu.Unlock()
			return err
		}
		return nil
	}()
	if err != nil {
		return err
	}
	scope.Commit()
	return nil
}

func (s *Store) EnsureSchema(_ context.Context, spec datastore.SchemaSpec) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return datastore.ErrUnavailable
	}
	if _, ok := s.cols[spec.Collection]; !ok {
		s.cols[spec.Collection] = map[string]map[string]any{}
	}
	s.schemas[spec.Collection] = spec
	return nil
}

func (s *Store) InspectSchema(_ context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rep := datastore.SchemaReport{Collection: spec.Collection, OK: true}
	cur, ok := s.schemas[spec.Collection]
	if !ok {
		rep.OK = false
		for _, idx := range spec.Indexes {
			rep.Missing = append(rep.Missing, idx.Name)
		}
		return rep, nil
	}
	present := map[string]datastore.IndexSpec{}
	for _, idx := range cur.Indexes {
		present[idx.Name] = idx
	}
	for _, want := range spec.Indexes {
		got, exists := present[want.Name]
		if !exists {
			rep.OK = false
			rep.Missing = append(rep.Missing, want.Name)
		} else if want.Unique && !got.Unique {
			rep.OK = false
			rep.Drifted = append(rep.Drifted, want.Name)
		}
	}
	return rep, nil
}

func (s *Store) CollectionStats(_ context.Context, names []string) ([]datastore.CollectionStat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]datastore.CollectionStat, 0, len(names))
	for _, n := range names {
		col, ok := s.cols[n]
		out = append(out, datastore.CollectionStat{Name: n, Exists: ok, EstimatedCount: int64(len(col))})
	}
	return out, nil
}

func (s *Store) Collection(name string) datastore.Collection {
	return &memCollection{store: s, name: name}
}

type memCollection struct {
	store *Store
	name  string
}

func (c *memCollection) ensureLocked() map[string]map[string]any {
	col, ok := c.store.cols[c.name]
	if !ok {
		col = map[string]map[string]any{}
		c.store.cols[c.name] = col
	}
	return col
}

func (c *memCollection) checkUniqueLocked(id string, doc map[string]any) error {
	spec, hasSpec := c.store.schemas[c.name]
	if !hasSpec {
		return nil
	}
	col := c.store.cols[c.name]
	for _, idx := range spec.Indexes {
		if !idx.Unique || len(idx.Keys) == 0 {
			continue
		}
		if !idx.PartialFilter.IsEmpty() && !matchFilter(doc, idx.PartialFilter) {
			continue
		}
		candKey := extractIndexTuple(doc, idx.Keys)
		for otherID, otherDoc := range col {
			if otherID == id {
				continue
			}
			if !idx.PartialFilter.IsEmpty() && !matchFilter(otherDoc, idx.PartialFilter) {
				continue
			}
			if reflect.DeepEqual(candKey, extractIndexTuple(otherDoc, idx.Keys)) {
				return fmt.Errorf("%w: index %s", datastore.ErrDuplicateKey, idx.Name)
			}
		}
	}
	return nil
}

func extractIndexTuple(doc map[string]any, keys []datastore.IndexKey) []any {
	tuple := make([]any, len(keys))
	for i, k := range keys {
		v, _ := lookupField(doc, k.Field)
		tuple[i] = normalizeComparable(v)
	}
	return tuple
}

func (c *memCollection) FindOne(_ context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	var o datastore.FindOneOptions
	for _, fn := range opts {
		fn(&o)
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return false, datastore.ErrUnavailable
	}
	matches := c.matchedLocked(filter, o.Sort)
	if len(matches) == 0 {
		return false, nil
	}
	if out != nil {
		if err := datastore.DecodeDocument(matches[0], out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *memCollection) Find(_ context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var o datastore.FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return nil, datastore.ErrUnavailable
	}
	matches := c.matchedLocked(filter, o.Sort)
	if o.Skip > 0 {
		if int(o.Skip) >= len(matches) {
			matches = nil
		} else {
			matches = matches[o.Skip:]
		}
	}
	if o.Limit > 0 && int(o.Limit) < len(matches) {
		matches = matches[:o.Limit]
	}
	copied := make([]map[string]any, len(matches))
	for i, m := range matches {
		copied[i] = cloneMap(m)
	}
	return &memCursor{docs: copied, idx: -1}, nil
}

func (c *memCollection) Count(_ context.Context, filter datastore.Filter) (int64, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return 0, datastore.ErrUnavailable
	}
	return int64(len(c.matchedLocked(filter, nil))), nil
}

func (c *memCollection) Insert(_ context.Context, doc any) error {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return err
	}
	id, ok := datastore.ExtractID(m)
	if !ok {
		id = randHex()
	}
	m["_id"] = id
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return datastore.ErrUnavailable
	}
	col := c.ensureLocked()
	if _, exists := col[id]; exists {
		return datastore.ErrDuplicateKey
	}
	if err := c.checkUniqueLocked(id, m); err != nil {
		return err
	}
	col[id] = cloneMap(m)
	return nil
}

func (c *memCollection) Replace(_ context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return 0, err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return 0, datastore.ErrUnavailable
	}
	col := c.ensureLocked()
	matches := c.matchedLocked(filter, nil)
	if len(matches) == 0 {
		if !o.Upsert {
			return 0, nil
		}
		id, ok := datastore.ExtractID(m)
		if !ok {
			if seed, err := datastore.SeedFromFilter(filter); err == nil {
				if sid, sok := datastore.ExtractID(seed); sok {
					id = sid
				}
			}
		}
		if id == "" {
			id = randHex()
		}
		m["_id"] = id
		if err := c.checkUniqueLocked(id, m); err != nil {
			return 0, err
		}
		col[id] = cloneMap(m)
		return 1, nil
	}
	existingID, _ := matches[0]["_id"].(string)
	m["_id"] = existingID
	if err := c.checkUniqueLocked(existingID, m); err != nil {
		return 0, err
	}
	col[existingID] = cloneMap(m)
	return 1, nil
}

func (c *memCollection) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	found, err := c.FindOneAndUpdate(ctx, filter, update, nil, datastore.WithFAUUpsert(o.Upsert), datastore.WithReturnAfter(true))
	if err != nil || !found {
		return 0, err
	}
	return 1, nil
}

func (c *memCollection) UpdateMany(_ context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return 0, datastore.ErrUnavailable
	}
	col := c.ensureLocked()
	matches := c.matchedLocked(filter, nil)
	for _, m := range matches {
		id, _ := m["_id"].(string)
		next := cloneMap(m)
		if err := datastore.ApplyUpdate(next, update, false); err != nil {
			return 0, err
		}
		next["_id"] = id
		if err := c.checkUniqueLocked(id, next); err != nil {
			return 0, err
		}
		col[id] = next
	}
	return int64(len(matches)), nil
}

func (c *memCollection) FindOneAndUpdate(_ context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return false, datastore.ErrUnavailable
	}
	col := c.ensureLocked()
	matches := c.matchedLocked(filter, o.Sort)
	if len(matches) == 0 {
		if !o.Upsert {
			return false, nil
		}
		m, err := datastore.SeedFromFilter(filter)
		if err != nil {
			return false, err
		}
		if err := datastore.ApplyUpdate(m, update, true); err != nil {
			return false, err
		}
		id, ok := datastore.ExtractID(m)
		if !ok {
			id = randHex()
		}
		m["_id"] = id
		if err := c.checkUniqueLocked(id, m); err != nil {
			return false, err
		}
		col[id] = cloneMap(m)
		if out != nil && o.ReturnAfter {
			if err := datastore.DecodeDocument(m, out); err != nil {
				return false, err
			}
		}
		return true, nil
	}
	before := cloneMap(matches[0])
	id, _ := before["_id"].(string)
	after := cloneMap(before)
	if err := datastore.ApplyUpdate(after, update, false); err != nil {
		return false, err
	}
	after["_id"] = id
	if err := c.checkUniqueLocked(id, after); err != nil {
		return false, err
	}
	col[id] = after
	if out != nil {
		src := after
		if !o.ReturnAfter {
			src = before
		}
		if err := datastore.DecodeDocument(src, out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *memCollection) DeleteOne(_ context.Context, filter datastore.Filter) (int64, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return 0, datastore.ErrUnavailable
	}
	matches := c.matchedLocked(filter, nil)
	if len(matches) == 0 {
		return 0, nil
	}
	id, _ := matches[0]["_id"].(string)
	delete(c.store.cols[c.name], id)
	return 1, nil
}

func (c *memCollection) DeleteMany(_ context.Context, filter datastore.Filter) (int64, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if c.store.closed {
		return 0, datastore.ErrUnavailable
	}
	matches := c.matchedLocked(filter, nil)
	for _, m := range matches {
		id, _ := m["_id"].(string)
		delete(c.store.cols[c.name], id)
	}
	return int64(len(matches)), nil
}

func (c *memCollection) LockForUpdate(ctx context.Context, _ datastore.Filter) error {
	if !c.store.InTx(ctx) {
		return datastore.ErrTxRequired
	}
	return nil
}

func (c *memCollection) matchedLocked(filter datastore.Filter, sortKeys []datastore.SortKey) []map[string]any {
	col := c.store.cols[c.name]
	var out []map[string]any
	for _, doc := range col {
		if matchFilter(doc, filter) {
			out = append(out, doc)
		}
	}
	if len(sortKeys) > 0 {
		slices.SortFunc(out, func(a, b map[string]any) int {
			for _, k := range sortKeys {
				va, _ := lookupField(a, k.Field)
				vb, _ := lookupField(b, k.Field)
				c := compareValues(va, vb)
				if c != 0 {
					if k.Desc {
						return -c
					}
					return c
				}
			}
			return 0
		})
	}
	return out
}

func lookupField(doc map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var cur any = doc
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		val, exists := m[p]
		if !exists {
			return nil, false
		}
		cur = val
	}
	return cur, true
}

func matchFilter(doc map[string]any, f datastore.Filter) bool {
	switch f.Op {
	case "", datastore.OpAll:
		return true
	case datastore.OpAnd:
		for _, c := range f.Children {
			if !matchFilter(doc, c) {
				return false
			}
		}
		return true
	case datastore.OpOr:
		for _, c := range f.Children {
			if matchFilter(doc, c) {
				return true
			}
		}
		return false
	case datastore.OpNot:
		if len(f.Children) != 1 {
			return false
		}
		return !matchFilter(doc, f.Children[0])
	}
	val, exists := lookupField(doc, f.Field)
	switch f.Op {
	case datastore.OpExists:
		want, _ := f.Value.(bool)
		return exists == want
	case datastore.OpType:
		if !exists {
			return false
		}
		return valueTypeOf(val) == f.Value
	case datastore.OpEq:
		if f.Value == nil {
			return !exists || val == nil
		}
		return exists && compareValues(val, f.Value) == 0
	case datastore.OpNe:
		if f.Value == nil {
			return exists && val != nil
		}
		return !exists || compareValues(val, f.Value) != 0
	case datastore.OpGt:
		return exists && val != nil && compareValues(val, f.Value) > 0
	case datastore.OpGte:
		return exists && val != nil && compareValues(val, f.Value) >= 0
	case datastore.OpLt:
		return exists && val != nil && compareValues(val, f.Value) < 0
	case datastore.OpLte:
		return exists && val != nil && compareValues(val, f.Value) <= 0
	case datastore.OpIn:
		for _, cand := range f.Values {
			if exists && compareValues(val, cand) == 0 {
				return true
			}
		}
		return false
	case datastore.OpNin:
		for _, cand := range f.Values {
			if exists && compareValues(val, cand) == 0 {
				return false
			}
		}
		return true
	case datastore.OpContainsFold:
		s, ok := val.(string)
		sub, _ := f.Value.(string)
		return ok && strings.Contains(strings.ToLower(s), strings.ToLower(sub))
	case datastore.OpPrefixFold:
		s, ok := val.(string)
		pre, _ := f.Value.(string)
		return ok && strings.HasPrefix(strings.ToLower(s), strings.ToLower(pre))
	case datastore.OpArrayContains:
		arr, ok := val.([]any)
		if !ok {
			return false
		}
		for _, elem := range arr {
			if compareValues(elem, f.Value) == 0 {
				return true
			}
		}
		return false
	case datastore.OpArrayContainsAny:
		arr, ok := val.([]any)
		if !ok {
			return false
		}
		for _, elem := range arr {
			for _, cand := range f.Values {
				if compareValues(elem, cand) == 0 {
					return true
				}
			}
		}
		return false
	default:
		return false
	}
}

func valueTypeOf(v any) datastore.ValueType {
	switch v.(type) {
	case nil:
		return datastore.ValueNull
	case string, time.Time:
		return datastore.ValueString
	case bool:
		return datastore.ValueBool
	case int, int32, int64, uint, uint32, uint64, float32, float64:
		return datastore.ValueNumber
	case []any:
		return datastore.ValueArray
	case map[string]any:
		return datastore.ValueObject
	default:
		return datastore.ValueNull
	}
}

func normalizeComparable(v any) any {
	switch x := v.(type) {
	case time.Time:
		return datastore.FormatCanonicalTime(x)
	case *time.Time:
		if x == nil {
			return nil
		}
		return datastore.FormatCanonicalTime(*x)
	case int:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	default:
		return x
	}
}

func compareValues(a, b any) int {
	na, nb := normalizeComparable(a), normalizeComparable(b)
	if na == nil && nb == nil {
		return 0
	}
	if na == nil {
		return -1
	}
	if nb == nil {
		return 1
	}
	switch x := na.(type) {
	case string:
		if y, ok := nb.(string); ok {
			return cmp.Compare(x, y)
		}
	case float64:
		if y, ok := nb.(float64); ok {
			return cmp.Compare(x, y)
		}
	case bool:
		if y, ok := nb.(bool); ok {
			if x == y {
				return 0
			}
			if !x && y {
				return -1
			}
			return 1
		}
	}
	return cmp.Compare(fmt.Sprint(na), fmt.Sprint(nb))
}

func cloneCols(in map[string]map[string]map[string]any) map[string]map[string]map[string]any {
	out := make(map[string]map[string]map[string]any, len(in))
	for cName, rows := range in {
		rCopy := make(map[string]map[string]any, len(rows))
		for id, doc := range rows {
			rCopy[id] = cloneMap(doc)
		}
		out[cName] = rCopy
	}
	return out
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneVal(v)
	}
	return out
}

func cloneVal(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneMap(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneVal(e)
		}
		return out
	case []byte:
		return slices.Clone(x)
	default:
		return v
	}
}

func randHex() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type memCursor struct {
	docs []map[string]any
	idx  int
}

func (c *memCursor) Next(context.Context) bool {
	c.idx++
	return c.idx < len(c.docs)
}
func (c *memCursor) Decode(out any) error {
	if c.idx < 0 || c.idx >= len(c.docs) {
		return datastore.ErrNotFound
	}
	return datastore.DecodeDocument(c.docs[c.idx], out)
}
func (c *memCursor) Err() error                  { return nil }
func (c *memCursor) Close(context.Context) error { return nil }

// StaticRouter builds a lightweight datastore.Router for tests where every owner maps
// to a default store unless explicitly bound in overrides.
type StaticRouter struct {
	defaultStore datastore.Store
	overrides    map[string]datastore.Store
}

func NewRouter(defaultStore datastore.Store, overrides map[string]datastore.Store) *StaticRouter {
	return &StaticRouter{defaultStore: defaultStore, overrides: overrides}
}

func (r *StaticRouter) storeFor(ownerID string) datastore.Store {
	if s, ok := r.overrides[ownerID]; ok && s != nil {
		return s
	}
	return r.defaultStore
}

func (r *StaticRouter) For(ownerID string) datastore.Handle {
	return &staticHandle{ownerID: ownerID, st: r.storeFor(ownerID)}
}

func (r *StaticRouter) StoreByID(storeID string) (datastore.Store, bool) {
	if r.defaultStore != nil && r.defaultStore.ID() == storeID {
		return r.defaultStore, true
	}
	for _, s := range r.overrides {
		if s != nil && s.ID() == storeID {
			return s, true
		}
	}
	return nil, false
}

func (r *StaticRouter) SameStore(ownerIDs ...string) bool {
	if len(ownerIDs) <= 1 {
		return true
	}
	first := r.storeFor(ownerIDs[0])
	if first == nil {
		return false
	}
	for _, id := range ownerIDs[1:] {
		s := r.storeFor(id)
		if s == nil || s.ID() != first.ID() {
			return false
		}
	}
	return true
}

func (r *StaticRouter) WithinCoLocatedTx(ctx context.Context, owners []string, fn func(ctx context.Context) error) error {
	if len(owners) == 0 {
		return datastore.ErrInvalidQuery
	}
	if !r.SameStore(owners...) {
		return datastore.ErrCrossStoreTx
	}
	st := r.storeFor(owners[0])
	if st == nil {
		return datastore.ErrUnavailable
	}
	return st.WithinTx(ctx, fn)
}

type staticHandle struct {
	ownerID string
	st      datastore.Store
}

func (h *staticHandle) OwnerID() string { return h.ownerID }
func (h *staticHandle) StoreID() string {
	if h.st == nil {
		return ""
	}
	return h.st.ID()
}
func (h *staticHandle) Store() (datastore.Store, error) {
	if h.st == nil {
		return nil, datastore.ErrUnavailable
	}
	return h.st, nil
}
func (h *staticHandle) OnSwitch(func()) func() { return func() {} }

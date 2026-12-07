// Package memds provides an in-memory transactional datastore.Store and Router for invitations tests.
package memds

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

type Store struct {
	id      string
	mu      sync.Mutex
	cols    map[string][]map[string]any
	schemas map[string]datastore.SchemaSpec
}

func NewStore(id string) *Store {
	return &Store{
		id:      id,
		cols:    make(map[string][]map[string]any),
		schemas: make(map[string]datastore.SchemaSpec),
	}
}

type txKey struct{ store *Store }

func (m *Store) ID() string     { return m.id }
func (m *Store) Driver() string { return "memory" }
func (m *Store) InTx(ctx context.Context) bool {
	v, _ := ctx.Value(txKey{store: m}).(bool)
	return v
}
func (m *Store) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	if m.InTx(ctx) {
		return fn(ctx)
	}
	m.mu.Lock()
	snap := cloneCols(m.cols)
	m.mu.Unlock()
	if err := fn(context.WithValue(ctx, txKey{store: m}, true)); err != nil {
		m.mu.Lock()
		m.cols = snap
		m.mu.Unlock()
		return err
	}
	return nil
}
func (m *Store) EnsureSchema(_ context.Context, spec datastore.SchemaSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.schemas[spec.Collection] = spec
	return nil
}
func (m *Store) InspectSchema(_ context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.schemas[spec.Collection]; !ok {
		names := make([]string, 0, len(spec.Indexes))
		for _, idx := range spec.Indexes {
			names = append(names, idx.Name)
		}
		return datastore.SchemaReport{Collection: spec.Collection, OK: false, Missing: names}, nil
	}
	return datastore.SchemaReport{Collection: spec.Collection, OK: true}, nil
}
func (m *Store) CollectionStats(context.Context, []string) ([]datastore.CollectionStat, error) {
	return nil, nil
}
func (m *Store) Ping(context.Context) error { return nil }
func (m *Store) Capabilities() datastore.Capabilities {
	return datastore.Capabilities{Driver: "memory", NativeTransactions: true}
}
func (m *Store) Close(context.Context) error { return nil }
func (m *Store) Collection(name string) datastore.Collection {
	return &col{store: m, name: name}
}

type col struct {
	store *Store
	name  string
}

func (c *col) checkUnique(doc map[string]any, skipIdx int) error {
	spec, ok := c.store.schemas[c.name]
	if !ok {
		return nil
	}
	for _, idx := range spec.Indexes {
		if !idx.Unique {
			continue
		}
		for i, existing := range c.store.cols[c.name] {
			if i == skipIdx {
				continue
			}
			same := true
			for _, k := range idx.Keys {
				if fmt.Sprint(existing[k.Field]) != fmt.Sprint(doc[k.Field]) {
					same = false
					break
				}
			}
			if same {
				return datastore.ErrDuplicateKey
			}
		}
	}
	return nil
}

func (c *col) FindOne(_ context.Context, filter datastore.Filter, out any, _ ...datastore.FindOneOption) (bool, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	for _, d := range c.store.cols[c.name] {
		if matchFilter(d, filter) {
			if out != nil {
				if err := datastore.DecodeDocument(d, out); err != nil {
					return false, err
				}
			}
			return true, nil
		}
	}
	return false, nil
}

func (c *col) Find(_ context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var o datastore.FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	var rows []map[string]any
	for _, d := range c.store.cols[c.name] {
		if matchFilter(d, filter) {
			rows = append(rows, cloneDoc(d))
		}
	}
	if o.Skip > 0 {
		if int(o.Skip) >= len(rows) {
			rows = nil
		} else {
			rows = rows[o.Skip:]
		}
	}
	if o.Limit > 0 && int(o.Limit) < len(rows) {
		rows = rows[:o.Limit]
	}
	return &cursor{rows: rows, idx: -1}, nil
}

func (c *col) Count(_ context.Context, filter datastore.Filter) (int64, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	var n int64
	for _, d := range c.store.cols[c.name] {
		if matchFilter(d, filter) {
			n++
		}
	}
	return n, nil
}

func (c *col) Insert(_ context.Context, doc any) error {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if err := c.checkUnique(m, -1); err != nil {
		return err
	}
	c.store.cols[c.name] = append(c.store.cols[c.name], m)
	return nil
}

func (c *col) Replace(_ context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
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
	for i, d := range c.store.cols[c.name] {
		if matchFilter(d, filter) {
			if err := c.checkUnique(m, i); err != nil {
				return 0, err
			}
			c.store.cols[c.name][i] = m
			return 1, nil
		}
	}
	if o.Upsert {
		if err := c.checkUnique(m, -1); err != nil {
			return 0, err
		}
		c.store.cols[c.name] = append(c.store.cols[c.name], m)
		return 1, nil
	}
	return 0, nil
}

func (c *col) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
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

func (c *col) UpdateMany(_ context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	var n int64
	for i, d := range c.store.cols[c.name] {
		if matchFilter(d, filter) {
			cp := cloneDoc(d)
			if err := datastore.ApplyUpdate(cp, update, false); err != nil {
				return 0, err
			}
			c.store.cols[c.name][i] = cp
			n++
		}
	}
	return n, nil
}

func (c *col) FindOneAndUpdate(_ context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	for i, d := range c.store.cols[c.name] {
		if matchFilter(d, filter) {
			before := cloneDoc(d)
			after := cloneDoc(d)
			if err := datastore.ApplyUpdate(after, update, false); err != nil {
				return false, err
			}
			if err := c.checkUnique(after, i); err != nil {
				return false, err
			}
			c.store.cols[c.name][i] = after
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
	}
	if !o.Upsert {
		return false, nil
	}
	seed, err := datastore.SeedFromFilter(filter)
	if err != nil {
		return false, err
	}
	if err := datastore.ApplyUpdate(seed, update, true); err != nil {
		return false, err
	}
	if err := c.checkUnique(seed, -1); err != nil {
		return false, err
	}
	c.store.cols[c.name] = append(c.store.cols[c.name], seed)
	if out != nil && o.ReturnAfter {
		if err := datastore.DecodeDocument(seed, out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *col) DeleteOne(_ context.Context, filter datastore.Filter) (int64, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	for i, d := range c.store.cols[c.name] {
		if matchFilter(d, filter) {
			c.store.cols[c.name] = append(c.store.cols[c.name][:i], c.store.cols[c.name][i+1:]...)
			return 1, nil
		}
	}
	return 0, nil
}

func (c *col) DeleteMany(_ context.Context, filter datastore.Filter) (int64, error) {
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	var kept []map[string]any
	var deleted int64
	for _, d := range c.store.cols[c.name] {
		if matchFilter(d, filter) {
			deleted++
			continue
		}
		kept = append(kept, d)
	}
	c.store.cols[c.name] = kept
	return deleted, nil
}

func (c *col) LockForUpdate(ctx context.Context, _ datastore.Filter) error {
	if !c.store.InTx(ctx) {
		return datastore.ErrTxRequired
	}
	return nil
}

type cursor struct {
	rows []map[string]any
	idx  int
}

func (c *cursor) Next(context.Context) bool     { c.idx++; return c.idx < len(c.rows) }
func (c *cursor) Decode(out any) error          { return datastore.DecodeDocument(c.rows[c.idx], out) }
func (c *cursor) Err() error                    { return nil }
func (c *cursor) Close(context.Context) error   { return nil }

func toNum(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func equalVal(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if na, ok := toNum(a); ok {
		if nb, ok := toNum(b); ok {
			return na == nb
		}
	}
	return a == b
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
	case datastore.OpEq:
		v, ok := doc[f.Field]
		if f.Value == nil {
			return !ok || v == nil
		}
		return ok && equalVal(v, f.Value)
	case datastore.OpNe:
		v, ok := doc[f.Field]
		if f.Value == nil {
			return ok && v != nil
		}
		return !ok || !equalVal(v, f.Value)
	case datastore.OpGt:
		na, ok1 := toNum(doc[f.Field])
		nb, ok2 := toNum(f.Value)
		if ok1 && ok2 {
			return na > nb
		}
		sa, ok1 := doc[f.Field].(string)
		sb, ok2 := f.Value.(string)
		return ok1 && ok2 && sa > sb
	case datastore.OpGte:
		na, ok1 := toNum(doc[f.Field])
		nb, ok2 := toNum(f.Value)
		return ok1 && ok2 && na >= nb
	case datastore.OpLt:
		na, ok1 := toNum(doc[f.Field])
		nb, ok2 := toNum(f.Value)
		return ok1 && ok2 && na < nb
	case datastore.OpLte:
		na, ok1 := toNum(doc[f.Field])
		nb, ok2 := toNum(f.Value)
		return ok1 && ok2 && na <= nb
	case datastore.OpContainsFold:
		s, _ := doc[f.Field].(string)
		sub, _ := f.Value.(string)
		return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
	default:
		return false
	}
}

func cloneDoc(d map[string]any) map[string]any {
	raw, _ := datastore.MarshalCanonicalJSON(d)
	var out map[string]any
	_ = datastore.DecodeJSON(raw, &out)
	return out
}

func cloneCols(in map[string][]map[string]any) map[string][]map[string]any {
	out := make(map[string][]map[string]any, len(in))
	for k, docs := range in {
		cp := make([]map[string]any, len(docs))
		for i, d := range docs {
			cp[i] = cloneDoc(d)
		}
		out[k] = cp
	}
	return out
}

type Handle struct {
	owner string
	store *Store
}

func (h Handle) OwnerID() string                 { return h.owner }
func (h Handle) StoreID() string                 { return h.store.ID() }
func (h Handle) Store() (datastore.Store, error) { return h.store, nil }
func (h Handle) OnSwitch(func()) func()          { return func() {} }

type Router struct {
	Default *Store
	ByOwner map[string]*Store
}

func NewRouter(shared *Store) *Router {
	return &Router{Default: shared, ByOwner: map[string]*Store{}}
}

func (r *Router) storeFor(owner string) *Store {
	if st, ok := r.ByOwner[owner]; ok {
		return st
	}
	return r.Default
}

func (r *Router) For(owner string) datastore.Handle {
	return Handle{owner: owner, store: r.storeFor(owner)}
}
func (r *Router) StoreByID(id string) (datastore.Store, bool) {
	if r.Default != nil && r.Default.ID() == id {
		return r.Default, true
	}
	for _, st := range r.ByOwner {
		if st.ID() == id {
			return st, true
		}
	}
	return nil, false
}
func (r *Router) SameStore(owners ...string) bool {
	if len(owners) <= 1 {
		return true
	}
	first := r.storeFor(owners[0])
	for _, o := range owners[1:] {
		if r.storeFor(o) != first {
			return false
		}
	}
	return true
}
func (r *Router) WithinCoLocatedTx(ctx context.Context, owners []string, fn func(context.Context) error) error {
	if !r.SameStore(owners...) {
		return datastore.ErrCrossStoreTx
	}
	return r.storeFor(owners[0]).WithinTx(ctx, fn)
}

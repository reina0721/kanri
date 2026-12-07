// Package memds provides an in-memory ACID transactional datastore.Store and Router
// with snapshot isolation, unique index enforcement, sorting, and live-switch hooks.
package memds

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

func newHexID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type Store struct {
	id         string
	mu         sync.Mutex
	txMu       sync.Mutex
	cols       map[string][]map[string]any
	schemas    map[string]datastore.SchemaSpec
	validators map[string]func(map[string]any) error
	txHook     func(ctx context.Context, next func(context.Context) error) error
}

func NewStore(id string) *Store {
	return &Store{
		id:         id,
		cols:       make(map[string][]map[string]any),
		schemas:    make(map[string]datastore.SchemaSpec),
		validators: make(map[string]func(map[string]any) error),
	}
}

func (m *Store) SetValidator(collection string, fn func(map[string]any) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if fn == nil {
		delete(m.validators, collection)
	} else {
		m.validators[collection] = fn
	}
}

func (m *Store) SetTxHook(fn func(ctx context.Context, next func(context.Context) error) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.txHook = fn
}

type txState struct {
	cols map[string][]map[string]any
}

type txKey struct{ store *Store }

func (m *Store) activeTx(ctx context.Context) (*txState, bool) {
	if ctx == nil {
		return nil, false
	}
	st, ok := ctx.Value(txKey{store: m}).(*txState)
	return st, ok && st != nil
}

func (m *Store) ID() string     { return m.id }
func (m *Store) Driver() string { return "memory" }
func (m *Store) InTx(ctx context.Context) bool {
	_, ok := m.activeTx(ctx)
	return ok
}

func (m *Store) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := m.activeTx(ctx); ok {
		return fn(ctx)
	}
	m.mu.Lock()
	hook := m.txHook
	m.mu.Unlock()
	run := func(runCtx context.Context) error {
		m.txMu.Lock()
		defer m.txMu.Unlock()
		m.mu.Lock()
		staged := &txState{cols: cloneCols(m.cols)}
		m.mu.Unlock()
		txCtx := context.WithValue(runCtx, txKey{store: m}, staged)
		if err := fn(txCtx); err != nil {
			return err
		}
		m.mu.Lock()
		m.cols = staged.cols
		m.mu.Unlock()
		return nil
	}
	if hook != nil {
		return hook(ctx, run)
	}
	return run(ctx)
}

func (m *Store) EnsureSchema(ctx context.Context, spec datastore.SchemaSpec) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.schemas[spec.Collection] = spec
	return nil
}

func (m *Store) InspectSchema(ctx context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	if err := ctx.Err(); err != nil {
		return datastore.SchemaReport{}, err
	}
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
	return datastore.Capabilities{Driver: "memory", NativeTransactions: true, NativePartialUnique: true}
}
func (m *Store) Close(context.Context) error { return nil }
func (m *Store) Collection(name string) datastore.Collection {
	return &col{store: m, name: name}
}

type col struct {
	store *Store
	name  string
}

func (c *col) withCols(ctx context.Context, write bool, fn func(cols map[string][]map[string]any, validator func(map[string]any) error) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if tx, ok := c.store.activeTx(ctx); ok {
		c.store.mu.Lock()
		v := c.store.validators[c.name]
		c.store.mu.Unlock()
		return fn(tx.cols, v)
	}
	if write {
		c.store.txMu.Lock()
		defer c.store.txMu.Unlock()
	}
	c.store.mu.Lock()
	v := c.store.validators[c.name]
	defer c.store.mu.Unlock()
	return fn(c.store.cols, v)
}

func runValidator(v func(map[string]any) error, doc map[string]any) error {
	if v != nil {
		return v(doc)
	}
	return nil
}

func (c *col) checkUnique(cols map[string][]map[string]any, doc map[string]any, skipIdx int) error {
	if id, ok := doc["_id"]; ok && id != nil {
		for i, existing := range cols[c.name] {
			if i == skipIdx {
				continue
			}
			if equalVal(existing["_id"], id) {
				return datastore.ErrDuplicateKey
			}
		}
	}
	spec, ok := c.store.schemas[c.name]
	if !ok {
		return nil
	}
	for _, idx := range spec.Indexes {
		if !idx.Unique {
			continue
		}
		if !idx.PartialFilter.IsEmpty() && !matchFilter(doc, idx.PartialFilter) {
			continue
		}
		for i, existing := range cols[c.name] {
			if i == skipIdx {
				continue
			}
			if !idx.PartialFilter.IsEmpty() && !matchFilter(existing, idx.PartialFilter) {
				continue
			}
			same := true
			for _, k := range idx.Keys {
				ev, eok := existing[k.Field]
				dv, dok := doc[k.Field]
				if !eok || !dok || ev == nil || dv == nil || !equalVal(ev, dv) {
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

func (c *col) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	var o datastore.FindOneOptions
	for _, fn := range opts {
		fn(&o)
	}
	var matched map[string]any
	err := c.withCols(ctx, false, func(cols map[string][]map[string]any, _ func(map[string]any) error) error {
		var rows []map[string]any
		for _, d := range cols[c.name] {
			if matchFilter(d, filter) {
				rows = append(rows, cloneDoc(d))
			}
		}
		if len(rows) == 0 {
			return nil
		}
		if len(o.Sort) > 0 {
			sortDocs(rows, o.Sort)
		}
		matched = rows[0]
		return nil
	})
	if err != nil || matched == nil {
		return false, err
	}
	if out != nil {
		if err := datastore.DecodeDocument(matched, out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *col) Find(ctx context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var o datastore.FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	var rows []map[string]any
	err := c.withCols(ctx, false, func(cols map[string][]map[string]any, _ func(map[string]any) error) error {
		for _, d := range cols[c.name] {
			if matchFilter(d, filter) {
				rows = append(rows, cloneDoc(d))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(o.Sort) > 0 {
		sortDocs(rows, o.Sort)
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

func (c *col) Count(ctx context.Context, filter datastore.Filter) (int64, error) {
	var n int64
	err := c.withCols(ctx, false, func(cols map[string][]map[string]any, _ func(map[string]any) error) error {
		for _, d := range cols[c.name] {
			if matchFilter(d, filter) {
				n++
			}
		}
		return nil
	})
	return n, err
}

func (c *col) Insert(ctx context.Context, doc any) error {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return err
	}
	if id, ok := datastore.ExtractID(m); !ok {
		m["_id"] = newHexID()
	} else {
		m["_id"] = id
	}
	m = canonicalizeDoc(m)
	return c.withCols(ctx, true, func(cols map[string][]map[string]any, v func(map[string]any) error) error {
		if err := runValidator(v, m); err != nil {
			return err
		}
		if err := c.checkUnique(cols, m, -1); err != nil {
			return err
		}
		cols[c.name] = append(cols[c.name], m)
		return nil
	})
}

func (c *col) Replace(ctx context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return 0, err
	}
	m = canonicalizeDoc(m)
	var matched int64
	err = c.withCols(ctx, true, func(cols map[string][]map[string]any, v func(map[string]any) error) error {
		for i, d := range cols[c.name] {
			if matchFilter(d, filter) {
				if _, hasID := m["_id"]; !hasID {
					m["_id"] = d["_id"]
				}
				if err := runValidator(v, m); err != nil {
					return err
				}
				if err := c.checkUnique(cols, m, i); err != nil {
					return err
				}
				cols[c.name][i] = m
				matched = 1
				return nil
			}
		}
		if o.Upsert {
			if _, hasID := m["_id"]; !hasID {
				m["_id"] = newHexID()
			}
			if err := runValidator(v, m); err != nil {
				return err
			}
			if err := c.checkUnique(cols, m, -1); err != nil {
				return err
			}
			cols[c.name] = append(cols[c.name], m)
			matched = 1
		}
		return nil
	})
	return matched, err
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

func (c *col) UpdateMany(ctx context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	var n int64
	err := c.withCols(ctx, true, func(cols map[string][]map[string]any, v func(map[string]any) error) error {
		for i, d := range cols[c.name] {
			if matchFilter(d, filter) {
				cp := cloneDoc(d)
				if err := datastore.ApplyUpdate(cp, update, false); err != nil {
					return err
				}
				cp = canonicalizeDoc(cp)
				if err := runValidator(v, cp); err != nil {
					return err
				}
				if err := c.checkUnique(cols, cp, i); err != nil {
					return err
				}
				cols[c.name][i] = cp
				n++
			}
		}
		return nil
	})
	return n, err
}

func (c *col) FindOneAndUpdate(ctx context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	var found bool
	var result map[string]any
	err := c.withCols(ctx, true, func(cols map[string][]map[string]any, v func(map[string]any) error) error {
		for i, d := range cols[c.name] {
			if matchFilter(d, filter) {
				before := cloneDoc(d)
				after := cloneDoc(d)
				if err := datastore.ApplyUpdate(after, update, false); err != nil {
					return err
				}
				after["_id"] = d["_id"]
				after = canonicalizeDoc(after)
				if err := runValidator(v, after); err != nil {
					return err
				}
				if err := c.checkUnique(cols, after, i); err != nil {
					return err
				}
				cols[c.name][i] = after
				found = true
				if o.ReturnAfter {
					result = after
				} else {
					result = before
				}
				return nil
			}
		}
		if !o.Upsert {
			return nil
		}
		seed, err := datastore.SeedFromFilter(filter)
		if err != nil {
			return err
		}
		if err := datastore.ApplyUpdate(seed, update, true); err != nil {
			return err
		}
		if _, hasID := seed["_id"]; !hasID {
			seed["_id"] = newHexID()
		}
		seed = canonicalizeDoc(seed)
		if err := runValidator(v, seed); err != nil {
			return err
		}
		if err := c.checkUnique(cols, seed, -1); err != nil {
			return err
		}
		cols[c.name] = append(cols[c.name], seed)
		found = true
		if o.ReturnAfter {
			result = seed
		}
		return nil
	})
	if err != nil || !found {
		return false, err
	}
	if out != nil && result != nil {
		if err := datastore.DecodeDocument(result, out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *col) DeleteOne(ctx context.Context, filter datastore.Filter) (int64, error) {
	var deleted int64
	err := c.withCols(ctx, true, func(cols map[string][]map[string]any, _ func(map[string]any) error) error {
		for i, d := range cols[c.name] {
			if matchFilter(d, filter) {
				cols[c.name] = append(cols[c.name][:i], cols[c.name][i+1:]...)
				deleted = 1
				return nil
			}
		}
		return nil
	})
	return deleted, err
}

func (c *col) DeleteMany(ctx context.Context, filter datastore.Filter) (int64, error) {
	var deleted int64
	err := c.withCols(ctx, true, func(cols map[string][]map[string]any, _ func(map[string]any) error) error {
		var kept []map[string]any
		for _, d := range cols[c.name] {
			if matchFilter(d, filter) {
				deleted++
				continue
			}
			kept = append(kept, d)
		}
		cols[c.name] = kept
		return nil
	})
	return deleted, err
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

func (c *cursor) Next(context.Context) bool   { c.idx++; return c.idx < len(c.rows) }
func (c *cursor) Decode(out any) error        { return datastore.DecodeDocument(c.rows[c.idx], out) }
func (c *cursor) Err() error                  { return nil }
func (c *cursor) Close(context.Context) error { return nil }

func normalizeScalar(v any) any {
	switch x := v.(type) {
	case time.Time:
		return datastore.FormatCanonicalTime(x)
	case *time.Time:
		if x == nil {
			return nil
		}
		return datastore.FormatCanonicalTime(*x)
	default:
		return v
	}
}

func toNum(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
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
	a = normalizeScalar(a)
	b = normalizeScalar(b)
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

func compareVals(a, b any) (int, bool) {
	a = normalizeScalar(a)
	b = normalizeScalar(b)
	if na, ok := toNum(a); ok {
		if nb, ok := toNum(b); ok {
			if na < nb {
				return -1, true
			}
			if na > nb {
				return 1, true
			}
			return 0, true
		}
	}
	if sa, ok := a.(string); ok {
		if sb, ok := b.(string); ok {
			return strings.Compare(sa, sb), true
		}
	}
	return 0, false
}

func sortDocs(rows []map[string]any, keys []datastore.SortKey) {
	sort.SliceStable(rows, func(i, j int) bool {
		for _, k := range keys {
			cmp, ok := compareVals(rows[i][k.Field], rows[j][k.Field])
			if !ok || cmp == 0 {
				continue
			}
			if k.Desc {
				return cmp > 0
			}
			return cmp < 0
		}
		return false
	})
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
		c, ok := compareVals(doc[f.Field], f.Value)
		return ok && c > 0
	case datastore.OpGte:
		c, ok := compareVals(doc[f.Field], f.Value)
		return ok && c >= 0
	case datastore.OpLt:
		c, ok := compareVals(doc[f.Field], f.Value)
		return ok && c < 0
	case datastore.OpLte:
		c, ok := compareVals(doc[f.Field], f.Value)
		return ok && c <= 0
	case datastore.OpIn:
		v, ok := doc[f.Field]
		if !ok {
			return false
		}
		for _, cand := range f.Values {
			if equalVal(v, cand) {
				return true
			}
		}
		return false
	case datastore.OpNin:
		v, ok := doc[f.Field]
		if !ok {
			return true
		}
		for _, cand := range f.Values {
			if equalVal(v, cand) {
				return false
			}
		}
		return true
	case datastore.OpExists:
		_, ok := doc[f.Field]
		want, _ := f.Value.(bool)
		return ok == want
	case datastore.OpType:
		v, ok := doc[f.Field]
		if !ok {
			return false
		}
		typ, _ := f.Value.(datastore.ValueType)
		switch typ {
		case datastore.ValueString:
			_, ok := v.(string)
			return ok
		case datastore.ValueNumber:
			_, ok := toNum(v)
			return ok
		case datastore.ValueBool:
			_, ok := v.(bool)
			return ok
		case datastore.ValueArray:
			_, ok := v.([]any)
			return ok
		case datastore.ValueObject:
			_, ok := v.(map[string]any)
			return ok
		case datastore.ValueNull:
			return v == nil
		}
		return false
	case datastore.OpContainsFold:
		s, _ := doc[f.Field].(string)
		sub, _ := f.Value.(string)
		return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
	case datastore.OpArrayContains:
		arr, _ := doc[f.Field].([]any)
		for _, elem := range arr {
			if equalVal(elem, f.Value) {
				return true
			}
		}
		return false
	case datastore.OpArrayContainsAny:
		arr, _ := doc[f.Field].([]any)
		for _, elem := range arr {
			for _, cand := range f.Values {
				if equalVal(elem, cand) {
					return true
				}
			}
		}
		return false
	default:
		return false
	}
}

func canonicalizeDoc(d map[string]any) map[string]any {
	raw, _ := datastore.MarshalCanonicalJSON(d)
	var out map[string]any
	_ = datastore.DecodeJSON(raw, &out)
	return out
}

func cloneDoc(d map[string]any) map[string]any {
	return canonicalizeDoc(d)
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

type handle struct {
	router *Router
	owner  string
}

func (h handle) OwnerID() string { return h.owner }
func (h handle) StoreID() string {
	st := h.router.storeFor(h.owner)
	if st == nil {
		return ""
	}
	return st.ID()
}
func (h handle) Store() (datastore.Store, error) {
	st := h.router.storeFor(h.owner)
	if st == nil {
		return nil, datastore.ErrUnavailable
	}
	return st, nil
}
func (h handle) OnSwitch(fn func()) func() {
	return h.router.addSwitchListener(h.owner, fn)
}

type Router struct {
	mu        sync.Mutex
	Default   *Store
	ByOwner   map[string]*Store
	listeners map[string][]func()
}

func NewRouter(shared *Store) *Router {
	return &Router{
		Default:   shared,
		ByOwner:   map[string]*Store{},
		listeners: map[string][]func(){},
	}
}

func (r *Router) storeFor(owner string) *Store {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st, ok := r.ByOwner[owner]; ok {
		return st
	}
	return r.Default
}

func (r *Router) addSwitchListener(owner string, fn func()) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listeners[owner] = append(r.listeners[owner], fn)
	return func() {}
}

func (r *Router) Switch(owner string, next *Store) {
	r.mu.Lock()
	r.ByOwner[owner] = next
	cbs := append([]func(){}, r.listeners[owner]...)
	r.mu.Unlock()
	for _, fn := range cbs {
		if fn != nil {
			fn()
		}
	}
}

func (r *Router) For(owner string) datastore.Handle {
	return handle{router: r, owner: owner}
}

func (r *Router) StoreByID(id string) (datastore.Store, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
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
	st := r.storeFor(owners[0])
	if st == nil {
		return datastore.ErrUnavailable
	}
	return st.WithinTx(ctx, fn)
}

func (m *Store) DumpDoc(collection string, filter datastore.Filter) (map[string]any, bool) {
	var out map[string]any
	found, _ := m.Collection(collection).FindOne(context.Background(), filter, &out)
	return out, found
}

func (m *Store) String() string { return fmt.Sprintf("memds(%s)", m.id) }

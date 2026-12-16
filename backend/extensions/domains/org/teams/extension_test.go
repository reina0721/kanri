package teams_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
)

type descSink struct{ items []storage.DomainDescriptor }

func (s *descSink) AddDescriptor(d storage.DomainDescriptor) error {
	s.items = append(s.items, d)
	return nil
}

type inspectSink struct{ items []maintenance.Inspection }

func (s *inspectSink) AddInspection(i maintenance.Inspection) error {
	s.items = append(s.items, i)
	return nil
}

type testCacheNS struct {
	mu     sync.Mutex
	values map[string]any
	purges int
}

func (n *testCacheNS) GetOrLoad(ctx context.Context, key string, load func(context.Context) (hotcache.Entry, error)) (any, error) {
	n.mu.Lock()
	if v, ok := n.values[key]; ok {
		n.mu.Unlock()
		return v, nil
	}
	n.mu.Unlock()
	ent, err := load(ctx)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	n.values[key] = ent.Value
	n.mu.Unlock()
	return ent.Value, nil
}
func (n *testCacheNS) Get(_ context.Context, key string) (any, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	v, ok := n.values[key]
	return v, ok
}
func (n *testCacheNS) Set(_ context.Context, key string, entry hotcache.Entry) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.values[key] = entry.Value
}
func (n *testCacheNS) Delete(key string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.values, key)
}
func (n *testCacheNS) Purge() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.values = map[string]any{}
	n.purges++
}

type testCacheFactory struct {
	namespaces map[string]*testCacheNS
}

func (f *testCacheFactory) Namespace(spec hotcache.Spec) (hotcache.Namespace, error) {
	if f.namespaces == nil {
		f.namespaces = map[string]*testCacheNS{}
	}
	ns := &testCacheNS{values: map[string]any{}}
	f.namespaces[spec.Name] = ns
	return ns, nil
}

type memStore struct {
	id      string
	docs    map[string][]map[string]any
	schemas map[string]datastore.SchemaSpec
}

func newMemStore(id string) *memStore {
	return &memStore{
		id:      id,
		docs:    map[string][]map[string]any{},
		schemas: map[string]datastore.SchemaSpec{},
	}
}

func (s *memStore) ID() string                                              { return s.id }
func (s *memStore) Driver() string                                          { return "memory" }
func (s *memStore) Collection(name string) datastore.Collection             { return &memCol{st: s, name: name} }
func (s *memStore) WithinTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
func (s *memStore) InTx(context.Context) bool                               { return false }
func (s *memStore) Ping(context.Context) error                              { return nil }
func (s *memStore) Capabilities() datastore.Capabilities                    { return datastore.Capabilities{Driver: "memory"} }
func (s *memStore) Close(context.Context) error                             { return nil }
func (s *memStore) CollectionStats(_ context.Context, names []string) ([]datastore.CollectionStat, error) {
	out := make([]datastore.CollectionStat, 0, len(names))
	for _, n := range names {
		out = append(out, datastore.CollectionStat{Name: n, Exists: true, EstimatedCount: int64(len(s.docs[n]))})
	}
	return out, nil
}
func (s *memStore) EnsureSchema(_ context.Context, spec datastore.SchemaSpec) error {
	s.schemas[spec.Collection] = spec
	return nil
}
func (s *memStore) InspectSchema(_ context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	rep := datastore.SchemaReport{Collection: spec.Collection, OK: true}
	if _, ok := s.schemas[spec.Collection]; !ok {
		rep.OK = false
		for _, idx := range spec.Indexes {
			rep.Missing = append(rep.Missing, idx.Name)
		}
	}
	return rep, nil
}

type memCol struct {
	st   *memStore
	name string
}

func cloneDoc(m map[string]any) map[string]any {
	raw, _ := datastore.MarshalCanonicalJSON(m)
	var out map[string]any
	_ = datastore.DecodeJSON(raw, &out)
	return out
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
		return len(f.Children) == 1 && !matchFilter(doc, f.Children[0])
	case datastore.OpEq:
		v, ok := doc[f.Field]
		if f.Value == nil {
			return !ok || v == nil
		}
		return ok && eqVal(v, f.Value)
	case datastore.OpNe:
		v, ok := doc[f.Field]
		return !ok || !eqVal(v, f.Value)
	case datastore.OpGt:
		v, ok := doc[f.Field]
		return ok && cmpNum(v, f.Value) > 0
	case datastore.OpExists:
		_, ok := doc[f.Field]
		want, _ := f.Value.(bool)
		return ok == want
	case datastore.OpIn:
		v, ok := doc[f.Field]
		if !ok {
			return false
		}
		for _, cand := range f.Values {
			if eqVal(v, cand) {
				return true
			}
		}
		return false
	case datastore.OpArrayContains:
		raw, ok := doc[f.Field]
		if !ok {
			return false
		}
		arr, ok := raw.([]any)
		if !ok {
			return false
		}
		for _, elem := range arr {
			if eqVal(elem, f.Value) {
				return true
			}
		}
		return false
	case datastore.OpContainsFold:
		raw, ok := doc[f.Field]
		if !ok {
			return false
		}
		s, ok := raw.(string)
		sub, subOk := f.Value.(string)
		return ok && subOk && strings.Contains(strings.ToLower(s), strings.ToLower(sub))
	default:
		return false
	}
}

func eqVal(a, b any) bool {
	if ai, aok := asInt64(a); aok {
		if bi, bok := asInt64(b); bok {
			return ai == bi
		}
	}
	return reflect.DeepEqual(a, b)
}

func cmpNum(a, b any) int {
	ai, aok := asInt64(a)
	bi, bok := asInt64(b)
	if !aok || !bok {
		return 0
	}
	if ai < bi {
		return -1
	}
	if ai > bi {
		return 1
	}
	return 0
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		return int64(x), true
	default:
		return 0, false
	}
}

func (c *memCol) checkUnique(doc map[string]any, skipIdx int) error {
	spec, ok := c.st.schemas[c.name]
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
		for i, existing := range c.st.docs[c.name] {
			if i == skipIdx {
				continue
			}
			if !idx.PartialFilter.IsEmpty() && !matchFilter(existing, idx.PartialFilter) {
				continue
			}
			same := true
			for _, k := range idx.Keys {
				if !eqVal(existing[k.Field], doc[k.Field]) {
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

func (c *memCol) FindOne(_ context.Context, filter datastore.Filter, out any, _ ...datastore.FindOneOption) (bool, error) {
	for _, doc := range c.st.docs[c.name] {
		if matchFilter(doc, filter) {
			return true, datastore.DecodeDocument(doc, out)
		}
	}
	return false, nil
}

type memCursor struct {
	rows []map[string]any
	pos  int
}

func (m *memCursor) Next(context.Context) bool {
	if m.pos >= len(m.rows) {
		return false
	}
	m.pos++
	return true
}
func (m *memCursor) Decode(out any) error   { return datastore.DecodeDocument(m.rows[m.pos-1], out) }
func (m *memCursor) Err() error             { return nil }
func (m *memCursor) Close(context.Context) error { return nil }

func (c *memCol) Find(_ context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var o datastore.FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	var rows []map[string]any
	for _, doc := range c.st.docs[c.name] {
		if matchFilter(doc, filter) {
			rows = append(rows, cloneDoc(doc))
		}
	}
	if o.Skip > 0 {
		if int(o.Skip) >= len(rows) {
			rows = nil
		} else {
			rows = rows[o.Skip:]
		}
	}
	if o.Limit > 0 && int64(len(rows)) > o.Limit {
		rows = rows[:o.Limit]
	}
	return &memCursor{rows: rows}, nil
}

func (c *memCol) Count(_ context.Context, filter datastore.Filter) (int64, error) {
	var n int64
	for _, doc := range c.st.docs[c.name] {
		if matchFilter(doc, filter) {
			n++
		}
	}
	return n, nil
}

func (c *memCol) Insert(_ context.Context, doc any) error {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return err
	}
	if err := c.checkUnique(m, -1); err != nil {
		return err
	}
	c.st.docs[c.name] = append(c.st.docs[c.name], cloneDoc(m))
	return nil
}

func (c *memCol) Replace(_ context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return 0, err
	}
	for i, existing := range c.st.docs[c.name] {
		if matchFilter(existing, filter) {
			c.st.docs[c.name][i] = cloneDoc(m)
			return 1, nil
		}
	}
	if o.Upsert {
		c.st.docs[c.name] = append(c.st.docs[c.name], cloneDoc(m))
		return 1, nil
	}
	return 0, nil
}

func (c *memCol) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
	var o datastore.WriteOptions
	for _, fn := range opts {
		fn(&o)
	}
	found, err := c.FindOneAndUpdate(ctx, filter, update, nil, datastore.WithFAUUpsert(o.Upsert), datastore.WithReturnAfter(true))
	if err != nil {
		return 0, err
	}
	if found {
		return 1, nil
	}
	return 0, nil
}

func (c *memCol) UpdateMany(_ context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	var n int64
	for i, doc := range c.st.docs[c.name] {
		if matchFilter(doc, filter) {
			cp := cloneDoc(doc)
			if err := datastore.ApplyUpdate(cp, update, false); err != nil {
				return n, err
			}
			c.st.docs[c.name][i] = cp
			n++
		}
	}
	return n, nil
}

func (c *memCol) FindOneAndUpdate(_ context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	for i, doc := range c.st.docs[c.name] {
		if matchFilter(doc, filter) {
			cp := cloneDoc(doc)
			if err := datastore.ApplyUpdate(cp, update, false); err != nil {
				return false, err
			}
			if err := c.checkUnique(cp, i); err != nil {
				return false, err
			}
			c.st.docs[c.name][i] = cp
			if out != nil {
				return true, datastore.DecodeDocument(cp, out)
			}
			return true, nil
		}
	}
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
	c.st.docs[c.name] = append(c.st.docs[c.name], cloneDoc(m))
	if out != nil {
		return true, datastore.DecodeDocument(m, out)
	}
	return true, nil
}

func (c *memCol) DeleteOne(_ context.Context, filter datastore.Filter) (int64, error) {
	for i, doc := range c.st.docs[c.name] {
		if matchFilter(doc, filter) {
			c.st.docs[c.name] = append(c.st.docs[c.name][:i], c.st.docs[c.name][i+1:]...)
			return 1, nil
		}
	}
	return 0, nil
}

func (c *memCol) DeleteMany(_ context.Context, filter datastore.Filter) (int64, error) {
	var kept []map[string]any
	var deleted int64
	for _, doc := range c.st.docs[c.name] {
		if matchFilter(doc, filter) {
			deleted++
			continue
		}
		kept = append(kept, doc)
	}
	c.st.docs[c.name] = kept
	return deleted, nil
}

func (c *memCol) LockForUpdate(context.Context, datastore.Filter) error { return nil }

type testHandle struct {
	owner     string
	st        datastore.Store
	callbacks []func()
}

func (h *testHandle) OwnerID() string               { return h.owner }
func (h *testHandle) StoreID() string               { return h.st.ID() }
func (h *testHandle) Store() (datastore.Store, error) { return h.st, nil }
func (h *testHandle) OnSwitch(fn func()) func() {
	h.callbacks = append(h.callbacks, fn)
	return func() {}
}
func (h *testHandle) triggerSwitch(next datastore.Store) {
	h.st = next
	for _, fn := range h.callbacks {
		fn()
	}
}

type testRouter struct {
	handles map[string]*testHandle
}

func (r *testRouter) For(ownerID string) datastore.Handle { return r.handles[ownerID] }
func (r *testRouter) StoreByID(storeID string) (datastore.Store, bool) {
	for _, h := range r.handles {
		if h.st.ID() == storeID {
			return h.st, true
		}
	}
	return nil, false
}
func (r *testRouter) SameStore(ownerIDs ...string) bool { return true }
func (r *testRouter) WithinCoLocatedTx(ctx context.Context, owners []string, fn func(context.Context) error) error {
	return r.handles[owners[0]].st.WithinTx(ctx, fn)
}

func TestTeamsDescriptorStoreAndOnSwitchPurge(t *testing.T) {
	raw, err := os.ReadFile("extension.json")
	if err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	if strings.Contains(string(raw), "database.connection") || strings.Contains(string(raw), "transaction.within") || strings.Contains(string(raw), "database.setup") {
		t.Fatalf("extension.json still references legacy database/transaction capabilities")
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("invalid extension.json: %v", err)
	}

	dsSink := &descSink{}
	if err := teams.RegisterSetup(teams.SetupInputs{Descriptors: dsSink}); err != nil {
		t.Fatalf("RegisterSetup: %v", err)
	}
	if len(dsSink.items) != 1 {
		t.Fatalf("expected 1 descriptor, got %d", len(dsSink.items))
	}
	desc := dsSink.items[0]
	if desc.OwnerID != "domains.teams" || desc.Group != "org" || desc.DefaultRole != storage.RoleData || desc.Order != 40 {
		t.Fatalf("unexpected descriptor metadata: %+v", desc)
	}
	if !slices.Equal(desc.Collections, []string{"org_teams", "org_team_members", "org_reporting_lines", "org_team_state"}) {
		t.Fatalf("unexpected collections: %v", desc.Collections)
	}

	st := newMemStore("primary")
	handle := &testHandle{owner: "domains.teams", st: st}
	router := &testRouter{handles: map[string]*testHandle{"domains.teams": handle}}

	// Inspection before Prepare flags missing indexes.
	inSink := &inspectSink{}
	if err := teams.RegisterIndexInspections(teams.IndexInspectionInputs{Router: router, Out: inSink}); err != nil {
		t.Fatalf("RegisterIndexInspections: %v", err)
	}
	findings, err := inSink.items[0].Inspect(t.Context())
	if err != nil || len(findings) == 0 {
		t.Fatalf("expected missing index findings before Prepare, got findings=%v err=%v", findings, err)
	}

	// Prepare schemas and verify multikey index + zero findings after Prepare.
	if err := desc.Prepare(t.Context(), st); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	var hasMultikey bool
	for _, idx := range st.schemas["org_teams"].Indexes {
		if len(idx.Keys) == 1 && idx.Keys[0].Field == "ancestorTeamIds" && idx.Multikey {
			hasMultikey = true
		}
	}
	if !hasMultikey {
		t.Fatalf("expected ancestorTeamIds multikey index in org_teams schema")
	}
	findings, err = inSink.items[0].Inspect(t.Context())
	if err != nil || len(findings) != 0 {
		t.Fatalf("expected zero findings after Prepare, got findings=%v err=%v", findings, err)
	}

	cacheFactory := &testCacheFactory{}
	out, err := teams.BindStore(teams.StoreInputs{Router: router, Cache: cacheFactory})
	if err != nil {
		t.Fatalf("BindStore: %v", err)
	}

	ctx := t.Context()
	root, err := out.Store.CreateTeam(ctx, api.CreateTeamInput{Slug: "eng", Name: "Engineering", Kind: api.KindDepartment, ActorID: "admin", Now: 1000})
	if err != nil {
		t.Fatalf("CreateTeam root: %v", err)
	}
	child, err := out.Store.CreateTeam(ctx, api.CreateTeamInput{Slug: "platform", Name: "Platform", Kind: api.KindDepartment, ParentTeamID: root.TeamID, ActorID: "admin", Now: 1001})
	if err != nil {
		t.Fatalf("CreateTeam child: %v", err)
	}
	leaf, err := out.Store.CreateTeam(ctx, api.CreateTeamInput{Slug: "storage", Name: "Storage", Kind: api.KindGroup, ParentTeamID: child.TeamID, ActorID: "admin", Now: 1002})
	if err != nil {
		t.Fatalf("CreateTeam leaf: %v", err)
	}

	// Reparent child to root=empty -> cascades ancestorTeamIds on leaf via ArrayContains.
	if _, err := out.Store.UpdateTeam(ctx, api.UpdateTeamInput{TeamID: child.TeamID, ClearParent: true, Now: 1003}); err != nil {
		t.Fatalf("UpdateTeam reparent: %v", err)
	}
	reloadedLeaf, err := out.Store.GetTeam(ctx, leaf.TeamID)
	if err != nil {
		t.Fatalf("GetTeam leaf: %v", err)
	}
	if !slices.Equal(reloadedLeaf.AncestorTeamIDs, []string{child.TeamID}) {
		t.Fatalf("expected cascaded ancestorTeamIds=[%s], got %v", child.TeamID, reloadedLeaf.AncestorTeamIDs)
	}

	// Membership upsert + remove + cache + OnSwitch purge.
	if _, err := out.Store.UpsertMember(ctx, leaf.TeamID, "acct-1", api.RoleMember, "admin", 1004); err != nil {
		t.Fatalf("UpsertMember: %v", err)
	}
	// Updating existing member must not double-increment memberCount.
	if _, err := out.Store.UpsertMember(ctx, leaf.TeamID, "acct-1", api.RoleManager, "admin", 1005); err != nil {
		t.Fatalf("UpsertMember update: %v", err)
	}
	gotLeaf, _ := out.Store.GetTeam(ctx, leaf.TeamID)
	if gotLeaf.MemberCount != 1 {
		t.Fatalf("expected memberCount=1, got %d", gotLeaf.MemberCount)
	}
	direct, eff, err := out.Membership.ResolveAccountTeams(ctx, "acct-1")
	if err != nil || !slices.Equal(direct, []string{leaf.TeamID}) || !slices.Contains(eff, child.TeamID) {
		t.Fatalf("unexpected resolved teams: direct=%v eff=%v err=%v", direct, eff, err)
	}

	ns := cacheFactory.namespaces["teams-membership"]
	if ns == nil {
		t.Fatalf("expected teams-membership cache namespace")
	}
	purgesBefore := ns.purges
	handle.triggerSwitch(newMemStore("secondary"))
	if ns.purges != purgesBefore+1 {
		t.Fatalf("expected OnSwitch to purge teams-membership cache, purges=%d -> %d", purgesBefore, ns.purges)
	}
}

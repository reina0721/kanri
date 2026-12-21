package acl_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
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
	return nil, nil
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

func eqVal(a, b any) bool {
	if ai, aok := asInt64(a); aok {
		if bi, bok := asInt64(b); bok {
			return ai == bi
		}
	}
	return reflect.DeepEqual(a, b)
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
		return ok && eqVal(v, f.Value)
	case datastore.OpGt:
		v, ok := doc[f.Field]
		if !ok {
			return false
		}
		ai, aok := asInt64(v)
		bi, bok := asInt64(f.Value)
		return aok && bok && ai > bi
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
	default:
		return false
	}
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
func (m *memCursor) Decode(out any) error        { return datastore.DecodeDocument(m.rows[m.pos-1], out) }
func (m *memCursor) Err() error                  { return nil }
func (m *memCursor) Close(context.Context) error { return nil }

func (c *memCol) Find(_ context.Context, filter datastore.Filter, _ ...datastore.FindOption) (datastore.Cursor, error) {
	var rows []map[string]any
	for _, doc := range c.st.docs[c.name] {
		if matchFilter(doc, filter) {
			rows = append(rows, cloneDoc(doc))
		}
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
	c.st.docs[c.name] = append(c.st.docs[c.name], cloneDoc(m))
	return nil
}
func (c *memCol) Replace(_ context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return 0, err
	}
	c.st.docs[c.name] = append(c.st.docs[c.name], cloneDoc(m))
	return 1, nil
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

func (h *testHandle) OwnerID() string                 { return h.owner }
func (h *testHandle) StoreID() string                 { return h.st.ID() }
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

func (r *testRouter) For(ownerID string) datastore.Handle               { return r.handles[ownerID] }
func (r *testRouter) StoreByID(string) (datastore.Store, bool)          { return nil, false }
func (r *testRouter) SameStore(...string) bool                          { return true }
func (r *testRouter) WithinCoLocatedTx(ctx context.Context, owners []string, fn func(context.Context) error) error {
	return r.handles[owners[0]].st.WithinTx(ctx, fn)
}

func TestACLDescriptorPresetSeedingLifecycleAndOnSwitch(t *testing.T) {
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
	if err := acl.RegisterSetup(acl.SetupInputs{Descriptors: dsSink}); err != nil {
		t.Fatalf("RegisterSetup: %v", err)
	}
	if len(dsSink.items) != 1 {
		t.Fatalf("expected 1 descriptor, got %d", len(dsSink.items))
	}
	desc := dsSink.items[0]
	if desc.OwnerID != "domains.acl" || desc.Group != "access" || desc.DefaultRole != storage.RoleData || desc.Order != 44 {
		t.Fatalf("unexpected descriptor metadata: %+v", desc)
	}
	if !slices.Equal(desc.TxPartners, []string{"domains.spaces"}) {
		t.Fatalf("expected TxPartners=[domains.spaces], got %v", desc.TxPartners)
	}
	if !slices.Equal(desc.Collections, []string{"acl_rules", "acl_node_policies", "acl_presets", "acl_epochs"}) {
		t.Fatalf("unexpected collections: %v", desc.Collections)
	}

	st := newMemStore("primary")
	handle := &testHandle{owner: "domains.acl", st: st}
	router := &testRouter{handles: map[string]*testHandle{"domains.acl": handle}}

	// Run Prepare twice to verify idempotent builtin preset seeding.
	if err := desc.Prepare(t.Context(), st); err != nil {
		t.Fatalf("Prepare 1: %v", err)
	}
	if err := desc.Prepare(t.Context(), st); err != nil {
		t.Fatalf("Prepare 2: %v", err)
	}

	inSink := &inspectSink{}
	if err := acl.RegisterIndexInspections(acl.IndexInspectionInputs{Router: router, Out: inSink}); err != nil {
		t.Fatalf("RegisterIndexInspections: %v", err)
	}
	if findings, err := inSink.items[0].Inspect(t.Context()); err != nil || len(findings) != 0 {
		t.Fatalf("expected zero findings after Prepare, got findings=%v err=%v", findings, err)
	}

	cacheFactory := &testCacheFactory{}
	out, err := acl.BindStore(acl.StoreInputs{Router: router, Cache: cacheFactory})
	if err != nil {
		t.Fatalf("BindStore: %v", err)
	}

	ctx := t.Context()
	presets, err := out.Store.ListPresets(ctx)
	if err != nil || len(presets) != 8 {
		t.Fatalf("expected 8 idempotently seeded builtin presets, got %d (err=%v)", len(presets), err)
	}
	var foundViewer bool
	for _, p := range presets {
		if p.Key == "viewer" {
			foundViewer = true
			if len(p.DenyCapabilities) != 0 || !slices.Contains(p.AllowCapabilities, api.CapPreview) {
				t.Fatalf("expected pure-allow viewer preset, got %+v", p)
			}
		}
	}
	if !foundViewer {
		t.Fatalf("expected built-in viewer preset in seeded list")
	}

	// InitSpaceOwner idempotency + AccessibleSpaceIDs using ArrayContains("capabilities", "browse").
	if err := out.Lifecycle.InitSpaceOwner(ctx, "sp-1", "acct-owner", 2000); err != nil {
		t.Fatalf("InitSpaceOwner 1: %v", err)
	}
	if err := out.Lifecycle.InitSpaceOwner(ctx, "sp-1", "acct-owner", 2001); err != nil {
		t.Fatalf("InitSpaceOwner 2: %v", err)
	}
	if rules, _, err := out.Store.ListTargetRules(ctx, "sp-1", api.TargetSpace, "sp-1"); err != nil || len(rules) != 1 {
		t.Fatalf("expected exactly 1 space owner rule after idempotent InitSpaceOwner, got %d (err=%v)", len(rules), err)
	}
	accessible, err := out.Evaluator.AccessibleSpaceIDs(ctx, "acct-owner")
	if err != nil || !slices.Equal(accessible, []string{"sp-1"}) {
		t.Fatalf("expected accessible=[sp-1], got %v (err=%v)", accessible, err)
	}

	// SyncNodeAncestors + PurgeNodeRules + PurgeSpaceRules bump epoch idempotently.
	ep1, _ := out.Evaluator.SpaceACLEpoch(ctx, "sp-1")
	if _, err := out.Store.CreateRules(ctx, []api.CreateRuleInput{{
		SpaceID:           "sp-1",
		TargetKind:        api.TargetNode,
		TargetID:          "node-1",
		TargetAncestorIDs: []string{"old-parent"},
		PrincipalKind:     api.PrincipalUser,
		PrincipalID:       "acct-bob",
		Effect:            api.EffectAllow,
		Capabilities:      []string{api.CapBrowse},
		ActorID:           "acct-owner",
		Now:               2002,
	}}); err != nil {
		t.Fatalf("CreateRules: %v", err)
	}
	if err := out.Lifecycle.SyncNodeAncestors(ctx, "sp-1", map[string][]string{"node-1": {"new-parent"}}, 2003); err != nil {
		t.Fatalf("SyncNodeAncestors: %v", err)
	}
	ep2, _ := out.Evaluator.SpaceACLEpoch(ctx, "sp-1")
	if ep2 <= ep1 {
		t.Fatalf("expected SpaceACLEpoch to advance: %d -> %d", ep1, ep2)
	}
	if err := out.Lifecycle.PurgeNodeRules(ctx, "sp-1", []string{"node-1"}, 2004); err != nil {
		t.Fatalf("PurgeNodeRules: %v", err)
	}
	ep3, _ := out.Evaluator.SpaceACLEpoch(ctx, "sp-1")
	if ep3 <= ep2 {
		t.Fatalf("expected SpaceACLEpoch to advance on PurgeNodeRules: %d -> %d", ep2, ep3)
	}
	if err := out.Lifecycle.PurgeSpaceRules(ctx, "sp-1"); err != nil {
		t.Fatalf("PurgeSpaceRules: %v", err)
	}
	ep4, _ := out.Evaluator.SpaceACLEpoch(ctx, "sp-1")
	if ep4 <= ep3 {
		t.Fatalf("expected SpaceACLEpoch to advance on PurgeSpaceRules: %d -> %d", ep3, ep4)
	}

	// Verify OnSwitch purges acl-space-snapshots cache.
	ns := cacheFactory.namespaces["acl-space-snapshots"]
	if ns == nil {
		t.Fatalf("expected acl-space-snapshots cache namespace")
	}
	before := ns.purges
	handle.triggerSwitch(newMemStore("secondary"))
	if ns.purges != before+1 {
		t.Fatalf("expected OnSwitch to purge acl-space-snapshots, purges=%d -> %d", before, ns.purges)
	}
}

type testComplianceSink struct {
	items []compliance.SectionContributor
}

func (s *testComplianceSink) AddSectionContributor(c compliance.SectionContributor) error {
	s.items = append(s.items, c)
	return nil
}

type testStubRoutes struct{}

func (testStubRoutes) AddRoute(transport.Route) error { return nil }

type testStubGuard struct{}

func (testStubGuard) RequireSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, access.Principal{}) }
}
func (testStubGuard) RequireActiveSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, access.Principal{}) }
}
func (testStubGuard) RequirePermission(_ string, fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, access.Principal{}) }
}

func TestACLRegisterHTTPRegistersPermissionReviewContributor(t *testing.T) {
	st := newMemStore("primary")
	handle := &testHandle{owner: "domains.acl", st: st}
	router := &testRouter{handles: map[string]*testHandle{"domains.acl": handle}}
	sink := &testComplianceSink{}

	out, err := acl.BindStore(acl.StoreInputs{
		Router: router,
	})
	if err != nil {
		t.Fatalf("BindStore: %v", err)
	}
	if out.PolicyEvaluator == nil {
		t.Fatal("expected PolicyEvaluator output")
	}
	if err := acl.RegisterHTTP(acl.HTTPInputs{
		Routes:                 testStubRoutes{},
		Store:                  out.Store,
		Evaluator:              out.Evaluator,
		Guard:                  testStubGuard{},
		ComplianceContributors: sink,
	}); err != nil {
		t.Fatalf("RegisterHTTP: %v", err)
	}
	if len(sink.items) != 1 || sink.items[0].ID != "permission_review" || sink.items[0].Section != "permission_review" {
		t.Fatalf("unexpected compliance contributor: %+v", sink.items)
	}
	snap, err := sink.items[0].Collect(t.Context(), compliance.Filter{})
	if err != nil || snap.Section != "permission_review" {
		t.Fatalf("Collect: snap=%+v err=%v", snap, err)
	}
}

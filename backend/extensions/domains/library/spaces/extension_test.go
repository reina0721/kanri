package spaces_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/store"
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

type txKey struct{ st *memStore }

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

func snapshotDocs(src map[string][]map[string]any) map[string][]map[string]any {
	cp := make(map[string][]map[string]any, len(src))
	for k, list := range src {
		arr := make([]map[string]any, len(list))
		for i, d := range list {
			arr[i] = cloneDoc(d)
		}
		cp[k] = arr
	}
	return cp
}

func (s *memStore) ID() string                                  { return s.id }
func (s *memStore) Driver() string                              { return "memory" }
func (s *memStore) Collection(name string) datastore.Collection { return &memCol{st: s, name: name} }
func (s *memStore) InTx(ctx context.Context) bool {
	ok, _ := ctx.Value(txKey{st: s}).(bool)
	return ok
}
func (s *memStore) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	if s.InTx(ctx) {
		return fn(ctx)
	}
	snap := snapshotDocs(s.docs)
	txCtx := context.WithValue(ctx, txKey{st: s}, true)
	if err := fn(txCtx); err != nil {
		s.docs = snap
		return err
	}
	return nil
}
func (s *memStore) Ping(context.Context) error { return nil }
func (s *memStore) Capabilities() datastore.Capabilities {
	return datastore.Capabilities{Driver: "memory"}
}
func (s *memStore) Close(context.Context) error { return nil }
func (s *memStore) CollectionStats(context.Context, []string) ([]datastore.CollectionStat, error) {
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
	case datastore.OpNe:
		v, ok := doc[f.Field]
		return !ok || !eqVal(v, f.Value)
	case datastore.OpGt:
		v, ok := doc[f.Field]
		return ok && cmpNum(v, f.Value) > 0
	case datastore.OpLte:
		v, ok := doc[f.Field]
		return ok && cmpNum(v, f.Value) <= 0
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
	case datastore.OpContainsFold:
		raw, ok := doc[f.Field]
		if !ok {
			return false
		}
		s, ok := raw.(string)
		sub, _ := f.Value.(string)
		return ok && strings.Contains(strings.ToLower(s), strings.ToLower(sub))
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
	if err := c.checkUnique(m, -1); err != nil {
		return err
	}
	c.st.docs[c.name] = append(c.st.docs[c.name], cloneDoc(m))
	return nil
}
func (c *memCol) Replace(_ context.Context, _ datastore.Filter, doc any, _ ...datastore.WriteOption) (int64, error) {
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
	owner string
	st    *memStore
}

func (h *testHandle) OwnerID() string                 { return h.owner }
func (h *testHandle) StoreID() string                 { return h.st.ID() }
func (h *testHandle) Store() (datastore.Store, error) { return h.st, nil }
func (h *testHandle) OnSwitch(func()) func()          { return func() {} }

type testRouter struct {
	handles         map[string]*testHandle
	forceCrossStore bool
	coLocatedCalls  int
}

func (r *testRouter) For(ownerID string) datastore.Handle { return r.handles[ownerID] }
func (r *testRouter) StoreByID(string) (datastore.Store, bool) {
	return nil, false
}
func (r *testRouter) SameStore(ownerIDs ...string) bool {
	if len(ownerIDs) <= 1 {
		return true
	}
	first := r.handles[ownerIDs[0]].StoreID()
	for _, id := range ownerIDs[1:] {
		if r.handles[id].StoreID() != first {
			return false
		}
	}
	return true
}
func (r *testRouter) WithinCoLocatedTx(ctx context.Context, owners []string, fn func(context.Context) error) error {
	r.coLocatedCalls++
	if r.forceCrossStore || !r.SameStore(owners...) {
		return datastore.ErrCrossStoreTx
	}
	return r.handles[owners[0]].st.WithinTx(ctx, fn)
}

type fakeACL struct {
	initErr        error
	initCalls      int
	initInTx       bool
	syncCalls      int
	syncInTx       bool
	lastSynced     map[string][]string
	purgeCalls     int
	purgeInTx      bool
	lastPurged     []string
	spacesStoreRef *memStore
}

func (f *fakeACL) Evaluate(_ context.Context, _ store.ACLEvaluateInput) (store.ACLDecision, error) {
	return store.ACLDecision{Capabilities: []string{
		"browse", "preview", "download", "create", "edit", "rename_move",
		"delete", "history_view", "history_restore", "sync_push", "share", "manage_acl",
	}}, nil
}
func (f *fakeACL) EvaluateBatch(_ context.Context, _, _ string, _ bool, targets []store.ACLNodeTarget) (map[string]store.ACLDecision, error) {
	out := make(map[string]store.ACLDecision, len(targets))
	all := []string{"browse", "preview", "download", "create", "edit", "rename_move", "delete", "history_view", "history_restore", "sync_push", "share", "manage_acl"}
	for _, t := range targets {
		out[t.NodeID] = store.ACLDecision{Capabilities: all}
	}
	return out, nil
}
func (f *fakeACL) AccessibleSpaceIDs(context.Context, string) ([]string, error) { return nil, nil }
func (f *fakeACL) SpaceACLEpoch(context.Context, string) (int64, error)         { return 1, nil }
func (f *fakeACL) InitSpaceOwner(ctx context.Context, _, _ string, _ int64) error {
	f.initCalls++
	if f.spacesStoreRef != nil {
		f.initInTx = f.spacesStoreRef.InTx(ctx)
	}
	return f.initErr
}
func (f *fakeACL) SyncNodeAncestors(ctx context.Context, _ string, nodeAncestors map[string][]string, _ int64) error {
	f.syncCalls++
	if f.spacesStoreRef != nil {
		f.syncInTx = f.spacesStoreRef.InTx(ctx)
	}
	f.lastSynced = nodeAncestors
	return nil
}
func (f *fakeACL) PurgeNodeRules(ctx context.Context, _ string, nodeIDs []string, _ int64) error {
	f.purgeCalls++
	if f.spacesStoreRef != nil {
		f.purgeInTx = f.spacesStoreRef.InTx(ctx)
	}
	f.lastPurged = slices.Clone(nodeIDs)
	return nil
}
func (f *fakeACL) PurgeSpaceRules(context.Context, string) error { return nil }

type fakeBlobs struct{}

func (fakeBlobs) StatBlobs(_ context.Context, hashes []string) (map[string]store.BlobInfo, error) {
	out := make(map[string]store.BlobInfo, len(hashes))
	for _, h := range hashes {
		out[h] = store.BlobInfo{SHA256: h, SizeBytes: 12, MIMEType: "text/plain"}
	}
	return out, nil
}
func (fakeBlobs) GetBlob(_ context.Context, sha256 string) (store.BlobInfo, bool, error) {
	return store.BlobInfo{SHA256: sha256, SizeBytes: 12, MIMEType: "text/plain"}, true, nil
}
func (fakeBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (store.BlobInfo, error) {
	return store.BlobInfo{SHA256: strings.Repeat("a", 64), SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}
func (fakeBlobs) ReadBounded(_ context.Context, _ string, _ int64) ([]byte, store.BlobInfo, error) {
	return []byte("hello"), store.BlobInfo{SHA256: strings.Repeat("a", 64), SizeBytes: 5}, nil
}

func TestSpacesDescriptorPartialUniqueAndInspection(t *testing.T) {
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
	if err := spaces.RegisterSetup(spaces.SetupInputs{Descriptors: dsSink}); err != nil {
		t.Fatalf("RegisterSetup: %v", err)
	}
	desc := dsSink.items[0]
	if desc.OwnerID != "domains.spaces" || desc.Group != "library" || desc.DefaultRole != storage.RoleData || desc.Order != 46 {
		t.Fatalf("unexpected descriptor metadata: %+v", desc)
	}
	if !slices.Equal(desc.TxPartners, []string{"domains.acl"}) {
		t.Fatalf("expected TxPartners=[domains.acl], got %v", desc.TxPartners)
	}
	expectedCols := []string{
		"kb_spaces", "kb_nodes", "kb_node_versions", "kb_space_revisions",
		"kb_shares", "kb_share_views", "kb_share_receipts", "kb_bookmarks",
		"kb_user_recent_nodes", "kb_import_jobs",
		"kb_node_links", "kb_doc_templates", "kb_space_blueprints",
		"kb_space_property_schemas", "storage_capacity_snapshots", "kb_daily_node_metrics",
	}
	if !slices.Equal(desc.Collections, expectedCols) {
		t.Fatalf("unexpected collections: %v", desc.Collections)
	}

	st := newMemStore("primary")
	router := &testRouter{handles: map[string]*testHandle{
		"domains.spaces": {owner: "domains.spaces", st: st},
		"domains.acl":    {owner: "domains.acl", st: st},
	}}

	inSink := &inspectSink{}
	if err := spaces.RegisterIndexInspections(spaces.IndexInspectionInputs{Router: router, Out: inSink}); err != nil {
		t.Fatalf("RegisterIndexInspections: %v", err)
	}
	if findings, err := inSink.items[0].Inspect(t.Context()); err != nil || len(findings) == 0 {
		t.Fatalf("expected findings before Prepare, got %v (err=%v)", findings, err)
	}

	if err := desc.Prepare(t.Context(), st); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	var foundPartial, foundMultikey bool
	for _, idx := range st.schemas["kb_nodes"].Indexes {
		if idx.Name == "active_sibling_casefold_unique" && idx.Unique && reflect.DeepEqual(idx.PartialFilter, datastore.Eq("active", true)) {
			foundPartial = true
		}
		if len(idx.Keys) == 1 && idx.Keys[0].Field == "ancestorIds" && idx.Multikey {
			foundMultikey = true
		}
	}
	if !foundPartial {
		t.Fatalf("expected partial unique index active_sibling_casefold_unique with active=true filter")
	}
	if !foundMultikey {
		t.Fatalf("expected multikey index on ancestorIds")
	}
	if findings, err := inSink.items[0].Inspect(t.Context()); err != nil || len(findings) != 0 {
		t.Fatalf("expected zero findings after Prepare, got %v (err=%v)", findings, err)
	}
}

func TestSpacesCoLocatedACIDAndSearchAndPartialUnique(t *testing.T) {
	ctx := t.Context()
	st := newMemStore("shared")
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	router := &testRouter{handles: map[string]*testHandle{
		"domains.spaces": {owner: "domains.spaces", st: st},
		"domains.acl":    {owner: "domains.acl", st: st},
	}}
	aclFake := &fakeACL{spacesStoreRef: st}
	out, err := spaces.BindStore(spaces.StoreInputs{
		Router:       router,
		Blobs:        fakeBlobs{},
		ACL:          aclFake,
		ACLLifecycle: aclFake,
	})
	if err != nil {
		t.Fatalf("BindStore: %v", err)
	}
	actor := api.Actor{AccountID: "acct-1", SuperAdmin: true}

	// 1. Co-located rollback when InitSpaceOwner fails inside WithinCoLocatedTx.
	aclFake.initErr = errors.New("acl store exploded")
	if _, err := out.Store.CreateSpace(ctx, api.CreateSpaceInput{Slug: "alpha", Name: "Alpha", Actor: actor, Now: 1000}); err == nil {
		t.Fatalf("expected CreateSpace to fail when InitSpaceOwner fails")
	}
	if !aclFake.initInTx || router.coLocatedCalls != 1 {
		t.Fatalf("expected InitSpaceOwner inside WithinCoLocatedTx, inTx=%v calls=%d", aclFake.initInTx, router.coLocatedCalls)
	}
	if len(st.docs["kb_spaces"]) != 0 {
		t.Fatalf("expected co-located tx rollback to leave 0 spaces, got %d", len(st.docs["kb_spaces"]))
	}

	// 2. Co-located CreateSpace succeeds.
	aclFake.initErr = nil
	sp, err := out.Store.CreateSpace(ctx, api.CreateSpaceInput{Slug: "alpha", Name: "Alpha", Actor: actor, Now: 1001})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	if !aclFake.initInTx {
		t.Fatalf("expected InitSpaceOwner to execute inside co-located transaction")
	}

	// 3. Partial unique index blocks case-equivalent active siblings, allows reuse after soft delete.
	f1, err := out.Store.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, Name: "Docs", Actor: actor, Now: 1002})
	if err != nil {
		t.Fatalf("CreateFolder Docs: %v", err)
	}
	if _, err := out.Store.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, Name: "docs", Actor: actor, Now: 1003}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("expected casefold duplicate sibling conflict, got %v", err)
	}
	sub, err := out.Store.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, ParentID: f1.NodeID, Name: "Sub", Actor: actor, Now: 1004})
	if err != nil {
		t.Fatalf("CreateFolder Sub: %v", err)
	}
	inline := "architecture notes"
	file, err := out.Store.CreateFile(ctx, api.CreateFileInput{
		SpaceID:    sp.SpaceID,
		ParentID:   sub.NodeID,
		Name:       "DesignDoc.md",
		InlineText: &inline,
		Tags:       []string{"rfc", "backend"},
		Actor:      actor,
		Now:        1005,
	})
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}

	// 4. Engine-agnostic SearchNodes matches case-folded name AND exact tag without $regex.
	byName, totalName, err := out.Store.SearchNodes(ctx, sp.SpaceID, "designdoc", "", actor, 1, 20)
	if err != nil || totalName != 1 || byName[0].NodeID != file.NodeID {
		t.Fatalf("expected name ContainsFold match, got len=%d total=%d err=%v", len(byName), totalName, err)
	}
	byTag, totalTag, err := out.Store.SearchNodes(ctx, sp.SpaceID, "backend", "", actor, 1, 20)
	if err != nil || totalTag != 1 || byTag[0].NodeID != file.NodeID {
		t.Fatalf("expected tag ArrayContains match, got len=%d total=%d err=%v", len(byTag), totalTag, err)
	}

	// 5. Move folder triggers descendant ancestor cascade + co-located SyncNodeAncestors.
	targetFolder, err := out.Store.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, Name: "Archive", Actor: actor, Now: 1006})
	if err != nil {
		t.Fatalf("CreateFolder Archive: %v", err)
	}
	if _, err := out.Store.UpdateNode(ctx, api.UpdateNodeInput{
		SpaceID:        sp.SpaceID,
		NodeID:         sub.NodeID,
		TargetParentID: &targetFolder.NodeID,
		Actor:          actor,
		Now:            1007,
	}); err != nil {
		t.Fatalf("UpdateNode move: %v", err)
	}
	if aclFake.syncCalls != 1 || !aclFake.syncInTx {
		t.Fatalf("expected co-located SyncNodeAncestors call, calls=%d inTx=%v", aclFake.syncCalls, aclFake.syncInTx)
	}
	if !slices.Equal(aclFake.lastSynced[file.NodeID], []string{targetFolder.NodeID, sub.NodeID}) {
		t.Fatalf("expected synced file ancestors [%s %s], got %v", targetFolder.NodeID, sub.NodeID, aclFake.lastSynced[file.NodeID])
	}

	// 6. Soft-delete Docs -> active=false -> creating "docs" now succeeds!
	if err := out.Store.DeleteNode(ctx, sp.SpaceID, f1.NodeID, actor, 1008); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}
	if _, err := out.Store.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, Name: "docs", Actor: actor, Now: 1009}); err != nil {
		t.Fatalf("expected sibling name reuse after soft-delete, got %v", err)
	}

	// 7. PurgeTrashNode triggers co-located PurgeNodeRules.
	if err := out.Store.PurgeTrashNode(ctx, sp.SpaceID, f1.NodeID, actor, 1010); err != nil {
		t.Fatalf("PurgeTrashNode: %v", err)
	}
	if aclFake.purgeCalls != 1 || !aclFake.purgeInTx || !slices.Contains(aclFake.lastPurged, f1.NodeID) {
		t.Fatalf("expected co-located PurgeNodeRules for %s, calls=%d inTx=%v ids=%v", f1.NodeID, aclFake.purgeCalls, aclFake.purgeInTx, aclFake.lastPurged)
	}
}

func TestSpacesSplitStoreCompensatingLifecycle(t *testing.T) {
	ctx := t.Context()
	spacesSt := newMemStore("spaces-db")
	aclSt := newMemStore("acl-db")
	if err := store.Descriptor().Prepare(ctx, spacesSt); err != nil {
		t.Fatalf("Prepare: %v", err)
	}

	for _, tc := range []struct {
		name            string
		sameStore       bool
		forceCrossStore bool
	}{
		{name: "distinct_stores", sameStore: false, forceCrossStore: false},
		{name: "cross_store_race_fallback", sameStore: true, forceCrossStore: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newMemStore("spaces-db-" + tc.name)
			_ = store.Descriptor().Prepare(ctx, st)
			aclTarget := aclSt
			if tc.sameStore {
				aclTarget = st
			}
			router := &testRouter{
				handles: map[string]*testHandle{
					"domains.spaces": {owner: "domains.spaces", st: st},
					"domains.acl":    {owner: "domains.acl", st: aclTarget},
				},
				forceCrossStore: tc.forceCrossStore,
			}
			aclFake := &fakeACL{spacesStoreRef: st, initErr: errors.New("remote acl unreachable")}
			out, err := spaces.BindStore(spaces.StoreInputs{
				Router:       router,
				Blobs:        fakeBlobs{},
				ACL:          aclFake,
				ACLLifecycle: aclFake,
			})
			if err != nil {
				t.Fatalf("BindStore: %v", err)
			}
			actor := api.Actor{AccountID: "acct-1", SuperAdmin: true}

			// CreateSpace must compensate by deleting the locally created space when InitSpaceOwner fails!
			if _, err := out.Store.CreateSpace(ctx, api.CreateSpaceInput{Slug: "split-fail", Name: "Split Fail", Actor: actor, Now: 2000}); err == nil {
				t.Fatalf("expected CreateSpace failure when InitSpaceOwner fails")
			}
			if aclFake.initInTx {
				t.Fatalf("expected InitSpaceOwner to execute OUTSIDE spaces local tx in split mode")
			}
			if len(st.docs["kb_spaces"]) != 0 {
				t.Fatalf("expected compensating delete to remove created space, remaining=%d", len(st.docs["kb_spaces"]))
			}

			// When InitSpaceOwner succeeds, space + move + purge run split-store cleanly.
			aclFake.initErr = nil
			sp, err := out.Store.CreateSpace(ctx, api.CreateSpaceInput{Slug: "split-ok", Name: "Split OK", Actor: actor, Now: 2001})
			if err != nil {
				t.Fatalf("CreateSpace split-ok: %v", err)
			}
			fA, err := out.Store.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, Name: "A", Actor: actor, Now: 2002})
			if err != nil {
				t.Fatalf("CreateFolder A: %v", err)
			}
			fB, err := out.Store.CreateFolder(ctx, api.CreateFolderInput{SpaceID: sp.SpaceID, Name: "B", Actor: actor, Now: 2003})
			if err != nil {
				t.Fatalf("CreateFolder B: %v", err)
			}
			if _, err := out.Store.UpdateNode(ctx, api.UpdateNodeInput{SpaceID: sp.SpaceID, NodeID: fB.NodeID, TargetParentID: &fA.NodeID, Actor: actor, Now: 2004}); err != nil {
				t.Fatalf("UpdateNode split move: %v", err)
			}
			if aclFake.syncCalls != 1 || aclFake.syncInTx {
				t.Fatalf("expected split-store SyncNodeAncestors outside spaces tx, calls=%d inTx=%v", aclFake.syncCalls, aclFake.syncInTx)
			}

			// MaintenanceOps works via datastore.Router.
			ops, err := spaces.BindMaintenanceOps(spaces.MaintenanceOpsInputs{Router: router, ACLLifecycle: aclFake})
			if err != nil {
				t.Fatalf("BindMaintenanceOps: %v", err)
			}
			if err := out.Store.DeleteNode(ctx, sp.SpaceID, fA.NodeID, actor, 2005); err != nil {
				t.Fatalf("DeleteNode: %v", err)
			}
			purged, err := ops.PurgeExpiredTrash(ctx, 2005+31*24*3600*1000)
			if err != nil || purged != 2 {
				t.Fatalf("expected PurgeExpiredTrash to purge 2 nodes, got purged=%d err=%v", purged, err)
			}
			if aclFake.purgeCalls != 1 || aclFake.purgeInTx {
				t.Fatalf("expected split-store PurgeNodeRules outside spaces tx, calls=%d inTx=%v", aclFake.purgeCalls, aclFake.purgeInTx)
			}
		})
	}
	_ = spacesSt
}

type compSink struct{ items []compliance.SectionContributor }

func (s *compSink) AddSectionContributor(c compliance.SectionContributor) error {
	s.items = append(s.items, c)
	return nil
}

type blobUseSink struct{ ids []string }

func (s *blobUseSink) AddBlobUsageScanner(sc objectstore.BlobUsageScanner) error {
	s.ids = append(s.ids, sc.ID)
	return nil
}

type jobHandlerSink struct{ ids []string }

func (s *jobHandlerSink) AddHandler(spec jobs.HandlerSpec) error {
	s.ids = append(s.ids, spec.ID)
	return nil
}

type jobScheduleSink struct{ ids []string }

func (s *jobScheduleSink) AddSchedule(spec jobs.ScheduleSpec) error {
	s.ids = append(s.ids, spec.ID)
	return nil
}

func TestWave6ExtensionComplianceAndWorkerRegistration(t *testing.T) {
	ctx := t.Context()
	st := newMemStore("wave6-wiring")
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	router := &testRouter{handles: map[string]*testHandle{
		"domains.spaces": {owner: "domains.spaces", st: st},
		"domains.acl":    {owner: "domains.acl", st: st},
	}}
	aclFake := &fakeACL{spacesStoreRef: st}
	cs := &compSink{}
	if _, err := spaces.BindStore(spaces.StoreInputs{
		Router:       router,
		Blobs:        fakeBlobs{},
		ACL:          aclFake,
		ACLLifecycle: aclFake,
		Compliance:   cs,
	}); err != nil {
		t.Fatalf("BindStore: %v", err)
	}
	if len(cs.items) != 1 || cs.items[0].ID != "shares_and_reviews" || cs.items[0].Section != "shares_and_reviews" || cs.items[0].Collect == nil {
		t.Fatalf("expected shares_and_reviews compliance contributor, got %+v", cs.items)
	}
	ops, err := spaces.BindMaintenanceOps(spaces.MaintenanceOpsInputs{Router: router, ACLLifecycle: aclFake, Blobs: fakeBlobs{}})
	if err != nil {
		t.Fatalf("BindMaintenanceOps: %v", err)
	}
	bus := &blobUseSink{}
	hs := &jobHandlerSink{}
	ss := &jobScheduleSink{}
	if err := spaces.RegisterWorker(spaces.WorkerInputs{
		Ops:       ops,
		BlobUses:  bus,
		Handlers:  hs,
		Schedules: ss,
	}); err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}
	if !slices.Contains(hs.ids, "spaces.kb-import") {
		t.Fatalf("expected spaces.kb-import registered in heavy handlers, got %v", hs.ids)
	}
}

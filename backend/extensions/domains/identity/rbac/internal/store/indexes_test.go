package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/builtin"
)

// memStore is a lightweight transactional in-memory datastore.Store for RBAC unit tests.
type memStore struct {
	id      string
	mu      sync.Mutex
	cols    map[string][]map[string]any
	schemas map[string]datastore.SchemaSpec
}

func newMemStore(id string) *memStore {
	return &memStore{
		id:      id,
		cols:    make(map[string][]map[string]any),
		schemas: make(map[string]datastore.SchemaSpec),
	}
}

type memTxKey struct{ store *memStore }

func (m *memStore) ID() string     { return m.id }
func (m *memStore) Driver() string { return "memory" }
func (m *memStore) InTx(ctx context.Context) bool {
	v, _ := ctx.Value(memTxKey{store: m}).(bool)
	return v
}
func (m *memStore) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	if m.InTx(ctx) {
		return fn(ctx)
	}
	m.mu.Lock()
	snap := cloneCols(m.cols)
	m.mu.Unlock()
	if err := fn(context.WithValue(ctx, memTxKey{store: m}, true)); err != nil {
		m.mu.Lock()
		m.cols = snap
		m.mu.Unlock()
		return err
	}
	return nil
}
func (m *memStore) EnsureSchema(_ context.Context, spec datastore.SchemaSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.schemas[spec.Collection] = spec
	return nil
}
func (m *memStore) InspectSchema(_ context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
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
func (m *memStore) CollectionStats(context.Context, []string) ([]datastore.CollectionStat, error) {
	return nil, nil
}
func (m *memStore) Ping(context.Context) error { return nil }
func (m *memStore) Capabilities() datastore.Capabilities {
	return datastore.Capabilities{Driver: "memory", NativeTransactions: true}
}
func (m *memStore) Close(context.Context) error { return nil }
func (m *memStore) Collection(name string) datastore.Collection {
	return &memCol{store: m, name: name}
}

type memCol struct {
	store *memStore
	name  string
}

func (c *memCol) checkUnique(doc map[string]any, skipIdx int) error {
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
				if existing[k.Field] != doc[k.Field] {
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

func (c *memCol) Find(_ context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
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
	return &memCursor{rows: rows, idx: -1}, nil
}

func (c *memCol) Count(_ context.Context, filter datastore.Filter) (int64, error) {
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

func (c *memCol) Insert(_ context.Context, doc any) error {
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

func (c *memCol) Replace(_ context.Context, filter datastore.Filter, doc any, opts ...datastore.WriteOption) (int64, error) {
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

func (c *memCol) UpdateOne(ctx context.Context, filter datastore.Filter, update datastore.Update, opts ...datastore.WriteOption) (int64, error) {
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

func (c *memCol) UpdateMany(_ context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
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

func (c *memCol) FindOneAndUpdate(_ context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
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

func (c *memCol) DeleteOne(_ context.Context, filter datastore.Filter) (int64, error) {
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

func (c *memCol) DeleteMany(_ context.Context, filter datastore.Filter) (int64, error) {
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

func (c *memCol) LockForUpdate(ctx context.Context, _ datastore.Filter) error {
	if !c.store.InTx(ctx) {
		return datastore.ErrTxRequired
	}
	return nil
}

type memCursor struct {
	rows []map[string]any
	idx  int
}

func (c *memCursor) Next(context.Context) bool {
	c.idx++
	return c.idx < len(c.rows)
}
func (c *memCursor) Decode(out any) error        { return datastore.DecodeDocument(c.rows[c.idx], out) }
func (c *memCursor) Err() error                  { return nil }
func (c *memCursor) Close(context.Context) error { return nil }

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
		return doc[f.Field] == f.Value
	case datastore.OpIn:
		v := doc[f.Field]
		for _, cand := range f.Values {
			if v == cand {
				return true
			}
		}
		return false
	case datastore.OpContainsFold:
		s, _ := doc[f.Field].(string)
		sub, _ := f.Value.(string)
		return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
	case datastore.OpArrayContains:
		arr, _ := doc[f.Field].([]any)
		for _, elem := range arr {
			if elem == f.Value {
				return true
			}
		}
		return false
	case datastore.OpArrayContainsAny:
		arr, _ := doc[f.Field].([]any)
		for _, elem := range arr {
			for _, cand := range f.Values {
				if elem == cand {
					return true
				}
			}
		}
		return false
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

type memHandle struct {
	owner string
	store *memStore
}

func (h memHandle) OwnerID() string                 { return h.owner }
func (h memHandle) StoreID() string                 { return h.store.ID() }
func (h memHandle) Store() (datastore.Store, error) { return h.store, nil }
func (h memHandle) OnSwitch(func()) func()          { return func() {} }

type memRouter struct {
	stores map[string]*memStore
}

func (r memRouter) For(owner string) datastore.Handle {
	return memHandle{owner: owner, store: r.stores[owner]}
}
func (r memRouter) StoreByID(id string) (datastore.Store, bool) {
	for _, st := range r.stores {
		if st.ID() == id {
			return st, true
		}
	}
	return nil, false
}
func (r memRouter) SameStore(owners ...string) bool {
	if len(owners) <= 1 {
		return true
	}
	first := r.stores[owners[0]]
	for _, o := range owners[1:] {
		if r.stores[o] != first {
			return false
		}
	}
	return true
}
func (r memRouter) WithinCoLocatedTx(ctx context.Context, owners []string, fn func(context.Context) error) error {
	if !r.SameStore(owners...) {
		return datastore.ErrCrossStoreTx
	}
	return r.stores[owners[0]].WithinTx(ctx, fn)
}

type fakeAccounts struct {
	byUID  map[int64]AccountSummary
	setErr error
	synced map[string][]string
}

func (f *fakeAccounts) ByAccountID(_ context.Context, id string) (AccountSummary, bool, error) {
	for _, a := range f.byUID {
		if a.AccountID == id {
			return a, true, nil
		}
	}
	return AccountSummary{}, false, nil
}
func (f *fakeAccounts) ByUID(_ context.Context, uid int64) (AccountSummary, bool, error) {
	a, ok := f.byUID[uid]
	return a, ok, nil
}
func (f *fakeAccounts) BatchByAccountIDs(context.Context, []string) (map[string]AccountSummary, error) {
	return nil, nil
}
func (f *fakeAccounts) BatchByUIDs(context.Context, []int64) (map[int64]AccountSummary, error) {
	return nil, nil
}
func (f *fakeAccounts) SetRoles(_ context.Context, accountID string, roles []string, _ int64) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.synced[accountID] = slices.Clone(roles)
	for uid, a := range f.byUID {
		if a.AccountID == accountID {
			a.Roles = slices.Clone(roles)
			f.byUID[uid] = a
		}
	}
	return nil
}

func TestRBACPrepareSeedsSuperAdminAndEnforcesInvariants(t *testing.T) {
	ctx := t.Context()
	rbacSt := newMemStore("rbac-db")
	acctSt := newMemStore("accounts-db") // split store!
	desc := Descriptor()
	if err := desc.Prepare(ctx, rbacSt); err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	// Idempotent second Prepare must succeed.
	if err := desc.Prepare(ctx, rbacSt); err != nil {
		t.Fatalf("second Prepare failed: %v", err)
	}
	reports, err := desc.Inspect(ctx, rbacSt)
	if err != nil || len(reports) != 3 {
		t.Fatalf("Inspect failed: reports=%+v err=%v", reports, err)
	}
	for _, rep := range reports {
		if !rep.OK {
			t.Fatalf("expected OK report for %s, got %+v", rep.Collection, rep)
		}
	}

	router := memRouter{stores: map[string]*memStore{
		OwnerID:         rbacSt,
		accountsOwnerID: acctSt,
	}}
	accts := &fakeAccounts{
		byUID: map[int64]AccountSummary{
			42: {AccountID: "acct-42", UID: 42, Email: "alice@example.com"},
		},
		synced: map[string][]string{},
	}
	repo := &RBAC{
		Router:   router,
		Handle:   router.For(OwnerID),
		Grants:   accts,
		Accounts: accts,
	}

	// Create permission + role and assign permission via LockForUpdate.
	if _, err := repo.CreatePermission(ctx, api.PermissionRecord{PermissionID: "p1", Code: "docs.write", CreatedAt: 10, EditedAt: 10}); err != nil {
		t.Fatalf("CreatePermission: %v", err)
	}
	if _, err := repo.CreateRole(ctx, api.RoleRecord{RoleID: "r1", Name: "editor", CreatedAt: 20, EditedAt: 20}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	if _, err := repo.SetRolePermissions(ctx, "r1", "admin", []string{"docs.write"}, 30); err != nil {
		t.Fatalf("SetRolePermissions: %v", err)
	}
	// Assigned permission must be marked Assigned=true in ListPermissions (no $lookup) and refuse DeletePermission.
	perms, total, err := repo.ListPermissions(ctx, api.SearchQuery{Page: 1, PageSize: 10, Query: "DOCS"})
	if err != nil || total != 1 || len(perms) != 1 || !perms[0].Assigned {
		t.Fatalf("ListPermissions mismatch: perms=%+v total=%d err=%v", perms, total, err)
	}
	if err := repo.DeletePermission(ctx, "p1"); !errors.Is(err, api.ErrRBACAssigned) {
		t.Fatalf("expected ErrRBACAssigned, got %v", err)
	}
	// Split-store SetUserRoles persists rbac_role_assignments and syncs accounts.roles.
	if err := repo.SetUserRoles(ctx, 42, []string{"editor"}, 40); err != nil {
		t.Fatalf("SetUserRoles split-store: %v", err)
	}
	got, err := repo.GetUserRoles(ctx, 42)
	if err != nil || !slices.Equal(got.RoleNames, []string{"editor"}) || len(got.Roles) != 1 {
		t.Fatalf("GetUserRoles: %+v err=%v", got, err)
	}
	// Compensate if accounts.roles sync fails on split store.
	accts.setErr = errors.New("accounts store down")
	if err := repo.SetUserRoles(ctx, 42, []string{SuperAdminRoleName}, 50); err == nil {
		t.Fatal("expected error when accounts sync fails")
	}
	gotAfterRollback, err := repo.GetUserRoles(ctx, 42)
	if err != nil || !slices.Equal(gotAfterRollback.RoleNames, []string{"editor"}) {
		t.Fatalf("expected rollback to editor, got %+v err=%v", gotAfterRollback, err)
	}
}

func TestCatalogSearchFiltersLocalizedIDsBeforeCountingAndPaging(t *testing.T) {
	ctx := t.Context()
	st := newMemStore("rbac")
	reg := NewPermissionRegistry()
	if err := reg.AddPermission(PermissionSpec{Code: "custom.read", Category: "identity", Description: "Owner text"}); err != nil {
		t.Fatal(err)
	}
	if err := DescriptorWithPermissions(reg).Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	router := memRouter{stores: map[string]*memStore{OwnerID: st}}
	repo := &RBAC{Router: router, Handle: router.For(OwnerID)}
	q := api.SearchQuery{Query: "Owner", Category: "identity", Page: 1, PageSize: 1, MatchingIDs: []string{builtin.PermissionID("admin.users.read"), builtin.PermissionID("admin.dlp.read")}}
	found := map[string]string{}
	for page := 1; page <= 2; page++ {
		q.Page = page
		rows, total, err := repo.ListPermissions(ctx, q)
		if err != nil || total != 2 || len(rows) != 1 {
			t.Fatalf("page %d: rows %v, total %d, err %v", page, rows, total, err)
		}
		found[rows[0].Code] = rows[0].Description
	}
	if desc, ok := found["admin.users.read"]; !ok || desc != "" || found["custom.read"] != "Owner text" {
		t.Fatalf("unexpected stored permission descriptions: %v", found)
	}
	roles, total, err := repo.ListRoles(ctx, api.SearchQuery{Query: "平台", Category: "system", Page: 1, PageSize: 10, MatchingIDs: []string{builtin.SuperAdminID}})
	if err != nil || len(roles) != 1 || total != 1 || roles[0].Name != builtin.SuperAdminName || roles[0].Description != "" {
		t.Fatalf("role search: rows %v, total %d, err %v", roles, total, err)
	}
}

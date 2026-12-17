package store

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
)

type memCollection struct {
	mu   sync.Mutex
	docs []map[string]any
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
	case datastore.OpEq:
		v, ok := doc[f.Field]
		if !ok {
			return f.Value == nil
		}
		return v == f.Value
	case datastore.OpExists:
		want, _ := f.Value.(bool)
		_, ok := doc[f.Field]
		return ok == want
	default:
		return false
	}
}

func cloneDoc(src map[string]any) map[string]any {
	raw, _ := datastore.MarshalCanonicalJSON(src)
	var out map[string]any
	_ = datastore.DecodeJSON(raw, &out)
	return out
}

func (c *memCollection) FindOne(_ context.Context, filter datastore.Filter, out any, _ ...datastore.FindOneOption) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.docs {
		if matchFilter(d, filter) {
			if err := datastore.DecodeDocument(cloneDoc(d), out); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

type memCursor struct {
	docs []map[string]any
	idx  int
}

func (m *memCursor) Next(context.Context) bool   { m.idx++; return m.idx < len(m.docs) }
func (m *memCursor) Decode(out any) error        { return datastore.DecodeDocument(m.docs[m.idx], out) }
func (m *memCursor) Err() error                  { return nil }
func (m *memCursor) Close(context.Context) error { return nil }

func (c *memCollection) Find(_ context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	var o datastore.FindOptions
	for _, fn := range opts {
		fn(&o)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var matched []map[string]any
	for _, d := range c.docs {
		if matchFilter(d, filter) {
			matched = append(matched, cloneDoc(d))
		}
	}
	if o.Skip > 0 {
		if int(o.Skip) >= len(matched) {
			matched = nil
		} else {
			matched = matched[o.Skip:]
		}
	}
	if o.Limit > 0 && int64(len(matched)) > o.Limit {
		matched = matched[:o.Limit]
	}
	return &memCursor{docs: matched, idx: -1}, nil
}

func (c *memCollection) Count(_ context.Context, filter datastore.Filter) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var n int64
	for _, d := range c.docs {
		if matchFilter(d, filter) {
			n++
		}
	}
	return n, nil
}

func (c *memCollection) Insert(_ context.Context, doc any) error {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.docs = append(c.docs, cloneDoc(m))
	return nil
}

func (c *memCollection) Replace(_ context.Context, _ datastore.Filter, _ any, _ ...datastore.WriteOption) (int64, error) {
	return 0, nil
}

func (c *memCollection) UpdateOne(_ context.Context, filter datastore.Filter, update datastore.Update, _ ...datastore.WriteOption) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, d := range c.docs {
		if matchFilter(d, filter) {
			cp := cloneDoc(d)
			if err := datastore.ApplyUpdate(cp, update, false); err != nil {
				return 0, err
			}
			c.docs[i] = cp
			return 1, nil
		}
	}
	return 0, nil
}

func (c *memCollection) UpdateMany(_ context.Context, filter datastore.Filter, update datastore.Update) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var n int64
	for i, d := range c.docs {
		if matchFilter(d, filter) {
			cp := cloneDoc(d)
			if err := datastore.ApplyUpdate(cp, update, false); err != nil {
				return 0, err
			}
			c.docs[i] = cp
			n++
		}
	}
	return n, nil
}

func (c *memCollection) FindOneAndUpdate(context.Context, datastore.Filter, datastore.Update, any, ...datastore.FindAndUpdateOption) (bool, error) {
	return false, nil
}
func (c *memCollection) DeleteOne(context.Context, datastore.Filter) (int64, error)  { return 0, nil }
func (c *memCollection) DeleteMany(context.Context, datastore.Filter) (int64, error) { return 0, nil }
func (c *memCollection) LockForUpdate(context.Context, datastore.Filter) error       { return nil }

type memDS struct {
	mu      sync.Mutex
	cols    map[string]*memCollection
	ensured []datastore.SchemaSpec
}

func newMemDS() *memDS { return &memDS{cols: make(map[string]*memCollection)} }
func (m *memDS) ID() string     { return "mem-ds" }
func (m *memDS) Driver() string { return "memory" }
func (m *memDS) Collection(name string) datastore.Collection {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.cols[name]
	if !ok {
		c = &memCollection{}
		m.cols[name] = c
	}
	return c
}
func (m *memDS) WithinTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
func (m *memDS) InTx(context.Context) bool                                          { return false }
func (m *memDS) EnsureSchema(_ context.Context, spec datastore.SchemaSpec) error {
	m.mu.Lock()
	m.ensured = append(m.ensured, spec)
	m.mu.Unlock()
	return nil
}
func (m *memDS) InspectSchema(_ context.Context, spec datastore.SchemaSpec) (datastore.SchemaReport, error) {
	return datastore.SchemaReport{Collection: spec.Collection, OK: true}, nil
}
func (m *memDS) CollectionStats(context.Context, []string) ([]datastore.CollectionStat, error) {
	return nil, nil
}
func (m *memDS) Ping(context.Context) error           { return nil }
func (m *memDS) Capabilities() datastore.Capabilities { return datastore.Capabilities{Driver: "memory"} }
func (m *memDS) Close(context.Context) error          { return nil }

type staticHandle struct{ st datastore.Store }

func (h staticHandle) OwnerID() string                 { return OwnerID }
func (h staticHandle) StoreID() string                 { return h.st.ID() }
func (h staticHandle) Store() (datastore.Store, error) { return h.st, nil }
func (h staticHandle) OnSwitch(func()) func()          { return func() {} }

func TestDescriptorMetadataAndTTLIndex(t *testing.T) {
	desc := Descriptor()
	if desc.OwnerID != "domains.sync" || desc.Group != "sync" || desc.DefaultRole != storage.RoleData || desc.Order != 48 {
		t.Fatalf("unexpected descriptor metadata: %+v", desc)
	}
	if !slices.Equal(desc.Needs, []storage.StoreKind{storage.KindDatastore}) {
		t.Fatalf("unexpected Needs: %+v", desc.Needs)
	}
	if !slices.Equal(desc.Collections, []string{"sync_clients", "sync_plans", "sync_batches", "sync_offline_sessions", "sync_auth_sessions"}) {
		t.Fatalf("unexpected Collections: %+v", desc.Collections)
	}

	var foundTTL bool
	for _, s := range Schemas() {
		if s.Collection == PlansCollection {
			for _, idx := range s.Indexes {
				if idx.Name == "ttl_sync_plans_expireDate" {
					foundTTL = true
					if !idx.TTL || idx.ExpireAfter != 0 || len(idx.Keys) != 1 || idx.Keys[0].Field != "expireDate" {
						t.Fatalf("unexpected TTL index spec: %+v", idx)
					}
				}
			}
		}
	}
	if !foundTTL {
		t.Fatal("missing ttl_sync_plans_expireDate TTL index")
	}

	ds := newMemDS()
	if err := desc.Prepare(t.Context(), ds); err != nil {
		t.Fatal(err)
	}
	if len(ds.ensured) != 5 {
		t.Fatalf("expected 5 ensured schemas, got %d", len(ds.ensured))
	}
}

func TestStoreClientPlanBatchLifecycle(t *testing.T) {
	ds := newMemDS()
	st := New(staticHandle{st: ds})
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC).UnixMilli()

	// 1. Register client & update cursor
	cli, err := st.RegisterClient(t.Context(), api.RegisterClientInput{
		AccountID:  "acct-1",
		DeviceName: "Win11-Laptop",
		SpaceIDs:   []string{"sp-1"},
		Now:        now,
	})
	if err != nil || cli.ClientID == "" {
		t.Fatalf("RegisterClient = %+v err=%v", cli, err)
	}
	updated, err := st.UpdateClientCursor(t.Context(), cli.ClientID, "acct-1", "sp-2", 42, 7, now+1000)
	if err != nil {
		t.Fatal(err)
	}
	if got := updated.Cursors["sp-2"]; got.LastRevision != 42 || got.LastACLEpoch != 7 {
		t.Fatalf("unexpected updated cursor: %+v", got)
	}
	// Verify reloaded client decodes camelCase cursor fields from persisted document.
	listed, err := st.ListClientsForAccount(t.Context(), "acct-1", false)
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListClientsForAccount = %+v err=%v", listed, err)
	}
	if got := listed[0].Cursors["sp-2"]; got.LastRevision != 42 || got.LastACLEpoch != 7 {
		t.Fatalf("reloaded cursor mismatch: %+v", got)
	}
	if !slices.Contains(listed[0].SpaceIDs, "sp-2") {
		t.Fatalf("expected sp-2 added to spaceIds: %+v", listed[0].SpaceIDs)
	}

	// 2. Save, fetch, commit plan
	plan, err := st.SavePlan(t.Context(), api.SyncPlanRecord{
		SpaceID:   "sp-1",
		AccountID: "acct-1",
		ClientID:  cli.ClientID,
		CreatedAt: now,
		ExpiresAt: now + 60000,
	})
	if err != nil || plan.PlanID == "" {
		t.Fatalf("SavePlan = %+v err=%v", plan, err)
	}
	if _, err := st.GetPlan(t.Context(), "sp-1", plan.PlanID, "acct-1", now+1000); err != nil {
		t.Fatalf("GetPlan = %v", err)
	}
	if err := st.MarkPlanCommitted(t.Context(), plan.PlanID, now+2000); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPlan(t.Context(), "sp-1", plan.PlanID, "acct-1", now+3000); !errors.Is(err, api.ErrPlanExpired) {
		t.Fatalf("expected ErrPlanExpired after commit, got %v", err)
	}

	// 3. Record batch and idempotently guard rollback
	bat, err := st.RecordBatch(t.Context(), api.SyncBatchRecord{
		SpaceID:    "sp-1",
		AccountID:  "acct-1",
		ClientID:   cli.ClientID,
		RevisionNo: 10,
		Summary:    "initial",
		CreatedAt:  now,
	})
	if err != nil || bat.BatchID == "" {
		t.Fatalf("RecordBatch = %+v err=%v", bat, err)
	}
	if err := st.MarkBatchRolledBack(t.Context(), "sp-1", bat.BatchID, 11, now+4000); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkBatchRolledBack(t.Context(), "sp-1", bat.BatchID, 12, now+5000); !errors.Is(err, api.ErrAlreadyRolled) {
		t.Fatalf("expected ErrAlreadyRolled on second rollback, got %v", err)
	}

	// 4. Revoke all clients for account
	if err := st.RevokeAllClientsForAccount(t.Context(), "acct-1", now+6000); err != nil {
		t.Fatal(err)
	}
	if err := st.VerifyActiveClient(t.Context(), cli.ClientID, "acct-1", now+7000); !errors.Is(err, api.ErrClientRevoked) {
		t.Fatalf("expected ErrClientRevoked, got %v", err)
	}
}

func TestRegisterClientIdempotentInstallationID(t *testing.T) {
	st := New(staticHandle{st: newMemDS()})
	now := int64(1700000000000)
	first, err := st.RegisterClient(t.Context(), api.RegisterClientInput{
		AccountID:      "acct-1",
		InstallationID: "inst-abc-123",
		DeviceName:     "Win11-Workstation",
		Platform:       "windows",
		AppVersion:     "0.1.0-rc.18",
		SpaceIDs:       []string{"sp-1"},
		Now:            now,
	})
	if err != nil || first.ClientID == "" {
		t.Fatalf("first RegisterClient = %+v, %v", first, err)
	}
	second, err := st.RegisterClient(t.Context(), api.RegisterClientInput{
		AccountID:      "acct-1",
		InstallationID: "inst-abc-123",
		DeviceName:     "Win11-Workstation-Renamed",
		Platform:       "windows",
		AppVersion:     "0.1.0-rc.19",
		Now:            now + 5000,
	})
	if err != nil {
		t.Fatalf("second RegisterClient err = %v", err)
	}
	if second.ClientID != first.ClientID {
		t.Fatalf("expected idempotent reuse of clientId %q, got %q", first.ClientID, second.ClientID)
	}
	if !slices.Contains(second.SpaceIDs, "sp-1") {
		t.Fatalf("expected existing spaceIds preserved when omitted on re-login, got %+v", second.SpaceIDs)
	}
	all, err := st.ListClientsForAccount(t.Context(), "acct-1", true)
	if err != nil || len(all) != 1 {
		t.Fatalf("expected 1 client row, got %d (err=%v)", len(all), err)
	}

	// Revoking the device and re-registering with the stale clientId must mint a fresh clientId
	// instead of locking out re-authentication, while the old revoked clientId remains rejected by VerifyActiveClient.
	if err := st.RevokeClient(t.Context(), first.ClientID, "acct-1", false, now+10000); err != nil {
		t.Fatalf("RevokeClient: %v", err)
	}
	rebound, err := st.RegisterClient(t.Context(), api.RegisterClientInput{
		AccountID:      "acct-1",
		ClientID:       first.ClientID,
		InstallationID: "inst-abc-123",
		DeviceName:     "Win11-Workstation-Rebound",
		Platform:       "windows",
		AppVersion:     "0.1.0-rc.19",
		Now:            now + 15000,
	})
	if err != nil {
		t.Fatalf("re-register after revoke failed: %v", err)
	}
	if rebound.ClientID == "" || rebound.ClientID == first.ClientID {
		t.Fatalf("expected fresh clientId after revoke, got %q (old=%q)", rebound.ClientID, first.ClientID)
	}
	if err := st.VerifyActiveClient(t.Context(), first.ClientID, "acct-1", now+16000); !errors.Is(err, api.ErrClientRevoked) {
		t.Fatalf("old revoked clientId must still fail VerifyActiveClient, got %v", err)
	}
	if err := st.VerifyActiveClient(t.Context(), rebound.ClientID, "acct-1", now+16000); err != nil {
		t.Fatalf("new rebound clientId must pass VerifyActiveClient, got %v", err)
	}
}

package store

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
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
	case datastore.OpNe:
		v, ok := doc[f.Field]
		if !ok {
			return f.Value != nil
		}
		return v != f.Value
	case datastore.OpLte:
		v, ok := doc[f.Field]
		if !ok {
			return false
		}
		lhs, okL := toInt64Test(v)
		rhs, okR := toInt64Test(f.Value)
		return okL && okR && lhs <= rhs
	case datastore.OpIn:
		v, ok := doc[f.Field]
		if !ok {
			return false
		}
		for _, want := range f.Values {
			if v == want {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func toInt64Test(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case float64:
		return int64(x), true
	default:
		return 0, false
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

func (m *memCursor) Next(context.Context) bool {
	m.idx++
	return m.idx < len(m.docs)
}
func (m *memCursor) Decode(out any) error { return datastore.DecodeDocument(m.docs[m.idx], out) }
func (m *memCursor) Err() error           { return nil }
func (m *memCursor) Close(context.Context) error {
	return nil
}

func (c *memCollection) Find(_ context.Context, filter datastore.Filter, _ ...datastore.FindOption) (datastore.Cursor, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var matched []map[string]any
	for _, d := range c.docs {
		if matchFilter(d, filter) {
			matched = append(matched, cloneDoc(d))
		}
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

func (c *memCollection) FindOneAndUpdate(_ context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, d := range c.docs {
		if matchFilter(d, filter) {
			cp := cloneDoc(d)
			if err := datastore.ApplyUpdate(cp, update, false); err != nil {
				return false, err
			}
			c.docs[i] = cp
			if out != nil {
				if err := datastore.DecodeDocument(cloneDoc(cp), out); err != nil {
					return false, err
				}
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
	cp := cloneDoc(m)
	c.docs = append(c.docs, cp)
	if out != nil {
		if err := datastore.DecodeDocument(cloneDoc(cp), out); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (c *memCollection) DeleteOne(_ context.Context, filter datastore.Filter) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, d := range c.docs {
		if matchFilter(d, filter) {
			c.docs = append(c.docs[:i], c.docs[i+1:]...)
			return 1, nil
		}
	}
	return 0, nil
}

func (c *memCollection) DeleteMany(_ context.Context, filter datastore.Filter) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := make([]map[string]any, 0, len(c.docs))
	var n int64
	for _, d := range c.docs {
		if matchFilter(d, filter) {
			n++
			continue
		}
		kept = append(kept, d)
	}
	c.docs = kept
	return n, nil
}
func (c *memCollection) LockForUpdate(_ context.Context, _ datastore.Filter) error { return nil }

type memDS struct {
	mu      sync.Mutex
	cols    map[string]*memCollection
	ensured []datastore.SchemaSpec
}

func newMemDS() *memDS {
	return &memDS{cols: make(map[string]*memCollection)}
}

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
func (m *memDS) Ping(context.Context) error { return nil }
func (m *memDS) Capabilities() datastore.Capabilities {
	return datastore.Capabilities{Driver: "memory"}
}
func (m *memDS) Close(context.Context) error { return nil }

type staticHandle struct{ st datastore.Store }

func (h staticHandle) OwnerID() string                 { return OwnerID }
func (h staticHandle) StoreID() string                 { return h.st.ID() }
func (h staticHandle) Store() (datastore.Store, error) { return h.st, nil }
func (h staticHandle) OnSwitch(func()) func()          { return func() {} }

type memObjectStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newMemObjectStore() *memObjectStore     { return &memObjectStore{data: make(map[string][]byte)} }
func (m *memObjectStore) DriverName() string { return "mem" }
func (m *memObjectStore) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	raw, err := io.ReadAll(in.Body)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	m.mu.Lock()
	m.data[in.Key] = raw
	m.mu.Unlock()
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(raw)), ContentType: in.ContentType}, nil
}
func (m *memObjectStore) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	m.mu.Lock()
	raw, ok := m.data[in.Key]
	m.mu.Unlock()
	if !ok {
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}
	return objectstore.GetOutput{
		Body:          io.NopCloser(bytes.NewReader(raw)),
		Info:          objectstore.ObjectInfo{Key: in.Key, Size: int64(len(raw))},
		ContentLength: int64(len(raw)),
	}, nil
}
func (m *memObjectStore) HeadObject(_ context.Context, key string) (objectstore.ObjectInfo, error) {
	m.mu.Lock()
	raw, ok := m.data[key]
	m.mu.Unlock()
	if !ok {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	return objectstore.ObjectInfo{Key: key, Size: int64(len(raw))}, nil
}
func (m *memObjectStore) DeleteObject(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.data, key)
	m.mu.Unlock()
	return nil
}
func (m *memObjectStore) ListPrefix(context.Context, string, int, string) (objectstore.ListOutput, error) {
	return objectstore.ListOutput{}, nil
}
func (m *memObjectStore) PresignPut(_ context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{URL: "/put/" + in.Key, Method: "PUT", ExpiresAt: time.Now().Add(in.Expires)}, nil
}
func (m *memObjectStore) PresignGet(_ context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{URL: "/get/" + in.Key, Method: "GET", ExpiresAt: time.Now().Add(in.Expires)}, nil
}
func (m *memObjectStore) InitMultipart(_ context.Context, key, _ string) (objectstore.MultipartInit, error) {
	return objectstore.MultipartInit{UploadID: "mp-1", Key: key}, nil
}
func (m *memObjectStore) PresignUploadPart(_ context.Context, key, _ string, _ int32, expires time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{URL: "/part/" + key, Method: "PUT", ExpiresAt: time.Now().Add(expires)}, nil
}
func (m *memObjectStore) CompleteMultipart(context.Context, string, string, []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, nil
}
func (m *memObjectStore) AbortMultipart(context.Context, string, string) error { return nil }

type switchableBlobRouter struct {
	mu          sync.RWMutex
	active      objectstore.Store
	lastOwnerID string
}

func (r *switchableBlobRouter) For(ownerID string) (objectstore.Store, error) {
	r.mu.Lock()
	r.lastOwnerID = ownerID
	st := r.active
	r.mu.Unlock()
	if st == nil {
		return nil, objectstore.ErrUnavailable
	}
	return st, nil
}
func (r *switchableBlobRouter) LocalTokensFor(string) objectstore.LocalTokenHandler { return nil }
func (r *switchableBlobRouter) StoreByID(string) (objectstore.Store, bool)          { return nil, false }

func TestDescriptorMetadataAndPrepare(t *testing.T) {
	desc := Descriptor()
	if desc.OwnerID != "domains.blobs" || desc.Group != "storage" || desc.DefaultRole != storage.RoleData || desc.Order != 42 {
		t.Fatalf("unexpected descriptor metadata: %+v", desc)
	}
	if !slices.Equal(desc.Needs, []storage.StoreKind{storage.KindDatastore, storage.KindBlob}) {
		t.Fatalf("unexpected Needs: %+v", desc.Needs)
	}
	if !slices.Equal(desc.Collections, []string{"storage_blobs", "storage_upload_sessions", "blob_placements", "store_inventory_snapshots", "blob_mobility_leases"}) {
		t.Fatalf("unexpected Collections: %+v", desc.Collections)
	}
	ds := newMemDS()
	if err := desc.Prepare(t.Context(), ds); err != nil {
		t.Fatal(err)
	}
	if len(ds.ensured) != 5 {
		t.Fatalf("expected 5 ensured schemas, got %d", len(ds.ensured))
	}
	reports, err := desc.Inspect(t.Context(), ds)
	if err != nil || len(reports) != 5 {
		t.Fatalf("unexpected inspect reports=%+v err=%v", reports, err)
	}
}

func TestStoreLifecycleAndLiveBlobRouterSwitch(t *testing.T) {
	ds := newMemDS()
	objA := newMemObjectStore()
	objB := newMemObjectStore()
	router := &switchableBlobRouter{active: objA}

	signer, err := blobs.NewTokenSigner("0123456789abcdef0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := New(staticHandle{st: ds}, router, signer, nil, 1<<20)

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC).UnixMilli()
	info, err := st.PutBytes(t.Context(), []byte("hello world"), "text/plain", "acct-1", now)
	if err != nil {
		t.Fatal(err)
	}
	if router.lastOwnerID != OwnerID {
		t.Fatalf("expected blob router owner %q, got %q", OwnerID, router.lastOwnerID)
	}

	got, _, err := st.ReadBounded(t.Context(), info.SHA256, 1024)
	if err != nil || string(got) != "hello world" {
		t.Fatalf("ReadBounded = %q err=%v", got, err)
	}

	stats, err := st.StatBlobs(t.Context(), []string{info.SHA256})
	if err != nil || len(stats) != 1 {
		t.Fatalf("StatBlobs = %+v err=%v", stats, err)
	}

	// Switch active object store at runtime without restarting Store.
	router.mu.Lock()
	router.active = objB
	router.mu.Unlock()

	info2, err := st.PutBytes(t.Context(), []byte("on bucket B"), "text/plain", "acct-1", now+1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := objB.data[info2.ObjectKey]; !ok {
		t.Fatalf("expected second blob written to switched object store B")
	}

	// Two-phase GC: mark pending, restore if referenced, delete once grace expires.
	later := now + int64((25 * time.Hour).Milliseconds())
	res, err := st.RunGCSweep(t.Context(), map[string]struct{}{info.SHA256: {}}, 24*time.Hour, later)
	if err != nil || res.MarkedPending != 1 || res.Deleted != 0 {
		t.Fatalf("GC pass 1 = %+v err=%v", res, err)
	}
	afterGrace := later + int64((25 * time.Hour).Milliseconds())
	res2, err := st.RunGCSweep(t.Context(), map[string]struct{}{info.SHA256: {}}, 24*time.Hour, afterGrace)
	if err != nil || res2.Deleted != 1 {
		t.Fatalf("GC pass 2 = %+v err=%v", res2, err)
	}
	if _, found, err := st.GetBlob(t.Context(), info2.SHA256); err != nil || found {
		t.Fatalf("expected GC'd blob removed, found=%v err=%v", found, err)
	}

	// Upload session create -> stage -> complete.
	payload := []byte("uploaded payload")
	sess, err := st.CreateUploadSession(t.Context(), api.CreateUploadInput{
		AccountID:      "acct-1",
		ExpectedSHA256: blobs.DigestBytes(payload),
		SizeBytes:      int64(len(payload)),
		MIMEType:       "application/octet-stream",
		Now:            afterGrace,
	})
	if err != nil || sess.AlreadyExists || sess.UploadID == "" {
		t.Fatalf("CreateUploadSession = %+v err=%v", sess, err)
	}
	_, _ = objB.PutObject(t.Context(), objectstore.PutInput{
		Key:  blobs.StagingKeyForUpload(sess.UploadID),
		Body: bytes.NewReader(payload),
		Size: int64(len(payload)),
	})
	completed, err := st.CompleteUploadSession(t.Context(), "acct-1", sess.UploadID, nil, afterGrace+1000)
	if err != nil || completed.SHA256 != blobs.DigestBytes(payload) {
		t.Fatalf("CompleteUploadSession = %+v err=%v", completed, err)
	}

	// Multipart session ack + resume inspection + ownership negative control.
	mpSess, err := st.CreateUploadSession(t.Context(), api.CreateUploadInput{
		AccountID: "acct-1",
		SizeBytes: 1024,
		MIMEType:  "application/pdf",
		Multipart: true,
		Now:       afterGrace + 2000,
	})
	if err != nil || mpSess.UploadID == "" || mpSess.Mode != api.UploadModeMultipart {
		t.Fatalf("CreateUploadSession multipart = %+v err=%v", mpSess, err)
	}
	if err := st.AckUploadPart(t.Context(), "acct-1", mpSess.UploadID, 2, `"etag-2"`, afterGrace+2100); err != nil {
		t.Fatalf("AckUploadPart 2: %v", err)
	}
	if err := st.AckUploadPart(t.Context(), "acct-1", mpSess.UploadID, 1, `"etag-1"`, afterGrace+2200); err != nil {
		t.Fatalf("AckUploadPart 1: %v", err)
	}
	// Negative control: another account must be rejected.
	if _, err := st.GetUploadSession(t.Context(), "acct-other", mpSess.UploadID, afterGrace+2300); !errors.Is(err, api.ErrOwnershipMismatch) {
		t.Fatalf("expected ErrOwnershipMismatch for foreign account, got %v", err)
	}
	status, err := st.GetUploadSession(t.Context(), "acct-1", mpSess.UploadID, afterGrace+2300)
	if err != nil || status.Status != "open" || len(status.UploadedParts) != 2 || status.UploadedParts[0].PartNumber != 1 || status.UploadedParts[1].PartNumber != 2 {
		t.Fatalf("GetUploadSession = %+v err=%v", status, err)
	}
}

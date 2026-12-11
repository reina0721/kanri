package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/store"
)

type relayTestClock struct{ now time.Time }

func (c *relayTestClock) Now() time.Time { return c.now }

type relayTestResponder struct{}

func (relayTestResponder) OK(w http.ResponseWriter, _ *http.Request, body any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
}

func (relayTestResponder) Created(w http.ResponseWriter, _ *http.Request, body any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
}

func (relayTestResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (relayTestResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

func (relayTestResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code}})
}

// fakeS3Pool emulates an S3-compatible store returning external cross-origin presigned URLs
// and supporting server-side UploadPart + CopyObject without local disk tokens.
type fakeS3Pool struct {
	mu         sync.Mutex
	id         string
	uploadMode string
	objects    map[string][]byte
	multiparts map[string]map[int32][]byte
}

func newFakeS3Pool(id, uploadMode string) *fakeS3Pool {
	return &fakeS3Pool{
		id:         id,
		uploadMode: uploadMode,
		objects:    map[string][]byte{},
		multiparts: map[string]map[int32][]byte{},
	}
}

func (f *fakeS3Pool) DriverName() string          { return "s3" }
func (f *fakeS3Pool) UploadTransportMode() string { return f.uploadMode }
func (f *fakeS3Pool) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	raw, err := io.ReadAll(in.Body)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	f.mu.Lock()
	f.objects[in.Key] = raw
	f.mu.Unlock()
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(raw)), ETag: "s3-put-" + fmt.Sprint(len(raw))}, nil
}
func (f *fakeS3Pool) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	f.mu.Lock()
	raw, ok := f.objects[in.Key]
	f.mu.Unlock()
	if !ok {
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}
	return objectstore.GetOutput{
		Body:          io.NopCloser(bytes.NewReader(raw)),
		Info:          objectstore.ObjectInfo{Key: in.Key, Size: int64(len(raw))},
		ContentLength: int64(len(raw)),
	}, nil
}
func (f *fakeS3Pool) HeadObject(_ context.Context, key string) (objectstore.ObjectInfo, error) {
	f.mu.Lock()
	raw, ok := f.objects[key]
	f.mu.Unlock()
	if !ok {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	return objectstore.ObjectInfo{Key: key, Size: int64(len(raw))}, nil
}
func (f *fakeS3Pool) DeleteObject(_ context.Context, key string) error {
	f.mu.Lock()
	delete(f.objects, key)
	f.mu.Unlock()
	return nil
}
func (f *fakeS3Pool) ListPrefix(context.Context, string, int, string) (objectstore.ListOutput, error) {
	return objectstore.ListOutput{}, nil
}
func (f *fakeS3Pool) PresignPut(_ context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{
		URL:       "http://nat1.example.test:9000/kanri-blobs/" + in.Key + "?X-Amz-Signature=deadbeef",
		Method:    http.MethodPut,
		Headers:   map[string]string{"Content-Type": in.ContentType},
		ExpiresAt: time.Now().Add(in.Expires),
	}, nil
}
func (f *fakeS3Pool) PresignGet(_ context.Context, in objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{URL: "http://nat1.example.test:9000/kanri-blobs/" + in.Key, Method: http.MethodGet}, nil
}
func (f *fakeS3Pool) InitMultipart(_ context.Context, key, _ string) (objectstore.MultipartInit, error) {
	f.mu.Lock()
	uid := fmt.Sprintf("s3mp-%d", len(f.multiparts)+1)
	f.multiparts[uid] = map[int32][]byte{}
	f.mu.Unlock()
	return objectstore.MultipartInit{UploadID: uid, Key: key}, nil
}
func (f *fakeS3Pool) PresignUploadPart(_ context.Context, key, uploadID string, partNumber int32, expires time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{
		URL:       fmt.Sprintf("http://nat1.example.test:9000/kanri-blobs/%s?partNumber=%d&uploadId=%s", key, partNumber, uploadID),
		Method:    http.MethodPut,
		ExpiresAt: time.Now().Add(expires),
	}, nil
}
func (f *fakeS3Pool) UploadPart(_ context.Context, _, uploadID string, partNumber int32, body io.Reader, _ int64) (string, error) {
	raw, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := f.multiparts[uploadID]
	if parts == nil {
		return "", objectstore.ErrNotFound
	}
	parts[partNumber] = raw
	return fmt.Sprintf("s3-etag-part-%d", partNumber), nil
}
func (f *fakeS3Pool) CompleteMultipart(_ context.Context, key, uploadID string, parts []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	stored := f.multiparts[uploadID]
	if stored == nil {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	ordered := slices.Clone(parts)
	slices.SortFunc(ordered, func(a, b objectstore.CompletedPart) int { return int(a.PartNumber - b.PartNumber) })
	var combined bytes.Buffer
	for _, p := range ordered {
		want := fmt.Sprintf("s3-etag-part-%d", p.PartNumber)
		if p.ETag != want {
			return objectstore.ObjectInfo{}, fmt.Errorf("etag mismatch for part %d: got %q want %q", p.PartNumber, p.ETag, want)
		}
		combined.Write(stored[p.PartNumber])
	}
	f.objects[key] = combined.Bytes()
	delete(f.multiparts, uploadID)
	return objectstore.ObjectInfo{Key: key, Size: int64(combined.Len()), ETag: "s3-mp-done"}, nil
}
func (f *fakeS3Pool) AbortMultipart(_ context.Context, _, uploadID string) error {
	f.mu.Lock()
	delete(f.multiparts, uploadID)
	f.mu.Unlock()
	return nil
}

type multiPoolTestRouter struct {
	mu      sync.RWMutex
	primary string
	stores  map[string]*fakeS3Pool
}

func (r *multiPoolTestRouter) For(string) (objectstore.Store, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	st := r.stores[r.primary]
	if st == nil {
		return nil, objectstore.ErrUnavailable
	}
	return st, nil
}
func (r *multiPoolTestRouter) LocalTokensFor(string) objectstore.LocalTokenHandler { return nil }
func (r *multiPoolTestRouter) StoreByID(id string) (objectstore.Store, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	st, ok := r.stores[id]
	return st, ok
}
func (r *multiPoolTestRouter) PrimaryStoreIDFor(string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.primary
}
func (r *multiPoolTestRouter) LocalTokensByID(string) objectstore.LocalTokenHandler { return nil }

type staticRuntimeCfg struct {
	mu   sync.RWMutex
	mode string
}

func (c *staticRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if ns != blobs.StorageQuotasNamespace {
		return nil, 0, false, nil
	}
	c.mu.RLock()
	m := c.mode
	c.mu.RUnlock()
	if m == "" {
		return nil, 0, false, nil
	}
	raw, err := json.Marshal(map[string]any{"uploadTransportMode": m})
	return raw, 1, true, err
}

var _ runtimecfg.Reader = (*staticRuntimeCfg)(nil)

// Minimal in-memory datastore for HTTP-level upload session & placement tests.
type relayMemCol struct {
	mu   sync.Mutex
	docs []map[string]any
}

func relayMatch(doc map[string]any, f datastore.Filter) bool {
	switch f.Op {
	case "", datastore.OpAll:
		return true
	case datastore.OpAnd:
		for _, c := range f.Children {
			if !relayMatch(doc, c) {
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
	default:
		return false
	}
}

func relayClone(src map[string]any) map[string]any {
	raw, _ := datastore.MarshalCanonicalJSON(src)
	var out map[string]any
	_ = datastore.DecodeJSON(raw, &out)
	return out
}

func (c *relayMemCol) FindOne(_ context.Context, filter datastore.Filter, out any, _ ...datastore.FindOneOption) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.docs {
		if relayMatch(d, filter) {
			return true, datastore.DecodeDocument(relayClone(d), out)
		}
	}
	return false, nil
}
func (c *relayMemCol) Find(context.Context, datastore.Filter, ...datastore.FindOption) (datastore.Cursor, error) {
	return nil, nil
}
func (c *relayMemCol) Count(context.Context, datastore.Filter) (int64, error) { return 0, nil }
func (c *relayMemCol) Insert(_ context.Context, doc any) error {
	m, err := datastore.EncodeDocument(doc)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.docs = append(c.docs, relayClone(m))
	c.mu.Unlock()
	return nil
}
func (c *relayMemCol) Replace(context.Context, datastore.Filter, any, ...datastore.WriteOption) (int64, error) {
	return 0, nil
}
func (c *relayMemCol) UpdateOne(_ context.Context, filter datastore.Filter, update datastore.Update, _ ...datastore.WriteOption) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, d := range c.docs {
		if relayMatch(d, filter) {
			cp := relayClone(d)
			if err := datastore.ApplyUpdate(cp, update, false); err != nil {
				return 0, err
			}
			c.docs[i] = cp
			return 1, nil
		}
	}
	return 0, nil
}
func (c *relayMemCol) UpdateMany(context.Context, datastore.Filter, datastore.Update) (int64, error) {
	return 0, nil
}
func (c *relayMemCol) FindOneAndUpdate(_ context.Context, filter datastore.Filter, update datastore.Update, out any, opts ...datastore.FindAndUpdateOption) (bool, error) {
	o := datastore.FindAndUpdateOptions{ReturnAfter: true}
	for _, fn := range opts {
		fn(&o)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, d := range c.docs {
		if relayMatch(d, filter) {
			cp := relayClone(d)
			if err := datastore.ApplyUpdate(cp, update, false); err != nil {
				return false, err
			}
			c.docs[i] = cp
			if out != nil {
				_ = datastore.DecodeDocument(relayClone(cp), out)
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
	cp := relayClone(m)
	c.docs = append(c.docs, cp)
	if out != nil {
		_ = datastore.DecodeDocument(relayClone(cp), out)
	}
	return true, nil
}
func (c *relayMemCol) DeleteOne(context.Context, datastore.Filter) (int64, error)  { return 0, nil }
func (c *relayMemCol) DeleteMany(context.Context, datastore.Filter) (int64, error) { return 0, nil }
func (c *relayMemCol) LockForUpdate(context.Context, datastore.Filter) error       { return nil }

type relayMemDS struct {
	mu   sync.Mutex
	cols map[string]*relayMemCol
}

func (m *relayMemDS) ID() string     { return "mem" }
func (m *relayMemDS) Driver() string { return "memory" }
func (m *relayMemDS) Collection(name string) datastore.Collection {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cols == nil {
		m.cols = map[string]*relayMemCol{}
	}
	c, ok := m.cols[name]
	if !ok {
		c = &relayMemCol{}
		m.cols[name] = c
	}
	return c
}
func (m *relayMemDS) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
func (m *relayMemDS) InTx(context.Context) bool                           { return false }
func (m *relayMemDS) EnsureSchema(context.Context, datastore.SchemaSpec) error { return nil }
func (m *relayMemDS) InspectSchema(context.Context, datastore.SchemaSpec) (datastore.SchemaReport, error) {
	return datastore.SchemaReport{OK: true}, nil
}
func (m *relayMemDS) CollectionStats(context.Context, []string) ([]datastore.CollectionStat, error) {
	return nil, nil
}
func (m *relayMemDS) Ping(context.Context) error              { return nil }
func (m *relayMemDS) Capabilities() datastore.Capabilities    { return datastore.Capabilities{Driver: "memory"} }
func (m *relayMemDS) Close(context.Context) error             { return nil }

type relayStaticHandle struct{ ds datastore.Store }

func (h relayStaticHandle) OwnerID() string                 { return store.OwnerID }
func (h relayStaticHandle) StoreID() string                 { return "mem" }
func (h relayStaticHandle) Store() (datastore.Store, error) { return h.ds, nil }
func (h relayStaticHandle) OnSwitch(func()) func()          { return func() {} }

func TestS3UploadRelayModesSecurityAndPinnedPoolSwitch(t *testing.T) {
	clk := &relayTestClock{now: time.Date(2026, 12, 11, 16, 0, 0, 0, time.UTC)}
	poolA := newFakeS3Pool("ml-rustfs-s3", "")
	poolB := newFakeS3Pool("backup-s3", "")
	router := &multiPoolTestRouter{
		primary: "ml-rustfs-s3",
		stores:  map[string]*fakeS3Pool{"ml-rustfs-s3": poolA, "backup-s3": poolB},
	}
	ds := &relayMemDS{}
	signer, err := blobs.NewTokenSigner("0123456789abcdef0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	rtCfg := &staticRuntimeCfg{mode: blobs.UploadTransportProxy}
	st := store.New(relayStaticHandle{ds: ds}, router, signer, clk, 10<<20)
	st.SetRuntimeCfg(rtCfg)

	h := Handlers{
		OwnerID:    store.OwnerID,
		Store:      st,
		Grants:     st,
		BlobRouter: router,
		Responder:  relayTestResponder{},
		Clock:      clk,
	}
	principal := access.Principal{AccountID: "acct-1"}

	// 1. Default proxy mode: single-shot upload returns same-origin relay1. grant (zero CORS!).
	payload := []byte(`{"credentials":"test-127-bytes"}`)
	sha := blobs.DigestBytes(payload)
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads", strings.NewReader(
		fmt.Sprintf(`{"expectedSha256":%q,"sizeBytes":%d,"mimeType":"application/json"}`, sha, len(payload)),
	))
	createRec := httptest.NewRecorder()
	h.createUpload(createRec, createReq, principal)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("createUpload status = %d body=%s", createRec.Code, createRec.Body.String())
	}
	var createEnv struct {
		Data uploadSessionDTO `json:"data"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createEnv); err != nil {
		t.Fatal(err)
	}
	if createEnv.Data.UploadGrant == nil || !strings.HasPrefix(createEnv.Data.UploadGrant.URL, "/api/v1/storage/direct/relay1.") {
		t.Fatalf("expected same-origin relay1. grant in proxy mode, got %+v", createEnv.Data.UploadGrant)
	}
	if createEnv.Data.FallbackGrant != nil {
		t.Fatalf("proxy mode must not emit redundant fallbackGrant, got %+v", createEnv.Data.FallbackGrant)
	}

	relayToken := strings.TrimPrefix(createEnv.Data.UploadGrant.URL, "/api/v1/storage/direct/")

	// Negative control: tampered token rejected with 403.
	badReq := httptest.NewRequest(http.MethodPut, "/api/v1/storage/direct/"+relayToken+"tampered", bytes.NewReader(payload))
	badReq.SetPathValue("token", relayToken+"tampered")
	badRec := httptest.NewRecorder()
	h.directPut(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("tampered relay token status = %d, want 403", badRec.Code)
	}

	// Negative control: oversize chunked body (ContentLength = -1) rejected with 413.
	oversizeBody := append(slices.Clone(payload), 'X')
	bigReq := httptest.NewRequest(http.MethodPut, createEnv.Data.UploadGrant.URL, io.NopCloser(bytes.NewReader(oversizeBody)))
	bigReq.ContentLength = -1
	bigReq.SetPathValue("token", relayToken)
	bigRec := httptest.NewRecorder()
	h.directPut(bigRec, bigReq)
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize chunked relay upload status = %d, want 413 body=%s", bigRec.Code, bigRec.Body.String())
	}

	// Simulate mid-upload hot switch of active blob pool to backup-s3; in-flight session must stay pinned to ml-rustfs-s3!
	router.mu.Lock()
	router.primary = "backup-s3"
	router.mu.Unlock()

	putReq := httptest.NewRequest(http.MethodPut, createEnv.Data.UploadGrant.URL, bytes.NewReader(payload))
	putReq.SetPathValue("token", relayToken)
	putRec := httptest.NewRecorder()
	h.directPut(putRec, putReq)
	if putRec.Code != http.StatusOK || putRec.Header().Get("ETag") == "" {
		t.Fatalf("relay directPut status=%d etag=%q body=%s", putRec.Code, putRec.Header().Get("ETag"), putRec.Body.String())
	}

	compReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads/"+createEnv.Data.UploadID+"/complete", strings.NewReader(`{}`))
	compReq.SetPathValue("uploadId", createEnv.Data.UploadID)
	compRec := httptest.NewRecorder()
	h.completeUpload(compRec, compReq, principal)
	if compRec.Code != http.StatusOK {
		t.Fatalf("completeUpload after hot pool switch status=%d body=%s", compRec.Code, compRec.Body.String())
	}
	if _, ok := poolA.objects[blobs.ObjectKeyForHash(sha)]; !ok {
		t.Fatalf("expected CAS blob promoted on pinned poolA")
	}

	// Switch back to poolA and test multipart relay in proxy mode.
	router.mu.Lock()
	router.primary = "ml-rustfs-s3"
	router.mu.Unlock()

	part1, part2 := []byte("HELLO-S3-"), []byte("MULTIPART-RELAY")
	fullMP := append(slices.Clone(part1), part2...)
	mpSha := blobs.DigestBytes(fullMP)
	mpCreateReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads", strings.NewReader(
		fmt.Sprintf(`{"expectedSha256":%q,"sizeBytes":%d,"mimeType":"application/octet-stream","multipart":true}`, mpSha, len(fullMP)),
	))
	mpCreateRec := httptest.NewRecorder()
	h.createUpload(mpCreateRec, mpCreateReq, principal)
	if mpCreateRec.Code != http.StatusCreated {
		t.Fatalf("multipart createUpload status=%d", mpCreateRec.Code)
	}
	var mpEnv struct {
		Data uploadSessionDTO `json:"data"`
	}
	_ = json.Unmarshal(mpCreateRec.Body.Bytes(), &mpEnv)

	var completedParts []map[string]any
	for idx, chunk := range [][]byte{part1, part2} {
		pn := idx + 1
		pReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads/"+mpEnv.Data.UploadID+"/parts", strings.NewReader(fmt.Sprintf(`{"partNumber":%d}`, pn)))
		pReq.SetPathValue("uploadId", mpEnv.Data.UploadID)
		pRec := httptest.NewRecorder()
		h.presignPart(pRec, pReq, principal)
		if pRec.Code != http.StatusOK {
			t.Fatalf("presignPart %d status=%d body=%s", pn, pRec.Code, pRec.Body.String())
		}
		var gEnv struct {
			Data grantDTO `json:"data"`
		}
		_ = json.Unmarshal(pRec.Body.Bytes(), &gEnv)
		if !strings.HasPrefix(gEnv.Data.URL, "/api/v1/storage/direct/relay1.") {
			t.Fatalf("expected relay1. part grant in proxy mode, got %+v", gEnv.Data)
		}
		tok := strings.TrimPrefix(gEnv.Data.URL, "/api/v1/storage/direct/")
		uReq := httptest.NewRequest(http.MethodPut, gEnv.Data.URL, bytes.NewReader(chunk))
		uReq.SetPathValue("token", tok)
		uRec := httptest.NewRecorder()
		h.directPut(uRec, uReq)
		if uRec.Code != http.StatusOK {
			t.Fatalf("relay part %d PUT status=%d body=%s", pn, uRec.Code, uRec.Body.String())
		}
		var putBody struct {
			Data struct {
				ETag string `json:"etag"`
			} `json:"data"`
		}
		_ = json.Unmarshal(uRec.Body.Bytes(), &putBody)
		if putBody.Data.ETag != fmt.Sprintf("s3-etag-part-%d", pn) {
			t.Fatalf("part %d ETag = %q, want authoritative S3 ETag", pn, putBody.Data.ETag)
		}
		completedParts = append(completedParts, map[string]any{"partNumber": pn, "etag": putBody.Data.ETag})
	}
	mpCompBody, _ := json.Marshal(map[string]any{"parts": completedParts})
	mpCompReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads/"+mpEnv.Data.UploadID+"/complete", bytes.NewReader(mpCompBody))
	mpCompReq.SetPathValue("uploadId", mpEnv.Data.UploadID)
	mpCompRec := httptest.NewRecorder()
	h.completeUpload(mpCompRec, mpCompReq, principal)
	if mpCompRec.Code != http.StatusOK {
		t.Fatalf("multipart completeUpload status=%d body=%s", mpCompRec.Code, mpCompRec.Body.String())
	}

	// 2. Auto mode: emits external S3 uploadGrant + same-origin fallbackGrant.
	rtCfg.mu.Lock()
	rtCfg.mode = blobs.UploadTransportAuto
	rtCfg.mu.Unlock()

	autoPayload := []byte("auto-fallback-payload")
	autoReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads", strings.NewReader(
		fmt.Sprintf(`{"expectedSha256":%q,"sizeBytes":%d,"mimeType":"text/plain"}`, blobs.DigestBytes(autoPayload), len(autoPayload)),
	))
	autoRec := httptest.NewRecorder()
	h.createUpload(autoRec, autoReq, principal)
	var autoEnv struct {
		Data uploadSessionDTO `json:"data"`
	}
	_ = json.Unmarshal(autoRec.Body.Bytes(), &autoEnv)
	if autoEnv.Data.UploadGrant == nil || !strings.HasPrefix(autoEnv.Data.UploadGrant.URL, "http://nat1.example.test:9000/") {
		t.Fatalf("auto mode must return direct S3 uploadGrant, got %+v", autoEnv.Data.UploadGrant)
	}
	if autoEnv.Data.FallbackGrant == nil || !strings.HasPrefix(autoEnv.Data.FallbackGrant.URL, "/api/v1/storage/direct/relay1.") {
		t.Fatalf("auto mode must return same-origin fallbackGrant, got %+v", autoEnv.Data.FallbackGrant)
	}

	// 3. Direct mode: emits external S3 uploadGrant with NO fallbackGrant.
	rtCfg.mu.Lock()
	rtCfg.mode = blobs.UploadTransportDirect
	rtCfg.mu.Unlock()

	dirPayload := []byte("strict-direct-payload")
	dirReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads", strings.NewReader(
		fmt.Sprintf(`{"expectedSha256":%q,"sizeBytes":%d,"mimeType":"text/plain"}`, blobs.DigestBytes(dirPayload), len(dirPayload)),
	))
	dirRec := httptest.NewRecorder()
	h.createUpload(dirRec, dirReq, principal)
	var dirEnv struct {
		Data uploadSessionDTO `json:"data"`
	}
	_ = json.Unmarshal(dirRec.Body.Bytes(), &dirEnv)
	if dirEnv.Data.UploadGrant == nil || !strings.HasPrefix(dirEnv.Data.UploadGrant.URL, "http://nat1.example.test:9000/") {
		t.Fatalf("direct mode must return direct S3 uploadGrant, got %+v", dirEnv.Data.UploadGrant)
	}
	if dirEnv.Data.FallbackGrant != nil {
		t.Fatalf("direct mode must NOT emit fallbackGrant, got %+v", dirEnv.Data.FallbackGrant)
	}

	// 3b. Per-store uploadMode override ("auto") takes precedence over global "proxy" policy.
	rtCfg.mu.Lock()
	rtCfg.mode = blobs.UploadTransportProxy
	rtCfg.mu.Unlock()
	poolA.uploadMode = blobs.UploadTransportAuto
	ovPayload := []byte("per-store-override-payload")
	ovReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads", strings.NewReader(
		fmt.Sprintf(`{"expectedSha256":%q,"sizeBytes":%d,"mimeType":"text/plain"}`, blobs.DigestBytes(ovPayload), len(ovPayload)),
	))
	ovRec := httptest.NewRecorder()
	h.createUpload(ovRec, ovReq, principal)
	var ovEnv struct {
		Data uploadSessionDTO `json:"data"`
	}
	_ = json.Unmarshal(ovRec.Body.Bytes(), &ovEnv)
	if ovEnv.Data.UploadGrant == nil || !strings.HasPrefix(ovEnv.Data.UploadGrant.URL, "http://nat1.example.test:9000/") || ovEnv.Data.FallbackGrant == nil {
		t.Fatalf("per-store auto override must return direct uploadGrant + fallbackGrant even when global is proxy, got %+v", ovEnv.Data)
	}
	poolA.uploadMode = ""

	// 4. Expired relay token rejected with 403.
	clk.now = clk.now.Add(4 * time.Hour)
	expReq := httptest.NewRequest(http.MethodPut, createEnv.Data.UploadGrant.URL, bytes.NewReader(payload))
	expReq.SetPathValue("token", relayToken)
	expRec := httptest.NewRecorder()
	h.directPut(expRec, expReq)
	if expRec.Code != http.StatusForbidden {
		t.Fatalf("expired relay token status = %d, want 403", expRec.Code)
	}
}

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/store"
)

type countingS3Pool struct {
	*fakeS3Pool
	getCount atomic.Int32
}

func (c *countingS3Pool) GetObject(ctx context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	c.getCount.Add(1)
	return c.fakeS3Pool.GetObject(ctx, in)
}

func (c *countingS3Pool) CopyObject(_ context.Context, srcKey, dstKey, _ string) (objectstore.ObjectInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, ok := c.objects[srcKey]
	if !ok {
		return objectstore.ObjectInfo{}, objectstore.ErrNotFound
	}
	cp := append([]byte(nil), raw...)
	c.objects[dstKey] = cp
	return objectstore.ObjectInfo{Key: dstKey, Size: int64(len(cp))}, nil
}

type captureGate struct {
	lastFilename string
}

func (g *captureGate) Name() string { return "capture" }
func (g *captureGate) Inspect(_ context.Context, in ingestion.Input) (ingestion.Verdict, error) {
	g.lastFilename = in.Filename
	return ingestion.Verdict{Action: ingestion.ActionAllow}, nil
}

type trackBDSHandle struct{ ds datastore.Store }

func (h trackBDSHandle) OwnerID() string                 { return store.OwnerID }
func (h trackBDSHandle) StoreID() string                 { return h.ds.ID() }
func (h trackBDSHandle) Store() (datastore.Store, error) { return h.ds, nil }
func (h trackBDSHandle) OnSwitch(func()) func()          { return func() {} }

type trackBBlobRouter struct {
	primary string
	pools   map[string]objectstore.Store
}

func (r *trackBBlobRouter) For(string) (objectstore.Store, error)            { return r.pools[r.primary], nil }
func (r *trackBBlobRouter) LocalTokensFor(string) objectstore.LocalTokenHandler { return nil }
func (r *trackBBlobRouter) StoreByID(id string) (objectstore.Store, bool) {
	s, ok := r.pools[id]
	return s, ok
}
func (r *trackBBlobRouter) PrimaryStoreIDFor(string) string                   { return r.primary }
func (r *trackBBlobRouter) LocalTokensByID(string) objectstore.LocalTokenHandler { return nil }

func TestFormatDispositionRFC5987AndASCII(t *testing.T) {
	disp := formatDisposition("attachment", "2026年积分表'final.xlsx")
	if !strings.Contains(disp, `filename="`) {
		t.Fatalf("expected ASCII fallback filename= in %q", disp)
	}
	if !strings.Contains(disp, "filename*=UTF-8''") {
		t.Fatalf("expected RFC 5987 filename*=UTF-8'' in %q", disp)
	}
	if !strings.Contains(disp, "%27final.xlsx") {
		t.Fatalf("expected single quote escaped in RFC 5987 param: %q", disp)
	}
}

func TestRelaySinglePutInlineSHA256AndFilenameGate(t *testing.T) {
	ds := memstore.New("test")
	for _, sc := range store.Schemas() {
		if err := ds.EnsureSchema(context.Background(), sc); err != nil {
			t.Fatal(err)
		}
	}
	pool := &countingS3Pool{fakeS3Pool: newFakeS3Pool("s3-primary", blobs.UploadTransportProxy)}
	router := &trackBBlobRouter{
		primary: "s3-primary",
		pools:   map[string]objectstore.Store{"s3-primary": pool},
	}
	clk := &relayTestClock{now: time.Date(2026, 8, 6, 10, 0, 0, 0, time.UTC)}
	signer, err := blobs.NewTokenSigner("0123456789abcdef0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(trackBDSHandle{ds: ds}, router, signer, clk, 10<<20)
	gate := &captureGate{}
	gates := store.NewIngestionGates()
	if err := gates.AddIngestionGate(gate); err != nil {
		t.Fatal(err)
	}
	st.SetIngestionGates(gates)

	h := Handlers{
		Store:      st,
		Grants:     st,
		BlobRouter: router,
		Clock:      clk,
		Responder:  relayTestResponder{},
	}

	payload := []byte("hello inline sha256 relay upload")
	digest := blobs.DigestBytes(payload)

	// 1. Open single-shot upload with filename.
	createBody, _ := json.Marshal(map[string]any{
		"expectedSha256": digest,
		"sizeBytes":      len(payload),
		"mimeType":       "text/plain",
		"filename":       "季度报表.txt",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads", bytes.NewReader(createBody))
	rec := httptest.NewRecorder()
	h.createUpload(rec, req, access.Principal{AccountID: "alice"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("createUpload status=%d body=%s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Data struct {
			UploadID    string `json:"uploadId"`
			UploadGrant struct {
				URL string `json:"url"`
			} `json:"uploadGrant"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("unmarshal createResp: %v", err)
	}
	token := strings.TrimPrefix(createResp.Data.UploadGrant.URL, "/api/v1/storage/direct/")
	if !strings.HasPrefix(token, blobs.RelayTokenPrefix) {
		t.Fatalf("expected relay token, got %q", token)
	}

	// 2. PUT payload via relay directPut.
	putReq := httptest.NewRequest(http.MethodPut, createResp.Data.UploadGrant.URL, bytes.NewReader(payload))
	putReq.SetPathValue("token", token)
	putRec := httptest.NewRecorder()
	h.directPut(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("directPut status=%d body=%s", putRec.Code, putRec.Body.String())
	}

	// 3. Complete upload session — must skip S3 GetObject re-download and pass filename to gate.
	compReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/uploads/"+createResp.Data.UploadID+"/complete", nil)
	compReq.SetPathValue("uploadId", createResp.Data.UploadID)
	compRec := httptest.NewRecorder()
	h.completeUpload(compRec, compReq, access.Principal{AccountID: "alice"})
	if compRec.Code != http.StatusOK {
		t.Fatalf("completeUpload status=%d body=%s", compRec.Code, compRec.Body.String())
	}
	if gotGets := pool.getCount.Load(); gotGets != 0 {
		t.Fatalf("expected 0 S3 GetObject calls on inline-hashed single-shot relay completion, got %d", gotGets)
	}
	if gate.lastFilename != "季度报表.txt" {
		t.Fatalf("expected ingestion gate filename %q, got %q", "季度报表.txt", gate.lastFilename)
	}
}

func TestPreviewStreamPlacementFallback(t *testing.T) {
	ctx := context.Background()
	ds := memstore.New("test")
	for _, sc := range store.Schemas() {
		if err := ds.EnsureSchema(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}
	hot := newFakeS3Pool("pool-hot", blobs.UploadTransportProxy)
	cold := newFakeS3Pool("pool-cold", blobs.UploadTransportProxy)
	router := &trackBBlobRouter{
		primary: "pool-hot",
		pools:   map[string]objectstore.Store{"pool-hot": hot, "pool-cold": cold},
	}
	clk := &relayTestClock{now: time.Date(2026, 8, 6, 10, 0, 0, 0, time.UTC)}
	signer, err := blobs.NewTokenSigner("0123456789abcdef0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(trackBDSHandle{ds: ds}, router, signer, clk, 10<<20)

	payload := []byte("cold-tier-preview-payload")
	info, err := st.PutBytes(ctx, payload, "text/plain", "alice", clk.Now().UnixMilli())
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	// Rebalance to pool-cold.
	_, _ = cold.PutObject(ctx, objectstore.PutInput{Key: info.ObjectKey, Body: bytes.NewReader(payload), Size: int64(len(payload))}) // Test fixture setup.
	_ = st.RecordPlacement(ctx, info.SHA256, "pool-cold", info.SizeBytes, clk.Now().UnixMilli()+1)                                  // Test fixture setup.
	_ = hot.DeleteObject(ctx, info.ObjectKey)                                                                                       // Test fixture setup.

	grant, err := st.IssuePreviewGrant(ctx, api.StreamGrantInput{
		SHA256:    info.SHA256,
		Filename:  "notes.txt",
		MIMEType:  "text/plain",
		AccountID: "alice",
		TTL:       5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("IssuePreviewGrant: %v", err)
	}
	h := Handlers{
		Store:      st,
		Grants:     st,
		BlobRouter: router,
		Clock:      clk,
		Responder:  relayTestResponder{},
	}
	req := httptest.NewRequest(http.MethodGet, grant.URL, nil)
	req.SetPathValue("token", grant.Token)
	rec := httptest.NewRecorder()
	h.streamPreview(rec, req)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Fatalf("streamPreview placement fallback = (%d, %q), want (200, %q)", rec.Code, rec.Body.String(), payload)
	}
	if body := rec.Header().Get("Content-Disposition"); !strings.Contains(body, `filename="notes.txt"`) {
		t.Fatalf("expected ASCII filename in Content-Disposition: %q", body)
	}
}

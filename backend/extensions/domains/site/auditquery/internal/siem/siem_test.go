package siem

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

type stubAuditTailer struct {
	facts []audit.Fact
}

func (s *stubAuditTailer) Query(_ context.Context, _ audit.QueryFilter) (audit.QueryPage, error) {
	return audit.QueryPage{Items: s.facts, Total: int64(len(s.facts))}, nil
}

func (s *stubAuditTailer) TailAfterSeq(_ context.Context, _ string, afterSeq int64, limit int) ([]audit.Fact, error) {
	out := make([]audit.Fact, 0)
	for _, f := range s.facts {
		if f.ChainSeq > afterSeq {
			out = append(out, f)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

type memObjStore struct {
	objectstore.Store
	mu   sync.Mutex
	objs map[string][]byte
}

func (m *memObjStore) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	raw, err := io.ReadAll(in.Body)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.objs == nil {
		m.objs = make(map[string][]byte)
	}
	m.objs[in.Key] = raw
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(raw))}, nil
}

type memObjRouter struct{ st *memObjStore }

func (r memObjRouter) For(_ string) (objectstore.Store, error)       { return r.st, nil }
func (r memObjRouter) LocalTokensFor(_ string) objectstore.LocalTokenHandler { return nil }
func (r memObjRouter) StoreByID(_ string) (objectstore.Store, bool)  { return r.st, true }

type failOnceHTTP struct {
	mu    sync.Mutex
	fail  bool
	inner *http.Client
}

func (c *failOnceHTTP) PostJSON(ctx context.Context, endpoint string, body []byte, headers map[string]string) error {
	c.mu.Lock()
	shouldFail := c.fail
	c.mu.Unlock()
	if shouldFail {
		return errors.New("simulated siem receiver outage")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.inner.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close() // Test response body cleanup.
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("bad status")
	}
	return nil
}

func TestSIEMFormattingSyslogWebhookS3AndDLQRetry(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	fact1 := audit.Fact{
		ID:            "00000000000000000000000000000011",
		CorrelationID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Action:        "accounts.login.failed",
		Actor:         audit.UUID("alice").String(),
		Outcome:       string(audit.Denied),
		OccurredAt:    now,
		ChainStream:   audit.DefaultChainStream,
		ChainSeq:      1,
		PrevHash:      audit.GenesisHash,
		HashVersion:   1,
	}
	fact1.EntryHash = audit.ComputeEntryHash(fact1)

	// 1. Verify RFC 5424 & CEF formatting.
	rfcLine := FormatRFC5424(fact1, "kanri-node-1")
	if !strings.HasPrefix(rfcLine, "<84>1 ") || !strings.Contains(rfcLine, "kanri@32473") || !strings.Contains(rfcLine, fact1.EntryHash) {
		t.Fatalf("unexpected RFC5424 line: %q", rfcLine)
	}
	cefLine := FormatCEF(fact1)
	if !strings.HasPrefix(cefLine, "CEF:0|Kanri|KnowledgePlatform|1.0|accounts.login.failed|") || !strings.Contains(cefLine, "cn1=1") {
		t.Fatalf("unexpected CEF line: %q", cefLine)
	}

	// 2. Setup live local TCP syslog listener + HMAC webhook server + memory S3 store.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer func() { _ = ln.Close() }() // Test listener cleanup.
	syslogReceived := make(chan string, 4)
	go func() {
		for {
			conn, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }() // Test connection cleanup.
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					syslogReceived <- sc.Text()
				}
			}(conn)
		}
	}()

	var webhookMu sync.Mutex
	var webhookSig string
	var webhookBody []byte
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		webhookMu.Lock()
		webhookSig = r.Header.Get("X-Kanri-Signature-256")
		webhookBody = raw
		webhookMu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer whSrv.Close()

	// 3. Setup Forwarder with EnvelopeCipher (encrypted sink secret!).
	k1, err := secretport.ParseKeyEntry("k1:secret-master-key-v1", "k1")
	if err != nil {
		t.Fatal(err)
	}
	k2, err := secretport.ParseKeyEntry("k2:secret-master-key-v2", "k2")
	if err != nil {
		t.Fatal(err)
	}
	cipher1 := secretport.NewKeyringCipher(&k1, nil, "test", nil)
	ms := memstore.New("siem-test")
	for _, sc := range Schemas() {
		if err := ms.EnsureSchema(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}
	objStore := &memObjStore{}
	httpClient := &failOnceHTTP{fail: true, inner: whSrv.Client()}
	tailer := &stubAuditTailer{facts: []audit.Fact{fact1}}

	fwd := NewForwarder(Deps{
		Handle:  memstore.NewRouter(ms, nil).For(OwnerID),
		Reader:  tailer,
		Objects: memObjRouter{st: objStore},
		Webhook: httpClient,
		Cipher:  cipher1,
	})

	// Create 3 sinks: TCP syslog, HMAC Webhook (initially failing to test DLQ!), and S3 gzip archive.
	_, err = fwd.CreateSink(ctx, CreateSinkInput{
		Name: "Syslog TCP", Kind: KindSyslogRFC5424, Endpoint: ln.Addr().String(), Protocol: "tcp", ActorAccountID: "admin",
	})
	if err != nil {
		t.Fatalf("CreateSink syslog: %v", err)
	}
	whSink, err := fwd.CreateSink(ctx, CreateSinkInput{
		Name: "SIEM Webhook", Kind: KindWebhook, Endpoint: whSrv.URL, Secret: "wh-top-secret", ActorAccountID: "admin",
	})
	if err != nil {
		t.Fatalf("CreateSink webhook: %v", err)
	}
	_, err = fwd.CreateSink(ctx, CreateSinkInput{
		Name: "Compliance S3", Kind: KindS3Archive, BucketPrefix: "compliance-audit", ActorAccountID: "admin",
	})
	if err != nil {
		t.Fatalf("CreateSink s3: %v", err)
	}

	// Verify envelope rotation re-wraps webhook secret under k2!
	cipher2 := secretport.NewKeyringCipher(&k2, []secretport.KeyEntry{k1}, "test", nil)
	fwd.cipher = cipher2
	rotRes, err := fwd.RotateEnvelopes(ctx)
	if err != nil || rotRes.Rotated != 1 {
		t.Fatalf("RotateEnvelopes = %+v, err=%v; want Rotated=1", rotRes, err)
	}

	// RunOnce: Syslog & S3 succeed immediately, Webhook fails into DLQ.
	_ = fwd.RunOnce(ctx)

	select {
	case got := <-syslogReceived:
		if !strings.Contains(got, fact1.EntryHash) {
			t.Fatalf("syslog received unexpected message: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for TCP syslog event")
	}

	objStore.mu.Lock()
	if len(objStore.objs) != 1 {
		objStore.mu.Unlock()
		t.Fatalf("expected 1 archived S3 object, got %d", len(objStore.objs))
	}
	var gzBytes []byte
	for _, v := range objStore.objs {
		gzBytes = v
	}
	objStore.mu.Unlock()
	gr, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	plainNDJSON, _ := io.ReadAll(gr)
	_ = gr.Close() // Test reader cleanup.
	if !strings.Contains(string(plainNDJSON), fact1.EntryHash) {
		t.Fatalf("archived NDJSON missing entryHash: %q", string(plainNDJSON))
	}

	// Verify Webhook batch landed in DLQ, then recover receiver and RetryDLQ!
	dlq, err := fwd.ListDLQ(ctx, whSink.SinkID, 10)
	if err != nil || len(dlq) != 1 || dlq[0].EventCount != 1 {
		t.Fatalf("ListDLQ = %+v, err=%v", dlq, err)
	}
	httpClient.mu.Lock()
	httpClient.fail = false
	httpClient.mu.Unlock()

	if err := fwd.RetryDLQ(ctx, dlq[0].DLQID); err != nil {
		t.Fatalf("RetryDLQ: %v", err)
	}
	dlqAfter, _ := fwd.ListDLQ(ctx, whSink.SinkID, 10)
	if len(dlqAfter) != 0 {
		t.Fatalf("expected empty DLQ after retry, got %d", len(dlqAfter))
	}
	webhookMu.Lock()
	mac := hmac.New(sha256.New, []byte("wh-top-secret"))
	mac.Write(webhookBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if webhookSig != wantSig {
		webhookMu.Unlock()
		t.Fatalf("webhook signature = %q, want %q", webhookSig, wantSig)
	}
	webhookMu.Unlock()
}

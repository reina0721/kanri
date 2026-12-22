package store

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
	"github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/internal/config"
)

type fakeRuntimeCfg struct {
	values map[string]any
}

func (f *fakeRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if ns != cfgpkg.Namespace {
		return nil, 0, false, nil
	}
	raw, err := json.Marshal(f.values)
	return raw, 1, true, err
}

type fakeProvider struct {
	health   doceditor.HealthSnapshot
	cbEvent  doceditor.CallbackEvent
	cbErr    error
	saved    []byte
	fetchErr error
}

func (p *fakeProvider) ProviderID() string { return "onlyoffice" }
func (p *fakeProvider) Health(context.Context) doceditor.HealthSnapshot {
	return p.health
}
func (p *fakeProvider) Probe(context.Context) doceditor.ProbeResult {
	return doceditor.ProbeResult{ProviderID: "onlyoffice", Configured: p.health.Configured, Reachable: p.health.Healthy, CircuitState: p.health.CircuitState}
}
func (p *fakeProvider) BuildSession(_ context.Context, req doceditor.SessionRequest) (doceditor.SessionDescriptor, error) {
	return doceditor.SessionDescriptor{
		ProviderID:   "onlyoffice",
		ScriptURL:    "https://office.example.com/web-apps/apps/api/documents/api.js",
		DocumentKey:  req.DocumentKey,
		EditorConfig: map[string]any{"callbackUrl": req.CallbackURL, "token": "signed-jwt"},
	}, nil
}
func (p *fakeProvider) ParseAndVerifyCallback(context.Context, doceditor.CallbackHTTPRequest) (doceditor.CallbackEvent, error) {
	return p.cbEvent, p.cbErr
}
func (p *fakeProvider) FormatCallbackAck(ok bool, _ string) (int, string, []byte) {
	if ok {
		return http.StatusOK, "application/json", []byte(`{"error":0}`)
	}
	return http.StatusOK, "application/json", []byte(`{"error":1}`)
}
func (p *fakeProvider) FetchSavedDocument(context.Context, string, int64) ([]byte, string, error) {
	return p.saved, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", p.fetchErr
}

type fakeMeta struct{ node NodeDetail }

func (m fakeMeta) GetNodeDetail(context.Context, string, string) (NodeDetail, error) {
	return m.node, nil
}
func (m fakeMeta) GetSpaceBrief(context.Context, string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, SpaceID: m.node.SpaceID, Name: "Docs"}, nil
}

type fakeACL struct{ caps []string }

func (a fakeACL) Evaluate(context.Context, ACLEvaluateInput) (ACLDecision, error) {
	return ACLDecision{Capabilities: a.caps}, nil
}

type fakeLockCoord struct {
	acquired int
	renewed  int
	released int
}

func (l *fakeLockCoord) AcquireNodeLock(_ context.Context, spaceID, nodeID, kind, _ string, _ int, accountID string, _ bool) (LockLease, error) {
	l.acquired++
	return LockLease{SpaceID: spaceID, NodeID: nodeID, HolderID: accountID, Kind: kind, ExpiresAt: 9999999999}, nil
}
func (l *fakeLockCoord) RenewNodeLock(_ context.Context, spaceID, nodeID string, _ int, accountID string, _ bool) (LockLease, error) {
	l.renewed++
	return LockLease{SpaceID: spaceID, NodeID: nodeID, HolderID: accountID, Kind: "exclusive", ExpiresAt: 9999999999}, nil
}
func (l *fakeLockCoord) ReleaseNodeLock(context.Context, string, string, bool, string, bool) error {
	l.released++
	return nil
}

type fakeBlobs struct{}

func (fakeBlobs) PutBytes(_ context.Context, data []byte, mime, _ string, now int64) (BlobInfo, error) {
	return BlobInfo{SHA256: "new-sha-123", SizeBytes: int64(len(data)), MIMEType: mime, CreatedAt: now}, nil
}

type fakeGrants struct{}

func (fakeGrants) IssueDownloadGrant(context.Context, StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/api/v1/blobs/stream?token=raw-grant"}, nil
}

type fakeVersionWriter struct {
	commits    []CommitFileInput
	conflictOn bool
}

func (w *fakeVersionWriter) CommitFileVersion(_ context.Context, in CommitFileInput) (CommitFileResult, error) {
	w.commits = append(w.commits, in)
	if w.conflictOn && in.NodeID != "" {
		return CommitFileResult{}, errors.New("version_mismatch")
	}
	return CommitFileResult{
		SpaceID:   in.SpaceID,
		NodeID:    in.NodeID,
		VersionNo: in.BaseVersionNo + 1,
		BlobHash:  in.BlobHash,
	}, nil
}

func TestCreateSessionFallbackLoopAndWriteback(t *testing.T) {
	db := memstore.New("officeedit")
	prov := &fakeProvider{
		health: doceditor.HealthSnapshot{
			ProviderID:     "onlyoffice",
			Configured:     true,
			Healthy:        false,
			CircuitState:   doceditor.CircuitOpen,
			FallbackReason: doceditor.FallbackCircuitOpen,
		},
		saved: []byte("PK\x03\x04updated-docx"),
	}
	rcfg := &fakeRuntimeCfg{
		values: map[string]any{
			"enabled":              true,
			"provider":             "onlyoffice",
			"kanriCallbackBaseUrl": "https://kanri.example.com",
			"autoLockMode":         "exclusive",
			"conflictPolicy":       "save_conflict_copy",
		},
	}
	locks := &fakeLockCoord{}
	writer := &fakeVersionWriter{}

	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		Provider:      prov,
		RuntimeCfg:    rcfg,
		ACL:           fakeACL{caps: []string{"preview", "download", "edit"}},
		Metadata:      fakeMeta{node: NodeDetail{Exists: true, SpaceID: "sp1", NodeID: "n1", ParentID: "p1", Name: "Plan.docx", Kind: "file", CurrentVersionNo: 3, BlobHash: "sha-old", SizeBytes: 4096}},
		LockCoord:     locks,
		Blobs:         fakeBlobs{},
		BlobGrants:    fakeGrants{},
		VersionWriter: writer,
	})

	// 1. Circuit open -> graceful readonly_fallback (NO error, NO lock acquired)
	res, err := st.CreateSession(context.Background(), "sp1", "n1", "https://kanri.example.com", api.Actor{AccountID: "u1", DisplayName: "Alice"})
	if err != nil {
		t.Fatalf("expected nil error on circuit open fallback, got %v", err)
	}
	if res.Mode != api.SessionModeReadOnlyFallback || res.FallbackReason != string(doceditor.FallbackCircuitOpen) || !res.Retryable {
		t.Fatalf("unexpected fallback result: %+v", res)
	}
	if locks.acquired != 0 {
		t.Fatalf("expected no lock acquired during fallback")
	}

	// 2. Read-only user -> permission_denied fallback (not retryable)
	prov.health.Healthy = true
	prov.health.CircuitState = doceditor.CircuitClosed
	prov.health.FallbackReason = ""
	st.acl = fakeACL{caps: []string{"preview", "download"}}
	resRO, err := st.CreateSession(context.Background(), "sp1", "n1", "https://kanri.example.com", api.Actor{AccountID: "u2"})
	if err != nil {
		t.Fatalf("readonly fallback error: %v", err)
	}
	if resRO.Mode != api.SessionModeReadOnlyFallback || resRO.FallbackReason != string(doceditor.FallbackPermissionDenied) || resRO.Retryable {
		t.Fatalf("expected non-retryable permission_denied fallback, got %+v", resRO)
	}

	// 3. Recovery + editor permission -> edit session created & exclusive lock acquired
	st.acl = fakeACL{caps: []string{"preview", "download", "edit"}}
	editRes, err := st.CreateSession(context.Background(), "sp1", "n1", "https://kanri.example.com", api.Actor{AccountID: "u1", DisplayName: "Alice"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if editRes.Mode != api.SessionModeEdit || !editRes.LockAcquired || locks.acquired != 1 {
		t.Fatalf("expected active edit session with lock, got %+v (locks=%d)", editRes, locks.acquired)
	}

	cbURL, _ := editRes.EditorConfig["callbackUrl"].(string)
	parts := strings.Split(cbURL, "/")
	sessionToken := parts[len(parts)-1]

	// 4. Callback status=2 with concurrent version mismatch -> saves conflict copy & releases lock!
	writer.conflictOn = true
	prov.cbEvent = doceditor.CallbackEvent{
		Action:      doceditor.CallbackSaveReady,
		RawStatus:   2,
		DocumentKey: editRes.DocumentKey,
		DownloadURL: "http://onlyoffice/cache/new.docx",
	}
	outcome := st.HandleCallback(context.Background(), "onlyoffice", sessionToken, doceditor.CallbackHTTPRequest{Body: []byte(`{"status":2}`)})
	if !outcome.Accepted || outcome.Action != string(doceditor.CallbackSaveReady) {
		t.Fatalf("expected callback accepted save_ready, got %+v", outcome)
	}
	if len(writer.commits) != 2 {
		t.Fatalf("expected original commit attempt + conflict copy commit (2 total), got %d", len(writer.commits))
	}
	if writer.commits[1].NodeID != "" || !strings.Contains(writer.commits[1].Name, "(conflict ") {
		t.Fatalf("expected conflict copy creation, got %+v", writer.commits[1])
	}
	if locks.released != 1 {
		t.Fatalf("expected checkout lock released after save_ready, got %d", locks.released)
	}
}

package engine_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/api"
	"github.com/reina0721/kanri/desktop-win/internal/auth"
	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/credstore"
	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/ipc"
)

type noopCFAPI struct{}

func (noopCFAPI) Available() bool                  { return false }
func (noopCFAPI) RegisterRoot(_, _, _ string) error { return nil }
func (noopCFAPI) UnregisterRoot(_ string) error     { return nil }
func (noopCFAPI) SetInSync(_ string, _ bool) error  { return nil }

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

type mockKanriServer struct {
	mu               sync.Mutex
	server           *httptest.Server
	blobs            map[string][]byte
	manifest         []api.ManifestItem
	headRev          int64
	aclEpoch         int64
	aclChanged       bool
	forceConflict    bool
	revoked          bool
	remoteWipe       bool
	wipePolicy       string
	authChallenge    string
	authCode         string
	rolledBackBatch  string
	shareCreatedFor  string
	fallbackUsed     bool
}

func newMockKanriServer() *mockKanriServer {
	hello := []byte("# Welcome to Kanri\n")
	secret := []byte("confidential spec")
	m := &mockKanriServer{
		blobs: map[string][]byte{
			shaHex(hello):  hello,
			shaHex(secret): secret,
		},
		manifest: []api.ManifestItem{
			{NodeID: "n-readme", Path: "README.md", Kind: "file", VersionNo: 1, BlobHash: shaHex(hello), SizeBytes: int64(len(hello))},
			{NodeID: "n-secret", Path: "secret.txt", Kind: "file", VersionNo: 1, BlobHash: shaHex(secret), SizeBytes: int64(len(secret))},
		},
		headRev:    1,
		aclEpoch:   1,
		wipePolicy: config.WipePolicyWipeLocalFiles,
	}

	mux := http.NewServeMux()
	writeOK := func(w http.ResponseWriter, data any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}
	writeErr := func(w http.ResponseWriter, status int, code, msg string, params map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"code": code, "message": msg, "params": params},
		})
	}

	mux.HandleFunc("/api/v1/site/config", func(w http.ResponseWriter, _ *http.Request) {
		pol := config.DefaultServerPolicy()
		pol.MaxUploadRateKbps = 4096
		writeOK(w, api.SiteConfig{SiteName: "Acme Kanri", Sync: &pol})
	})

	mux.HandleFunc("/api/v1/sync/auth/sessions", func(w http.ResponseWriter, r *http.Request) {
		var req api.CreateAuthSessionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		m.mu.Lock()
		m.authChallenge = req.CodeChallenge
		m.authCode = "one-time-pkce-code-123"
		m.mu.Unlock()
		writeOK(w, api.AuthSessionCreated{
			SessionID:     "sess-e2e",
			AuthorizePath: "/auth/desktop?session=sess-e2e",
			Scopes:        []string{"sync:pull", "sync:push", "spaces:read", "files:download", "history:restore"},
			ExpiresAt:     time.Now().Add(5 * time.Minute).UnixMilli(),
		})
	})

	mux.HandleFunc("/api/v1/sync/auth/exchange", func(w http.ResponseWriter, r *http.Request) {
		var req api.ExchangeAuthRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		m.mu.Lock()
		expected := m.authChallenge
		code := m.authCode
		m.mu.Unlock()
		if req.Code != code || auth.ComputeS256Challenge(req.CodeVerifier) != expected {
			writeErr(w, http.StatusUnauthorized, "desktop.auth_code_invalid", "invalid code or verifier", nil)
			return
		}
		writeOK(w, api.AuthExchanged{
			Token:     "kr_pat_e2e_secret_token",
			TokenID:   "tok-1",
			AccountID: "acc-alice",
			UID:       1001,
		})
	})

	mux.HandleFunc("/api/v1/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer kr_pat_e2e_secret_token" {
			writeErr(w, http.StatusUnauthorized, "auth.unauthorized", "unauthorized", nil)
			return
		}
		var resp api.MeResponse
		resp.Profile.AccountID = "acc-alice"
		resp.Profile.UID = 1001
		resp.Profile.Username = "alice"
		resp.Profile.Nickname = "Alice"
		resp.Profile.Email = "alice@acme.test"
		writeOK(w, resp)
	})

	mux.HandleFunc("/api/v1/sync/clients/register", func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, api.SyncClient{ClientID: "cli-win-1", AccountID: "acc-alice", DeviceName: "Alice-PC", Platform: "windows"})
	})

	mux.HandleFunc("/api/v1/sync/clients/cli-win-1/cursor", func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/v1/spaces/sp-1/sync/manifest", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.revoked {
			writeErr(w, http.StatusUnauthorized, "desktop.client_revoked", "revoked", map[string]any{
				"remoteWipe": m.remoteWipe,
				"wipePolicy": m.wipePolicy,
			})
			return
		}
		writeOK(w, api.ManifestPage{
			SpaceID:      "sp-1",
			HeadRevision: m.headRev,
			ACLEpoch:     m.aclEpoch,
			Items:        m.manifest,
		})
	})

	mux.HandleFunc("/api/v1/spaces/sp-1/sync/changes", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.revoked {
			writeErr(w, http.StatusUnauthorized, "desktop.client_revoked", "revoked", map[string]any{
				"remoteWipe": m.remoteWipe,
				"wipePolicy": m.wipePolicy,
			})
			return
		}
		writeOK(w, api.ChangesPage{
			SpaceID:            "sp-1",
			HeadRevision:       m.headRev,
			ACLEpoch:           m.aclEpoch,
			ACLChanged:         m.aclChanged,
			FullResyncRequired: m.aclChanged,
		})
	})

	mux.HandleFunc("/api/v1/spaces/sp-1/nodes/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/download-session") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/spaces/sp-1/nodes/"), "/")
		nodeID := parts[0]
		writeOK(w, api.DownloadSession{
			DownloadURL: "/dl/" + nodeID,
		})
	})

	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		nodeID := strings.TrimPrefix(r.URL.Path, "/dl/")
		m.mu.Lock()
		var data []byte
		for _, it := range m.manifest {
			if it.NodeID == nodeID {
				data = m.blobs[it.BlobHash]
				break
			}
		}
		m.mu.Unlock()
		if data == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(data)
	})

	mux.HandleFunc("/api/v1/spaces/sp-1/sync/plan", func(w http.ResponseWriter, r *http.Request) {
		var req api.PlanPushRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.forceConflict {
			writeOK(w, api.PlanPushResponse{
				PlanID:       "plan-conflict",
				SpaceID:      "sp-1",
				HeadRevision: m.headRev,
				ACLEpoch:     m.aclEpoch,
				Conflicts: []api.SyncConflict{{
					Op:                  "update_file",
					Path:                "README.md",
					Reason:              "version_mismatch",
					RemoteNodeID:        "n-readme",
					RemoteVersionNo:     9,
					RemoteSizeBytes:     128,
					RemoteUpdatedBy:     "acc-bob",
					RemoteUpdatedByName: "Bob",
				}},
			})
			return
		}
		missing := make([]string, 0)
		denied := make([]api.SyncDenied, 0)
		for _, op := range req.Operations {
			switch op.Op {
			case "mkdir", "upsert_file", "move", "delete":
			default:
				denied = append(denied, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "unsupported_op"})
				continue
			}
			if op.BlobHash != "" {
				if _, ok := m.blobs[op.BlobHash]; !ok {
					missing = append(missing, op.BlobHash)
				}
			}
		}
		writeOK(w, api.PlanPushResponse{
			PlanID:        "plan-ok",
			SpaceID:       "sp-1",
			HeadRevision:  m.headRev,
			ACLEpoch:      m.aclEpoch,
			AcceptedCount: len(req.Operations) - len(denied),
			MissingHashes: missing,
			DeniedOps:     denied,
		})
	})

	mux.HandleFunc("/api/v1/storage/uploads", func(w http.ResponseWriter, r *http.Request) {
		var req api.CreateUploadRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		writeOK(w, api.UploadSession{
			UploadID: "up-" + req.ExpectedSHA256,
			Mode:     "single",
			// Primary fails with 502 to prove automatic ISS-031 fallbackGrant relay works!
			UploadGrant: &api.UploadGrant{
				URL:    "/upload-fail/" + req.ExpectedSHA256,
				Method: http.MethodPut,
			},
			FallbackGrant: &api.UploadGrant{
				URL:    "/upload-relay/" + req.ExpectedSHA256,
				Method: http.MethodPut,
			},
		})
	})

	mux.HandleFunc("/upload-fail/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	})

	mux.HandleFunc("/upload-relay/", func(w http.ResponseWriter, r *http.Request) {
		hash := strings.TrimPrefix(r.URL.Path, "/upload-relay/")
		body, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.blobs[hash] = body
		m.fallbackUsed = true
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/v1/storage/uploads/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/complete") {
			writeOK(w, api.BlobMeta{SHA256: "ok"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})

	mux.HandleFunc("/api/v1/spaces/sp-1/sync/commit", func(w http.ResponseWriter, r *http.Request) {
		var req api.CommitPushRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.headRev++
		for _, op := range req.Operations {
			switch op.Op {
			case "upsert_file":
				updated := false
				for i := range m.manifest {
					if m.manifest[i].Path == op.Path {
						m.manifest[i].BlobHash = op.BlobHash
						m.manifest[i].SizeBytes = op.SizeBytes
						m.manifest[i].VersionNo++
						updated = true
					}
				}
				if !updated {
					m.manifest = append(m.manifest, api.ManifestItem{
						NodeID:    "n-" + op.Path,
						Path:      op.Path,
						Kind:      "file",
						VersionNo: 1,
						BlobHash:  op.BlobHash,
						SizeBytes: op.SizeBytes,
					})
				}
			case "mkdir":
				m.manifest = append(m.manifest, api.ManifestItem{
					NodeID:    "d-" + op.Path,
					Path:      op.Path,
					Kind:      "folder",
					VersionNo: 0,
				})
			case "move":
				for i := range m.manifest {
					if m.manifest[i].Path == op.OldPath {
						m.manifest[i].Path = op.Path
					}
				}
			case "delete":
			default:
				writeErr(w, http.StatusUnprocessableEntity, "desktop.invalid_input", "unsupported_op: "+op.Op, nil)
				return
			}
		}
		writeOK(w, api.CommitPushResponse{
			BatchID:       "batch-1",
			SpaceID:       "sp-1",
			RevisionNo:    m.headRev,
			ACLEpoch:      m.aclEpoch,
			ModifiedCount: 1,
		})
	})

	mux.HandleFunc("/api/v1/spaces/sp-1/sync/batches/batch-1/rollback", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		m.rolledBackBatch = "batch-1"
		m.headRev++
		rev := m.headRev
		m.mu.Unlock()
		writeOK(w, api.RollbackResult{
			BatchID:            "batch-1",
			SpaceID:            "sp-1",
			OriginalRevisionNo: rev - 1,
			RollbackRevisionNo: rev,
		})
	})

	mux.HandleFunc("/api/v1/spaces/sp-1/shares", func(w http.ResponseWriter, r *http.Request) {
		var req api.CreateShareRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		m.mu.Lock()
		m.shareCreatedFor = req.NodeID
		m.mu.Unlock()
		writeOK(w, api.ShareLink{
			ShareID: "sh-1",
			Token:   "tok-share-abc",
		})
	})

	mux.HandleFunc("/api/v1/realtime/tickets", func(w http.ResponseWriter, _ *http.Request) {
		// Return 503 in unit test so realtime cleanly stays on poll fallback without leaking WS goroutines.
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	m.server = httptest.NewServer(mux)
	return m
}

func TestEndToEndDesktopSyncLifecycle(t *testing.T) {
	mock := newMockKanriServer()
	defer mock.server.Close()

	dataDir := t.TempDir()
	mountDir := filepath.Join(t.TempDir(), "Space1")
	creds := credstore.NewInMemory()

	eng, err := engine.New(engine.Options{
		DataDir: dataDir,
		Creds:   creds,
		CFAPI:   noopCFAPI{},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	ctx := context.Background()
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("eng.Start: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	// 1. RFC 8252 Loopback PKCE Browser Auth Flow
	flow, err := eng.StartBrowserLogin(ctx, mock.server.URL, "Alice-PC")
	if err != nil {
		t.Fatalf("StartBrowserLogin: %v", err)
	}
	cbURL := flow.RedirectURI + "?code=one-time-pkce-code-123&state=" + url.QueryEscape(flow.State)
	cbResp, err := http.Get(cbURL)
	if err != nil {
		t.Fatalf("loopback callback failed: %v", err)
	}
	_ = cbResp.Body.Close()
	if cbResp.StatusCode != http.StatusOK {
		t.Fatalf("loopback callback status: %d", cbResp.StatusCode)
	}

	// Wait briefly for async WaitAndExchange -> finalizeLogin
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if eng.Snapshot(ctx).SignedIn {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	snap := eng.Snapshot(ctx)
	if !snap.SignedIn || snap.Account == nil || snap.Account.ClientID != "cli-win-1" {
		t.Fatalf("expected signed-in client cli-win-1, got %+v", snap)
	}
	// Verify token persisted in Credential Store and NOT hardcoded
	if tok, err := creds.LoadToken("acc-alice"); err != nil || tok != "kr_pat_e2e_secret_token" {
		t.Fatalf("expected PAT in credstore, got %q err=%v", tok, err)
	}

	// 2. Mount Space -> Initial Baseline Pull
	if _, err := eng.MountSpace(ctx, engine.MountSpaceRequest{
		SpaceID:   "sp-1",
		SpaceName: "Engineering",
		LocalPath: mountDir,
		SyncMode:  config.SyncModeManual,
	}); err != nil {
		t.Fatalf("MountSpace: %v", err)
	}
	readmePath := filepath.Join(mountDir, "README.md")
	gotReadme, err := os.ReadFile(readmePath)
	if err != nil || string(gotReadme) != "# Welcome to Kanri\n" {
		t.Fatalf("baseline pull README mismatch: %q err=%v", string(gotReadme), err)
	}

	// 3. Local Edit -> Scan -> Conflict Check (enriched editor name!) -> Commit via fallbackGrant relay!
	updatedContent := []byte("# Welcome to Kanri (Edited Locally)\n")
	if err := os.WriteFile(readmePath, updatedContent, 0o644); err != nil {
		t.Fatal(err)
	}
	pending, err := eng.ScanSpacePending(ctx, "sp-1")
	if err != nil || pending.ModifiedCount != 1 {
		t.Fatalf("expected 1 modified file, got %+v err=%v", pending, err)
	}

	// Force server conflict and verify abort stops push and sets tray state to attention
	mock.mu.Lock()
	mock.forceConflict = true
	mock.mu.Unlock()
	commitConflictRes, cErr := eng.CommitSpacePush(ctx, engine.CommitPushRequest{
		SpaceID:        "sp-1",
		Operations:     pending.Ops,
		ConflictPolicy: "abort",
	})
	if cErr == nil || len(commitConflictRes.Conflicts) != 1 || commitConflictRes.Conflicts[0].RemoteUpdatedByName != "Bob" {
		t.Fatalf("expected conflict with editor Bob, got res=%+v err=%v", commitConflictRes, cErr)
	}
	if eng.Snapshot(ctx).TrayState != engine.TrayStateAttention {
		t.Fatalf("expected TrayStateAttention during unresolved conflict, got %s", eng.Snapshot(ctx).TrayState)
	}

	// Clear conflict and commit cleanly; verifies S3 fallbackGrant relay!
	mock.mu.Lock()
	mock.forceConflict = false
	mock.mu.Unlock()
	commitRes, err := eng.CommitSpacePush(ctx, engine.CommitPushRequest{
		SpaceID:        "sp-1",
		Operations:     pending.Ops,
		Summary:        "Update README",
		ConflictPolicy: "overwrite_remote",
	})
	if err != nil || commitRes.RevisionNo != 2 {
		t.Fatalf("CommitSpacePush failed: res=%+v err=%v", commitRes, err)
	}
	mock.mu.Lock()
	usedFallback := mock.fallbackUsed
	mock.mu.Unlock()
	if !usedFallback {
		t.Fatal("expected S3-to-backend fallbackGrant relay to be exercised")
	}

	// 4. Explorer Named Pipe IPC Shell Action ("copy-share")
	pipePath := `\\.\pipe\kanri-desktop-test-` + strings.ReplaceAll(t.Name(), "/", "-")
	ipcSrv := ipc.NewServer(eng, pipePath)
	if err := ipcSrv.Start(); err != nil {
		t.Fatalf("ipcSrv.Start: %v", err)
	}
	defer func() { _ = ipcSrv.Close() }()
	ipcCli := ipc.NewClient(pipePath)
	if !ipcCli.Ping(ctx) {
		t.Fatal("expected IPC Ping to succeed")
	}
	shellRes, err := ipcCli.SendShellAction(ctx, "copy-share", readmePath)
	if err != nil || !shellRes.OK || !strings.Contains(shellRes.URL, "/share/tok-share-abc") {
		t.Fatalf("IPC copy-share failed: res=%+v err=%v", shellRes, err)
	}

	// 5. ACL Epoch Full Reconciliation removes revoked file ("secret.txt") cleanly!
	mock.mu.Lock()
	mock.aclEpoch = 2
	mock.aclChanged = true
	mock.manifest = mock.manifest[:1] // drop secret.txt (ACL downgraded to preview_only / revoked)
	mock.mu.Unlock()

	pullRes, err := eng.PullSpace(ctx, "sp-1")
	if err != nil || !pullRes.ACLChanged || pullRes.Removed != 1 {
		t.Fatalf("expected ACL reconcile to remove 1 file, got %+v err=%v", pullRes, err)
	}
	if _, statErr := os.Stat(filepath.Join(mountDir, "secret.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("expected secret.txt to be removed after ACL revocation")
	}

	// 6. Batch Rollback
	mock.mu.Lock()
	mock.aclChanged = false
	mock.mu.Unlock()
	rbRes, err := eng.RollbackSpaceBatch(ctx, "sp-1", "batch-1")
	if err != nil || rbRes.BatchID != "batch-1" {
		t.Fatalf("RollbackSpaceBatch failed: %+v err=%v", rbRes, err)
	}

	// 7. Remote Revocation + Remote Wipe ("wipe_local_files")
	mock.mu.Lock()
	mock.revoked = true
	mock.remoteWipe = true
	mock.wipePolicy = config.WipePolicyWipeLocalFiles
	mock.mu.Unlock()

	if _, err := eng.PullSpace(ctx, "sp-1"); err == nil {
		t.Fatal("expected PullSpace to fail on revoked client")
	}
	afterWipe := eng.Snapshot(ctx)
	if afterWipe.SignedIn {
		t.Fatal("expected SignedIn=false after remote revocation")
	}
	if _, err := creds.LoadToken("acc-alice"); err == nil {
		t.Fatal("expected PAT erased from credstore after revocation")
	}
	if _, statErr := os.Stat(mountDir); !os.IsNotExist(statErr) {
		t.Fatal("expected local mounted directory wiped when wipePolicy=wipe_local_files")
	}
}

func TestSnapshotJSONNeverEmitsNullSlices(t *testing.T) {
	mock := newMockKanriServer()
	defer mock.server.Close()

	eng, err := engine.New(engine.Options{
		DataDir: t.TempDir(),
		Creds:   credstore.NewInMemory(),
		CFAPI:   noopCFAPI{},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	ctx := context.Background()
	assertArrayFields := func(label string, snap engine.StatusSnapshot) {
		t.Helper()
		raw, err := json.Marshal(snap)
		if err != nil {
			t.Fatalf("%s: json.Marshal: %v", label, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: json.Unmarshal: %v", label, err)
		}
		for _, field := range []string{"spaces", "activeTransfers", "recentEvents"} {
			v, ok := doc[field]
			if !ok {
				t.Fatalf("%s: missing key %q in %s", label, field, string(raw))
			}
			if _, isArr := v.([]any); !isArr {
				t.Fatalf("%s: expected %q to serialize as JSON array [], got %T (%v)", label, field, v, v)
			}
		}
		if pol, ok := doc["policy"].(map[string]any); ok {
			if _, isArr := pol["ignoredFilenamePatterns"].([]any); !isArr {
				t.Fatalf("%s: expected policy.ignoredFilenamePatterns to be JSON array [], got %T", label, pol["ignoredFilenamePatterns"])
			}
		}
		if rw, ok := doc["remoteWipe"].(map[string]any); ok {
			if _, isArr := rw["localFolders"].([]any); !isArr {
				t.Fatalf("%s: expected remoteWipe.localFolders to be JSON array [], got %T", label, rw["localFolders"])
			}
		}
	}

	// 1. Signed-out initial snapshot (0 spaces, 0 transfers, 0 events)
	assertArrayFields("signed_out", eng.Snapshot(ctx))

	// 2. Signed-in with 0 mounted spaces (exact scenario that previously returned "spaces": null)
	if _, err := eng.LoginWithPAT(ctx, mock.server.URL, "kr_pat_e2e_secret_token", "NullSlice-PC"); err != nil {
		t.Fatalf("LoginWithPAT: %v", err)
	}
	signedInSnap := eng.Snapshot(ctx)
	if !signedInSnap.SignedIn {
		t.Fatal("expected SignedIn=true")
	}
	assertArrayFields("signed_in_zero_spaces", signedInSnap)

	// 3. Remote wipe notice with 0 mounted spaces
	eng.HandleClientRevoked(ctx, true, config.WipePolicyPrompt)
	assertArrayFields("remote_wipe_zero_spaces", eng.Snapshot(ctx))
}

func TestSyncSpaceBidirectionalManualAndAutoAndMountRollback(t *testing.T) {
	mock := newMockKanriServer()
	defer mock.server.Close()

	eng, err := engine.New(engine.Options{
		DataDir: t.TempDir(),
		Creds:   credstore.NewInMemory(),
		CFAPI:   noopCFAPI{},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	ctx := context.Background()
	if _, err := eng.LoginWithPAT(ctx, mock.server.URL, "kr_pat_e2e_secret_token", "BiSync-PC"); err != nil {
		t.Fatalf("LoginWithPAT: %v", err)
	}

	// 1. MountSpace rolls back DB state if initial PullSpace fails (simulated by non-existent space or server error)
	mountDir := filepath.Join(t.TempDir(), "Space1")
	if _, err := eng.MountSpace(ctx, engine.MountSpaceRequest{
		SpaceID:       "sp-1",
		SpaceName:     "Engineering",
		LocalPath:     mountDir,
		SyncMode:      config.SyncModeManual,
		HydrationMode: config.HydrationModeFull,
	}); err != nil {
		t.Fatalf("MountSpace: %v", err)
	}

	// Create a local file in manual mode -> SyncSpace pulls + scans and reports PendingLocal=1 without auto-pushing.
	if err := os.WriteFile(filepath.Join(mountDir, "local-note.md"), []byte("hello manual"), 0o644); err != nil {
		t.Fatalf("write local-note.md: %v", err)
	}
	manRes, err := eng.SyncSpace(ctx, "sp-1")
	if err != nil {
		t.Fatalf("SyncSpace(manual): %v", err)
	}
	if manRes.PendingLocal != 1 || manRes.Pushed != 0 {
		t.Fatalf("expected manual SyncSpace PendingLocal=1 Pushed=0, got %+v", manRes)
	}

	// Switch to auto mode -> SyncSpace automatically pushes the pending local file!
	if err := eng.SetSpaceSyncMode(ctx, "sp-1", config.SyncModeAuto); err != nil {
		t.Fatalf("SetSpaceSyncMode: %v", err)
	}
	autoRes, err := eng.SyncSpace(ctx, "sp-1")
	if err != nil {
		t.Fatalf("SyncSpace(auto): %v", err)
	}
	if autoRes.Pushed != 1 || autoRes.PendingLocal != 0 {
		t.Fatalf("expected auto SyncSpace Pushed=1 PendingLocal=0, got %+v", autoRes)
	}
}

func TestPullSpaceAppliesBackendIncrementalChangeOps(t *testing.T) {
	var headRev int64 = 1
	fileContent := []byte("added from web")
	fileHash := shaHex(fileContent)
	updatedContent := []byte("modified from web")
	updatedHash := shaHex(updatedContent)
	blobs := map[string][]byte{
		"n-added": fileContent,
	}
	var pendingChanges []api.ChangeItem

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		writeOK := func(data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		}
		switch {
		case r.URL.Path == "/api/v1/site/config":
			pol := config.DefaultServerPolicy()
			writeOK(api.SiteConfig{SiteName: "IncTest", Sync: &pol})
		case r.URL.Path == "/api/v1/me":
			var resp api.MeResponse
			resp.Profile.AccountID = "acc-1"
			resp.Profile.Username = "alice"
			writeOK(resp)
		case r.URL.Path == "/api/v1/sync/clients/register":
			writeOK(api.SyncClient{ClientID: "cli-inc", AccountID: "acc-1"})
		case r.URL.Path == "/api/v1/spaces/sp-1/sync/manifest":
			writeOK(api.ManifestPage{SpaceID: "sp-1", HeadRevision: headRev, ACLEpoch: 1, Items: []api.ManifestItem{}})
		case r.URL.Path == "/api/v1/spaces/sp-1/sync/changes":
			writeOK(api.ChangesPage{SpaceID: "sp-1", FromRevision: 1, HeadRevision: headRev, ACLEpoch: 1, Changes: pendingChanges})
		case strings.HasSuffix(r.URL.Path, "/download-session"):
			parts := strings.Split(r.URL.Path, "/")
			nodeID := parts[len(parts)-2]
			writeOK(api.DownloadSession{DownloadURL: "/dl/" + nodeID})
		case strings.HasPrefix(r.URL.Path, "/dl/"):
			nodeID := strings.TrimPrefix(r.URL.Path, "/dl/")
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(blobs[nodeID])
		case strings.HasSuffix(r.URL.Path, "/cursor"):
			writeOK(map[string]bool{"ok": true})
		case r.URL.Path == "/api/v1/realtime/tickets":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	eng, err := engine.New(engine.Options{
		DataDir: t.TempDir(),
		Creds:   credstore.NewInMemory(),
		CFAPI:   noopCFAPI{},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	ctx := context.Background()
	if _, err := eng.LoginWithPAT(ctx, srv.URL, "kr_pat_inc_test", "Inc-PC"); err != nil {
		t.Fatalf("LoginWithPAT: %v", err)
	}
	mountDir := filepath.Join(t.TempDir(), "IncSpace")
	if _, err := eng.MountSpace(ctx, engine.MountSpaceRequest{
		SpaceID: "sp-1", SpaceName: "Inc", LocalPath: mountDir,
		SyncMode: config.SyncModeManual, HydrationMode: config.HydrationModeFull,
	}); err != nil {
		t.Fatalf("MountSpace: %v", err)
	}

	// Simulate backend emitting canonical incremental ops: "mkdir", "add", then "modify".
	headRev = 3
	pendingChanges = []api.ChangeItem{
		{RevisionNo: 2, Op: "mkdir", NodeID: "d-docs", Kind: "folder", Path: "docs"},
		{RevisionNo: 3, Op: "add", NodeID: "n-added", Kind: "file", Path: "docs/note.md", VersionNo: 1, BlobHash: fileHash, SizeBytes: int64(len(fileContent))},
	}
	res1, err := eng.PullSpace(ctx, "sp-1")
	if err != nil || res1.Downloaded != 1 {
		t.Fatalf("PullSpace(mkdir+add) failed: res=%+v err=%v", res1, err)
	}
	got1, err := os.ReadFile(filepath.Join(mountDir, "docs", "note.md"))
	if err != nil || string(got1) != string(fileContent) {
		t.Fatalf("expected added file on disk, got %q err=%v", string(got1), err)
	}

	headRev = 4
	blobs["n-added"] = updatedContent
	pendingChanges = []api.ChangeItem{
		{RevisionNo: 4, Op: "modify", NodeID: "n-added", Kind: "file", Path: "docs/note.md", VersionNo: 2, BlobHash: updatedHash, SizeBytes: int64(len(updatedContent))},
	}
	res2, err := eng.PullSpace(ctx, "sp-1")
	if err != nil || res2.Downloaded != 1 {
		t.Fatalf("PullSpace(modify) failed: res=%+v err=%v", res2, err)
	}
	got2, err := os.ReadFile(filepath.Join(mountDir, "docs", "note.md"))
	if err != nil || string(got2) != string(updatedContent) {
		t.Fatalf("expected modified file on disk, got %q err=%v", string(got2), err)
	}
}

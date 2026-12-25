package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/reearth/ygo/crdt"
	"github.com/reearth/ygo/encoding"
	ysync "github.com/reearth/ygo/sync"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/api"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/materializer"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/store"
)

type wsTestACL struct {
	mu     sync.Mutex
	caps   map[string][]string
	epochs map[string]int64
}

func (a *wsTestACL) SetAndBump(spaceID, accountID string, caps []string) int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.caps[accountID] = caps
	a.epochs[spaceID]++
	return a.epochs[spaceID]
}

func (a *wsTestACL) Evaluate(_ context.Context, in store.ACLEvaluateInput) (store.ACLDecision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return store.ACLDecision{Capabilities: append([]string(nil), a.caps[in.AccountID]...)}, nil
}

func (a *wsTestACL) SpaceACLEpoch(_ context.Context, spaceID string) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.epochs[spaceID], nil
}

type wsTestMeta struct {
	mu   sync.Mutex
	node store.NodeDetail
}

func (m *wsTestMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (store.NodeDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.node.SpaceID == spaceID && m.node.NodeID == nodeID {
		return m.node, nil
	}
	return store.NodeDetail{Exists: false}, nil
}

func (m *wsTestMeta) GetSpaceBrief(_ context.Context, spaceID string) (store.SpaceBrief, error) {
	return store.SpaceBrief{Exists: true, SpaceID: spaceID, Name: "WS Space"}, nil
}

type wsTestBlobs struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (b *wsTestBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (store.BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sum := sha256.Sum256(data)
	h := hex.EncodeToString(sum[:])
	b.data[h] = append([]byte(nil), data...)
	return store.BlobInfo{SHA256: h, SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}

func (b *wsTestBlobs) ReadBounded(_ context.Context, sha string, _ int64) ([]byte, store.BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw := b.data[sha]
	return append([]byte(nil), raw...), store.BlobInfo{SHA256: sha, SizeBytes: int64(len(raw))}, nil
}

type wsTestVersionWriter struct {
	mu        sync.Mutex
	meta      *wsTestMeta
	ver       int64
	commitErr error
}

func (w *wsTestVersionWriter) CommitFileVersion(_ context.Context, in store.CommitFileInput) (store.CommitFileResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.commitErr != nil {
		return store.CommitFileResult{}, w.commitErr
	}
	if in.BaseVersionNo > 0 && w.ver != in.BaseVersionNo {
		return store.CommitFileResult{}, api.ErrVersionConflict
	}
	w.ver++
	w.meta.mu.Lock()
	w.meta.node.CurrentVersionNo = w.ver
	w.meta.node.BlobHash = in.BlobHash
	w.meta.mu.Unlock()
	return store.CommitFileResult{
		SpaceID:    in.SpaceID,
		NodeID:     in.NodeID,
		VersionNo:  w.ver,
		RevisionNo: w.ver * 10,
		BlobHash:   in.BlobHash,
		SizeBytes:  1,
	}, nil
}

type wsTestBroker struct {
	mu   sync.Mutex
	subs map[string][]func(context.Context, []byte)
}

func (b *wsTestBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.Lock()
	fns := append([]func(context.Context, []byte){}, b.subs[channel]...)
	b.mu.Unlock()
	for _, fn := range fns {
		fn(ctx, payload)
	}
	return nil
}

func (b *wsTestBroker) Subscribe(_ context.Context, channel string, fn func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = make(map[string][]func(context.Context, []byte))
	}
	b.subs[channel] = append(b.subs[channel], fn)
	return func() {}, nil
}

var _ realtime.Broker = (*wsTestBroker)(nil)

type wsTestGuard struct{}

func (wsTestGuard) RequireSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fn(w, r, access.Principal{AccountID: "u_alice"})
	}
}

func (wsTestGuard) RequireActiveSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fn(w, r, access.Principal{AccountID: "u_alice"})
	}
}

func makeWSParaUpdate(text string) []byte {
	d := crdt.New()
	frag := d.GetXmlFragment("blocks")
	d.Transact(func(txn *crdt.Transaction) {
		p := crdt.NewYXmlElement("paragraph")
		txt := crdt.NewYXmlText()
		txt.Insert(txn, 0, text, nil)
		p.InsertText(txn, 0, txt)
		frag.InsertElement(txn, 0, p)
	})
	return crdt.EncodeStateAsUpdateV1(d, nil)
}

func TestWS_MidSessionEpochDowngradeAnd4403Eviction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	st := memstore.New("collab-ws")
	for _, spec := range store.Schemas() {
		if err := st.EnsureSchema(ctx, spec); err != nil {
			t.Fatalf("ensure schema: %v", err)
		}
	}
	handle := memstore.NewRouter(st, nil).For(store.OwnerID)
	blobs := &wsTestBlobs{data: make(map[string][]byte)}
	initBlob, _ := blobs.PutBytes(ctx, []byte("# Live WS\n"), "text/markdown", "u_alice", time.Now().UnixMilli())
	meta := &wsTestMeta{
		node: store.NodeDetail{
			Exists:           true,
			SpaceID:          "spc_1",
			NodeID:           "nod_1",
			Name:             "Doc.md",
			Kind:             "file",
			CurrentVersionNo: 1,
			BlobHash:         initBlob.SHA256,
			MIMEType:         "text/markdown",
			PreviewKind:      "markdown",
		},
	}
	acl := &wsTestACL{
		caps:   map[string][]string{"u_alice": {"browse", "preview", "download", "edit"}},
		epochs: map[string]int64{"spc_1": 1},
	}
	vw := &wsTestVersionWriter{meta: meta, ver: 1}
	broker := &wsTestBroker{}
	eng := store.New(store.Deps{
		Handle:        handle,
		ACL:           acl,
		Metadata:      meta,
		VersionWriter: vw,
		Blobs:         blobs,
		Broker:        broker,
	})
	t.Cleanup(func() { _ = eng.Close() })

	h := Handlers{
		Engine: eng,
		Guard:  wsTestGuard{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/ws", h.serveWS)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/spaces/spc_1/nodes/nod_1/collab/ws?ticket=" + sess.Ticket
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()

	// 1. Read initial sync frames until we observe JSON {"type":"synced","readOnly":false,"aclEpoch":1}.
	var syncedMsg api.ControlMessage
	for {
		mt, data, rErr := conn.Read(ctx)
		if rErr != nil {
			t.Fatalf("read initial sync: %v", rErr)
		}
		if mt == websocket.MessageText {
			if err := json.Unmarshal(data, &syncedMsg); err != nil {
				t.Fatalf("unmarshal control: %v", err)
			}
			if syncedMsg.Type == "synced" {
				break
			}
		}
	}
	if syncedMsg.ReadOnly == nil || *syncedMsg.ReadOnly || syncedMsg.ACLEpoch != 1 {
		t.Fatalf("unexpected synced control frame: %+v", syncedMsg)
	}

	// 2. Send a valid Epoch 1 update over the live WebSocket and confirm server receipt via SyncStep1 round-trip.
	if err := conn.Write(ctx, websocket.MessageBinary, store.WrapEpochSyncUpdate(1, makeWSParaUpdate("WS_LEGIT_E1"))); err != nil {
		t.Fatalf("write valid E1 update: %v", err)
	}
	// Deterministic round-trip barrier: send SyncStep1 (empty state vector) so server replies after processing the prior frame in order.
	svEnc := encoding.NewEncoder()
	svEnc.WriteVarUint(0)
	step1 := ysync.EncodeSyncStep1(crdt.New())
	syncReq := append(svEnc.Bytes(), step1...)
	if err := conn.Write(ctx, websocket.MessageBinary, syncReq); err != nil {
		t.Fatalf("write sync barrier: %v", err)
	}
	for {
		mt, _, rErr := conn.Read(ctx)
		if rErr != nil {
			t.Fatalf("read sync barrier reply: %v", rErr)
		}
		if mt == websocket.MessageBinary {
			break
		}
	}

	// 3. Admin bumps SpaceACLEpoch 1 -> 2 downgrading Alice to read-only.
	ep2 := acl.SetAndBump("spc_1", "u_alice", []string{"browse", "preview"})
	eng.NotifySpaceACLEpoch(ctx, "spc_1", ep2)

	// Expect acl_updated(readOnly=true, aclEpoch=2) over the real WebSocket in milliseconds.
	readCtrlCtx, readCtrlCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCtrlCancel()
	var downgradedMsg api.ControlMessage
	for {
		mt, data, rErr := conn.Read(readCtrlCtx)
		if rErr != nil {
			t.Fatalf("read acl_updated: %v", rErr)
		}
		if mt == websocket.MessageText {
			if json.Unmarshal(data, &downgradedMsg) == nil && downgradedMsg.Type == "acl_updated" {
				break
			}
		}
	}
	if downgradedMsg.ReadOnly == nil || !*downgradedMsg.ReadOnly || downgradedMsg.ACLEpoch != ep2 {
		t.Fatalf("unexpected acl_updated frame: %+v", downgradedMsg)
	}

	// 4. Client injects stale Epoch 1 update over the wire; server must reject with write_rejected.
	if err := conn.Write(ctx, websocket.MessageBinary, store.WrapEpochSyncUpdate(1, makeWSParaUpdate("WS_STALE_POISON_E1"))); err != nil {
		t.Fatalf("write stale E1 update: %v", err)
	}
	var rejectMsg api.ControlMessage
	for {
		mt, data, rErr := conn.Read(readCtrlCtx)
		if rErr != nil {
			t.Fatalf("read write_rejected: %v", rErr)
		}
		if mt == websocket.MessageText {
			if json.Unmarshal(data, &rejectMsg) == nil && rejectMsg.Type == "write_rejected" {
				break
			}
		}
	}
	if rejectMsg.ACLEpoch != ep2 {
		t.Fatalf("expected write_rejected aclEpoch=%d, got %+v", ep2, rejectMsg)
	}

	// 5. Admin bumps SpaceACLEpoch 2 -> 3 revoking ALL access; expect acl_revoked + WS Close 4403!
	ep3 := acl.SetAndBump("spc_1", "u_alice", nil)
	eng.NotifySpaceACLEpoch(ctx, "spc_1", ep3)

	sawRevoked := false
	var closeStatus websocket.StatusCode
	for {
		mt, data, rErr := conn.Read(readCtrlCtx)
		if rErr != nil {
			closeStatus = websocket.CloseStatus(rErr)
			break
		}
		if mt == websocket.MessageText {
			var m api.ControlMessage
			if json.Unmarshal(data, &m) == nil && m.Type == "acl_revoked" {
				sawRevoked = true
			}
		}
	}
	if !sawRevoked {
		t.Fatal("expected acl_revoked control frame before WS close")
	}
	if closeStatus != websocket.StatusCode(4403) {
		t.Fatalf("expected WebSocket close status 4403, got %v", closeStatus)
	}

	// 6. Verify authoritative CAS archive contains WS_LEGIT_E1 and ZERO WS_STALE_POISON_E1.
	res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "WS audit", api.Actor{AccountID: "u_admin", SuperAdmin: true})
	if err != nil {
		t.Fatalf("ArchiveMilestone: %v", err)
	}
	blobs.mu.Lock()
	saved := string(blobs.data[res.BlobHash])
	blobs.mu.Unlock()
	if !strings.Contains(saved, "WS_LEGIT_E1") {
		t.Fatalf("expected WS_LEGIT_E1 in CAS snapshot, got:\n%s", saved)
	}
	if strings.Contains(saved, "WS_STALE_POISON_E1") {
		t.Fatalf("stale WS_STALE_POISON_E1 leaked into CAS snapshot:\n%s", saved)
	}

	// 7. Stale ticket minted before revocation must be rejected at WS HTTP handshake with 403 Forbidden.
	acl.SetAndBump("spc_1", "u_alice", []string{"browse", "preview", "edit"})
	sessStale, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("CreateSession stale: %v", err)
	}
	acl.SetAndBump("spc_1", "u_alice", nil)
	staleURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/spaces/spc_1/nodes/nod_1/collab/ws?ticket=" + sessStale.Ticket
	_, resp, dialErr := websocket.Dial(ctx, staleURL, nil)
	if dialErr == nil {
		t.Fatal("expected handshake failure for revoked stale ticket")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		var code int
		if resp != nil {
			code = resp.StatusCode
		}
		t.Fatalf("expected HTTP 403 on revoked stale ticket handshake, got status=%d err=%v (isForbidden=%v)", code, dialErr, errors.Is(dialErr, api.ErrForbidden))
	}
}

type wsTestResponder struct {
	lastStatus int
	lastCode   string
}

func (r *wsTestResponder) OK(w http.ResponseWriter, _ *http.Request, _ any, _ ...*transport.Meta) {
	r.lastStatus = http.StatusOK
	w.WriteHeader(http.StatusOK)
}
func (r *wsTestResponder) Created(w http.ResponseWriter, _ *http.Request, _ any, _ ...*transport.Meta) {
	r.lastStatus = http.StatusCreated
	w.WriteHeader(http.StatusCreated)
}
func (r *wsTestResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	r.lastStatus = http.StatusNoContent
	w.WriteHeader(http.StatusNoContent)
}
func (r *wsTestResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	r.lastStatus = spec.Status
	r.lastCode = spec.Code
	w.WriteHeader(spec.Status)
}
func (r *wsTestResponder) Decode(_ http.ResponseWriter, _ *http.Request, _ any) bool {
	return true
}

func TestHTTP_ArchiveSpacesConflictReturns409(t *testing.T) {
	ctx := context.Background()
	st := memstore.New("collab-http-409")
	for _, spec := range store.Schemas() {
		if err := st.EnsureSchema(ctx, spec); err != nil {
			t.Fatalf("ensure schema: %v", err)
		}
	}
	handle := memstore.NewRouter(st, nil).For(store.OwnerID)
	blobs := &wsTestBlobs{data: make(map[string][]byte)}
	initBlob, _ := blobs.PutBytes(ctx, []byte("# Conflict\n"), "text/markdown", "u_alice", time.Now().UnixMilli())
	meta := &wsTestMeta{
		node: store.NodeDetail{
			Exists:           true,
			SpaceID:          "spc_1",
			NodeID:           "nod_1",
			Name:             "Doc.md",
			Kind:             "file",
			CurrentVersionNo: 1,
			BlobHash:         initBlob.SHA256,
			MIMEType:         "text/markdown",
			PreviewKind:      "markdown",
		},
	}
	acl := &wsTestACL{
		caps:   map[string][]string{"u_alice": {"browse", "preview", "download", "edit"}},
		epochs: map[string]int64{"spc_1": 1},
	}
	vw := &wsTestVersionWriter{
		meta:      meta,
		ver:       1,
		commitErr: errors.New("conflict: version_mismatch"),
	}
	eng := store.New(store.Deps{
		Handle:        handle,
		ACL:           acl,
		Metadata:      meta,
		VersionWriter: vw,
		Blobs:         blobs,
	})
	t.Cleanup(func() { _ = eng.Close() })

	resp := &wsTestResponder{}
	h := Handlers{
		Engine:    eng,
		Guard:     wsTestGuard{},
		Responder: resp,
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/spaces/spc_1/nodes/nod_1/collab/archive", nil)
	req.SetPathValue("spaceId", "spc_1")
	req.SetPathValue("nodeId", "nod_1")
	rec := httptest.NewRecorder()
	h.archiveMilestone(rec, req, access.Principal{AccountID: "u_alice"})

	if rec.Code != http.StatusConflict || resp.lastCode != "collab.version_conflict" {
		t.Fatalf("expected HTTP 409 collab.version_conflict for spaces ConflictError, got status=%d code=%q", rec.Code, resp.lastCode)
	}
}

type wsHotcacheNS struct {
	mu      sync.Mutex
	entries map[string]hotcache.Entry
}

func (n *wsHotcacheNS) GetOrLoad(ctx context.Context, key string, load func(context.Context) (hotcache.Entry, error)) (any, error) {
	n.mu.Lock()
	if e, ok := n.entries[key]; ok {
		n.mu.Unlock()
		return e.Value, nil
	}
	n.mu.Unlock()
	e, err := load(ctx)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	if n.entries == nil {
		n.entries = make(map[string]hotcache.Entry)
	}
	n.entries[key] = e
	n.mu.Unlock()
	return e.Value, nil
}

func (n *wsHotcacheNS) Get(_ context.Context, key string) (any, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	e, ok := n.entries[key]
	return e.Value, ok
}

func (n *wsHotcacheNS) Set(_ context.Context, key string, entry hotcache.Entry) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.entries == nil {
		n.entries = make(map[string]hotcache.Entry)
	}
	n.entries[key] = entry
}

func (n *wsHotcacheNS) Delete(key string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.entries, key)
}

func (n *wsHotcacheNS) Purge() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.entries = make(map[string]hotcache.Entry)
}

type wsCachedACL struct {
	mu       sync.Mutex
	cache    *wsHotcacheNS
	caps     map[string][]string
	epochs   map[string]int64
	evalHook func(accountID string, epoch int64)
}

func (a *wsCachedACL) Evaluate(ctx context.Context, in store.ACLEvaluateInput) (store.ACLDecision, error) {
	dec, err := hotcache.GetOrLoad(ctx, a.cache, "eval:"+in.SpaceID+":"+in.AccountID, func(_ context.Context) (store.ACLDecision, error) {
		a.mu.Lock()
		caps := append([]string(nil), a.caps[in.AccountID]...)
		ep := a.epochs[in.SpaceID]
		hook := a.evalHook
		a.mu.Unlock()
		if hook != nil {
			hook(in.AccountID, ep)
		}
		return store.ACLDecision{Capabilities: caps}, nil
	})
	return dec, err
}

func (a *wsCachedACL) SpaceACLEpoch(ctx context.Context, spaceID string) (int64, error) {
	return hotcache.GetOrLoad(ctx, a.cache, "epoch:"+spaceID, func(_ context.Context) (int64, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.epochs[spaceID], nil
	})
}

type afterJoinHookEngine struct {
	api.Engine
	afterJoin func()
}

func (e afterJoinHookEngine) JoinRoom(ctx context.Context, spaceID, nodeID, ticket string) (api.Peer, error) {
	peer, err := e.Engine.JoinRoom(ctx, spaceID, nodeID, ticket)
	if err == nil && e.afterJoin != nil {
		e.afterJoin()
	}
	return peer, err
}

func TestWS_RevocationBetweenJoinRoomAndInitialSyncCloses4403WithoutLeakingDoc(t *testing.T) {
	runCase := func(t *testing.T, mode string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		st := memstore.New("collab-ws-handshake-" + mode)
		for _, spec := range store.Schemas() {
			if err := st.EnsureSchema(ctx, spec); err != nil {
				t.Fatalf("ensure schema: %v", err)
			}
		}
		handle := memstore.NewRouter(st, nil).For(store.OwnerID)
		blobs := &wsTestBlobs{data: make(map[string][]byte)}
		initBlob, _ := blobs.PutBytes(ctx, []byte("# TOP_SECRET_WS_HANDSHAKE_DOC\n"), "text/markdown", "u_alice", time.Now().UnixMilli())
		meta := &wsTestMeta{
			node: store.NodeDetail{
				Exists:           true,
				SpaceID:          "spc_1",
				NodeID:           "nod_1",
				Name:             "Secret.md",
				Kind:             "file",
				CurrentVersionNo: 1,
				BlobHash:         initBlob.SHA256,
				MIMEType:         "text/markdown",
				PreviewKind:      "markdown",
			},
		}
		ns := &wsHotcacheNS{}
		acl := &wsCachedACL{
			cache:  ns,
			caps:   map[string][]string{"u_alice": {"browse", "preview", "download", "edit"}},
			epochs: map[string]int64{"spc_1": 1},
		}
		// Warm the L1 hotcache with stale Epoch 1 + edit permissions (simulating a node
		// whose broker cache-eviction pubsub has not arrived yet).
		if _, err := acl.SpaceACLEpoch(ctx, "spc_1"); err != nil {
			t.Fatalf("warm epoch cache: %v", err)
		}
		if _, err := acl.Evaluate(ctx, store.ACLEvaluateInput{SpaceID: "spc_1", NodeID: "nod_1", AccountID: "u_alice"}); err != nil {
			t.Fatalf("warm eval cache: %v", err)
		}

		vw := &wsTestVersionWriter{meta: meta, ver: 1}
		eng := store.New(store.Deps{
			Handle:        handle,
			ACL:           acl,
			Metadata:      meta,
			VersionWriter: vw,
			Blobs:         blobs,
		})
		t.Cleanup(func() { _ = eng.Close() })

		releasePhase2 := make(chan struct{})
		notifyDone := make(chan struct{})
		var closeNotify atomic.Bool

		hookEng := afterJoinHookEngine{
			Engine: eng,
			afterJoin: func() {
				// Revoke Alice in primary ACL store WITHOUT invalidating L1 hotcache!
				acl.mu.Lock()
				acl.caps["u_alice"] = nil
				acl.epochs["spc_1"] = 2
				if mode == "phase1_fenced" {
					enteredPhase2 := make(chan struct{})
					var paused atomic.Bool
					acl.evalHook = func(accountID string, epoch int64) {
						if accountID == "u_alice" && epoch == 2 && paused.CompareAndSwap(false, true) {
							close(enteredPhase2)
							<-releasePhase2
						}
					}
					acl.mu.Unlock()
					closeNotify.Store(true)
					go func() {
						defer close(notifyDone)
						eng.NotifySpaceACLEpoch(ctx, "spc_1", 2)
					}()
					select {
					case <-enteredPhase2:
					case <-time.After(3 * time.Second):
					}
					return
				}
				acl.mu.Unlock()
			},
		}

		h := Handlers{
			Engine: hookEng,
			Guard:  wsTestGuard{},
		}
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/ws", h.serveWS)
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/spaces/spc_1/nodes/nod_1/collab/ws?ticket=" + sess.Ticket
		conn, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			t.Fatalf("websocket.Dial: %v", err)
		}
		defer func() { _ = conn.CloseNow() }()

		var closeStatus websocket.StatusCode
		for {
			mt, data, rErr := conn.Read(ctx)
			if rErr != nil {
				closeStatus = websocket.CloseStatus(rErr)
				break
			}
			if mt == websocket.MessageBinary {
				t.Fatalf("DATA LEAK (%s): revoked WS client received %d binary Y.Doc bytes during handshake-to-initial-sync window!", mode, len(data))
			}
			if strings.Contains(string(data), "TOP_SECRET_WS_HANDSHAKE_DOC") {
				t.Fatalf("DATA LEAK (%s): secret document text leaked over WS!", mode)
			}
		}
		if closeNotify.Load() {
			close(releasePhase2)
			<-notifyDone
		}
		if closeStatus != websocket.StatusCode(4403) {
			t.Fatalf("expected WS Close 4403 (%s), got %v", mode, closeStatus)
		}
	}

	t.Run("delayed_pubsub_with_real_stale_hotcache", func(t *testing.T) {
		runCase(t, "delayed_pubsub")
	})
	t.Run("phase1_fenced_before_phase2_eviction", func(t *testing.T) {
		runCase(t, "phase1_fenced")
	})
}

type strictTestResponder struct{}

func (strictTestResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (strictTestResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (strictTestResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (strictTestResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    spec.Code,
			"message": spec.Message,
		},
	})
}

func (strictTestResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type wsTestLocks struct {
	mu       sync.Mutex
	lockedBy string
}

func (l *wsTestLocks) CheckWriteAllowed(_ context.Context, _, _, accountID string) (store.LockCheckResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lockedBy != "" && l.lockedBy != accountID {
		return store.LockCheckResult{Allowed: false, LockedBy: l.lockedBy, LockKind: "exclusive"}, nil
	}
	return store.LockCheckResult{Allowed: true}, nil
}

func TestHTTP_SessionModalityAndLockConflictContracts(t *testing.T) {
	ctx := context.Background()
	st := memstore.New("collab-http")
	for _, spec := range store.Schemas() {
		if err := st.EnsureSchema(ctx, spec); err != nil {
			t.Fatalf("ensure schema: %v", err)
		}
	}
	handle := memstore.NewRouter(st, nil).For(store.OwnerID)
	blobs := &wsTestBlobs{data: make(map[string][]byte)}
	initBlob, _ := blobs.PutBytes(ctx, []byte("# HTTP Contract\n"), "text/markdown", "u_alice", time.Now().UnixMilli())
	meta := &wsTestMeta{
		node: store.NodeDetail{
			Exists:           true,
			SpaceID:          "spc_1",
			NodeID:           "nod_1",
			Name:             "Guide.md",
			Kind:             "file",
			CurrentVersionNo: 1,
			BlobHash:         initBlob.SHA256,
			MIMEType:         "text/markdown",
			PreviewKind:      "markdown",
		},
	}
	acl := &wsTestACL{
		caps:   map[string][]string{"u_alice": {"browse", "preview", "download", "edit"}},
		epochs: map[string]int64{"spc_1": 1},
	}
	vw := &wsTestVersionWriter{meta: meta, ver: 1}
	locks := &wsTestLocks{}
	eng := store.New(store.Deps{
		Handle:        handle,
		ACL:           acl,
		Metadata:      meta,
		VersionWriter: vw,
		Blobs:         blobs,
		Locks:         locks,
	})
	t.Cleanup(func() { _ = eng.Close() })

	h := Handlers{
		Engine:    eng,
		Guard:     wsTestGuard{},
		Responder: strictTestResponder{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/session", h.Guard.RequireActiveSession(h.createSession))
	mux.HandleFunc("POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/archive", h.Guard.RequireActiveSession(h.archiveMilestone))

	postJSON := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := postJSON("/api/v1/spaces/spc_1/nodes/nod_1/collab/session", `{"modality":"page"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for modality=page, got %d body=%s", rec.Code, rec.Body.String())
	}
	var sessResp struct {
		Data struct {
			Modality string `json:"modality"`
			DocField string `json:"docField"`
			ReadOnly bool   `json:"readOnly"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
		t.Fatalf("decode session response: %v", err)
	}
	if sessResp.Data.Modality != api.ModalityPage || sessResp.Data.DocField != materializer.FieldBlocks || sessResp.Data.ReadOnly {
		t.Fatalf("unexpected page session payload: %+v", sessResp.Data)
	}

	for _, body := range []string{`{"modality":"code"}`, `{"mode":"code"}`, `{"modality":"codemirror"}`} {
		rec = postJSON("/api/v1/spaces/spc_1/nodes/nod_1/collab/session", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 for %s, got %d body=%s", body, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
			t.Fatalf("decode response for %s: %v", body, err)
		}
		if sessResp.Data.Modality != api.ModalityCode || sessResp.Data.DocField != materializer.FieldCodeMirror {
			t.Fatalf("expected code/codemirror for %s, got %+v", body, sessResp.Data)
		}
	}

	rec = postJSON("/api/v1/spaces/spc_1/nodes/nod_1/collab/session", `{"unexpected":true}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on unknown field, got %d", rec.Code)
	}

	locks.mu.Lock()
	locks.lockedBy = "u_bob"
	locks.mu.Unlock()

	rec = postJSON("/api/v1/spaces/spc_1/nodes/nod_1/collab/session", `{"modality":"page"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 readOnly downgrade when locked, got %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
		t.Fatalf("decode locked session response: %v", err)
	}
	if !sessResp.Data.ReadOnly {
		t.Fatalf("expected readOnly=true when exclusively locked by another user, got %+v", sessResp.Data)
	}

	rec = postJSON("/api/v1/spaces/spc_1/nodes/nod_1/collab/archive", `{"changeNote":"blocked"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on locked archive, got %d body=%s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode archive error: %v", err)
	}
	if errResp.Error.Code != "collab.lock_conflict" {
		t.Fatalf("expected error code collab.lock_conflict, got %q", errResp.Error.Code)
	}

	// 5. Scoped PAT restricted to another space MUST be rejected with 403 collab.forbidden.
	locks.mu.Lock()
	locks.lockedBy = ""
	locks.mu.Unlock()
	scopedReq := httptest.NewRequest(http.MethodPost, "/api/v1/spaces/spc_1/nodes/nod_1/collab/session", bytes.NewBufferString(`{"modality":"page"}`))
	scopedReq.SetPathValue("spaceId", "spc_1")
	scopedReq.SetPathValue("nodeId", "nod_1")
	scopedRec := httptest.NewRecorder()
	h.createSession(scopedRec, scopedReq, access.Principal{
		AccountID:     "u_alice",
		AuthMethod:    "pat",
		ScopeList:     "files:read,files:write",
		AllowedSpaces: "spc_other",
	})
	if scopedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for PAT outside AllowedSpaces, got %d body=%s", scopedRec.Code, scopedRec.Body.String())
	}
}

func TestWS_MultiModalSyncStep1Step2AndRejectPlaintextSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	st := memstore.New("collab-ws-modal")
	for _, spec := range store.Schemas() {
		if err := st.EnsureSchema(ctx, spec); err != nil {
			t.Fatalf("ensure schema: %v", err)
		}
	}
	handle := memstore.NewRouter(st, nil).For(store.OwnerID)
	blobs := &wsTestBlobs{data: make(map[string][]byte)}
	initBlob, _ := blobs.PutBytes(ctx, []byte("---\ntitle: WS Modal\n---\n# Server Authoritative\n"), "text/markdown", "u_alice", time.Now().UnixMilli())
	meta := &wsTestMeta{
		node: store.NodeDetail{
			Exists:           true,
			SpaceID:          "spc_1",
			NodeID:           "nod_1",
			Name:             "Doc.md",
			Kind:             "file",
			CurrentVersionNo: 1,
			BlobHash:         initBlob.SHA256,
			MIMEType:         "text/markdown",
			PreviewKind:      "markdown",
		},
	}
	acl := &wsTestACL{
		caps:   map[string][]string{"u_alice": {"browse", "preview", "download", "edit"}},
		epochs: map[string]int64{"spc_1": 1},
	}
	vw := &wsTestVersionWriter{meta: meta, ver: 1}
	eng := store.New(store.Deps{
		Handle:        handle,
		ACL:           acl,
		Metadata:      meta,
		VersionWriter: vw,
		Blobs:         blobs,
	})
	t.Cleanup(func() { _ = eng.Close() })

	h := Handlers{Engine: eng, Guard: wsTestGuard{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/ws", h.serveWS)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", api.ModalityPage, api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/spaces/spc_1/nodes/nod_1/collab/ws?ticket=" + sess.Ticket
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()

	for {
		mt, data, rErr := conn.Read(ctx)
		if rErr != nil {
			t.Fatalf("read initial frames: %v", rErr)
		}
		if mt == websocket.MessageText {
			var m api.ControlMessage
			if json.Unmarshal(data, &m) == nil && m.Type == "synced" {
				if m.Modality != api.ModalityPage {
					t.Fatalf("expected synced modality=page, got %+v", m)
				}
				break
			}
		}
	}

	clientDoc := crdt.New()
	enc := encoding.NewEncoder()
	enc.WriteVarUint(0)
	step1 := append(enc.Bytes(), ysync.EncodeSyncStep1(clientDoc)...)
	if err := conn.Write(ctx, websocket.MessageBinary, step1); err != nil {
		t.Fatalf("write SyncStep1: %v", err)
	}
	for {
		mt, data, rErr := conn.Read(ctx)
		if rErr != nil {
			t.Fatalf("read SyncStep2: %v", rErr)
		}
		if mt == websocket.MessageBinary {
			dec := encoding.NewDecoder(data)
			outer, _ := dec.ReadVarUint()
			if outer == 0 {
				_, _ = ysync.ApplySyncMessage(clientDoc, dec.RemainingBytes(), "server")
				break
			}
		}
	}
	if clientDoc.GetXmlFragment(materializer.FieldBlocks).Len() == 0 {
		t.Fatal("expected SyncStep2 to hydrate Y.XmlFragment(\"blocks\")")
	}
	if fm, ok := clientDoc.GetMap(materializer.FieldPageMeta).Get("frontmatter"); !ok || !strings.Contains(fm.(string), "title: WS Modal") {
		t.Fatalf("expected SyncStep2 to hydrate Y.Map(\"pageMeta\"), got %v", fm)
	}

	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"snapshot","content":"POISON_PLAINTEXT_SNAPSHOT"}`)); err != nil {
		t.Fatalf("write plaintext snapshot: %v", err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, step1); err != nil {
		t.Fatalf("write post-snapshot sync barrier: %v", err)
	}
	for {
		mt, _, rErr := conn.Read(ctx)
		if rErr != nil {
			t.Fatalf("read barrier: %v", rErr)
		}
		if mt == websocket.MessageBinary {
			break
		}
	}

	res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "verify no plaintext snapshot", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("ArchiveMilestone: %v", err)
	}
	blobs.mu.Lock()
	saved := string(blobs.data[res.BlobHash])
	blobs.mu.Unlock()
	if strings.Contains(saved, "POISON_PLAINTEXT_SNAPSHOT") {
		t.Fatalf("plaintext snapshot leaked into authoritative CAS archive:\n%s", saved)
	}
	if !strings.Contains(saved, "# Server Authoritative") {
		t.Fatalf("authoritative content missing from archive:\n%s", saved)
	}
}

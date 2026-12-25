package store

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reearth/ygo/crdt"
	"github.com/reearth/ygo/encoding"
	ysync "github.com/reearth/ygo/sync"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/api"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/internal/materializer"
)

type fakeACL struct {
	mu           sync.Mutex
	caps         map[string][]string
	epochs       map[string]int64
	evalHook     func(accountID string, epoch int64)
	epochHook    func(ctx context.Context, spaceID string) (int64, bool, error)
	evalOverride func(ctx context.Context, in ACLEvaluateInput) (ACLDecision, bool, error)
	epochErr     error
	evaluateErr  error
}

func (a *fakeACL) Set(accountID string, caps []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.caps[accountID] = caps
}

func (a *fakeACL) SetAndBumpEpoch(spaceID, accountID string, caps []string) int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.epochs == nil {
		a.epochs = make(map[string]int64)
	}
	a.caps[accountID] = caps
	a.epochs[spaceID]++
	return a.epochs[spaceID]
}

func (a *fakeACL) BumpEpoch(spaceID string) int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.epochs == nil {
		a.epochs = make(map[string]int64)
	}
	a.epochs[spaceID]++
	return a.epochs[spaceID]
}

func (a *fakeACL) SpaceACLEpoch(ctx context.Context, spaceID string) (int64, error) {
	a.mu.Lock()
	hook := a.epochHook
	err := a.epochErr
	ep := a.epochs[spaceID]
	a.mu.Unlock()
	if hook != nil {
		if v, ok, hErr := hook(ctx, spaceID); ok {
			return v, hErr
		}
	}
	if err != nil {
		return 0, err
	}
	return ep, nil
}

func (a *fakeACL) Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	a.mu.Lock()
	override := a.evalOverride
	err := a.evaluateErr
	caps := append([]string(nil), a.caps[in.AccountID]...)
	ep := a.epochs[in.SpaceID]
	hook := a.evalHook
	a.mu.Unlock()
	if override != nil {
		if dec, ok, oErr := override(ctx, in); ok {
			return dec, oErr
		}
	}
	if hook != nil {
		hook(in.AccountID, ep)
	}
	if err != nil {
		return ACLDecision{}, err
	}
	return ACLDecision{Capabilities: caps}, nil
}

type fakeMeta struct {
	mu   sync.Mutex
	node NodeDetail
}

func (m *fakeMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.node.SpaceID == spaceID && m.node.NodeID == nodeID {
		return m.node, nil
	}
	return NodeDetail{Exists: false}, nil
}

func (m *fakeMeta) GetSpaceBrief(_ context.Context, spaceID string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, SpaceID: spaceID, Name: "Engineering"}, nil
}

type fakeBlobs struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (b *fakeBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sum := sha256.Sum256(data)
	h := hex.EncodeToString(sum[:])
	b.data[h] = append([]byte(nil), data...)
	return BlobInfo{SHA256: h, SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}

func (b *fakeBlobs) ReadBounded(_ context.Context, sha string, _ int64) ([]byte, BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw := b.data[sha]
	return append([]byte(nil), raw...), BlobInfo{SHA256: sha, SizeBytes: int64(len(raw))}, nil
}

type fakeVersionWriter struct {
	mu         sync.Mutex
	meta       *fakeMeta
	commits    []CommitFileInput
	ver        int64
	commitHook func(in CommitFileInput)
	commitErr  error
}

func (w *fakeVersionWriter) CommitFileVersion(_ context.Context, in CommitFileInput) (CommitFileResult, error) {
	w.mu.Lock()
	hook := w.commitHook
	w.mu.Unlock()
	if hook != nil {
		hook(in)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.commitErr != nil {
		return CommitFileResult{}, w.commitErr
	}
	if in.BaseVersionNo > 0 && w.ver != in.BaseVersionNo {
		return CommitFileResult{}, api.ErrVersionConflict
	}
	w.ver++
	w.commits = append(w.commits, in)
	w.meta.mu.Lock()
	w.meta.node.CurrentVersionNo = w.ver
	w.meta.node.BlobHash = in.BlobHash
	w.meta.mu.Unlock()
	return CommitFileResult{
		SpaceID:    in.SpaceID,
		NodeID:     in.NodeID,
		VersionNo:  w.ver,
		RevisionNo: w.ver * 10,
		BlobHash:   in.BlobHash,
	}, nil
}

type fakeBroker struct {
	mu   sync.Mutex
	subs map[string][]func(context.Context, []byte)
}

func (b *fakeBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.Lock()
	fns := append([]func(context.Context, []byte){}, b.subs[channel]...)
	b.mu.Unlock()
	for _, fn := range fns {
		fn(ctx, payload)
	}
	return nil
}

func (b *fakeBroker) Subscribe(_ context.Context, channel string, fn func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = make(map[string][]func(context.Context, []byte))
	}
	b.subs[channel] = append(b.subs[channel], fn)
	return func() {}, nil
}

var _ realtime.Broker = (*fakeBroker)(nil)

func newTestEngine(t *testing.T, initialMD string) (*Engine, *fakeACL, *fakeBlobs, *fakeVersionWriter, *fakeBroker, datastore.Handle) {
	t.Helper()
	ctx := context.Background()
	st := memstore.New("collab")
	for _, spec := range Schemas() {
		if err := st.EnsureSchema(ctx, spec); err != nil {
			t.Fatalf("ensure schema %s: %v", spec.Collection, err)
		}
	}
	handle := memstore.NewRouter(st, nil).For(OwnerID)
	blobs := &fakeBlobs{data: make(map[string][]byte)}
	initBlob, _ := blobs.PutBytes(ctx, []byte(initialMD), "text/markdown", "u_alice", time.Now().UnixMilli())
	meta := &fakeMeta{
		node: NodeDetail{
			Exists:           true,
			SpaceID:          "spc_1",
			NodeID:           "nod_1",
			Name:             "Design.md",
			Kind:             "file",
			CurrentVersionNo: 1,
			BlobHash:         initBlob.SHA256,
			MIMEType:         "text/markdown",
			PreviewKind:      "markdown",
		},
	}
	acl := &fakeACL{
		caps: map[string][]string{
			"u_alice": {"browse", "preview", "download", "edit"},
			"u_bob":   {"browse", "preview"},
		},
		epochs: map[string]int64{
			"spc_1": 1,
		},
	}
	vw := &fakeVersionWriter{meta: meta, ver: 1}
	broker := &fakeBroker{}
	eng := New(Deps{
		Handle:        handle,
		ACL:           acl,
		Metadata:      meta,
		VersionWriter: vw,
		Blobs:         blobs,
		Broker:        broker,
	})
	eng.subscribeInvalidations(ctx)
	t.Cleanup(func() { _ = eng.Close() })
	return eng, acl, blobs, vw, broker, handle
}

func TestAuthoritativeCRDTAndReadOnlyGuard(t *testing.T) {
	ctx := context.Background()
	imgHash := strings.Repeat("c", 64)
	eng, _, blobs, vw, _, handle := newTestEngine(t, "# Hello\n\nInitial text.\n")

	sessA, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("create alice session: %v", err)
	}
	if sessA.ReadOnly || sessA.Modality != api.ModalityPage || !sessA.OfflineCacheAllow {
		t.Fatalf("unexpected alice session: %+v", sessA)
	}
	sessB, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
	if err != nil {
		t.Fatalf("create bob session: %v", err)
	}
	if !sessB.ReadOnly || sessB.OfflineCacheAllow {
		t.Fatalf("expected bob readOnly=true and offlineCacheAllow=false, got %+v", sessB)
	}

	peerA, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessA.Ticket)
	if err != nil {
		t.Fatalf("join alice: %v", err)
	}
	defer peerA.Leave()
	peerB, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessB.Ticket)
	if err != nil {
		t.Fatalf("join bob: %v", err)
	}
	defer peerB.Leave()

	// Client A syncs initial state and appends a new paragraph with an embedded CAS image.
	clientDoc := crdt.New()
	initFrames, err := peerA.InitialSyncFrames()
	if err != nil || len(initFrames) == 0 {
		t.Fatalf("initial sync frames failed: %v", err)
	}
	for _, f := range initFrames {
		dec := encoding.NewDecoder(f)
		mt, _ := dec.ReadVarUint()
		if mt == yjsMsgSync {
			_, _ = ysync.ApplySyncMessage(clientDoc, dec.RemainingBytes(), "server")
		}
	}

	svBefore := crdt.EncodeStateVectorV1(clientDoc)
	frag := clientDoc.GetXmlFragment("blocks")
	clientDoc.Transact(func(txn *crdt.Transaction) {
		p := crdt.NewYXmlElement("paragraph")
		txt := crdt.NewYXmlText()
		txt.Insert(txn, 0, "Added by Alice ![pic](kanri-blob://"+imgHash+")", nil)
		p.InsertText(txn, 0, txt)
		frag.InsertElement(txn, frag.Len(), p)
	})
	sv, _ := crdt.DecodeStateVectorV1(svBefore)
	delta := crdt.EncodeStateAsUpdateV1(clientDoc, sv)
	peerA.HandleBinary(ctx, wrapSyncUpdate(delta))

	// Bob (read-only) tries to inject a malicious write; server must ignore it.
	malDoc := crdt.New()
	malFrag := malDoc.GetXmlFragment("blocks")
	malDoc.Transact(func(txn *crdt.Transaction) {
		p := crdt.NewYXmlElement("paragraph")
		txt := crdt.NewYXmlText()
		txt.Insert(txn, 0, "HACKED_BY_READONLY", nil)
		p.InsertText(txn, 0, txt)
		malFrag.InsertElement(txn, 0, p)
	})
	peerB.HandleBinary(ctx, wrapSyncUpdate(crdt.EncodeStateAsUpdateV1(malDoc, nil)))

	// Authoritative server milestone archive without any client plaintext snapshot!
	res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Sprint 1", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("archive milestone: %v", err)
	}
	if res.VersionNo != 2 || len(vw.commits) != 1 {
		t.Fatalf("expected version 2 commit, got %+v", res)
	}
	savedBytes := string(blobs.data[res.BlobHash])
	if !strings.Contains(savedBytes, "Added by Alice") {
		t.Fatalf("expected Alice's CRDT edit in materialized markdown, got:\n%s", savedBytes)
	}
	if strings.Contains(savedBytes, "HACKED_BY_READONLY") {
		t.Fatalf("read-only mutation leaked into doc:\n%s", savedBytes)
	}

	// Verify blobs.uses@1 scanner pinned the embedded CAS image hash.
	refs, err := ReferencedBlobHashes(ctx, handle)
	if err != nil {
		t.Fatalf("ReferencedBlobHashes: %v", err)
	}
	if _, pinned := refs[imgHash]; !pinned {
		t.Fatalf("expected embedded image %s to be pinned in collab_blob_refs, got %#v", imgHash, refs)
	}
}

func TestLiveSpaceACLEpochDowngradeAndKick(t *testing.T) {
	ctx := context.Background()
	eng, acl, _, _, broker, _ := newTestEngine(t, "# Secret\n")

	sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
	if err != nil {
		t.Fatalf("join room: %v", err)
	}
	defer peer.Leave()

	// Step 1: Downgrade Alice from edit -> preview only.
	acl.Set("u_alice", []string{"browse", "preview"})
	payload, _ := json.Marshal(map[string]string{"spaceId": "spc_1"})
	_ = broker.Publish(ctx, aclInvalidChannel, payload)

	if peer.CanWrite() {
		t.Fatal("expected Alice peer.CanWrite() to flip false immediately on ACL downgrade")
	}
	select {
	case wf := <-peer.Frames():
		if wf.Control == nil || wf.Control.Type != "acl_updated" || wf.Control.ReadOnly == nil || !*wf.Control.ReadOnly {
			t.Fatalf("expected acl_updated readOnly=true frame, got %+v", wf)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for acl_updated control frame")
	}

	// Step 2: Revoke all access -> must receive acl_revoked + 4403 close frame.
	acl.Set("u_alice", nil)
	_ = broker.Publish(ctx, aclInvalidChannel, payload)

	sawRevoked := false
	sawClose4403 := false
	deadline := time.After(time.Second)
	for !(sawRevoked && sawClose4403) {
		select {
		case wf, ok := <-peer.Frames():
			if !ok {
				goto done
			}
			if wf.Control != nil && wf.Control.Type == "acl_revoked" {
				sawRevoked = true
			}
			if wf.Close == wsCloseAccessRevoked {
				sawClose4403 = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for 4403 close (sawRevoked=%v, sawClose4403=%v)", sawRevoked, sawClose4403)
		}
	}
done:
	if !sawClose4403 {
		t.Fatalf("expected close 4403 frame on access revocation")
	}
}

type fakeLockChecker struct {
	mu       sync.Mutex
	holderBy map[string]string // "spaceId:nodeId" -> holderAccountId
	err      error
}

func (l *fakeLockChecker) SetExclusive(spaceID, nodeID, holderID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holderBy == nil {
		l.holderBy = make(map[string]string)
	}
	if holderID == "" {
		delete(l.holderBy, spaceID+":"+nodeID)
		return
	}
	l.holderBy[spaceID+":"+nodeID] = holderID
}

func (l *fakeLockChecker) CheckWriteAllowed(_ context.Context, spaceID, nodeID, accountID string) (LockCheckResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return LockCheckResult{}, l.err
	}
	holder := l.holderBy[spaceID+":"+nodeID]
	if holder != "" && holder != accountID {
		return LockCheckResult{
			Allowed:  false,
			LockedBy: holder,
			LockKind: "exclusive",
		}, nil
	}
	return LockCheckResult{Allowed: true}, nil
}

func TestCheckoutLockGuardAndLiveInvalidation(t *testing.T) {
	ctx := context.Background()
	st := memstore.New("collab-locks")
	for _, spec := range Schemas() {
		if err := st.EnsureSchema(ctx, spec); err != nil {
			t.Fatalf("ensure schema %s: %v", spec.Collection, err)
		}
	}
	handle := memstore.NewRouter(st, nil).For(OwnerID)
	blobs := &fakeBlobs{data: make(map[string][]byte)}
	initBlob, _ := blobs.PutBytes(ctx, []byte("# Locked Doc\n"), "text/markdown", "u_alice", time.Now().UnixMilli())
	meta := &fakeMeta{
		node: NodeDetail{
			Exists:           true,
			SpaceID:          "spc_1",
			NodeID:           "nod_1",
			Name:             "Spec.md",
			Kind:             "file",
			CurrentVersionNo: 1,
			BlobHash:         initBlob.SHA256,
			MIMEType:         "text/markdown",
			PreviewKind:      "markdown",
		},
	}
	acl := &fakeACL{
		caps: map[string][]string{
			"u_alice": {"browse", "preview", "download", "edit"},
			"u_bob":   {"browse", "preview", "download", "edit"},
		},
		epochs: map[string]int64{"spc_1": 1},
	}
	vw := &fakeVersionWriter{meta: meta, ver: 1}
	broker := &fakeBroker{}
	locks := &fakeLockChecker{}
	eng := New(Deps{
		Handle:        handle,
		ACL:           acl,
		Metadata:      meta,
		VersionWriter: vw,
		Blobs:         blobs,
		Locks:         locks,
		Broker:        broker,
	})
	eng.subscribeInvalidations(ctx)
	t.Cleanup(func() { _ = eng.Close() })

	// 1. Ticket minted BEFORE exclusive lock acquired must still downgrade on JoinRoom.
	preLockSess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "page", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("CreateSession before lock: %v", err)
	}
	if preLockSess.ReadOnly {
		t.Fatalf("expected writable session before lock, got %+v", preLockSess)
	}

	locks.SetExclusive("spc_1", "nod_1", "u_bob")
	preLockPeer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", preLockSess.Ticket)
	if err != nil {
		t.Fatalf("JoinRoom after lock acquired: %v", err)
	}
	if preLockPeer.CanWrite() {
		preLockPeer.Leave()
		t.Fatal("expected JoinRoom to downgrade pre-lock ticket to CanWrite()=false when another user holds exclusive checkout lock")
	}
	preLockPeer.Leave()

	// 2. While Bob holds exclusive lock: Alice CreateSession downgrades to ReadOnly=true;
	// ArchiveMilestone fails with ErrLockConflict; Bob (holder) remains writable.
	lockedSess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "page", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("CreateSession while locked by Bob: %v", err)
	}
	if !lockedSess.ReadOnly {
		t.Fatalf("expected ReadOnly=true while exclusively locked by Bob, got %+v", lockedSess)
	}
	if _, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "blocked", api.Actor{AccountID: "u_alice"}); !errors.Is(err, api.ErrLockConflict) {
		t.Fatalf("expected ErrLockConflict on ArchiveMilestone while locked by Bob, got %v", err)
	}

	bobSess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "page", api.Actor{AccountID: "u_bob"})
	if err != nil || bobSess.ReadOnly {
		t.Fatalf("expected lock holder Bob to receive writable session, got sess=%+v err=%v", bobSess, err)
	}

	// 3. Release lock, join Alice writable, then re-acquire lock and fire locks:space-invalidated:
	// Alice must dynamically flip readOnly=true, reject writes, then recover when unlocked.
	locks.SetExclusive("spc_1", "nod_1", "")
	sessA, err := eng.CreateSession(ctx, "spc_1", "nod_1", "page", api.Actor{AccountID: "u_alice"})
	if err != nil || sessA.ReadOnly {
		t.Fatalf("expected writable Alice session after unlock, got sess=%+v err=%v", sessA, err)
	}
	peerA, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessA.Ticket)
	if err != nil {
		t.Fatalf("JoinRoom Alice: %v", err)
	}
	defer peerA.Leave()
	if !peerA.CanWrite() {
		t.Fatal("expected Alice writable before lock acquisition")
	}

	locks.SetExclusive("spc_1", "nod_1", "u_bob")
	_ = broker.Publish(ctx, locksInvalidChannel, []byte(`{"spaceId":"spc_1"}`))
	if peerA.CanWrite() {
		t.Fatal("expected Alice CanWrite()=false after locks:space-invalidated")
	}
	select {
	case wf := <-peerA.Frames():
		if wf.Control == nil || wf.Control.Type != "acl_updated" || wf.Control.ReadOnly == nil || !*wf.Control.ReadOnly {
			t.Fatalf("expected acl_updated readOnly=true on lock acquisition, got %+v", wf)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for lock downgrade control frame")
	}

	// Inject update while locked: must be rejected.
	peerA.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("LOCK_CONFLICT_POISON")))

	// Release lock and publish locks:space-invalidated -> Alice recovers writability.
	locks.SetExclusive("spc_1", "nod_1", "")
	_ = broker.Publish(ctx, locksInvalidChannel, []byte(`{"spaceId":"spc_1"}`))
	if !peerA.CanWrite() {
		t.Fatal("expected Alice CanWrite()=true after lock release invalidation")
	}

	peerA.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("ALLOWED_AFTER_UNLOCK")))
	res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "after unlock", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("ArchiveMilestone after unlock: %v", err)
	}
	saved := string(blobs.data[res.BlobHash])
	if !strings.Contains(saved, "ALLOWED_AFTER_UNLOCK") {
		t.Fatalf("expected ALLOWED_AFTER_UNLOCK in archive, got:\n%s", saved)
	}
	if strings.Contains(saved, "LOCK_CONFLICT_POISON") {
		t.Fatalf("locked write poisoned archive:\n%s", saved)
	}
}

func TestMultiModalCRDT_PageCodeAndLegacyHydration(t *testing.T) {
	t.Run("page_modality_uses_blocks_and_pageMeta_and_syncstep1_to_syncstep2", func(t *testing.T) {
		ctx := context.Background()
		src := "---\ntitle: Cloud Doc\n---\n# Heading\n\nBody text.\n"
		eng, _, blobs, _, _, _ := newTestEngine(t, src)

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", api.ModalityPage, api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession page: %v", err)
		}
		if sess.Modality != api.ModalityPage || sess.DocField != materializer.FieldBlocks {
			t.Fatalf("unexpected page session contract: %+v", sess)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom page: %v", err)
		}
		defer peer.Leave()

		// Explicit client SyncStep1 -> server SyncStep2 handshake.
		clientDoc := crdt.New()
		enc := encoding.NewEncoder()
		enc.WriteVarUint(yjsMsgSync)
		req := append(enc.Bytes(), ysync.EncodeSyncStep1(clientDoc)...)
		peer.HandleBinary(ctx, req)

		select {
		case wf := <-peer.Frames():
			dec := encoding.NewDecoder(wf.Binary)
			mt, err := dec.ReadVarUint()
			if err != nil || mt != yjsMsgSync {
				t.Fatalf("expected sync frame, got mt=%d err=%v", mt, err)
			}
			syncType, _, err := ysync.ReadSyncMessage(dec.RemainingBytes())
			if err != nil || syncType != ysync.MsgSyncStep2 {
				t.Fatalf("expected SyncStep2 reply, got type=%d err=%v", syncType, err)
			}
			if _, err := ysync.ApplySyncMessage(clientDoc, dec.RemainingBytes(), "server"); err != nil {
				t.Fatalf("ApplySyncMessage: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for SyncStep2 reply")
		}

		if clientDoc.GetXmlFragment(materializer.FieldBlocks).Len() == 0 {
			t.Fatal("expected Y.XmlFragment(\"blocks\") populated via SyncStep2 for page modality")
		}
		fm, ok := clientDoc.GetMap(materializer.FieldPageMeta).Get("frontmatter")
		if !ok || !strings.Contains(fm.(string), "title: Cloud Doc") {
			t.Fatalf("expected Y.Map(\"pageMeta\") frontmatter synced, got %v (ok=%v)", fm, ok)
		}
		if legacy := clientDoc.GetText(materializer.FieldCodeMirror).ToString(); legacy != "" {
			t.Fatalf("expected Y.Text(\"codemirror\") empty for page modality, got %q", legacy)
		}
		_ = blobs
	})

	t.Run("explicit_codemirror_and_code_modality_bind_ytext_codemirror", func(t *testing.T) {
		ctx := context.Background()
		eng, _, blobs, _, _, _ := newTestEngine(t, "package main\n\nfunc main() {}\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", materializer.FieldCodeMirror, api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession codemirror: %v", err)
		}
		if sess.Modality != api.ModalityCode || sess.DocField != materializer.FieldCodeMirror {
			t.Fatalf("expected normalized code/codemirror contract, got %+v", sess)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom code: %v", err)
		}
		defer peer.Leave()

		clientDoc := crdt.New()
		frames, err := peer.InitialSyncFrames()
		if err != nil {
			t.Fatalf("InitialSyncFrames: %v", err)
		}
		for _, f := range frames {
			dec := encoding.NewDecoder(f)
			mt, _ := dec.ReadVarUint()
			if mt == yjsMsgSync {
				_, _ = ysync.ApplySyncMessage(clientDoc, dec.RemainingBytes(), "server")
			}
		}
		if got := clientDoc.GetText(materializer.FieldCodeMirror).ToString(); !strings.Contains(got, "package main") {
			t.Fatalf("expected Y.Text(\"codemirror\") seeded, got %q", got)
		}
		if clientDoc.GetXmlFragment(materializer.FieldBlocks).Len() != 0 {
			t.Fatal("expected Y.XmlFragment(\"blocks\") empty for code modality")
		}

		// Edit via Y.Text("codemirror") and archive.
		svBefore := crdt.EncodeStateVectorV1(clientDoc)
		txt := clientDoc.GetText(materializer.FieldCodeMirror)
		clientDoc.Transact(func(txn *crdt.Transaction) {
			txt.Insert(txn, txt.Len(), "// edited\n", nil)
		})
		sv, _ := crdt.DecodeStateVectorV1(svBefore)
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, crdt.EncodeStateAsUpdateV1(clientDoc, sv)))

		res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "code edit", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("ArchiveMilestone code: %v", err)
		}
		if res.Modality != api.ModalityCode {
			t.Fatalf("expected archived modality=code, got %+v", res)
		}
		saved := string(blobs.data[res.BlobHash])
		if !strings.Contains(saved, "// edited") {
			t.Fatalf("expected code edit archived, got:\n%s", saved)
		}
	})

	t.Run("legacy_persisted_codemirror_state_hydrates_blocks_for_page_modality", func(t *testing.T) {
		ctx := context.Background()
		eng, _, _, _, _, handle := newTestEngine(t, "# Placeholder\n")

		// Seed a legacy persisted collab_docs row whose CRDT state only wrote Y.Text("codemirror").
		legacyDoc := crdt.New()
		legacyTxt := legacyDoc.GetText(materializer.FieldCodeMirror)
		legacyDoc.Transact(func(txn *crdt.Transaction) {
			legacyTxt.Insert(txn, 0, "---\ntitle: Migrated\n---\n# Legacy Heading\n\nCarried over.\n", nil)
		})
		st, err := handle.Store()
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		if err := st.Collection(colCollabDocs).Insert(ctx, CollabDocRecord{
			ID:                docRecordID("spc_1", "nod_1"),
			SpaceID:           "spc_1",
			NodeID:            "nod_1",
			Modality:          api.ModalityPage,
			BaseVersionNo:     1,
			CompactedStateB64: base64.StdEncoding.EncodeToString(crdt.EncodeStateAsUpdateV1(legacyDoc, nil)),
			Dirty:             true,
			UpdatedAt:         time.Now().UnixMilli(),
		}); err != nil {
			t.Fatalf("insert legacy collab doc: %v", err)
		}

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", api.ModalityPage, api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		clientDoc := crdt.New()
		frames, err := peer.InitialSyncFrames()
		if err != nil {
			t.Fatalf("InitialSyncFrames: %v", err)
		}
		for _, f := range frames {
			dec := encoding.NewDecoder(f)
			mt, _ := dec.ReadVarUint()
			if mt == yjsMsgSync {
				_, _ = ysync.ApplySyncMessage(clientDoc, dec.RemainingBytes(), "server")
			}
		}
		if clientDoc.GetXmlFragment(materializer.FieldBlocks).Len() == 0 {
			t.Fatal("expected legacy Y.Text(\"codemirror\") state to hydrate Y.XmlFragment(\"blocks\") on page room load")
		}
		md := materializer.MaterializeMarkdown(clientDoc)
		if !strings.Contains(md, "title: Migrated") || !strings.Contains(md, "# Legacy Heading") || !strings.Contains(md, "Carried over.") {
			t.Fatalf("unexpected hydrated markdown:\n%s", md)
		}
	})

	t.Run("clean_persisted_code_doc_reopens_cleanly_as_page_modality", func(t *testing.T) {
		ctx := context.Background()
		eng, _, blobs, _, _, _ := newTestEngine(t, "---\ntitle: Switchable\n---\n# Hello\n\nParagraph.\n")

		// First open and archive cleanly in code modality.
		sessCode, err := eng.CreateSession(ctx, "spc_1", "nod_1", api.ModalityCode, api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession code: %v", err)
		}
		peerCode, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessCode.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom code: %v", err)
		}
		if _, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "clean code checkpoint", api.Actor{AccountID: "u_alice"}); err != nil {
			peerCode.Leave()
			t.Fatalf("ArchiveMilestone code: %v", err)
		}
		peerCode.Leave()

		// Now reopen the clean doc explicitly in page modality.
		sessPage, err := eng.CreateSession(ctx, "spc_1", "nod_1", api.ModalityPage, api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession page: %v", err)
		}
		if sessPage.Modality != api.ModalityPage || sessPage.DocField != materializer.FieldBlocks {
			t.Fatalf("expected page/blocks contract on reopen, got %+v", sessPage)
		}
		peerPage, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessPage.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom page: %v", err)
		}
		defer peerPage.Leave()

		if peerPage.Modality() != api.ModalityPage {
			t.Fatalf("expected peer modality=page after clean switch, got %q", peerPage.Modality())
		}
		clientDoc := crdt.New()
		frames, err := peerPage.InitialSyncFrames()
		if err != nil {
			t.Fatalf("InitialSyncFrames: %v", err)
		}
		for _, f := range frames {
			dec := encoding.NewDecoder(f)
			mt, _ := dec.ReadVarUint()
			if mt == yjsMsgSync {
				_, _ = ysync.ApplySyncMessage(clientDoc, dec.RemainingBytes(), "server")
			}
		}
		if clientDoc.GetXmlFragment(materializer.FieldBlocks).Len() == 0 {
			t.Fatal("expected Y.XmlFragment(\"blocks\") populated after clean code->page reopen")
		}
		if legacy := clientDoc.GetText(materializer.FieldCodeMirror).ToString(); legacy != "" {
			t.Fatalf("expected fresh page doc to have empty codemirror text, got %q", legacy)
		}
		_ = blobs
	})
}

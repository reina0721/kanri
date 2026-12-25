package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
)

type fakeACL struct {
	mu   sync.Mutex
	caps map[string][]string
}

func (a *fakeACL) Set(accountID string, caps []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.caps[accountID] = caps
}

func (a *fakeACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return ACLDecision{Capabilities: a.caps[in.AccountID]}, nil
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
	mu      sync.Mutex
	meta    *fakeMeta
	commits []CommitFileInput
	ver     int64
}

func (w *fakeVersionWriter) CommitFileVersion(_ context.Context, in CommitFileInput) (CommitFileResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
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

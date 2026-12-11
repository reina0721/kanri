package store

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reearth/ygo/crdt"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
)

type stubACL struct {
	caps map[string][]string
}

func (a *stubACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	return ACLDecision{Capabilities: a.caps[in.AccountID]}, nil
}

type stubMeta struct{}

func (stubMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	return NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID, Kind: "file", Name: "doc.md"}, nil
}

func TestReadOnlyCollabPeer(t *testing.T) {
	db := memstore.New("collab")
	st := New(Deps{
		Handle:   memstore.NewRouter(db, nil).For(OwnerID),
		ACL:      &stubACL{caps: map[string][]string{"editor": {"edit"}, "reader": {"preview"}}},
		Metadata: stubMeta{},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	join := func(accountID string) api.CollabPeer {
		t.Helper()
		session, err := st.CreateCollabSession(ctx, "space", "node", api.Actor{AccountID: accountID})
		if err != nil {
			t.Fatal(err)
		}
		peer, err := st.JoinCollabRoom(ctx, "space", "node", session.Ticket)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(peer.Leave)
		if _, err := st.JoinCollabRoom(ctx, "space", "node", session.Ticket); !errors.Is(err, api.ErrInvalidTicket) {
			t.Fatalf("reused ticket = %v", err)
		}
		return peer
	}
	editor, reader := join("editor"), join("reader")
	update := []byte{yjsMsgSync, yjsSyncUpdate, 42}
	awareness := []byte{yjsMsgAwareness, 7}
	reader.ApplyFrame(ctx, []byte{yjsMsgSync, yjsSyncStep2, 1})
	reader.ApplyFrame(ctx, update)
	reader.ApplyFrame(ctx, awareness)
	editor.ApplyFrame(ctx, update)
	editor.SaveSnapshot(ctx, "editor text")
	reader.SaveSnapshot(ctx, "read-only text")
	var snapshot collabDocRecord
	found, err := db.Collection(colCollabDocs).FindOne(ctx, datastore.Eq("nodeId", "node"), &snapshot)
	if err != nil || !found || snapshot.SnapshotText != "editor text" {
		t.Fatalf("snapshot = %+v, found %v, err %v", snapshot, found, err)
	}
	history, err := reader.History(ctx)
	if err != nil || len(history) != 1 || !bytes.Equal(history[0], update) {
		t.Fatalf("history = %v, %v", history, err)
	}
	for _, tc := range []struct {
		peer api.CollabPeer
		want []byte
	}{{editor, awareness}, {reader, update}} {
		select {
		case got := <-tc.peer.Updates():
			if !bytes.Equal(got, tc.want) {
				t.Fatalf("received %v, want %v", got, tc.want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if err := st.Drain(ctx, 0); err != nil {
		t.Fatal(err)
	}
	for _, peer := range []api.CollabPeer{reader, editor} {
		if _, open := <-peer.Updates(); open {
			t.Fatal("drain left a peer subscribed")
		}
		peer.Leave()
	}
	if n := st.roomParticipantCount(roomKey("space", "node")); n != 0 {
		t.Fatalf("participants after drain = %d", n)
	}
}

type sharedRemoteCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (c *sharedRemoteCache) Enabled() bool { return true }
func (c *sharedRemoteCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.data[key]
	return v, ok, nil
}
func (c *sharedRemoteCache) Set(_ context.Context, key string, val []byte, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil {
		c.data = make(map[string][]byte)
	}
	c.data[key] = bytes.Clone(val)
	return nil
}
func (c *sharedRemoteCache) Delete(_ context.Context, keys ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range keys {
		delete(c.data, k)
	}
	return nil
}

type staticCacheRouter struct{ rc cache.RemoteStore }

func (r staticCacheRouter) For(string) cache.RemoteStore { return r.rc }

type stubPolicyEval struct {
	approvalByNode map[string]bool
}

func (p stubPolicyEval) EffectiveNodePolicy(_ context.Context, _, nodeID string, _ []string) (EffectiveNodePolicy, error) {
	return EffectiveNodePolicy{ApprovalRequired: p.approvalByNode[nodeID]}, nil
}

type stubBlobStore struct{}

func (stubBlobStore) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (BlobInfo, error) {
	return BlobInfo{SHA256: "deadbeef", SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}

type stubVersionWriter struct {
	mu      sync.Mutex
	commits []CommitFileInput
}

func (w *stubVersionWriter) CommitFileVersion(_ context.Context, in CommitFileInput) (CommitFileResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.commits = append(w.commits, in)
	return CommitFileResult{SpaceID: in.SpaceID, NodeID: in.NodeID, VersionNo: int64(len(w.commits)), BlobHash: in.BlobHash}, nil
}

type failingHandle struct{}

func (failingHandle) OwnerID() string             { return OwnerID }
func (failingHandle) StoreID() string             { return "broken" }
func (failingHandle) Store() (datastore.Store, error) { return nil, errors.New("db offline") }
func (failingHandle) OnSwitch(func()) func()      { return func() {} }

func TestYjsCompactionPreservesFullDocumentBeyondMaxHistory(t *testing.T) {
	db := memstore.New("collab-compact")
	for _, spec := range Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	st := New(Deps{Handle: memstore.NewRouter(db, nil).For(OwnerID)})
	ctx := t.Context()

	source := crdt.New()
	want := "hello-yjs-compaction!"
	for i, ch := range want {
		svBefore := crdt.EncodeStateVectorV1(source)
		sv, err := crdt.DecodeStateVectorV1(svBefore)
		if err != nil {
			t.Fatal(err)
		}
		source.Transact(func(txn *crdt.Transaction) {
			txn.GetText("content").Insert(txn, i, string(ch), nil)
		})
		delta := crdt.EncodeStateAsUpdateV1(source, sv)
		st.appendUpdate(ctx, "sp1", "n1", "actor1", wrapYjsUpdateFrame(delta), 4)
	}

	var doc collabDocRecord
	found, err := db.Collection(colCollabDocs).FindOne(ctx, datastore.Eq("nodeId", "n1"), &doc)
	if err != nil || !found || doc.CompactedStateB64 == "" || doc.CompactedUpToSeq == 0 {
		t.Fatalf("expected compacted Yjs state, got %+v (found=%v err=%v)", doc, found, err)
	}
	remaining, err := db.Collection(colCollabUpdates).Count(ctx, datastore.Eq("nodeId", "n1"))
	if err != nil || remaining > 4 {
		t.Fatalf("expected bounded uncompacted updates <= 4, got %d (err=%v)", remaining, err)
	}

	replayed, err := st.loadPersistedUpdates(ctx, "sp1", "n1", 100)
	if err != nil {
		t.Fatal(err)
	}
	target := crdt.New()
	for _, frame := range replayed {
		v1, ok := extractYjsUpdateV1(frame)
		if !ok {
			t.Fatalf("replayed frame is not valid Yjs sync update: %x", frame)
		}
		if err := crdt.ApplyUpdateV1(target, v1, nil); err != nil {
			t.Fatalf("ApplyUpdateV1 failed: %v", err)
		}
	}
	if got := target.GetText("content").ToString(); got != want {
		t.Fatalf("replayed Yjs text = %q, want %q", got, want)
	}
}

func TestDistributedCollabTicketCrossInstance(t *testing.T) {
	db := memstore.New("collab-dist")
	rc := &sharedRemoteCache{}
	router := staticCacheRouter{rc: rc}
	acl := &stubACL{caps: map[string][]string{"editor": {"edit"}}}
	storeA := New(Deps{Handle: memstore.NewRouter(db, nil).For(OwnerID), ACL: acl, Metadata: stubMeta{}, CacheRouter: router})
	storeB := New(Deps{Handle: memstore.NewRouter(db, nil).For(OwnerID), ACL: acl, Metadata: stubMeta{}, CacheRouter: router})

	ctx := t.Context()
	sess, err := storeA.CreateCollabSession(ctx, "sp1", "n1", api.Actor{AccountID: "editor"})
	if err != nil {
		t.Fatal(err)
	}
	peer, err := storeB.JoinCollabRoom(ctx, "sp1", "n1", sess.Ticket)
	if err != nil {
		t.Fatalf("cross-instance ticket redemption failed: %v", err)
	}
	defer peer.Leave()
	if _, err := storeA.JoinCollabRoom(ctx, "sp1", "n1", sess.Ticket); !errors.Is(err, api.ErrInvalidTicket) {
		t.Fatalf("replayed distributed ticket = %v, want ErrInvalidTicket", err)
	}
}

func TestApprovalGuardAndScheduledArchive(t *testing.T) {
	db := memstore.New("collab-approval")
	vw := &stubVersionWriter{}
	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           &stubACL{caps: map[string][]string{"editor": {"edit"}, "viewer": {"preview"}, "mgr": {"edit", "manage_acl"}}},
		PolicyEval:    stubPolicyEval{approvalByNode: map[string]bool{"gated": true, "open": false}},
		Metadata:      stubMeta{},
		Blobs:         stubBlobStore{},
		VersionWriter: vw,
	})
	ctx := t.Context()

	if _, err := st.CreateCollabSession(ctx, "sp1", "gated", api.Actor{AccountID: "editor"}); !errors.Is(err, api.ErrApprovalRequired) {
		t.Fatalf("editor collab session on approval-gated node = %v, want ErrApprovalRequired", err)
	}
	if _, err := st.ArchiveCollabSnapshot(ctx, "sp1", "gated", "draft", "note", api.Actor{AccountID: "editor"}); !errors.Is(err, api.ErrApprovalRequired) {
		t.Fatalf("editor archive on approval-gated node = %v, want ErrApprovalRequired", err)
	}
	// Read-only viewer can still open a read-only session on an approval-gated node.
	if sess, err := st.CreateCollabSession(ctx, "sp1", "gated", api.Actor{AccountID: "viewer"}); err != nil || !sess.ReadOnly {
		t.Fatalf("viewer collab session = %+v, %v; want ReadOnly=true", sess, err)
	}

	// Scheduled archive persists dirty open docs and skips approval-gated docs.
	st.saveSnapshotText(ctx, "sp1", "gated", "editor", "gated text")
	st.saveSnapshotText(ctx, "sp1", "open", "editor", "open text")
	archived, err := st.ArchiveDirtyCollabDocs(ctx)
	if err != nil || archived != 1 {
		t.Fatalf("ArchiveDirtyCollabDocs = %d, %v; want 1", archived, err)
	}
	if len(vw.commits) != 1 || vw.commits[0].NodeID != "open" {
		t.Fatalf("unexpected archived commits: %+v", vw.commits)
	}
	// Second run is idempotent because open doc's lastArchivedAt caught up.
	archived2, err := st.ArchiveDirtyCollabDocs(ctx)
	if err != nil || archived2 != 0 {
		t.Fatalf("second ArchiveDirtyCollabDocs = %d, %v; want 0", archived2, err)
	}
}

func TestAcquireLockAtomicRaceAndFailClosedChecker(t *testing.T) {
	db := memstore.New("locks-race")
	for _, spec := range Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	st := New(Deps{
		Handle:   memstore.NewRouter(db, nil).For(OwnerID),
		Metadata: stubMeta{},
	})
	const contenders = 16
	var winners atomic.Int32
	var conflicts atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		id := "user-" + string(rune('a'+i))
		go func() {
			defer wg.Done()
			<-start
			_, err := st.AcquireLock(t.Context(), api.AcquireLockInput{
				SpaceID: "sp1",
				NodeID:  "n1",
				Kind:    api.LockKindExclusive,
				Actor:   api.Actor{AccountID: id, SuperAdmin: true},
			})
			if err == nil {
				winners.Add(1)
			} else if errors.Is(err, api.ErrLockConflict) {
				conflicts.Add(1)
			} else {
				t.Errorf("unexpected lock error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if winners.Load() != 1 || conflicts.Load() != contenders-1 {
		t.Fatalf("race winners=%d conflicts=%d; want 1 and %d", winners.Load(), conflicts.Load(), contenders-1)
	}

	// Fail-closed checker returns Allowed=false + error when datastore fails.
	chk := NewChecker(failingHandle{}, nil)
	res, err := chk.CheckWriteAllowed(t.Context(), "sp1", "n1", "user-a")
	if err == nil || res.Allowed {
		t.Fatalf("fail-closed CheckWriteAllowed = %+v, %v; want Allowed=false + err", res, err)
	}
}

func TestBroadcastDisconnectsSlowPeer(t *testing.T) {
	db := memstore.New("collab-slow")
	st := New(Deps{Handle: memstore.NewRouter(db, nil).For(OwnerID)})
	ctx := t.Context()
	s1, err := st.CreateCollabSession(ctx, "sp", "n", api.Actor{AccountID: "fast", SuperAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := st.CreateCollabSession(ctx, "sp", "n", api.Actor{AccountID: "slow", SuperAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	fast, err := st.JoinCollabRoom(ctx, "sp", "n", s1.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer fast.Leave()
	slow, err := st.JoinCollabRoom(ctx, "sp", "n", s2.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Leave()

	// Flood more than slow's 64-frame buffer without draining slow.Updates().
	for i := 0; i < 80; i++ {
		fast.ApplyFrame(ctx, []byte{yjsMsgAwareness, byte(i)})
	}
	// Drain buffered frames and assert channel is closed because slow peer was evicted.
	closed := false
	for i := 0; i < 100; i++ {
		if _, ok := <-slow.Updates(); !ok {
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("expected slow peer channel to be closed on backpressure overflow")
	}
}

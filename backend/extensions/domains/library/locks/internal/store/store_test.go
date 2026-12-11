package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reearth/ygo/crdt"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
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

func (stubMeta) GetSpaceBrief(_ context.Context, spaceID string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, SpaceID: spaceID, Name: "Space " + spaceID}, nil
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

type stubBlobStore struct {
	data map[string][]byte
}

func (stubBlobStore) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (BlobInfo, error) {
	return BlobInfo{SHA256: "deadbeef", SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}

func (b stubBlobStore) ReadBounded(_ context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error) {
	raw, ok := b.data[sha256]
	if !ok {
		return nil, BlobInfo{}, api.ErrNotFound
	}
	if maxBytes > 0 && int64(len(raw)) > maxBytes {
		return nil, BlobInfo{SHA256: sha256, SizeBytes: int64(len(raw))}, api.ErrInvalidInput
	}
	return bytes.Clone(raw), BlobInfo{SHA256: sha256, SizeBytes: int64(len(raw)), MIMEType: "text/markdown"}, nil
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

type richStubMeta struct {
	spaces map[string]SpaceBrief
	nodes  map[string]NodeDetail
}

func (m richStubMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	if d, ok := m.nodes[spaceID+":"+nodeID]; ok {
		return d, nil
	}
	return NodeDetail{}, nil
}

func (m richStubMeta) GetSpaceBrief(_ context.Context, spaceID string) (SpaceBrief, error) {
	if b, ok := m.spaces[spaceID]; ok {
		return b, nil
	}
	return SpaceBrief{}, nil
}

type fixedClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fixedClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

var _ clock.Source = (*fixedClock)(nil)

type recordedRTMsg struct {
	Room    string
	Event   string
	Payload []byte
}

type recordingRealtime struct {
	mu   sync.Mutex
	msgs []recordedRTMsg
}

func (r *recordingRealtime) PublishRoom(_ context.Context, roomKey, event string, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, recordedRTMsg{Room: roomKey, Event: event, Payload: bytes.Clone(payload)})
	return nil
}

func (r *recordingRealtime) PublishUser(_ context.Context, _, _ string, _ []byte) error {
	return nil
}

type recordingEvents struct {
	mu     sync.Mutex
	events []domainevents.Event
}

func (r *recordingEvents) Publish(_ context.Context, evt domainevents.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, evt)
	return nil
}

func TestConcurrentFirstJoinYjsAtomicSeeding(t *testing.T) {
	db := memstore.New("collab-seed-race")
	for _, spec := range Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	const initialText = "# Kanri 协作文档\nInitial markdown body with UTF-8 content."
	meta := richStubMeta{
		spaces: map[string]SpaceBrief{
			"sp1": {Exists: true, SpaceID: "sp1", Name: "Engineering"},
		},
		nodes: map[string]NodeDetail{
			"sp1:n1": {
				Exists:   true,
				SpaceID:  "sp1",
				NodeID:   "n1",
				Name:     "guide.md",
				Kind:     "file",
				BlobHash: "hash-guide",
				MIMEType: "text/markdown",
			},
			"sp1:bin": {
				Exists:   true,
				SpaceID:  "sp1",
				NodeID:   "bin",
				Name:     "raw.bin",
				Kind:     "file",
				BlobHash: "hash-bin",
				MIMEType: "application/octet-stream",
			},
		},
	}
	blobs := stubBlobStore{
		data: map[string][]byte{
			"hash-guide": []byte(initialText),
			"hash-bin":   {0xff, 0xfe, 0x00, 0x01},
		},
	}
	st := New(Deps{
		Handle:   memstore.NewRouter(db, nil).For(OwnerID),
		Metadata: meta,
		Blobs:    blobs,
	})
	ctx := t.Context()

	// Two simultaneous first joiners race on History() for an unseeded document.
	const joiners = 2
	peers := make([]api.CollabPeer, joiners)
	for i := 0; i < joiners; i++ {
		sess, err := st.CreateCollabSession(ctx, "sp1", "n1", api.Actor{AccountID: "u-" + string(rune('a'+i)), SuperAdmin: true})
		if err != nil {
			t.Fatal(err)
		}
		peer, err := st.JoinCollabRoom(ctx, "sp1", "n1", sess.Ticket)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(peer.Leave)
		peers[i] = peer
	}

	histories := make([][][]byte, joiners)
	errs := make([]error, joiners)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < joiners; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			histories[idx], errs[idx] = peers[idx].History(ctx)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := 0; i < joiners; i++ {
		if errs[i] != nil {
			t.Fatalf("joiner %d History() failed: %v", i, errs[i])
		}
		if len(histories[i]) != 1 {
			t.Fatalf("joiner %d History() len = %d, want 1", i, len(histories[i]))
		}
	}
	if !bytes.Equal(histories[0][0], histories[1][0]) {
		t.Fatalf("concurrent first joiners received divergent seed frames: %x vs %x", histories[0][0], histories[1][0])
	}

	// Exactly one canonical seq=1 record must exist in kb_collab_updates.
	cnt, err := db.Collection(colCollabUpdates).Count(ctx, datastore.And(datastore.Eq("spaceId", "sp1"), datastore.Eq("nodeId", "n1")))
	if err != nil || cnt != 1 {
		t.Fatalf("kb_collab_updates count = %d (err=%v), want 1", cnt, err)
	}

	// Applying both replayed frames into a single Y.Doc must produce ONE copy of initialText (never doubled).
	merged := crdt.New()
	for i := 0; i < joiners; i++ {
		v1, ok := extractYjsUpdateV1(histories[i][0])
		if !ok {
			t.Fatalf("joiner %d seed frame is not a valid Yjs update frame", i)
		}
		if err := crdt.ApplyUpdateV1(merged, v1, nil); err != nil {
			t.Fatalf("ApplyUpdateV1(joiner %d) failed: %v", i, err)
		}
	}
	if got := merged.GetText("codemirror").ToString(); got != initialText {
		t.Fatalf("Y.Text(codemirror) = %q, want single copy %q", got, initialText)
	}

	// Subsequent user edit must persist cleanly at seq=2 without colliding with seq=1.
	svBefore := crdt.EncodeStateVectorV1(merged)
	sv, err := crdt.DecodeStateVectorV1(svBefore)
	if err != nil {
		t.Fatal(err)
	}
	merged.Transact(func(txn *crdt.Transaction) {
		txt := txn.GetText("codemirror")
		txt.Insert(txn, txt.Len(), "\nEdited line.", nil)
	})
	delta := crdt.EncodeStateAsUpdateV1(merged, sv)
	peers[0].ApplyFrame(ctx, wrapYjsUpdateFrame(delta))

	lateSess, err := st.CreateCollabSession(ctx, "sp1", "n1", api.Actor{AccountID: "late", SuperAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	latePeer, err := st.JoinCollabRoom(ctx, "sp1", "n1", lateSess.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer latePeer.Leave()
	lateHist, err := latePeer.History(ctx)
	if err != nil || len(lateHist) != 2 {
		t.Fatalf("late joiner history len = %d (err=%v), want 2", len(lateHist), err)
	}
	lateDoc := crdt.New()
	for _, f := range lateHist {
		v1, ok := extractYjsUpdateV1(f)
		if !ok {
			t.Fatalf("invalid frame in late history")
		}
		if err := crdt.ApplyUpdateV1(lateDoc, v1, nil); err != nil {
			t.Fatal(err)
		}
	}
	wantEdited := initialText + "\nEdited line."
	if got := lateDoc.GetText("codemirror").ToString(); got != wantEdited {
		t.Fatalf("late joiner Y.Text(codemirror) = %q, want %q", got, wantEdited)
	}

	// Non-UTF-8 binary blobs must not seed or panic.
	binSess, err := st.CreateCollabSession(ctx, "sp1", "bin", api.Actor{AccountID: "u-a", SuperAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	binPeer, err := st.JoinCollabRoom(ctx, "sp1", "bin", binSess.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	defer binPeer.Leave()
	binHist, err := binPeer.History(ctx)
	if err != nil || len(binHist) != 0 {
		t.Fatalf("binary blob history = %v, %v; want empty nil", binHist, err)
	}
}

func TestAdminListLocksAndForceUnlockStore(t *testing.T) {
	db := memstore.New("admin-locks-store")
	for _, spec := range Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	clk := &fixedClock{now: time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)}
	rt := &recordingRealtime{}
	ev := &recordingEvents{}
	meta := richStubMeta{
		spaces: map[string]SpaceBrief{
			"sp-a": {Exists: true, SpaceID: "sp-a", Name: "Alpha Docs"},
			"sp-b": {Exists: true, SpaceID: "sp-b", Name: "Beta Wiki"},
		},
		nodes: map[string]NodeDetail{
			"sp-a:n1": {Exists: true, SpaceID: "sp-a", NodeID: "n1", Name: "spec.md", Kind: "file"},
			"sp-a:n2": {Exists: true, SpaceID: "sp-a", NodeID: "n2", Name: "expired.md", Kind: "file"},
			"sp-b:n3": {Exists: true, SpaceID: "sp-b", NodeID: "n3", Name: "runbook.md", Kind: "file"},
		},
	}
	handle := memstore.NewRouter(db, nil).For(OwnerID)
	chk := NewChecker(handle, clk)
	st := New(Deps{
		Handle:   handle,
		Metadata: meta,
		Clock:    clk,
		Checker:  chk,
		Realtime: rt,
		Events:   ev,
	})
	ctx := t.Context()

	// Seed one lock that will expire, then advance clock and add two active locks across spaces.
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp-a", NodeID: "n2", Kind: api.LockKindExclusive, TTLMinutes: 5,
		Actor: api.Actor{AccountID: "alice", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(10 * time.Minute)
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp-a", NodeID: "n1", Kind: api.LockKindExclusive, Reason: "drafting", TTLMinutes: 60,
		Actor: api.Actor{AccountID: "alice", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(1 * time.Minute)
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp-b", NodeID: "n3", Kind: api.LockKindAdvisory, Reason: "reviewing", TTLMinutes: 60,
		Actor: api.Actor{AccountID: "bob", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}

	// Cross-space listing excludes expired sp-a:n2 and hydrates spaceName & nodeName.
	items, total, err := st.AdminListLocks(ctx, api.AdminListLocksFilter{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("AdminListLocks = %d (total=%d), want 2", len(items), total)
	}
	if items[0].SpaceID != "sp-b" || items[0].SpaceName != "Beta Wiki" || items[0].NodeName != "runbook.md" {
		t.Fatalf("unexpected first lock hydration: %+v", items[0])
	}
	if items[1].SpaceID != "sp-a" || items[1].SpaceName != "Alpha Docs" || items[1].NodeName != "spec.md" {
		t.Fatalf("unexpected second lock hydration: %+v", items[1])
	}

	// Filtering by holderId & kind narrows results accurately.
	filtered, fTotal, err := st.AdminListLocks(ctx, api.AdminListLocksFilter{HolderID: "alice", Kind: api.LockKindExclusive})
	if err != nil || fTotal != 1 || len(filtered) != 1 || filtered[0].NodeID != "n1" {
		t.Fatalf("filtered locks = %+v (total=%d err=%v), want sp-a:n1", filtered, fTotal, err)
	}

	// Force unlock removes active lock, emits unlock events with forceReason, and unblocks writes.
	if err := st.AdminForceUnlock(ctx, "sp-a", "n1", "urgent hotfix", api.Actor{AccountID: "admin-1", SuperAdmin: true}); err != nil {
		t.Fatal(err)
	}
	chkRes, err := chk.CheckWriteAllowed(ctx, "sp-a", "n1", "bob")
	if err != nil || !chkRes.Allowed {
		t.Fatalf("CheckWriteAllowed after AdminForceUnlock = %+v, %v; want Allowed=true", chkRes, err)
	}
	if err := st.AdminForceUnlock(ctx, "sp-a", "n1", "repeat", api.Actor{AccountID: "admin-1", SuperAdmin: true}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("repeat AdminForceUnlock = %v, want ErrNotFound", err)
	}
	// Expired lock also reports ErrNotFound.
	if err := st.AdminForceUnlock(ctx, "sp-a", "n2", "expired", api.Actor{AccountID: "admin-1", SuperAdmin: true}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expired AdminForceUnlock = %v, want ErrNotFound", err)
	}

	// Verify realtime and domain unlock events carried forced + forceReason metadata.
	var foundDomainUnlock bool
	for _, e := range ev.events {
		if e.Type == "node.unlocked" && e.SpaceID == "sp-a" && e.NodeID == "n1" {
			if e.ActorAccountID != "admin-1" || e.Payload["forceReason"] != "urgent hotfix" || e.Payload["forced"] != true {
				t.Fatalf("unexpected domain unlock payload: %+v", e)
			}
			foundDomainUnlock = true
		}
	}
	if !foundDomainUnlock {
		t.Fatalf("expected domain node.unlocked event for sp-a:n1, got %+v", ev.events)
	}
	var foundRTUnlock bool
	for _, m := range rt.msgs {
		if m.Event == "node.unlocked" && m.Room == "space:sp-a" {
			var p map[string]any
			if err := json.Unmarshal(m.Payload, &p); err == nil && p["forceReason"] == "urgent hotfix" && p["forced"] == true {
				foundRTUnlock = true
			}
		}
	}
	if !foundRTUnlock {
		t.Fatalf("expected realtime node.unlocked event for space:sp-a, got %+v", rt.msgs)
	}
}

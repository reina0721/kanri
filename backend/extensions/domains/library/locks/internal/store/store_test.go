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

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
)

type stubMeta struct{}

func (stubMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	return NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID, Kind: "file", Name: "doc.md"}, nil
}

func (stubMeta) GetSpaceBrief(_ context.Context, spaceID string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, SpaceID: spaceID, Name: "Space " + spaceID}, nil
}

type failingHandle struct{}

func (failingHandle) OwnerID() string             { return OwnerID }
func (failingHandle) StoreID() string             { return "broken" }
func (failingHandle) Store() (datastore.Store, error) { return nil, errors.New("db offline") }
func (failingHandle) OnSwitch(func()) func()      { return func() {} }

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

	chk := NewChecker(failingHandle{}, nil)
	res, err := chk.CheckWriteAllowed(t.Context(), "sp1", "n1", "user-a")
	if err == nil || res.Allowed {
		t.Fatalf("fail-closed CheckWriteAllowed = %+v, %v; want Allowed=false + err", res, err)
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

	filtered, fTotal, err := st.AdminListLocks(ctx, api.AdminListLocksFilter{HolderID: "alice", Kind: api.LockKindExclusive})
	if err != nil || fTotal != 1 || len(filtered) != 1 || filtered[0].NodeID != "n1" {
		t.Fatalf("filtered locks = %+v (total=%d err=%v), want sp-a:n1", filtered, fTotal, err)
	}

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
	if err := st.AdminForceUnlock(ctx, "sp-a", "n2", "expired", api.Actor{AccountID: "admin-1", SuperAdmin: true}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expired AdminForceUnlock = %v, want ErrNotFound", err)
	}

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

type staticRuntimeCfg struct {
	raw string
}

func (c staticRuntimeCfg) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	if namespace != "library.collab" || c.raw == "" {
		return nil, 0, false, nil
	}
	return []byte(c.raw), 1, true, nil
}

func TestBatchCheckerAccountCleanupAndDisabledConfig(t *testing.T) {
	db := memstore.New("locks-batch-cleanup")
	for _, spec := range Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	clk := &fixedClock{now: time.Date(2026, 8, 1, 8, 0, 0, 0, time.UTC)}
	cfg := &staticRuntimeCfg{raw: `{"locksEnabled":true,"defaultLockTtlMinutes":30,"maxLockTtlMinutes":120}`}
	handle := memstore.NewRouter(db, nil).For(OwnerID)
	chk := NewChecker(handle, clk)
	st := New(Deps{
		Handle:     handle,
		Metadata:   stubMeta{},
		Clock:      clk,
		Checker:    chk,
		RuntimeCfg: cfg,
	})
	ctx := t.Context()

	// Acquire an exclusive lock on n1 and an advisory lock on n2 for alice.
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp1", NodeID: "n1", Kind: api.LockKindExclusive, TTLMinutes: 60,
		Actor: api.Actor{AccountID: "alice", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp1", NodeID: "n2", Kind: api.LockKindAdvisory, TTLMinutes: 60,
		Actor: api.Actor{AccountID: "alice", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}

	batchBob, err := chk.CheckWriteAllowedBatch(ctx, "sp1", []string{"n1", "n2", "n3"}, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if batchBob["n1"].Allowed || batchBob["n1"].LockedBy != "alice" || batchBob["n1"].LockKind != api.LockKindExclusive {
		t.Fatalf("batchBob[n1] = %+v, want Allowed=false by alice", batchBob["n1"])
	}
	if !batchBob["n2"].Allowed || batchBob["n2"].LockKind != api.LockKindAdvisory {
		t.Fatalf("batchBob[n2] = %+v, want Allowed=true advisory", batchBob["n2"])
	}
	if !batchBob["n3"].Allowed {
		t.Fatalf("batchBob[n3] = %+v, want Allowed=true unlocked", batchBob["n3"])
	}

	batchAlice, err := chk.CheckWriteAllowedBatch(ctx, "sp1", []string{"n1"}, "alice")
	if err != nil || !batchAlice["n1"].Allowed {
		t.Fatalf("batchAlice[n1] = %+v, %v; want Allowed=true for holder", batchAlice["n1"], err)
	}

	cnt, err := CountAccountLocks(ctx, handle, "alice")
	if err != nil || cnt != 2 {
		t.Fatalf("CountAccountLocks(alice) = %d, %v; want 2", cnt, err)
	}
	if err := ReleaseAccountLocks(ctx, handle, chk, "alice"); err != nil {
		t.Fatal(err)
	}
	cntAfter, err := CountAccountLocks(ctx, handle, "alice")
	if err != nil || cntAfter != 0 {
		t.Fatalf("CountAccountLocks(alice) after release = %d, %v; want 0", cntAfter, err)
	}
	resAfter, err := chk.CheckWriteAllowed(ctx, "sp1", "n1", "bob")
	if err != nil || !resAfter.Allowed {
		t.Fatalf("CheckWriteAllowed after account cleanup = %+v, %v; want Allowed=true", resAfter, err)
	}

	// Disabling locksEnabled rejects acquire and renew with api.ErrDisabled.
	cfg.raw = `{"locksEnabled":false}`
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp1", NodeID: "n1", Kind: api.LockKindExclusive,
		Actor: api.Actor{AccountID: "alice", SuperAdmin: true},
	}); !errors.Is(err, api.ErrDisabled) {
		t.Fatalf("AcquireLock when disabled = %v, want api.ErrDisabled", err)
	}
	if _, err := st.RenewLock(ctx, "sp1", "n1", 30, api.Actor{AccountID: "alice", SuperAdmin: true}); !errors.Is(err, api.ErrDisabled) {
		t.Fatalf("RenewLock when disabled = %v, want api.ErrDisabled", err)
	}
}

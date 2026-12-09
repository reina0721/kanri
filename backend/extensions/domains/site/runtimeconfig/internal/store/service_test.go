package store

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
)

type fixedClock struct{ now time.Time }

func (f *fixedClock) Now() time.Time { return f.now }

type memBackend struct {
	mu          sync.Mutex
	namespaces  map[string]api.NamespaceRecord
	nsRevisions map[string][]api.NamespaceRevision
	flags       map[string]api.FeatureFlag
	flagRevs    map[string][]api.FeatureFlagRevision
	nsGets      int
	flagGets    int
}

func newMemBackend() *memBackend {
	return &memBackend{
		namespaces:  map[string]api.NamespaceRecord{},
		nsRevisions: map[string][]api.NamespaceRevision{},
		flags:       map[string]api.FeatureFlag{},
		flagRevs:    map[string][]api.FeatureFlagRevision{},
	}
}

func (m *memBackend) GetNamespaces(_ context.Context, namespaces []string) (api.NamespaceSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(api.NamespaceSnapshot)
	for _, namespace := range namespaces {
		if rec, ok := m.namespaces[namespace]; ok {
			out[namespace] = rec
		}
	}
	return out, nil
}

func (m *memBackend) GetNamespace(_ context.Context, namespace string) (api.NamespaceRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nsGets++
	rec, ok := m.namespaces[namespace]
	return rec, ok, nil
}

func (m *memBackend) SaveNamespace(_ context.Context, rec api.NamespaceRecord, rev api.NamespaceRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.namespaces[rec.Namespace] = rec
	m.nsRevisions[rev.Namespace] = append([]api.NamespaceRevision{rev}, m.nsRevisions[rev.Namespace]...)
	return nil
}

func (m *memBackend) GetNamespaceRevision(_ context.Context, namespace string, version int64) (api.NamespaceRevision, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rev := range m.nsRevisions[namespace] {
		if rev.Version == version {
			return rev, true, nil
		}
	}
	return api.NamespaceRevision{}, false, nil
}

func (m *memBackend) ListNamespaceRevisions(_ context.Context, namespace string, page, pageSize int) ([]api.NamespaceRevision, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.nsRevisions[namespace]
	total := int64(len(all))
	start := (page - 1) * pageSize
	if start >= len(all) {
		return []api.NamespaceRevision{}, total, nil
	}
	end := min(start+pageSize, len(all))
	return slices.Clone(all[start:end]), total, nil
}

func (m *memBackend) ListFlags(_ context.Context, page, pageSize int) ([]api.FeatureFlag, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := make([]api.FeatureFlag, 0, len(m.flags))
	for _, f := range m.flags {
		all = append(all, f)
	}
	slices.SortFunc(all, func(a, b api.FeatureFlag) int { return strings.Compare(a.Key, b.Key) })
	total := int64(len(all))
	start := (page - 1) * pageSize
	if start >= len(all) {
		return []api.FeatureFlag{}, total, nil
	}
	end := min(start+pageSize, len(all))
	return all[start:end], total, nil
}

func (m *memBackend) GetFlag(_ context.Context, key string) (api.FeatureFlag, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flagGets++
	f, ok := m.flags[key]
	return f, ok, nil
}

func (m *memBackend) InsertFlag(_ context.Context, flag api.FeatureFlag, rev api.FeatureFlagRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.flags[flag.Key]; exists {
		return api.ErrAlreadyExists
	}
	m.flags[flag.Key] = flag
	m.flagRevs[flag.Key] = append([]api.FeatureFlagRevision{rev}, m.flagRevs[flag.Key]...)
	return nil
}

func (m *memBackend) SaveFlag(_ context.Context, flag api.FeatureFlag, rev api.FeatureFlagRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.flags[flag.Key]; !exists {
		return api.ErrNotFound
	}
	m.flags[flag.Key] = flag
	m.flagRevs[flag.Key] = append([]api.FeatureFlagRevision{rev}, m.flagRevs[flag.Key]...)
	return nil
}

func (m *memBackend) DeleteFlag(_ context.Context, key string, rev api.FeatureFlagRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.flags[key]; !exists {
		return api.ErrNotFound
	}
	delete(m.flags, key)
	m.flagRevs[key] = append([]api.FeatureFlagRevision{rev}, m.flagRevs[key]...)
	return nil
}

type fakeHotCacheFactory struct {
	mu  sync.Mutex
	nss map[string]*fakeHotCacheNS
}

func (f *fakeHotCacheFactory) Namespace(spec hotcache.Spec) (hotcache.Namespace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.nss == nil {
		f.nss = map[string]*fakeHotCacheNS{}
	}
	ns := &fakeHotCacheNS{items: map[string]any{}}
	f.nss[spec.Name] = ns
	return ns, nil
}

type fakeHotCacheNS struct {
	mu    sync.Mutex
	items map[string]any
}

func (n *fakeHotCacheNS) GetOrLoad(ctx context.Context, key string, load func(context.Context) (hotcache.Entry, error)) (any, error) {
	n.mu.Lock()
	if v, ok := n.items[key]; ok {
		n.mu.Unlock()
		return v, nil
	}
	n.mu.Unlock()
	e, err := load(ctx)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	n.items[key] = e.Value
	n.mu.Unlock()
	return e.Value, nil
}

func (n *fakeHotCacheNS) Get(_ context.Context, key string) (any, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	v, ok := n.items[key]
	return v, ok
}

func (n *fakeHotCacheNS) Set(_ context.Context, key string, entry hotcache.Entry) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.items[key] = entry.Value
}

func (n *fakeHotCacheNS) Delete(key string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.items, key)
}

func (n *fakeHotCacheNS) Purge() {
	n.mu.Lock()
	defer n.mu.Unlock()
	clear(n.items)
}

type fakeBroker struct {
	mu   sync.Mutex
	subs map[string][]func(context.Context, []byte)
}

func (b *fakeBroker) Publish(ctx context.Context, channel string, payload []byte) error {
	b.mu.Lock()
	handlers := slices.Clone(b.subs[channel])
	b.mu.Unlock()
	for _, fn := range handlers {
		fn(ctx, slices.Clone(payload))
	}
	return nil
}

func (b *fakeBroker) Subscribe(_ context.Context, channel string, handler func(context.Context, []byte)) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = map[string][]func(context.Context, []byte){}
	}
	b.subs[channel] = append(b.subs[channel], handler)
	return func() {}, nil
}

func TestEvaluateFlagPrecedenceAndDeterminism(t *testing.T) {
	flag := api.FeatureFlag{
		Key:            "new_player",
		Enabled:        true,
		RolloutPercent: 35,
		AllowRoles:     []string{"staff"},
		AllowUIDs:      []int64{42},
		DenyUIDs:       []int64{99},
		Variant:        "v2",
	}

	// Kill switch overrides everything including allowlist, role, and 100% rollout.
	killed := flag
	killed.KillSwitch = true
	killed.RolloutPercent = 100
	res := EvaluateFlag(killed, runtimecfg.FlagSubject{AccountID: "acc-42", UID: 42, Roles: []string{"staff"}})
	if res.Enabled || !res.KillSwitched || res.Reason != "kill_switch" {
		t.Fatalf("expected kill_switch override, got %+v", res)
	}

	// Denylist overrides allowlist and roles.
	res = EvaluateFlag(flag, runtimecfg.FlagSubject{AccountID: "acc-99", UID: 99, Roles: []string{"staff"}})
	if res.Enabled || res.Reason != "deny_uid" {
		t.Fatalf("expected deny_uid, got %+v", res)
	}

	// Explicit UID allowlist matches.
	res = EvaluateFlag(flag, runtimecfg.FlagSubject{AccountID: "acc-42", UID: 42})
	if !res.Enabled || res.Reason != "allow_uid" || res.Variant != "v2" {
		t.Fatalf("expected allow_uid with variant v2, got %+v", res)
	}

	// Role match succeeds.
	res = EvaluateFlag(flag, runtimecfg.FlagSubject{AccountID: "acc-staff", UID: 1001, Roles: []string{"user", "staff"}})
	if !res.Enabled || res.Reason != "allow_role" {
		t.Fatalf("expected allow_role, got %+v", res)
	}

	// Deterministic FNV-1a bucketing across repeated calls and monotonic with rollout increase.
	subj := runtimecfg.FlagSubject{AccountID: "acc-deterministic-123", UID: 777}
	b1 := RolloutBucket(flag.Key, "acc:acc-deterministic-123")
	b2 := RolloutBucket(flag.Key, "acc:acc-deterministic-123")
	if b1 != b2 || b1 < 0 || b1 >= 100 {
		t.Fatalf("non-deterministic or out-of-range bucket: %d vs %d", b1, b2)
	}
	low := flag
	low.RolloutPercent = b1
	high := flag
	high.RolloutPercent = b1 + 1
	if r := EvaluateFlag(low, subj); r.Enabled {
		t.Fatalf("expected bucket %d to miss rollout %d, got %+v", b1, low.RolloutPercent, r)
	}
	if r := EvaluateFlag(high, subj); !r.Enabled || r.Reason != "rollout_hit" {
		t.Fatalf("expected bucket %d to hit rollout %d, got %+v", b1, high.RolloutPercent, r)
	}

	// Anonymous user excluded on partial rollout but included at 100%.
	if r := EvaluateFlag(flag, runtimecfg.FlagSubject{Anonymous: true}); r.Enabled || r.Reason != "anonymous_excluded" {
		t.Fatalf("expected anonymous_excluded, got %+v", r)
	}
	full := flag
	full.RolloutPercent = 100
	if r := EvaluateFlag(full, runtimecfg.FlagSubject{Anonymous: true}); !r.Enabled || r.Reason != "rollout_full" {
		t.Fatalf("expected rollout_full for anonymous at 100%%, got %+v", r)
	}
}

func TestNamespaceRevisionsRollbackAndCrossNodeInvalidation(t *testing.T) {
	ctx := t.Context()
	backend := newMemBackend()
	broker := &fakeBroker{}
	clk := &fixedClock{now: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}

	// Two independent nodes sharing the same backing store and invalidation broker.
	nodeA, err := NewService(Options{
		Backend:  backend,
		HotCache: &fakeHotCacheFactory{},
		Broker:   broker,
		Clock:    clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	nodeB, err := NewService(Options{
		Backend:  backend,
		HotCache: &fakeHotCacheFactory{},
		Broker:   broker,
		Clock:    clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	unsub, err := nodeB.SubscribeInvalidations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()

	// Write revision 1 on nodeA.
	rec1, err := nodeA.PutNamespace(ctx, "security.headers", map[string]any{
		"enabled":      true,
		"frameOptions": "DENY",
	}, "admin-1", "initial hardening")
	if err != nil || rec1.Version != 1 {
		t.Fatalf("put v1 failed: rec=%+v err=%v", rec1, err)
	}

	// Populate nodeB L1 cache.
	polB, verB, err := api.LoadSecurityHeaders(ctx, nodeB)
	if err != nil || verB != 1 || polB.FrameOptions != "DENY" {
		t.Fatalf("nodeB load v1 mismatch: pol=%+v ver=%d err=%v", polB, verB, err)
	}
	getsAfterFirstLoad := backend.nsGets
	if _, verAgain, err := api.LoadSecurityHeaders(ctx, nodeB); err != nil || verAgain != 1 || backend.nsGets != getsAfterFirstLoad {
		t.Fatalf("expected L1 cache hit on nodeB without extra backend read")
	}

	// Write revision 2 on nodeA -> publishes invalidation to nodeB!
	clk.now = clk.now.Add(time.Minute)
	rec2, err := nodeA.PutNamespace(ctx, "security.headers", map[string]any{
		"enabled":      true,
		"frameOptions": "SAMEORIGIN",
	}, "admin-1", "allow embed")
	if err != nil || rec2.Version != 2 {
		t.Fatalf("put v2 failed: rec=%+v err=%v", rec2, err)
	}

	polB2, verB2, err := api.LoadSecurityHeaders(ctx, nodeB)
	if err != nil || verB2 != 2 || polB2.FrameOptions != "SAMEORIGIN" {
		t.Fatalf("expected nodeB to observe v2 after broker invalidation, got pol=%+v ver=%d err=%v", polB2, verB2, err)
	}

	// Rollback to revision 1 -> creates revision 3 with revision 1's values.
	clk.now = clk.now.Add(time.Minute)
	rec3, err := nodeA.RollbackNamespace(ctx, "security.headers", 1, "admin-2", "revert frame policy")
	if err != nil || rec3.Version != 3 {
		t.Fatalf("rollback failed: rec=%+v err=%v", rec3, err)
	}
	polB3, verB3, err := api.LoadSecurityHeaders(ctx, nodeB)
	if err != nil || verB3 != 3 || polB3.FrameOptions != "DENY" {
		t.Fatalf("expected nodeB to observe rolled-back DENY at v3, got pol=%+v ver=%d err=%v", polB3, verB3, err)
	}

	revs, total, err := nodeA.ListNamespaceRevisions(ctx, "security.headers", 1, 10)
	if err != nil || total != 3 || len(revs) != 3 {
		t.Fatalf("expected 3 revisions, got len=%d total=%d err=%v", len(revs), total, err)
	}
	if revs[0].Action != "rollback" || revs[0].RestoredFrom != 1 || revs[0].Version != 3 {
		t.Fatalf("unexpected top revision metadata: %+v", revs[0])
	}
}

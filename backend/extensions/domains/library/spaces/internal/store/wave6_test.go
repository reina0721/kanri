package store

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type stubRuntimeCfg struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (r *stubRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, ok := r.data[ns]
	return raw, 1, ok, nil
}

func (r *stubRuntimeCfg) set(ns string, v any) {
	b, _ := json.Marshal(v)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.data == nil {
		r.data = make(map[string][]byte)
	}
	r.data[ns] = b
}

type stubBlobGrants struct{}

func (stubBlobGrants) IssuePreviewGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/preview/" + in.SHA256, ExpiresAt: time.Now().Add(in.TTL).UnixMilli()}, nil
}
func (stubBlobGrants) IssueDownloadGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/download/" + in.SHA256, ExpiresAt: time.Now().Add(in.TTL).UnixMilli()}, nil
}
func (stubBlobGrants) VerifyStreamToken(token, expectedAction string, _ time.Time) (StreamClaims, error) {
	return StreamClaims{Action: expectedAction, SHA256: token}, nil
}

type stubShareAccountsAll struct{}

func (stubShareAccountsAll) BatchStatusByAccountIDs(_ context.Context, ids []string) (map[string]shareAccountStatus, error) {
	out := make(map[string]shareAccountStatus, len(ids))
	for _, id := range ids {
		out[id] = shareAccountStatus{AccountID: id, LifecycleState: "active"}
	}
	return out, nil
}

type stubPolicyEval struct {
	mu       sync.Mutex
	policies map[string]EffectiveNodePolicy
}

func (p *stubPolicyEval) EffectiveNodePolicy(_ context.Context, _, nodeID string, _ []string) (EffectiveNodePolicy, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.policies[nodeID], nil
}

type stubDLP struct {
	mu            sync.Mutex
	stepUpAllowed map[string]bool
}

func (d *stubDLP) CheckDownloadIP(_ context.Context, clientIP string, allowed []string) DLPCheckIPResult {
	if len(allowed) == 0 {
		return DLPCheckIPResult{Allowed: true}
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
	if err != nil {
		return DLPCheckIPResult{Allowed: false, Reason: "invalid_ip"}
	}
	addr = addr.Unmap()
	for _, raw := range allowed {
		if p, pErr := netip.ParsePrefix(raw); pErr == nil && p.Contains(addr) {
			return DLPCheckIPResult{Allowed: true}
		}
		if a, aErr := netip.ParseAddr(raw); aErr == nil && a.Unmap() == addr {
			return DLPCheckIPResult{Allowed: true}
		}
	}
	return DLPCheckIPResult{Allowed: false, Reason: "cidr_denied"}
}

func (d *stubDLP) CheckStepUp(_ context.Context, accountID, _, _, targetID string) (DLPStepUpStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stepUpAllowed[accountID+"|"+targetID] || d.stepUpAllowed[accountID+"|*"] {
		return DLPStepUpStatus{Verified: true, Method: "totp", ExpiresAt: time.Now().Add(time.Hour).UnixMilli()}, nil
	}
	return DLPStepUpStatus{Verified: false}, nil
}

func (d *stubDLP) RequireStepUpOnSensitiveDownload(_ context.Context) bool { return true }

type stubSensitivity struct {
	mu     sync.Mutex
	labels map[string]SensitivityPolicy
}

func (r *stubSensitivity) ResolveEffectivePolicy(_ context.Context, labelIDs []string) (SensitivityPolicy, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var eff SensitivityPolicy
	for _, id := range labelIDs {
		p, ok := r.labels[id]
		if !ok {
			continue
		}
		if p.Rank >= eff.Rank {
			eff.LabelID = p.LabelID
			eff.Key = p.Key
			eff.Name = p.Name
			eff.Color = p.Color
			eff.Rank = p.Rank
		}
		eff.ForceWatermark = eff.ForceWatermark || p.ForceWatermark
		eff.ForbidPublicShare = eff.ForbidPublicShare || p.ForbidPublicShare
		eff.ForbidAnyShare = eff.ForbidAnyShare || p.ForbidAnyShare
		eff.RequireStepUp2FA = eff.RequireStepUp2FA || p.RequireStepUp2FA
		eff.DisableDownload = eff.DisableDownload || p.DisableDownload
		if len(p.AllowedCidrs) > 0 {
			if len(eff.AllowedCidrs) == 0 {
				eff.AllowedCidrs = append([]string(nil), p.AllowedCidrs...)
			} else {
				eff.AllowedCidrs = intersectAllowedCIDRs(eff.AllowedCidrs, p.AllowedCidrs)
			}
		}
	}
	return eff, nil
}

type stubEnqueuer struct {
	mu       sync.Mutex
	enqueued []jobs.Request
	canceled []string
}

func (e *stubEnqueuer) Enqueue(_ context.Context, req jobs.Request) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.enqueued = append(e.enqueued, req)
	return fmt.Sprintf("job-%d", len(e.enqueued)), nil
}

func (e *stubEnqueuer) CancelByDedupe(_ context.Context, dedupeKey string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.canceled = append(e.canceled, dedupeKey)
	return nil
}

func (e *stubEnqueuer) GetStatus(_ context.Context, _ string) (jobs.Record, bool, error) {
	return jobs.Record{}, false, nil
}

type stubEventRecorder struct {
	mu     sync.Mutex
	events []domainevents.Event
}

func (r *stubEventRecorder) Publish(_ context.Context, evt domainevents.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, evt.Clone())
	return nil
}

type wave6Fixture struct {
	st          *Store
	ops         *maintenanceOps
	ms          *memstore.Store
	blobs       *memBlobs
	acl         *stubACL
	clk         *fakeClock
	cfg         *stubRuntimeCfg
	sensitivity *stubSensitivity
	dlp         *stubDLP
	policyEval  *stubPolicyEval
	enqueuer    *stubEnqueuer
	events      *stubEventRecorder
}

func newWave6Fixture(t *testing.T) *wave6Fixture {
	t.Helper()
	ms := memstore.New("wave6-test")
	for _, sc := range Schemas() {
		if err := ms.EnsureSchema(t.Context(), sc); err != nil {
			t.Fatalf("EnsureSchema(%s): %v", sc.Collection, err)
		}
	}
	router := memstore.NewRouter(ms, nil)
	blobs := newMemBlobs()
	acl := newStubACL()
	lifecycle := &stubACLLifecycle{acl: acl}
	clk := &fakeClock{now: time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)}
	cfg := &stubRuntimeCfg{}
	sens := &stubSensitivity{labels: make(map[string]SensitivityPolicy)}
	dlp := &stubDLP{stepUpAllowed: make(map[string]bool)}
	pe := &stubPolicyEval{policies: make(map[string]EffectiveNodePolicy)}
	enq := &stubEnqueuer{}
	evts := &stubEventRecorder{}

	st := New(router, blobs, stubBlobGrants{}, acl, lifecycle, nil, clk)
	st.SetExtensions(Extensions{
		SharePolicy:   defaultTestSharePolicy,
		ShareGrants:   shareTestGrants{},
		ShareAccounts: stubShareAccountsAll{},
		PolicyEval:    pe,
		DLP:           dlp,
		Sensitivity:   sens,
		RuntimeCfg:    cfg,
		Events:        evts,
		Enqueuer:      enq,
	})
	ops := NewMaintenanceOpsWithEvents(router, lifecycle, nil, nil, cfg, nil, blobs, evts, clk).(*maintenanceOps)
	return &wave6Fixture{
		st: st, ops: ops, ms: ms, blobs: blobs, acl: acl, clk: clk, cfg: cfg,
		sensitivity: sens, dlp: dlp, policyEval: pe, enqueuer: enq, events: evts,
	}
}

func makeZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		if strings.HasSuffix(name, "/") {
			if _, err := zw.Create(name); err != nil {
				t.Fatalf("zip dir %s: %v", name, err)
			}
			continue
		}
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip file %s: %v", name, err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestWave6AdminSpacesSearchAndShareGovernance(t *testing.T) {
	f := newWave6Fixture(t)
	ctx := t.Context()
	now := f.clk.Now().UnixMilli()
	alice := testActor("alice", true)
	bob := testActor("bob", false)
	bob.SessionID = "sess-bob"
	bob.ShareAdmission = api.ShareAdmission{VisitorToken: "vt-bob"}

	sp1, err := f.st.CreateSpace(ctx, api.CreateSpaceInput{Name: "Platform Core", Slug: "platform-core", Description: "Microkernel architecture docs", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateSpace sp1: %v", err)
	}
	sp2, err := f.st.CreateSpace(ctx, api.CreateSpaceInput{Name: "Finance Vault", Slug: "fin-vault", Description: "Quarterly audit reports", Actor: alice, Now: now + 1})
	if err != nil {
		t.Fatalf("CreateSpace sp2: %v", err)
	}

	// Remote admin space search by name, slug, and description.
	items, total, err := f.st.AdminListSpacesFiltered(ctx, "microkernel", false, 1, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].SpaceID != sp1.SpaceID {
		t.Fatalf("expected description query match sp1, got total=%d items=%+v err=%v", total, items, err)
	}
	items, total, err = f.st.AdminListSpacesFiltered(ctx, "FIN-VAULT", false, 1, 10)
	if err != nil || total != 1 || items[0].SpaceID != sp2.SpaceID {
		t.Fatalf("expected case-insensitive slug match sp2, got total=%d items=%+v err=%v", total, items, err)
	}

	b1, _ := f.blobs.PutBytes(ctx, []byte("# Design"), "text/markdown", "alice", now)
	n1, err := f.st.CreateFile(ctx, api.CreateFileInput{SpaceID: sp1.SpaceID, Name: "DesignSpec.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", Actor: alice, Now: now + 2})
	if err != nil {
		t.Fatalf("CreateFile n1: %v", err)
	}
	n2, err := f.st.CreateFile(ctx, api.CreateFileInput{SpaceID: sp2.SpaceID, Name: "Audit2026.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", Actor: bob, Now: now + 3})
	if err != nil {
		t.Fatalf("CreateFile n2: %v", err)
	}

	expSoon := now + 3600_000
	expLater := now + 72*3600_000
	shPubPW, tokPubPW, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp1.SpaceID, NodeID: n1.NodeID, Mode: api.ShareModePreviewOnly,
		AccessScope: api.ShareScopePublic, Password: "secret", ExpiresAt: &expSoon, Actor: alice, Now: now + 4,
	})
	if err != nil {
		t.Fatalf("CreateShare shPubPW: %v", err)
	}
	shInt, _, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp2.SpaceID, NodeID: n2.NodeID, Mode: api.ShareModePreviewOnly,
		AccessScope: api.ShareScopeInternal, ExpiresAt: &expLater, Actor: bob, Now: now + 5,
	})
	if err != nil {
		t.Fatalf("CreateShare shInt: %v", err)
	}
	// Access shPubPW once so viewCount == 1.
	if _, err := f.st.AccessShare(ctx, tokPubPW, "secret", api.Actor{ShareAdmission: api.ShareAdmission{VisitorToken: "v1", OpeningID: "o1"}}, now+6); err != nil {
		t.Fatalf("AccessShare shPubPW: %v", err)
	}

	// AdminListShares filters & hydration.
	hasPW := true
	views, total, err := f.st.AdminListShares(ctx, api.AdminShareFilter{
		AccessScope:   api.ShareScopePublic,
		HasPassword:   &hasPW,
		ExpiresBefore: now + 7200_000,
		MinViews:      1,
		Query:         "designspec",
	}, 1, 20)
	if err != nil || total != 1 || len(views) != 1 {
		t.Fatalf("expected 1 filtered share, got total=%d len=%d err=%v", total, len(views), err)
	}
	if views[0].SpaceName != "Platform Core" || views[0].NodeName != "DesignSpec.md" || views[0].NodeKind != api.NodeKindFile || !views[0].HasPassword || !views[0].Active {
		t.Fatalf("hydration mismatch: %+v", views[0])
	}

	// Expired status check by advancing clock past expSoon.
	f.clk.now = time.UnixMilli(expSoon + 1000)
	expViews, expTotal, err := f.st.AdminListShares(ctx, api.AdminShareFilter{Status: "expired"}, 1, 20)
	if err != nil || expTotal != 1 || expViews[0].ShareID != shPubPW.ShareID || expViews[0].Active {
		t.Fatalf("expected 1 expired share shPubPW, got total=%d views=%+v err=%v", expTotal, expViews, err)
	}
	f.clk.now = time.UnixMilli(now + 10)

	// Emergency single revoke + verify revoked status filter.
	if err := f.st.AdminRevokeShare(ctx, shInt.ShareID, now+11); err != nil {
		t.Fatalf("AdminRevokeShare: %v", err)
	}
	revViews, revTotal, err := f.st.AdminListShares(ctx, api.AdminShareFilter{Status: "revoked"}, 1, 20)
	if err != nil || revTotal != 1 || revViews[0].ShareID != shInt.ShareID {
		t.Fatalf("expected 1 revoked share, got total=%d views=%+v err=%v", revTotal, revViews, err)
	}

	// Bulk revoke: one valid active share + one nonexistent ID.
	shBulk, _, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp2.SpaceID, NodeID: n2.NodeID, Mode: api.ShareModePreviewOnly,
		AccessScope: api.ShareScopeInternal, Actor: bob, Now: now + 12,
	})
	if err != nil {
		t.Fatalf("CreateShare shBulk: %v", err)
	}
	bulkRes, err := f.st.AdminRevokeSharesBulk(ctx, []string{shPubPW.ShareID, shBulk.ShareID, "nonexistent-share"}, now+13)
	if err != nil {
		t.Fatalf("AdminRevokeSharesBulk: %v", err)
	}
	if bulkRes.RevokedCount != 2 || len(bulkRes.FailedIDs) != 1 || bulkRes.FailedIDs[0] != "nonexistent-share" {
		t.Fatalf("unexpected bulk revoke result: %+v", bulkRes)
	}

	// Negative control: batchMaxItems exceeded.
	f.cfg.set("library.spaces", map[string]any{"batchMaxItems": 2})
	if _, err := f.st.AdminRevokeSharesBulk(ctx, []string{"s1", "s2", "s3"}, now+14); !errors.Is(err, api.ErrBatchLimitExceeded) {
		t.Fatalf("expected ErrBatchLimitExceeded, got %v", err)
	}
}

func TestWave6PersonalViewsSharedWithMeTagsAndRecent(t *testing.T) {
	f := newWave6Fixture(t)
	ctx := t.Context()
	now := f.clk.Now().UnixMilli()
	alice := testActor("alice", true)
	bob := testActor("bob", false)
	bob.SessionID = "sess-bob"
	bob.ShareAdmission = api.ShareAdmission{VisitorToken: "vt-bob"}

	sp1, err := f.st.CreateSpace(ctx, api.CreateSpaceInput{Name: "Engineering", Slug: "eng", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateSpace sp1: %v", err)
	}
	b1, _ := f.blobs.PutBytes(ctx, []byte("# Public"), "text/markdown", "alice", now)
	pubNode, err := f.st.CreateFile(ctx, api.CreateFileInput{SpaceID: sp1.SpaceID, Name: "Guide.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", Tags: []string{"golang", "backend"}, Actor: alice, Now: now + 1})
	if err != nil {
		t.Fatalf("CreateFile pubNode: %v", err)
	}
	pubNode2, err := f.st.CreateFile(ctx, api.CreateFileInput{SpaceID: sp1.SpaceID, Name: "Spec.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", Tags: []string{"golang", "api"}, Actor: alice, Now: now + 2})
	if err != nil {
		t.Fatalf("CreateFile pubNode2: %v", err)
	}
	secretNode, err := f.st.CreateFile(ctx, api.CreateFileInput{SpaceID: sp1.SpaceID, Name: "Salaries.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", Tags: []string{"confidential-hr"}, Actor: alice, Now: now + 3})
	if err != nil {
		t.Fatalf("CreateFile secretNode: %v", err)
	}
	// Deny bob access to secretNode.
	f.acl.nodeCaps["bob|"+secretNode.NodeID] = []string{}

	// 1. My shares + Shared-with-me durable receipt.
	sh1, tok1, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp1.SpaceID, NodeID: pubNode.NodeID, Mode: api.ShareModePreviewOnly,
		AccessScope: api.ShareScopeInternal, Actor: alice, Now: now + 4,
	})
	if err != nil {
		t.Fatalf("CreateShare sh1: %v", err)
	}
	sh2, tok2, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp1.SpaceID, NodeID: pubNode2.NodeID, Mode: api.ShareModePreviewOnly,
		AccessScope: api.ShareScopeInternal, Actor: alice, Now: now + 5,
	})
	if err != nil {
		t.Fatalf("CreateShare sh2: %v", err)
	}
	myShares, myTotal, err := f.st.ListMyShares(ctx, alice, "active", 1, 20)
	if err != nil || myTotal != 2 || len(myShares) != 2 || myShares[0].SpaceName != "Engineering" {
		t.Fatalf("ListMyShares unexpected: total=%d items=%+v err=%v", myTotal, myShares, err)
	}
	// Bob accesses both shares -> receipts recorded.
	if _, err := f.st.AccessShare(ctx, tok1, "", bob, now+6); err != nil {
		t.Fatalf("bob AccessShare tok1: %v", err)
	}
	if _, err := f.st.AccessShare(ctx, tok2, "", bob, now+7); err != nil {
		t.Fatalf("bob AccessShare tok2: %v", err)
	}
	// Revoke sh2 -> ListSharedWithMe must only return active sh1!
	if err := f.st.AdminRevokeShare(ctx, sh2.ShareID, now+8); err != nil {
		t.Fatalf("AdminRevokeShare sh2: %v", err)
	}
	sharedItems, sharedTotal, err := f.st.ListSharedWithMe(ctx, bob, 1, 20)
	if err != nil || sharedTotal != 1 || len(sharedItems) != 1 {
		t.Fatalf("ListSharedWithMe expected 1 active share, got total=%d items=%+v err=%v", sharedTotal, sharedItems, err)
	}
	if sharedItems[0].ShareID != sh1.ShareID || sharedItems[0].NodeName != "Guide.md" || sharedItems[0].SpaceName != "Engineering" || sharedItems[0].CreatedBy != "alice" || sharedItems[0].LastAccessedAt != now+6 {
		t.Fatalf("ListSharedWithMe hydration mismatch: %+v", sharedItems[0])
	}

	// 2. ACL-filtered tag aggregation (count desc, tag asc, ?q= filter, hidden node never leaks).
	bobTags, err := f.st.ListTags(ctx, sp1.SpaceID, "", bob, 50)
	if err != nil {
		t.Fatalf("ListTags bob: %v", err)
	}
	if len(bobTags) != 3 || bobTags[0].Tag != "golang" || bobTags[0].Count != 2 || bobTags[1].Tag != "api" || bobTags[2].Tag != "backend" {
		t.Fatalf("unexpected sorted ACL-filtered tags for bob: %+v", bobTags)
	}
	for _, tc := range bobTags {
		if tc.Tag == "confidential-hr" {
			t.Fatalf("ACL leak: hidden node tag leaked to bob!")
		}
	}
	qTags, err := f.st.ListTags(ctx, "", "go", bob, 50)
	if err != nil || len(qTags) != 1 || qTags[0].Tag != "golang" {
		t.Fatalf("expected global tag query 'go' -> golang, got %+v err=%v", qTags, err)
	}

	// 3. Recent nodes: live ACL filtering + recentMaxPerUser cap trimming!
	f.cfg.set("library.spaces", map[string]any{"recentMaxPerUser": 10})
	// Create 11 nodes and record 11 recent visits for bob, then verify cap trims to 10!
	for i := 0; i < 11; i++ {
		nd, err := f.st.CreateFile(ctx, api.CreateFileInput{
			SpaceID: sp1.SpaceID, Name: fmt.Sprintf("Recent-%02d.md", i), BlobHash: b1.SHA256, MIMEType: "text/markdown", Actor: alice, Now: now + 20 + int64(i),
		})
		if err != nil {
			t.Fatalf("CreateFile recent %d: %v", i, err)
		}
		if _, err := f.st.RecordUserRecentNode(ctx, sp1.SpaceID, nd.NodeID, api.RecentActionView, bob, now+100+int64(i)); err != nil {
			t.Fatalf("RecordUserRecentNode %d: %v", i, err)
		}
	}
	recentList, err := f.st.ListUserRecentNodes(ctx, bob, "", 50)
	if err != nil {
		t.Fatalf("ListUserRecentNodes: %v", err)
	}
	if len(recentList) != 10 {
		t.Fatalf("expected recent list capped at 10, got %d", len(recentList))
	}
	if recentList[0].NodeName != "Recent-10.md" || recentList[0].SpaceName != "Engineering" {
		t.Fatalf("expected most recent node first with hydrated fields, got %+v", recentList[0])
	}
	// Live ACL revoke on most recent node -> must immediately vanish on read!
	f.acl.nodeCaps["bob|"+recentList[0].NodeID] = []string{}
	afterRevoke, err := f.st.ListUserRecentNodes(ctx, bob, "", 50)
	if err != nil || len(afterRevoke) != 9 || afterRevoke[0].NodeName == "Recent-10.md" {
		t.Fatalf("expected live ACL filter to remove revoked recent node, got len=%d first=%+v err=%v", len(afterRevoke), afterRevoke[0], err)
	}

	// 4. Enriched ListRecentActivity includes optional nodeId, nodeName, op.
	act, err := f.st.ListRecentActivity(ctx, alice, 5)
	if err != nil || len(act) == 0 {
		t.Fatalf("ListRecentActivity: len=%d err=%v", len(act), err)
	}
	if act[0].NodeID == "" || act[0].NodeName == "" || act[0].Op == "" {
		t.Fatalf("expected enriched nodeId/nodeName/op in ListRecentActivity, got %+v", act[0])
	}
}

func TestWave6SensitivityLabelEnforcementAndCompliance(t *testing.T) {
	f := newWave6Fixture(t)
	ctx := t.Context()
	now := f.clk.Now().UnixMilli()
	alice := api.Actor{AccountID: "alice", SessionID: "sess-1", ClientIP: "10.0.1.5", DisplayName: "Alice", SuperAdmin: true, ShareAdmission: api.ShareAdmission{VisitorToken: "vt-alice"}}

	f.sensitivity.labels["lbl-internal"] = SensitivityPolicy{
		LabelID:           "lbl-internal",
		Key:               "internal",
		Name:              "Internal",
		Rank:              10,
		ForceWatermark:    true,
		ForbidPublicShare: true,
	}
	f.sensitivity.labels["lbl-secret"] = SensitivityPolicy{
		LabelID:          "lbl-secret",
		Key:              "secret",
		Name:             "Top Secret",
		Rank:             50,
		ForceWatermark:   true,
		ForbidAnyShare:   true,
		DisableDownload:  true,
		RequireStepUp2FA: true,
		AllowedCidrs:     []string{"10.0.0.0/16"},
	}
	f.sensitivity.labels["lbl-stepup-cidr"] = SensitivityPolicy{
		LabelID:          "lbl-stepup-cidr",
		Key:              "restricted",
		Name:             "Restricted",
		Rank:             30,
		RequireStepUp2FA: true,
		AllowedCidrs:     []string{"10.0.0.0/16"},
	}

	// Space with watermarkEnabled=false and defaultSensitivityLabelId=lbl-internal!
	sp, err := f.st.CreateSpace(ctx, api.CreateSpaceInput{
		Name: "Compliance Space", Slug: "comp", WatermarkEnabled: false,
		DefaultSensitivityLabelID: "lbl-internal", Actor: alice, Now: now,
	})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	if sp.DefaultSensitivityLabelID != "lbl-internal" {
		t.Fatalf("expected DefaultSensitivityLabelID persisted, got %q", sp.DefaultSensitivityLabelID)
	}
	b1, _ := f.blobs.PutBytes(ctx, []byte("# Policy Doc\n"), "text/markdown", "alice", now)
	internalFile, err := f.st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, Name: "Internal.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", Actor: alice, Now: now + 1,
	})
	if err != nil {
		t.Fatalf("CreateFile internalFile: %v", err)
	}
	secretFolder, err := f.st.CreateFolder(ctx, api.CreateFolderInput{
		SpaceID: sp.SpaceID, Name: "Vault", SensitivityLabelID: "lbl-secret", Actor: alice, Now: now + 2,
	})
	if err != nil {
		t.Fatalf("CreateFolder secretFolder: %v", err)
	}
	// Child file inherits lbl-secret from ancestor folder!
	secretChild, err := f.st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, ParentID: secretFolder.NodeID, Name: "Keys.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", Actor: alice, Now: now + 3,
	})
	if err != nil {
		t.Fatalf("CreateFile secretChild: %v", err)
	}
	stepUpFile, err := f.st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, Name: "Board.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", SensitivityLabelID: "lbl-stepup-cidr", Actor: alice, Now: now + 4,
	})
	if err != nil {
		t.Fatalf("CreateFile stepUpFile: %v", err)
	}

	// 1. Space default label lbl-internal: ForbidPublicShare blocks public CreateShare, allows internal!
	if _, _, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp.SpaceID, NodeID: internalFile.NodeID, Mode: api.ShareModePreviewOnly,
		AccessScope: api.ShareScopePublic, Actor: alice, Now: now + 5,
	}); !errors.Is(err, api.ErrSensitivityPublicShareForbidden) {
		t.Fatalf("negative control: expected ErrSensitivityPublicShareForbidden, got %v", err)
	}
	_, intTok, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp.SpaceID, NodeID: internalFile.NodeID, Mode: api.ShareModePreviewOnly,
		AccessScope: api.ShareScopeInternal, Actor: alice, Now: now + 6,
	})
	if err != nil {
		t.Fatalf("expected internal share allowed under forbidPublicShare, got %v", err)
	}

	// 2. ForceWatermark overrides space watermarkEnabled=false on preview, text read, and share access!
	prev, err := f.st.CreatePreviewSession(ctx, sp.SpaceID, internalFile.NodeID, nil, alice)
	if err != nil || !prev.WatermarkEnabled || prev.WatermarkText == "" {
		t.Fatalf("expected forceWatermark on preview, got %+v err=%v", prev, err)
	}
	txt, err := f.st.ReadTextContent(ctx, sp.SpaceID, internalFile.NodeID, nil, alice)
	if err != nil || !txt.WatermarkEnabled {
		t.Fatalf("expected forceWatermark on text read, got %+v err=%v", txt, err)
	}
	shAcc, err := f.st.AccessShare(ctx, intTok, "", alice, now+8)
	if err != nil || !shAcc.WatermarkEnabled {
		t.Fatalf("expected forceWatermark on share access, got %+v err=%v", shAcc, err)
	}

	// 3. Ancestor folder lbl-secret: ForbidAnyShare blocks even internal share AND DisableDownload blocks download/ZIP!
	if _, _, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp.SpaceID, NodeID: secretChild.NodeID, Mode: api.ShareModePreviewOnly,
		AccessScope: api.ShareScopeInternal, Actor: alice, Now: now + 9,
	}); !errors.Is(err, api.ErrSensitivityShareForbidden) {
		t.Fatalf("negative control: expected ErrSensitivityShareForbidden for inherited lbl-secret, got %v", err)
	}
	f.sensitivity.labels["lbl-nodl"] = SensitivityPolicy{
		LabelID: "lbl-nodl", Key: "nodl", Name: "No Download", Rank: 25, DisableDownload: true,
	}
	noDLFile, err := f.st.CreateFile(ctx, api.CreateFileInput{
		SpaceID: sp.SpaceID, Name: "ReadOnly.md", BlobHash: b1.SHA256, MIMEType: "text/markdown", SensitivityLabelID: "lbl-nodl", Actor: alice, Now: now + 9,
	})
	if err != nil {
		t.Fatalf("CreateFile noDLFile: %v", err)
	}
	if _, _, err := f.st.CreateShare(ctx, api.CreateShareInput{
		SpaceID: sp.SpaceID, NodeID: noDLFile.NodeID, Mode: api.ShareModePreviewAndDL,
		AccessScope: api.ShareScopeInternal, Actor: alice, Now: now + 9,
	}); !errors.Is(err, api.ErrSensitivityDownloadDisabled) {
		t.Fatalf("negative control: expected ErrSensitivityDownloadDisabled for preview_and_download share, got %v", err)
	}
	if _, err := f.st.CreateDownloadSession(ctx, sp.SpaceID, secretChild.NodeID, nil, alice); !errors.Is(err, api.ErrSensitivityDownloadDisabled) {
		t.Fatalf("negative control: expected ErrSensitivityDownloadDisabled on download, got %v", err)
	}
	if _, err := f.st.CreateZipArchiveSession(ctx, api.CreateZipSessionInput{SpaceID: sp.SpaceID, NodeIDs: []string{secretChild.NodeID}, Actor: alice, Now: now + 10}); !errors.Is(err, api.ErrSensitivityDownloadDisabled) {
		t.Fatalf("negative control: expected ErrSensitivityDownloadDisabled on ZIP archive, got %v", err)
	}
	// Preview still works, but CanDownload must be false.
	secPrev, err := f.st.CreatePreviewSession(ctx, sp.SpaceID, secretChild.NodeID, nil, alice)
	if err != nil || secPrev.CanDownload {
		t.Fatalf("expected preview allowed with CanDownload=false under disableDownload, got %+v err=%v", secPrev, err)
	}

	// Upgrade label on already-shared internalFile to lbl-secret -> existing share access MUST immediately be blocked!
	secLbl := "lbl-secret"
	if _, err := f.st.UpdateNode(ctx, api.UpdateNodeInput{SpaceID: sp.SpaceID, NodeID: internalFile.NodeID, SensitivityLabelID: &secLbl, Actor: alice, Now: now + 12}); err != nil {
		t.Fatalf("UpdateNode sensitivity: %v", err)
	}
	if _, err := f.st.AccessShare(ctx, intTok, "", alice, now+13); !errors.Is(err, api.ErrSensitivityShareForbidden) {
		t.Fatalf("negative control: existing share access must fail after stricter label applied, got %v", err)
	}

	// 4. RequireStepUp2FA + AllowedCidrs on download & ZIP.
	outsideActor := alice
	outsideActor.ClientIP = "203.0.113.99"
	if _, err := f.st.CreateDownloadSession(ctx, sp.SpaceID, stepUpFile.NodeID, nil, outsideActor); !errors.Is(err, api.ErrDownloadIPDenied) {
		t.Fatalf("negative control: disallowed IP must fail with ErrDownloadIPDenied, got %v", err)
	}
	if _, err := f.st.CreateDownloadSession(ctx, sp.SpaceID, stepUpFile.NodeID, nil, alice); !errors.Is(err, api.ErrStepUpRequired) {
		t.Fatalf("negative control: missing step-up must fail with ErrStepUpRequired, got %v", err)
	}
	if _, err := f.st.CreateZipArchiveSession(ctx, api.CreateZipSessionInput{SpaceID: sp.SpaceID, NodeIDs: []string{stepUpFile.NodeID}, Actor: alice, Now: now + 14}); !errors.Is(err, api.ErrStepUpRequired) {
		t.Fatalf("negative control: ZIP missing step-up must fail with ErrStepUpRequired, got %v", err)
	}
	f.dlp.stepUpAllowed["alice|"+stepUpFile.NodeID] = true
	if _, err := f.st.CreateDownloadSession(ctx, sp.SpaceID, stepUpFile.NodeID, nil, alice); err != nil {
		t.Fatalf("expected download to succeed after step-up + allowed IP, got %v", err)
	}

	// 5. Compliance contribution ("shares_and_reviews"): overdue review + active share + labeled space/nodes.
	revDays := 1
	if _, err := f.st.UpdateNode(ctx, api.UpdateNodeInput{
		SpaceID: sp.SpaceID, NodeID: stepUpFile.NodeID, ReviewCycleDays: &revDays, Actor: alice, Now: now - 5*86400_000,
	}); err != nil {
		t.Fatalf("UpdateNode reviewCycleDays: %v", err)
	}
	snap, err := f.st.CollectComplianceSnapshot(ctx, compliance.Filter{SpaceID: sp.SpaceID})
	if err != nil {
		t.Fatalf("CollectComplianceSnapshot: %v", err)
	}
	if snap.Section != "shares_and_reviews" {
		t.Fatalf("expected section shares_and_reviews, got %q", snap.Section)
	}
	if snap.Summary["activeInternalSharesCount"] != int64(1) {
		t.Fatalf("expected 1 active internal share, summary=%+v", snap.Summary)
	}
	if snap.Summary["overdueReviewsCount"] != int64(1) {
		t.Fatalf("expected 1 overdue review, summary=%+v", snap.Summary)
	}
	if snap.Summary["labeledSpacesCount"] != int64(1) {
		t.Fatalf("expected 1 labeled space, summary=%+v", snap.Summary)
	}
	if snap.Summary["labeledNodesCount"] != int64(4) {
		t.Fatalf("expected 4 labeled nodes (internalFile, secretFolder, noDLFile, stepUpFile), summary=%+v", snap.Summary)
	}
	if len(snap.Rows) < 6 {
		t.Fatalf("expected populated compliance rows, got %d", len(snap.Rows))
	}
}

func TestWave6AsyncKBImportPipelineEndToEnd(t *testing.T) {
	f := newWave6Fixture(t)
	ctx := t.Context()
	now := f.clk.Now().UnixMilli()
	alice := testActor("alice", true)
	readerOnly := testActor("reader", false)
	f.acl.nodeCaps["reader|*"] = []string{capBrowse, capPreview}

	sp, err := f.st.CreateSpace(ctx, api.CreateSpaceInput{Name: "Imported KB", Slug: "imported-kb", Actor: alice, Now: now})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}

	mdZip := makeZipBytes(t, map[string][]byte{
		"docs/home.md":    []byte("# Home\nSee [Guide](./guide.md) and ![Img](../assets/pic.png)\n"),
		"docs/guide.md":   []byte("# Guide\nBack to [Home](./home.md)\n"),
		"assets/pic.png":  []byte("\x89PNG\r\n\x1a\npic"),
	})
	mdBlob, err := f.blobs.PutBytes(ctx, mdZip, "application/zip", "alice", now)
	if err != nil {
		t.Fatalf("PutBytes mdZip: %v", err)
	}

	// Negative control 1: importEnabled=false blocks creation.
	f.cfg.set("library.spaces", map[string]any{"importEnabled": false})
	if _, err := f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatMarkdownZip, BlobHash: mdBlob.SHA256, Filename: "docs.zip", Actor: alice, Now: now + 1,
	}); !errors.Is(err, api.ErrImportDisabled) {
		t.Fatalf("expected ErrImportDisabled when importEnabled=false, got %v", err)
	}
	f.cfg.set("library.spaces", map[string]any{"importEnabled": true})

	// Negative control 2: caller lacking create+edit rejected with ErrForbidden.
	if _, err := f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatMarkdownZip, BlobHash: mdBlob.SHA256, Filename: "docs.zip", Actor: readerOnly, Now: now + 1,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for reader without create+edit, got %v", err)
	}

	// Create Markdown ZIP import job & verify enqueue + blobs.uses protection!
	job1, err := f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatMarkdownZip, BlobHash: mdBlob.SHA256, Filename: "docs.zip", ConflictPolicy: api.ImportConflictRename, Actor: alice, Now: now + 2,
	})
	if err != nil {
		t.Fatalf("CreateImportJob md: %v", err)
	}
	if job1.Status != api.ImportStatusQueued || job1.JobID == "" || len(f.enqueuer.enqueued) != 1 || f.enqueuer.enqueued[0].Kind != JobKindKBImport {
		t.Fatalf("unexpected enqueued import job: job=%+v enqueued=%+v", job1, f.enqueuer.enqueued)
	}
	refs, err := f.ops.ReferencedBlobHashes(ctx)
	if err != nil {
		t.Fatalf("ReferencedBlobHashes: %v", err)
	}
	if _, ok := refs[mdBlob.SHA256]; !ok {
		t.Fatalf("expected active import sourceBlobHash protected in ReferencedBlobHashes")
	}

	// Execute via maintenanceOps.RunImportJob (same path asyncworker uses!) and verify heartbeats, nodes, links, events!
	var heartbeats []string
	rep, err := f.ops.RunImportJob(ctx, f.enqueuer.enqueued[0].Payload, func(_ context.Context, pct int, stage string) error {
		heartbeats = append(heartbeats, fmt.Sprintf("%d:%s", pct, stage))
		return nil
	})
	if err != nil {
		t.Fatalf("RunImportJob markdown_zip: %v", err)
	}
	if rep.CreatedFolders != 2 || rep.CreatedDocs != 2 || rep.CreatedAssets != 1 || rep.RewrittenLinks != 3 {
		t.Fatalf("unexpected markdown_zip import report: %+v", rep)
	}
	if len(heartbeats) < 4 {
		t.Fatalf("expected multiple stage heartbeats, got %v", heartbeats)
	}
	finished, err := f.st.GetImportJob(ctx, sp.SpaceID, job1.ImportID, alice)
	if err != nil || finished.Status != api.ImportStatusSucceeded || finished.ProgressPct != 100 {
		t.Fatalf("unexpected finished import job: %+v err=%v", finished, err)
	}
	// Verify rewritten links in stored home.md AND kb_node_links backlinks!
	treeRoot, _, err := f.st.ListTree(ctx, sp.SpaceID, "", "", alice, 1, 50)
	if err != nil {
		t.Fatalf("ListTree root: %v", err)
	}
	var docsFolderID string
	for _, n := range treeRoot {
		if n.Name == "docs" && n.Kind == api.NodeKindFolder {
			docsFolderID = n.NodeID
		}
	}
	if docsFolderID == "" {
		t.Fatalf("expected 'docs' folder in root, got %+v", treeRoot)
	}
	docNodes, _, err := f.st.ListTree(ctx, sp.SpaceID, docsFolderID, "", alice, 1, 50)
	if err != nil || len(docNodes) != 2 {
		t.Fatalf("expected 2 docs in docs/, got %+v err=%v", docNodes, err)
	}
	var homeNodeID, guideNodeID string
	for _, n := range docNodes {
		if n.Name == "home.md" {
			homeNodeID = n.NodeID
		} else if n.Name == "guide.md" {
			guideNodeID = n.NodeID
		}
	}
	homeTxt, err := f.st.ReadTextContent(ctx, sp.SpaceID, homeNodeID, nil, alice)
	if err != nil {
		t.Fatalf("ReadTextContent home.md: %v", err)
	}
	if !strings.Contains(homeTxt.Content, "kanri-node://"+guideNodeID) {
		t.Fatalf("expected home.md link rewritten to kanri-node://%s, got:\n%s", guideNodeID, homeTxt.Content)
	}
	backlinks, err := f.st.ListBacklinks(ctx, sp.SpaceID, guideNodeID, alice)
	if err != nil || len(backlinks) != 1 || backlinks[0].SourceNodeID != homeNodeID {
		t.Fatalf("expected kb_node_links backlink from home.md -> guide.md, got %+v err=%v", backlinks, err)
	}
	// Verify node.created domain events emitted for full-text search indexing!
	var createdEvents int
	for _, ev := range f.events.events {
		if ev.Type == "node.created" {
			createdEvents++
		}
	}
	if createdEvents < 3 {
		t.Fatalf("expected >=3 node.created domain events, got %d", createdEvents)
	}

	// Re-import with conflictPolicy=skip and conflictPolicy=overwrite!
	jobSkip, err := f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatMarkdownZip, BlobHash: mdBlob.SHA256, Filename: "docs-skip.zip", ConflictPolicy: api.ImportConflictSkip, Actor: alice, Now: now + 20,
	})
	if err != nil {
		t.Fatalf("CreateImportJob skip: %v", err)
	}
	repSkip, err := f.ops.RunImportJob(ctx, f.enqueuer.enqueued[len(f.enqueuer.enqueued)-1].Payload, nil)
	if err != nil {
		t.Fatalf("RunImportJob skip: %v", err)
	}
	if repSkip.SkippedItems != 3 || repSkip.CreatedDocs != 0 || repSkip.CreatedAssets != 0 {
		t.Fatalf("expected skip policy to skip 3 existing files, got %+v (job=%s)", repSkip, jobSkip.ImportID)
	}
	jobOverwrite, err := f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatMarkdownZip, BlobHash: mdBlob.SHA256, Filename: "docs-overwrite.zip", ConflictPolicy: api.ImportConflictOverwrite, Actor: alice, Now: now + 22,
	})
	if err != nil {
		t.Fatalf("CreateImportJob overwrite: %v", err)
	}
	repOver, err := f.ops.RunImportJob(ctx, f.enqueuer.enqueued[len(f.enqueuer.enqueued)-1].Payload, nil)
	if err != nil || repOver.CreatedDocs != 2 || repOver.CreatedAssets != 1 {
		t.Fatalf("expected overwrite policy to update existing docs/assets, got %+v err=%v (job=%s)", repOver, err, jobOverwrite.ImportID)
	}

	// Run Confluence XML and Notion ZIP through the full worker pipeline too!
	confXML := `<?xml version="1.0" encoding="UTF-8"?><hibernate-generic>
	  <object class="Page" package="com.atlassian.confluence.pages"><id name="id">10</id><property name="title">Conf Home</property><property name="contentStatus">current</property></object>
	  <object class="BodyContent" package="com.atlassian.confluence.core"><id name="id">20</id><property name="content" class="Page"><id name="id">10</id></property><property name="body">&lt;p&gt;Hello Confluence &lt;ac:image&gt;&lt;ri:attachment ri:filename="c.png"/&gt;&lt;/ac:image&gt;&lt;/p&gt;</property></object>
	  <object class="Attachment" package="com.atlassian.confluence.pages"><id name="id">30</id><property name="title">c.png</property><property name="mediaType">image/png</property><property name="containerContent" class="Page"><id name="id">10</id></property></object>
	</hibernate-generic>`
	confZip := makeZipBytes(t, map[string][]byte{
		"entities.xml":        []byte(confXML),
		"attachments/10/30/1": []byte("\x89PNG\r\n\x1a\nc"),
	})
	confBlob, _ := f.blobs.PutBytes(ctx, confZip, "application/zip", "alice", now+30)
	_, err = f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatConfluence, BlobHash: confBlob.SHA256, Filename: "conf.zip", Actor: alice, Now: now + 31,
	})
	if err != nil {
		t.Fatalf("CreateImportJob confluence: %v", err)
	}
	repConf, err := f.ops.RunImportJob(ctx, f.enqueuer.enqueued[len(f.enqueuer.enqueued)-1].Payload, nil)
	if err != nil || repConf.CreatedDocs != 1 || repConf.CreatedAssets != 1 || repConf.RewrittenLinks != 1 {
		t.Fatalf("unexpected confluence pipeline report: %+v err=%v", repConf, err)
	}

	notionInner := makeZipBytes(t, map[string][]byte{
		"Notion Note aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.md": []byte("# Notion\nCheck [Table](Tasks%20bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.csv)\n"),
		"Tasks bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.csv":      []byte("Item,Done\nA,Yes\n"),
	})
	notionZip := makeZipBytes(t, map[string][]byte{"Export-1.zip": notionInner})
	notionBlob, _ := f.blobs.PutBytes(ctx, notionZip, "application/zip", "alice", now+40)
	_, err = f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatNotion, BlobHash: notionBlob.SHA256, Filename: "notion.zip", Actor: alice, Now: now + 41,
	})
	if err != nil {
		t.Fatalf("CreateImportJob notion: %v", err)
	}
	repNotion, err := f.ops.RunImportJob(ctx, f.enqueuer.enqueued[len(f.enqueuer.enqueued)-1].Payload, nil)
	if err != nil || repNotion.CreatedDocs != 2 || repNotion.RewrittenLinks != 1 {
		t.Fatalf("unexpected notion pipeline report: %+v err=%v", repNotion, err)
	}

	// Cancel a queued import job.
	jobCancel, err := f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatMarkdownZip, BlobHash: mdBlob.SHA256, Filename: "cancel-me.zip", Actor: alice, Now: now + 50,
	})
	if err != nil {
		t.Fatalf("CreateImportJob cancel: %v", err)
	}
	canceled, err := f.st.CancelImportJob(ctx, sp.SpaceID, jobCancel.ImportID, alice, now+51)
	if err != nil || canceled.Status != api.ImportStatusCanceled {
		t.Fatalf("expected canceled status, got %+v err=%v", canceled, err)
	}

	// Negative control: Zip-Slip archive fails job cleanly and records error.
	evilZip := makeZipBytes(t, map[string][]byte{"../escape.md": []byte("evil")})
	evilBlob, _ := f.blobs.PutBytes(ctx, evilZip, "application/zip", "alice", now+60)
	jobEvil, err := f.st.CreateImportJob(ctx, api.CreateImportJobInput{
		SpaceID: sp.SpaceID, Format: api.ImportFormatMarkdownZip, BlobHash: evilBlob.SHA256, Filename: "evil.zip", Actor: alice, Now: now + 61,
	})
	if err != nil {
		t.Fatalf("CreateImportJob evil: %v", err)
	}
	if _, err := f.ops.RunImportJob(ctx, f.enqueuer.enqueued[len(f.enqueuer.enqueued)-1].Payload, nil); err == nil {
		t.Fatalf("expected Zip-Slip archive import to fail")
	}
	failedJob, err := f.st.GetImportJob(ctx, sp.SpaceID, jobEvil.ImportID, alice)
	if err != nil || failedJob.Status != api.ImportStatusFailed || len(failedJob.Report.Errors) == 0 {
		t.Fatalf("expected failed import job with error report, got %+v err=%v", failedJob, err)
	}

	// ListImportJobs returns all jobs in space.
	listJobs, totalJobs, err := f.st.ListImportJobs(ctx, sp.SpaceID, alice, 1, 20)
	if err != nil || totalJobs != 7 || len(listJobs) != 7 {
		t.Fatalf("expected 7 import jobs listed, got total=%d len=%d err=%v", totalJobs, len(listJobs), err)
	}
}

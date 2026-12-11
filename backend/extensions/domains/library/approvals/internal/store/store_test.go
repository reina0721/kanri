package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/api"
)

type stubApprovalACL struct {
	caps map[string][]string
}

func (a stubApprovalACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	return ACLDecision{Capabilities: a.caps[in.AccountID]}, nil
}

type stubApprovalMeta struct{}

func (stubApprovalMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	return NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID, Name: "spec.md", CurrentVersionNo: 1}, nil
}

func (stubApprovalMeta) GetSpaceBrief(_ context.Context, spaceID string) (SpaceBrief, error) {
	return SpaceBrief{Exists: true, SpaceID: spaceID, Name: "Space " + spaceID}, nil
}

type stubApprovalBlobs struct{}

func (stubApprovalBlobs) GetBlob(_ context.Context, sha string) (BlobInfo, bool, error) {
	return BlobInfo{SHA256: sha, SizeBytes: 12, MIMEType: "text/markdown"}, true, nil
}
func (stubApprovalBlobs) PutBytes(_ context.Context, data []byte, mt, _ string, now int64) (BlobInfo, error) {
	return BlobInfo{SHA256: "blobhash-1", SizeBytes: int64(len(data)), MIMEType: mt, CreatedAt: now}, nil
}
func (stubApprovalBlobs) ReadBounded(_ context.Context, _ string, _ int64) ([]byte, BlobInfo, error) {
	return []byte("draft"), BlobInfo{SHA256: "blobhash-1", SizeBytes: 5}, nil
}

type stubApprovalVersionWriter struct {
	calls atomic.Int32
	delay time.Duration
	err   error
}

func (w *stubApprovalVersionWriter) CommitFileVersion(_ context.Context, in CommitFileInput) (CommitFileResult, error) {
	if w.delay > 0 {
		time.Sleep(w.delay)
	}
	n := w.calls.Add(1)
	if w.err != nil {
		return CommitFileResult{}, w.err
	}
	return CommitFileResult{SpaceID: in.SpaceID, NodeID: in.NodeID, VersionNo: int64(n) + 1, RevisionNo: int64(n)}, nil
}

type rawCfgJSON string

func (r rawCfgJSON) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	return []byte(r), 1, true, nil
}

func TestApprovalsReviewerAuthorizationAndDelegation(t *testing.T) {
	db := memstore.New("approvals-auth")
	vw := &stubApprovalVersionWriter{}
	acl := stubApprovalACL{caps: map[string][]string{
		"author":   {capBrowse, capEdit},
		"reviewer": {capBrowse},
		"manager":  {capBrowse, capManageACL},
		"outsider": {},
	}}
	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           acl,
		Metadata:      stubApprovalMeta{},
		Blobs:         stubApprovalBlobs{},
		VersionWriter: vw,
	})
	now := int64(1_700_000_000_000)
	text := "updated doc"
	req, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID:            "sp1",
		NodeID:             "n1",
		InlineText:         &text,
		ReviewerAccountIDs: []string{"reviewer"},
		Actor:              api.Actor{AccountID: "author"},
		Now:                now,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Undesignated manager is blocked by default when enforceDesignatedReviewers=true & allowStageDelegation=false.
	if _, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "manager"}, Now: now + 1000,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("undesignated manager approve = %v, want ErrForbidden", err)
	}
	// Outsider with no space access is blocked.
	if _, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "outsider"}, Now: now + 1000,
	}); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("outsider approve = %v, want ErrForbidden", err)
	}
	// Designated reviewer (even without manage_acl) succeeds!
	approved, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, ReviewNote: "LGTM", Actor: api.Actor{AccountID: "reviewer"}, Now: now + 2000,
	})
	if err != nil || approved.Status != api.StatusApproved || vw.calls.Load() != 1 {
		t.Fatalf("designated reviewer approve = %+v, err=%v, commits=%d", approved, err, vw.calls.Load())
	}

	// With allowStageDelegation=true, an undesignated manager CAN approve.
	stDelegated := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           acl,
		Metadata:      stubApprovalMeta{},
		Blobs:         stubApprovalBlobs{},
		VersionWriter: vw,
		RuntimeCfg:    rawCfgJSON(`{"enabled":true,"enforceDesignatedReviewers":true,"allowStageDelegation":true}`),
	})
	req2, err := stDelegated.Submit(t.Context(), api.SubmitInput{
		SpaceID:            "sp1",
		NodeID:             "n1",
		InlineText:         &text,
		ReviewerAccountIDs: []string{"reviewer"},
		Actor:              api.Actor{AccountID: "author"},
		Now:                now + 3000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := stDelegated.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req2.RequestID, Actor: api.Actor{AccountID: "manager"}, Now: now + 4000,
	}); err != nil || res.Status != api.StatusApproved {
		t.Fatalf("delegated manager approve = %+v, err=%v", res, err)
	}
}

func TestApprovalsConcurrentDoubleApprovePublishesOnce(t *testing.T) {
	db := memstore.New("approvals-race")
	vw := &stubApprovalVersionWriter{delay: 15 * time.Millisecond}
	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           stubApprovalACL{caps: map[string][]string{"author": {capEdit}}},
		Metadata:      stubApprovalMeta{},
		Blobs:         stubApprovalBlobs{},
		VersionWriter: vw,
	})
	now := int64(1_700_000_000_000)
	text := "v2"
	req, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID:    "sp1",
		NodeID:     "n1",
		InlineText: &text,
		Actor:      api.Actor{AccountID: "author"},
		Now:        now,
	})
	if err != nil {
		t.Fatal(err)
	}

	const contenders = 12
	var wins atomic.Int32
	var decided atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		id := "admin-" + string(rune('a'+i))
		go func() {
			defer wg.Done()
			<-start
			_, err := st.Approve(t.Context(), api.DecisionInput{
				SpaceID:   "sp1",
				RequestID: req.RequestID,
				Actor:     api.Actor{AccountID: id, SuperAdmin: true},
				Now:       now + 1000,
			})
			if err == nil {
				wins.Add(1)
			} else if errors.Is(err, api.ErrAlreadyDecided) {
				decided.Add(1)
			} else {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if wins.Load() != 1 || decided.Load() != contenders-1 || vw.calls.Load() != 1 {
		t.Fatalf("race wins=%d alreadyDecided=%d commitCalls=%d; want 1, %d, 1", wins.Load(), decided.Load(), vw.calls.Load(), contenders-1)
	}
}

func TestApprovalsQuorumAndCompensationOnConflict(t *testing.T) {
	db := memstore.New("approvals-quorum")
	vw := &stubApprovalVersionWriter{err: errors.New("version conflict")}
	acl := stubApprovalACL{caps: map[string][]string{
		"author": {capBrowse, capEdit},
		"rev1":   {capBrowse},
		"rev2":   {capBrowse},
	}}
	st := New(Deps{
		Handle:        memstore.NewRouter(db, nil).For(OwnerID),
		ACL:           acl,
		Metadata:      stubApprovalMeta{},
		Blobs:         stubApprovalBlobs{},
		VersionWriter: vw,
	})
	now := int64(1_700_000_000_000)
	text := "quorum doc"
	req, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID:            "sp1",
		NodeID:             "n1",
		InlineText:         &text,
		ReviewerAccountIDs: []string{"rev1", "rev2"},
		RequiredApprovals:  2,
		Actor:              api.Actor{AccountID: "author"},
		Now:                now,
	})
	if err != nil || req.RequiredApprovals != 2 {
		t.Fatalf("Submit = %+v, %v", req, err)
	}

	// First reviewer votes: stays pending, does not publish yet.
	step1, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, ReviewNote: "ok1", Actor: api.Actor{AccountID: "rev1"}, Now: now + 1000,
	})
	if err != nil || step1.Status != api.StatusPending || len(step1.Approvals) != 1 || vw.calls.Load() != 0 {
		t.Fatalf("step1 = %+v, err=%v, commits=%d", step1, err, vw.calls.Load())
	}
	// Duplicate vote by rev1 is rejected.
	if _, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, Actor: api.Actor{AccountID: "rev1"}, Now: now + 1500,
	}); !errors.Is(err, api.ErrAlreadyDecided) {
		t.Fatalf("duplicate vote = %v, want ErrAlreadyDecided", err)
	}
	// Second reviewer reaches quorum, but CommitFileVersion fails with conflict -> compensates back to pending!
	if _, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, ReviewNote: "ok2", Actor: api.Actor{AccountID: "rev2"}, Now: now + 2000,
	}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("conflict publish = %v, want ErrConflict", err)
	}
	afterFail, err := st.Get(t.Context(), "sp1", req.RequestID, api.Actor{AccountID: "author"})
	if err != nil || afterFail.Status != api.StatusPending || len(afterFail.Approvals) != 1 {
		t.Fatalf("compensated state = %+v, err=%v; want pending with 1 preserved vote", afterFail, err)
	}

	// Clear conflict error and retry rev2 -> publishes cleanly!
	vw.err = nil
	final, err := st.Approve(t.Context(), api.DecisionInput{
		SpaceID: "sp1", RequestID: req.RequestID, ReviewNote: "ok2-retry", Actor: api.Actor{AccountID: "rev2"}, Now: now + 3000,
	})
	if err != nil || final.Status != api.StatusApproved || len(final.Approvals) != 2 {
		t.Fatalf("final approve = %+v, err=%v", final, err)
	}
}

func TestApprovalsSchemaIndexesIncludeReviewersAndDecidedAt(t *testing.T) {
	specs := Schemas()
	if len(specs) != 1 || specs[0].Collection != colRequests {
		t.Fatalf("unexpected schemas: %+v", specs)
	}
	var hasRev, hasAllRev, hasDecided bool
	for _, idx := range specs[0].Indexes {
		if idx.Multikey && len(idx.Keys) == 1 && idx.Keys[0].Field == "reviewerAccountIds" {
			hasRev = true
		}
		if idx.Multikey && len(idx.Keys) == 1 && idx.Keys[0].Field == "allReviewerAccountIds" {
			hasAllRev = true
		}
		for _, k := range idx.Keys {
			if k.Field == "decidedAt" {
				hasDecided = true
			}
		}
	}
	if !hasRev || !hasAllRev || !hasDecided {
		t.Fatalf("missing required indexes: reviewerAccountIds=%v allReviewerAccountIds=%v decidedAt=%v", hasRev, hasAllRev, hasDecided)
	}
}

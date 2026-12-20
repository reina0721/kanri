package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type shareFixture struct {
	*Store
	st      *memstore.Store
	owner   api.Actor
	content map[string][]byte
	denied  map[string]bool
}
type shareTestBlobs struct {
	BlobStore
	content map[string][]byte
}

func (b shareTestBlobs) GetBlob(_ context.Context, hash string) (BlobInfo, bool, error) {
	data, ok := b.content[hash]
	return BlobInfo{SHA256: hash, SizeBytes: int64(len(data)), MIMEType: "text/markdown"}, ok, nil
}
func (b shareTestBlobs) ReadBounded(_ context.Context, hash string, _ int64) ([]byte, BlobInfo, error) {
	return b.content[hash], BlobInfo{}, nil
}

type shareTestACL struct {
	ACLEvaluator
	denied map[string]bool
}

func (a shareTestACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	if in.AccountID != "owner" || a.denied[in.NodeID] {
		return ACLDecision{}, nil
	}
	return ACLDecision{Capabilities: []string{capEdit, capManageACL, capPreview, capShare, capBrowse, capDownload}}, nil
}
func (a shareTestACL) EvaluateBatch(ctx context.Context, space, account string, super bool, targets []ACLNodeTarget) (map[string]ACLDecision, error) {
	result := map[string]ACLDecision{}
	for _, n := range targets {
		result[n.NodeID], _ = a.Evaluate(ctx, ACLEvaluateInput{AccountID: account, NodeID: n.NodeID})
	}
	return result, nil
}

type shareTestAccounts struct{}

func (shareTestAccounts) BatchStatusByAccountIDs(context.Context, []string) (map[string]shareAccountStatus, error) {
	return map[string]shareAccountStatus{"owner": {AccountID: "owner", LifecycleState: "active"}}, nil
}

type shareTestGrants struct{}

func (shareTestGrants) IssueShareStream(_ context.Context, in ShareStreamInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/" + in.Action + "/" + in.NodeID, ExpiresAt: time.Now().Add(in.TTL).UnixMilli()}, nil
}

type shareTestBlobGrants struct {
	BlobGrants
}

func (shareTestBlobGrants) IssuePreviewGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/preview/" + in.SHA256, ExpiresAt: time.Now().Add(in.TTL).UnixMilli()}, nil
}
func (shareTestBlobGrants) IssueDownloadGrant(_ context.Context, in StreamGrantInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/download/" + in.SHA256, ExpiresAt: time.Now().Add(in.TTL).UnixMilli()}, nil
}

func newShareFixture(t *testing.T) *shareFixture {
	t.Helper()
	db := memstore.New("share")
	router := memstore.NewRouter(db, nil)
	content := map[string][]byte{"body": []byte("![image](kanri-node://space/image) [archive](kanri-node://space/archive)")}
	denied := map[string]bool{}
	s := New(router, shareTestBlobs{content: content}, shareTestBlobGrants{}, shareTestACL{denied: denied}, nil, nil, nil)
	s.SetExtensions(Extensions{SharePolicy: defaultTestSharePolicy, ShareGrants: shareTestGrants{}, ShareAccounts: shareTestAccounts{}})
	if err := Descriptor().Prepare(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := db.Collection(colSpaces).Insert(t.Context(), spaceDoc{SpaceID: "space", Slug: "space", Name: "Test Space"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []nodeDoc{
		{NodeID: "doc", Name: "doc.md", PreviewKind: "markdown", BlobHash: "body"},
		{NodeID: "image", Name: "photo.png", PreviewKind: "image", BlobHash: "photo"},
		{NodeID: "archive", Name: "data.zip", PreviewKind: "binary", BlobHash: "archive"},
		{NodeID: "outside", Name: "hidden.png", PreviewKind: "image", BlobHash: "photo"},
	} {
		n.SpaceID = "space"
		n.Kind = api.NodeKindFile
		n.Active = true
		n.CurrentVersionNo = 1
		n.NormalizedName = n.Name
		if err := db.Collection(colNodes).Insert(t.Context(), n); err != nil {
			t.Fatal(err)
		}
	}
	return &shareFixture{Store: s, st: db, content: content, denied: denied, owner: api.Actor{AccountID: "owner"}}
}
func (f *shareFixture) create(t *testing.T, maxViews int64, mode string) (api.ShareLink, string) {
	t.Helper()
	sh, token, err := f.CreateShare(t.Context(), api.CreateShareInput{SpaceID: "space", NodeID: "doc", Mode: mode, AccessScope: api.ShareScopePublic, DocumentVersionNo: 1, AttachmentNodeIDs: []string{"image", "archive"}, Actor: f.owner, Now: time.Now().UnixMilli(), MaxViews: maxViews})
	if err != nil {
		t.Fatal(err)
	}
	return sh, token
}
func (f *shareFixture) updateNode(t *testing.T, id string, upd datastore.Update) {
	t.Helper()
	if _, err := f.st.Collection(colNodes).UpdateOne(t.Context(), datastore.Eq("nodeId", id), upd); err != nil {
		t.Fatal(err)
	}
}
func TestExplicitShareAttachmentLifecycle(t *testing.T) {
	f := newShareFixture(t)
	ctx := t.Context()
	now := time.Now().UnixMilli()
	sh, token := f.create(t, 1, api.ShareModePreviewOnly)
	visitor := api.Actor{ShareAdmission: api.ShareAdmission{VisitorToken: "visitor", OpeningID: "opening"}}
	first, err := f.AccessShare(ctx, token, "", visitor, now)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := f.AccessShare(ctx, token, "", visitor, now)
	if err != nil || retry.ViewToken != first.ViewToken {
		t.Fatalf("retry: %+v %v", retry, err)
	}
	visitor.ShareAdmission.ViewToken = first.ViewToken
	root, err := f.AccessShareNode(ctx, token, "", "doc", visitor, now)
	if err != nil || root.PreviewURL == "" {
		t.Fatalf("root: %+v %v", root, err)
	}
	archive, err := f.AccessShareNode(ctx, token, "", "archive", visitor, now)
	if err != nil || archive.DownloadURL != "" || archive.PreviewURL != "" {
		t.Fatalf("archive: %+v %v", archive, err)
	}
	if _, err := f.AccessShareNode(ctx, token, "", "outside", visitor, now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unselected %v", err)
	}
	check := api.ShareStreamCheck{ShareID: sh.ShareID, ViewID: hashShareToken(first.ViewToken), NodeID: "image", Filename: "photo.png", Action: "preview", SHA256: "photo", VisitorToken: "visitor", VersionNo: 1, ShareRevision: sh.Revision}
	if err := f.AuthorizeShareStream(ctx, check); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*api.ShareStreamCheck){func(c *api.ShareStreamCheck) { c.VisitorToken = "other" }, func(c *api.ShareStreamCheck) { c.SessionID = "other" }, func(c *api.ShareStreamCheck) { c.Action = "download" }, func(c *api.ShareStreamCheck) { c.NodeID = "outside" }} {
		copy := check
		change(&copy)
		if err := f.AuthorizeShareStream(ctx, copy); err == nil {
			t.Fatalf("unexpected authorization: %+v", copy)
		}
	}
	f.updateNode(t, "image", datastore.NewUpdate().Set("name", "sheet.xlsx"))
	if err := f.AuthorizeShareStream(ctx, check); err == nil {
		t.Fatal("raw ticket accepted for Office")
	}
	office := check
	office.Filename = "sheet.xlsx"
	office.RequireConversion = true
	if err := f.AuthorizeShareStream(ctx, office); err != nil {
		t.Fatal(err)
	}
	f.updateNode(t, "image", datastore.NewUpdate().Set("name", "photo.png"))
	f.updateNode(t, "image", datastore.NewUpdate().Set("parentId", "moved").Set("name", "moved.png"))
	if err := f.AuthorizeShareStream(ctx, check); err == nil {
		t.Fatal("old presentation after rename")
	}
	if _, err := f.AccessShareNode(ctx, token, "", "image", visitor, now); err != nil {
		t.Fatalf("renamed attachment not accessible: %v", err)
	}
	check.Filename = "moved.png"
	if err := f.AuthorizeShareStream(ctx, check); err != nil {
		t.Fatal(err)
	}
	f.denied["image"] = true
	if err := f.AuthorizeShareStream(ctx, check); err == nil {
		t.Fatal("moved node ACL ignored")
	}
	delete(f.denied, "image")
	f.content["empty"] = []byte("no references")
	save := func(hash string) {
		t.Helper()
		if _, err := f.UpdateFileContent(ctx, api.UpdateFileContentInput{Actor: f.owner, SpaceID: "space", NodeID: "doc", BlobHash: hash, Now: now}); err != nil {
			t.Fatal(err)
		}
	}
	save("empty")
	if err := f.AuthorizeShareStream(ctx, check); err == nil {
		t.Fatal("removed reference remains visible")
	}
	save("body")
	if _, err := f.AccessShareNode(ctx, token, "", "image", visitor, now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("restoring a reference implicitly shared it: %v", err)
	}
	rows, _, err := f.ListNodeShares(ctx, "space", "doc", f.owner, 1, 20)
	if err != nil || len(rows) != 1 || len(rows[0].AttachmentNodeIDs) != 0 {
		t.Fatalf("persistent selection: %+v %v", rows, err)
	}
	_, err = f.SetShareAttachments(ctx, "space", sh.ShareID, []string{"image"}, 3, sh.Revision, f.owner)
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	added, err := f.SetShareAttachments(ctx, "space", sh.ShareID, []string{"image"}, 3, rows[0].Revision, f.owner)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.AuthorizeShareStream(ctx, check); err == nil {
		t.Fatal("old stream resurrected")
	}
	check.ShareRevision = added.Revision
	if err = f.AuthorizeShareStream(ctx, check); err != nil {
		t.Fatal(err)
	}
	f.updateNode(t, "image", datastore.NewUpdate().Inc("shareEpoch", int64(1)).Set("deletedAt", now))
	if err := f.AuthorizeShareStream(ctx, check); err == nil {
		t.Fatal("trash exposed")
	}
	f.updateNode(t, "image", datastore.NewUpdate().Unset("deletedAt"))
	if err := f.AuthorizeShareStream(ctx, check); err == nil {
		t.Fatal("restored attachment implicitly shared")
	}
	rows, _, err = f.ListNodeShares(ctx, "space", "doc", f.owner, 1, 20)
	if err != nil || len(rows) != 1 || len(rows[0].AttachmentNodeIDs) != 0 {
		t.Fatalf("recycled attachment appeared approved: %+v %v", rows, err)
	}
	readmitted, err := f.SetShareAttachments(ctx, "space", sh.ShareID, []string{"image"}, 3, rows[0].Revision, f.owner)
	if err != nil {
		t.Fatal(err)
	}
	check.ShareRevision = readmitted.Revision
	if err = f.AuthorizeShareStream(ctx, check); err != nil {
		t.Fatalf("explicitly re-approved restored attachment: %v", err)
	}
	if err = f.RevokeShare(ctx, "space", sh.ShareID, f.owner, now); err != nil {
		t.Fatal(err)
	}
	if err = f.AuthorizeShareStream(ctx, check); !errors.Is(err, api.ErrShareExpired) {
		t.Fatalf("revoked: %v", err)
	}
}

func TestLastShareViewAtomic(t *testing.T) {
	f := newShareFixture(t)
	_, token := f.create(t, 1, api.ShareModePreviewAndDL)
	start := make(chan struct{})
	var wg sync.WaitGroup
	result := make(chan error, 8)
	for i := range cap(result) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := f.AccessShare(t.Context(), token, "", api.Actor{ShareAdmission: api.ShareAdmission{VisitorToken: fmt.Sprint(i), OpeningID: "open"}}, time.Now().UnixMilli())
			result <- err
		}()
	}
	close(start)
	wg.Wait()
	close(result)
	winners := 0
	for e := range result {
		if e == nil {
			winners++
		} else if !errors.Is(e, api.ErrShareExpired) {
			t.Fatal(e)
		}
	}
	if winners != 1 {
		t.Fatalf("admitted %d independent views", winners)
	}
}

func TestAttachmentCandidatesAndSelection(t *testing.T) {
	f := newShareFixture(t)
	f.content["body"] = []byte("![image][ref]\n\n[ref]: kanri-node://space/image\n\n`[zip](kanri-node://space/archive)`\n\n[other](kanri-node://other/outside)")
	version, items, err := f.ShareAttachmentCandidates(t.Context(), "space", "doc", f.owner)
	if err != nil || version != 1 || len(items) != 1 || items[0].NodeID != "image" {
		t.Fatalf("%d %+v %v", version, items, err)
	}
	for _, ids := range [][]string{{"archive"}, {"outside"}, {"image", "image"}} {
		_, _, err := f.CreateShare(t.Context(), api.CreateShareInput{Actor: f.owner, SpaceID: "space", NodeID: "doc", DocumentVersionNo: 1, AttachmentNodeIDs: ids})
		if !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("selection %v: %v", ids, err)
		}
	}
	f.denied["image"] = true
	_, items, err = f.ShareAttachmentCandidates(t.Context(), "space", "doc", f.owner)
	if err != nil || len(items) != 0 {
		t.Fatalf("invisible: %+v %v", items, err)
	}
	_, _, err = f.CreateShare(t.Context(), api.CreateShareInput{Actor: f.owner, SpaceID: "space", NodeID: "doc", DocumentVersionNo: 1, AttachmentNodeIDs: []string{"image"}})
	if !slices.Contains([]error{api.ErrForbidden, api.ErrNotFound}, err) {
		t.Fatalf("unauthorized publication: %v", err)
	}
}

func TestAttachmentURIStrictGrammar(t *testing.T) {
	body := []byte("[ok](kanri-node://Sp-1/A_b-9) [encoded](kanri-node://Sp-1/A%5fb) [dot](kanri-node://Sp-1/foo.bar) [query](kanri-node://Sp-1/fo?o) [nested](kanri-node://Sp-1/f/o) [wrong](kanri-node://Sp-2/a) [fragment](kanri-node://Sp-1/a#b) [unicode](kanri-node://Sp-1/测试)")
	if got := referencedAttachmentIDs(body, "Sp-1"); !slices.Equal(got, []string{"A_b-9"}) {
		t.Fatal(got)
	}
}

type rejectShareGrants struct{}

func (rejectShareGrants) IssueShareStream(context.Context, ShareStreamInput) (PresignedGrant, error) {
	return PresignedGrant{}, datastore.ErrUnavailable
}

func TestFailedShareOpeningLeavesFinalViewAvailable(t *testing.T) {
	f := newShareFixture(t)
	_, token := f.create(t, 1, api.ShareModePreviewOnly)
	ctx := t.Context()
	now := time.Now().UnixMilli()
	viewer := api.Actor{ShareAdmission: api.ShareAdmission{VisitorToken: "visitor", OpeningID: "invalid"}}
	if _, err := f.AccessShareNode(ctx, token, "", "outside", viewer, now); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unselected node: %v", err)
	}
	if _, _, err := f.ListShareTree(ctx, token, "", "doc", viewer, now, 1, 10); !errors.Is(err, api.ErrNotAFolder) {
		t.Fatalf("invalid tree: %v", err)
	}
	unscoped := viewer
	unscoped.SessionID = "pat:reader"
	unscoped.HasScope = func(string) bool { return false }
	if _, err := f.AccessShare(ctx, token, "", unscoped, now); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("PAT without preview scope: %v", err)
	}
	f.shareGrants = rejectShareGrants{}
	if _, err := f.AccessShare(ctx, token, "", viewer, now); !errors.Is(err, datastore.ErrUnavailable) {
		t.Fatalf("failed signing: %v", err)
	}
	f.shareGrants = shareTestGrants{}
	viewer.ShareAdmission.OpeningID = "valid"
	if _, err := f.AccessShare(ctx, token, "", viewer, now); err != nil {
		t.Fatalf("final view lost: %v", err)
	}
	viewer.ShareAdmission.OpeningID = "exhausted"
	if _, err := f.AccessShare(ctx, token, "", viewer, now); !errors.Is(err, api.ErrShareExpired) {
		t.Fatalf("quota was not consumed: %v", err)
	}
}

type sharePolicyStub SharePolicy

func (p sharePolicyStub) SharePolicy(context.Context) (SharePolicy, error) {
	return SharePolicy(p), nil
}

var defaultTestSharePolicy = sharePolicyStub{AllowPublicShares: true, AllowShareAttachments: true, ViewTTL: 30 * time.Minute}

type shareNodeDLP struct {
	DLPEvaluator
	allow     bool
	steppedUp bool
}

func (d shareNodeDLP) CheckDownloadIP(_ context.Context, _ string, cidrs []string) DLPCheckIPResult {
	return DLPCheckIPResult{Allowed: d.allow || len(cidrs) == 0}
}
func (d shareNodeDLP) RequireStepUpOnSensitiveDownload(context.Context) bool { return true }
func (d shareNodeDLP) CheckStepUp(_ context.Context, account, session, scope, target string) (DLPStepUpStatus, error) {
	return DLPStepUpStatus{Verified: d.steppedUp && account == "viewer" && session == "session" && scope == "download" && target == "image"}, nil
}

type shareNodePolicy struct{}

func (shareNodePolicy) EffectiveNodePolicy(_ context.Context, _, id string, _ []string) (EffectiveNodePolicy, error) {
	if id == "image" {
		return EffectiveNodePolicy{RequireStepUp2FA: true, AllowedCIDRs: []string{"192.0.2.0/24"}}, nil
	}
	return EffectiveNodePolicy{}, nil
}

type shareStatusStub struct{ status shareAccountStatus }

func (s shareStatusStub) BatchStatusByAccountIDs(context.Context, []string) (map[string]shareAccountStatus, error) {
	return map[string]shareAccountStatus{"owner": s.status}, nil
}

func TestShareDeliveryRechecksIssuerAndViewerPolicy(t *testing.T) {
	f := newShareFixture(t)
	ctx := t.Context()
	now := time.Now().UnixMilli()
	sh, token := f.create(t, 1, api.ShareModePreviewAndDL)
	viewer := api.Actor{AccountID: "viewer", SessionID: "session", ClientIP: "192.0.2.2", ShareAdmission: api.ShareAdmission{VisitorToken: "visitor", OpeningID: "open"}}
	result, err := f.AccessShare(ctx, token, "", viewer, now)
	if err != nil {
		t.Fatal(err)
	}
	viewer.ShareAdmission.ViewToken = result.ViewToken
	download := api.ShareStreamCheck{ShareRevision: sh.Revision, ShareID: sh.ShareID, ViewID: hashShareToken(result.ViewToken), NodeID: "image", Filename: "photo.png", Action: "download", SHA256: "photo", VersionNo: 1, AccountID: viewer.AccountID, SessionID: viewer.SessionID, ClientIP: viewer.ClientIP, VisitorToken: "visitor"}
	if err := f.AuthorizeShareStream(ctx, download); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("download without DLP: %v", err)
	}
	f.policyEval = shareNodePolicy{}
	f.dlp = shareNodeDLP{allow: true, steppedUp: true}
	previewOnly := viewer
	previewOnly.HasScope = func(scope string) bool { return scope == "files:preview" }
	restricted, err := f.AccessShareNode(ctx, token, "", "doc", previewOnly, now)
	if err != nil || restricted.PreviewURL == "" || restricted.DownloadURL != "" {
		t.Fatalf("preview-scoped ticket: %+v %v", restricted, err)
	}

	if err := f.AuthorizeShareStream(ctx, download); err != nil {
		t.Fatal(err)
	}
	f.policyEval = shareNodePolicy{}
	f.dlp = shareNodeDLP{}
	if err := f.AuthorizeShareStream(ctx, download); !errors.Is(err, api.ErrDownloadIPDenied) {
		t.Fatalf("download CIDR ignored: %v", err)
	}
	f.dlp = shareNodeDLP{allow: true}
	if err := f.AuthorizeShareStream(ctx, download); !errors.Is(err, api.ErrStepUpRequired) {
		t.Fatalf("step-up ignored: %v", err)
	}
	node, err := f.AccessShareNode(ctx, token, "", "image", viewer, now)
	if err != nil || node.DownloadURL != "" || node.PreviewURL == "" {
		t.Fatalf("preview with blocked download: %+v %v", node, err)
	}
	f.dlp = shareNodeDLP{allow: true, steppedUp: true}
	if err := f.AuthorizeShareStream(ctx, download); err != nil {
		t.Fatal(err)
	}
	policy := defaultTestSharePolicy
	policy.AllowShareAttachments = false
	f.sharePolicy = policy
	if err := f.AuthorizeShareStream(ctx, download); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("disabled attachments: %v", err)
	}
	if _, err := f.AccessShareNode(ctx, token, "", "doc", viewer, now); err != nil {
		t.Fatalf("document unavailable: %v", err)
	}
	f.sharePolicy = defaultTestSharePolicy
	f.shareAccounts = shareStatusStub{status: shareAccountStatus{AccountID: "owner", RestrictionState: "banned"}}
	if err := f.AuthorizeShareStream(ctx, download); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("banned issuer: %v", err)
	}
}

type shareTestClock struct{ now time.Time }

func (c *shareTestClock) Now() time.Time { return c.now }
func (c *shareTestClock) IssueShareStream(_ context.Context, in ShareStreamInput) (PresignedGrant, error) {
	return PresignedGrant{URL: "/stream", ExpiresAt: c.now.Add(in.TTL).UnixMilli()}, nil
}

func TestShareViewOutlivesStream(t *testing.T) {
	f := newShareFixture(t)
	ctx := t.Context()
	c := &shareTestClock{now: time.Now().Truncate(time.Millisecond)}
	f.clock = c
	f.shareGrants = c
	policy := defaultTestSharePolicy
	policy.ViewTTL = 12 * time.Minute
	f.sharePolicy = policy
	_, token := f.create(t, 2, api.ShareModePreviewOnly)
	viewer := api.Actor{ShareAdmission: api.ShareAdmission{VisitorToken: "visitor", OpeningID: "initial"}}
	open, err := f.AccessShare(ctx, token, "", viewer, c.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if open.ViewExpiresAt != c.now.Add(policy.ViewTTL).UnixMilli() || open.StreamExpiresAt != c.now.Add(defaultStreamGrantTTL).UnixMilli() || open.ExpiresAt != 0 {
		t.Fatalf("incorrect initial deadlines: %+v", open)
	}
	viewer.ShareAdmission.ViewToken = open.ViewToken
	c.now = time.UnixMilli(open.StreamExpiresAt).Add(time.Millisecond)
	retry, err := f.AccessShareNode(ctx, token, "", "image", viewer, c.now.UnixMilli())
	if err != nil || retry.StreamExpiresAt <= open.StreamExpiresAt || retry.ViewToken != open.ViewToken {
		t.Fatalf("renewal after stream expiry: %+v %v", retry, err)
	}
	c.now = time.UnixMilli(open.ViewExpiresAt).Add(-time.Second)
	last, err := f.AccessShareNode(ctx, token, "", "doc", viewer, c.now.UnixMilli())
	if err != nil || last.StreamExpiresAt != open.ViewExpiresAt {
		t.Fatalf("stream exceeds view: %+v %v", last, err)
	}
	c.now = time.UnixMilli(open.ViewExpiresAt)
	if _, err := f.AccessShare(ctx, token, "", viewer, c.now.UnixMilli()); !errors.Is(err, api.ErrShareExpired) {
		t.Fatalf("expired view: %v", err)
	}
	viewer.ShareAdmission.ViewToken = ""
	viewer.ShareAdmission.OpeningID = "fresh"
	again, err := f.AccessShare(ctx, token, "", viewer, c.now.UnixMilli())
	if err != nil || again.ViewToken == open.ViewToken {
		t.Fatalf("new view: %+v %v", again, err)
	}
	viewer.ShareAdmission.OpeningID = "quota-exhausted"
	if _, err := f.AccessShare(ctx, token, "", viewer, c.now.UnixMilli()); !errors.Is(err, api.ErrShareExpired) {
		t.Fatalf("new opening didn't consume quota: %v", err)
	}
}

func TestFolderShareScopeSurvivesLastView(t *testing.T) {
	f := newShareFixture(t)
	ctx := t.Context()
	now := time.Now().UnixMilli()
	for _, folder := range []nodeDoc{{NodeID: "folder", Name: "folder"}, {NodeID: "nested", Name: "nested", ParentID: "folder", AncestorIDs: []string{"folder"}}} {
		folder.SpaceID = "space"
		folder.NormalizedName = folder.Name
		folder.Kind = api.NodeKindFolder
		folder.Active = true
		if err := f.st.Collection(colNodes).Insert(ctx, folder); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"image", "archive"} {
		f.updateNode(t, id, datastore.NewUpdate().Set("parentId", "nested").Set("ancestorIds", []string{"folder", "nested"}))
	}
	f.denied["archive"] = true
	sh, token, err := f.CreateShare(ctx, api.CreateShareInput{Actor: f.owner, SpaceID: "space", NodeID: "folder", AccessScope: api.ShareScopePublic, MaxViews: 1, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	viewer := api.Actor{ShareAdmission: api.ShareAdmission{VisitorToken: "visitor", OpeningID: "first"}}
	if _, _, err := f.ListShareTree(ctx, token, "", "outside", viewer, now, 1, 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("escaped directory: %v", err)
	}
	root, err := f.AccessShare(ctx, token, "", viewer, now)
	if err != nil {
		t.Fatal(err)
	}
	viewer.ShareAdmission.ViewToken = root.ViewToken
	items, total, err := f.ListShareTree(ctx, token, "", "nested", viewer, now, 1, 1)
	if err != nil || total != 1 || len(items) != 1 || items[0].NodeID != "image" {
		t.Fatalf("visible directory: %+v total %d: %v", items, total, err)
	}
	items, total, err = f.ListShareTree(ctx, token, "", "nested", viewer, now, 2, 1)
	if err != nil || total != 1 || len(items) != 0 {
		t.Fatalf("past last visible child: %+v total %d: %v", items, total, err)
	}
	check := api.ShareStreamCheck{ShareID: sh.ShareID, ShareRevision: sh.Revision, ViewID: hashShareToken(root.ViewToken), NodeID: "image", Action: "preview", SHA256: "photo", Filename: "photo.png", VersionNo: 1, VisitorToken: "visitor"}
	if err := f.AuthorizeShareStream(ctx, check); err != nil {
		t.Fatal(err)
	}
	f.updateNode(t, "image", datastore.NewUpdate().Set("parentId", "").Set("ancestorIds", []string{}))
	if err := f.AuthorizeShareStream(ctx, check); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("moved outside folder: %v", err)
	}
}

func TestSingleSegmentAttachmentURIAndEmbedPurpose(t *testing.T) {
	refs := referencedAttachmentIDs(
		[]byte("![a](kanri-node://space/img1) ![b](kanri-node://img2) ![bad](kanri-node://img3#frag)"),
		"space",
	)
	if !slices.Contains(refs, "img1") || !slices.Contains(refs, "img2") || slices.Contains(refs, "img3") {
		t.Fatalf("referencedAttachmentIDs = %v; want img1 and img2 without fragment img3", refs)
	}

	f := newShareFixture(t)
	ctx := t.Context()
	// Preview with purpose="embed" must NOT increment document view analytics.
	_, err := f.CreatePreviewSessionWithPurpose(ctx, "space", "image", nil, "embed", f.owner)
	if err != nil {
		t.Fatalf("CreatePreviewSessionWithPurpose(embed): %v", err)
	}
	topBefore, err := f.GetTopAnalytics(ctx, 30, 10)
	if err != nil {
		t.Fatalf("GetTopAnalytics: %v", err)
	}
	for _, doc := range topBefore.Nodes {
		if doc.NodeID == "image" && doc.Views > 0 {
			t.Fatalf("embed preview unexpectedly incremented views: %+v", doc)
		}
	}
	// Normal "view" preview increments views.
	_, err = f.CreatePreviewSessionWithPurpose(ctx, "space", "doc", nil, "view", f.owner)
	if err != nil {
		t.Fatalf("CreatePreviewSessionWithPurpose(view): %v", err)
	}
	topAfter, err := f.GetTopAnalytics(ctx, 30, 10)
	if err != nil {
		t.Fatalf("GetTopAnalytics after view: %v", err)
	}
	foundDoc := false
	for _, doc := range topAfter.Nodes {
		if doc.NodeID == "doc" && doc.Views >= 1 {
			foundDoc = true
		}
	}
	if !foundDoc {
		t.Fatalf("expected normal view preview to record views for doc; got %+v", topAfter.Nodes)
	}
}

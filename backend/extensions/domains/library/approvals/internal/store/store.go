package store

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/approvals"
	"github.com/sergi/go-diff/diffmatchpatch"
)

const (
	OwnerID     = "domains.approvals"
	colRequests = "kb_approval_requests"

	maxInlineDiffBytes = int64(4 << 20)
	capBrowse          = "browse"
	capCreate          = "create"
	capEdit            = "edit"
	capManageACL       = "manage_acl"
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error)
}

type NodeDetail = struct {
	Exists           bool
	SpaceID          string
	NodeID           string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	Tags             []string
	UpdatedAt        int64
}

type SpaceBrief = struct {
	Exists            bool
	SpaceID           string
	Name              string
	WatermarkEnabled  bool
	WatermarkTemplate string
}

type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
	GetSpaceBrief(ctx context.Context, spaceID string) (SpaceBrief, error)
}

type batchNodeDetailReader interface {
	BatchNodeDetails(ctx context.Context, spaceID string, nodeIDs []string) (map[string]NodeDetail, error)
}

type CommitFileInput = struct {
	SpaceID        string
	NodeID         string
	ParentID       string
	Name           string
	BaseVersionNo  int64
	BlobHash       string
	MIMEType       string
	ChangeNote     string
	Source         string
	ActorAccountID string
	Now            int64
}

type CommitFileResult = struct {
	SpaceID    string
	NodeID     string
	VersionNo  int64
	RevisionNo int64
	BlobHash   string
	SizeBytes  int64
}

type VersionWriter interface {
	CommitFileVersion(ctx context.Context, in CommitFileInput) (CommitFileResult, error)
}

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type BlobStore interface {
	GetBlob(ctx context.Context, sha256 string) (BlobInfo, bool, error)
	PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (BlobInfo, error)
	ReadBounded(ctx context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error)
}

type NotifyInput = struct {
	RecipientAccountID string
	Kind               string
	Title              string
	Body               string
	SpaceID            string
	NodeID             string
	ResourceID         string
	ActorAccountID     string
}

type NotificationDispatcher interface {
	Dispatch(ctx context.Context, in NotifyInput) error
}

type approvalVoteDoc struct {
	AccountID  string `ds:"accountId"`
	ReviewNote string `ds:"reviewNote,omitempty"`
	ApprovedAt int64  `ds:"approvedAt"`
}

type requestDoc struct {
	RequestID             string             `ds:"requestId"`
	SpaceID               string             `ds:"spaceId"`
	NodeID                string             `ds:"nodeId,omitempty"`
	ParentID              string             `ds:"parentId,omitempty"`
	TargetName            string             `ds:"targetName"`
	BaseVersionNo         int64              `ds:"baseVersionNo"`
	DraftBlobHash         string             `ds:"draftBlobHash"`
	DraftSizeBytes        int64              `ds:"draftSizeBytes"`
	DraftMIMEType         string             `ds:"draftMimeType"`
	Title                 string             `ds:"title"`
	ChangeNote            string             `ds:"changeNote,omitempty"`
	Status                string             `ds:"status"`
	SubmitterAccountID    string             `ds:"submitterAccountId"`
	ReviewerAccountIDs    []string           `ds:"reviewerAccountIds,omitempty"`
	AllReviewerAccountIDs []string           `ds:"allReviewerAccountIds,omitempty"`
	RequiredApprovals     int                `ds:"requiredApprovals,omitempty"`
	Approvals             []approvalVoteDoc  `ds:"approvals,omitempty"`
	Stages                []approvalStageDoc `ds:"stages,omitempty"`
	CurrentStageIndex     int                `ds:"currentStageIndex,omitempty"`
	EscalationCount       int                `ds:"escalationCount,omitempty"`
	LastRemindedAt        int64              `ds:"lastRemindedAt,omitempty"`
	RemindCount           int                `ds:"remindCount,omitempty"`
	DecidedBy             string             `ds:"decidedBy,omitempty"`
	ReviewNote            string             `ds:"reviewNote,omitempty"`
	PublishedNodeID       string             `ds:"publishedNodeId,omitempty"`
	PublishedVersionNo    int64              `ds:"publishedVersionNo,omitempty"`
	PublishedRevisionNo   int64              `ds:"publishedRevisionNo,omitempty"`
	ExpiresAt             int64              `ds:"expiresAt"`
	CreatedAt             int64              `ds:"createdAt"`
	UpdatedAt             int64              `ds:"updatedAt"`
	DecidedAt             *int64             `ds:"decidedAt,omitempty"`
}

func toRequest(d requestDoc) api.Request {
	stages := effectiveStages(d)
	curIdx := d.CurrentStageIndex
	if curIdx < 0 || curIdx >= len(stages) {
		curIdx = 0
	}
	reviewers := d.ReviewerAccountIDs
	if len(stages) > 0 && len(stages[curIdx].ReviewerAccountIDs) > 0 {
		reviewers = stages[curIdx].ReviewerAccountIDs
	}
	if reviewers == nil {
		reviewers = []string{}
	}
	reqApprovals := d.RequiredApprovals
	if len(stages) > 0 && stages[curIdx].RequiredApprovals > 0 {
		reqApprovals = stages[curIdx].RequiredApprovals
	}
	if reqApprovals <= 0 {
		reqApprovals = 1
	}
	votes := make([]api.ApprovalRecord, 0, len(d.Approvals))
	for _, v := range d.Approvals {
		votes = append(votes, api.ApprovalRecord{
			AccountID:  v.AccountID,
			ReviewNote: v.ReviewNote,
			ApprovedAt: v.ApprovedAt,
		})
	}
	return api.Request{
		RequestID:           d.RequestID,
		SpaceID:             d.SpaceID,
		NodeID:              d.NodeID,
		ParentID:            d.ParentID,
		TargetName:          d.TargetName,
		BaseVersionNo:       d.BaseVersionNo,
		DraftBlobHash:       d.DraftBlobHash,
		DraftSizeBytes:      d.DraftSizeBytes,
		DraftMIMEType:       d.DraftMIMEType,
		Title:               d.Title,
		ChangeNote:          d.ChangeNote,
		Status:              d.Status,
		SubmitterAccountID:  d.SubmitterAccountID,
		ReviewerAccountIDs:  reviewers,
		RequiredApprovals:   reqApprovals,
		Approvals:           votes,
		Stages:              toApprovalStages(stages),
		CurrentStageIndex:   curIdx,
		EscalationCount:     d.EscalationCount,
		LastRemindedAt:      d.LastRemindedAt,
		RemindCount:         d.RemindCount,
		DecidedBy:           d.DecidedBy,
		ReviewNote:          d.ReviewNote,
		PublishedNodeID:     d.PublishedNodeID,
		PublishedVersionNo:  d.PublishedVersionNo,
		PublishedRevisionNo: d.PublishedRevisionNo,
		ExpiresAt:           d.ExpiresAt,
		CreatedAt:           d.CreatedAt,
		UpdatedAt:           d.UpdatedAt,
		DecidedAt:           d.DecidedAt,
	}
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colRequests,
			Indexes: []datastore.IndexSpec{
				{Name: "requestId_unique", Keys: []datastore.IndexKey{{Field: "requestId"}}, Unique: true},
				{Name: "space_status_created", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "status"}, {Field: "createdAt"}}},
				{Name: "space_node_status", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "status"}}},
				{Name: "idx_approvals_submitter_status", Keys: []datastore.IndexKey{{Field: "submitterAccountId"}, {Field: "status"}, {Field: "createdAt"}}},
				{Name: "idx_approvals_status_expires", Keys: []datastore.IndexKey{{Field: "status"}, {Field: "expiresAt"}}},
				{Name: "idx_approvals_status_created", Keys: []datastore.IndexKey{{Field: "status"}, {Field: "createdAt", Desc: true}}},
				{Name: "idx_approvals_status_decided", Keys: []datastore.IndexKey{{Field: "status"}, {Field: "decidedAt", Desc: true}}},
				{Name: "idx_approvals_reviewers", Keys: []datastore.IndexKey{{Field: "reviewerAccountIds"}}, Multikey: true},
				{Name: "idx_approvals_all_reviewers", Keys: []datastore.IndexKey{{Field: "allReviewerAccountIds"}}, Multikey: true},
			},
		},
	}
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colRequests},
		Order:       47,
	}.WithSchemas(Schemas(), nil)
}

type Store struct {
	handle        datastore.Handle
	acl           ACLEvaluator
	teams         TeamsMembership
	metadata      MetadataReader
	versionWriter VersionWriter
	blobs         BlobStore
	notifications NotificationDispatcher
	events        domainevents.Dispatcher
	runtimeCfg    runtimecfg.Reader
	clock         clock.Source
}

var (
	_ api.Store         = (*Store)(nil)
	_ api.AdvancedStore = (*Store)(nil)
)

type Deps struct {
	Handle        datastore.Handle
	ACL           ACLEvaluator
	Teams         TeamsMembership
	Metadata      MetadataReader
	VersionWriter VersionWriter
	Blobs         BlobStore
	Notifications NotificationDispatcher
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:        d.Handle,
		acl:           d.ACL,
		teams:         d.Teams,
		metadata:      d.Metadata,
		versionWriter: d.VersionWriter,
		blobs:         d.Blobs,
		notifications: d.Notifications,
		events:        d.Events,
		runtimeCfg:    d.RuntimeCfg,
		clock:         d.Clock,
	}
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil || st == nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) evalCap(ctx context.Context, spaceID, nodeID string, ancestors []string, actor api.Actor, required string) (bool, error) {
	if actor.SuperAdmin {
		return true, nil
	}
	if s.acl == nil {
		return false, api.ErrUnavailable
	}
	dec, err := s.acl.Evaluate(ctx, ACLEvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: ancestors,
		AccountID:   actor.AccountID,
		SuperAdmin:  actor.SuperAdmin,
	})
	if err != nil {
		return false, err
	}
	return slices.Contains(dec.Capabilities, required), nil
}

func (s *Store) targetAncestors(ctx context.Context, spaceID, nodeID, parentID string) (targetID string, ancestors []string, err error) {
	if s.metadata == nil {
		if nodeID != "" {
			return nodeID, nil, nil
		}
		return parentID, nil, nil
	}
	if nodeID != "" {
		meta, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
		if err != nil {
			return "", nil, err
		}
		if !meta.Exists {
			return "", nil, api.ErrNotFound
		}
		return meta.NodeID, meta.AncestorIDs, nil
	}
	if parentID != "" {
		meta, err := s.metadata.GetNodeDetail(ctx, spaceID, parentID)
		if err != nil {
			return "", nil, err
		}
		if !meta.Exists {
			return "", nil, api.ErrNotFound
		}
		return meta.NodeID, meta.AncestorIDs, nil
	}
	return "", nil, nil
}

func (s *Store) emit(ctx context.Context, evtType string, doc requestDoc, actorID string) {
	if s.events == nil {
		return
	}
	_ = domainevents.Publish(ctx, s.events, domainevents.Event{
		Type:           evtType,
		SpaceID:        doc.SpaceID,
		NodeID:         doc.NodeID,
		ActorAccountID: actorID,
		OccurredAt:     clock.Now(s.clock).UnixMilli(),
		Payload: map[string]any{
			"requestId":  doc.RequestID,
			"targetName": doc.TargetName,
			"status":     doc.Status,
		},
	})
}

func (s *Store) notify(ctx context.Context, recipients []string, kind, title, body string, doc requestDoc, actorID string) {
	if s.notifications == nil {
		return
	}
	seen := make(map[string]struct{}, len(recipients))
	for _, r := range recipients {
		uid := strings.TrimSpace(r)
		if uid == "" || uid == actorID {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		_ = s.notifications.Dispatch(ctx, NotifyInput{
			RecipientAccountID: uid,
			Kind:               kind,
			Title:              title,
			Body:               body,
			SpaceID:            doc.SpaceID,
			NodeID:             doc.NodeID,
			ResourceID:         doc.RequestID,
			ActorAccountID:     actorID,
		})
	}
}

func (s *Store) Submit(ctx context.Context, in api.SubmitInput) (api.Request, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Request{}, api.ErrForbidden
	}
	cfg := cfgpkg.LoadSettings(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.Request{}, api.ErrDisabled
	}
	if in.InlineText == nil && strings.TrimSpace(in.DraftBlobHash) == "" {
		return api.Request{}, api.ErrInvalidInput
	}
	if s.blobs == nil {
		return api.Request{}, api.ErrUnavailable
	}
	nodeID := strings.TrimSpace(in.NodeID)
	parentID := strings.TrimSpace(in.ParentID)
	targetName := strings.TrimSpace(in.TargetName)
	baseVer := in.BaseVersionNo

	if nodeID != "" {
		targetID, anc, err := s.targetAncestors(ctx, in.SpaceID, nodeID, "")
		if err != nil {
			return api.Request{}, err
		}
		ok, err := s.evalCap(ctx, in.SpaceID, targetID, anc, in.Actor, capEdit)
		if err != nil {
			return api.Request{}, err
		}
		if !ok {
			return api.Request{}, api.ErrForbidden
		}
		if s.metadata != nil {
			detail, err := s.metadata.GetNodeDetail(ctx, in.SpaceID, nodeID)
			if err == nil && detail.Exists {
				if targetName == "" {
					targetName = detail.Name
				}
				if parentID == "" {
					parentID = detail.ParentID
				}
				if baseVer <= 0 {
					baseVer = detail.CurrentVersionNo
				}
			}
		}
	} else {
		if targetName == "" || utf8.RuneCountInString(targetName) > 255 {
			return api.Request{}, api.ErrInvalidInput
		}
		targetID, anc, err := s.targetAncestors(ctx, in.SpaceID, "", parentID)
		if err != nil {
			return api.Request{}, err
		}
		ok, err := s.evalCap(ctx, in.SpaceID, targetID, anc, in.Actor, capCreate)
		if err != nil {
			return api.Request{}, err
		}
		if !ok {
			return api.Request{}, api.ErrForbidden
		}
	}

	var bInfo BlobInfo
	mt := strings.TrimSpace(in.MIMEType)
	if in.InlineText != nil {
		if mt == "" {
			mt = "text/markdown; charset=utf-8"
		}
		var err error
		bInfo, err = s.blobs.PutBytes(ctx, []byte(*in.InlineText), mt, in.Actor.AccountID, in.Now)
		if err != nil {
			return api.Request{}, err
		}
	} else {
		var found bool
		var err error
		bInfo, found, err = s.blobs.GetBlob(ctx, strings.TrimSpace(in.DraftBlobHash))
		if err != nil {
			return api.Request{}, api.ErrInvalidInput
		}
		if !found {
			return api.Request{}, api.ErrBlobMissing
		}
		if mt == "" {
			mt = bInfo.MIMEType
		}
	}

	st, err := s.store()
	if err != nil {
		return api.Request{}, err
	}
	col := st.Collection(colRequests)
	pendingCnt, err := col.Count(ctx, datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("status", api.StatusPending)))
	if err != nil {
		return api.Request{}, err
	}
	if int(pendingCnt) >= cfg.MaxPendingPerSpace {
		return api.Request{}, api.ErrLimitReached
	}

	reqID, err := newID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Request{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = targetName
	}
	stages, err := s.buildSubmitStagesForActor(ctx, in, cfg)
	if err != nil {
		return api.Request{}, err
	}
	firstStage := stages[0]
	doc := requestDoc{
		RequestID:             reqID,
		SpaceID:               in.SpaceID,
		NodeID:                nodeID,
		ParentID:              parentID,
		TargetName:            targetName,
		BaseVersionNo:         baseVer,
		DraftBlobHash:         bInfo.SHA256,
		DraftSizeBytes:        bInfo.SizeBytes,
		DraftMIMEType:         mt,
		Title:                 title,
		ChangeNote:            strings.TrimSpace(in.ChangeNote),
		Status:                api.StatusPending,
		SubmitterAccountID:    in.Actor.AccountID,
		ReviewerAccountIDs:    firstStage.ReviewerAccountIDs,
		AllReviewerAccountIDs: collectAllReviewers(stages),
		RequiredApprovals:     firstStage.RequiredApprovals,
		Stages:                stages,
		CurrentStageIndex:     0,
		ExpiresAt:             in.Now + int64(cfg.AutoExpireDays)*int64(24*time.Hour/time.Millisecond),
		CreatedAt:             in.Now,
		UpdatedAt:             in.Now,
	}
	if err := col.Insert(ctx, doc); err != nil {
		return api.Request{}, err
	}
	s.emit(ctx, "approval.submitted", doc, in.Actor.AccountID)
	s.notify(ctx, firstStage.ReviewerAccountIDs, "approval.submitted", title, doc.ChangeNote, doc, in.Actor.AccountID)
	return toRequest(doc), nil
}

func (s *Store) List(ctx context.Context, spaceID, status, nodeID string, actor api.Actor, page, pageSize int) ([]api.Request, int64, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	isManager, err := s.evalCap(ctx, spaceID, "", nil, actor, capManageACL)
	if err != nil {
		return nil, 0, err
	}
	if !isManager {
		canBrowse, bErr := s.evalCap(ctx, spaceID, "", nil, actor, capBrowse)
		if bErr != nil || !canBrowse {
			return nil, 0, api.ErrNotFound
		}
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	filters := []datastore.Filter{datastore.Eq("spaceId", spaceID)}
	if stFilter := strings.TrimSpace(status); stFilter != "" {
		filters = append(filters, datastore.Eq("status", stFilter))
	}
	if nid := strings.TrimSpace(nodeID); nid != "" {
		filters = append(filters, datastore.Eq("nodeId", nid))
	}
	if !isManager {
		filters = append(filters, datastore.Or(
			datastore.Eq("submitterAccountId", actor.AccountID),
			datastore.ArrayContains("reviewerAccountIds", actor.AccountID),
			datastore.ArrayContains("allReviewerAccountIds", actor.AccountID),
		))
	}
	filter := datastore.And(filters...)
	col := st.Collection(colRequests)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	docs, err := datastore.FindAll[requestDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("requestId")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.Request, 0, len(docs))
	for _, d := range docs {
		out = append(out, toRequest(d))
	}
	return out, total, nil
}

func (s *Store) loadDoc(ctx context.Context, spaceID, requestID string) (requestDoc, error) {
	st, err := s.store()
	if err != nil {
		return requestDoc{}, err
	}
	var doc requestDoc
	found, err := st.Collection(colRequests).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("requestId", requestID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return requestDoc{}, err
	}
	if !found {
		return requestDoc{}, api.ErrNotFound
	}
	return doc, nil
}

func (s *Store) loadDocByID(ctx context.Context, requestID string) (requestDoc, error) {
	rid := strings.TrimSpace(requestID)
	if rid == "" {
		return requestDoc{}, api.ErrNotFound
	}
	st, err := s.store()
	if err != nil {
		return requestDoc{}, err
	}
	var doc requestDoc
	found, err := st.Collection(colRequests).FindOne(
		ctx,
		datastore.Eq("requestId", rid),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return requestDoc{}, err
	}
	if !found {
		return requestDoc{}, api.ErrNotFound
	}
	return doc, nil
}

func (s *Store) canView(ctx context.Context, doc requestDoc, actor api.Actor) (bool, error) {
	if actor.SuperAdmin || doc.SubmitterAccountID == actor.AccountID || slices.Contains(doc.ReviewerAccountIDs, actor.AccountID) || slices.Contains(doc.AllReviewerAccountIDs, actor.AccountID) {
		return true, nil
	}
	for _, st := range doc.Stages {
		if slices.Contains(st.ReviewerAccountIDs, actor.AccountID) {
			return true, nil
		}
	}
	targetID, anc, err := s.targetAncestors(ctx, doc.SpaceID, doc.NodeID, doc.ParentID)
	if err != nil {
		targetID, anc = "", nil
	}
	return s.evalCap(ctx, doc.SpaceID, targetID, anc, actor, capManageACL)
}

func (s *Store) canApprove(ctx context.Context, doc requestDoc, actor api.Actor, cfg cfgpkg.Settings) (bool, error) {
	stages := effectiveStages(doc)
	idx := doc.CurrentStageIndex
	if idx < 0 || idx >= len(stages) {
		return false, nil
	}
	return s.canApproveStage(ctx, doc, stages[idx], actor, cfg)
}

func (s *Store) Get(ctx context.Context, spaceID, requestID string, actor api.Actor) (api.Request, error) {
	doc, err := s.loadDoc(ctx, spaceID, requestID)
	if err != nil {
		return api.Request{}, err
	}
	ok, err := s.canView(ctx, doc, actor)
	if err != nil {
		return api.Request{}, err
	}
	if !ok {
		return api.Request{}, api.ErrNotFound
	}
	return toRequest(doc), nil
}

func (s *Store) Diff(ctx context.Context, spaceID, requestID string, actor api.Actor) (api.DraftDiff, error) {
	doc, err := s.loadDoc(ctx, spaceID, requestID)
	if err != nil {
		return api.DraftDiff{}, err
	}
	ok, err := s.canView(ctx, doc, actor)
	if err != nil {
		return api.DraftDiff{}, err
	}
	if !ok {
		return api.DraftDiff{}, api.ErrNotFound
	}
	return s.diffDoc(ctx, doc)
}

// AdminDiff allows administrators with admin.spaces.read to inspect the draft diff of any request by requestId.
func (s *Store) AdminDiff(ctx context.Context, requestID string) (api.DraftDiff, error) {
	doc, err := s.loadDocByID(ctx, requestID)
	if err != nil {
		return api.DraftDiff{}, err
	}
	return s.diffDoc(ctx, doc)
}

func (s *Store) diffDoc(ctx context.Context, doc requestDoc) (api.DraftDiff, error) {
	if s.blobs == nil {
		return api.DraftDiff{}, api.ErrUnavailable
	}
	draftBytes, _, err := s.blobs.ReadBounded(ctx, doc.DraftBlobHash, maxInlineDiffBytes)
	if err != nil {
		return api.DraftDiff{}, api.ErrContentTooLarge
	}
	var oldText string
	if doc.NodeID != "" && s.metadata != nil {
		detail, dErr := s.metadata.GetNodeDetail(ctx, doc.SpaceID, doc.NodeID)
		if dErr == nil && detail.Exists && detail.BlobHash != "" {
			if oldBytes, _, rErr := s.blobs.ReadBounded(ctx, detail.BlobHash, maxInlineDiffBytes); rErr == nil {
				oldText = string(oldBytes)
			}
		}
	}
	return api.DraftDiff{
		RequestID:     doc.RequestID,
		NodeID:        doc.NodeID,
		BaseVersionNo: doc.BaseVersionNo,
		Lines:         computeLineDiff(oldText, string(draftBytes)),
	}, nil
}

func (s *Store) Approve(ctx context.Context, in api.DecisionInput) (api.Request, error) {
	cfg := cfgpkg.LoadSettings(ctx, s.runtimeCfg)
	if s.versionWriter == nil {
		return api.Request{}, api.ErrUnavailable
	}
	st, err := s.store()
	if err != nil {
		return api.Request{}, err
	}
	col := st.Collection(colRequests)
	note := strings.TrimSpace(in.ReviewNote)

	var claimed requestDoc
	var prevApprovals []approvalVoteDoc
	var prevStages []approvalStageDoc
	// rtt-guard:bounded max 4 optimistic CAS attempts for concurrent quorum votes
	for attempt := 0; attempt < 4; attempt++ {
		doc, err := s.loadDoc(ctx, in.SpaceID, in.RequestID)
		if err != nil {
			return api.Request{}, err
		}
		if doc.Status != api.StatusPending {
			return api.Request{}, api.ErrAlreadyDecided
		}
		if doc.ExpiresAt > 0 && doc.ExpiresAt <= in.Now {
			return api.Request{}, api.ErrAlreadyDecided
		}
		stages := effectiveStages(doc)
		curIdx := doc.CurrentStageIndex
		if curIdx < 0 || curIdx >= len(stages) {
			return api.Request{}, api.ErrAlreadyDecided
		}
		curStage := stages[curIdx]
		ok, err := s.canApproveStage(ctx, doc, curStage, in.Actor, cfg)
		if err != nil {
			return api.Request{}, err
		}
		if !ok {
			return api.Request{}, api.ErrForbidden
		}
		if !cfg.AllowSelfApproval && doc.SubmitterAccountID == in.Actor.AccountID {
			return api.Request{}, api.ErrSelfApproval
		}
		for _, v := range curStage.Approvals {
			if v.AccountID == in.Actor.AccountID {
				return api.Request{}, api.ErrAlreadyDecided
			}
		}

		required := curStage.RequiredApprovals
		if required <= 0 {
			required = 1
		}
		prevApprovals = slices.Clone(doc.Approvals)
		prevStages = effectiveStages(doc)
		vote := approvalVoteDoc{
			AccountID:  in.Actor.AccountID,
			ReviewNote: note,
			ApprovedAt: in.Now,
		}
		curStage.Approvals = append(slices.Clone(curStage.Approvals), vote)
		nextApprovals := append(slices.Clone(doc.Approvals), vote)
		nextUpdatedAt := in.Now
		if nextUpdatedAt <= doc.UpdatedAt {
			nextUpdatedAt = doc.UpdatedAt + 1
		}

		if len(curStage.Approvals) < required {
			// Record quorum vote within current stage without advancing or publishing yet.
			stages[curIdx] = curStage
			var partial requestDoc
			found, uErr := col.FindOneAndUpdate(
				ctx,
				datastore.And(
					datastore.Eq("spaceId", in.SpaceID),
					datastore.Eq("requestId", in.RequestID),
					datastore.Eq("status", api.StatusPending),
					datastore.Eq("updatedAt", doc.UpdatedAt),
				),
				datastore.NewUpdate().
					Set("approvals", nextApprovals).
					Set("stages", stages).
					Set("updatedAt", nextUpdatedAt),
				&partial,
				datastore.WithReturnAfter(true),
			)
			if uErr != nil {
				return api.Request{}, uErr
			}
			if !found {
				continue
			}
			s.emit(ctx, "approval.step_approved", partial, in.Actor.AccountID)
			return toRequest(partial), nil
		}

		// Current stage quorum met! Check if another serial stage remains.
		compNow := in.Now
		curStage.Status = api.StageApproved
		curStage.CompletedAt = &compNow
		stages[curIdx] = curStage

		if curIdx+1 < len(stages) {
			nextIdx := curIdx + 1
			nextStage := stages[nextIdx]
			nextStage.Status = api.StageActive
			sla := nextStage.SLAHours
			if sla <= 0 {
				sla = cfg.DefaultStageSLAHours
			}
			nextStage.DueAt = in.Now + int64(sla)*3600*1000
			stages[nextIdx] = nextStage

			var advanced requestDoc
			found, uErr := col.FindOneAndUpdate(
				ctx,
				datastore.And(
					datastore.Eq("spaceId", in.SpaceID),
					datastore.Eq("requestId", in.RequestID),
					datastore.Eq("status", api.StatusPending),
					datastore.Eq("updatedAt", doc.UpdatedAt),
				),
				datastore.NewUpdate().
					Set("approvals", nextApprovals).
					Set("stages", stages).
					Set("currentStageIndex", nextIdx).
					Set("reviewerAccountIds", nextStage.ReviewerAccountIDs).
					Set("requiredApprovals", nextStage.RequiredApprovals).
					Set("allReviewerAccountIds", collectAllReviewers(stages)).
					Set("updatedAt", nextUpdatedAt),
				&advanced,
				datastore.WithReturnAfter(true),
			)
			if uErr != nil {
				return api.Request{}, uErr
			}
			if !found {
				continue
			}
			s.emit(ctx, "approval.stage_advanced", advanced, in.Actor.AccountID)
			s.notify(ctx, nextStage.ReviewerAccountIDs, "approval.stage_advanced", advanced.Title, "Approval advanced to "+nextStage.Name, advanced, in.Actor.AccountID)
			return toRequest(advanced), nil
		}

		// Final stage quorum met! Phase 1: Atomically claim exclusive publish right (pending -> publishing).
		found, uErr := col.FindOneAndUpdate(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", in.SpaceID),
				datastore.Eq("requestId", in.RequestID),
				datastore.Eq("status", api.StatusPending),
				datastore.Eq("updatedAt", doc.UpdatedAt),
			),
			datastore.NewUpdate().
				Set("status", api.StatusPublishing).
				Set("approvals", nextApprovals).
				Set("stages", stages).
				Set("decidedBy", in.Actor.AccountID).
				Set("reviewNote", note).
				Set("updatedAt", nextUpdatedAt),
			&claimed,
			datastore.WithReturnAfter(true),
		)
		if uErr != nil {
			return api.Request{}, uErr
		}
		if found {
			break
		}
	}
	if claimed.RequestID == "" {
		return api.Request{}, api.ErrAlreadyDecided
	}

	// Only the single winner of pending -> publishing commits the new file version.
	pubRes, err := s.versionWriter.CommitFileVersion(ctx, CommitFileInput{
		SpaceID:        claimed.SpaceID,
		NodeID:         claimed.NodeID,
		ParentID:       claimed.ParentID,
		Name:           claimed.TargetName,
		BaseVersionNo:  claimed.BaseVersionNo,
		BlobHash:       claimed.DraftBlobHash,
		MIMEType:       claimed.DraftMIMEType,
		ChangeNote:     claimed.ChangeNote,
		Source:         "approval_publish",
		ActorAccountID: claimed.SubmitterAccountID,
		Now:            in.Now,
	})
	if err != nil {
		// Compensate publishing -> pending so a version conflict or transient error does not wedge the request.
		compCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		// Best-effort rollback of publishing lock on version write failure.
		_, _ = col.UpdateOne(
			compCtx,
			datastore.And(
				datastore.Eq("spaceId", in.SpaceID),
				datastore.Eq("requestId", in.RequestID),
				datastore.Eq("status", api.StatusPublishing),
			),
			datastore.NewUpdate().
				Set("status", api.StatusPending).
				Set("approvals", prevApprovals).
				Set("stages", prevStages).
				Set("decidedBy", "").
				Set("reviewNote", "").
				Set("updatedAt", claimed.UpdatedAt+1),
		)
		cancel()
		if strings.Contains(err.Error(), "conflict") {
			return api.Request{}, api.ErrConflict
		}
		return api.Request{}, err
	}

	// Phase 2: Finalize publishing -> approved with published version coordinates.
	var updated requestDoc
	found, err := col.FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", in.SpaceID),
			datastore.Eq("requestId", in.RequestID),
			datastore.Eq("status", api.StatusPublishing),
		),
		datastore.NewUpdate().
			Set("status", api.StatusApproved).
			Set("decidedBy", in.Actor.AccountID).
			Set("reviewNote", note).
			Set("publishedNodeId", pubRes.NodeID).
			Set("publishedVersionNo", pubRes.VersionNo).
			Set("publishedRevisionNo", pubRes.RevisionNo).
			Set("decidedAt", in.Now).
			Set("updatedAt", claimed.UpdatedAt+1),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Request{}, err
	}
	if !found {
		return api.Request{}, api.ErrAlreadyDecided
	}
	s.emit(ctx, "approval.approved", updated, in.Actor.AccountID)
	s.notify(ctx, []string{updated.SubmitterAccountID}, "approval.approved", updated.Title, updated.ReviewNote, updated, in.Actor.AccountID)
	return toRequest(updated), nil
}

func (s *Store) Reject(ctx context.Context, in api.DecisionInput) (api.Request, error) {
	doc, err := s.loadDoc(ctx, in.SpaceID, in.RequestID)
	if err != nil {
		return api.Request{}, err
	}
	if doc.Status != api.StatusPending {
		return api.Request{}, api.ErrAlreadyDecided
	}
	cfg := cfgpkg.LoadSettings(ctx, s.runtimeCfg)
	ok, err := s.canApprove(ctx, doc, in.Actor, cfg)
	if err != nil {
		return api.Request{}, err
	}
	if !ok {
		return api.Request{}, api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return api.Request{}, err
	}
	stages := effectiveStages(doc)
	if doc.CurrentStageIndex >= 0 && doc.CurrentStageIndex < len(stages) {
		decNow := in.Now
		stages[doc.CurrentStageIndex].Status = api.StageRejected
		stages[doc.CurrentStageIndex].CompletedAt = &decNow
		for i := doc.CurrentStageIndex + 1; i < len(stages); i++ {
			stages[i].Status = api.StageSkipped
		}
	}
	var updated requestDoc
	found, err := st.Collection(colRequests).FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", in.SpaceID),
			datastore.Eq("requestId", in.RequestID),
			datastore.Eq("status", api.StatusPending),
		),
		datastore.NewUpdate().
			Set("status", api.StatusRejected).
			Set("stages", stages).
			Set("decidedBy", in.Actor.AccountID).
			Set("reviewNote", strings.TrimSpace(in.ReviewNote)).
			Set("decidedAt", in.Now).
			Set("updatedAt", in.Now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Request{}, err
	}
	if !found {
		return api.Request{}, api.ErrAlreadyDecided
	}
	s.emit(ctx, "approval.rejected", updated, in.Actor.AccountID)
	s.notify(ctx, []string{updated.SubmitterAccountID}, "approval.rejected", updated.Title, updated.ReviewNote, updated, in.Actor.AccountID)
	return toRequest(updated), nil
}

func (s *Store) Withdraw(ctx context.Context, in api.DecisionInput) (api.Request, error) {
	doc, err := s.loadDoc(ctx, in.SpaceID, in.RequestID)
	if err != nil {
		return api.Request{}, err
	}
	if doc.Status != api.StatusPending {
		return api.Request{}, api.ErrAlreadyDecided
	}
	if doc.SubmitterAccountID != in.Actor.AccountID {
		cfg := cfgpkg.LoadSettings(ctx, s.runtimeCfg)
		ok, err := s.canApprove(ctx, doc, in.Actor, cfg)
		if err != nil {
			return api.Request{}, err
		}
		if !ok {
			return api.Request{}, api.ErrForbidden
		}
	}
	st, err := s.store()
	if err != nil {
		return api.Request{}, err
	}
	var updated requestDoc
	found, err := st.Collection(colRequests).FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", in.SpaceID),
			datastore.Eq("requestId", in.RequestID),
			datastore.Eq("status", api.StatusPending),
		),
		datastore.NewUpdate().
			Set("status", api.StatusWithdrawn).
			Set("decidedBy", in.Actor.AccountID).
			Set("reviewNote", strings.TrimSpace(in.ReviewNote)).
			Set("decidedAt", in.Now).
			Set("updatedAt", in.Now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Request{}, err
	}
	if !found {
		return api.Request{}, api.ErrAlreadyDecided
	}
	s.emit(ctx, "approval.withdrawn", updated, in.Actor.AccountID)
	return toRequest(updated), nil
}

func (s *Store) PendingBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		DraftBlobHash string `json:"draftBlobHash"`
	}](
		ctx,
		st.Collection(colRequests),
		datastore.In("status", []any{api.StatusPending, api.StatusPublishing}),
		datastore.WithProjection("draftBlobHash"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		if r.DraftBlobHash != "" {
			out[r.DraftBlobHash] = struct{}{}
		}
	}
	return out, nil
}

func computeLineDiff(oldText, newText string) []api.DiffLine {
	dmp := diffmatchpatch.New()
	a, b, lineArray := dmp.DiffLinesToChars(oldText, newText)
	diffs := dmp.DiffMain(a, b, false)
	diffs = dmp.DiffCharsToLines(diffs, lineArray)
	var out []api.DiffLine
	oldLn, newLn := 1, 1
	for _, d := range diffs {
		lines := strings.Split(d.Text, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		for _, line := range lines {
			switch d.Type {
			case diffmatchpatch.DiffEqual:
				out = append(out, api.DiffLine{Op: "equal", Text: line, OldLine: oldLn, NewLine: newLn})
				oldLn++
				newLn++
			case diffmatchpatch.DiffDelete:
				out = append(out, api.DiffLine{Op: "delete", Text: line, OldLine: oldLn})
				oldLn++
			case diffmatchpatch.DiffInsert:
				out = append(out, api.DiffLine{Op: "insert", Text: line, NewLine: newLn})
				newLn++
			}
		}
	}
	return out
}

func newID(now time.Time) (string, error) {
	var b [16]byte
	ms := uint64(now.UTC().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	if _, err := rand.Read(b[6:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(b[0:4]),
		binary.BigEndian.Uint16(b[4:6]),
		binary.BigEndian.Uint16(b[6:8]),
		binary.BigEndian.Uint16(b[8:10]),
		b[10:16],
	), nil
}

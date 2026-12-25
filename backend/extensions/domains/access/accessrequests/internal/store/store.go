package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/access/accessrequests/api"
)

const (
	OwnerID          = "domains.accessrequests"
	colRequests      = "access_requests"
	maxReasonRunes   = 500
	maxReviewRunes   = 500
	remindCooldownMs = int64(time.Hour / time.Millisecond)
	maxApprovers     = 50
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type NodeMeta = struct {
	Exists      bool
	SpaceID     string
	NodeID      string
	Kind        string
	AncestorIDs []string
}

type SpaceMeta = struct {
	Exists         bool
	SpaceID        string
	Slug           string
	Name           string
	OwnerAccountID string
	OwnerTeamID    string
}

type NodeLookup interface {
	LookupSpace(ctx context.Context, spaceID string) (exists bool, err error)
	LookupNode(ctx context.Context, spaceID, nodeID string) (NodeMeta, error)
}

type SpaceMetaLookup interface {
	LookupSpaceMeta(ctx context.Context, spaceID string) (SpaceMeta, error)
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

type EvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type Decision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in EvaluateInput) (Decision, error)
}

type GrantUserAccessInput = struct {
	SpaceID           string
	TargetKind        string
	TargetID          string
	TargetAncestorIDs []string
	UserAccountID     string
	Capabilities      []string
	PresetKey         string
	InheritToChildren bool
	ExpiresAt         *int64
	Note              string
	ActorAccountID    string
	Now               int64
}

type RuleGranter interface {
	GrantUserAccess(ctx context.Context, in GrantUserAccessInput) (ruleID string, err error)
	ListSpaceManagers(ctx context.Context, spaceID string) ([]string, error)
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

type accessRequestDoc struct {
	RequestID          string   `ds:"requestId"`
	SpaceID            string   `ds:"spaceId"`
	SpaceName          string   `ds:"spaceName,omitempty"`
	TargetKind         string   `ds:"targetKind"`
	TargetID           string   `ds:"targetId"`
	TargetAncestorIDs  []string `ds:"targetAncestorIds,omitempty"`
	TargetName         string   `ds:"targetName,omitempty"`
	TargetNodeKind     string   `ds:"targetNodeKind,omitempty"`
	RequesterAccountID string   `ds:"requesterAccountId"`
	RequestedTier      string   `ds:"requestedTier"`
	Reason             string   `ds:"reason,omitempty"`
	Status             string   `ds:"status"`
	ApproverAccountIDs []string `ds:"approverAccountIds,omitempty"`
	GrantedTier        string   `ds:"grantedTier,omitempty"`
	GrantedRuleID      string   `ds:"grantedRuleId,omitempty"`
	GrantedExpiresAt   *int64   `ds:"grantedExpiresAt,omitempty"`
	ReviewerAccountID  string   `ds:"reviewerAccountId,omitempty"`
	ReviewNote         string   `ds:"reviewNote,omitempty"`
	ReviewedAt         *int64   `ds:"reviewedAt,omitempty"`
	RemindCount        int      `ds:"remindCount"`
	LastRemindedAt     *int64   `ds:"lastRemindedAt,omitempty"`
	CreatedAt          int64    `ds:"createdAt"`
	UpdatedAt          int64    `ds:"updatedAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "access",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colRequests},
		Order:       36,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colRequests,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_access_request_id", Keys: []datastore.IndexKey{{Field: "requestId"}}, Unique: true},
				{Name: "idx_access_req_space_status_created", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "status"}, {Field: "createdAt", Desc: true}}},
				{Name: "idx_access_req_requester_created", Keys: []datastore.IndexKey{{Field: "requesterAccountId"}, {Field: "createdAt", Desc: true}}},
				{Name: "idx_access_req_target_status", Keys: []datastore.IndexKey{{Field: "requesterAccountId"}, {Field: "spaceId"}, {Field: "targetId"}, {Field: "status"}}},
			},
		},
	}
}

type Deps struct {
	Handle        datastore.Handle
	NodeLookup    NodeLookup
	Metadata      MetadataReader
	ACL           ACLEvaluator
	RuleGranter   RuleGranter
	Notifications NotificationDispatcher
	Realtime      realtime.Publisher
	Events        domainevents.Dispatcher
	Clock         clock.Source
}

type Store struct {
	handle        datastore.Handle
	nodeLookup    NodeLookup
	metadata      MetadataReader
	acl           ACLEvaluator
	ruleGranter   RuleGranter
	notifications NotificationDispatcher
	realtime      realtime.Publisher
	events        domainevents.Dispatcher
	clock         clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:        d.Handle,
		nodeLookup:    d.NodeLookup,
		metadata:      d.Metadata,
		acl:           d.ACL,
		ruleGranter:   d.RuleGranter,
		notifications: d.Notifications,
		realtime:      d.Realtime,
		events:        d.Events,
		clock:         d.Clock,
	}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) nowMillis() int64 {
	return clock.Now(s.clock).UTC().UnixMilli()
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "ar_" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000000")))
	}
	return "ar_" + hex.EncodeToString(b[:])
}

func toModel(d accessRequestDoc) api.AccessRequest {
	approvers := d.ApproverAccountIDs
	if approvers == nil {
		approvers = []string{}
	}
	return api.AccessRequest{
		RequestID:          d.RequestID,
		SpaceID:            d.SpaceID,
		SpaceName:          d.SpaceName,
		TargetKind:         d.TargetKind,
		TargetID:           d.TargetID,
		TargetName:         d.TargetName,
		TargetNodeKind:     d.TargetNodeKind,
		RequesterAccountID: d.RequesterAccountID,
		RequestedTier:      d.RequestedTier,
		Reason:             d.Reason,
		Status:             d.Status,
		ApproverAccountIDs: approvers,
		GrantedTier:        d.GrantedTier,
		GrantedRuleID:      d.GrantedRuleID,
		GrantedExpiresAt:   d.GrantedExpiresAt,
		ReviewerAccountID:  d.ReviewerAccountID,
		ReviewNote:         d.ReviewNote,
		ReviewedAt:         d.ReviewedAt,
		RemindCount:        d.RemindCount,
		LastRemindedAt:     d.LastRemindedAt,
		CreatedAt:          d.CreatedAt,
		UpdatedAt:          d.UpdatedAt,
	}
}

type resolvedTarget struct {
	SpaceID        string
	SpaceName      string
	OwnerAccountID string
	TargetKind     string
	TargetID       string
	TargetName     string
	TargetNodeKind string
	AncestorIDs    []string
}

func (s *Store) resolveTarget(ctx context.Context, spaceID, nodeID string) (resolvedTarget, error) {
	spaceID = strings.TrimSpace(spaceID)
	nodeID = strings.TrimSpace(nodeID)
	if spaceID == "" {
		return resolvedTarget{}, api.ErrInvalidInput
	}
	res := resolvedTarget{
		SpaceID:    spaceID,
		TargetKind: api.TargetSpace,
		TargetID:   spaceID,
	}
	if s.nodeLookup != nil {
		if ml, ok := s.nodeLookup.(SpaceMetaLookup); ok {
			meta, err := ml.LookupSpaceMeta(ctx, spaceID)
			if err != nil {
				return resolvedTarget{}, err
			}
			if !meta.Exists {
				return resolvedTarget{}, api.ErrNotFound
			}
			res.SpaceName = meta.Name
			res.TargetName = meta.Name
			res.OwnerAccountID = meta.OwnerAccountID
		} else {
			exists, err := s.nodeLookup.LookupSpace(ctx, spaceID)
			if err != nil {
				return resolvedTarget{}, err
			}
			if !exists {
				return resolvedTarget{}, api.ErrNotFound
			}
		}
	}
	if res.SpaceName == "" && s.metadata != nil {
		if brief, err := s.metadata.GetSpaceBrief(ctx, spaceID); err == nil && brief.Exists {
			res.SpaceName = brief.Name
			res.TargetName = brief.Name
		}
	}
	if nodeID != "" {
		res.TargetKind = api.TargetNode
		res.TargetID = nodeID
		if s.nodeLookup != nil {
			meta, err := s.nodeLookup.LookupNode(ctx, spaceID, nodeID)
			if err != nil {
				return resolvedTarget{}, err
			}
			if !meta.Exists {
				return resolvedTarget{}, api.ErrNotFound
			}
			res.TargetNodeKind = meta.Kind
			res.AncestorIDs = meta.AncestorIDs
		}
		if s.metadata != nil {
			if detail, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID); err == nil && detail.Exists {
				res.TargetName = detail.Name
				if res.TargetNodeKind == "" {
					res.TargetNodeKind = detail.Kind
				}
				if len(res.AncestorIDs) == 0 && len(detail.AncestorIDs) > 0 {
					res.AncestorIDs = detail.AncestorIDs
				}
			}
		}
	}
	return res, nil
}

func (s *Store) resolveApprovers(ctx context.Context, target resolvedTarget, excludeAccountID string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, 8)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || id == excludeAccountID || len(out) >= maxApprovers {
			return
		}
		if _, exists := seen[id]; exists {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if s.ruleGranter != nil {
		if managers, err := s.ruleGranter.ListSpaceManagers(ctx, target.SpaceID); err == nil {
			for _, m := range managers {
				add(m)
			}
		}
	}
	add(target.OwnerAccountID)
	return out
}

func (s *Store) evaluateCaps(ctx context.Context, accountID string, superAdmin bool, target resolvedTarget) ([]string, error) {
	if s.acl == nil {
		return []string{}, nil
	}
	nodeID := ""
	if target.TargetKind == api.TargetNode {
		nodeID = target.TargetID
	}
	dec, err := s.acl.Evaluate(ctx, EvaluateInput{
		SpaceID:     target.SpaceID,
		NodeID:      nodeID,
		AncestorIDs: target.AncestorIDs,
		AccountID:   accountID,
		SuperAdmin:  superAdmin,
	})
	if err != nil {
		return nil, err
	}
	if dec.Capabilities == nil {
		return []string{}, nil
	}
	return dec.Capabilities, nil
}

func (s *Store) findPendingRequest(ctx context.Context, st datastore.Store, requesterID, spaceID, targetID string) (*api.AccessRequest, error) {
	var d accessRequestDoc
	found, err := st.Collection(colRequests).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("requesterAccountId", requesterID),
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("targetId", targetID),
			datastore.Eq("status", api.StatusPending),
		),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	m := toModel(d)
	return &m, nil
}

func hasAllCapabilities(held, needed []string) bool {
	for _, capName := range needed {
		if !slices.Contains(held, capName) {
			return false
		}
	}
	return true
}

func (s *Store) ProbeTarget(ctx context.Context, actorAccountID string, superAdmin bool, spaceID, nodeID string) (api.ProbeResult, error) {
	actorAccountID = strings.TrimSpace(actorAccountID)
	if actorAccountID == "" {
		return api.ProbeResult{}, api.ErrForbidden
	}
	st, err := s.ds()
	if err != nil {
		return api.ProbeResult{}, err
	}
	target, err := s.resolveTarget(ctx, spaceID, nodeID)
	if err != nil {
		return api.ProbeResult{}, err
	}
	caps, err := s.evaluateCaps(ctx, actorAccountID, superAdmin, target)
	if err != nil {
		return api.ProbeResult{}, err
	}
	pending, err := s.findPendingRequest(ctx, st, actorAccountID, target.SpaceID, target.TargetID)
	if err != nil {
		return api.ProbeResult{}, err
	}
	approvers := s.resolveApprovers(ctx, target, actorAccountID)
	hasPreview := slices.Contains(caps, "preview") || slices.Contains(caps, "browse")
	hasEdit := slices.Contains(caps, "edit")
	// Anti-enumeration: never reveal private space/node titles or exact manager counts to unauthorized callers.
	spaceName := target.SpaceName
	targetName := target.TargetName
	targetNodeKind := target.TargetNodeKind
	approverCount := len(approvers)
	if !hasPreview && !superAdmin {
		spaceName = ""
		targetName = ""
		targetNodeKind = ""
		if approverCount > 1 {
			approverCount = 1
		}
	}
	return api.ProbeResult{
		SpaceID:             target.SpaceID,
		SpaceName:           spaceName,
		TargetKind:          target.TargetKind,
		TargetID:            target.TargetID,
		TargetName:          targetName,
		TargetNodeKind:      targetNodeKind,
		CurrentCapabilities: caps,
		HasPreviewAccess:    hasPreview,
		HasEditAccess:       hasEdit,
		CanRequest:          !slices.Contains(caps, "manage_acl"),
		ApproverCount:       approverCount,
		PendingRequest:      pending,
	}, nil
}

func (s *Store) CreateRequest(ctx context.Context, in api.CreateRequestInput) (api.AccessRequest, error) {
	requesterID := strings.TrimSpace(in.RequesterAccountID)
	tier := strings.TrimSpace(in.RequestedTier)
	reason := strings.TrimSpace(in.Reason)
	if requesterID == "" {
		return api.AccessRequest{}, api.ErrForbidden
	}
	neededCaps, validTier := api.CapabilitiesForTier(tier)
	if !validTier || utf8.RuneCountInString(reason) > maxReasonRunes {
		return api.AccessRequest{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.AccessRequest{}, err
	}
	target, err := s.resolveTarget(ctx, in.SpaceID, in.NodeID)
	if err != nil {
		return api.AccessRequest{}, err
	}
	heldCaps, err := s.evaluateCaps(ctx, requesterID, in.SuperAdmin, target)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if hasAllCapabilities(heldCaps, neededCaps) {
		return api.AccessRequest{}, api.ErrAlreadyHasAccess
	}
	existing, err := s.findPendingRequest(ctx, st, requesterID, target.SpaceID, target.TargetID)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if existing != nil {
		return api.AccessRequest{}, api.ErrConflict
	}

	now := s.nowMillis()
	approvers := s.resolveApprovers(ctx, target, requesterID)
	doc := accessRequestDoc{
		RequestID:          newID(),
		SpaceID:            target.SpaceID,
		SpaceName:          target.SpaceName,
		TargetKind:         target.TargetKind,
		TargetID:           target.TargetID,
		TargetAncestorIDs:  target.AncestorIDs,
		TargetName:         target.TargetName,
		TargetNodeKind:     target.TargetNodeKind,
		RequesterAccountID: requesterID,
		RequestedTier:      tier,
		Reason:             reason,
		Status:             api.StatusPending,
		ApproverAccountIDs: approvers,
		RemindCount:        0,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := st.Collection(colRequests).Insert(ctx, doc); err != nil {
		return api.AccessRequest{}, err
	}
	model := toModel(doc)
	s.notifyApprovers(ctx, model, "access_request.created")
	s.publishRealtimeUsers(ctx, approvers, "access_request.created", model)
	return model, nil
}

func (s *Store) ListInbox(ctx context.Context, actorAccountID string, superAdmin bool, filter api.ListInboxFilter) (api.ListResult, error) {
	actorAccountID = strings.TrimSpace(actorAccountID)
	if actorAccountID == "" {
		return api.ListResult{}, api.ErrForbidden
	}
	st, err := s.ds()
	if err != nil {
		return api.ListResult{}, err
	}
	scope := strings.TrimSpace(filter.Scope)
	if scope == "" {
		scope = api.ScopeReview
	}
	if scope != api.ScopeReview && scope != api.ScopeMine {
		return api.ListResult{}, api.ErrInvalidInput
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	var conds []datastore.Filter
	if scope == api.ScopeMine {
		conds = append(conds, datastore.Eq("requesterAccountId", actorAccountID))
	}
	if stFilter := strings.TrimSpace(filter.Status); stFilter != "" {
		conds = append(conds, datastore.Eq("status", stFilter))
	}
	if spFilter := strings.TrimSpace(filter.SpaceID); spFilter != "" {
		conds = append(conds, datastore.Eq("spaceId", spFilter))
	}
	qFilter := datastore.All()
	if len(conds) > 0 {
		qFilter = datastore.And(conds...)
	}

	docs, err := datastore.FindAll[accessRequestDoc](
		ctx,
		st.Collection(colRequests),
		qFilter,
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.ListResult{}, err
	}

	matched := make([]api.AccessRequest, 0, len(docs))
	managerCache := map[string]bool{}
	for _, d := range docs {
		if scope == api.ScopeReview && !superAdmin {
			if d.RequesterAccountID == actorAccountID {
				continue
			}
			allowed := slices.Contains(d.ApproverAccountIDs, actorAccountID)
			if !allowed && s.acl != nil {
				if cached, ok := managerCache[d.SpaceID]; ok {
					allowed = cached
				} else {
					dec, evalErr := s.acl.Evaluate(ctx, EvaluateInput{
						SpaceID:    d.SpaceID,
						AccountID:  actorAccountID,
						SuperAdmin: false,
					})
					allowed = evalErr == nil && slices.Contains(dec.Capabilities, "manage_acl")
					managerCache[d.SpaceID] = allowed
				}
			}
			if !allowed {
				continue
			}
		}
		matched = append(matched, toModel(d))
	}

	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start >= len(matched) {
		return api.ListResult{Items: []api.AccessRequest{}, Total: total, Page: page, PageSize: pageSize}, nil
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return api.ListResult{
		Items:    matched[start:end],
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func (s *Store) canReview(ctx context.Context, actorID string, superAdmin bool, d accessRequestDoc) (bool, error) {
	if superAdmin {
		return true, nil
	}
	if actorID == "" || actorID == d.RequesterAccountID {
		return false, nil
	}
	if s.acl != nil {
		nodeID := ""
		if d.TargetKind == api.TargetNode {
			nodeID = d.TargetID
		}
		dec, err := s.acl.Evaluate(ctx, EvaluateInput{
			SpaceID:     d.SpaceID,
			NodeID:      nodeID,
			AncestorIDs: d.TargetAncestorIDs,
			AccountID:   actorID,
			SuperAdmin:  false,
		})
		if err != nil {
			return false, err
		}
		return slices.Contains(dec.Capabilities, "manage_acl"), nil
	}
	return slices.Contains(d.ApproverAccountIDs, actorID), nil
}

func (s *Store) ApproveRequest(ctx context.Context, in api.ApproveRequestInput) (api.AccessRequest, error) {
	requestID := strings.TrimSpace(in.RequestID)
	reviewerID := strings.TrimSpace(in.ReviewerAccountID)
	reviewNote := strings.TrimSpace(in.ReviewNote)
	if requestID == "" || reviewerID == "" || utf8.RuneCountInString(reviewNote) > maxReviewRunes {
		return api.AccessRequest{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.AccessRequest{}, err
	}
	var doc accessRequestDoc
	found, err := st.Collection(colRequests).FindOne(
		ctx,
		datastore.Eq("requestId", requestID),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if !found {
		return api.AccessRequest{}, api.ErrNotFound
	}
	allowed, err := s.canReview(ctx, reviewerID, in.SuperAdmin, doc)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if !allowed {
		return api.AccessRequest{}, api.ErrForbidden
	}
	if doc.Status != api.StatusPending {
		return api.AccessRequest{}, api.ErrAlreadyResolved
	}

	grantedTier := strings.TrimSpace(in.GrantedTier)
	if grantedTier == "" {
		grantedTier = doc.RequestedTier
	}
	caps, validTier := api.CapabilitiesForTier(grantedTier)
	if !validTier {
		return api.AccessRequest{}, api.ErrInvalidInput
	}
	now := s.nowMillis()
	if in.ExpiresAt != nil && *in.ExpiresAt <= now {
		return api.AccessRequest{}, api.ErrInvalidInput
	}

	inherit := true
	if in.InheritToChildren != nil {
		inherit = *in.InheritToChildren
	}
	// Atomically claim the pending request BEFORE granting ACL rules so concurrent reviewers
	// can never double-grant duplicate rules. Roll back to pending if rule grant fails.
	claimed, err := st.Collection(colRequests).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("requestId", requestID), datastore.Eq("status", api.StatusPending)),
		datastore.NewUpdate().Set("status", "approving").Set("updatedAt", now),
	)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if claimed == 0 {
		return api.AccessRequest{}, api.ErrAlreadyResolved
	}

	var grantedRuleID string
	if s.ruleGranter != nil {
		ruleID, grantErr := s.ruleGranter.GrantUserAccess(ctx, GrantUserAccessInput{
			SpaceID:           doc.SpaceID,
			TargetKind:        doc.TargetKind,
			TargetID:          doc.TargetID,
			TargetAncestorIDs: doc.TargetAncestorIDs,
			UserAccountID:     doc.RequesterAccountID,
			Capabilities:      caps,
			PresetKey:         grantedTier,
			InheritToChildren: inherit,
			ExpiresAt:         in.ExpiresAt,
			Note:              "Approved access request " + doc.RequestID,
			ActorAccountID:    reviewerID,
			Now:               now,
		})
		if grantErr != nil {
			_, _ = st.Collection(colRequests).UpdateOne(
				ctx,
				datastore.And(datastore.Eq("requestId", requestID), datastore.Eq("status", "approving")),
				datastore.NewUpdate().Set("status", api.StatusPending).Set("updatedAt", s.nowMillis()),
			)
			return api.AccessRequest{}, grantErr
		}
		grantedRuleID = ruleID
	}

	upd := datastore.NewUpdate().
		Set("status", api.StatusApproved).
		Set("grantedTier", grantedTier).
		Set("grantedRuleId", grantedRuleID).
		Set("reviewerAccountId", reviewerID).
		Set("reviewNote", reviewNote).
		Set("reviewedAt", now).
		Set("updatedAt", now)
	if in.ExpiresAt != nil {
		upd = upd.Set("grantedExpiresAt", *in.ExpiresAt)
	}
	matched, err := st.Collection(colRequests).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("requestId", requestID), datastore.Eq("status", "approving")),
		upd,
	)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if matched == 0 {
		return api.AccessRequest{}, api.ErrAlreadyResolved
	}

	doc.Status = api.StatusApproved
	doc.GrantedTier = grantedTier
	doc.GrantedRuleID = grantedRuleID
	doc.GrantedExpiresAt = in.ExpiresAt
	doc.ReviewerAccountID = reviewerID
	doc.ReviewNote = reviewNote
	doc.ReviewedAt = &now
	doc.UpdatedAt = now
	model := toModel(doc)

	s.notifyRequester(ctx, model, "access_request.approved")
	s.publishRealtimeUsers(ctx, []string{model.RequesterAccountID}, "access_request.approved", model)
	s.publishRealtimeUsers(ctx, []string{model.RequesterAccountID}, "access_request.resolved", model)
	if s.events != nil {
		_ = s.events.Publish(ctx, domainevents.Event{
			Type:           "access_request.approved",
			SpaceID:        model.SpaceID,
			NodeID:         model.TargetID,
			ActorAccountID: reviewerID,
			Payload: map[string]any{
				"requestId":          model.RequestID,
				"requesterAccountId": model.RequesterAccountID,
				"grantedTier":        model.GrantedTier,
				"grantedRuleId":      model.GrantedRuleID,
			},
		})
	}
	return model, nil
}

func (s *Store) RejectRequest(ctx context.Context, in api.RejectRequestInput) (api.AccessRequest, error) {
	requestID := strings.TrimSpace(in.RequestID)
	reviewerID := strings.TrimSpace(in.ReviewerAccountID)
	reviewNote := strings.TrimSpace(in.ReviewNote)
	if requestID == "" || reviewerID == "" || utf8.RuneCountInString(reviewNote) > maxReviewRunes {
		return api.AccessRequest{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.AccessRequest{}, err
	}
	var doc accessRequestDoc
	found, err := st.Collection(colRequests).FindOne(
		ctx,
		datastore.Eq("requestId", requestID),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if !found {
		return api.AccessRequest{}, api.ErrNotFound
	}
	allowed, err := s.canReview(ctx, reviewerID, in.SuperAdmin, doc)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if !allowed {
		return api.AccessRequest{}, api.ErrForbidden
	}
	if doc.Status != api.StatusPending {
		return api.AccessRequest{}, api.ErrAlreadyResolved
	}
	now := s.nowMillis()
	matched, err := st.Collection(colRequests).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("requestId", requestID), datastore.Eq("status", api.StatusPending)),
		datastore.NewUpdate().
			Set("status", api.StatusRejected).
			Set("reviewerAccountId", reviewerID).
			Set("reviewNote", reviewNote).
			Set("reviewedAt", now).
			Set("updatedAt", now),
	)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if matched == 0 {
		return api.AccessRequest{}, api.ErrAlreadyResolved
	}
	doc.Status = api.StatusRejected
	doc.ReviewerAccountID = reviewerID
	doc.ReviewNote = reviewNote
	doc.ReviewedAt = &now
	doc.UpdatedAt = now
	model := toModel(doc)

	s.notifyRequester(ctx, model, "access_request.rejected")
	s.publishRealtimeUsers(ctx, []string{model.RequesterAccountID}, "access_request.rejected", model)
	return model, nil
}

func (s *Store) RemindRequest(ctx context.Context, actorAccountID, requestID string) (api.AccessRequest, error) {
	actorAccountID = strings.TrimSpace(actorAccountID)
	requestID = strings.TrimSpace(requestID)
	if actorAccountID == "" || requestID == "" {
		return api.AccessRequest{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.AccessRequest{}, err
	}
	var doc accessRequestDoc
	found, err := st.Collection(colRequests).FindOne(
		ctx,
		datastore.Eq("requestId", requestID),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.AccessRequest{}, err
	}
	if !found {
		return api.AccessRequest{}, api.ErrNotFound
	}
	if doc.RequesterAccountID != actorAccountID {
		return api.AccessRequest{}, api.ErrForbidden
	}
	if doc.Status != api.StatusPending {
		return api.AccessRequest{}, api.ErrAlreadyResolved
	}
	now := s.nowMillis()
	if doc.LastRemindedAt != nil && now-*doc.LastRemindedAt < remindCooldownMs {
		return api.AccessRequest{}, api.ErrRateLimited
	}
	nextCount := doc.RemindCount + 1
	_, err = st.Collection(colRequests).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("requestId", requestID), datastore.Eq("status", api.StatusPending)),
		datastore.NewUpdate().
			Set("remindCount", nextCount).
			Set("lastRemindedAt", now).
			Set("updatedAt", now),
	)
	if err != nil {
		return api.AccessRequest{}, err
	}
	doc.RemindCount = nextCount
	doc.LastRemindedAt = &now
	doc.UpdatedAt = now
	model := toModel(doc)
	s.notifyApprovers(ctx, model, "access_request.reminded")
	s.publishRealtimeUsers(ctx, model.ApproverAccountIDs, "access_request.reminded", model)
	return model, nil
}

func (s *Store) notifyApprovers(ctx context.Context, req api.AccessRequest, kind string) {
	if s.notifications == nil || len(req.ApproverAccountIDs) == 0 {
		return
	}
	targetLabel := req.TargetName
	if targetLabel == "" {
		targetLabel = req.SpaceName
	}
	nodeID := ""
	if req.TargetKind == api.TargetNode {
		nodeID = req.TargetID
	}
	for _, approverID := range req.ApproverAccountIDs {
		// Best-effort notification delivery: persisted access request remains authoritative even if notification delivery fails.
		_ = s.notifications.Dispatch(ctx, NotifyInput{
			RecipientAccountID: approverID,
			Kind:               kind,
			Title:              targetLabel,
			Body:               req.Reason,
			SpaceID:            req.SpaceID,
			NodeID:             nodeID,
			ResourceID:         req.RequestID,
			ActorAccountID:     req.RequesterAccountID,
		})
	}
}

func (s *Store) notifyRequester(ctx context.Context, req api.AccessRequest, kind string) {
	if s.notifications == nil || req.RequesterAccountID == "" {
		return
	}
	targetLabel := req.TargetName
	if targetLabel == "" {
		targetLabel = req.SpaceName
	}
	nodeID := ""
	if req.TargetKind == api.TargetNode {
		nodeID = req.TargetID
	}
	// Best-effort notification delivery: persisted decision and ACL grant remain authoritative even if notification delivery fails.
	_ = s.notifications.Dispatch(ctx, NotifyInput{
		RecipientAccountID: req.RequesterAccountID,
		Kind:               kind,
		Title:              targetLabel,
		Body:               req.ReviewNote,
		SpaceID:            req.SpaceID,
		NodeID:             nodeID,
		ResourceID:         req.RequestID,
		ActorAccountID:     req.ReviewerAccountID,
	})
}

func (s *Store) publishRealtimeUsers(ctx context.Context, accountIDs []string, event string, req api.AccessRequest) {
	if s.realtime == nil || len(accountIDs) == 0 {
		return
	}
	nodeID := ""
	if req.TargetKind == api.TargetNode {
		nodeID = req.TargetID
	}
	payload, err := json.Marshal(map[string]any{
		"requestId":     req.RequestID,
		"spaceId":       req.SpaceID,
		"nodeId":        nodeID,
		"targetKind":    req.TargetKind,
		"targetId":      req.TargetID,
		"status":        req.Status,
		"requestedTier": req.RequestedTier,
		"grantedTier":   req.GrantedTier,
	})
	if err != nil {
		return
	}
	for _, uid := range accountIDs {
		// Best-effort realtime hint: clients can also refresh via HTTP inbox/probe if WebSocket delivery drops.
		_ = realtime.PublishUser(ctx, s.realtime, uid, event, payload)
	}
}

package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/approvals"
)

// Optional structural escalation ports (zero cross-leaf Go imports).

type spaceManagersFinder interface {
	ListSpaceManagers(ctx context.Context, spaceID string) ([]string, error)
}

type TeamSummary = struct {
	TeamID          string
	Slug            string
	Name            string
	Kind            string
	ParentTeamID    string
	AncestorTeamIDs []string
	MemberCount     int64
}

// TeamsMembership structurally matches teams.membership@1.
type TeamsMembership interface {
	ResolveAccountTeams(ctx context.Context, accountID string) (direct []string, effective []string, err error)
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
	MembershipEpoch(ctx context.Context) (int64, error)
}

type teamManagersFinder interface {
	ResolveAccountManagers(ctx context.Context, accountID string) ([]string, error)
}

type TeamMembershipEntry = struct {
	TeamID          string
	TeamName        string
	Role            string
	AncestorTeamIDs []string
}

type OrgCeilingEntry = struct {
	TeamID            string
	TeamName          string
	DeniedPermissions []string
}

type AccountOrgContext = struct {
	DirectTeams      []TeamMembershipEntry
	EffectiveTeamIDs []string
	ManagedTeamIDs   []string
	OrgCeilings      []OrgCeilingEntry
	ManagerAccountID string
	AncestorManagers []string
	PrimaryTeamID    string
	SubordinateIDs   []string
}

type TeamOwnerRef = struct {
	TeamID          string
	TeamName        string
	LeadAccountID   string
	OwnerAccountIDs []string
}

type orgContextReader interface {
	ResolveAccountOrgContext(ctx context.Context, accountID string) (AccountOrgContext, error)
	ResolveTeamOwners(ctx context.Context, teamID string, includeAncestors bool) ([]TeamOwnerRef, error)
}

type delegationRecordDoc struct {
	FromAccountID string `ds:"fromAccountId"`
	ToAccountID   string `ds:"toAccountId"`
	Reason        string `ds:"reason,omitempty"`
	DelegatedBy   string `ds:"delegatedBy"`
	DelegatedAt   int64  `ds:"delegatedAt"`
}

type approvalStageDoc struct {
	Index                int                   `ds:"index"`
	Name                 string                `ds:"name"`
	ApproverMode         string                `ds:"approverMode,omitempty"`
	Status               string                `ds:"status"`
	ReviewerAccountIDs   []string              `ds:"reviewerAccountIds,omitempty"`
	RequiredApprovals    int                   `ds:"requiredApprovals"`
	Approvals            []approvalVoteDoc     `ds:"approvals,omitempty"`
	Delegations          []delegationRecordDoc `ds:"delegations,omitempty"`
	SLAHours             int                   `ds:"slaHours,omitempty"`
	DueAt                int64                 `ds:"dueAt,omitempty"`
	EscalationAccountIDs []string              `ds:"escalationAccountIds,omitempty"`
	EscalateToSuperior   bool                  `ds:"escalateToSuperior,omitempty"`
	EscalatedAt          *int64                `ds:"escalatedAt,omitempty"`
	EscalatedTo          []string              `ds:"escalatedTo,omitempty"`
	CompletedAt          *int64                `ds:"completedAt,omitempty"`
}

func dedupeIDs(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		t := strings.TrimSpace(r)
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func collectAllReviewers(stages []approvalStageDoc) []string {
	out := make([]string, 0)
	for _, st := range stages {
		for _, id := range st.ReviewerAccountIDs {
			if id != "" && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		for _, id := range st.EscalatedTo {
			if id != "" && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// effectiveStages normalizes legacy single-stage requestDoc rows into a 1-element slice.
func effectiveStages(d requestDoc) []approvalStageDoc {
	if len(d.Stages) > 0 {
		out := make([]approvalStageDoc, len(d.Stages))
		for i, st := range d.Stages {
			cp := st
			cp.Index = i
			cp.ReviewerAccountIDs = slices.Clone(st.ReviewerAccountIDs)
			cp.Approvals = slices.Clone(st.Approvals)
			cp.Delegations = slices.Clone(st.Delegations)
			cp.EscalationAccountIDs = slices.Clone(st.EscalationAccountIDs)
			cp.EscalatedTo = slices.Clone(st.EscalatedTo)
			out[i] = cp
		}
		return out
	}
	req := d.RequiredApprovals
	if req <= 0 {
		req = 1
	}
	stStatus := api.StageActive
	switch d.Status {
	case api.StatusApproved:
		stStatus = api.StageApproved
	case api.StatusRejected:
		stStatus = api.StageRejected
	case api.StatusWithdrawn, api.StatusExpired:
		stStatus = api.StageSkipped
	}
	return []approvalStageDoc{{
		Index:              0,
		Name:               "Approval",
		Status:             stStatus,
		ReviewerAccountIDs: slices.Clone(d.ReviewerAccountIDs),
		RequiredApprovals:  req,
		Approvals:          slices.Clone(d.Approvals),
		CompletedAt:        d.DecidedAt,
	}}
}

func toApprovalStages(docs []approvalStageDoc) []api.ApprovalStage {
	out := make([]api.ApprovalStage, 0, len(docs))
	for i, d := range docs {
		revs := d.ReviewerAccountIDs
		if revs == nil {
			revs = []string{}
		}
		votes := make([]api.ApprovalRecord, 0, len(d.Approvals))
		for _, v := range d.Approvals {
			votes = append(votes, api.ApprovalRecord{
				AccountID:  v.AccountID,
				ReviewNote: v.ReviewNote,
				ApprovedAt: v.ApprovedAt,
			})
		}
		dels := make([]api.DelegationRecord, 0, len(d.Delegations))
		for _, dl := range d.Delegations {
			dels = append(dels, api.DelegationRecord{
				FromAccountID: dl.FromAccountID,
				ToAccountID:   dl.ToAccountID,
				Reason:        dl.Reason,
				DelegatedBy:   dl.DelegatedBy,
				DelegatedAt:   dl.DelegatedAt,
			})
		}
		escTargets := d.EscalationAccountIDs
		if escTargets == nil {
			escTargets = []string{}
		}
		escTo := d.EscalatedTo
		if escTo == nil {
			escTo = []string{}
		}
		req := d.RequiredApprovals
		if req <= 0 {
			req = 1
		}
		mode := d.ApproverMode
		if mode == "" {
			mode = api.ApproverModeExplicit
		}
		out = append(out, api.ApprovalStage{
			Index:                i,
			Name:                 d.Name,
			ApproverMode:         mode,
			Status:               d.Status,
			ReviewerAccountIDs:   revs,
			RequiredApprovals:    req,
			Approvals:            votes,
			Delegations:          dels,
			SLAHours:             d.SLAHours,
			DueAt:                d.DueAt,
			EscalationAccountIDs: escTargets,
			EscalateToSuperior:   d.EscalateToSuperior,
			EscalatedAt:          d.EscalatedAt,
			EscalatedTo:          escTo,
			CompletedAt:          d.CompletedAt,
		})
	}
	return out
}

func normalizeApproverMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", api.ApproverModeExplicit:
		return api.ApproverModeExplicit, true
	case api.ApproverModeDirectManager:
		return api.ApproverModeDirectManager, true
	case api.ApproverModeDepartmentOwner:
		return api.ApproverModeDepartmentOwner, true
	default:
		return "", false
	}
}

func (s *Store) resolveOrgStageReviewers(ctx context.Context, spaceID, submitterID, mode string, allowSelf bool) []string {
	if s == nil || submitterID == "" || mode == api.ApproverModeExplicit {
		return nil
	}
	var candidates []string
	if s.teams != nil {
		if reader, ok := s.teams.(orgContextReader); ok {
			if orgCtx, err := reader.ResolveAccountOrgContext(ctx, submitterID); err == nil {
				switch mode {
				case api.ApproverModeDirectManager:
					if orgCtx.ManagerAccountID != "" && (allowSelf || orgCtx.ManagerAccountID != submitterID) {
						candidates = append(candidates, orgCtx.ManagerAccountID)
					} else {
						for _, anc := range orgCtx.AncestorManagers {
							if anc != "" && (allowSelf || anc != submitterID) {
								candidates = append(candidates, anc)
								break
							}
						}
					}
				case api.ApproverModeDepartmentOwner:
					teamID := orgCtx.PrimaryTeamID
					if teamID == "" && len(orgCtx.DirectTeams) > 0 {
						teamID = orgCtx.DirectTeams[0].TeamID
					}
					if teamID != "" {
						if refs, rErr := reader.ResolveTeamOwners(ctx, teamID, true); rErr == nil {
							// Walk from primary team up ancestors until at least one eligible non-self owner/lead is found.
							for _, ref := range refs {
								var tier []string
								if ref.LeadAccountID != "" && (allowSelf || ref.LeadAccountID != submitterID) {
									tier = append(tier, ref.LeadAccountID)
								}
								for _, oid := range ref.OwnerAccountIDs {
									if oid != "" && (allowSelf || oid != submitterID) && !slices.Contains(tier, oid) {
										tier = append(tier, oid)
									}
								}
								if len(tier) > 0 {
									candidates = append(candidates, tier...)
									break
								}
							}
						}
					}
				}
			}
		}
	}
	// Fall back to target space managers / department stewards when org lookup yields no eligible owners.
	if len(candidates) == 0 && mode == api.ApproverModeDepartmentOwner && s.acl != nil && strings.TrimSpace(spaceID) != "" {
		if finder, ok := s.acl.(spaceManagersFinder); ok {
			if mgrs, mErr := finder.ListSpaceManagers(ctx, spaceID); mErr == nil {
				for _, mgr := range mgrs {
					uid := strings.TrimSpace(mgr)
					if uid != "" && (allowSelf || uid != submitterID) {
						candidates = append(candidates, uid)
					}
				}
			}
		}
	}
	return dedupeIDs(candidates)
}

func (s *Store) buildSubmitStagesForActor(ctx context.Context, in api.SubmitInput, cfg cfgpkg.Settings) ([]approvalStageDoc, error) {
	if len(in.Stages) > 0 {
		resolved := make([]api.StageSpec, len(in.Stages))
		for i, sp := range in.Stages {
			mode, ok := normalizeApproverMode(sp.ApproverMode)
			if !ok {
				return nil, api.ErrInvalidInput
			}
			sp.ApproverMode = mode
			if mode != api.ApproverModeExplicit {
				orgRevs := s.resolveOrgStageReviewers(ctx, in.SpaceID, in.Actor.AccountID, mode, cfg.AllowSelfApproval)
				sp.ReviewerAccountIDs = dedupeIDs(append(orgRevs, sp.ReviewerAccountIDs...))
			}
			resolved[i] = sp
		}
		in.Stages = resolved
	} else if len(dedupeIDs(in.ReviewerAccountIDs)) == 0 && s.acl != nil && strings.TrimSpace(in.SpaceID) != "" {
		if finder, ok := s.acl.(spaceManagersFinder); ok {
			if mgrs, mErr := finder.ListSpaceManagers(ctx, in.SpaceID); mErr == nil {
				var snap []string
				for _, mgr := range mgrs {
					uid := strings.TrimSpace(mgr)
					if uid != "" && (cfg.AllowSelfApproval || uid != in.Actor.AccountID) {
						snap = append(snap, uid)
					}
				}
				if len(snap) > 0 {
					in.ReviewerAccountIDs = dedupeIDs(snap)
				}
			}
		}
	}
	return buildSubmitStages(in, cfg)
}

func buildSubmitStages(in api.SubmitInput, cfg cfgpkg.Settings) ([]approvalStageDoc, error) {
	if len(in.Stages) == 0 {
		reviewers := dedupeIDs(in.ReviewerAccountIDs)
		reqApprovals := in.RequiredApprovals
		if reqApprovals <= 0 {
			reqApprovals = cfg.DefaultRequiredApprovals
			if len(reviewers) > 0 && reqApprovals > len(reviewers) {
				reqApprovals = len(reviewers)
			}
		} else if reqApprovals > 10 || (len(reviewers) > 0 && reqApprovals > len(reviewers)) {
			return nil, api.ErrInvalidInput
		}
		sla := cfg.DefaultStageSLAHours
		return []approvalStageDoc{{
			Index:              0,
			Name:               "Stage 1",
			Status:             api.StageActive,
			ReviewerAccountIDs: reviewers,
			RequiredApprovals:  reqApprovals,
			SLAHours:           sla,
			DueAt:              in.Now + int64(sla)*3600*1000,
		}}, nil
	}
	if len(in.Stages) > cfg.MaxStages {
		return nil, api.ErrInvalidInput
	}
	out := make([]approvalStageDoc, 0, len(in.Stages))
	for i, sp := range in.Stages {
		revs := dedupeIDs(sp.ReviewerAccountIDs)
		req := sp.RequiredApprovals
		if req <= 0 {
			req = cfg.DefaultRequiredApprovals
			if len(revs) > 0 && req > len(revs) {
				req = len(revs)
			}
		} else if req > 10 || (len(revs) > 0 && req > len(revs)) {
			return nil, api.ErrInvalidInput
		}
		sla := sp.SLAHours
		if sla <= 0 {
			sla = cfg.DefaultStageSLAHours
		}
		if sla > 720 {
			return nil, api.ErrInvalidInput
		}
		name := strings.TrimSpace(sp.Name)
		if name == "" {
			name = fmt.Sprintf("Stage %d", i+1)
		}
		status := api.StagePending
		var dueAt int64
		if i == 0 {
			status = api.StageActive
			dueAt = in.Now + int64(sla)*3600*1000
		}
		mode, ok := normalizeApproverMode(sp.ApproverMode)
		if !ok {
			return nil, api.ErrInvalidInput
		}
		out = append(out, approvalStageDoc{
			Index:                i,
			Name:                 name,
			ApproverMode:         mode,
			Status:               status,
			ReviewerAccountIDs:   revs,
			RequiredApprovals:    req,
			SLAHours:             sla,
			DueAt:                dueAt,
			EscalationAccountIDs: dedupeIDs(sp.EscalationAccountIDs),
			EscalateToSuperior:   sp.EscalateToSuperior,
		})
	}
	return out, nil
}

func (s *Store) canApproveStage(ctx context.Context, doc requestDoc, stage approvalStageDoc, actor api.Actor, cfg cfgpkg.Settings) (bool, error) {
	if actor.SuperAdmin {
		return true, nil
	}
	targetID, anc, err := s.targetAncestors(ctx, doc.SpaceID, doc.NodeID, doc.ParentID)
	if err != nil {
		return false, err
	}
	if len(stage.ReviewerAccountIDs) > 0 {
		if slices.Contains(stage.ReviewerAccountIDs, actor.AccountID) {
			if ok, bErr := s.evalCap(ctx, doc.SpaceID, targetID, anc, actor, capBrowse); bErr == nil && ok {
				return true, nil
			}
			return s.evalCap(ctx, doc.SpaceID, targetID, anc, actor, capManageACL)
		}
		if cfg.EnforceDesignatedReviewers && !cfg.AllowStageDelegation {
			return false, nil
		}
	}
	return s.evalCap(ctx, doc.SpaceID, targetID, anc, actor, capManageACL)
}

// Delegate transfers a review slot on the active stage to another authorized user.
func (s *Store) Delegate(ctx context.Context, in api.DelegateInput) (api.Request, error) {
	return s.delegate(ctx, in, false)
}

// AdminDelegate reassigns a review slot on the active stage by admin intervention,
// bypassing the user-facing allowStageDelegation restriction while keeping audit trail and notifications.
func (s *Store) AdminDelegate(ctx context.Context, in api.DelegateInput) (api.Request, error) {
	return s.delegate(ctx, in, true)
}

func (s *Store) delegate(ctx context.Context, in api.DelegateInput, adminOverride bool) (api.Request, error) {
	cfg := cfgpkg.LoadSettings(ctx, s.runtimeCfg)
	if !adminOverride {
		if !cfg.Enabled {
			return api.Request{}, api.ErrDisabled
		}
		if !cfg.AllowStageDelegation {
			return api.Request{}, api.ErrDelegationDisabled
		}
	}
	toID := strings.TrimSpace(in.ToAccountID)
	if toID == "" {
		return api.Request{}, api.ErrInvalidInput
	}
	now := in.Now
	if now <= 0 {
		now = clock.Now(s.clock).UnixMilli()
	}
	st, err := s.store()
	if err != nil {
		return api.Request{}, err
	}
	col := st.Collection(colRequests)

	// rtt-guard:bounded max 4 optimistic CAS attempts for stage delegation
	for attempt := 0; attempt < 4; attempt++ {
		var doc requestDoc
		if strings.TrimSpace(in.SpaceID) != "" {
			doc, err = s.loadDoc(ctx, in.SpaceID, in.RequestID)
		} else {
			doc, err = s.loadDocByID(ctx, in.RequestID)
		}
		if err != nil {
			return api.Request{}, err
		}
		if doc.Status != api.StatusPending {
			return api.Request{}, api.ErrAlreadyDecided
		}
		if doc.ExpiresAt > 0 && doc.ExpiresAt <= now {
			return api.Request{}, api.ErrAlreadyDecided
		}
		if !cfg.AllowSelfApproval && toID == doc.SubmitterAccountID {
			return api.Request{}, api.ErrSelfApproval
		}
		stages := effectiveStages(doc)
		idx := doc.CurrentStageIndex
		if idx < 0 || idx >= len(stages) {
			return api.Request{}, api.ErrAlreadyDecided
		}
		cur := stages[idx]

		targetID, anc, ancErr := s.targetAncestors(ctx, doc.SpaceID, doc.NodeID, doc.ParentID)
		if ancErr != nil {
			if !adminOverride {
				return api.Request{}, ancErr
			}
			targetID, anc = "", nil
		}

		isManager := adminOverride || in.Actor.SuperAdmin
		if !isManager {
			if ok, mErr := s.evalCap(ctx, doc.SpaceID, targetID, anc, in.Actor, capManageACL); mErr == nil && ok {
				isManager = true
			}
		}
		isStageReviewer := slices.Contains(cur.ReviewerAccountIDs, in.Actor.AccountID)
		if !adminOverride && !isStageReviewer && !isManager {
			return api.Request{}, api.ErrForbidden
		}
		fromID := strings.TrimSpace(in.FromAccountID)
		if fromID == "" {
			if !adminOverride && isStageReviewer {
				fromID = in.Actor.AccountID
			} else if len(cur.ReviewerAccountIDs) == 1 {
				fromID = cur.ReviewerAccountIDs[0]
			}
		}
		if !adminOverride && fromID != "" && fromID != in.Actor.AccountID && !isManager {
			return api.Request{}, api.ErrForbidden
		}
		if fromID != "" && fromID == toID {
			return api.Request{}, api.ErrInvalidInput
		}

		// Verify target delegate can access the space/node.
		if !adminOverride || s.acl != nil {
			delegateActor := api.Actor{AccountID: toID}
			canBrowse, bErr := s.evalCap(ctx, doc.SpaceID, targetID, anc, delegateActor, capBrowse)
			canManage, _ := s.evalCap(ctx, doc.SpaceID, targetID, anc, delegateActor, capManageACL)
			if (bErr != nil || !canBrowse) && !canManage {
				return api.Request{}, api.ErrForbidden
			}
		}

		nextRevs := make([]string, 0, len(cur.ReviewerAccountIDs)+1)
		replaced := false
		for _, r := range cur.ReviewerAccountIDs {
			if fromID != "" && r == fromID {
				if !slices.Contains(nextRevs, toID) {
					nextRevs = append(nextRevs, toID)
				}
				replaced = true
				continue
			}
			if !slices.Contains(nextRevs, r) {
				nextRevs = append(nextRevs, r)
			}
		}
		if !replaced && !slices.Contains(nextRevs, toID) {
			nextRevs = append(nextRevs, toID)
		}
		cur.ReviewerAccountIDs = nextRevs
		cur.Delegations = append(cur.Delegations, delegationRecordDoc{
			FromAccountID: fromID,
			ToAccountID:   toID,
			Reason:        strings.TrimSpace(in.Reason),
			DelegatedBy:   in.Actor.AccountID,
			DelegatedAt:   now,
		})
		stages[idx] = cur

		nextUpdatedAt := now
		if nextUpdatedAt <= doc.UpdatedAt {
			nextUpdatedAt = doc.UpdatedAt + 1
		}
		var updated requestDoc
		found, uErr := col.FindOneAndUpdate(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", doc.SpaceID),
				datastore.Eq("requestId", doc.RequestID),
				datastore.Eq("status", api.StatusPending),
				datastore.Eq("updatedAt", doc.UpdatedAt),
			),
			datastore.NewUpdate().
				Set("stages", stages).
				Set("currentStageIndex", idx).
				Set("reviewerAccountIds", cur.ReviewerAccountIDs).
				Set("allReviewerAccountIds", collectAllReviewers(stages)).
				Set("updatedAt", nextUpdatedAt),
			&updated,
			datastore.WithReturnAfter(true),
		)
		if uErr != nil {
			return api.Request{}, uErr
		}
		if !found {
			continue
		}
		s.emit(ctx, "approval.delegated", updated, in.Actor.AccountID)
		s.notify(ctx, []string{toID}, "approval.delegated", updated.Title, strings.TrimSpace(in.Reason), updated, in.Actor.AccountID)
		return toRequest(updated), nil
	}
	return api.Request{}, api.ErrAlreadyDecided
}

// Remind sends a cooldown-guarded reminder notification to pending reviewers on the active stage.
func (s *Store) Remind(ctx context.Context, in api.RemindInput) (api.Request, error) {
	return s.remind(ctx, in, false)
}

// AdminRemind sends a cooldown-guarded reminder notification to pending reviewers on behalf of an administrator.
func (s *Store) AdminRemind(ctx context.Context, in api.RemindInput) (api.Request, error) {
	return s.remind(ctx, in, true)
}

func (s *Store) remind(ctx context.Context, in api.RemindInput, adminOverride bool) (api.Request, error) {
	cfg := cfgpkg.LoadSettings(ctx, s.runtimeCfg)
	now := in.Now
	if now <= 0 {
		now = clock.Now(s.clock).UnixMilli()
	}
	cooldownMs := int64(cfg.RemindCooldownMinutes) * 60 * 1000
	st, err := s.store()
	if err != nil {
		return api.Request{}, err
	}
	col := st.Collection(colRequests)

	// rtt-guard:bounded max 4 optimistic CAS attempts for reminder cooldown update
	for attempt := 0; attempt < 4; attempt++ {
		var doc requestDoc
		if strings.TrimSpace(in.SpaceID) != "" {
			doc, err = s.loadDoc(ctx, in.SpaceID, in.RequestID)
		} else {
			doc, err = s.loadDocByID(ctx, in.RequestID)
		}
		if err != nil {
			return api.Request{}, err
		}
		if !adminOverride {
			allowed := in.Actor.SuperAdmin || doc.SubmitterAccountID == in.Actor.AccountID
			if !allowed {
				targetID, anc, ancErr := s.targetAncestors(ctx, doc.SpaceID, doc.NodeID, doc.ParentID)
				if ancErr != nil {
					targetID, anc = "", nil
				}
				canManage, mErr := s.evalCap(ctx, doc.SpaceID, targetID, anc, in.Actor, capManageACL)
				if mErr != nil {
					return api.Request{}, mErr
				}
				allowed = canManage
			}
			if !allowed {
				return api.Request{}, api.ErrForbidden
			}
		}
		if doc.Status != api.StatusPending {
			return api.Request{}, api.ErrAlreadyDecided
		}
		if doc.ExpiresAt > 0 && doc.ExpiresAt <= now {
			return api.Request{}, api.ErrAlreadyDecided
		}
		stages := effectiveStages(doc)
		idx := doc.CurrentStageIndex
		if idx < 0 || idx >= len(stages) {
			return api.Request{}, api.ErrAlreadyDecided
		}
		cur := stages[idx]

		if doc.LastRemindedAt > 0 && now-doc.LastRemindedAt < cooldownMs {
			remMs := cooldownMs - (now - doc.LastRemindedAt)
			retrySec := int((remMs + 999) / 1000)
			if retrySec < 1 {
				retrySec = 1
			}
			return api.Request{}, api.RemindCooldownError{RetryAfterSeconds: retrySec}
		}

		voted := make(map[string]struct{}, len(cur.Approvals))
		for _, v := range cur.Approvals {
			voted[v.AccountID] = struct{}{}
		}
		pendingReviewers := make([]string, 0, len(cur.ReviewerAccountIDs))
		for _, rev := range cur.ReviewerAccountIDs {
			uid := strings.TrimSpace(rev)
			if uid == "" {
				continue
			}
			if _, done := voted[uid]; done {
				continue
			}
			if !slices.Contains(pendingReviewers, uid) {
				pendingReviewers = append(pendingReviewers, uid)
			}
		}
		if len(pendingReviewers) == 0 && len(cur.ReviewerAccountIDs) == 0 && s.acl != nil {
			if finder, ok := s.acl.(spaceManagersFinder); ok {
				if mgrs, mErr := finder.ListSpaceManagers(ctx, doc.SpaceID); mErr == nil {
					for _, mgr := range mgrs {
						uid := strings.TrimSpace(mgr)
						if uid == "" || (!cfg.AllowSelfApproval && uid == doc.SubmitterAccountID) {
							continue
						}
						if _, done := voted[uid]; done {
							continue
						}
						if !slices.Contains(pendingReviewers, uid) {
							pendingReviewers = append(pendingReviewers, uid)
						}
					}
				}
			}
		}

		nextUpdatedAt := now
		if nextUpdatedAt <= doc.UpdatedAt {
			nextUpdatedAt = doc.UpdatedAt + 1
		}
		var updated requestDoc
		found, uErr := col.FindOneAndUpdate(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", doc.SpaceID),
				datastore.Eq("requestId", doc.RequestID),
				datastore.Eq("status", api.StatusPending),
				datastore.Eq("updatedAt", doc.UpdatedAt),
			),
			datastore.NewUpdate().
				Set("lastRemindedAt", now).
				Inc("remindCount", int64(1)).
				Set("updatedAt", nextUpdatedAt),
			&updated,
			datastore.WithReturnAfter(true),
		)
		if uErr != nil {
			return api.Request{}, uErr
		}
		if !found {
			continue
		}
		body := strings.TrimSpace(in.Note)
		if body == "" {
			if cur.Name != "" {
				body = "Reminder: approval pending on " + cur.Name
			} else {
				body = "Reminder: approval pending"
			}
		}
		s.emit(ctx, "approval.reminded", updated, in.Actor.AccountID)
		s.notify(ctx, pendingReviewers, "approval.reminded", updated.Title, body, updated, in.Actor.AccountID)
		return toRequest(updated), nil
	}
	return api.Request{}, api.ErrAlreadyDecided
}

// ListMyApprovals returns approval requests across all spaces for the caller's personal workbench.
func (s *Store) ListMyApprovals(ctx context.Context, role, status string, actor api.Actor, page, pageSize int) ([]api.Request, int64, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		role = api.MyRolePendingReview
	}
	filters := make([]datastore.Filter, 0, 3)
	switch role {
	case api.MyRolePendingReview:
		filters = append(filters,
			datastore.Eq("status", api.StatusPending),
			datastore.ArrayContains("reviewerAccountIds", actor.AccountID),
		)
	case api.MyRoleSubmitted:
		filters = append(filters, datastore.Eq("submitterAccountId", actor.AccountID))
		if stFilter := strings.TrimSpace(status); stFilter != "" {
			filters = append(filters, datastore.Eq("status", stFilter))
		}
	case api.MyRoleAll:
		filters = append(filters, datastore.Or(
			datastore.Eq("submitterAccountId", actor.AccountID),
			datastore.ArrayContains("reviewerAccountIds", actor.AccountID),
			datastore.ArrayContains("allReviewerAccountIds", actor.AccountID),
		))
		if stFilter := strings.TrimSpace(status); stFilter != "" {
			filters = append(filters, datastore.Eq("status", stFilter))
		}
	default:
		return nil, 0, api.ErrInvalidInput
	}
	filter := datastore.And(filters...)
	col := st.Collection(colRequests)

	if role == api.MyRolePendingReview {
		// Filter out items where caller already voted on the active stage.
		allDocs, err := datastore.FindAll[requestDoc](ctx, col, filter,
			datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("requestId")),
			datastore.WithLimit(500),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return nil, 0, err
		}
		eligible := make([]api.Request, 0, len(allDocs))
		for _, d := range allDocs {
			stages := effectiveStages(d)
			idx := d.CurrentStageIndex
			if idx < 0 || idx >= len(stages) {
				continue
			}
			alreadyVoted := false
			for _, v := range stages[idx].Approvals {
				if v.AccountID == actor.AccountID {
					alreadyVoted = true
					break
				}
			}
			if alreadyVoted {
				continue
			}
			eligible = append(eligible, toRequest(d))
		}
		total := int64(len(eligible))
		start := (page - 1) * pageSize
		if start >= len(eligible) {
			return []api.Request{}, total, nil
		}
		end := start + pageSize
		if end > len(eligible) {
			end = len(eligible)
		}
		return eligible[start:end], total, nil
	}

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

func isOverduePending(d requestDoc, now int64) bool {
	if d.Status != api.StatusPending {
		return false
	}
	if d.ExpiresAt > 0 && d.ExpiresAt <= now {
		return true
	}
	stages := effectiveStages(d)
	if d.CurrentStageIndex >= 0 && d.CurrentStageIndex < len(stages) {
		cur := stages[d.CurrentStageIndex]
		if cur.DueAt > 0 && cur.DueAt <= now {
			return true
		}
	}
	return false
}

func (s *Store) hydrateRequests(ctx context.Context, items []api.Request) {
	if len(items) == 0 {
		return
	}
	spaceNames := make(map[string]string)
	nodeNames := make(map[string]map[string]string)

	if s.metadata != nil {
		spaceIDs := make([]string, 0)
		nodesBySpace := make(map[string][]string)
		for _, it := range items {
			if it.SpaceID != "" && !slices.Contains(spaceIDs, it.SpaceID) {
				spaceIDs = append(spaceIDs, it.SpaceID)
			}
			if it.SpaceID != "" && it.NodeID != "" {
				list := nodesBySpace[it.SpaceID]
				if !slices.Contains(list, it.NodeID) {
					nodesBySpace[it.SpaceID] = append(list, it.NodeID)
				}
			}
		}
		for _, sid := range spaceIDs {
			if brief, err := s.metadata.GetSpaceBrief(ctx, sid); err == nil && brief.Exists && brief.Name != "" {
				spaceNames[sid] = brief.Name
			}
		}
		batchReader, hasBatch := s.metadata.(batchNodeDetailReader)
		for sid, nids := range nodesBySpace {
			byNode := make(map[string]string, len(nids))
			if hasBatch {
				if details, err := batchReader.BatchNodeDetails(ctx, sid, nids); err == nil {
					for nid, det := range details {
						if det.Exists && det.Name != "" {
							byNode[nid] = det.Name
						}
					}
				}
			} else {
				for _, nid := range nids {
					if det, err := s.metadata.GetNodeDetail(ctx, sid, nid); err == nil && det.Exists && det.Name != "" {
						byNode[nid] = det.Name
					}
				}
			}
			nodeNames[sid] = byNode
		}
	}

	for i := range items {
		if nm := spaceNames[items[i].SpaceID]; nm != "" {
			items[i].SpaceName = nm
		}
		if items[i].NodeID != "" {
			if nm := nodeNames[items[i].SpaceID][items[i].NodeID]; nm != "" {
				items[i].NodeName = nm
			}
		}
		if items[i].NodeName == "" && items[i].TargetName != "" {
			items[i].NodeName = items[i].TargetName
		}
	}
}

// AdminList returns a cross-space paginated approval supervision queue hydrated with space and node names.
func (s *Store) AdminList(ctx context.Context, in api.AdminListFilter) ([]api.Request, int64, error) {
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	page := in.Page
	if page < 1 {
		page = 1
	}
	pageSize := in.PageSize
	if pageSize < 1 {
		pageSize = 30
	}
	if pageSize > 100 {
		pageSize = 100
	}
	now := in.Now
	if now <= 0 {
		now = clock.Now(s.clock).UnixMilli()
	}

	filters := make([]datastore.Filter, 0, 5)
	if sid := strings.TrimSpace(in.SpaceID); sid != "" {
		filters = append(filters, datastore.Eq("spaceId", sid))
	}
	status := strings.TrimSpace(in.Status)
	if status != "" {
		filters = append(filters, datastore.Eq("status", status))
	}
	if in.EscalatedOnly {
		filters = append(filters, datastore.Gt("escalationCount", 0))
	}
	if sub := strings.TrimSpace(in.SubmitterAccountID); sub != "" {
		filters = append(filters, datastore.Eq("submitterAccountId", sub))
	}
	if rev := strings.TrimSpace(in.ReviewerAccountID); rev != "" {
		filters = append(filters, datastore.Or(
			datastore.ArrayContains("reviewerAccountIds", rev),
			datastore.ArrayContains("allReviewerAccountIds", rev),
		))
	}

	col := st.Collection(colRequests)

	if in.OverdueOnly {
		if status != "" && status != api.StatusPending {
			return []api.Request{}, 0, nil
		}
		if status == "" {
			filters = append(filters, datastore.Eq("status", api.StatusPending))
		}
		candidates, err := datastore.FindAll[requestDoc](
			ctx,
			col,
			datastore.And(filters...),
			datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("requestId")),
			datastore.WithLimit(1000),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return nil, 0, err
		}
		matched := make([]api.Request, 0, len(candidates))
		for _, d := range candidates {
			if isOverduePending(d, now) {
				matched = append(matched, toRequest(d))
			}
		}
		total := int64(len(matched))
		start := (page - 1) * pageSize
		if start >= len(matched) {
			return []api.Request{}, total, nil
		}
		end := start + pageSize
		if end > len(matched) {
			end = len(matched)
		}
		out := matched[start:end]
		s.hydrateRequests(ctx, out)
		return out, total, nil
	}

	filter := datastore.And(filters...)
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
	s.hydrateRequests(ctx, out)
	return out, total, nil
}

// AdminSummary aggregates organization-wide approval workload, SLA overdue counts, and turnaround latency.
func (s *Store) AdminSummary(ctx context.Context, now int64) (api.ApprovalSummary, error) {
	st, err := s.store()
	if err != nil {
		return api.ApprovalSummary{}, err
	}
	col := st.Collection(colRequests)
	var out api.ApprovalSummary
	if n, err := col.Count(ctx, datastore.Eq("status", api.StatusPending)); err == nil {
		out.PendingCount = n
	}
	if n, err := col.Count(ctx, datastore.Eq("status", api.StatusApproved)); err == nil {
		out.ApprovedCount = n
	}
	if n, err := col.Count(ctx, datastore.Eq("status", api.StatusRejected)); err == nil {
		out.RejectedCount = n
	}
	if n, err := col.Count(ctx, datastore.Eq("status", api.StatusWithdrawn)); err == nil {
		out.WithdrawnCount = n
	}
	if n, err := col.Count(ctx, datastore.Eq("status", api.StatusExpired)); err == nil {
		out.ExpiredCount = n
	}

	pendingDocs, err := datastore.FindAll[requestDoc](ctx, col, datastore.Eq("status", api.StatusPending), datastore.WithLimit(1000))
	if err == nil {
		for _, d := range pendingDocs {
			if d.EscalationCount > 0 {
				out.EscalatedPendingCount++
			}
			if isOverduePending(d, now) {
				out.OverduePendingCount++
			}
		}
	}

	decidedDocs, err := datastore.FindAll[requestDoc](ctx, col,
		datastore.In("status", api.StatusApproved, api.StatusRejected),
		datastore.WithSort(datastore.Desc("decidedAt")),
		datastore.WithLimit(200),
	)
	if err == nil && len(decidedDocs) > 0 {
		var sumMs int64
		var count int64
		for _, d := range decidedDocs {
			if d.DecidedAt != nil && *d.DecidedAt > d.CreatedAt {
				sumMs += *d.DecidedAt - d.CreatedAt
				count++
			}
		}
		if count > 0 {
			out.AvgTurnaroundMs = sumMs / count
		}
	}
	return out, nil
}

// RunEscalationSweep expires overdue requests and escalates SLA-breached active stages.
func (s *Store) RunEscalationSweep(ctx context.Context, now int64) (api.EscalationSweepResult, error) {
	cfg := cfgpkg.LoadSettings(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.EscalationSweepResult{}, nil
	}
	st, err := s.store()
	if err != nil {
		return api.EscalationSweepResult{}, err
	}
	col := st.Collection(colRequests)
	pendingDocs, err := datastore.FindAll[requestDoc](ctx, col,
		datastore.Eq("status", api.StatusPending),
		datastore.WithLimit(500),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.EscalationSweepResult{}, err
	}
	var res api.EscalationSweepResult
	// rtt-guard:bounded scheduled escalation sweep bounded by WithLimit(500)
	for _, doc := range pendingDocs {
		// 1. Overall request expiration.
		if doc.ExpiresAt > 0 && doc.ExpiresAt <= now {
			var expired requestDoc
			found, uErr := col.FindOneAndUpdate(
				ctx,
				datastore.And(
					datastore.Eq("spaceId", doc.SpaceID),
					datastore.Eq("requestId", doc.RequestID),
					datastore.Eq("status", api.StatusPending),
					datastore.Eq("updatedAt", doc.UpdatedAt),
				),
				datastore.NewUpdate().
					Set("status", api.StatusExpired).
					Set("decidedAt", now).
					Set("updatedAt", max(now, doc.UpdatedAt+1)),
				&expired,
				datastore.WithReturnAfter(true),
			)
			if uErr == nil && found {
				res.ExpiredCount++
				s.emit(ctx, "approval.expired", expired, "system")
				s.notify(ctx, []string{expired.SubmitterAccountID}, "approval.expired", expired.Title, "Approval request expired", expired, "system")
			}
			continue
		}

		// 2. Active stage SLA timeout escalation.
		stages := effectiveStages(doc)
		idx := doc.CurrentStageIndex
		if idx < 0 || idx >= len(stages) {
			continue
		}
		cur := stages[idx]
		if cur.DueAt <= 0 || cur.DueAt > now || cur.EscalatedAt != nil {
			continue
		}
		targets := s.resolveEscalationTargets(ctx, doc, cur, cfg)
		escNow := now
		cur.Status = api.StageEscalated
		cur.EscalatedAt = &escNow
		cur.EscalatedTo = targets
		for _, tid := range targets {
			if !slices.Contains(cur.ReviewerAccountIDs, tid) {
				cur.ReviewerAccountIDs = append(cur.ReviewerAccountIDs, tid)
			}
		}
		stages[idx] = cur

		var escalated requestDoc
		found, uErr := col.FindOneAndUpdate(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", doc.SpaceID),
				datastore.Eq("requestId", doc.RequestID),
				datastore.Eq("status", api.StatusPending),
				datastore.Eq("updatedAt", doc.UpdatedAt),
			),
			datastore.NewUpdate().
				Set("stages", stages).
				Set("reviewerAccountIds", cur.ReviewerAccountIDs).
				Set("allReviewerAccountIds", collectAllReviewers(stages)).
				Inc("escalationCount", int64(1)).
				Set("updatedAt", max(now, doc.UpdatedAt+1)),
			&escalated,
			datastore.WithReturnAfter(true),
		)
		if uErr == nil && found {
			res.EscalatedCount++
			s.emit(ctx, "approval.escalated", escalated, "system")
			recipients := append(slices.Clone(targets), escalated.SubmitterAccountID)
			s.notify(ctx, recipients, "approval.escalated", escalated.Title, "Stage SLA exceeded and escalated: "+cur.Name, escalated, "system")
		}
	}
	return res, nil
}

func (s *Store) resolveEscalationTargets(ctx context.Context, doc requestDoc, cur approvalStageDoc, cfg cfgpkg.Settings) []string {
	var raw []string
	if len(cur.EscalationAccountIDs) > 0 {
		raw = append(raw, cur.EscalationAccountIDs...)
	} else {
		if (cur.EscalateToSuperior || cfg.EscalationTargetMode == cfgpkg.EscalationModeTeamManager) && s.teams != nil {
			if reader, ok := s.teams.(orgContextReader); ok {
				for _, rev := range cur.ReviewerAccountIDs {
					if oc, err := reader.ResolveAccountOrgContext(ctx, rev); err == nil {
						if oc.ManagerAccountID != "" {
							raw = append(raw, oc.ManagerAccountID)
						} else if len(oc.AncestorManagers) > 0 {
							raw = append(raw, oc.AncestorManagers[0])
						}
					}
				}
			}
			if len(raw) == 0 {
				if finder, ok := s.teams.(teamManagersFinder); ok {
					for _, rev := range cur.ReviewerAccountIDs {
						if mgrs, err := finder.ResolveAccountManagers(ctx, rev); err == nil {
							raw = append(raw, mgrs...)
						}
					}
				}
			}
		}
		if len(raw) == 0 && s.acl != nil {
			if finder, ok := s.acl.(spaceManagersFinder); ok {
				if mgrs, err := finder.ListSpaceManagers(ctx, doc.SpaceID); err == nil {
					raw = append(raw, mgrs...)
				}
			}
		}
	}
	out := make([]string, 0, len(raw))
	for _, id := range raw {
		tid := strings.TrimSpace(id)
		if tid == "" || slices.Contains(out, tid) || slices.Contains(cur.ReviewerAccountIDs, tid) {
			continue
		}
		if !cfg.AllowSelfApproval && tid == doc.SubmitterAccountID {
			continue
		}
		out = append(out, tid)
	}
	return out
}

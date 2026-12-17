package store

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

func (s *Store) resolveNodeSensitivity(ctx context.Context, sp spaceDoc, doc nodeDoc) (SensitivityPolicy, error) {
	pol, _, err := s.resolveNodeSensitivityWithLabels(ctx, sp, doc)
	return pol, err
}

func (s *Store) resolveNodeSensitivityWithLabels(ctx context.Context, sp spaceDoc, doc nodeDoc) (SensitivityPolicy, []string, error) {
	if s == nil || s.sensitivity == nil {
		return SensitivityPolicy{}, nil, nil
	}
	labelIDs := make([]string, 0, len(doc.AncestorIDs)+2)
	addLabel := func(id string) {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" && !slices.Contains(labelIDs, trimmed) {
			labelIDs = append(labelIDs, trimmed)
		}
	}
	addLabel(sp.DefaultSensitivityLabelID)
	if len(doc.AncestorIDs) > 0 {
		st, err := s.store()
		if err != nil {
			return SensitivityPolicy{}, nil, err
		}
		ancDocs, err := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.And(
				datastore.Eq("spaceId", doc.SpaceID),
				datastore.In("nodeId", doc.AncestorIDs...),
			),
			datastore.WithProjection("nodeId", "sensitivityLabelId"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return SensitivityPolicy{}, nil, err
		}
		ancLabels := make(map[string]string, len(ancDocs))
		for _, a := range ancDocs {
			if a.SensitivityLabelID != "" {
				ancLabels[a.NodeID] = a.SensitivityLabelID
			}
		}
		for _, ancID := range doc.AncestorIDs {
			addLabel(ancLabels[ancID])
		}
	}
	addLabel(doc.SensitivityLabelID)
	if len(labelIDs) == 0 {
		return SensitivityPolicy{}, nil, nil
	}
	pol, err := s.sensitivity.ResolveEffectivePolicy(ctx, labelIDs)
	return pol, labelIDs, err
}

func (s *Store) resolveNodesSensitivityBatch(ctx context.Context, sp spaceDoc, nodes []nodeDoc) (map[string]SensitivityPolicy, error) {
	out := make(map[string]SensitivityPolicy, len(nodes))
	if s == nil || s.sensitivity == nil || len(nodes) == 0 {
		return out, nil
	}
	knownLabels := make(map[string]string, len(nodes))
	missingAncSet := make(map[string]struct{})
	for _, n := range nodes {
		if n.SensitivityLabelID != "" {
			knownLabels[n.NodeID] = n.SensitivityLabelID
		}
	}
	for _, n := range nodes {
		for _, ancID := range n.AncestorIDs {
			if ancID == "" {
				continue
			}
			if _, ok := knownLabels[ancID]; !ok {
				missingAncSet[ancID] = struct{}{}
			}
		}
	}
	if len(missingAncSet) > 0 {
		st, err := s.store()
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(missingAncSet))
		for id := range missingAncSet {
			ids = append(ids, id)
		}
		ancDocs, err := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.And(
				datastore.Eq("spaceId", sp.SpaceID),
				datastore.In("nodeId", ids...),
			),
			datastore.WithProjection("nodeId", "sensitivityLabelId"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return nil, err
		}
		for _, a := range ancDocs {
			if a.SensitivityLabelID != "" {
				knownLabels[a.NodeID] = a.SensitivityLabelID
			}
		}
	}
	memo := make(map[string]SensitivityPolicy)
	for _, n := range nodes {
		labelIDs := make([]string, 0, len(n.AncestorIDs)+2)
		add := func(id string) {
			trimmed := strings.TrimSpace(id)
			if trimmed != "" && !slices.Contains(labelIDs, trimmed) {
				labelIDs = append(labelIDs, trimmed)
			}
		}
		add(sp.DefaultSensitivityLabelID)
		for _, ancID := range n.AncestorIDs {
			add(knownLabels[ancID])
		}
		add(n.SensitivityLabelID)
		if len(labelIDs) == 0 {
			continue
		}
		key := strings.Join(labelIDs, ",")
		if cached, ok := memo[key]; ok {
			out[n.NodeID] = cached
			continue
		}
		pol, err := s.sensitivity.ResolveEffectivePolicy(ctx, labelIDs)
		if err != nil {
			return nil, err
		}
		memo[key] = pol
		out[n.NodeID] = pol
	}
	return out, nil
}

func checkSensitivityShare(pol SensitivityPolicy, accessScope, mode string) error {
	if pol.ForbidAnyShare {
		return api.ErrSensitivityShareForbidden
	}
	if accessScope == api.ShareScopePublic && pol.ForbidPublicShare {
		return api.ErrSensitivityPublicShareForbidden
	}
	if mode == api.ShareModePreviewAndDL && pol.DisableDownload {
		return api.ErrSensitivityDownloadDisabled
	}
	return nil
}

func parseCIDRPrefix(raw string) (netip.Prefix, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return netip.Prefix{}, false
	}
	if p, err := netip.ParsePrefix(trimmed); err == nil {
		return p.Masked(), true
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), true
	}
	return netip.Prefix{}, false
}

func ipAllowedByCIDRs(clientIP string, cidrs []string) bool {
	if len(cidrs) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, raw := range cidrs {
		if p, ok := parseCIDRPrefix(raw); ok && p.Contains(addr) {
			return true
		}
	}
	return false
}

func intersectAllowedCIDRs(a, b []string) []string {
	if len(a) == 0 {
		return slices.Clone(b)
	}
	if len(b) == 0 {
		return slices.Clone(a)
	}
	pa := make([]netip.Prefix, 0, len(a))
	for _, raw := range a {
		if p, ok := parseCIDRPrefix(raw); ok {
			pa = append(pa, p)
		}
	}
	pb := make([]netip.Prefix, 0, len(b))
	for _, raw := range b {
		if p, ok := parseCIDRPrefix(raw); ok {
			pb = append(pb, p)
		}
	}
	out := make([]string, 0)
	seen := make(map[string]struct{})
	for _, x := range pa {
		for _, y := range pb {
			if !x.Overlaps(y) {
				continue
			}
			chosen := x
			if y.Bits() > x.Bits() {
				chosen = y
			}
			s := chosen.String()
			if _, dup := seen[s]; !dup {
				seen[s] = struct{}{}
				out = append(out, s)
			}
		}
	}
	return out
}

func (s *Store) checkDownloadPolicyWithSensitivity(ctx context.Context, doc nodeDoc, actor api.Actor, effPolicy EffectiveNodePolicy, sensPol SensitivityPolicy) error {
	if sensPol.DisableDownload {
		return api.ErrSensitivityDownloadDisabled
	}
	if s.dlp != nil {
		if res := s.dlp.CheckDownloadIP(ctx, actor.ClientIP, effPolicy.AllowedCIDRs); !res.Allowed {
			return api.ErrDownloadIPDenied
		}
		if len(sensPol.AllowedCidrs) > 0 {
			if res := s.dlp.CheckDownloadIP(ctx, actor.ClientIP, sensPol.AllowedCidrs); !res.Allowed {
				return api.ErrDownloadIPDenied
			}
		}
	} else if len(sensPol.AllowedCidrs) > 0 {
		if !ipAllowedByCIDRs(actor.ClientIP, sensPol.AllowedCidrs) {
			return api.ErrDownloadIPDenied
		}
	}
	if sensPol.RequireStepUp2FA {
		if s.dlp == nil {
			return api.ErrStepUpRequired
		}
		st, stErr := s.dlp.CheckStepUp(ctx, actor.AccountID, actor.SessionID, "download", doc.NodeID)
		if stErr != nil {
			return stErr
		}
		if !st.Verified {
			stSpace, _ := s.dlp.CheckStepUp(ctx, actor.AccountID, actor.SessionID, "download", doc.SpaceID)
			if !stSpace.Verified {
				return api.ErrStepUpRequired
			}
		}
		return nil
	}
	return s.checkDownloadPolicy(ctx, doc, actor, effPolicy)
}

// CollectComplianceSnapshot implements compliance.SectionContributor ("shares_and_reviews")
// for slot compliance.report-contributors@1 with zero cross-leaf imports.
func (s *Store) CollectComplianceSnapshot(ctx context.Context, filter compliance.Filter) (compliance.SectionSnapshot, error) {
	st, err := s.store()
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	spaceID := strings.TrimSpace(filter.SpaceID)

	spaceConds := []datastore.Filter{datastore.Exists("archivedAt", false)}
	if spaceID != "" {
		spaceConds = append(spaceConds, datastore.Eq("spaceId", spaceID))
	}
	spacesDocs, err := datastore.FindAll[spaceDoc](
		ctx,
		st.Collection(colSpaces),
		datastore.And(spaceConds...),
		datastore.WithProjection("spaceId", "name", "ownerAccountId", "defaultSensitivityLabelId", "updatedAt"),
		datastore.WithLimit(2000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	spaceNames := make(map[string]string, len(spacesDocs))
	rows := make([]compliance.ReviewRow, 0)
	var labeledSpacesCount int64
	for _, sp := range spacesDocs {
		spaceNames[sp.SpaceID] = sp.Name
		if strings.TrimSpace(sp.DefaultSensitivityLabelID) != "" {
			labeledSpacesCount++
			rows = append(rows, compliance.ReviewRow{
				Section:      "shares_and_reviews",
				Category:     "sensitivity_label",
				ResourceType: "space",
				ResourceID:   sp.SpaceID,
				ResourceName: sp.Name,
				SpaceID:      sp.SpaceID,
				SpaceName:    sp.Name,
				Subject:      sp.OwnerAccountID,
				Status:       "labeled",
				Detail:       sp.DefaultSensitivityLabelID,
				UpdatedAt:    sp.UpdatedAt,
				Metadata:     map[string]string{"sensitivityLabelId": sp.DefaultSensitivityLabelID},
			})
		}
	}

	// 1. Active public & internal shares.
	shareConds := []datastore.Filter{datastore.Exists("revokedAt", false)}
	if spaceID != "" {
		shareConds = append(shareConds, datastore.Eq("spaceId", spaceID))
	}
	if filter.SinceUnixMilli > 0 {
		shareConds = append(shareConds, datastore.Gte("createdAt", filter.SinceUnixMilli))
	}
	if filter.UntilUnixMilli > 0 {
		shareConds = append(shareConds, datastore.Lte("createdAt", filter.UntilUnixMilli))
	}
	shareDocs, err := datastore.FindAll[shareDoc](
		ctx,
		st.Collection(colShares),
		datastore.And(shareConds...),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithLimit(2000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	activeShares := make([]shareDoc, 0, len(shareDocs))
	shareNodeIDSet := make(map[string]struct{}, len(shareDocs))
	var activePublicCount, activeInternalCount, passwordProtectedCount, unprotectedPublicCount int64
	for _, sh := range shareDocs {
		active, _, _ := shareLifecycleState(sh, now)
		if !active {
			continue
		}
		activeShares = append(activeShares, sh)
		if sh.NodeID != "" {
			shareNodeIDSet[sh.NodeID] = struct{}{}
		}
		if sh.AccessScope == api.ShareScopePublic {
			activePublicCount++
			if sh.PasswordHash == "" {
				unprotectedPublicCount++
			}
		} else {
			activeInternalCount++
		}
		if sh.PasswordHash != "" {
			passwordProtectedCount++
		}
	}
	shareNodeNames := make(map[string]string, len(shareNodeIDSet))
	if len(shareNodeIDSet) > 0 {
		nids := make([]string, 0, len(shareNodeIDSet))
		for id := range shareNodeIDSet {
			nids = append(nids, id)
		}
		if nDocs, qErr := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.In("nodeId", nids...),
			datastore.WithProjection("nodeId", "name"),
			datastore.WithPrimaryRead(),
		); qErr == nil {
			for _, n := range nDocs {
				shareNodeNames[n.NodeID] = n.Name
			}
		}
	}
	for _, sh := range activeShares {
		var expAt int64
		if sh.ExpiresAt != nil {
			expAt = *sh.ExpiresAt
		}
		rows = append(rows, compliance.ReviewRow{
			Section:      "shares_and_reviews",
			Category:     "active_share",
			ResourceType: "share",
			ResourceID:   sh.ShareID,
			ResourceName: shareNodeNames[sh.NodeID],
			SpaceID:      sh.SpaceID,
			SpaceName:    spaceNames[sh.SpaceID],
			Subject:      sh.CreatedBy,
			Status:       sh.AccessScope,
			Detail:       sh.Mode,
			ExpiresAt:    expAt,
			UpdatedAt:    sh.CreatedAt,
			Metadata: map[string]string{
				"accessScope": sh.AccessScope,
				"mode":        sh.Mode,
				"hasPassword": strconv.FormatBool(sh.PasswordHash != ""),
				"nodeId":      sh.NodeID,
				"viewCount":   strconv.FormatInt(sh.ViewCount, 10),
			},
		})
	}

	// 2. Overdue document reviews.
	reviewConds := []datastore.Filter{
		datastore.Eq("kind", api.NodeKindFile),
		datastore.Exists("deletedAt", false),
		datastore.Gt("nextReviewAt", int64(0)),
		datastore.Lte("nextReviewAt", now),
		datastore.Ne("lifecycleStatus", api.LifecycleArchived),
	}
	if spaceID != "" {
		reviewConds = append(reviewConds, datastore.Eq("spaceId", spaceID))
	}
	overdueDocs, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(reviewConds...),
		datastore.WithSort(datastore.Asc("nextReviewAt")),
		datastore.WithLimit(2000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	var overdueReviewsCount int64
	for _, n := range overdueDocs {
		var nextRev int64
		if n.NextReviewAt != nil {
			nextRev = *n.NextReviewAt
		}
		overdueReviewsCount++
		rows = append(rows, compliance.ReviewRow{
			Section:      "shares_and_reviews",
			Category:     "overdue_review",
			ResourceType: "node",
			ResourceID:   n.NodeID,
			ResourceName: n.Name,
			SpaceID:      n.SpaceID,
			SpaceName:    spaceNames[n.SpaceID],
			Subject:      n.OwnerAccountID,
			Status:       "overdue",
			Detail:       n.LifecycleStatus,
			ExpiresAt:    nextRev,
			UpdatedAt:    n.UpdatedAt,
			Metadata: map[string]string{
				"lifecycleStatus": n.LifecycleStatus,
				"reviewCycleDays": strconv.Itoa(n.ReviewCycleDays),
			},
		})
	}

	// 3. Labeled nodes.
	labelConds := []datastore.Filter{
		datastore.Exists("deletedAt", false),
		datastore.Exists("sensitivityLabelId", true),
		datastore.Ne("sensitivityLabelId", ""),
	}
	if spaceID != "" {
		labelConds = append(labelConds, datastore.Eq("spaceId", spaceID))
	}
	labeledNodes, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(labelConds...),
		datastore.WithProjection("spaceId", "nodeId", "name", "kind", "ownerAccountId", "sensitivityLabelId", "updatedAt"),
		datastore.WithLimit(2000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}
	labeledNodesCount := int64(len(labeledNodes))
	for _, n := range labeledNodes {
		rows = append(rows, compliance.ReviewRow{
			Section:      "shares_and_reviews",
			Category:     "sensitivity_label",
			ResourceType: "node",
			ResourceID:   n.NodeID,
			ResourceName: n.Name,
			SpaceID:      n.SpaceID,
			SpaceName:    spaceNames[n.SpaceID],
			Subject:      n.OwnerAccountID,
			Status:       "labeled",
			Detail:       n.SensitivityLabelID,
			UpdatedAt:    n.UpdatedAt,
			Metadata: map[string]string{
				"sensitivityLabelId": n.SensitivityLabelID,
				"nodeKind":           n.Kind,
			},
		})
	}

	return compliance.SectionSnapshot{
		Section: "shares_and_reviews",
		Summary: map[string]any{
			"activeSharesCount":            int64(len(activeShares)),
			"activePublicSharesCount":      activePublicCount,
			"activeInternalSharesCount":    activeInternalCount,
			"passwordProtectedSharesCount": passwordProtectedCount,
			"unprotectedPublicSharesCount": unprotectedPublicCount,
			"overdueReviewsCount":          overdueReviewsCount,
			"labeledSpacesCount":           labeledSpacesCount,
			"labeledNodesCount":            labeledNodesCount,
		},
		Rows: rows,
	}, nil
}

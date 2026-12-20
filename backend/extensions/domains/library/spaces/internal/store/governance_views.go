package store

import (
	"context"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
)

type shareReceiptDoc struct {
	AccountID      string `ds:"accountId"`
	ShareID        string `ds:"shareId"`
	SpaceID        string `ds:"spaceId"`
	NodeID         string `ds:"nodeId"`
	TokenHash      string `ds:"tokenHash"`
	LastAccessedAt int64  `ds:"lastAccessedAt"`
}

type userRecentNodeDoc struct {
	AccountID  string `ds:"accountId"`
	SpaceID    string `ds:"spaceId"`
	NodeID     string `ds:"nodeId"`
	Action     string `ds:"action"`
	AccessedAt int64  `ds:"accessedAt"`
}

func shareLifecycleState(d shareDoc, now int64) (active, expired, revoked bool) {
	if d.RevokedAt != nil {
		return false, false, true
	}
	if (d.ExpiresAt != nil && *d.ExpiresAt > 0 && *d.ExpiresAt <= now) || (d.MaxViews > 0 && d.ViewCount >= d.MaxViews) {
		return false, true, false
	}
	return true, false, false
}

func (s *Store) hydrateShareViews(ctx context.Context, st datastore.Store, docs []shareDoc, now int64) ([]api.ShareLinkView, error) {
	if len(docs) == 0 {
		return []api.ShareLinkView{}, nil
	}
	spaceIDSet := make(map[string]struct{}, len(docs))
	nodeIDSet := make(map[string]struct{}, len(docs))
	for _, d := range docs {
		if d.SpaceID != "" {
			spaceIDSet[d.SpaceID] = struct{}{}
		}
		if d.NodeID != "" {
			nodeIDSet[d.NodeID] = struct{}{}
		}
	}
	spaceNames := make(map[string]string, len(spaceIDSet))
	if len(spaceIDSet) > 0 {
		sids := make([]string, 0, len(spaceIDSet))
		for sid := range spaceIDSet {
			sids = append(sids, sid)
		}
		if rows, err := datastore.FindAll[spaceDoc](
			ctx,
			st.Collection(colSpaces),
			datastore.In("spaceId", sids...),
			datastore.WithProjection("spaceId", "name"),
			datastore.WithPrimaryRead(),
		); err == nil {
			for _, sp := range rows {
				spaceNames[sp.SpaceID] = sp.Name
			}
		}
	}
	type nodeSummary struct {
		name string
		kind string
	}
	nodeInfo := make(map[string]nodeSummary, len(nodeIDSet))
	if len(nodeIDSet) > 0 {
		nids := make([]string, 0, len(nodeIDSet))
		for nid := range nodeIDSet {
			nids = append(nids, nid)
		}
		if rows, err := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.In("nodeId", nids...),
			datastore.WithProjection("nodeId", "name", "kind"),
			datastore.WithPrimaryRead(),
		); err == nil {
			for _, n := range rows {
				nodeInfo[n.NodeID] = nodeSummary{name: n.Name, kind: n.Kind}
			}
		}
	}
	out := make([]api.ShareLinkView, 0, len(docs))
	for _, d := range docs {
		active, _, _ := shareLifecycleState(d, now)
		ni := nodeInfo[d.NodeID]
		out = append(out, api.ShareLinkView{
			ShareLink: toShareLink(d),
			SpaceName: spaceNames[d.SpaceID],
			NodeName:  ni.name,
			NodeKind:  ni.kind,
			Active:    active,
		})
	}
	return out, nil
}

// --- Cross-Space Admin Share Governance ---

func (s *Store) AdminListShares(ctx context.Context, filter api.AdminShareFilter, page, pageSize int) ([]api.ShareLinkView, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	if status == "" {
		status = "active"
	}
	switch status {
	case "active", "revoked", "expired", "all":
	default:
		return nil, 0, api.ErrInvalidInput
	}
	scope := strings.ToLower(strings.TrimSpace(filter.AccessScope))
	if scope != "" && scope != api.ShareScopePublic && scope != api.ShareScopeInternal {
		return nil, 0, api.ErrInvalidInput
	}
	if filter.MinViews < 0 {
		return nil, 0, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	now := clock.Now(s.clock).UnixMilli()
	var conds []datastore.Filter
	if sid := strings.TrimSpace(filter.SpaceID); sid != "" {
		conds = append(conds, datastore.Eq("spaceId", sid))
	}
	if cb := strings.TrimSpace(filter.CreatedBy); cb != "" {
		conds = append(conds, datastore.Eq("createdBy", cb))
	}
	if scope != "" {
		conds = append(conds, datastore.Eq("accessScope", scope))
	}
	switch status {
	case "revoked":
		conds = append(conds, datastore.Exists("revokedAt", true))
	case "active", "expired":
		conds = append(conds, datastore.Exists("revokedAt", false))
	}
	if filter.ExpiresBefore > 0 {
		conds = append(conds,
			datastore.Exists("expiresAt", true),
			datastore.Gt("expiresAt", int64(0)),
			datastore.Lte("expiresAt", filter.ExpiresBefore),
		)
	}
	if filter.MinViews > 0 {
		conds = append(conds, datastore.Gte("viewCount", filter.MinViews))
	}
	docs, err := datastore.FindAll[shareDoc](
		ctx,
		st.Collection(colShares),
		datastore.And(conds...),
		datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("shareId")),
		datastore.WithLimit(5000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	filteredDocs := make([]shareDoc, 0, len(docs))
	for _, d := range docs {
		active, expired, revoked := shareLifecycleState(d, now)
		switch status {
		case "active":
			if !active {
				continue
			}
		case "expired":
			if !expired {
				continue
			}
		case "revoked":
			if !revoked {
				continue
			}
		}
		if filter.HasPassword != nil {
			hasPW := d.PasswordHash != ""
			if hasPW != *filter.HasPassword {
				continue
			}
		}
		filteredDocs = append(filteredDocs, d)
	}
	hydrated, err := s.hydrateShareViews(ctx, st, filteredDocs, now)
	if err != nil {
		return nil, 0, err
	}
	kw := strings.ToLower(strings.TrimSpace(filter.Query))
	if kw != "" {
		matched := make([]api.ShareLinkView, 0, len(hydrated))
		for _, v := range hydrated {
			if strings.Contains(strings.ToLower(v.SpaceName), kw) ||
				strings.Contains(strings.ToLower(v.NodeName), kw) {
				matched = append(matched, v)
			}
		}
		hydrated = matched
	}
	total := int64(len(hydrated))
	start := (page - 1) * pageSize
	if start >= len(hydrated) {
		return []api.ShareLinkView{}, total, nil
	}
	end := min(start+pageSize, len(hydrated))
	return hydrated[start:end], total, nil
}

func (s *Store) AdminRevokeShare(ctx context.Context, shareID string, now int64) error {
	shareID = strings.TrimSpace(shareID)
	if shareID == "" {
		return api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	col := st.Collection(colShares)
	var d shareDoc
	found, err := col.FindOne(ctx, datastore.Eq("shareId", shareID), &d, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if d.RevokedAt != nil {
		return nil
	}
	_, err = col.UpdateOne(
		ctx,
		datastore.And(datastore.Eq("shareId", shareID), datastore.Exists("revokedAt", false)),
		datastore.NewUpdate().Set("revokedAt", now),
	)
	return err
}

func (s *Store) AdminRevokeSharesBulk(ctx context.Context, shareIDs []string, now int64) (api.BulkRevokeSharesResult, error) {
	ids := dedupeNonEmptyIDs(shareIDs)
	if len(ids) == 0 {
		return api.BulkRevokeSharesResult{}, api.ErrInvalidInput
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(ids) > cfg.BatchMaxItems {
		return api.BulkRevokeSharesResult{}, api.ErrBatchLimitExceeded
	}
	st, err := s.store()
	if err != nil {
		return api.BulkRevokeSharesResult{}, err
	}
	existing, err := datastore.FindAll[shareDoc](
		ctx,
		st.Collection(colShares),
		datastore.In("shareId", ids...),
		datastore.WithProjection("shareId", "revokedAt"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.BulkRevokeSharesResult{}, err
	}
	byID := make(map[string]shareDoc, len(existing))
	for _, d := range existing {
		byID[d.ShareID] = d
	}
	toRevoke := make([]string, 0, len(ids))
	failed := make([]string, 0)
	for _, id := range ids {
		d, ok := byID[id]
		if !ok {
			failed = append(failed, id)
			continue
		}
		if d.RevokedAt == nil {
			toRevoke = append(toRevoke, id)
		}
	}
	var revokedCount int
	if len(toRevoke) > 0 {
		modified, uErr := st.Collection(colShares).UpdateMany(
			ctx,
			datastore.And(datastore.In("shareId", toRevoke...), datastore.Exists("revokedAt", false)),
			datastore.NewUpdate().Set("revokedAt", now),
		)
		if uErr != nil {
			return api.BulkRevokeSharesResult{}, uErr
		}
		revokedCount = int(modified)
	}
	return api.BulkRevokeSharesResult{
		RevokedCount: revokedCount,
		FailedIDs:    failed,
	}, nil
}

// --- Personal Views: My Shares, Shared With Me, Tags, Recent Nodes ---

func (s *Store) ListMyShares(ctx context.Context, actor api.Actor, status string, page, pageSize int) ([]api.ShareLinkView, int64, error) {
	if actor.AccountID == "" {
		return nil, 0, api.ErrForbidden
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}
	stMode := strings.ToLower(strings.TrimSpace(status))
	switch stMode {
	case "", "active", "revoked", "expired", "all":
	default:
		return nil, 0, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	now := clock.Now(s.clock).UnixMilli()
	conds := []datastore.Filter{datastore.Eq("createdBy", actor.AccountID)}
	switch stMode {
	case "", "active", "expired":
		conds = append(conds, datastore.Exists("revokedAt", false))
	case "revoked":
		conds = append(conds, datastore.Exists("revokedAt", true))
	}
	docs, err := datastore.FindAll[shareDoc](
		ctx,
		st.Collection(colShares),
		datastore.And(conds...),
		datastore.WithSort(datastore.Desc("createdAt"), datastore.Desc("shareId")),
		datastore.WithLimit(2000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	if stMode == "active" || stMode == "expired" || stMode == "revoked" {
		filtered := make([]shareDoc, 0, len(docs))
		for _, d := range docs {
			active, expired, revoked := shareLifecycleState(d, now)
			if (stMode == "active" && active) || (stMode == "expired" && expired) || (stMode == "revoked" && revoked) {
				filtered = append(filtered, d)
			}
		}
		docs = filtered
	}
	total := int64(len(docs))
	start := (page - 1) * pageSize
	if start >= len(docs) {
		return []api.ShareLinkView{}, total, nil
	}
	end := min(start+pageSize, len(docs))
	hydrated, err := s.hydrateShareViews(ctx, st, docs[start:end], now)
	if err != nil {
		return nil, 0, err
	}
	if s.allowTokenRevealAfterCreate(ctx) {
		for i, d := range docs[start:end] {
			hydrated[i].Token = s.openShareToken(d.ShareID, d.TokenCiphertext)
		}
	}
	return hydrated, total, nil
}

func (s *Store) recordShareReceipt(ctx context.Context, actor api.Actor, d shareDoc, now int64) {
	if s == nil || actor.AccountID == "" || d.ShareID == "" {
		return
	}
	st, err := s.store()
	if err != nil {
		return
	}
	// Best-effort durable share receipt upsert after confirmed share view access.
	_, _ = st.Collection(colShareReceipts).UpdateOne(
		ctx,
		datastore.And(
			datastore.Eq("accountId", actor.AccountID),
			datastore.Eq("shareId", d.ShareID),
		),
		datastore.NewUpdate().
			SetOnInsert("accountId", actor.AccountID).
			SetOnInsert("shareId", d.ShareID).
			Set("spaceId", d.SpaceID).
			Set("nodeId", d.NodeID).
			Set("tokenHash", d.TokenHash).
			Set("lastAccessedAt", now),
		datastore.WithUpsert(true),
	)
}

func (s *Store) ListSharedWithMe(ctx context.Context, actor api.Actor, page, pageSize int) ([]api.SharedWithMeItem, int64, error) {
	if actor.AccountID == "" {
		return nil, 0, api.ErrForbidden
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	receipts, err := datastore.FindAll[shareReceiptDoc](
		ctx,
		st.Collection(colShareReceipts),
		datastore.Eq("accountId", actor.AccountID),
		datastore.WithSort(datastore.Desc("lastAccessedAt"), datastore.Desc("shareId")),
		datastore.WithLimit(1000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	if len(receipts) == 0 {
		return []api.SharedWithMeItem{}, 0, nil
	}
	shareIDs := make([]string, 0, len(receipts))
	spaceIDSet := make(map[string]struct{}, len(receipts))
	nodeIDSet := make(map[string]struct{}, len(receipts))
	for _, r := range receipts {
		shareIDs = append(shareIDs, r.ShareID)
		if r.SpaceID != "" {
			spaceIDSet[r.SpaceID] = struct{}{}
		}
		if r.NodeID != "" {
			nodeIDSet[r.NodeID] = struct{}{}
		}
	}
	shares, err := datastore.FindAll[shareDoc](
		ctx,
		st.Collection(colShares),
		datastore.In("shareId", shareIDs...),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	shareByID := make(map[string]shareDoc, len(shares))
	for _, sh := range shares {
		shareByID[sh.ShareID] = sh
		if sh.SpaceID != "" {
			spaceIDSet[sh.SpaceID] = struct{}{}
		}
		if sh.NodeID != "" {
			nodeIDSet[sh.NodeID] = struct{}{}
		}
	}
	activeSpaces := make(map[string]spaceDoc, len(spaceIDSet))
	if len(spaceIDSet) > 0 {
		sids := make([]string, 0, len(spaceIDSet))
		for sid := range spaceIDSet {
			sids = append(sids, sid)
		}
		if rows, qErr := datastore.FindAll[spaceDoc](
			ctx,
			st.Collection(colSpaces),
			datastore.And(datastore.In("spaceId", sids...), datastore.Exists("archivedAt", false)),
			datastore.WithProjection("spaceId", "name", "defaultSensitivityLabelId"),
			datastore.WithPrimaryRead(),
		); qErr == nil {
			for _, sp := range rows {
				activeSpaces[sp.SpaceID] = sp
			}
		}
	}
	activeNodes := make(map[string]nodeDoc, len(nodeIDSet))
	if len(nodeIDSet) > 0 {
		nids := make([]string, 0, len(nodeIDSet))
		for nid := range nodeIDSet {
			nids = append(nids, nid)
		}
		if rows, qErr := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.And(datastore.In("nodeId", nids...), datastore.Exists("deletedAt", false)),
			datastore.WithProjection("nodeId", "spaceId", "name", "kind", "shareEpoch"),
			datastore.WithPrimaryRead(),
		); qErr == nil {
			for _, n := range rows {
				activeNodes[n.NodeID] = n
			}
		}
	}
	now := clock.Now(s.clock).UnixMilli()
	items := make([]api.SharedWithMeItem, 0, len(receipts))
	for _, rc := range receipts {
		sh, ok := shareByID[rc.ShareID]
		if !ok {
			continue
		}
		active, _, _ := shareLifecycleState(sh, now)
		if !active {
			continue
		}
		sp, ok := activeSpaces[sh.SpaceID]
		if !ok {
			continue
		}
		nd, ok := activeNodes[sh.NodeID]
		if !ok || nd.ShareEpoch != sh.RootEpoch {
			continue
		}
		items = append(items, api.SharedWithMeItem{
			ShareID:        sh.ShareID,
			SpaceID:        sh.SpaceID,
			SpaceName:      sp.Name,
			NodeID:         sh.NodeID,
			NodeName:       nd.Name,
			NodeKind:       nd.Kind,
			Mode:           sh.Mode,
			AccessScope:    sh.AccessScope,
			CreatedBy:      sh.CreatedBy,
			ExpiresAt:      sh.ExpiresAt,
			LastAccessedAt: rc.LastAccessedAt,
		})
	}
	total := int64(len(items))
	start := (page - 1) * pageSize
	if start >= len(items) {
		return []api.SharedWithMeItem{}, total, nil
	}
	end := min(start+pageSize, len(items))
	return items[start:end], total, nil
}

// ListTags aggregates ACL-filtered tags across one space or all accessible spaces,
// sorted by count descending then tag ascending.
func (s *Store) ListTags(ctx context.Context, spaceID, query string, actor api.Actor, limit int) ([]api.TagCount, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, api.ErrForbidden
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	var targetSpaces []string
	spaceID = strings.TrimSpace(spaceID)
	if spaceID != "" {
		sp, err := s.loadActiveSpace(ctx, spaceID)
		if err != nil {
			return nil, err
		}
		if sp.ArchivedAt != nil {
			return []api.TagCount{}, nil
		}
		if !actor.SuperAdmin {
			dec, err := s.evalNode(ctx, spaceID, "", nil, actor)
			if err != nil {
				return nil, err
			}
			if !hasCap(dec, capBrowse) {
				ids, accErr := s.accessibleSpaceIDs(ctx, actor.AccountID)
				if accErr != nil || !slices.Contains(ids, spaceID) {
					return nil, api.ErrNotFound
				}
			}
		}
		targetSpaces = []string{spaceID}
	} else {
		spConds := []datastore.Filter{datastore.Exists("archivedAt", false)}
		if !actor.SuperAdmin {
			ids, err := s.accessibleSpaceIDs(ctx, actor.AccountID)
			if err != nil {
				return nil, err
			}
			if len(ids) == 0 {
				return []api.TagCount{}, nil
			}
			spConds = append(spConds, datastore.In("spaceId", ids...))
		}
		spRows, err := datastore.FindAll[spaceDoc](
			ctx,
			st.Collection(colSpaces),
			datastore.And(spConds...),
			datastore.WithProjection("spaceId"),
			datastore.WithLimit(500),
		)
		if err != nil {
			return nil, err
		}
		targetSpaces = make([]string, 0, len(spRows))
		for _, sp := range spRows {
			targetSpaces = append(targetSpaces, sp.SpaceID)
		}
		if len(targetSpaces) == 0 {
			return []api.TagCount{}, nil
		}
	}

	nodes, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(
			datastore.In("spaceId", targetSpaces...),
			datastore.Exists("deletedAt", false),
			datastore.Exists("tags", true),
		),
		datastore.WithProjection("spaceId", "nodeId", "ancestorIds", "tags"),
		datastore.WithLimit(10000),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	bySpace := make(map[string][]nodeDoc)
	for _, n := range nodes {
		if len(n.Tags) == 0 {
			continue
		}
		bySpace[n.SpaceID] = append(bySpace[n.SpaceID], n)
	}
	kw := strings.ToLower(strings.TrimSpace(query))
	counts := make(map[string]int64)
	for sid, list := range bySpace {
		targets := make([]ACLNodeTarget, 0, len(list))
		for _, n := range list {
			targets = append(targets, ACLNodeTarget{NodeID: n.NodeID, AncestorIDs: n.AncestorIDs})
		}
		decisions, eErr := s.acl.EvaluateBatch(ctx, sid, actor.AccountID, actor.SuperAdmin, targets)
		if eErr != nil {
			return nil, eErr
		}
		for _, n := range list {
			if !hasCap(decisions[n.NodeID], capBrowse) {
				continue
			}
			for _, tag := range n.Tags {
				t := strings.TrimSpace(tag)
				if t == "" {
					continue
				}
				if kw != "" && !strings.Contains(strings.ToLower(t), kw) {
					continue
				}
				counts[t]++
			}
		}
	}
	out := make([]api.TagCount, 0, len(counts))
	for tag, count := range counts {
		out = append(out, api.TagCount{Tag: tag, Count: count})
	}
	slices.SortFunc(out, func(a, b api.TagCount) int {
		if a.Count != b.Count {
			if a.Count > b.Count {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Tag, b.Tag)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) RecordUserRecentNode(ctx context.Context, spaceID, nodeID, action string, actor api.Actor, now int64) (api.UserRecentNode, error) {
	if actor.AccountID == "" {
		return api.UserRecentNode{}, api.ErrForbidden
	}
	if !actor.ScopeAllowed("spaces:read") {
		return api.UserRecentNode{}, api.ErrForbidden
	}
	spaceID = strings.TrimSpace(spaceID)
	nodeID = strings.TrimSpace(nodeID)
	act := strings.ToLower(strings.TrimSpace(action))
	if act == "" {
		act = api.RecentActionView
	}
	if spaceID == "" || nodeID == "" || (act != api.RecentActionView && act != api.RecentActionEdit) {
		return api.UserRecentNode{}, api.ErrInvalidInput
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.UserRecentNode{}, err
	}
	if sp.ArchivedAt != nil {
		return api.UserRecentNode{}, api.ErrNotFound
	}
	nd, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.UserRecentNode{}, err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, nd.NodeID, nd.AncestorIDs, actor, capBrowse); err != nil {
		return api.UserRecentNode{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.UserRecentNode{}, err
	}
	col := st.Collection(colUserRecent)
	if _, err := col.UpdateOne(
		ctx,
		datastore.And(
			datastore.Eq("accountId", actor.AccountID),
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
		),
		datastore.NewUpdate().
			SetOnInsert("accountId", actor.AccountID).
			SetOnInsert("spaceId", spaceID).
			SetOnInsert("nodeId", nodeID).
			Set("action", act).
			Set("accessedAt", now),
		datastore.WithUpsert(true),
	); err != nil {
		return api.UserRecentNode{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if overflow, qErr := datastore.FindAll[userRecentNodeDoc](
		ctx,
		col,
		datastore.Eq("accountId", actor.AccountID),
		datastore.WithSort(datastore.Desc("accessedAt"), datastore.Desc("nodeId")),
		datastore.WithSkip(int64(cfg.RecentMaxPerUser)),
		datastore.WithLimit(200),
		datastore.WithProjection("nodeId"),
		datastore.WithPrimaryRead(),
	); qErr == nil && len(overflow) > 0 {
		evictIDs := make([]string, 0, len(overflow))
		for _, ov := range overflow {
			if ov.NodeID != "" {
				evictIDs = append(evictIDs, ov.NodeID)
			}
		}
		if len(evictIDs) > 0 {
			// Best-effort cap trim for per-user recent nodes beyond configured RecentMaxPerUser.
			_, _ = col.DeleteMany(ctx, datastore.And(
				datastore.Eq("accountId", actor.AccountID),
				datastore.In("nodeId", evictIDs...),
			))
		}
	}
	fullPath := "/" + s.buildNodePath(ctx, spaceID, nd)
	return api.UserRecentNode{
		AccountID:  actor.AccountID,
		SpaceID:    spaceID,
		SpaceName:  sp.Name,
		NodeID:     nd.NodeID,
		NodeName:   nd.Name,
		NodeKind:   nd.Kind,
		MIMEType:   nd.MIMEType,
		Path:       fullPath,
		Action:     act,
		AccessedAt: now,
		UpdatedAt:  nd.UpdatedAt,
	}, nil
}

func (s *Store) ListUserRecentNodes(ctx context.Context, actor api.Actor, action string, limit int) ([]api.UserRecentNode, error) {
	if actor.AccountID == "" || !actor.ScopeAllowed("spaces:read") {
		return nil, api.ErrForbidden
	}
	act := strings.ToLower(strings.TrimSpace(action))
	if act != "" && act != api.RecentActionView && act != api.RecentActionEdit {
		return nil, api.ErrInvalidInput
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if limit <= 0 {
		limit = 50
	}
	if limit > cfg.RecentMaxPerUser {
		limit = cfg.RecentMaxPerUser
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	conds := []datastore.Filter{datastore.Eq("accountId", actor.AccountID)}
	if act != "" {
		conds = append(conds, datastore.Eq("action", act))
	}
	fetchLimit := min(int64(limit*2), int64(cfg.RecentMaxPerUser))
	if fetchLimit < int64(limit) {
		fetchLimit = int64(limit)
	}
	docs, err := datastore.FindAll[userRecentNodeDoc](
		ctx,
		st.Collection(colUserRecent),
		datastore.And(conds...),
		datastore.WithSort(datastore.Desc("accessedAt"), datastore.Desc("nodeId")),
		datastore.WithLimit(fetchLimit),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return []api.UserRecentNode{}, nil
	}
	nodeIDs := make([]string, 0, len(docs))
	spaceIDSet := make(map[string]struct{}, len(docs))
	for _, d := range docs {
		nodeIDs = append(nodeIDs, d.NodeID)
		spaceIDSet[d.SpaceID] = struct{}{}
	}
	nodeDocs, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(datastore.In("nodeId", nodeIDs...), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	sids := make([]string, 0, len(spaceIDSet))
	for sid := range spaceIDSet {
		sids = append(sids, sid)
	}
	spaceNames := make(map[string]string, len(sids))
	if spRows, qErr := datastore.FindAll[spaceDoc](
		ctx,
		st.Collection(colSpaces),
		datastore.And(datastore.In("spaceId", sids...), datastore.Exists("archivedAt", false)),
		datastore.WithProjection("spaceId", "name"),
		datastore.WithPrimaryRead(),
	); qErr == nil {
		for _, sp := range spRows {
			spaceNames[sp.SpaceID] = sp.Name
		}
	}
	nodeByID := make(map[string]nodeDoc, len(nodeDocs))
	bySpace := make(map[string][]nodeDoc)
	for _, n := range nodeDocs {
		if _, active := spaceNames[n.SpaceID]; !active {
			continue
		}
		nodeByID[n.NodeID] = n
		bySpace[n.SpaceID] = append(bySpace[n.SpaceID], n)
	}
	decisions := make(map[string]ACLDecision, len(nodeByID))
	paths := make(map[string]string, len(nodeByID))
	lookup := NewNodeLookup(s.handle)
	for sid, list := range bySpace {
		targets := make([]ACLNodeTarget, 0, len(list))
		details := make([]api.NodeDetail, 0, len(list))
		for _, n := range list {
			targets = append(targets, ACLNodeTarget{NodeID: n.NodeID, AncestorIDs: n.AncestorIDs})
			details = append(details, toNodeDetail(n))
		}
		if m, eErr := s.acl.EvaluateBatch(ctx, sid, actor.AccountID, actor.SuperAdmin, targets); eErr == nil {
			for k, v := range m {
				decisions[k] = v
			}
		}
		if pMap, pErr := lookup.ResolveNodePaths(ctx, sid, details); pErr == nil {
			for k, v := range pMap {
				paths[k] = v
			}
		}
	}
	out := make([]api.UserRecentNode, 0, min(len(docs), limit))
	for _, r := range docs {
		n, ok := nodeByID[r.NodeID]
		if !ok || n.SpaceID != r.SpaceID {
			continue
		}
		if !hasCap(decisions[n.NodeID], capBrowse) {
			continue
		}
		out = append(out, api.UserRecentNode{
			AccountID:  r.AccountID,
			SpaceID:    r.SpaceID,
			SpaceName:  spaceNames[r.SpaceID],
			NodeID:     n.NodeID,
			NodeName:   n.Name,
			NodeKind:   n.Kind,
			MIMEType:   n.MIMEType,
			Path:       paths[n.NodeID],
			Action:     r.Action,
			AccessedAt: r.AccessedAt,
			UpdatedAt:  n.UpdatedAt,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

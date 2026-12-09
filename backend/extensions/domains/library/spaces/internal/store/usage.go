package store

import (
	"context"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

const storageQuotasNamespace = "storage.quotas"

const defaultQuotaWarningPercent = 80

type spaceQuotaPolicy struct {
	globalLimit       int64
	globalWarning     int
	defaultSpaceLimit int64
}

func loadSpaceQuotaPolicy(ctx context.Context, cfg runtimecfg.Reader) spaceQuotaPolicy {
	var settings struct {
		GlobalQuotaBytes       int64 `json:"globalQuotaBytes"`
		GlobalWarningPercent   int   `json:"globalWarningPercent"`
		DefaultSpaceQuotaBytes int64 `json:"defaultSpaceQuotaBytes"`
	}
	settings, _, _ = runtimecfg.Load(ctx, cfg, storageQuotasNamespace, settings)
	warning := settings.GlobalWarningPercent
	if warning < 1 || warning > 100 {
		warning = defaultQuotaWarningPercent
	}
	return spaceQuotaPolicy{
		globalLimit:       max(settings.GlobalQuotaBytes, 0),
		globalWarning:     warning,
		defaultSpaceLimit: max(settings.DefaultSpaceQuotaBytes, 0),
	}
}

func effectiveSpaceQuota(sp spaceDoc, cfg spaceQuotaPolicy) (quotaBytes int64, warningPct int) {
	quotaBytes = sp.QuotaBytes
	if quotaBytes <= 0 {
		quotaBytes = cfg.defaultSpaceLimit
	}
	warningPct = sp.QuotaWarningPercent
	if warningPct < 1 || warningPct > 100 {
		warningPct = defaultQuotaWarningPercent
	}
	return quotaBytes, warningPct
}

// checkSpaceQuota enforces per-space and global hard storage quotas before accepting new bytes.
func (s *Store) checkSpaceQuota(ctx context.Context, sp spaceDoc, addedBytes int64) error {
	if addedBytes <= 0 {
		return nil
	}
	cfg := loadSpaceQuotaPolicy(ctx, s.runtimeCfg)
	effSpaceQuota, _ := effectiveSpaceQuota(sp, cfg)
	if effSpaceQuota > 0 && (sp.LogicalUsedBytes+sp.TrashUsedBytes+addedBytes) > effSpaceQuota {
		return api.ErrQuotaExceeded
	}
	if cfg.globalLimit > 0 {
		st, err := s.store()
		if err != nil {
			return err
		}
		allSpaces, err := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces), datastore.All(), datastore.WithPrimaryRead())
		if err != nil {
			return err
		}
		var totalUsed int64
		for _, item := range allSpaces {
			totalUsed += max(item.LogicalUsedBytes, 0) + max(item.TrashUsedBytes, 0)
		}
		if totalUsed+addedBytes > cfg.globalLimit {
			return api.ErrQuotaExceeded
		}
	}
	return nil
}

func (s *Store) adjustSpaceUsageTx(txCtx context.Context, st datastore.Store, spaceID string, logicalDelta, trashDelta, historyDelta int64) error {
	if logicalDelta == 0 && trashDelta == 0 && historyDelta == 0 {
		return nil
	}
	upd := datastore.NewUpdate()
	if logicalDelta != 0 {
		upd = upd.Inc("logicalUsedBytes", logicalDelta)
	}
	if trashDelta != 0 {
		upd = upd.Inc("trashUsedBytes", trashDelta)
	}
	if historyDelta != 0 {
		upd = upd.Inc("historyUsedBytes", historyDelta)
	}
	_, err := st.Collection(colSpaces).UpdateOne(txCtx, datastore.Eq("spaceId", spaceID), upd)
	return err
}

func computeSpaceUsageFromStore(ctx context.Context, st datastore.Store, spaceID string) (logical, trash, history, uniquePhysical int64, err error) {
	nodes, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("kind", api.NodeKindFile)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	uniqueBlobs := make(map[string]int64, len(nodes))
	currentVerByNode := make(map[string]int64, len(nodes))
	for _, n := range nodes {
		currentVerByNode[n.NodeID] = n.CurrentVersionNo
		if n.DeletedAt != nil {
			trash += max(n.SizeBytes, 0)
		} else {
			logical += max(n.SizeBytes, 0)
		}
		if n.BlobHash != "" && n.SizeBytes > 0 {
			uniqueBlobs[n.BlobHash] = n.SizeBytes
		}
	}
	versions, err := datastore.FindAll[versionDoc](
		ctx,
		st.Collection(colVersions),
		datastore.Eq("spaceId", spaceID),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	for _, v := range versions {
		if curVer, ok := currentVerByNode[v.NodeID]; !ok || v.VersionNo != curVer {
			history += max(v.SizeBytes, 0)
		}
		if v.BlobHash != "" && v.SizeBytes > 0 {
			uniqueBlobs[v.BlobHash] = v.SizeBytes
		}
	}
	for _, sz := range uniqueBlobs {
		uniquePhysical += sz
	}
	return logical, trash, history, uniquePhysical, nil
}

// ReconcileAllUsage scans all spaces and updates exact logical, trash, history, and
// deduplicated unique physical byte counters on kb_spaces.
func ReconcileAllUsage(ctx context.Context, handle datastore.Handle, now int64) (int64, error) {
	if handle == nil {
		return 0, datastore.ErrUnavailable
	}
	st, err := handle.Store()
	if err != nil {
		return 0, err
	}
	allSpaces, err := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		return 0, err
	}
	var count int64
	for _, sp := range allSpaces {
		logical, trash, history, uniquePhys, err := computeSpaceUsageFromStore(ctx, st, sp.SpaceID)
		if err != nil {
			return count, err
		}
		if _, err := st.Collection(colSpaces).UpdateOne(
			ctx,
			datastore.Eq("spaceId", sp.SpaceID),
			datastore.NewUpdate().
				Set("logicalUsedBytes", logical).
				Set("trashUsedBytes", trash).
				Set("historyUsedBytes", history).
				Set("uniquePhysicalBytes", uniquePhys).
				Set("usageReconciledAt", now),
		); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (s *Store) ReconcileAllUsage(ctx context.Context, now int64) (int64, error) {
	return ReconcileAllUsage(ctx, s.handle, now)
}

func (s *Store) GetSpaceUsage(ctx context.Context, spaceID string, actor api.Actor) (api.SpaceUsage, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return api.SpaceUsage{}, api.ErrForbidden
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.SpaceUsage{}, err
	}
	if !actor.SuperAdmin {
		dec, err := s.evalNode(ctx, spaceID, "", nil, actor)
		if err != nil {
			return api.SpaceUsage{}, err
		}
		if !hasCap(dec, capBrowse) {
			ids, accErr := s.acl.AccessibleSpaceIDs(ctx, actor.AccountID)
			if accErr != nil || !slices.Contains(ids, spaceID) {
				return api.SpaceUsage{}, api.ErrNotFound
			}
		}
	}
	cfg := loadSpaceQuotaPolicy(ctx, s.runtimeCfg)
	effQuota, warnPct := effectiveSpaceQuota(sp, cfg)
	totalLogical := max(sp.LogicalUsedBytes, 0) + max(sp.TrashUsedBytes, 0)
	var pct float64
	if effQuota > 0 {
		pct = float64(totalLogical) * 100 / float64(effQuota)
	}
	return api.SpaceUsage{
		SpaceID:             sp.SpaceID,
		Slug:                sp.Slug,
		Name:                sp.Name,
		OwnerTeamID:         sp.OwnerTeamID,
		QuotaBytes:          sp.QuotaBytes,
		EffectiveQuotaBytes: effQuota,
		QuotaWarningPercent: warnPct,
		LogicalUsedBytes:    max(sp.LogicalUsedBytes, 0),
		TrashUsedBytes:      max(sp.TrashUsedBytes, 0),
		HistoryUsedBytes:    max(sp.HistoryUsedBytes, 0),
		UniquePhysicalBytes: max(sp.UniquePhysicalBytes, 0),
		TotalLogicalBytes:   totalLogical,
		UsagePercent:        pct,
		WarningTriggered:    effQuota > 0 && pct >= float64(warnPct),
		UsageReconciledAt:   sp.UsageReconciledAt,
	}, nil
}

func (s *Store) GetGlobalStorageUsage(ctx context.Context) (api.GlobalStorageUsage, error) {
	st, err := s.store()
	if err != nil {
		return api.GlobalStorageUsage{}, err
	}
	allSpaces, err := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		return api.GlobalStorageUsage{}, err
	}
	cfg := loadSpaceQuotaPolicy(ctx, s.runtimeCfg)
	out := api.GlobalStorageUsage{
		TotalSpaces:      int64(len(allSpaces)),
		GlobalQuotaBytes: cfg.globalLimit,
		WarningPercent:   cfg.globalWarning,
	}
	var spacePhysSum int64
	for _, sp := range allSpaces {
		out.LogicalUsedBytes += max(sp.LogicalUsedBytes, 0)
		out.TrashUsedBytes += max(sp.TrashUsedBytes, 0)
		out.HistoryUsedBytes += max(sp.HistoryUsedBytes, 0)
		spacePhysSum += max(sp.UniquePhysicalBytes, 0)
	}
	out.UniquePhysicalBytes = spacePhysSum
	if phys, ok := s.blobs.(blobPhysicalStatsProvider); ok {
		if stats, err := phys.GlobalPhysicalStats(ctx); err == nil {
			out.UniquePhysicalBytes = stats.UniquePhysicalBytes
			out.BlobCount = stats.BlobCount
		}
	}
	totalLogical := out.LogicalUsedBytes + out.TrashUsedBytes + out.HistoryUsedBytes
	if out.UniquePhysicalBytes > 0 && totalLogical > 0 {
		out.DeduplicationRatio = float64(totalLogical) / float64(out.UniquePhysicalBytes)
	}
	if cfg.globalLimit > 0 {
		usedForQuota := out.LogicalUsedBytes + out.TrashUsedBytes
		out.UsagePercent = float64(usedForQuota) * 100 / float64(cfg.globalLimit)
		out.WarningTriggered = out.UsagePercent >= float64(cfg.globalWarning)
	}
	return out, nil
}

func (s *Store) GetDepartmentStorageUsage(ctx context.Context) ([]api.DepartmentStorageUsage, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	allSpaces, err := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	teamIDs := make([]string, 0)
	byTeam := make(map[string]*api.DepartmentStorageUsage)
	ensure := func(teamID string) *api.DepartmentStorageUsage {
		if row, ok := byTeam[teamID]; ok {
			return row
		}
		row := &api.DepartmentStorageUsage{TeamID: teamID}
		byTeam[teamID] = row
		if teamID != "" && !slices.Contains(teamIDs, teamID) {
			teamIDs = append(teamIDs, teamID)
		}
		return row
	}
	for _, sp := range allSpaces {
		tid := strings.TrimSpace(sp.OwnerTeamID)
		row := ensure(tid)
		row.SpaceCount++
		row.DirectLogicalBytes += max(sp.LogicalUsedBytes, 0)
		row.DirectTrashBytes += max(sp.TrashUsedBytes, 0)
		row.DirectHistoryBytes += max(sp.HistoryUsedBytes, 0)
		row.DirectUniquePhysicalBytes += max(sp.UniquePhysicalBytes, 0)
	}
	if s.teams != nil && len(teamIDs) > 0 {
		summaries, err := s.teams.BatchTeamSummaries(ctx, teamIDs)
		if err == nil {
			// Also collect ancestor team IDs so parent departments receive subtree rollups!
			extraAncestors := make([]string, 0)
			for _, sum := range summaries {
				for _, anc := range sum.AncestorTeamIDs {
					if anc != "" && !slices.Contains(teamIDs, anc) && !slices.Contains(extraAncestors, anc) {
						extraAncestors = append(extraAncestors, anc)
					}
				}
			}
			if len(extraAncestors) > 0 {
				if ancSums, ancErr := s.teams.BatchTeamSummaries(ctx, extraAncestors); ancErr == nil {
					for k, v := range ancSums {
						summaries[k] = v
					}
				}
			}
			for tid, sum := range summaries {
				row := ensure(tid)
				row.Slug = sum.Slug
				row.Name = sum.Name
				row.Kind = sum.Kind
				row.ParentTeamID = sum.ParentTeamID
				row.MemberCount = sum.MemberCount
			}
			// Compute subtree rollups across ancestor chains.
			for tid, row := range byTeam {
				row.SubtreeLogicalBytes += row.DirectLogicalBytes
				row.SubtreeTrashBytes += row.DirectTrashBytes
				row.SubtreeHistoryBytes += row.DirectHistoryBytes
				row.SubtreeUniquePhysicalBytes += row.DirectUniquePhysicalBytes
				if sum, ok := summaries[tid]; ok {
					for _, anc := range sum.AncestorTeamIDs {
						if anc == "" || anc == tid {
							continue
						}
						ancRow := ensure(anc)
						ancRow.SubtreeLogicalBytes += row.DirectLogicalBytes
						ancRow.SubtreeTrashBytes += row.DirectTrashBytes
						ancRow.SubtreeHistoryBytes += row.DirectHistoryBytes
						ancRow.SubtreeUniquePhysicalBytes += row.DirectUniquePhysicalBytes
					}
				}
			}
		}
	} else {
		for _, row := range byTeam {
			row.SubtreeLogicalBytes = row.DirectLogicalBytes
			row.SubtreeTrashBytes = row.DirectTrashBytes
			row.SubtreeHistoryBytes = row.DirectHistoryBytes
			row.SubtreeUniquePhysicalBytes = row.DirectUniquePhysicalBytes
		}
	}

	out := make([]api.DepartmentStorageUsage, 0, len(byTeam))
	for _, row := range byTeam {
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b api.DepartmentStorageUsage) int {
		if a.SubtreeLogicalBytes != b.SubtreeLogicalBytes {
			if a.SubtreeLogicalBytes > b.SubtreeLogicalBytes {
				return -1
			}
			return 1
		}
		return strings.Compare(a.TeamID, b.TeamID)
	})
	return out, nil
}

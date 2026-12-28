package store

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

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

func loadStreamGrantTTL(ctx context.Context, cfg runtimecfg.Reader) time.Duration {
	var settings struct {
		StreamGrantTTLSeconds int `json:"streamGrantTtlSeconds"`
	}
	settings, _, _ = runtimecfg.Load(ctx, cfg, storageQuotasNamespace, settings)
	if settings.StreamGrantTTLSeconds >= 60 && settings.StreamGrantTTLSeconds <= 1800 {
		return time.Duration(settings.StreamGrantTTLSeconds) * time.Second
	}
	return defaultStreamGrantTTL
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
	if effSpaceQuota > 0 && (max(sp.LogicalUsedBytes, 0)+max(sp.TrashUsedBytes, 0)+addedBytes) > effSpaceQuota {
		return api.ErrQuotaExceeded
	}
	if cfg.globalLimit > 0 {
		st, err := s.store()
		if err != nil {
			return err
		}
		buckets, err := datastore.GroupCount(ctx, st, datastore.GroupCountSpec{
			Collection: colSpaces,
			Filter:     datastore.All(),
			SumFields:  []string{"logicalUsedBytes", "trashUsedBytes"},
		})
		if err != nil {
			return err
		}
		var totalUsed int64
		for _, b := range buckets {
			totalUsed += max(b.Sums["logicalUsedBytes"], 0) + max(b.Sums["trashUsedBytes"], 0)
		}
		if totalUsed+addedBytes > cfg.globalLimit {
			return api.ErrQuotaExceeded
		}
	}
	return nil
}

func adjustSpaceUsageRawTx(txCtx context.Context, st datastore.Store, spaceID string, logicalDelta, trashDelta, historyDelta int64) error {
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
	var updated spaceDoc
	found, err := st.Collection(colSpaces).FindOneAndUpdate(
		txCtx,
		datastore.Eq("spaceId", spaceID),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil || !found {
		return err
	}
	// Clamp any negative drift back to zero so cross-space GroupCount sums stay accurate.
	clamp := datastore.NewUpdate()
	needClamp := false
	if updated.LogicalUsedBytes < 0 {
		clamp = clamp.Set("logicalUsedBytes", int64(0))
		needClamp = true
	}
	if updated.TrashUsedBytes < 0 {
		clamp = clamp.Set("trashUsedBytes", int64(0))
		needClamp = true
	}
	if updated.HistoryUsedBytes < 0 {
		clamp = clamp.Set("historyUsedBytes", int64(0))
		needClamp = true
	}
	if needClamp {
		if _, err := st.Collection(colSpaces).UpdateOne(txCtx, datastore.Eq("spaceId", spaceID), clamp); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) adjustSpaceUsageTx(txCtx context.Context, st datastore.Store, spaceID string, logicalDelta, trashDelta, historyDelta int64) error {
	if logicalDelta == 0 && trashDelta == 0 && historyDelta == 0 {
		return nil
	}
	if err := adjustSpaceUsageRawTx(txCtx, st, spaceID, logicalDelta, trashDelta, historyDelta); err != nil {
		return err
	}
	datastore.AfterCommit(txCtx, func() {
		s.invalidateSpaceMeta(spaceID)
	})
	return nil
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
	// rtt-guard:bounded background maintenance job reconciling per-space usage counters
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
	n, err := ReconcileAllUsage(ctx, s.handle, now)
	if err == nil && n > 0 {
		s.invalidateSpaceMeta("")
	}
	return n, err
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
			ids, accErr := s.accessibleSpaceIDs(ctx, actor.AccountID)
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
	var fileCount, folderCount int64
	if st, stErr := s.store(); stErr == nil {
		if c, ok := s.spaceNodeCounts(ctx, st, []spaceDoc{sp})[sp.SpaceID]; ok {
			fileCount = c[0]
			folderCount = c[1]
		}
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
		FileCount:           fileCount,
		FolderCount:         folderCount,
	}, nil
}

func (s *Store) GetGlobalStorageUsage(ctx context.Context) (api.GlobalStorageUsage, error) {
	st, err := s.store()
	if err != nil {
		return api.GlobalStorageUsage{}, err
	}
	var buckets []datastore.GroupBucket
	var groupErr error
	var physStats BlobGlobalPhysicalStats
	var hasPhys bool
	var wg sync.WaitGroup
	wg.Go(func() {
		buckets, groupErr = datastore.GroupCount(ctx, st, datastore.GroupCountSpec{
			Collection: colSpaces,
			Filter:     datastore.All(),
			SumFields:  []string{"logicalUsedBytes", "trashUsedBytes", "historyUsedBytes", "uniquePhysicalBytes"},
		})
	})
	if phys, ok := s.blobs.(blobPhysicalStatsProvider); ok {
		wg.Go(func() {
			if stats, pErr := phys.GlobalPhysicalStats(ctx); pErr == nil {
				physStats = stats
				hasPhys = true
			}
		})
	}
	wg.Wait()
	if groupErr != nil {
		return api.GlobalStorageUsage{}, groupErr
	}
	cfg := loadSpaceQuotaPolicy(ctx, s.runtimeCfg)
	out := api.GlobalStorageUsage{
		GlobalQuotaBytes: cfg.globalLimit,
		WarningPercent:   cfg.globalWarning,
	}
	var spacePhysSum int64
	for _, b := range buckets {
		out.TotalSpaces += b.Count
		out.LogicalUsedBytes += max(b.Sums["logicalUsedBytes"], 0)
		out.TrashUsedBytes += max(b.Sums["trashUsedBytes"], 0)
		out.HistoryUsedBytes += max(b.Sums["historyUsedBytes"], 0)
		spacePhysSum += max(b.Sums["uniquePhysicalBytes"], 0)
	}
	out.UniquePhysicalBytes = spacePhysSum
	if hasPhys {
		out.UniquePhysicalBytes = physStats.UniquePhysicalBytes
		out.BlobCount = physStats.BlobCount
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

func (s *Store) DashboardStorageSummary(ctx context.Context) (api.DashboardStorageSummary, error) {
	u, err := s.GetGlobalStorageUsage(ctx)
	if err != nil {
		return api.DashboardStorageSummary{}, err
	}
	return api.DashboardStorageSummary{
		TotalSpaces:         u.TotalSpaces,
		UniquePhysicalBytes: u.UniquePhysicalBytes,
		LogicalUsedBytes:    u.LogicalUsedBytes,
		TrashUsedBytes:      u.TrashUsedBytes,
		HistoryUsedBytes:    u.HistoryUsedBytes,
		BlobCount:           u.BlobCount,
		DeduplicationRatio:  u.DeduplicationRatio,
		GlobalQuotaBytes:    u.GlobalQuotaBytes,
		UsagePercent:        u.UsagePercent,
		WarningPercent:      u.WarningPercent,
		WarningTriggered:    u.WarningTriggered,
	}, nil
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

package store

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
)

const (
	colCapacitySnaps    = "storage_capacity_snapshots"
	colDailyNodeMetrics = "kb_daily_node_metrics"
)

type capacitySnapshotDoc struct {
	Date                string `ds:"date"` // YYYY-MM-DD UTC
	TotalSpaces         int64  `ds:"totalSpaces"`
	LogicalUsedBytes    int64  `ds:"logicalUsedBytes"`
	TrashUsedBytes      int64  `ds:"trashUsedBytes"`
	HistoryUsedBytes    int64  `ds:"historyUsedBytes"`
	UniquePhysicalBytes int64  `ds:"uniquePhysicalBytes"`
	BlobCount           int64  `ds:"blobCount"`
	RecordedAt          int64  `ds:"recordedAt"`
}

type dailyNodeMetricDoc struct {
	BucketKey string `ds:"bucketKey"` // date|spaceId|nodeId
	Date      string `ds:"date"`      // YYYY-MM-DD UTC
	SpaceID   string `ds:"spaceId"`
	NodeID    string `ds:"nodeId"`
	Views     int64  `ds:"views"`
	Downloads int64  `ds:"downloads"`
	Edits     int64  `ds:"edits"`
	UpdatedAt int64  `ds:"updatedAt"`
}

type metricDelta struct {
	date      string
	spaceID   string
	nodeID    string
	views     int64
	downloads int64
	edits     int64
}

type metricsBuffer struct {
	mu      sync.Mutex
	pending map[string]*metricDelta
}

func newMetricsBuffer() *metricsBuffer {
	return &metricsBuffer{pending: make(map[string]*metricDelta)}
}

func (b *metricsBuffer) add(date, spaceID, nodeID string, views, downloads, edits int64) {
	if b == nil || spaceID == "" || nodeID == "" {
		return
	}
	key := date + "|" + spaceID + "|" + nodeID
	b.mu.Lock()
	defer b.mu.Unlock()
	cur := b.pending[key]
	if cur == nil {
		cur = &metricDelta{date: date, spaceID: spaceID, nodeID: nodeID}
		b.pending[key] = cur
	}
	cur.views += views
	cur.downloads += downloads
	cur.edits += edits
}

func (b *metricsBuffer) drain() map[string]*metricDelta {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pending) == 0 {
		return nil
	}
	out := b.pending
	b.pending = make(map[string]*metricDelta)
	return out
}

func (s *Store) trackNodeMetric(spaceID, nodeID string, views, downloads, edits int64) {
	if s == nil || s.metricsBuf == nil || spaceID == "" || nodeID == "" {
		return
	}
	date := clock.Now(s.clock).UTC().Format("2006-01-02")
	s.metricsBuf.add(date, spaceID, nodeID, views, downloads, edits)
}

func (s *Store) flushNodeMetrics(ctx context.Context) {
	if s == nil || s.metricsBuf == nil {
		return
	}
	batch := s.metricsBuf.drain()
	if len(batch) == 0 {
		return
	}
	st, err := s.store()
	if err != nil {
		return
	}
	now := clock.Now(s.clock).UnixMilli()
	col := st.Collection(colDailyNodeMetrics)
	// rtt-guard:bounded 30s background coalesced analytics flush over in-memory metric buckets
	for key, delta := range batch {
		upd := datastore.NewUpdate().
			SetOnInsert("bucketKey", key).
			SetOnInsert("date", delta.date).
			SetOnInsert("spaceId", delta.spaceID).
			SetOnInsert("nodeId", delta.nodeID).
			Set("updatedAt", now)
		if delta.views > 0 {
			upd = upd.Inc("views", delta.views)
		}
		if delta.downloads > 0 {
			upd = upd.Inc("downloads", delta.downloads)
		}
		if delta.edits > 0 {
			upd = upd.Inc("edits", delta.edits)
		}
		// Best-effort coalesced analytics flush; never impacts document hot path.
		_, _ = col.UpdateOne(ctx, datastore.Eq("bucketKey", key), upd, datastore.WithUpsert(true))
	}
}

// RecordCapacitySnapshot captures today's UTC storage capacity bucket and prunes old snapshots.
func (s *Store) RecordCapacitySnapshot(ctx context.Context, now int64) (api.StorageCapacitySnapshot, error) {
	usage, err := s.GetGlobalStorageUsage(ctx)
	if err != nil {
		return api.StorageCapacitySnapshot{}, err
	}
	return recordCapacitySnapshotRaw(ctx, s.handle, s.runtimeCfg, usage, now)
}

func recordCapacitySnapshotRaw(ctx context.Context, handle datastore.Handle, runtimeCfg runtimecfg.Reader, usage api.GlobalStorageUsage, now int64) (api.StorageCapacitySnapshot, error) {
	if handle == nil {
		return api.StorageCapacitySnapshot{}, datastore.ErrUnavailable
	}
	st, err := handle.Store()
	if err != nil {
		return api.StorageCapacitySnapshot{}, err
	}
	if now <= 0 {
		now = time.Now().UTC().UnixMilli()
	}
	date := time.UnixMilli(now).UTC().Format("2006-01-02")
	doc := capacitySnapshotDoc{
		Date:                date,
		TotalSpaces:         usage.TotalSpaces,
		LogicalUsedBytes:    usage.LogicalUsedBytes,
		TrashUsedBytes:      usage.TrashUsedBytes,
		HistoryUsedBytes:    usage.HistoryUsedBytes,
		UniquePhysicalBytes: usage.UniquePhysicalBytes,
		BlobCount:           usage.BlobCount,
		RecordedAt:          now,
	}
	if _, err := st.Collection(colCapacitySnaps).Replace(ctx, datastore.Eq("date", date), doc, datastore.WithUpsert(true)); err != nil {
		return api.StorageCapacitySnapshot{}, err
	}
	cfg := cfgpkg.Load(ctx, runtimeCfg)
	cutoff := time.UnixMilli(now).UTC().AddDate(0, 0, -cfg.CapacitySnapshotRetentionDays).Format("2006-01-02")
	// Best-effort snapshot retention prune.
	_, _ = st.Collection(colCapacitySnaps).DeleteMany(ctx, datastore.Lt("date", cutoff))
	return api.StorageCapacitySnapshot{
		Date:                doc.Date,
		TotalSpaces:         doc.TotalSpaces,
		LogicalUsedBytes:    doc.LogicalUsedBytes,
		TrashUsedBytes:      doc.TrashUsedBytes,
		HistoryUsedBytes:    doc.HistoryUsedBytes,
		UniquePhysicalBytes: doc.UniquePhysicalBytes,
		BlobCount:           doc.BlobCount,
		RecordedAt:          doc.RecordedAt,
	}, nil
}

func (s *Store) ListCapacityHistory(ctx context.Context, days int) ([]api.StorageCapacitySnapshot, error) {
	if days < 1 || days > 3650 {
		days = 30
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	cutoff := clock.Now(s.clock).UTC().AddDate(0, 0, -days).Format("2006-01-02")
	docs, err := datastore.FindAll[capacitySnapshotDoc](ctx, st.Collection(colCapacitySnaps),
		datastore.Gte("date", cutoff),
		datastore.WithSort(datastore.Asc("date")),
		datastore.WithLimit(int64(days+2)),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.StorageCapacitySnapshot, 0, len(docs))
	for _, d := range docs {
		out = append(out, api.StorageCapacitySnapshot{
			Date:                d.Date,
			TotalSpaces:         d.TotalSpaces,
			LogicalUsedBytes:    d.LogicalUsedBytes,
			TrashUsedBytes:      d.TrashUsedBytes,
			HistoryUsedBytes:    d.HistoryUsedBytes,
			UniquePhysicalBytes: d.UniquePhysicalBytes,
			BlobCount:           d.BlobCount,
			RecordedAt:          d.RecordedAt,
		})
	}
	// If no historical snapshot exists yet (fresh install), return today's live reading as a 1-point baseline.
	if len(out) == 0 {
		if live, gErr := s.GetGlobalStorageUsage(ctx); gErr == nil {
			now := clock.Now(s.clock).UnixMilli()
			out = append(out, api.StorageCapacitySnapshot{
				Date:                time.UnixMilli(now).UTC().Format("2006-01-02"),
				TotalSpaces:         live.TotalSpaces,
				LogicalUsedBytes:    live.LogicalUsedBytes,
				TrashUsedBytes:      live.TrashUsedBytes,
				HistoryUsedBytes:    live.HistoryUsedBytes,
				UniquePhysicalBytes: live.UniquePhysicalBytes,
				BlobCount:           live.BlobCount,
				RecordedAt:          now,
			})
		}
	}
	return out, nil
}

func (s *Store) GetTopAnalytics(ctx context.Context, days, limit int) (api.AnalyticsTopResult, error) {
	if days < 1 || days > 365 {
		days = 30
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	// Flush buffered in-memory metrics first so admin view sees fresh counts immediately.
	s.flushNodeMetrics(ctx)

	st, err := s.store()
	if err != nil {
		return api.AnalyticsTopResult{}, err
	}
	cutoff := clock.Now(s.clock).UTC().AddDate(0, 0, -days).Format("2006-01-02")
	rows, err := datastore.FindAll[dailyNodeMetricDoc](ctx, st.Collection(colDailyNodeMetrics),
		datastore.Gte("date", cutoff),
		datastore.WithLimit(10000),
	)
	if err != nil {
		return api.AnalyticsTopResult{}, err
	}
	spaceAgg := make(map[string]*api.TopSpaceMetric)
	nodeAgg := make(map[string]*api.TopNodeMetric)
	spaceIDSet := make(map[string]struct{})
	nodeIDSet := make(map[string]struct{})
	for _, r := range rows {
		spaceIDSet[r.SpaceID] = struct{}{}
		nodeIDSet[r.NodeID] = struct{}{}
		sp := spaceAgg[r.SpaceID]
		if sp == nil {
			sp = &api.TopSpaceMetric{SpaceID: r.SpaceID}
			spaceAgg[r.SpaceID] = sp
		}
		sp.Views += r.Views
		sp.Downloads += r.Downloads
		sp.Edits += r.Edits
		sp.TotalHits += r.Views + r.Downloads + r.Edits

		nKey := r.SpaceID + ":" + r.NodeID
		nm := nodeAgg[nKey]
		if nm == nil {
			nm = &api.TopNodeMetric{SpaceID: r.SpaceID, NodeID: r.NodeID}
			nodeAgg[nKey] = nm
		}
		nm.Views += r.Views
		nm.Downloads += r.Downloads
		nm.Edits += r.Edits
		nm.TotalHits += r.Views + r.Downloads + r.Edits
	}
	spaceNames := make(map[string]string, len(spaceIDSet))
	if len(spaceIDSet) > 0 {
		sids := make([]string, 0, len(spaceIDSet))
		for sid := range spaceIDSet {
			sids = append(sids, sid)
		}
		if sDocs, qErr := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces), datastore.In("spaceId", sids...), datastore.WithProjection("spaceId", "name")); qErr == nil {
			for _, d := range sDocs {
				spaceNames[d.SpaceID] = d.Name
			}
		}
	}
	nodeNames := make(map[string]string, len(nodeIDSet))
	if len(nodeIDSet) > 0 {
		nids := make([]string, 0, len(nodeIDSet))
		for nid := range nodeIDSet {
			nids = append(nids, nid)
		}
		if nDocs, qErr := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes), datastore.In("nodeId", nids...), datastore.WithProjection("nodeId", "name")); qErr == nil {
			for _, d := range nDocs {
				nodeNames[d.NodeID] = d.Name
			}
		}
	}

	topSpaces := make([]api.TopSpaceMetric, 0, len(spaceAgg))
	for _, v := range spaceAgg {
		name := spaceNames[v.SpaceID]
		if name == "" {
			continue
		}
		v.SpaceName = name
		topSpaces = append(topSpaces, *v)
	}
	slices.SortFunc(topSpaces, func(a, b api.TopSpaceMetric) int {
		if a.TotalHits != b.TotalHits {
			if a.TotalHits > b.TotalHits {
				return -1
			}
			return 1
		}
		return strings.Compare(a.SpaceID, b.SpaceID)
	})
	if len(topSpaces) > limit {
		topSpaces = topSpaces[:limit]
	}

	topNodes := make([]api.TopNodeMetric, 0, len(nodeAgg))
	for _, v := range nodeAgg {
		spName := spaceNames[v.SpaceID]
		ndName := nodeNames[v.NodeID]
		if spName == "" || ndName == "" {
			continue
		}
		v.SpaceName = spName
		v.NodeName = ndName
		topNodes = append(topNodes, *v)
	}
	slices.SortFunc(topNodes, func(a, b api.TopNodeMetric) int {
		if a.TotalHits != b.TotalHits {
			if a.TotalHits > b.TotalHits {
				return -1
			}
			return 1
		}
		return strings.Compare(a.NodeID, b.NodeID)
	})
	if len(topNodes) > limit {
		topNodes = topNodes[:limit]
	}

	return api.AnalyticsTopResult{
		Days:   days,
		Spaces: topSpaces,
		Nodes:  topNodes,
	}, nil
}

// CountActivePublicShares counts non-revoked, non-expired public shares across all spaces.
func (s *Store) CountActivePublicShares(ctx context.Context) (int64, error) {
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	now := clock.Now(s.clock).UnixMilli()
	return st.Collection(colShares).Count(ctx, datastore.And(
		datastore.Eq("accessScope", api.ShareScopePublic),
		datastore.Exists("revokedAt", false),
		datastore.Or(
			datastore.Exists("expiresAt", false),
			datastore.Gt("expiresAt", now),
		),
	))
}

// --- Retention Guard Helpers ---

func (s *Store) checkRetention(ctx context.Context, spaceID, nodeID string, ancestorIDs []string, ownerAccountID string, nodeCreatedAt int64, op string, actorIsAdmin bool) error {
	if s == nil || s.retention == nil {
		return nil
	}
	res, err := s.retention.CheckAllowed(ctx, RetentionCheckInput{
		SpaceID:        spaceID,
		NodeID:         nodeID,
		AncestorIDs:    ancestorIDs,
		OwnerAccountID: ownerAccountID,
		NodeCreatedAt:  nodeCreatedAt,
		Operation:      op,
		ActorIsAdmin:   actorIsAdmin,
	})
	if err != nil {
		// Fail closed on retention check errors.
		return err
	}
	if !res.Allowed {
		if res.BlockedBy == "worm" {
			return api.ErrWORMProtected
		}
		return api.ErrLegalHoldActive
	}
	return nil
}

func (s *Store) pinIfProtected(ctx context.Context, spaceID, nodeID string, ancestorIDs []string, ownerAccountID string, nodeCreatedAt int64, blobHash string) {
	if s == nil || s.retention == nil || len(blobHash) != 64 {
		return
	}
	res, err := s.retention.CheckAllowed(ctx, RetentionCheckInput{
		SpaceID:        spaceID,
		NodeID:         nodeID,
		AncestorIDs:    ancestorIDs,
		OwnerAccountID: ownerAccountID,
		NodeCreatedAt:  nodeCreatedAt,
		Operation:      "purge",
	})
	if err != nil || res.Allowed {
		return
	}
	sourceType := res.BlockedBy
	sourceID := res.HoldID
	if sourceType == "worm" {
		sourceID = res.PolicyID
	}
	if sourceID != "" {
		// Best-effort independent GC pin for active hold/WORM versions.
		_ = s.retention.PinBlob(ctx, blobHash, sourceType, sourceID, spaceID, nodeID, res.RetainUntilAt)
	}
}

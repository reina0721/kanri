// Package store persists cluster node heartbeats and exposes cluster.nodes runtime configuration.
package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID         = "domains.cluster"
	PolicyNamespace = "system.cluster"
	colNodes        = "cluster_nodes"
	StatusOnline    = "online"
	StatusStale     = "stale"
	StatusOffline   = "offline"
)

type NodeRecord struct {
	NodeID          string
	Role            string
	Hostname        string
	PID             int
	GoVersion       string
	OS              string
	Arch            string
	Status          string
	StartedAt       time.Time
	LastHeartbeatAt time.Time
}

type nodeDoc struct {
	NodeID          string    `ds:"nodeId"`
	Role            string    `ds:"role"`
	Hostname        string    `ds:"hostname"`
	PID             int       `ds:"pid"`
	GoVersion       string    `ds:"goVersion"`
	OS              string    `ds:"os"`
	Arch            string    `ds:"arch"`
	Status          string    `ds:"status"`
	StartedAt       time.Time `ds:"startedAt"`
	LastHeartbeatAt time.Time `ds:"lastHeartbeatAt"`
}

type Policy struct {
	HeartbeatIntervalSeconds int
	StaleThresholdSeconds    int
	OfflineRetentionHours    int
}

type rawPolicy struct {
	HeartbeatIntervalSeconds int `json:"heartbeatIntervalSeconds"`
	StaleThresholdSeconds    int `json:"staleThresholdSeconds"`
	OfflineRetentionHours    int `json:"offlineRetentionHours"`
}

func DefaultPolicy() Policy {
	return Policy{
		HeartbeatIntervalSeconds: 15,
		StaleThresholdSeconds:    45,
		OfflineRetentionHours:    24,
	}
}

func LoadPolicy(ctx context.Context, reader runtimecfg.Reader) Policy {
	def := DefaultPolicy()
	if reader == nil {
		return def
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, PolicyNamespace, rawPolicy{
		HeartbeatIntervalSeconds: def.HeartbeatIntervalSeconds,
		StaleThresholdSeconds:    def.StaleThresholdSeconds,
		OfflineRetentionHours:    def.OfflineRetentionHours,
	})
	if err != nil {
		return def
	}
	out := Policy{
		HeartbeatIntervalSeconds: loaded.HeartbeatIntervalSeconds,
		StaleThresholdSeconds:    loaded.StaleThresholdSeconds,
		OfflineRetentionHours:    loaded.OfflineRetentionHours,
	}
	if out.HeartbeatIntervalSeconds < 5 {
		out.HeartbeatIntervalSeconds = 5
	}
	if out.StaleThresholdSeconds < 15 {
		out.StaleThresholdSeconds = 15
	}
	if out.OfflineRetentionHours < 1 {
		out.OfflineRetentionHours = 1
	}
	return out
}

func SchemaSpec() runtimecfg.SchemaSpec {
	def := DefaultPolicy()
	minHB, maxHB := 5.0, 300.0
	minStale, maxStale := 15.0, 600.0
	minRet, maxRet := 1.0, 720.0
	return runtimecfg.SchemaSpec{
		Namespace: PolicyNamespace,
		Owner:     OwnerID,
		Fields: []runtimecfg.FieldSpec{
			{
				Key:            "heartbeatIntervalSeconds",
				Type:           runtimecfg.TypeInt,
				Default:        def.HeartbeatIntervalSeconds,
				Min:            &minHB,
				Max:            &maxHB,
				HotReload:      true,
				DescriptionKey: "system.cluster.heartbeat_interval_seconds",
			},
			{
				Key:            "staleThresholdSeconds",
				Type:           runtimecfg.TypeInt,
				Default:        def.StaleThresholdSeconds,
				Min:            &minStale,
				Max:            &maxStale,
				HotReload:      true,
				DescriptionKey: "system.cluster.stale_threshold_seconds",
			},
			{
				Key:            "offlineRetentionHours",
				Type:           runtimecfg.TypeInt,
				Default:        def.OfflineRetentionHours,
				Min:            &minRet,
				Max:            &maxRet,
				HotReload:      true,
				DescriptionKey: "system.cluster.offline_retention_hours",
			},
		},
	}
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colNodes,
			Indexes: []datastore.IndexSpec{
				{Name: "nodeId_unique", Keys: []datastore.IndexKey{{Field: "nodeId"}}, Unique: true},
				{Name: "last_heartbeat", Keys: []datastore.IndexKey{{Field: "lastHeartbeatAt", Desc: true}}},
			},
		},
	}
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "site",
		DefaultRole: storage.RoleConfig,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colNodes},
		Order:       68,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

type Store struct {
	handle datastore.Handle
	clock  clock.Source
}

func New(handle datastore.Handle, clk clock.Source) *Store {
	return &Store{handle: handle, clock: clk}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.handle.Store()
}

func (s *Store) UpsertHeartbeat(ctx context.Context, rec NodeRecord) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	_, err = st.Collection(colNodes).UpdateOne(
		ctx,
		datastore.Eq("nodeId", rec.NodeID),
		datastore.NewUpdate().
			Set("nodeId", rec.NodeID).
			Set("role", rec.Role).
			Set("hostname", rec.Hostname).
			Set("pid", rec.PID).
			Set("goVersion", rec.GoVersion).
			Set("os", rec.OS).
			Set("arch", rec.Arch).
			Set("status", rec.Status).
			Set("startedAt", rec.StartedAt.UTC()).
			Set("lastHeartbeatAt", rec.LastHeartbeatAt.UTC()),
		datastore.WithUpsert(true),
	)
	return err
}

func (s *Store) MarkOffline(ctx context.Context, nodeID string, now time.Time) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	_, err = st.Collection(colNodes).UpdateOne(
		ctx,
		datastore.Eq("nodeId", nodeID),
		datastore.NewUpdate().
			Set("status", StatusOffline).
			Set("lastHeartbeatAt", now.UTC()),
	)
	return err
}

func (s *Store) PruneExpiredOffline(ctx context.Context, cutoff time.Time) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	_, err = st.Collection(colNodes).DeleteMany(
		ctx,
		datastore.And(
			datastore.Eq("status", StatusOffline),
			datastore.Lt("lastHeartbeatAt", cutoff.UTC()),
		),
	)
	return err
}

func (s *Store) ListNodes(ctx context.Context) ([]NodeRecord, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.All(),
		datastore.WithSort(datastore.Desc("lastHeartbeatAt"), datastore.Asc("nodeId")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]NodeRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, NodeRecord{
			NodeID:          d.NodeID,
			Role:            d.Role,
			Hostname:        d.Hostname,
			PID:             d.PID,
			GoVersion:       d.GoVersion,
			OS:              d.OS,
			Arch:            d.Arch,
			Status:          d.Status,
			StartedAt:       d.StartedAt,
			LastHeartbeatAt: d.LastHeartbeatAt,
		})
	}
	return out, nil
}

// Package storage defines vendor-neutral multi-store topology, role/domain routing,
// local-key locking, driver plugin registration, and runtime management contracts.
package storage

import (
	"fmt"
	"strings"
)

// StoreKind identifies the functional category of a physical storage instance.
type StoreKind string

const (
	KindDatastore StoreKind = "datastore"
	KindCache     StoreKind = "cache"
	KindBlob      StoreKind = "blob"
	KindPubSub    StoreKind = "pubsub"
)

func (k StoreKind) Valid() bool {
	switch k {
	case KindDatastore, KindCache, KindBlob, KindPubSub:
		return true
	default:
		return false
	}
}

// Role identifies a logical global default storage slot.
type Role string

const (
	RoleConfig Role = "config"
	RoleData   Role = "data"
	RoleAudit  Role = "audit"
	RoleJobs   Role = "jobs"
	RoleCache  Role = "cache"
	RoleBlob   Role = "blob"
	RolePubSub Role = "pubsub"
)

// ExpectedKind returns the StoreKind compatible with r.
func (r Role) ExpectedKind() StoreKind {
	switch r {
	case RoleConfig, RoleData, RoleAudit, RoleJobs:
		return KindDatastore
	case RoleCache:
		return KindCache
	case RoleBlob:
		return KindBlob
	case RolePubSub:
		return KindPubSub
	default:
		return ""
	}
}

// ValidStoreID validates a named store identifier (lowercase alnum, '-', '_', 1..48 chars).
func ValidStoreID(id string) bool {
	if len(id) == 0 || len(id) > 48 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !ok {
			return false
		}
		if i == 0 && (c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// StoreSpec defines one named physical store instance in topology.json.
type StoreSpec struct {
	Kind             StoreKind      `json:"kind"`
	Driver           string         `json:"driver"`
	Label            string         `json:"label,omitempty"`
	BudgetBytes      int64          `json:"budgetBytes,omitempty"`
	WarnThresholdPct int            `json:"warnThresholdPct,omitempty"`
	CritThresholdPct int            `json:"critThresholdPct,omitempty"`
	Config           map[string]any `json:"config,omitempty"`
}

// Clone returns a deep copy of StoreSpec.
func (s StoreSpec) Clone() StoreSpec {
	out := s
	if s.Config != nil {
		out.Config = make(map[string]any, len(s.Config))
		for k, v := range s.Config {
			out.Config[k] = v
		}
	}
	return out
}

// LifecycleState describes the operational role of a physical storage node,
// decoupled from connectivity Health.
type LifecycleState string

const (
	LifecycleIdle      LifecycleState = "idle"
	LifecycleSyncing   LifecycleState = "syncing"
	LifecycleMigrating LifecycleState = "migrating"
	LifecycleReplica   LifecycleState = "replica"
	LifecycleActive    LifecycleState = "active"
	LifecycleDraining  LifecycleState = "draining"
)

// RedactedStoreSpec is safe to return to the Admin Console without leaking credentials.
type RedactedStoreSpec struct {
	ID               string          `json:"id"`
	Kind             StoreKind       `json:"kind"`
	Driver           string          `json:"driver"`
	Label            string          `json:"label,omitempty"`
	Config           map[string]any  `json:"config,omitempty"`
	HasSecrets       map[string]bool `json:"hasSecrets,omitempty"`
	Locked           bool            `json:"locked"`
	LockReason       string          `json:"lockReason,omitempty"`
	UsedByRoles      []Role          `json:"usedByRoles,omitempty"`
	UsedByOwners     []string        `json:"usedByOwners,omitempty"`
	Lifecycle        LifecycleState  `json:"lifecycle"`
	BudgetBytes      int64           `json:"budgetBytes,omitempty"`
	WarnThresholdPct int             `json:"warnThresholdPct,omitempty"`
	CritThresholdPct int             `json:"critThresholdPct,omitempty"`
	Health           StoreHealth     `json:"health"`
}

// BlobGroupSpec configures optional multi-pool object storage orchestration
// (single_active, active_standby async replication, or read_fallback migration).
type BlobGroupSpec struct {
	Mode                string   `json:"mode"` // "single_active" | "active_standby" | "read_fallback"
	PrimaryStoreID      string   `json:"primaryStoreId"`
	ReplicaStoreIDs     []string `json:"replicaStoreIds,omitempty"`
	FallbackStoreIDs    []string `json:"fallbackStoreIds,omitempty"`
	ReadFailover        bool     `json:"readFailover,omitempty"`
	ReplicationMode     string   `json:"replicationMode,omitempty"` // "async" (default) | "sync"
	WriteFenceTimeoutMs int      `json:"writeFenceTimeoutMs,omitempty"`
}

// Clone returns a deep copy of BlobGroupSpec.
func (g BlobGroupSpec) Clone() BlobGroupSpec {
	out := g
	if g.ReplicaStoreIDs != nil {
		out.ReplicaStoreIDs = append([]string(nil), g.ReplicaStoreIDs...)
	}
	if g.FallbackStoreIDs != nil {
		out.FallbackStoreIDs = append([]string(nil), g.FallbackStoreIDs...)
	}
	return out
}

// StoreHealth reports live status for one physical store instance.
type StoreHealth struct {
	State         string `json:"state"` // "ready" | "degraded" | "idle" | "error"
	Message       string `json:"message,omitempty"`
	LatencyMs     int64  `json:"latencyMs,omitempty"`
	EngineVersion string `json:"engineVersion,omitempty"`
	CheckedAt     string `json:"checkedAt,omitempty"`
}

// RoleBindings maps logical default roles to named store IDs.
type RoleBindings struct {
	Config string `json:"config"`
	Data   string `json:"data"`
	Audit  string `json:"audit"`
	Jobs   string `json:"jobs,omitempty"`
	Cache  string `json:"cache"`
	Blob   string `json:"blob"`
	PubSub string `json:"pubsub"`
}

// Get returns the configured store ID for role (with Jobs falling back to Data if empty).
func (rb RoleBindings) Get(role Role) string {
	switch role {
	case RoleConfig:
		return strings.TrimSpace(rb.Config)
	case RoleData:
		return strings.TrimSpace(rb.Data)
	case RoleAudit:
		return strings.TrimSpace(rb.Audit)
	case RoleJobs:
		if v := strings.TrimSpace(rb.Jobs); v != "" {
			return v
		}
		return strings.TrimSpace(rb.Data)
	case RoleCache:
		return strings.TrimSpace(rb.Cache)
	case RoleBlob:
		return strings.TrimSpace(rb.Blob)
	case RolePubSub:
		return strings.TrimSpace(rb.PubSub)
	default:
		return ""
	}
}

// DomainBinding defines optional per-domain / per-plugin store overrides.
type DomainBinding struct {
	Datastore string `json:"datastore,omitempty"`
	Cache     string `json:"cache,omitempty"`
	Blob      string `json:"blob,omitempty"`
	PubSub    string `json:"pubsub,omitempty"`
}

func (db DomainBinding) IsEmpty() bool {
	return strings.TrimSpace(db.Datastore) == "" &&
		strings.TrimSpace(db.Cache) == "" &&
		strings.TrimSpace(db.Blob) == "" &&
		strings.TrimSpace(db.PubSub) == ""
}

func (db DomainBinding) Get(kind StoreKind) string {
	switch kind {
	case KindDatastore:
		return strings.TrimSpace(db.Datastore)
	case KindCache:
		return strings.TrimSpace(db.Cache)
	case KindBlob:
		return strings.TrimSpace(db.Blob)
	case KindPubSub:
		return strings.TrimSpace(db.PubSub)
	default:
		return ""
	}
}

// TopologyVersion is the current schema version of <dataDir>/topology.json.
const TopologyVersion = 2

// DatastoreGroupSpec configures engine-native read replicas and optional warm standby DR sync
// for a logical datastore role or domain override. All writes, transactions, and WithPrimaryRead
// queries remain strictly pinned to PrimaryStoreID.
type DatastoreGroupSpec struct {
	PrimaryStoreID          string   `json:"primaryStoreId"`
	ReadReplicaStoreIDs     []string `json:"readReplicaStoreIds,omitempty"`
	StandbyStoreID          string   `json:"standbyStoreId,omitempty"`
	ReadPreference          string   `json:"readPreference,omitempty"`          // "primary" (default) | "prefer_replica" | "replica_only_fallback_primary"
	StandbySyncIntervalMins int      `json:"standbySyncIntervalMins,omitempty"` // 0 = manual only
}

// Clone returns a deep copy of DatastoreGroupSpec.
func (g DatastoreGroupSpec) Clone() DatastoreGroupSpec {
	out := g
	if g.ReadReplicaStoreIDs != nil {
		out.ReadReplicaStoreIDs = append([]string(nil), g.ReadReplicaStoreIDs...)
	}
	return out
}

// TopologyDocument is the minimal bootstrap manifest persisted in <dataDir>/topology.json.
type TopologyDocument struct {
	Version         int                           `json:"version"`
	Revision        int64                         `json:"revision,omitempty"`
	ConfiguredAt    string                        `json:"configuredAt,omitempty"`
	LocalKeys       []string                      `json:"localKeys,omitempty"`
	Stores          map[string]StoreSpec          `json:"stores"`
	BlobGroups      map[string]BlobGroupSpec      `json:"blobGroups,omitempty"`
	DatastoreGroups map[string]DatastoreGroupSpec `json:"datastoreGroups,omitempty"`
	Roles           RoleBindings                  `json:"roles"`
	Bindings        map[string]DomainBinding      `json:"bindings,omitempty"`
	SigningSecret   string                        `json:"signingSecret,omitempty"`
}

// Clone returns a deep copy of TopologyDocument.
func (d TopologyDocument) Clone() TopologyDocument {
	out := d
	if d.LocalKeys != nil {
		out.LocalKeys = append([]string(nil), d.LocalKeys...)
	}
	if d.Stores != nil {
		out.Stores = make(map[string]StoreSpec, len(d.Stores))
		for k, v := range d.Stores {
			out.Stores[k] = v.Clone()
		}
	}
	if d.BlobGroups != nil {
		out.BlobGroups = make(map[string]BlobGroupSpec, len(d.BlobGroups))
		for k, v := range d.BlobGroups {
			out.BlobGroups[k] = v.Clone()
		}
	}
	if d.DatastoreGroups != nil {
		out.DatastoreGroups = make(map[string]DatastoreGroupSpec, len(d.DatastoreGroups))
		for k, v := range d.DatastoreGroups {
			out.DatastoreGroups[k] = v.Clone()
		}
	}
	if d.Bindings != nil {
		out.Bindings = make(map[string]DomainBinding, len(d.Bindings))
		for k, v := range d.Bindings {
			out.Bindings[k] = v
		}
	}
	return out
}

// ResolveDatastoreGroup looks up a named DatastoreGroupSpec by group ID.
func (d TopologyDocument) ResolveDatastoreGroup(ref string) (DatastoreGroupSpec, bool) {
	if len(d.DatastoreGroups) == 0 {
		return DatastoreGroupSpec{}, false
	}
	g, ok := d.DatastoreGroups[strings.TrimSpace(ref)]
	return g, ok
}

// ResolvePrimaryDatastoreStoreID returns the underlying physical primary store ID for a
// datastore reference that may point either directly to a store or to a DatastoreGroup.
func (d TopologyDocument) ResolvePrimaryDatastoreStoreID(ref string) string {
	ref = strings.TrimSpace(ref)
	if g, ok := d.ResolveDatastoreGroup(ref); ok {
		return strings.TrimSpace(g.PrimaryStoreID)
	}
	return ref
}

// ResolveBlobGroup looks up a named BlobGroupSpec by group ID.
func (d TopologyDocument) ResolveBlobGroup(ref string) (BlobGroupSpec, bool) {
	if len(d.BlobGroups) == 0 {
		return BlobGroupSpec{}, false
	}
	g, ok := d.BlobGroups[strings.TrimSpace(ref)]
	return g, ok
}

// ResolvePrimaryBlobStoreID returns the underlying physical primary store ID for a
// blob reference that may point either directly to a store or to a BlobGroup.
func (d TopologyDocument) ResolvePrimaryBlobStoreID(ref string) string {
	ref = strings.TrimSpace(ref)
	if g, ok := d.ResolveBlobGroup(ref); ok {
		return strings.TrimSpace(g.PrimaryStoreID)
	}
	return ref
}

// ResolveStoreID resolves the effective physical StoreID for an owner & kind, returning
// (storeID, overridden, inheritedRole).
func (d TopologyDocument) ResolveStoreID(ownerID string, defaultRole Role, kind StoreKind) (string, bool, Role) {
	if b, ok := d.Bindings[ownerID]; ok {
		if id := b.Get(kind); id != "" {
			return id, true, defaultRole
		}
	}
	role := defaultRole
	switch kind {
	case KindCache:
		role = RoleCache
	case KindBlob:
		role = RoleBlob
	case KindPubSub:
		role = RolePubSub
	case KindDatastore:
		if role == "" {
			role = RoleData
		}
	}
	return d.Roles.Get(role), false, role
}

// Validate checks internal referential integrity of the topology document.
func (d TopologyDocument) Validate() error {
	if len(d.Stores) == 0 {
		return fmt.Errorf("topology: at least one store must be defined")
	}
	for id, spec := range d.Stores {
		if !ValidStoreID(id) {
			return fmt.Errorf("topology: invalid store id %q", id)
		}
		if !spec.Kind.Valid() {
			return fmt.Errorf("topology: store %q has invalid kind %q", id, spec.Kind)
		}
		if strings.TrimSpace(spec.Driver) == "" {
			return fmt.Errorf("topology: store %q missing driver", id)
		}
	}
	for gid, grp := range d.BlobGroups {
		if !ValidStoreID(gid) {
			return fmt.Errorf("topology: invalid blob group id %q", gid)
		}
		if _, collision := d.Stores[gid]; collision {
			return fmt.Errorf("topology: blob group id %q collides with an existing store id", gid)
		}
		switch grp.Mode {
		case "", "single_active", "active_standby", "read_fallback":
		default:
			return fmt.Errorf("topology: blob group %q has invalid mode %q", gid, grp.Mode)
		}
		primary, ok := d.Stores[strings.TrimSpace(grp.PrimaryStoreID)]
		if !ok || primary.Kind != KindBlob {
			return fmt.Errorf("topology: blob group %q primary %q must reference a blob store", gid, grp.PrimaryStoreID)
		}
		for _, rid := range grp.ReplicaStoreIDs {
			st, ok := d.Stores[strings.TrimSpace(rid)]
			if !ok || st.Kind != KindBlob {
				return fmt.Errorf("topology: blob group %q replica %q must reference a blob store", gid, rid)
			}
		}
		for _, fid := range grp.FallbackStoreIDs {
			st, ok := d.Stores[strings.TrimSpace(fid)]
			if !ok || st.Kind != KindBlob {
				return fmt.Errorf("topology: blob group %q fallback %q must reference a blob store", gid, fid)
			}
		}
	}
	for gid, grp := range d.DatastoreGroups {
		if !ValidStoreID(gid) {
			return fmt.Errorf("topology: invalid datastore group id %q", gid)
		}
		if _, collision := d.Stores[gid]; collision {
			return fmt.Errorf("topology: datastore group id %q collides with an existing store id", gid)
		}
		if _, collision := d.BlobGroups[gid]; collision {
			return fmt.Errorf("topology: datastore group id %q collides with an existing blob group id", gid)
		}
		switch grp.ReadPreference {
		case "", "primary", "prefer_replica", "replica_only_fallback_primary":
		default:
			return fmt.Errorf("topology: datastore group %q has invalid readPreference %q", gid, grp.ReadPreference)
		}
		primary, ok := d.Stores[strings.TrimSpace(grp.PrimaryStoreID)]
		if !ok || primary.Kind != KindDatastore {
			return fmt.Errorf("topology: datastore group %q primary %q must reference a datastore", gid, grp.PrimaryStoreID)
		}
		for _, rid := range grp.ReadReplicaStoreIDs {
			st, ok := d.Stores[strings.TrimSpace(rid)]
			if !ok || st.Kind != KindDatastore {
				return fmt.Errorf("topology: datastore group %q readReplica %q must reference a datastore", gid, rid)
			}
		}
		if sid := strings.TrimSpace(grp.StandbyStoreID); sid != "" {
			st, ok := d.Stores[sid]
			if !ok || st.Kind != KindDatastore {
				return fmt.Errorf("topology: datastore group %q standby %q must reference a datastore", gid, sid)
			}
		}
	}
	checkRole := func(role Role, required bool) error {
		id := d.Roles.Get(role)
		if id == "" {
			if required {
				return fmt.Errorf("topology: role %q must reference a store", role)
			}
			return nil
		}
		if role == RoleBlob {
			if _, isGroup := d.BlobGroups[id]; isGroup {
				return nil
			}
		}
		if role == RoleData || role == RoleAudit || role == RoleJobs {
			if _, isGroup := d.DatastoreGroups[id]; isGroup {
				return nil
			}
		}
		spec, ok := d.Stores[id]
		if !ok {
			return fmt.Errorf("topology: role %q references unknown store %q", role, id)
		}
		if spec.Kind != role.ExpectedKind() {
			return fmt.Errorf("topology: role %q requires kind %q, store %q has kind %q", role, role.ExpectedKind(), id, spec.Kind)
		}
		return nil
	}
	for _, r := range []struct {
		role Role
		req  bool
	}{
		{RoleConfig, true},
		{RoleData, true},
		{RoleAudit, true},
		{RoleJobs, false},
		{RoleCache, true},
		{RoleBlob, true},
		{RolePubSub, true},
	} {
		if err := checkRole(r.role, r.req); err != nil {
			return err
		}
	}
	for owner, b := range d.Bindings {
		if strings.TrimSpace(owner) == "" {
			return fmt.Errorf("topology: empty domain binding owner key")
		}
		for _, pair := range []struct {
			kind StoreKind
			id   string
		}{
			{KindDatastore, strings.TrimSpace(b.Datastore)},
			{KindCache, strings.TrimSpace(b.Cache)},
			{KindBlob, strings.TrimSpace(b.Blob)},
			{KindPubSub, strings.TrimSpace(b.PubSub)},
		} {
			if pair.id == "" {
				continue
			}
			if pair.kind == KindBlob {
				if _, isGroup := d.BlobGroups[pair.id]; isGroup {
					continue
				}
			}
			if pair.kind == KindDatastore {
				if _, isGroup := d.DatastoreGroups[pair.id]; isGroup {
					continue
				}
			}
			spec, ok := d.Stores[pair.id]
			if !ok {
				return fmt.Errorf("topology: binding %q (%s) references unknown store %q", owner, pair.kind, pair.id)
			}
			if spec.Kind != pair.kind {
				return fmt.Errorf("topology: binding %q (%s) requires kind %q, store %q has kind %q", owner, pair.kind, pair.kind, pair.id, spec.Kind)
			}
		}
	}
	return nil
}

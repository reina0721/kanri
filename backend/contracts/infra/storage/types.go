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
	Kind   StoreKind      `json:"kind"`
	Driver string         `json:"driver"`
	Label  string         `json:"label,omitempty"`
	Config map[string]any `json:"config,omitempty"`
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

// RedactedStoreSpec is safe to return to the Admin Console without leaking credentials.
type RedactedStoreSpec struct {
	ID          string          `json:"id"`
	Kind        StoreKind       `json:"kind"`
	Driver      string          `json:"driver"`
	Label       string          `json:"label,omitempty"`
	Config      map[string]any  `json:"config,omitempty"`
	HasSecrets  map[string]bool `json:"hasSecrets,omitempty"`
	Locked      bool            `json:"locked"`
	LockReason  string          `json:"lockReason,omitempty"`
	UsedByRoles []Role          `json:"usedByRoles,omitempty"`
	UsedByOwners []string       `json:"usedByOwners,omitempty"`
	Health      StoreHealth     `json:"health"`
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

// TopologyDocument is the minimal bootstrap manifest persisted in <dataDir>/topology.json.
type TopologyDocument struct {
	Version       int                      `json:"version"`
	ConfiguredAt  string                   `json:"configuredAt,omitempty"`
	LocalKeys     []string                 `json:"localKeys,omitempty"`
	Stores        map[string]StoreSpec     `json:"stores"`
	Roles         RoleBindings             `json:"roles"`
	Bindings      map[string]DomainBinding `json:"bindings,omitempty"`
	SigningSecret string                   `json:"signingSecret,omitempty"`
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
	if d.Bindings != nil {
		out.Bindings = make(map[string]DomainBinding, len(d.Bindings))
		for k, v := range d.Bindings {
			out.Bindings[k] = v
		}
	}
	return out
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
	checkRole := func(role Role, required bool) error {
		id := d.Roles.Get(role)
		if id == "" {
			if required {
				return fmt.Errorf("topology: role %q must reference a store", role)
			}
			return nil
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

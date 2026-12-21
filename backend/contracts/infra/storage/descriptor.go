package storage

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

// ConsistencyMode indicates how multi-domain workflows involving a domain execute under
// the current topology binding.
type ConsistencyMode string

const (
	ConsistencyStandalone ConsistencyMode = "standalone"
	ConsistencyNativeACID ConsistencyMode = "native_acid"
	ConsistencySplitSaga  ConsistencyMode = "split_saga"
)

// DomainDescriptor is contributed passively by every persistence-owning domain or
// system component to SPI slot "storage.descriptors@1".
type DomainDescriptor struct {
	// OwnerID is the canonical extension owner identifier (e.g. "domains.spaces", "system.jobs").
	OwnerID string
	// Group classifies the domain for UI presentation (e.g. "control", "identity", "org", "library", "storage", "sync", "system").
	Group string
	// DefaultRole is the default datastore role when no per-domain override is set.
	DefaultRole Role
	// Needs lists every StoreKind consumed by this owner (e.g. [KindDatastore] or [KindDatastore, KindBlob]).
	Needs []StoreKind
	// Collections enumerates logical collections/tables exclusively owned by this owner.
	Collections []string
	// TxPartners lists sibling OwnerIDs that participate in co-located ACID transactions when sharing a store,
	// or fall back to compensating Saga flows when bound to separate stores.
	TxPartners []string
	// Order controls deterministic schema preparation order (lower runs first).
	Order int
	// Prepare idempotently ensures tables/collections, indexes, and seed data on ds.
	Prepare func(ctx context.Context, ds datastore.Store) error
	// SchemaPlan exposes declarative preparation to hosts that batch work per physical store.
	SchemaPlan *SchemaPlan
	// Inspect verifies declared indexes/schemas on ds during maintenance checks.
	Inspect func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error)
	// FlushCaches clears domain-local L1 caches after a live store binding switch.
	FlushCaches func()
}

type SchemaPlan struct {
	Schemas []datastore.SchemaSpec
	Seed    func(context.Context, datastore.Store) error
}

// WithSchemas provides the individual preparation and inspection callbacks used
// by maintenance tools as well as the plan used by batch-capable hosts.
func (d DomainDescriptor) WithSchemas(specs []datastore.SchemaSpec, seed func(context.Context, datastore.Store) error) DomainDescriptor {
	d.SchemaPlan = &SchemaPlan{Schemas: specs, Seed: seed}
	d.Prepare = func(ctx context.Context, ds datastore.Store) error {
		if err := datastore.EnsureSchemas(ctx, ds, specs); err != nil {
			return err
		}
		if seed != nil {
			return seed(ctx, ds)
		}
		return nil
	}
	if d.Inspect == nil {
		d.Inspect = func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			reports := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				report, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				reports = append(reports, report)
			}
			return reports, nil
		}
	}
	return d
}

// EnsureTablesOnly idempotently creates empty collections/tables declared by d without
// building secondary/unique indexes, running startup seed callbacks, or clobbering TTL specs.
func (d DomainDescriptor) EnsureTablesOnly(ctx context.Context, ds datastore.Store) error {
	if d.SchemaPlan == nil || len(d.SchemaPlan.Schemas) == 0 {
		return nil
	}
	cols := make([]string, 0, len(d.SchemaPlan.Schemas))
	for _, spec := range d.SchemaPlan.Schemas {
		if spec.Collection != "" {
			cols = append(cols, spec.Collection)
		}
	}
	return datastore.EnsureTablesOnly(ctx, ds, cols)
}

// EnsureIndexesOnly builds all declared indexes on ds without executing startup seed callbacks.
// Used after bulk copy during data mobility so secondary/unique indexes are created once over
// the copied dataset and never race with domain seeders.
func (d DomainDescriptor) EnsureIndexesOnly(ctx context.Context, ds datastore.Store) error {
	if d.SchemaPlan != nil && len(d.SchemaPlan.Schemas) > 0 {
		return datastore.EnsureSchemas(ctx, ds, d.SchemaPlan.Schemas)
	}
	if d.Prepare != nil {
		return d.Prepare(ctx, ds)
	}
	return nil
}

// BatchEnsureTablesOnly creates all declared empty collections/tables across descs in a single
// batched driver call without touching indexes or TTL specs.
func BatchEnsureTablesOnly(ctx context.Context, ds datastore.Store, descs []DomainDescriptor) error {
	seen := make(map[string]bool)
	cols := make([]string, 0, len(descs)*2)
	for _, d := range descs {
		if d.SchemaPlan != nil {
			for _, spec := range d.SchemaPlan.Schemas {
				if spec.Collection != "" && !seen[spec.Collection] {
					seen[spec.Collection] = true
					cols = append(cols, spec.Collection)
				}
			}
		}
		for _, c := range d.Collections {
			if c != "" && !seen[c] {
				seen[c] = true
				cols = append(cols, c)
			}
		}
	}
	return datastore.EnsureTablesOnly(ctx, ds, cols)
}

// BatchEnsureIndexesOnly aggregates all SchemaSpecs across descs and executes a single
// batched datastore.EnsureSchemas call so PG builds all indexes in one DDL transaction.
func BatchEnsureIndexesOnly(ctx context.Context, ds datastore.Store, descs []DomainDescriptor) error {
	specs := make([]datastore.SchemaSpec, 0, len(descs)*2)
	for _, d := range descs {
		if d.SchemaPlan != nil && len(d.SchemaPlan.Schemas) > 0 {
			specs = append(specs, d.SchemaPlan.Schemas...)
		} else if d.Prepare != nil {
			if err := d.Prepare(ctx, ds); err != nil {
				return err
			}
		}
	}
	if len(specs) == 0 {
		return nil
	}
	return datastore.EnsureSchemas(ctx, ds, specs)
}

// DescriptorSink accepts passive DomainDescriptor contributions ("storage.descriptors@1").
type DescriptorSink interface {
	AddDescriptor(DomainDescriptor) error
}

// ResolvedDomainView describes the effective runtime storage binding for one registered owner.
type ResolvedDomainView struct {
	OwnerID         string               `json:"ownerId"`
	Group           string               `json:"group"`
	DefaultRole     Role                 `json:"defaultRole"`
	Needs           []StoreKind          `json:"needs"`
	Collections     []string             `json:"collections,omitempty"`
	TxPartners      []string             `json:"txPartners,omitempty"`
	Effective       map[StoreKind]string `json:"effective"`
	Overridden      map[StoreKind]bool   `json:"overridden"`
	Locked          bool                 `json:"locked"`
	ConsistencyMode ConsistencyMode      `json:"consistencyMode"`
	SplitPartners   []string             `json:"splitPartners,omitempty"`
}

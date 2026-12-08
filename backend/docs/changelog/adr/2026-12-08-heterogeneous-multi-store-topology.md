# ADR: Heterogeneous Multi-Store Topology and Vendor-Neutral Datastore Layer

Status: implemented

## Problem

Coupling every control-plane setting, business domain collection, background job queue, and append-only audit log to a single MongoDB replica set creates three operational and architectural bottlenecks:

1. **Blast-Radius Coupling**: Control-plane configuration, high-volume audit logs, and user knowledge libraries compete for the same lock domain, backup cadence, and failure mode.
2. **Engine Lock-In**: Binding domain persistence packages directly to vendor BSON and MongoDB driver APIs prevents lightweight zero-dependency deployments (pure-Go SQLite) or PostgreSQL-backed enterprise deployments without rewriting domain logic.
3. **Static Single-Store Boot**: Requiring process restarts and global environment variable swaps for every storage change blocks per-domain scaling, live store provisioning, and visual topology inspection in the Admin Console.

## Decision

Kanri uses a Stalwart-inspired heterogeneous multi-store topology coordinated by `system/storage` and persisted in `<dataDir>/topology.json` (Schema `version: 2`):

1. **Role Defaults Plus Per-Domain Overrides**: Four store kinds (`datastore`, `cache`, `blob`, `pubsub`) bind to seven logical roles (`config`, `data`, `audit`, `jobs` falling back to `data`, `cache`, `blob`, `pubsub`), with optional per-owner overrides under `bindings[ownerId]`. The zero-config default physically isolates control-plane configuration (`config.db`), business data (`data.db`), and audit facts (`audit.db`) across three pure-Go WAL-mode SQLite files plus `local-blobs`, `mem-cache`, and `mem-pubsub`.
2. **Neutral Driver and Descriptor SPI Slots**: Ten engine drivers (`sqlite`, `postgres`, `mongodb`, `memory`/`redis` cache, `local`/`s3` blob, `memory`/`redis`/`nats` pub/sub) register under vendor-neutral `DriverMeta.SlotID` identifiers on `storage.drivers@1`. Persistence-owning leaves passively declare ownership, collections, schema preparation/inspection hooks, and `TxPartners` via `storage.descriptors@1`. Vendor SDK imports stay confined to `extensions/integrations/*/internal/`.
3. **Closed-AST Datastore Contract and `ds` Struct Tags**: All domains and system stores code against `contracts/infra/datastore` (18-operator injection-safe `Filter` AST, atomic `Update` ops, partial-unique/TTL/multikey `IndexSpec`, 30-character fixed-width UTC timestamps, and `ds:"..."` persistence tags with `json:"..."` fallback). Every datastore driver satisfies `datastore/conformance.RunSuite`.
4. **Co-Located ACID With Split-Store Compensating Sagas**: `datastore.Router.WithinCoLocatedTx` runs native engine transactions whenever declared `TxPartners` (`accounts` ↔ `profiles`/`invitations`/`verification`, `spaces` ↔ `acl`) resolve to the same physical `StoreID`. When bound across distinct stores, partner flows execute ordered per-store commits with explicit compensating rollback and report `consistencyMode: "split_saga"` in topology snapshots and dry-run previews.
5. **Lock-Enforced Live Hot-Switching**: `localKeys` glob/negation rules and `KANRI_TOPOLOGY_LOCKED` / `KANRI_TOPOLOGY_LOCAL_KEYS` environment locks guard critical topology entries against Admin Console mutation (`403 storageadmin.key_locked`). Non-bootstrap binding changes prepare target schemas, persist `topology.json`, atomically swap `dsHandle` pointers, trigger `OnSwitch` L1 cache invalidation, and close unreferenced pools without restarting the process; changes touching `roles.config` or `roles.pubsub` persist safely and require restart.

Detailed contracts and API semantics live in [Multi-Store Topology and Datastore Specification](../../specs/storage-topology-and-datastore.md).

## Alternatives considered

- **Single Database With Logical Collection Prefixes**: Rejected because control-plane state, business spaces, and compliance audit logs still share one failure domain, backup schedule, and database engine.
- **ORM or Raw SQL Abstraction**: Rejected because domains already model nested documents, partial-unique indexes, and multikey ancestor arrays (`ancestorIds`, `ancestorTeamIds`) cleanly; an ORM would force brittle relational schema migrations and drop MongoDB parity, whereas a closed document-record AST maps cleanly onto SQLite JSON, PostgreSQL JSONB+GIN, and MongoDB BSON.
- **Distributed Two-Phase Commit (2PC) Across Heterogeneous Engines**: Rejected because SQLite, PostgreSQL, and MongoDB do not share an interoperable XA coordinator and 2PC introduces coordinator-failure lock stalls. Co-located native ACID for shared stores combined with explicit compensating Sagas for split stores preserves strict invariants without distributed locks.
- **Storing Primary Topology Inside the Config Database**: Rejected due to bootstrap circularity—the host must know where `config.db` lives before opening it. Keeping `<dataDir>/topology.json` minimal and self-contained mirrors Stalwart's `localKeys` bootstrap model.

## Consequences

- **Benefits**: Zero-dependency single-binary startup with immediate physical isolation of config, business data, and audit logs; seamless heterogeneous mixing across SQLite, PostgreSQL, MongoDB, Redis, S3/R2/MinIO, and NATS; zero-restart per-domain store switching with live impact previews in `/storage`; zero vendor SDK leakage into contracts or domains.
- **Maintenance Costs**: New datastore query operators or index types must be implemented across all three datastore drivers and covered by `datastore/conformance.RunSuite`; switching a domain's binding does not migrate historical rows automatically and requires explicit offline migration when moving live datasets.
- **Enforcing Guards**: `tests/arch` neutral-port and capability-layout guards (`make arch-static`), `tests/compat/multistore_e2e_test.go` (physical isolation, live hot-switch, split-store Saga, and `localKeys` lock E2E), `tests/compat/setup_order_test.go` (`storage.descriptors@1` completeness), and `tools/surfacecheck` Schema v2 (`make surface-check`).

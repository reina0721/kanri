# ADR: PostgreSQL Performance Restoration, Zero-Collision Data Mobility, Datastore Groups & 3-2-1 Encrypted Backups

Status: implemented

## Problem

Production migrations (`data-sqlite → gates-data-pg`), bitrot scrub runs, and a full-stack audit of `pgdriver`, `sqlitedriver`, `mongodriver`, `system/storage`, `storageadmin`, `system/maintenance`, and Console `/storage` uncovered four linked failure classes:

1. **PostgreSQL Query & Index Regressions**:
   - `pgdriver/schema.go` wrapped `ValueNumber`/`ValueBool` indexes in `CASE WHEN jsonb_typeof(...) ... END` without updating `pgCompareExpr`, numeric `OpIn`/`OpNin`, or `buildPGLiteralFilter`, causing PostgreSQL to fall back to `Seq Scan` on numeric/boolean indexed lookups.
   - `buildPGOrder` emitted a dual-key sort expression (`CASE WHEN ... END DIR, (doc #>> ...) DIR`) for all non-`_id` fields, defeating index-ordered scans on text, timestamp, and compound numeric indexes.
   - `poolCfg.MaxConns == 0` was unreachable (capping unconfigured 2–4 core deployments at 4 connections instead of 25), `QueryExecModeExec` disabled statement/describe caching, and `safePGIndexName` hash suffixes left legacy `>60`-char truncated indexes orphaned on upgrades.
2. **Data Mobility Collisions, 54s Stalls & Scrub Math**:
   - Pre-seeded targets (e.g., `rbac-api-lists` / `rbac-roles` with random `_id`s) collided on secondary unique indexes during `InsertBatch` and `ON CONFLICT (id)` fallback `Replace`.
   - `ensureTargetTablesOnly` / `ensureTargetIndexesOnly` looped serially over 33 descriptors (~528 PG RTTs), and passing index-less `SchemaSpec`s to `EnsureSchemas` overwrote `_kanri_schema_objects` fingerprints and deleted `_kanri_ttl_specs` rows.
   - `blob_bitrot_scrub` froze `TotalItems` at a stale `CASCount` snapshot (displaying `382/50`) and lacked resume cursors for `avatars/` and `previews/`.
3. **Collapsed Multi-Pool `blobGroups`, Telemetry & Lifecycle**:
   - Console `BindingsPanel` and `TopologyGraph` could not bind or render `BlobGroups`; `DeleteStore` allowed removing stores referenced by unbound groups without validating `topology.json`.
   - `blobHandle` skipped `active_standby` failover on `PresignGet` and delete propagation on `DeleteObject`; cold-tier `DeleteSourceAfter` caused 404s on idle pools; `StoreSpec` dropped `BudgetBytes`; Local FS telemetry divided entire OS mount usage by Kanri soft budget; `mobility.Engine` lacked `runtimecfg.Reader`.
4. **Datastore HA, Warm Standby DR & Multi-Target Backups**:
   - Single-role heterogeneous dual-primary writes are a distributed consistency anti-pattern, yet Kanri lacked engine-native read-replica routing, scheduled warm standby DR sync, and multi-target 3-2-1 backup fan-out.

## Decision

1. **Restore & Upgrade PostgreSQL Performance and Cross-Driver Parity**:
   - Share `pgTypedNumberExpr` / `pgTypedBoolExpr` identically across `indexClause`, `pgCompareExpr`, numeric `OpIn`/`OpNin`, and `buildPGLiteralFilter`; inline boolean literals for generic-plan partial-index matching.
   - Cache declared `KeyType`s per `(collection, field)` on `pgdriver.Store` so `buildPGOrder` emits single-key index-matchable expressions.
   - Restore default `MaxConns = 25` when `pool_max_conns` is unset in DSN, switch default exec mode to `QueryExecModeCacheDescribe` (configurable via `queryExecMode`), drop orphaned `legacyTruncatedPGIndexName` indexes during schema preparation, use `EXCLUDED.doc` on `replaceFast`, use `?| $N::text[]` on homogeneous string `OpArrayContainsAny`, and pipeline `UpdateMany` slow paths via `pgx.Batch`.
   - Add optional `datastore.BatchUpserter` (`UpsertBatch`), `TablesEnsurer` (`EnsureTablesOnly`), and `CollectionCleaner` (`TruncateCollections`) across PG, SQLite (fixing `OpNot` missing-field semantics + `tx.PrepareContext`), and MongoDB (adding `PrimaryRead` on `Count`).
   - Add `KeyType: datastore.ValueNumber` on `auditstore` `chainSeq` and `system/jobs` `priority` indexes.
2. **Fast, Idempotent, Zero-Collision Data Mobility**:
   - Inspect target collections in `Engine.Preview` (`targetHasData`, `targetDocCount`, `targetCollections`) and require explicit `overwriteTarget: true` (else `409 storageadmin.target_not_empty`) to run batched `TruncateCollections(..., true)` before bulk copy.
   - Replace serial 33-descriptor loops with `storage.BatchEnsureTablesOnly` / `storage.BatchEnsureIndexesOnly`, use `pageSize = 500` + `datastore.UpsertBatch`, throttle and lock `adaptiveBackoffIfHot`, wire `runtimecfg.Reader` into `domains.storageadmin.engine`, recount live targets on fresh `blob_bitrot_scrub`, add non-CAS resume cursors, and renew `blob_mobility_leases` via a 15m heartbeat.
3. **Recover Multi-Pool `blobGroups`, Telemetry & Cold-Tier Continuity**:
   - Protect all declared `BlobGroups` and `DatastoreGroups` in `DeleteStore` and validate `nextDoc.Validate()` before saving.
   - Add `active_standby` failover on `PresignGet`, delete propagation on `DeleteObject`, `draining` tracking during PubSub bridges, startup topology mirror convergence in `Registry.Init`, top-level `StoreSpec.BudgetBytes`, honest Local FS telemetry separation, and transient idle-pool opening in `blobs` HTTP stream fallback.
4. **Add `datastoreGroups`, Warm Standby DR Sync & Multi-Target 3-2-1 Encrypted Backups**:
   - Add `DatastoreGroupSpec` (`PrimaryStoreID`, `ReadReplicaStoreIDs`, `StandbyStoreID`, `ReadPreference`, `StandbySyncIntervalMins`) and `dsHandle` read-replica routing (writes, transactions, and `WithPrimaryRead` pinned to primary; non-primary reads round-robin across healthy replicas with primary fallback).
   - Add `datastore_standby_sync` mobility job, `UpsertDatastoreGroup`/`DeleteDatastoreGroup`/`PromoteDatastoreStandby`, and `/api/v1/admin/storage/datastore-groups*` routes.
   - Extend `system.backup` and `system/maintenance` backup service with multi-target `targetBlobStoreIds` (expanding `BlobGroup` IDs), optional write-fence consistency, `autoVerifyAfterBackup`, and `backup.verify-drill` schedule.
   - Ship optional `litestream` Compose profile (`deploy/compose/litestream.yml.example`) and PostgreSQL `WAL-G`/`pgBackRest` PITR guidance in `deploy/README.md` without bloating the single Go binary.
5. **Align Console `/storage` Surface**:
   - Support binding `BlobGroups` and `DatastoreGroups` in `BindingsPanel` and rendering them in `TopologyGraph`; add `targetHasData`/`overwriteTarget`, `datastore_standby_sync`, `sourceHashes`/`targetHashes`, `DeleteSourceAfter` on `blob_tier_rebalance`, store-card capacity bars, and honest `CONTROL_PLANE_RESTART_ROLES`.

## Alternatives considered

- **App-layer heterogeneous active-active dual-write**: Rejected due to lack of cross-engine atomicity, split-brain risk, latency amplification to the slowest remote DB, and sequence/conflict divergence.
- **Embedding Litestream v0.5 directly in the main Go binary**: Deferred to keep the single-binary dependency graph lean (avoiding transitive cloud SDKs); an optional Compose sidecar profile provides pure-Go SQLite WAL-to-S3 PITR alongside built-in multi-target encrypted backups.

## Consequences

- Zero breaking contract changes (`surfacecheck`: 0 breaking, 5 additive changes recorded; 572 HTTP routes).
- PostgreSQL numeric, boolean, text, timestamp, and compound indexes align directly with query predicates and `ORDER BY`, eliminating `Seq Scan` regressions and restoring `MaxConns = 25` + `cache_describe`.
- Dirty-target migrations (`data-sqlite → gates-data-pg`) fail fast with `409 storageadmin.target_not_empty` or cleanly truncate and rebuild in batched RTTs with zero unique-constraint collisions.
- All 6 catalog profiles pass `extcatalog check` and all 5 binaries build cleanly.

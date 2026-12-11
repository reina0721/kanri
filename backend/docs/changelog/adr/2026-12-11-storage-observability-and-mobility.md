# ADR: Storage Observability, Multi-Pool Blob Coordination, and Unified Data Mobility

Status: implemented

## Problem

Single-store hot-switching in `system/storage` left four operational gaps across heterogeneous deployments:

1. **Missing Object Location Ledger**: `storage_blobs` did not record which physical object store held a given SHA-256 object. Switching `roles.blob` caused reads of historical objects to return `404` and allowed upload deduplication to match metadata without verifying physical presence on the destination pool. `domains.profiles` also wrote avatars outside `storage.descriptors@1` `KindBlob` declarations.
2. **Coupled Health and Lifecycle**: `StoreHealth.State` conflated engine reachability with operational role (`idle`, `active`, `replica`, `syncing`, `migrating`, `draining`), hiding whether an unused standby pool was healthy.
3. **No Per-Node Telemetry or Orphan Accounting**: Administrators lacked physical disk/soft-budget utilization, atomic live I/O throughput, 5-layer blob composition (CAS, staging, avatars, previews, orphans, incomplete multiparts), and datastore/cache/broker engine stats.
4. **Manual Data Movement and Restart Boundaries**: Moving blobs or datastores between heterogeneous stores required offline scripts; `KindPubSub` binding changes required process restarts; cross-store consistent backup and restore verification had no coordinated service.

## Decision

1. **Object Location Ledger and Zero-RTT Token Hints**:
   - `domains/storage/blobs` maintains `blob_placements`, `store_inventory_snapshots`, and `blob_mobility_leases`.
   - Upload preflight and resurrection verify physical existence on the active destination pool.
   - Preview and download HMAC tokens embed an optional `"s"` (`storeId`) claim via `api.HintedGrants` while preserving existing structural `api.StreamGrantInput` and `api.StreamClaims` aliases. Normal stream reads resolve the physical pool directly with zero extra datastore round trips.
   - `domains.profiles` declares `storage.KindBlob` in `Descriptor().Needs`.
2. **Decoupled Health and Lifecycle plus Lock-Free `blobGroups`**:
   - `TopologySnapshot` reports `Health` (`ready`, `degraded`, `error`) separately from `Lifecycle` (`idle`, `active`, `replica`, `syncing`, `migrating`, `draining`).
   - Optional `blobGroups` entries in `topology.json` coordinate `single_active`, `active_standby` (asynchronous replication by default, opt-in synchronous dual-write, optional read failover), and `read_fallback` (zero-downtime migration) behind an `atomic.Pointer` fast path in `blobHandle`. Single-pool bindings incur zero extra allocation or locking.
3. **Driver Capability Extensions and Per-Node Telemetry**:
   - Optional driver interfaces (`objectstore.Copier`, `BatchDeleter`, `VolumeStatser`, `MultipartLister`; `datastore.EngineStatser`, `SnapshotCopier`; `cache.StatsProvider`; `realtime.StatsProvider`) are unwrapped safely through `observedBlobStore` and `observedStore` proxies without leaking vendor SDK types.
   - `observedBlobStore` tracks in-process atomic ingress/egress bytes, read/write/delete ops, error counts, EWMA latency, and circuit state. Background scheduled job `blobs.inventory-scan` computes 5-layer composition snapshots offline without blocking request paths.
4. **Unified Data Mobility Engine and Zero-Restart Ephemeral Switching**:
   - `domains/site/storageadmin` hosts a checkpointed, rate-limited (`golang.org/x/time/rate`) background mobility engine (`storage_mobility_jobs`) with adaptive source RTT backoff covering `blob_delta_clone`, `blob_online_migrate`, `blob_replica_sync`, `blob_bitrot_scrub` (with automatic heal from healthy replicas), `blob_tier_rebalance`, `datastore_snapshot_clone` (vendor-neutral AST or `SnapshotCopier` fast path, `TxPartners` guard, optional PII redaction, chunked canonical SHA-256 verification), `datastore_online_migrate`, `cache_switch` (dual-read drain grace), and `pubsub_switch` (dual-publish SHA-256 deduplicated bridge).
   - `KindPubSub` switches live without process restart via `defaultBrokerFacade.BeginBridge`.
   - Cluster peers mirror topology snapshots into `system_topology_snapshots` in the `config` datastore and hot-reload on `storage:topology-changed` broadcasts.
5. **Coordinated Consistent Backup and Dynamic Policy Control**:
   - `system/maintenance` provides `maintenance.backup@1`, snapshotting `config`, `data`, `audit`, and `jobs` datastores (native `SnapshotCopier` or gzipped NDJSON) plus an optional blob manifest with SHA-256 integrity verification and retention pruning.
   - Operational budgets and thresholds are editable from Admin Console via `runtimeconfig` namespaces `storage.telemetry`, `storage.mobility`, and `system.backup` bridged passively through `system.storage.policy` (`storage.settings-provider@1`).

## Alternatives considered

- **Application-Layer Continuous Database Mirroring**: Rejected because maintaining live active-active database replication across SQLite, PostgreSQL, and MongoDB duplicates engine-native WAL/replica-set replication and degrades write latency. Database HA remains engine-native; the mobility engine handles bounded snapshot clones and online cutover migrations.
- **Default Synchronous Multi-Pool Object Dual-Write**: Rejected because synchronous cross-region writes inflate tail upload latency by the slowest replica. `active_standby` defaults to asynchronous replication with explicit opt-in `syncWrite` for strict RPO=0 groups.
- **Request-Path Bucket Scanning for Capacity Charts**: Rejected because listing object stores during HTTP requests risks timeouts and rate limits. Inventory composition runs asynchronously on `QueueHeavy` and persists snapshots.

## Consequences

- **Benefits**: Zero-downtime blob and datastore mobility with checksum verification and rollback; zero-restart cache and pub/sub switching; full per-node telemetry and orphan cleanup in `/storage`; Console-configurable rate limits, thresholds, and backup retention; strict preservation of four-quadrant boundaries.
- **Maintenance Costs**: New object storage, datastore, cache, or pub/sub drivers should implement the optional telemetry and copy extension interfaces to enable native fast paths and full metrics.
- **Enforcing Guards**: `extensions/system/storage` mobility/handle tests, `extensions/domains/storage/blobs` placement and lease-aware GC tests, `extensions/domains/site/storageadmin` mobility and bit-rot heal tests, `extensions/system/maintenance` backup/verify tests, `tests/arch` boundary guards, and `tools/surfacecheck`.

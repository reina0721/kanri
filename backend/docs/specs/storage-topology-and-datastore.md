# Kanri Multi-Store Topology and Datastore Specification

## 1. Topology Manifest (`<dataDir>/topology.json`)

The process bootstrap topology lives in `<dataDir>/topology.json` (Schema `version: 2`, permissions `0600`), resolved via `KANRI_DATA_DIR` (default `./.data`). Writes create a temporary sibling file, call `Sync`, and atomically `Rename` onto `topology.json`.

```json
{
  "version": 2,
  "configuredAt": "2026-12-08T00:00:00Z",
  "localKeys": [],
  "stores": {
    "sqlite-config": { "kind": "datastore", "driver": "sqlite", "label": "Control Plane Config (SQLite)", "config": { "path": ".data/config.db", "busyTimeoutMs": 5000 } },
    "sqlite-data":   { "kind": "datastore", "driver": "sqlite", "label": "Business Data (SQLite)",        "config": { "path": ".data/data.db",   "busyTimeoutMs": 5000 } },
    "sqlite-audit":  { "kind": "datastore", "driver": "sqlite", "label": "Audit Facts (SQLite)",          "config": { "path": ".data/audit.db",  "busyTimeoutMs": 5000 } },
    "mem-cache":     { "kind": "cache",     "driver": "memory", "label": "In-Process Cache",              "config": {} },
    "local-blobs":   { "kind": "blob",      "driver": "local",  "label": "Local Object Storage",          "config": { "root": ".data/blobs" } },
    "mem-pubsub":    { "kind": "pubsub",    "driver": "memory", "label": "In-Process Event Bus",          "config": {} }
  },
  "roles": {
    "config": "sqlite-config",
    "data": "sqlite-data",
    "audit": "sqlite-audit",
    "jobs": "sqlite-data",
    "cache": "mem-cache",
    "blob": "local-blobs",
    "pubsub": "mem-pubsub"
  },
  "bindings": {},
  "signingSecret": "<hex-secret>"
}
```

- **Default Isolation**: Control-plane configuration (`config.db`), business state (`data.db`), and append-only audit facts (`audit.db`) start in three separate embedded SQLite files with WAL mode enabled. Each file-backed SQLite store splits a single-connection serialized writer pool (`_txlock=immediate`, `MaxOpenConns=1`) from a concurrent read-only pool (`query_only=ON`, `MaxOpenConns=clamp(2*CPU, 4, 32)`) so concurrent reads never block behind active writes.
- **Store Identifier Rules**: Named store IDs (`stores.<id>`) must be 1–48 ASCII characters matching `^[a-z0-9][a-z0-9_-]{0,47}$`.
- **Referential Validation**: `TopologyDocument.Validate` rejects unknown store IDs or mismatched `StoreKind` values across all required roles and domain bindings before persistence or activation.

## 2. Store Kinds, Roles, and Resolution Precedence

| `StoreKind` | Roles Using Kind | Runtime Router Capability |
| --- | --- | --- |
| `datastore` | `config`, `data`, `audit`, `jobs` (falls back to `data` when omitted) | `datastore.router@1` |
| `cache` | `cache` | `cache.router@1`, `cache.remote@1`, `admission.store@1` |
| `blob` | `blob` | `objectstore.router@1`, `storage.objects@1`, `storage.local-tokens@1` |
| `pubsub` | `pubsub` | `realtime.router@1`, `realtime.broker@1` |

For any `(ownerID, defaultRole, kind)` tuple, `TopologyDocument.ResolveStoreID` resolves the physical `StoreID` in two steps:

1. If `bindings[ownerID]` defines a non-empty store ID for `kind`, that override wins (`overridden = true`).
2. Otherwise, the owner inherits the global role mapping (`overridden = false`): `roles[defaultRole]` for `datastore` (defaulting to `data` if `defaultRole` is empty), and `roles[kind]` for `cache`, `blob`, or `pubsub`.

```mermaid
flowchart LR
    Owner["Domain / System Owner\n(ownerID, defaultRole, kind)"] --> Override{"bindings[ownerID][kind]\nconfigured?"}
    Override -- "Yes" --> Bound["Physical StoreID\n(overridden = true)"]
    Override -- "No" --> Role{"kind == datastore?"}
    Role -- "Yes" --> RoleDS["roles[defaultRole]\n(jobs falls back to data)"]
    Role -- "No" --> RoleOther["roles[kind]"]
    RoleDS --> Inherited["Physical StoreID\n(overridden = false)"]
    RoleOther --> Inherited
```

## 3. Storage Driver Catalog (`storage.drivers@1`)

Driver integration leaves contribute `storage.DriverFactory` implementations to SPI slot `storage.drivers@1` under vendor-neutral `SlotID` identifiers hosted by `system.storage.drivers` (`storage.driver-catalog@1`).

| `StoreKind` | `Driver` | Neutral `SlotID` | Required Config Fields | Secret Fields (Redacted) |
| --- | --- | --- | --- | --- |
| `datastore` | `sqlite` | `datastore:embedded` | `path` | — |
| `datastore` | `postgres` | `datastore:sql` | `dsn` | `password`, `tlsKeyBase64` |
| `datastore` | `mongodb` | `datastore:doc` | `uri`, `database` | `password`, `tlsKeyBase64` |
| `cache` | `memory` | `cache:memory` | — | — |
| `cache` | `redis` | `cache:remote` | `addr` | `password` |
| `blob` | `local` | `blob:local` | `root` | — |
| `blob` | `s3` | `blob:s3` | `bucket`, `accessKeyId`, `secretAccessKey` | `secretAccessKey` |
| `pubsub` | `memory` | `pubsub:memory` | — | — |
| `pubsub` | `redis` | `pubsub:remote` | `addr` | `password` |
| `pubsub` | `nats` | `pubsub:stream` | `addr` | — |

- **Secret Redaction and Preservation**: API snapshots omit every key listed in `DriverMeta.SecretFields` and report presence in `hasSecrets`. When probing or updating an existing `storeId` with the same `(kind, driver)`, empty secret fields inherit the currently persisted credential instead of clearing it.
- **S3 Upload Transport Policy & Same-Origin Relay**: `storage.quotas.uploadTransportMode` (default `proxy`, hot-reloadable to `auto` or `direct`) and optional per-store S3 `uploadMode` (`inherit`, `proxy`, `auto`, `direct`) govern how clients upload bytes to remote object stores. In `proxy` mode (and as `fallbackGrant` in `auto` mode), `domains/storage/blobs` mints HMAC-signed `relay1.` tokens routed through same-origin `PUT /api/v1/storage/direct/{token}` using `objectstore.Store.PutObject` and optional `objectstore.PartUploader.UploadPart`, eliminating mandatory S3 bucket CORS configuration while preserving pinned session `storeId` continuity across live pool switches. When `publicBaseUrl` is configured on an S3 store, direct presigned URLs sign against `publicBaseUrl` while server-to-S3 calls stay on internal `endpoint`.
- **Large-File Streaming, Atomic Promotion & Typed Storage Errors**: `storage.quotas.uploadTimeoutSeconds` (default `600`, range `30–3600`, hot-reloadable) dynamically extends `http.ResponseController` deadlines across upload, relay, and streaming `complete` routes while `s3driver` unwraps/clones `observedTransport` to enforce `ResponseHeaderTimeout` (hot-reloadable via `storage.quotas.s3ResponseHeaderTimeoutSeconds`, default `180s`) instead of a whole-body `http.Client.Timeout` and ties `GetObject` concurrency gate release to `Body.Close()`. Local unencrypted drivers implement `objectstore.Mover` (preserved through `observedBlobStore`) for O(1) atomic staging-to-CAS rename and populate `ObjectInfo.SHA256` to avoid redundant full-disk re-reads; single-shot relay uploads hash inline so S3 completions avoid re-downloading the object. Upstream policy rejections (`ErrEntityTooLarge`, `ErrEntityTooSmall`, `ErrMultipartInvalid`), quota/disk exhaustion (`ErrStorageFull`), authorization failures (`ErrAccessDenied`), throttling (`ErrThrottled`), and timeouts (`ErrTimeout`) surface as structured `objectstore.StorageError` values with 4xx policy rejections excluded from circuit-breaker trips.
- **Object Store At-Rest Encryption**: S3 stores accept optional `sseMode` (`none`, `sse-s3`, `sse-kms`) and `sseKmsKeyId` to enforce server-side encryption on uploads and multipart commits. Local blob stores accept `encryptAtRest` to seal objects in 64 KiB AES-256-GCM chunks using the configured envelope keyring while preserving O(1) arbitrary byte-range reads.
- **Active-Kind Filtering**: During `Registry.Init` and `Registry.ApplyBindings`, store kinds with neither a compiled driver nor a requesting descriptor in the active catalog profile (such as `datamaintain` or `realtimegateway`) are skipped rather than failing startup.

## 4. Domain Storage Descriptors (`storage.descriptors@1`)

Every persistence-owning extension contributes one `storage.DomainDescriptor` to SPI slot `storage.descriptors@1` hosted by `system.storage.registry`:

- `OwnerID`, `Group`, `DefaultRole`, `Needs`, `Collections`, `TxPartners`, `Order`
- `Prepare(ctx, ds)` — idempotently ensures collections/tables, indexes, and bootstrap seed data on the target datastore before live traffic is routed to it; `EnsureTablesOnly(ctx, ds)` and `EnsureIndexesOnly(ctx, ds)` separate table creation from secondary index creation for bulk datastore mobility.
- `Inspect(ctx, ds)` — reports index conformance (`[]datastore.SchemaReport`) for `cmd/data-maintenance`.
- `FlushCaches()` — optional hook complementing `datastore.Handle.OnSwitch` to clear domain-local L1 caches after a live binding change.

`WithSchemas(specs, seed)` declares the schema and seed steps for a descriptor. On startup and live rebinding, the registry groups these declarations by resolved store ID. Batch-capable stores prepare their schemas concurrently across physical stores. Domain seeds run in descriptor order after the schema batches succeed and before the registry publishes the target handles.

PostgreSQL batches table and index DDL in dependency order within a transaction (hash-suffixing identifiers over 51 bytes, stripping `\u0000` inside JSON string literals, and guarding typed numeric/boolean expression indexes with `jsonb_typeof`). It records each declaration's fingerprint and PostgreSQL object ID in `_kanri_schema_objects`. On restart it checks the catalog, index validity and TTL metadata together. Matching objects require no DDL. Existing indexes without matching metadata are compared against the declared definition before adoption or repair. Roles, permissions and ACL presets are checked by their logical keys, so restart preserves administrator edits and inserts missing defaults.

Each physical PostgreSQL store owns a connection pool. Its default pgx query mode, `exec`, sends parameters with the statement in one database round trip. A deployment can select a different mode with the DSN option `default_query_exec_mode`, for example `default_query_exec_mode=cache_statement` to cache prepared statements on each connection.

| `OwnerID` | Profile Scope | `DefaultRole` | `Needs` | `Order` | Owned Collections | `TxPartners` |
| --- | --- | --- | --- | --- | --- | --- |
| `system.jobs` | `serverfull`, `asyncworker` | `jobs` | `datastore` | `5` | `background-jobs`, `background-job-schedules` | — |
| `system.auditstore` | `serverfull` | `audit` | `datastore` | `8` | `audit-facts`, `audit-chain-heads`, `audit-chain-checkpoints` | — |
| `system.maintenance` | `serverfull`, `datamaintain` | `config` | `datastore` | `9` | `maintenance-checkpoints`, `maintenance-reports`, `maintenance-backups` | — |
| `platform.domainevents` | `serverfull`, `asyncworker` | `jobs` | `datastore` | `9` | `domain_outbox_events` | — |
| `domains.rbac` | `serverfull`, `asyncworker` | `data` | `datastore` | `10` | `rbac-api-lists`, `rbac-roles`, `rbac_role_assignments`, `rbac_team_role_bindings` | — |
| `domains.accounts` | `serverfull` | `data` | `datastore` | `20` | `user-auths`, `user_sessions`, `sequence-values`, `registration-policies`, `entrance-quiz-bank`, `entrance-quiz-passes`, `factor-reset-receipts`, `user_daily_activity`, `security_daily_metrics` | `domains.profiles`, `domains.invitations`, `domains.verification` |
| `domains.profiles` | `serverfull` | `data` | `datastore`, `blob` | `21` | `user-infos`, `user-settings` | `domains.accounts` |
| `domains.invitations` | `serverfull` | `data` | `datastore` | `22` | `user-invitation-codes` | `domains.accounts` |
| `domains.pats` | `serverfull` | `data` | `datastore` | `23` | `personal-access-tokens` | — |
| `domains.verification` | `serverfull` | `data` | `datastore` | `30` | `general-email-verification-codes`, `general-2fa-email-verification-codes`, `user-totp-authenticators`, `magic-login-tokens`, `verification-delivery-statements` | `domains.accounts` |
| `domains.retention` | `serverfull`, `asyncworker` | `data` | `datastore` | `36` | `retention_legal_holds`, `retention_worm_policies`, `retention_pinned_blobs` | — |
| `domains.teams` | `serverfull` | `data` | `datastore` | `40` | `org_teams`, `org_team_members`, `org_team_state`, `org_reporting_lines` | — |
| `domains.blobs` | `serverfull`, `asyncworker` | `data` | `datastore`, `blob` | `42` | `storage_blobs`, `storage_upload_sessions`, `blob_placements`, `store_inventory_snapshots`, `blob_mobility_leases` | — |
| `domains.acl` | `serverfull`, `asyncworker` | `data` | `datastore` | `44` | `acl_rules`, `acl_node_policies`, `acl_presets`, `acl_epochs` | `domains.spaces` |
| `domains.dlp` | `serverfull` | `data` | `datastore` | `45` | `dlp_stepup_grants`, `dlp_stepup_challenges` | — |
| `domains.spaces` | `serverfull`, `asyncworker` | `data` | `datastore` | `46` | `kb_spaces`, `kb_nodes`, `kb_node_versions`, `kb_space_revisions`, `kb_shares`, `kb_share_views`, `kb_bookmarks`, `kb_node_links`, `kb_doc_templates`, `kb_space_blueprints`, `kb_space_property_schemas`, `storage_capacity_snapshots`, `kb_daily_node_metrics` | `domains.acl` |
| `domains.approvals` | `serverfull`, `asyncworker` | `data` | `datastore` | `47` | `kb_approval_requests` | — |
| `domains.preview` | `serverfull`, `asyncworker` | `data` | `datastore` | `48` | `preview_artifacts` | — |
| `domains.sync` | `serverfull` | `data` | `datastore` | `48` | `sync_clients`, `sync_plans`, `sync_batches`, `sync_offline_sessions` | — |
| `domains.search` | `serverfull`, `asyncworker` | `data` | `datastore` | `49` | `search_index_state` | — |
| `domains.locks` | `serverfull`, `asyncworker` | `data` | `datastore` | `50` | `kb_node_locks` | — |
| `domains.collab` | `serverfull`, `asyncworker` | `data` | `datastore` | `51` | `collab_docs`, `collab_updates`, `collab_blob_refs` | — |
| `domains.auditquery` | `serverfull`, `asyncworker` | `data` | `datastore` | `52` | `audit_siem_sinks`, `audit_siem_cursors`, `audit_siem_dlq` | — |
| `domains.notifications` | `serverfull`, `asyncworker` | `data` | `datastore` | `52` | `user_notifications`, `user_notification_prefs`, `user_push_devices` | — |
| `domains.comments` | `serverfull` | `data` | `datastore` | `53` | `kb_comments` | — |
| `domains.webhooks` | `serverfull`, `asyncworker` | `data` | `datastore` | `54` | `webhook_subscriptions`, `webhook_deliveries` | — |
| `domains.storageadmin` | `serverfull`, `asyncworker` | `config` | `datastore` | `155` | `storage_mobility_jobs` | — |
| `domains.systemupdate` | `serverfull` | `config` | `datastore` | `160` | `system-update-config`, `system-update-operations` | — |
| `domains.runtimeconfig` | `serverfull`, `asyncworker` | `config` | `datastore` | `165` | `runtime-settings`, `runtime-setting-revisions`, `feature-flags`, `feature-flag-revisions` | — |

## 5. Datastore Query, Codec, and Error Contract (`contracts/infra/datastore`)

Domain and system packages interact exclusively with `contracts/infra/datastore`; vendor database SDKs remain isolated under `extensions/integrations/*/internal/`.

- **Closed Filter AST**: `Filter` accepts 18 operators (`all`, `eq`, `ne`, `gt`, `gte`, `lt`, `lte`, `in`, `nin`, `exists`, `type`, `contains_fold`, `prefix_fold`, `array_contains`, `array_contains_any`, `and`, `or`, `not`). `ValidateFieldPath` restricts dot-separated segments to `[A-Za-z0-9_-]` to prevent query injection across SQL and document backends.
- **Atomic Updates and Locks**: `Update` provides `set`, `unset`, `inc`, `set_on_insert`, `add_to_set`, and `pull`. `Collection.LockForUpdate` acquires an exclusive write lock inside an active transaction. PostgreSQL executes pure primitive updates, replacements, and `FindOneAndUpdate` calls in a single SQL round trip (`UPDATE ... RETURNING doc`).
- **Batching, Pushdown Aggregation, and Projection**: Optional store capabilities `ReadBatcher` (`ExecuteReadBatch`, backed by `pgx.Batch` on PostgreSQL), `GroupCounter` (`GroupCount`, backed by SQL `GROUP BY` and MongoDB `$group`), and `BatchInserter` (`InsertBatch`, backed by PostgreSQL `unnest` and MongoDB `InsertMany`) reduce multi-query hot paths to constant round trips, with portable fallbacks on stores that omit them. `FindOptions.Projection` and `FindOneOptions.Projection` push field subsets down to SQLite, PostgreSQL (`jsonb_build_object`), and MongoDB (`SetProjection`).
- **Schema and Indexes**: `IndexSpec` expresses ascending/descending keys, optional `IndexKey.KeyType` (`ValueNumber` / `ValueBool` typed expression indexes on PostgreSQL), `Unique`, `PartialFilter`, `TTL` (`ExpireAfter`), and `Multikey` indexes uniformly across SQLite expression/partial indexes, PostgreSQL JSONB expression/GIN indexes, and MongoDB native indexes. Identity and space governance maintain dedicated multikey and composite indexes (`idx_user_auths_roles`, `idx_user_auths_lifecycle_deleted_at`, `idx_spaces_owner`) so default `/api/v1/admin/users` listings exclude soft-deleted rows in O(deleted) via `ExcludedDeletedAccountIDs` instead of O(N) `IN(...)` scans, and Recycle Bin sorting/expiry sweeps execute via index scans.
- **RTT Observability and Remote Topology Co-Location**: `system.storage.registry` wraps opened datastores with `observedStore`, recording per-request DB round trips and duration for HTTP `Server-Timing` headers and maintaining per-store EWMA RTT telemetry. `DriverFactory.Probe` performs lightweight connection verification without invoking `Open` or spawning background pools/sweepers. Deployments using external PostgreSQL or MongoDB should co-locate Kanri in the same region/VPC as the database (`< 5ms` RTT); Admin Console surfaces a high-RTT warning whenever probe or health latency exceeds `30ms`.
- **Audit Delivery Mode (`AUDIT_DELIVERY_MODE`)**: Controls how non-transactional audit events write to the `audit` datastore (`auto`, `sync_first`, or `journal_first`). Under `auto` (default), embedded `sqlite` and in-transaction (`InTx`) audit writes commit synchronously, while non-transactional writes targeting remote network datastores (`postgres`, `mongodb`) persist fsynced locally to the `bbolt` WAL journal (`journal_first`) and flush asynchronously in batched `InsertBatch` calls (draining cleanly during `Quiesce`).
- **Struct Codec**:
  - Persistence struct tags use `ds:"..."` with `json:"..."` fallback (`-` excludes fields; `omitempty`/`omitzero` omit zero values). Dedicated `ds:"..."` tags decouple persistence field names from HTTP wire DTO tags.
  - Timestamps serialize in fixed-width 30-character UTC format `2006-01-02T15:04:05.000000000Z` (`CanonicalTimeFormat`) so lexicographical comparison in SQLite `TEXT` and PostgreSQL `JSONB` matches chronological order.
  - Integers decode without `float64` precision loss; decode type mismatches return `*json.UnmarshalTypeError`.
- **Canonical Errors**: Drivers translate engine-native errors into `ErrDuplicateKey`, `ErrNotFound`, `ErrUnavailable`, `ErrCommitUnconfirmed`, `ErrTxRequired`, `ErrCrossStoreTx`, and `ErrInvalidQuery`.
- **Conformance Suite**: Every datastore driver must pass `contracts/infra/datastore/conformance.RunSuite`. PostgreSQL and MongoDB live suites activate via `KANRI_TEST_POSTGRES_DSN` and `KANRI_TEST_MONGO_URI`.

## 6. Consistency Modes (`standalone`, `native_acid`, `split_saga`)

`Registry.computeConsistency` classifies each datastore owner from its `TxPartners`:

| `ConsistencyMode` | Condition | Execution Behavior |
| --- | --- | --- |
| `standalone` | Owner declares no `TxPartners` | Single-store local `WithinTx` |
| `native_acid` | Every declared `TxPartner` resolves to the identical physical `StoreID` | `Router.WithinCoLocatedTx` executes all partner mutations inside one engine ACID transaction |
| `split_saga` | One or more `TxPartners` resolve to a different physical `StoreID` | `WithinCoLocatedTx` returns `ErrCrossStoreTx`; cross-domain flows (`accounts` ↔ `profiles`/`invitations`/`verification`, `spaces` ↔ `acl`) execute ordered per-store commits with explicit compensating rollback on failure |

## 7. `localKeys` and Environment Locking

`storage.IsKeyLocked(localKeys, key)` evaluates glob rules (`*`, `?`) and `!` negation exclusions in sequence, with the last matching rule winning:

- Lock key namespaces: `stores.<storeId>`, `roles.<role>`, `bindings.<ownerId>`.
- Process environment controls:
  - `KANRI_DATA_DIR`: Overrides the base directory holding `topology.json`, default SQLite files, and default `blobs/`.
  - `KANRI_TOPOLOGY_LOCKED=true`: Appends `*` to effective `localKeys`, locking all store, role, and binding mutations from the API and Admin Console.
  - `KANRI_TOPOLOGY_LOCAL_KEYS`: Comma-separated list of glob patterns appended to `localKeys` (for example `roles.config,stores.sqlite-config`).
  - `KANRI_STORE_*`: Reported in `TopologySnapshot.envOverrides` for operational visibility.
- Locked entries reject mutations with HTTP `403 Forbidden` (`storageadmin.key_locked`) and surface `locked: true` in snapshots and binding previews.

## 8. Live Hot-Switch Protocol and Restart Boundary

### Dry-Run Preview (`POST /api/v1/admin/storage/bindings/preview`)

`TopologyManager.PreviewBindings` evaluates candidate `(roles, bindings)` without mutating state:
1. Validates referential integrity (`TopologyDocument.Validate`).
2. Checks `localKeys` on every modified role and domain binding.
3. Probes every newly targeted physical store (`DriverFactory.Probe`).
4. Reads target `CollectionStats` for changed datastore owners (`targetCollections`, `targetHasData`).
5. Computes `consistencyBefore`, `consistencyAfter`, and `splitPartners`.
6. Sets `requiresRestart: true` whenever `roles.config` or any owner with `DefaultRole == config` changes. `roles.cache` switches live with dual-read drain grace (`cacheHandle`) and `roles.pubsub` switches live via SHA-256 deduplicated dual-publish bridging (`defaultBrokerFacade.BeginBridge`).

### Atomic Apply (`PUT /api/v1/admin/storage/bindings`)

`TopologyManager.ApplyBindings` re-runs `PreviewBindings` and aborts if `allowed == false`.

- **Restart-Required Path (`requiresRestart == true`)**: Atomically persists `topology.json`, updates the in-memory document snapshot, and returns `applied: true, hotSwapped: false, requiresRestart: true`. Active handles remain unchanged until process restart.
- **Zero-Restart Hot-Switch Path (`requiresRestart == false`)**:
  1. Opens any newly referenced physical stores for active profile kinds (closing newly opened stores on error).
  2. Executes `desc.Prepare(ctx, targetStore)` for every switched datastore owner before routing traffic.
  3. Atomically persists `topology.json` and mirrors the versioned topology snapshot into `system_topology_snapshots` in the `config` datastore.
  4. Atomically swaps each affected owner's `dsHandle` / `blobHandle` / `cacheHandle` / `pubsub` bridge pointer and invokes all registered `OnSwitch` callbacks to flush domain-local L1 caches.
  5. Closes stores that are no longer referenced by any role, `blobGroup`, or domain binding and marks their lifecycle `idle`.
  6. Publishes a `storage.topology.switched` notice on pub/sub channel `storage:topology-changed`; peer replicas reload the mirrored snapshot automatically without restart.
- **Managed Data Mobility**: Binding switches remain instant and non-blocking; moving or cloning existing datasets uses the checkpointed, rate-limited Data Mobility Engine (`/api/v1/admin/storage/mobility/*`), which excludes `storage_mobility_jobs`, creates target tables before copy and indexes after copy, checkpoints real JSON keyset cursors for resumable transfers, captures concurrent source mutations via `DatastoreCaptureCoordinator` (`BeginDatastoreCapture` + `AcquireWriteFence` on cutover), and replicates `avatars/` and `previews/` alongside CAS `blobs/`.

## 9. Storage Administration, Telemetry, BlobGroups, and Mobility HTTP APIs

All `/api/v1/admin/storage/*` responses set `Cache-Control: no-store`.

| Method & Path | Auth & Permission | Audit Action | Purpose |
| --- | --- | --- | --- |
| `GET /api/v1/admin/storage/topology` | Session or Bearer (`admin.storage.read`) | — | Redacted topology snapshot, decoupled store health and lifecycle, `blobGroups`, domain consistency modes, and locks |
| `GET /api/v1/admin/storage/drivers` | Session or Bearer (`admin.storage.read`) | — | Compiled driver catalog and dynamic form field schemas |
| `POST /api/v1/admin/storage/stores/probe` | `RequireBearerOnly` (`admin.storage.write`) | — | Live connectivity probe with optional existing-store secret inheritance |
| `POST /api/v1/admin/storage/stores` | `RequireBearerOnly` (`admin.storage.write`) | `storage.store.upsert` | Probe and register a new named physical store |
| `PUT /api/v1/admin/storage/stores/{storeId}` | `RequireBearerOnly` (`admin.storage.write`) | `storage.store.upsert` | Probe, update, and re-open an active store while preserving omitted secrets |
| `DELETE /api/v1/admin/storage/stores/{storeId}` | `RequireBearerOnly` (`admin.storage.write`) | `storage.store.delete` | Delete an unreferenced, unlocked store (`409` if referenced) |
| `GET /api/v1/admin/storage/stores/{storeId}/telemetry` | Session or Bearer (`admin.storage.read`) | — | Per-node capacity, physical volume/soft budget, atomic live I/O counters, 5-layer blob composition, and DB/cache/broker engine stats |
| `POST /api/v1/admin/storage/stores/{storeId}/inventory-scan` | `RequireBearerOnly` (`admin.storage.write`) | `storage.inventory.scan` | Queue (`QueueHeavy`) or synchronously run (`?sync=true`) 5-layer bucket composition inventory scan |
| `POST /api/v1/admin/storage/stores/{storeId}/orphans/cleanup` | `RequireBearerOnly` (`admin.storage.write`) | `storage.orphans.cleanup` | Reclaim lease-safe orphan objects and incomplete multipart uploads past `storage.telemetry.orphanGraceHours` |
| `GET /api/v1/admin/storage/blob-groups` | Session or Bearer (`admin.storage.read`) | — | List configured multi-pool `blobGroups` (`single_active`, `active_standby`, `read_fallback`) |
| `PUT/DELETE /api/v1/admin/storage/blob-groups/{groupId}` | `RequireBearerOnly` (`admin.storage.write`) | `storage.blob_group.upsert` / `delete` | Configure or remove a multi-pool object storage coordination group |
| `POST /api/v1/admin/storage/mobility/preview` | `RequireBearerOnly` (`admin.storage.write`) | — | Dry-run impact preview including `TxPartners` warnings and estimated volume |
| `GET/POST /api/v1/admin/storage/mobility/jobs` | Read: Session/Bearer; Create: `RequireBearerOnly` | `storage.mobility.create` | List or launch checkpointed, rate-limited blob, datastore, cache, or pub/sub mobility jobs |
| `GET /api/v1/admin/storage/mobility/jobs/{jobId}` | Session or Bearer (`admin.storage.read`) | — | Inspect job progress, verification hashes, healed/corrupt keys, and phase |
| `POST /api/v1/admin/storage/mobility/jobs/{jobId}/{pause,resume,cancel,cutover,rollback}` | `RequireBearerOnly` (`admin.storage.write`) | `storage.mobility.*` | Control active mobility jobs, confirm cutover, or roll back bindings |
| `POST /api/v1/admin/storage/bindings/preview` | `RequireBearerOnly` (`admin.storage.write`) | — | Dry-run impact analysis before committing role or domain binding changes |
| `PUT /api/v1/admin/storage/bindings` | `RequireBearerOnly` (`admin.storage.write`) | `storage.bindings.apply` | Prepare target schemas, persist `topology.json`, and hot-switch or stage restart |

- **Error Codes (`storageadmin.*`)**: `storageadmin.unavailable` (`503`), `storageadmin.invalid_store_id` (`422`), `storageadmin.unknown_driver` (`422`), `storageadmin.store_not_found` (`404`), `storageadmin.store_in_use` (`409`), `storageadmin.store_leased` (`409`), `storageadmin.key_locked` (`403`), `storageadmin.probe_failed` (`422`), `storageadmin.binding_blocked` (`422`), `storageadmin.invalid_job` (`422`), `storageadmin.job_not_found` (`404`), `storageadmin.invalid_transition` (`409`), `storageadmin.concurrency_limit` (`429`), `storageadmin.apply_failed` (`500`).
- **Setup Mode & Legacy Adapter**: During initial Setup Mode, `GET /api/v1/system/setup/drivers` and `POST /api/v1/system/setup/probe-store` expose heterogeneous driver schemas and probing directly via `storage.driver-catalog@1`. Legacy endpoints (`/api/v1/system/setup/test-*`, `/api/v1/admin/system/infrastructure*`) map through `setup.LegacyConfigAdapter` onto `TopologyFileStore` and `DriverCatalog`.

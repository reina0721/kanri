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

- **Default Isolation**: Control-plane configuration (`config.db`), business state (`data.db`), and append-only audit facts (`audit.db`) start in three separate embedded SQLite files with WAL mode enabled.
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
- **Active-Kind Filtering**: During `Registry.Init` and `Registry.ApplyBindings`, store kinds with neither a compiled driver nor a requesting descriptor in the active catalog profile (such as `datamaintain` or `realtimegateway`) are skipped rather than failing startup.

## 4. Domain Storage Descriptors (`storage.descriptors@1`)

Every persistence-owning extension contributes one `storage.DomainDescriptor` to SPI slot `storage.descriptors@1` hosted by `system.storage.registry`:

- `OwnerID`, `Group`, `DefaultRole`, `Needs`, `Collections`, `TxPartners`, `Order`
- `Prepare(ctx, ds)` — idempotently ensures collections/tables, indexes, and bootstrap seed data on the target datastore before live traffic is routed to it.
- `Inspect(ctx, ds)` — reports index conformance (`[]datastore.SchemaReport`) for `cmd/data-maintenance`.
- `FlushCaches()` — optional hook complementing `datastore.Handle.OnSwitch` to clear domain-local L1 caches after a live binding change.

`WithSchemas(specs, seed)` declares the schema and seed steps for a descriptor. On startup and live rebinding, the registry groups these declarations by resolved store ID. Batch-capable stores prepare their schemas concurrently across physical stores. Domain seeds run in descriptor order after the schema batches succeed and before the registry publishes the target handles.

PostgreSQL batches table and index DDL in dependency order within a transaction. It records each declaration's fingerprint and PostgreSQL object ID in `_kanri_schema_objects`. On restart it checks the catalog, index validity and TTL metadata together. Matching objects require no DDL. Existing indexes without matching metadata are compared against the declared definition before adoption or repair. Roles, permissions and ACL presets are checked by their logical keys, so restart preserves administrator edits and inserts missing defaults.

Each physical PostgreSQL store owns a connection pool. Its default pgx query mode, `exec`, sends parameters with the statement in one database round trip. A deployment can select a different mode with the DSN option `default_query_exec_mode`, for example `default_query_exec_mode=cache_statement` to cache prepared statements on each connection.

| `OwnerID` | Profile Scope | `DefaultRole` | `Needs` | `Order` | Owned Collections | `TxPartners` |
| --- | --- | --- | --- | --- | --- | --- |
| `system.jobs` | `serverfull`, `asyncworker` | `jobs` | `datastore` | `5` | `background-jobs`, `background-job-schedules` | — |
| `system.auditstore` | `serverfull` | `audit` | `datastore` | `8` | `audit-facts` | — |
| `system.maintenance` | `datamaintain` | `config` | `datastore` | `9` | `maintenance-checkpoints` | — |
| `domains.rbac` | `serverfull` | `data` | `datastore` | `10` | `rbac-api-lists`, `rbac-roles`, `rbac_role_assignments` | — |
| `domains.accounts` | `serverfull` | `data` | `datastore` | `20` | `user-auths`, `user_sessions`, `sequence-values`, `registration-policies`, `entrance-quiz-bank`, `entrance-quiz-passes`, `factor-reset-receipts` | `domains.profiles`, `domains.invitations`, `domains.verification` |
| `domains.profiles` | `serverfull` | `data` | `datastore` | `21` | `user-infos`, `user-settings` | `domains.accounts` |
| `domains.invitations` | `serverfull` | `data` | `datastore` | `22` | `user-invitation-codes` | `domains.accounts` |
| `domains.pats` | `serverfull` | `data` | `datastore` | `23` | `personal-access-tokens` | — |
| `domains.verification` | `serverfull` | `data` | `datastore` | `30` | `general-email-verification-codes`, `general-2fa-email-verification-codes`, `user-totp-authenticators`, `magic-login-tokens`, `verification-delivery-statements` | `domains.accounts` |
| `domains.teams` | `serverfull` | `data` | `datastore` | `40` | `org_teams`, `org_team_members`, `org_team_state` | — |
| `domains.blobs` | `serverfull`, `asyncworker` | `data` | `datastore`, `blob` | `42` | `storage_blobs`, `storage_upload_sessions` | — |
| `domains.acl` | `serverfull` | `data` | `datastore` | `44` | `acl_rules`, `acl_node_policies`, `acl_presets`, `acl_epochs` | `domains.spaces` |
| `domains.dlp` | `serverfull` | `data` | `datastore` | `45` | `dlp_stepup_grants`, `dlp_stepup_challenges` | — |
| `domains.spaces` | `serverfull`, `asyncworker` | `data` | `datastore` | `46` | `kb_spaces`, `kb_nodes`, `kb_node_versions`, `kb_space_revisions`, `kb_shares`, `kb_bookmarks` | `domains.acl` |
| `domains.approvals` | `serverfull`, `asyncworker` | `data` | `datastore` | `47` | `kb_approval_requests` | — |
| `domains.preview` | `serverfull`, `asyncworker` | `data` | `datastore` | `48` | `preview_artifacts` | — |
| `domains.sync` | `serverfull` | `data` | `datastore` | `48` | `sync_clients`, `sync_plans`, `sync_batches`, `sync_offline_sessions` | — |
| `domains.search` | `serverfull`, `asyncworker` | `data` | `datastore` | `49` | `search_index_state` | — |
| `domains.locks` | `serverfull` | `data` | `datastore` | `50` | `kb_node_locks`, `kb_collab_docs`, `kb_collab_updates` | — |
| `domains.notifications` | `serverfull`, `asyncworker` | `data` | `datastore` | `52` | `user_notifications`, `user_notification_prefs`, `user_push_devices` | — |
| `domains.comments` | `serverfull` | `data` | `datastore` | `53` | `kb_comments` | — |
| `domains.webhooks` | `serverfull`, `asyncworker` | `data` | `datastore` | `54` | `webhook_subscriptions`, `webhook_deliveries` | — |
| `domains.systemupdate` | `serverfull` | `config` | `datastore` | `160` | `system-update-config`, `system-update-operations` | — |
| `domains.runtimeconfig` | `serverfull`, `asyncworker` | `config` | `datastore` | `165` | `runtime-settings`, `runtime-setting-revisions`, `feature-flags`, `feature-flag-revisions` | — |

## 5. Datastore Query, Codec, and Error Contract (`contracts/infra/datastore`)

Domain and system packages interact exclusively with `contracts/infra/datastore`; vendor database SDKs remain isolated under `extensions/integrations/*/internal/`.

- **Closed Filter AST**: `Filter` accepts 18 operators (`all`, `eq`, `ne`, `gt`, `gte`, `lt`, `lte`, `in`, `nin`, `exists`, `type`, `contains_fold`, `prefix_fold`, `array_contains`, `array_contains_any`, `and`, `or`, `not`). `ValidateFieldPath` restricts dot-separated segments to `[A-Za-z0-9_-]` to prevent query injection across SQL and document backends.
- **Atomic Updates and Locks**: `Update` provides `set`, `unset`, `inc`, `set_on_insert`, `add_to_set`, and `pull`. `Collection.LockForUpdate` acquires an exclusive write lock inside an active transaction. PostgreSQL executes pure primitive updates, replacements, and `FindOneAndUpdate` calls in a single SQL round trip (`UPDATE ... RETURNING doc`).
- **Batching, Pushdown Aggregation, and Projection**: Optional store capabilities `ReadBatcher` (`ExecuteReadBatch`, backed by `pgx.Batch` on PostgreSQL), `GroupCounter` (`GroupCount`, backed by SQL `GROUP BY` and MongoDB `$group`), and `BatchInserter` (`InsertBatch`, backed by PostgreSQL `unnest` and MongoDB `InsertMany`) reduce multi-query hot paths to constant round trips, with portable fallbacks on stores that omit them. `FindOptions.Projection` and `FindOneOptions.Projection` push field subsets down to SQLite, PostgreSQL (`jsonb_build_object`), and MongoDB (`SetProjection`).
- **Schema and Indexes**: `IndexSpec` expresses ascending/descending keys, optional `IndexKey.KeyType` (`ValueNumber` / `ValueBool` typed expression indexes on PostgreSQL), `Unique`, `PartialFilter`, `TTL` (`ExpireAfter`), and `Multikey` indexes uniformly across SQLite expression/partial indexes, PostgreSQL JSONB expression/GIN indexes, and MongoDB native indexes.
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
6. Sets `requiresRestart: true` whenever `roles.config`, `roles.pubsub`, any owner with `DefaultRole == config`, or any `pubsub` binding changes.

### Atomic Apply (`PUT /api/v1/admin/storage/bindings`)

`TopologyManager.ApplyBindings` re-runs `PreviewBindings` and aborts if `allowed == false`.

- **Restart-Required Path (`requiresRestart == true`)**: Atomically persists `topology.json`, updates the in-memory document snapshot, and returns `applied: true, hotSwapped: false, requiresRestart: true`. Active handles remain unchanged until process restart.
- **Zero-Restart Hot-Switch Path (`requiresRestart == false`)**:
  1. Opens any newly referenced physical stores for active profile kinds (closing newly opened stores on error).
  2. Executes `desc.Prepare(ctx, targetStore)` for every switched datastore owner before routing traffic.
  3. Atomically persists `topology.json`.
  4. Atomically swaps each affected owner's `dsHandle` pointer and invokes all registered `OnSwitch` callbacks to flush domain-local L1 caches.
  5. Closes stores that are no longer referenced by any role or domain binding and marks them `idle`.
  6. Publishes a best-effort `storage.topology.switched` notice on pub/sub channel `storage:topology-changed`.
- **Non-Migration Boundary**: Switching a store binding changes future reads and writes immediately; it never copies historical records from the previous store.

## 9. Storage Administration and Setup HTTP APIs

All `/api/v1/admin/storage/*` responses set `Cache-Control: no-store`.

| Method & Path | Auth & Permission | Audit Action | Purpose |
| --- | --- | --- | --- |
| `GET /api/v1/admin/storage/topology` | Session or Bearer (`admin.storage.read`) | — | Redacted topology snapshot, live store health, domain consistency modes, and locks |
| `GET /api/v1/admin/storage/drivers` | Session or Bearer (`admin.storage.read`) | — | Compiled driver catalog and dynamic form field schemas |
| `POST /api/v1/admin/storage/stores/probe` | `RequireBearerOnly` (`admin.storage.write`) | — | Live connectivity probe with optional existing-store secret inheritance |
| `POST /api/v1/admin/storage/stores` | `RequireBearerOnly` (`admin.storage.write`) | `storage.store.upsert` | Probe and register a new named physical store |
| `PUT /api/v1/admin/storage/stores/{storeId}` | `RequireBearerOnly` (`admin.storage.write`) | `storage.store.upsert` | Probe, update, and re-open an active store while preserving omitted secrets |
| `DELETE /api/v1/admin/storage/stores/{storeId}` | `RequireBearerOnly` (`admin.storage.write`) | `storage.store.delete` | Delete an unreferenced, unlocked store (`409` if referenced) |
| `POST /api/v1/admin/storage/bindings/preview` | `RequireBearerOnly` (`admin.storage.write`) | — | Dry-run impact analysis before committing role or domain binding changes |
| `PUT /api/v1/admin/storage/bindings` | `RequireBearerOnly` (`admin.storage.write`) | `storage.bindings.apply` | Prepare target schemas, persist `topology.json`, and hot-switch or stage restart |

- **Error Codes (`storageadmin.*`)**: `storageadmin.unavailable` (`503`), `storageadmin.invalid_store_id` (`422`), `storageadmin.unknown_driver` (`422`), `storageadmin.store_not_found` (`404`), `storageadmin.store_in_use` (`409`), `storageadmin.key_locked` (`403`), `storageadmin.probe_failed` (`422`), `storageadmin.binding_blocked` (`422`), `storageadmin.apply_failed` (`500`).
- **Setup Mode & Legacy Adapter**: During initial Setup Mode, `GET /api/v1/system/setup/drivers` and `POST /api/v1/system/setup/probe-store` expose heterogeneous driver schemas and probing directly via `storage.driver-catalog@1`. Legacy endpoints (`/api/v1/system/setup/test-*`, `/api/v1/admin/system/infrastructure*`) map through `setup.LegacyConfigAdapter` onto `TopologyFileStore` and `DriverCatalog`.

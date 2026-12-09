# Kanri Backend Architecture Overview

## 1. Four-Quadrant Extension Kernel

Kanri enforces a strict four-quadrant dependency architecture verified statically at compile and test time (`tests/arch/`):

```
domains (3)  >=  platform (2)  >=  integrations (1)  >=  system (0)
```

- **Zero Cross-Leaf Go Imports**: Domain leaves never import each other's Go packages (not even `api/`). Sibling leaves communicate exclusively through `extcatalog` manifest v2 named bindings (`requires`/`provides`/`accepts`/`contributes`) and Go structural interfaces with unnamed struct aliases.
- **Strictly Acyclic Unit DAG**: Tightly collaborating domains stay acyclic by isolating zero-domain-dep read seams (`domains.spaces.node-lookup`, `domains.spaces.metadata-reader`, `domains.locks.checker`) from mutation units (`domains.spaces.store`, `domains.locks.store`, `domains.approvals.store`, `domains.search.engine`).
- **Passive Configuration Inversion**: Lower-quadrant integrations (`integrations/maildelivery`, `integrations/docconverter`, `integrations/searchindex`, `integrations/pushdelivery`) receive console-editable runtime configuration from higher-quadrant domains through passive `accepts`/`contributes` settings-provider slots (`mail.settings-provider@1`, `docconverter.settings-provider@1`, `searchindex.settings-provider@1`, `push.settings-provider@1`) without violating quadrant order.
- **Provable Leaf Independence**: Physically deleting `extensions/domains/sync/desktop` or any optional HTTP domain leaf and regenerating the catalog cold-builds and boots `cmd/server` with zero residual markers (`TestSyncDesktopPhysicalRemoval`, `TestDomainExpressionPhysicalRemoval`).

## 2. Event Bus, Realtime Gateway, and Safe Outbound HTTP

- **Domain Event Bus (`platform/domainevents`)**: Provides `domainevents.dispatcher@1` and accepts `domainevents.listeners@1`. Mutation domains emit normalized events (`node.*`, `space.*`, `approval.*`, `comment.*`, `share.*`) consumed passively by search indexing, preview prewarming, and outbound webhook fanout.
- **Unified Realtime Gateway (`platform/realtimehub`, `domains/realtime/gateway`)**: Consolidates WebSocket/SSE connections onto `realtime.hub@1`, stores short-lived tickets in distributed cache when available, and enforces fail-closed channel authorization via `realtime.channel-authorizers@1` (e.g., `space:<spaceId>` authorized by `domains.spaces.channel-auth`).
- **SSRF-Protected Outbound Transport (`system/outboundhttp`)**: `outboundhttp.safe-client@1` enforces DNS/IP validation at dial time (`dialer.Control`) and exposes `DoWithPolicy(req, allowedCIDRs, allowHTTPForAllowed)` for webhooks, external preview converters, external search clusters, and mobile push gateways.

## 3. Heterogeneous Multi-Store Topology

Storage routing separates physical engines from domain logic via `<dataDir>/topology.json` (Schema v2), `system/storage`, and vendor-neutral contracts under `contracts/infra/`:

- **Physical Isolation by Default**: Zero-config startup provisions three pure-Go WAL-mode SQLite databases—`config.db` (control plane), `data.db` (business domains), and `audit.db` (audit facts)—alongside `local-blobs`, `mem-cache`, and `mem-pubsub`.
- **Pluggable Engine Matrix (`storage.drivers@1`)**: Ten compiled drivers span four `StoreKind` categories: `datastore` (SQLite, PostgreSQL, MongoDB), `cache` (Memory, Redis/Valkey), `blob` (Local `os.Root`, S3/R2/MinIO), and `pubsub` (Memory, Redis Pub/Sub, NATS Core). All vendor SDK imports remain isolated inside `extensions/integrations/*/internal/`.
- **Per-Role Defaults and Per-Domain Overrides (`storage.descriptors@1`)**: Twenty-five persistence descriptors declare `DefaultRole`, owned collections, schema preparation/inspection hooks, and `TxPartners`. Non-bootstrap owners support zero-restart live switching with automatic `OnSwitch` L1 cache invalidation.
- **Co-Located ACID and Split-Store Sagas**: Partner domains bound to the same physical store execute native ACID transactions via `WithinCoLocatedTx`; split stores fall back to ordered commits with explicit compensating rollback. Full rules are specified in [Multi-Store Topology and Datastore Specification](../specs/storage-topology-and-datastore.md).

## 4. Storage, Quotas, Versioning, Preview, and Search

- **Content-Addressable Blobs & Hard Quotas (`storage/blobs`, `library/spaces`)**: Every uploaded file is verified by SHA-256 (`blobs/<h[:2]>/<h[2:4]>/<h>`) and deduplicated globally. Space and global hard quotas (`storage.quotas`) plus department rollups (`org/teams`) account for logical, trash, history, and deduplicated physical bytes, reconciled periodically by `spaces.usage-reconcile`.
- **Stable Node IDs & Approvals (`library/spaces`, `library/approvals`)**: Every folder and file receives a permanent UUIDv7 `nodeId`, `parentId`, and `ancestorIds`. Directories with `approvalRequired` route edits through `kb_approval_requests` and publish approved drafts atomically via `spaces.version-writer@1`.
- **Server-Side Document Preview & Watermarking (`integrations/docconverter`, `preview/renderer`)**: Binary Office documents convert into cached PDF artifacts and PNG thumbnails (`preview_artifacts`), protected from GC via `blobs.uses@1`. Watermarked PDFs and per-page slices apply dynamic per-viewer watermarks on the fly during streaming.
- **ACL-Aware Full-Text Search (`integrations/searchindex`, `domains/search/engine`)**: Indexes node metadata and extracted text into embedded Bleve v2 (default, pure Go), Meilisearch, or OpenSearch. Every query hit undergoes live `acl.evaluator@1.EvaluateBatch` verification; nodes without `browse` are dropped and nodes without `preview` have snippets stripped.

## 5. ACL, DLP, Collaboration, Notifications, Webhooks, and Sync

- **ACL & DLP (`access/acl`, `access/dlp`)**: Twelve atomic capabilities with break-inheritance barriers, explicit-deny precedence, traverse-only ancestry, and combined epoch invalidation (`SpaceACLEpoch`). Per-node policies and `security.dlp` enforce download/sync IP allowlists/denylists and Step-up 2FA (TOTP with replay protection or email code) on sensitive downloads and ACL mutations.
- **Checkout Locks & Real-Time Collaboration (`library/locks`)**: Exclusive/advisory checkout locks guard concurrent writes via `locks.checker@1`. The WebSocket handler upgrades connections and transports Yjs binary frames. The `locks.store@2` room peer admits participants, replays persisted updates, distributes live frames across replicas, drains sessions through `realtime.drain@1`, and archives versions in `kb_node_versions`.
- **Comments, Mentions & Notifications (`collab/comments`, `collab/notifications`, `integrations/pushdelivery`)**: Threaded document/version comments resolve `@username` handles and gate every notification through `acl.evaluator@1` (`browse`) before dispatching in-app, realtime, email, and Web Push / mobile gateway notifications.
- **Event Webhooks (`integrations/webhooks`)**: The outbound adapter signs payloads with Standard Webhooks HMAC headers and `X-Kanri-Signature-256`, then sends them through `outboundhttp.safe-client@1`. The subscription store records delivery outcomes and applies the configured retry and automatic disablement policy.
- **Cross-Platform Desktop & Mobile Sync (`sync/desktop`)**: Supports Windows, macOS, Linux, and mobile client metadata, Unicode NFC normalization, configurable ignore globs (`sync.clients`), selective subtree manifest pull (`?rootNodeId=` / `?prefix=`), move-aware atomic batch rollback, DLP sync IP enforcement, encrypted mobile offline cache leases, and remote wipe signaling.
- **Cluster Telemetry, Background Jobs & Unified Maintenance (`site/cluster`, `site/jobsadmin`, `system/maintenance`, `site/maintenanceadmin`)**: Multi-process instances publish periodic heartbeats to `cluster_nodes` and expose per-probe readiness latency via `probes.inspector@1`. Background schedules read intervals dynamically via `IntervalProvider`, record structured JSON execution results, and support on-demand triggers. Both `cmd/data-maintenance` CLI and Console share `system/maintenance` to execute Inspect, Plan, Sudo-gated Apply, Verify, and Retention workflows while persisting unified diagnostic reports to `maintenance-reports`.

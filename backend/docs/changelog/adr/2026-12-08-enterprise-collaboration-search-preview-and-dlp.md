# ADR: Enterprise Document Preview, Full-Text Search, Collaboration, DLP, and Console-Driven Runtime Configuration

Status: implemented

## Problem

Supporting large-organization knowledge workflows on top of Kanri's four-quadrant microkernel requires ten tightly interacting capabilities—server-side Office/PDF preview with dynamic watermarking, ACL-aware full-text search, checkout locks and real-time CRDT editing, threaded comments with `@mention` notifications, directory publish approvals, signed outbound webhooks, storage quotas with department rollups, IP/Step-up 2FA DLP controls, cross-platform/mobile sync extensions, and console-editable site configuration—while preserving four non-negotiable architectural invariants:

1. **Zero Cross-Leaf Go Imports and Acyclic Unit Graph**: Adding preview, search, approvals, locks, comments, notifications, DLP, and webhooks must not introduce unit cycles or direct imports between domain leaves.
2. **Quadrant Order Preservation**: Lower-quadrant integrations (`maildelivery`, `docconverter`, `searchindex`, `pushdelivery`) must support hot-reloaded configuration edited in the Admin Console (`domains/site/runtimeconfig`) without importing or requiring higher-quadrant domains.
3. **Pure-Go, Permissive-License Single Binary**: Every new production library must compile with `CGO_ENABLED=0` across `linux/amd64`, `linux/arm64`, and `windows/amd64` and carry an allowlisted permissive SPDX license.
4. **Zero Authorization Leakage**: Full-text search hits, `@mention` notifications, collaborative rooms, offline mobile caches, and preview/download streams must enforce live ACL, DLP IP, and Step-up 2FA checks.

## Decision

1. **Zero-Cycle Read/Write Seams and Platform Event Bus**:
   - Introduced `platform/domainevents` (`domainevents.dispatcher@1` / `domainevents.listeners@1`) so mutation leaves emit normalized domain events without knowing about search indexing, preview prewarming, or webhook fanout.
   - Split read-only metadata (`domains.spaces.metadata-reader`) and lock write-checks (`domains.locks.checker`) into zero-domain-dep units, and exposed `spaces.version-writer@1` for trusted internal publishing from `library/approvals` and `library/locks`.
   - Unified `domains/realtime/gateway` onto `platform/realtimehub` with distributed ticket caching and fail-closed `realtime.channel-authorizers@1`.
2. **Passive Settings-Provider Inversion Across Integrations**:
   - Added passive `accepts`/`contributes` settings-provider slots (`mail.settings-provider@1`, `docconverter.settings-provider@1`, `searchindex.settings-provider@1`, `push.settings-provider@1`) so domain bridges push console-managed `runtimecfg` overlays down into integration leaves without upward dependencies.
   - Exposed `runtimecfg` schemas for every new capability (`site.branding`, `mail.delivery`, `storage.quotas`, `security.login`, `security.dlp`, `realtime.gateway`, `library.approvals`, `library.collab`, `preview.renderer`, `search.engine`, `collab.comments`, `notifications`, `push.delivery`, `integrations.webhooks`, `sync.clients`).
3. **Pure-Go Permissive Open-Source Integrations**:
   - Document preview and watermarking (`integrations/docconverter` + `domains/preview/renderer`): uses `pdfcpu`, `excelize`, `dslipak/pdf`, `go-pdf/fpdf`, and `imaging`, with optional SSRF-guarded external conversion fallback. Binary Office documents and watermarked PDFs convert/watermark server-side while Markdown and plain-text files continue streaming natively for inline viewers.
   - Full-text search (`integrations/searchindex` + `domains/search/engine`): uses embedded `bleve/v2` (CJK analyzer) by default with runtime switching to `meilisearch-go` or `opensearch-go/v4`. Every search response runs live `acl.evaluator@1.EvaluateBatch` filtering and strips snippets whenever `preview` is absent.
   - Collaboration, notifications, and webhooks (`library/locks`, `collab/comments`, `collab/notifications`, `integrations/pushdelivery`, `integrations/webhooks`): uses `coder/websocket` for Yjs sync-protocol v1 binary rooms, `webpush-go` + mobile push gateway for push delivery, and `standard-webhooks` HMAC signing over `outboundhttp.safe-client@1.DoWithPolicy`.
4. **End-to-End DLP, Storage Quotas, and Cross-Platform Sync**:
   - Added `domains/access/dlp`, extended `acl_node_policies` (`requireStepUp2FA`, `approvalRequired`, `allowedCidrs`), added CIDR-bound download stream tokens in `storage/blobs`, and added TOTP replay tracking (`LastUsedStep`) in `identity/verification`.
   - Added hard space/global quotas and department capacity rollups across `storage/blobs`, `library/spaces`, and `org/teams`.
   - Extended `sync/desktop` with cross-platform client metadata, Unicode NFC normalization, configurable ignore patterns, selective subtree pull, DLP sync IP enforcement, mobile offline cache leases with live `aclEpoch` heartbeat revocation, and admin remote wipe while preserving full physical removability.

## Alternatives considered

- **Requiring External LibreOffice/Gotenberg and External Search Daemons at Startup**: Rejected because Kanri guarantees zero-dependency single-binary deployment; pure-Go defaults (Bleve v2 + built-in Office/PDF rendering/watermarking) work out of the box while allowing operators to switch to external converters, Meilisearch, or OpenSearch from the Console.
- **Storing Pre-Computed ACL Lists Inside the Search Index**: Rejected because ACL rule changes, break-inheritance toggles, and department moves can alter access for thousands of documents atomically. Live `acl.evaluator@1.EvaluateBatch` filtering guarantees zero stale authorization leaks.
- **Letting Integration Leaves Depend Directly on `runtimecfg.reader@1` Owned by Domains**: Rejected because it would invert quadrant ordering (`integrations -> domains`) and fail `tests/arch` boundary guards. Passive `settings-provider` slots keep the DAG clean.

## Consequences

- **Benefits**: All ten enterprise collaboration, search, preview, DLP, quota, webhook, and cross-platform sync workflows run in a single `CGO_ENABLED=0` binary with dynamic Console configuration, zero breaking surface changes, 100% permissive licenses across all linked modules, and complete 5-locale + OpenAPI 3.1 parity.
- **Maintenance Costs**: Embedded Bleve indexes are node-local; multi-replica deployments should configure Meilisearch or OpenSearch via `search.engine`. New domain leaves add 8 storage descriptors and 135 additive surface entries tracked in `docs/specs/surface-lock.json`.
- **Enforcing Guards**: `extcatalog check` across all 6 profiles, `tests/arch` (`TestDecentralizedLeafLocalesParityAndBidirectionalUsage`, `TestModernAPILeafLocalesAndOpenAPICoverage`, `TestFinalProductBuildClosures`, `TestSyncDesktopPhysicalRemoval`, `TestDomainExpressionPhysicalRemoval`), `tools/surfacecheck`, and `tests/compat` (`TestKanriEndToEndEmbeddedStandalone`).

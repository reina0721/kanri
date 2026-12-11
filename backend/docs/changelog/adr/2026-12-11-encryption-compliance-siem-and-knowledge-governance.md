# ADR: At-Rest Encryption, All-Media Compliance, Audit Hash Chaining, and Knowledge Governance

Status: implemented

## Problem

Production enterprise deployments faced five security, compliance, and workflow gaps across storage, audit, approvals, and workspace collaboration:

1. **Unencrypted Sensitive State and Single-Cloud Secret Loading**: Object storage lacked S3 SSE-S3/SSE-KMS and local chunked encryption; runtime configuration, webhook secrets, and integration credentials stored plaintext values without key rotation; external secret loading supported only AWS Secrets Manager.
2. **Incomplete Watermarking and Missing Retention Controls**: Server-side dynamic watermarking covered PDF preview only and fell back unwatermarked on non-share preview failures; no Legal Hold or WORM retention guard existed to block destructive mutations or pin objects against garbage collection.
3. **Unchained Audit Facts and Polling-Only Export**: Audit records lacked tamper-evident cryptographic chaining and real-time SIEM delivery (Syslog, CEF, Webhook, S3 archive) with dead-letter recovery.
4. **Single-Step Approvals and Missing Knowledge Graph Primitives**: Approval workflows lacked multi-stage serial review chains, reviewer delegation, and SLA timeout escalation; spaces lacked atomic batch operations, permission-aware streaming ZIP archives, bidirectional link tracking, document templates, space blueprints, and structured lifecycle metadata.
5. **Static Admin Counters Without Security Posture or Org Session Governance**: Dashboard counters omitted time-series storage growth, DAU/MAU activity, MFA coverage, login failure/lockout trends, and organization-wide active session governance.

## Decision

1. **Envelope Keyring, Multi-Cloud Secret Readers, and Object Store Encryption**:
   - `contracts/infra/secrets` defines `EnvelopeCipher` (`enc:v1:` AES-256-GCM with plaintext backward compatibility) and `EnvelopeRotator` (`secrets.envelope-rotators@1`). `system/config` hosts the active keyring from environment or external secret providers; `domains/site/secrets` exposes status and coordinated cross-domain key rotation (`POST /api/v1/admin/secrets/rotate-envelopes`).
   - `integrations/secretreader` adds pure-Go HashiCorp Vault (KV v1/v2), Azure Key Vault, GCP Secret Manager, and Kubernetes Secrets drivers alongside AWS Secrets Manager using permissive SPDX dependencies (`CGO_ENABLED=0`).
   - `integrations/objectstorage` adds S3 SSE-S3/SSE-KMS options (`sseMode`, `sseKmsKeyId`) and local 64 KiB chunked AES-256-GCM encryption (`encryptAtRest`) preserving O(1) arbitrary byte-range reads.
2. **All-Media Watermarking and Independent Retention Governance**:
   - `integrations/docconverter` adds pure-Go tiled diagonal CJK watermarking for PNG, JPEG, WebP, and PDF (`golang.org/x/image/font/opentype` and `imaging`), failing closed with `ErrCJKFontUnavailable` whenever mandatory watermarking cannot render. `domains/storage/blobs` enforces fail-closed watermarking on preview and `watermarkOnDownload` streams and exposes `OpenBlob` for zero-buffering streaming ZIP reads.
   - `domains/access/retention` introduces Legal Holds and two-mode (`governance` and irreversible `compliance`) WORM policies exposed via `retention.guard@1`, blocking protected edits/moves/deletes/trash purges and independently pinning protected blobs in `retention_pinned_blobs` through `blobs.uses@1`.
3. **Tamper-Evident Audit Hash Chain and SIEM Forwarder**:
   - `system/auditstore` chains audit facts sequentially per stream (`audit-chain-heads`) with non-TTL checkpoint anchors (`audit-chain-checkpoints`) so expired fact retention never breaks verification of retained records.
   - `domains/site/auditquery` exposes chain verification (`POST /api/v1/admin/audit-logs/verify`) and a scheduled SIEM forwarder (`audit.siem`) supporting Syslog RFC 5424 (`RackSec/srslog`, `go-syslog`), CEF, SSRF-safe HMAC Webhook (isolated under `internal/http/outbound`), and Gzip NDJSON S3 archive sinks with cursor tracking and retryable dead-letter queues.
4. **Knowledge Governance and Multi-Stage Approvals**:
   - `domains/library/spaces` adds `library.spaces` dynamic configuration, atomic multi-node batch move/copy/delete/tags/trash operations sharing a single space revision, permission- and DLP-aware streaming ZIP archives, `kb_node_links` bidirectional link graphs with rename/move preservation, space and global document templates, space blueprints, schema-driven structured metadata and review reminders (`spaces.review-reminders`), and search metadata facets (`ownerAccountId`, `lifecycleStatus`, `reviewDueBefore`, custom properties).
   - `domains/library/approvals` extends `kb_approval_requests` backward-compatibly with `stages[]`, `currentStageIndex`, per-stage quorum and SLA hours, reviewer delegation (`POST .../delegate`), personal and admin summary views, and scheduled timeout escalation (`approvals.escalation-sweep`) resolving managers from `domains/access/acl` and `domains/org/teams`.
5. **Low-RTT Organization Analytics and Global Session Governance**:
   - `domains/identity/accounts` records `user_daily_activity` via 30-second coalesced background flushes (zero hot-path DB RTTs) and tracks `security_daily_metrics`, MFA coverage (`accounts.security-summary@1`), and Bearer-only organization session listing/revocation protecting the caller's active session.
   - `domains/library/spaces` captures daily capacity snapshots (`spaces.capacity-snapshot`) and top space/document metrics; `domains/site/cluster` aggregates live security and share KPIs into `GET /api/v1/admin/dashboard/summary`.

## Alternatives considered

- **CGO Image/PDF Rendering Libraries (`libvips`, `freetype`)**: Rejected because Kanri mandates `CGO_ENABLED=0` static builds and permissive SPDX licenses (excluding FTL/GPL and MPL-2.0). Pure-Go `golang.org/x/image/font/opentype`, `imaging`, and `pdfcpu` satisfy both constraints.
- **Synchronous Request-Path Activity Upserts and Audit Tail Locks**: Rejected because writing daily activity rows on every authenticated API call adds a database round trip to every request. Coalesced in-memory deduplication flushed every 30 seconds preserves request latency while capturing accurate DAU/MAU counts.
- **In-Memory Full-Archive ZIP Assembly**: Rejected because buffering large folder downloads risks OOM under concurrent requests. Streaming entries directly through `archive/zip` and `blobs.OpenBlob` bounds memory to constant copy buffers.

## Consequences

- **Benefits**: Full-stack encryption, multi-cloud secret loading, fail-closed all-media watermarking, Legal Hold/WORM retention, tamper-evident audit chains with SIEM streaming, multi-stage approvals, knowledge graphs/templates/blueprints/metadata, and organization security posture analytics are dynamically configurable from Admin Console (`runtimeconfig`) and covered by both Web and Console UIs in all 5 locales.
- **Maintenance Costs**: New secret-bearing domains should register an `EnvelopeRotator` on `secrets.envelope-rotators@1`; destructive workspace mutations must consult `retention.guard@1`; any new Go dependency must remain `CGO_ENABLED=0` and within `tools/localrelease/licenses.go`.
- **Enforcing Guards**: Unit and negative-control suites in `system/config`, `integrations/secretreader`, `integrations/objectstorage`, `integrations/docconverter`, `domains/access/retention`, `domains/library/spaces`, `domains/library/approvals`, `system/auditstore`, `domains/site/auditquery`, and `domains/identity/accounts`; `tests/arch` static boundary and RTT guards; `tools/surfacecheck`; `web` Vitest and `console` headless Chromium browser tests.

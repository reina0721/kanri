# ADR: Cross-Space Governance, Dependency Probes, Async KB Import, Multi-Channel Push/IM, Optional OCR, and Sensitivity Compliance

Status: implemented

## Problem

Expanding Kanri across backend governance, the management console, and the web collaboration client exposed six architectural gaps:

1. **Cross-Space Governance and Compliance Blind Spots**: Administrators lacked cross-space share auditing and bulk revocation, approval supervision queues with reminder/delegation intervention, active checkout lock inspection and force-unlock, global webhook secret rotation and redelivery, DLP IP denylists and live IP testing, cross-space protected directory inventories, organization sensitivity labels, and aggregated periodic compliance review exports.
2. **Unverified External Integrations and Missing OCR Extension Point**: Operators switching to Meilisearch/OpenSearch, Gotenberg, or OCR engines had no SSRF-safe connectivity probes or visual watermark sample rendering; scanned PDFs and images yielded empty full-text index bodies without an optional pure-Go OCR seam.
3. **Silent Push Failures and Worker Realtime Drop**: Asynchronous push jobs swallowed datastore and non-2xx HTTP errors (preventing retries and dead-lettering), `async-worker` lacked a broker-only realtime publisher, notifications lacked 5-locale branded email templates, deep links, quiet hours/digests, native FCM/APNs, and enterprise IM adapters.
4. **No External Knowledge Base Migration Pipeline**: Teams migrating from Markdown ZIP archives, Confluence Space Exports, or Notion Exports had no asynchronous CAS-backed importer preserving folder hierarchy, rewriting embedded attachments to `kanri-node://`, and repairing internal links.
5. **Collaborative Editing First-Join Race and Feature Flag Role Gap**: Concurrent clients joining an uninitialized Yjs collaboration room could duplicate initial document text; HTTP feature flag evaluation never populated user roles for `allowRoles` and lacked `denyRoles`.
6. **Frontend Pagination Truncation and Unconnected Collaboration Views**: Console selectors hardcoded `pageSize: 100` limits and lacked secondary confirmations on several high-risk actions; Web lacked UI bindings for comments, checkout locks, Yjs collaboration, notifications/Web Push, multi-language CodeMirror, virtualized CSV/code previews, PDF text/search/outline, ZIP inspection, and space/personal self-service.

## Decision

1. **Passive Slot Inversion for Compliance Reporting and OCR**:
   - `contracts/infra/compliance` introduces `compliance.report-contributors@1` accepted by `domains/access/retention` (`GET /api/v1/admin/compliance/posture`, Bearer-only `POST /api/v1/admin/compliance/reports/export` with `X-Export-SHA256`), collecting cross-domain snapshots from `accounts`, `dlp`, `acl`, and `spaces` with zero cross-leaf imports or DAG cycles.
   - `contracts/infra/docpreview` introduces `docconverter.ocr-provider@1` and `docconverter.ocr-settings-provider@1` (`preview.ocr`, default `disabled`). Built-in `http` and `tesseract_cli` drivers run under `CGO_ENABLED=0`; scanned PDFs fall back to `pdfcpu` page image extraction (or direct PDF upload when supported), cache OCR text by `sourceSha256` on `preview_artifacts`, and emit `preview.ocr_completed` to `domains/search/engine`.
2. **Sensitivity Labels and DLP Policy Enforcement**:
   - `domains/access/dlp` adds IP denylists (strict deny precedence over allowlists and `trustedInternalCidrs`), live IP testing, cross-space protected node inventory (consuming `acl.policy-evaluator@1` and `spaces.metadata-reader@1`), and `dlp_sensitivity_labels` exposed via `dlp.sensitivity@1`. `domains/library/spaces` binds optional space/node label IDs and enforces automatic watermarking, public/all share prohibitions, download Step-Up 2FA, and download restrictions.
3. **SSRF-Safe Probes with Credential Isolation**:
   - `searchindex.Prober` and `docpreview.ExternalProber` / `OCRCapability` route all candidate probes through `outboundhttp.safe-client@1`, recognize healthy empty search indices, and refuse to inherit saved credentials whenever the candidate driver or endpoint differs from the active configuration.
4. **Reliable Push Retries, Broker-Only Worker Publishing, Native FCM/APNs, and Enterprise IM**:
   - `integrations/pushdelivery` classifies 429/5xx as `push.ErrRetryable`, adds native APNs HTTP/2 (`github.com/sideshow/apns2`, MIT) and FCM HTTP v1 (RS256 service-account JWT via `github.com/golang-jwt/jwt/v5`, avoiding `context.WithValue`), and implements SSRF-safe rich card adapters for Feishu, DingTalk, WeCom, Slack, and Microsoft Teams.
   - `domains/collab/notifications` tracks per-device delivery in `jobs.JobContext.Checkpoint` to deduplicate retries, adds 5-locale `html/template` + `text/template` emails with deep links, quiet hours/digests, VAPID generation (`webpush-go`), and encrypted IM channels. `platform/realtimehub` exposes `platform.realtimehub.publisher` for `async-worker` without coupling to inbound WebSocket drain hooks.
5. **Async External KB Import and Yjs Atomic Seeding**:
   - `domains/library/spaces` adds `internal/importer` (`github.com/JohannesKaufmann/html-to-markdown/v2`, MIT) running on `jobs.QueueHeavy` (`spaces.kb-import`) in both `serverfull` and `asyncworker` profiles with Zip-Slip and size/file/depth guards.
   - `domains/library/locks` atomically seeds `seq=1` Yjs V1 state from existing document text via `reearth/ygo` on first room join (guarded by a unique `(spaceId, nodeId, seq)` index) and emits a `{"type":"synced"}` control frame after history replay.
6. **Three-End Contract Synchronization and Dynamic Configuration**:
   - All 435 OpenAPI 3.1 routes and extended `GET /api/v1/site/config` parameters regenerate TypeScript definitions for `console/` and `web/`, driving feature flags (`allowRoles`/`denyRoles` resolved via `rbac.user-roles@1`), preview polling/truncation limits, remote-searchable paginated comboboxes, secondary confirmations, and Yjs/CodeMirror/virtualized viewer UIs.

## Alternatives considered

- **Full Firebase Admin SDK (`firebase.google.com/go/v4`) for FCM**: Rejected because it pulls heavyweight cloud gRPC/API dependency trees and requires `context.WithValue(oauth2.HTTPClient)` to inject SSRF-safe transports. Direct RS256 JWT token exchange using existing `golang-jwt/jwt/v5` keeps the binary lean, permissive-licensed, and compliant with zero-`context.WithValue` guards.
- **CGO `gosseract` / `libtesseract` for OCR**: Rejected because Kanri mandates `CGO_ENABLED=0` static binaries and zero-dependency single-binary cold starts.
- **Client-Side Initial Text Seeding in Yjs**: Rejected because two browsers opening an uninitialized document concurrently double-insert the full text in CRDT merge. Server-side atomic seeding on unique `(spaceId, nodeId, seq=1)` guarantees exactly-once initialization.

## Consequences

- **Benefits**: End-to-end governance, probes, KB imports, branded multi-channel notifications/IM, optional OCR, sensitivity enforcement, and full Web/Console collaboration views operate without hardcoded thresholds, cross-leaf imports, or breaking contract changes.
- **Maintenance Costs**: New compliance-relevant domains should register a `compliance.SectionContributor` on `compliance.report-contributors@1`; future OCR drivers can attach passively to `docconverter.ocr-provider@1` without editing `integrations/docconverter`.
- **Enforcing Guards**: `backend` `vet`, `arch-static`, `surface-check`, `doccheck`, and per-domain negative-control tests; `console` `api:check`, `lint`, `i18next-cli`, Playwright headless browser tests, and `build`; `web` `api:check`, `site-config:check`, `lint`, `localesParity`, Vitest unit tests, and `build`.

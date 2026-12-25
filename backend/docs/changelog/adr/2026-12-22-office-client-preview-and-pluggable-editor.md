# ADR: Client-First High-Fidelity Office Preview and Pluggable Online Editor

Status: implemented
Superseded-by: [2026-12-24-feishu-native-preview-and-cloud-docs.md](2026-12-24-feishu-native-preview-and-cloud-docs.md)
Partially supersedes: [2026-12-12-office-suite-readonly-preview-architecture.md](2026-12-12-office-suite-readonly-preview-architecture.md)

## Problem

Kanri's Office document subsystem previously defaulted to server-side PDF conversion (requiring Gotenberg/LibreOffice in default Docker Compose deployments), lacked browser-native high-fidelity renderers for spreadsheets and presentations, relied on HTML DOM approximation for `.docx`, exhibited a `tiered` watermark gating mismatch between backend and web for `rawStreamUrl`, and excluded external online Office editing.

On resource-constrained 1C1G hosts, running LibreOffice or Gotenberg processes causes memory exhaustion and OOM kills during document previews. At the same time, teams requiring collaborative or direct online Office editing need a vendor-isolated integration that preserves Kanri's ACL, DLP, retention, checkout lock, and immutable version history semantics while degrading cleanly to browser-side read-only preview whenever the external editor is unconfigured, offline, or circuit-broken.

## Decision

1. **Client-First High-Fidelity Read-Only Preview (`contracts/infra/docpreview`, `domains/preview/renderer`, `integrations/docconverter`, `domains/library/spaces`, `domains/storage/blobs`, `web/`)**:
   - `docpreview` adds `StrategyClientOnly = "client_only"`, `ErrorCodeClientOnly = "client_only"`, and `SupportsClientNativeFormat`. `preview.renderer` adds hot-reloaded `officeClientPrefer` alongside `conversionStrategy: "client_only"`, skipping upload prewarm when browser rendering is active and projecting `officeClientPrefer` and `officeServerRenderEnabled` through `GET /api/v1/site/config`.
   - `domains/library/spaces` aligns `rawStreamUrl` gating across both workspace and shared link sessions with `officeClientViewerMode`, `watermarkDeliveryMode` (`tiered` vs `server_always`), `ForceWatermark`, and `ForceRaster`. `domains/storage/blobs` bypasses server Office PDF conversion for raw shared Office streams when `RequireConversion` is false.
   - `web/` adopts `@silurus/ooxml@0.91.2` (Rust/WASM + Canvas 2D, MIT) with lazy-loaded companion modules `@silurus/ooxml-legacy-office` and `@silurus/ooxml-opendocument` behind dedicated `WordCanvasViewer`, `ExcelCanvasViewer`, and `SlideCanvasViewer` adapters. All client viewers enforce local-font-first CJK fallback with zero mandatory external font network requests, bounded streaming fetches (`fetchBoundedArrayBuffer`), explicit `destroy()` disposal on unmount, password prompts for encrypted archives, and fallback to `DocxNativeViewer` (post-sanitized via `sanitizeRenderedOfficeDom`) or optional server PDF rendering.

2. **Pluggable External Online Editor (`contracts/infra/doceditor`, `integrations/onlyoffice`, `domains/library/officeedit`, `domains/library/locks`, `domains/site/runtimeconfig`, `web/`, `console/`)**:
   - `contracts/infra/doceditor` defines vendor-neutral `Provider` (`doceditor.provider@1`), `SettingsProvider` (`doceditor.settings-provider@1`), `RuntimeSettings`, `HealthSnapshot`, `ProbeResult`, `SessionRequest`/`SessionDescriptor`, `CallbackHTTPRequest`/`CallbackEvent`, and structured `FallbackReason` constants.
   - `integrations/onlyoffice` isolates OnlyOffice Document Server protocol bindings, HS256 JWT signing and verification, `/healthcheck` probing with singleflight short-TTL caching and `sony/gobreaker/v2` circuit breaking, callback status `1/2/3/4/6/7` mapping, and SSRF-safe bounded document downloads via `outboundhttp.safe-client@1`.
   - `domains/library/officeedit` registers the hot-reloaded `office.editor` runtime config namespace and `office_edit_sessions` collection (persisting SHA-256 hashes of high-entropy callback tokens), orchestrates ACL, DLP, approval, retention, and checkout lock checks (`locks.checker@1` and additive `locks.coordinator@1`), commits saved revisions through `spaces.version-writer@1` with configurable `save_conflict_copy` or `reject` conflict handling, and projects `officeEditor` capabilities through `GET /api/v1/site/config`.
   - Runtime fallback invariant: `POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/office-edit/session` returns HTTP 200 with `mode: "readonly_fallback"` and a structured `fallbackReason` whenever editing is disabled, unconfigured, offline, circuit-open, locked by another user, or restricted by ACL/DLP/retention/approval policies. `FilePreviewView` and `ExternalOfficeEditorFrame` degrade seamlessly to the browser read-only viewer with a dismissible status banner and retry action, recovering automatically once the external editor becomes reachable.
   - Console updates `OfficePreviewPolicyCard` with `client_only` and `officeClientPrefer`, and adds `OfficeEditorPolicyCard` for `office.editor` configuration with live status badges and on-demand probing (`POST /api/v1/admin/office-editor/probe`).

3. **1C1G Deployment Decoupling (`deploy/compose/docker-compose.yml`, `backend/tools/deploygen`)**:
   - `gotenberg` moves to Docker Compose profile `office-render` and `onlyoffice` (`onlyoffice/documentserver:8.3`) joins optional profile `office-edit`, leaving default Compose deployments lightweight for 1C1G hosts with zero server-side Office rendering containers.
   - `backend/tools/deploygen/Dockerfile.tmpl` enforces an explicit `application/wasm wasm;` MIME entry in Nginx `mime.types` for reliable browser WASM streaming instantiation.

## Alternatives considered

- **Full LibreOffice WASM (ZetaOffice / ZetaJS)**: Rejected because its ~55 MB Brotli payload (~280 MB uncompressed), bundled CJK font overhead, and mandatory `COOP`/`COEP` headers break cross-origin assets and OAuth popups.
- **OnlyOffice `x2t-wasm` or SuperDoc**: Rejected due to AGPL-3.0 copyleft licensing conflicts with Kanri's permissive dependency policy.
- **Embedding OnlyOffice protocol handling directly in `domains/library/spaces`**: Rejected because it couples core document storage to a single external editor vendor and violates Kanri's microkernel extension boundaries.

## Consequences

- Default 1C1G Kanri deployments render Word, Excel, and PowerPoint files with desktop-aligned pagination, formula bars, range aggregations, and slide filmstrips at zero server conversion CPU/RAM cost.
- Optional server-side Gotenberg rendering and high-security page rasterization remain available under `--profile office-render` for `server_always` watermark, `preview_only`, and sensitivity-enforced policies.
- External online editors attach and detach without disrupting read-only document viewing, and future editor vendors can implement `doceditor.provider@1` without modifying domain orchestration or Web/Console contracts.

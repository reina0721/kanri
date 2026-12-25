# ADR: 1C1G Single-Kernel Browser Office Preview and Native Cloud Workspace Convergence

Status: implemented
Supersedes: [2026-12-22-office-client-preview-and-pluggable-editor.md](2026-12-22-office-client-preview-and-pluggable-editor.md)
Partially supersedes: [2026-12-12-office-suite-readonly-preview-architecture.md](2026-12-12-office-suite-readonly-preview-architecture.md)

## Problem

Maintaining an external OnlyOffice online editor integration (`contracts/infra/doceditor`, `integrations/onlyoffice`, `domains/library/officeedit`, console policy UI, and Docker Compose `office-edit` profile) imposed cross-stack contract weight while remaining disabled in 1C1G deployments. Meanwhile, `web/src/features/preview/` carried overlapping legacy viewer wrappers and multi-toolbar `OfficeDocumentViewer` chrome and defaulted `officeClientViewerMode` to `download_allowed_only`, blocking read-only users from viewing Office files when server-side Gotenberg was absent.

## Decision

1. **Retire External Online Office Editing**:
   - Remove `contracts/infra/doceditor`, `integrations/onlyoffice`, `domains/library/officeedit`, `siteConfig.officeEditor`, web `ExternalOfficeEditorFrame`, console `OfficeEditorPolicyCard`, and Compose `onlyoffice` service definitions.
   - Route collaborative editing of Office content through Kanri's native workspace engines: one-click `.docx` to Cloud Doc conversion, `.xlsx/.csv` to Kanri Base multidimensional tables, and lazy-loaded browser spreadsheets.
2. **Converge Office Preview onto a Single 1C1G Browser Kernel + Security Raster Guard**:
   - Default `preview.renderer` to `conversionStrategy: "client_only"`, `officeClientPrefer: true`, and `officeClientViewerMode: "always_with_overlay"` so read-only and watermarked spaces render Word, Excel, PowerPoint, and ODF files directly in-browser via `@silurus/ooxml` (WASM + Canvas 2D) with `<WatermarkShield>` and non-downloadable inline grants.
   - Preserve fail-closed server rasterization (`domains/preview/renderer` + optional `--profile office-render`) strictly for DLP `ForceRaster` sensitivity labels, `server_always` watermark policies, text extraction for search/version diffs, and first-page thumbnails.
   - Replace multi-toolbar nested-scroll viewers in `web/` with full-viewport canvas presentation while keeping fail-closed server PDF/grid fallbacks only when explicitly enabled.

## Alternatives considered

- **Keep OnlyOffice behind an optional profile**: Rejected because maintaining `contracts/infra/doceditor`, `domains/library/officeedit`, `integrations/onlyoffice`, Console policy UI, and callback token persistence imposes ongoing cross-stack contract weight while remaining unused on 1C1G deployments.
- **Route read-only Office previews exclusively through Gotenberg**: Rejected because server-side LibreOffice conversion exhausts memory on 1C1G hosts and breaks out-of-the-box previews when `--profile office-render` is disabled.

## Consequences

- Default 1C1G deployments deliver full-viewport, zero-double-scrollbar Word, Excel, PowerPoint, and PDF previews for both downloadable and read-only users with zero external editor containers.
- High-sensitivity DLP policies retain strict server-side rasterization guarantees without exposing raw Office bytes.
- Removing external editor endpoints is a documented breaking surface removal covered by [v0-2-0-retire-external-office-editor.md](../upgrades/v0-2-0-retire-external-office-editor.md) and enforced by `surface-lock.json`.

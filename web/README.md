# Kanri Web User Workspace (`web/`)

End-user knowledge and document workspace for employees and teams, built with React 19, TypeScript, Vite, Zustand, CodeMirror 6, and Radix UI (adapted from `perber/leafwiki`, MIT, see `LICENSE.upstream`). All branding, upload thresholds, search debounce, share defaults, watermark styles, and realtime toggles are loaded dynamically from `GET /api/v1/site/config`.

## Quick Start

The development proxy uses `http://127.0.0.1:30000` by default. To use another backend, copy [`.env.example`](.env.example) to `web/.env.local` and set `KANRI_API_TARGET` to the backend origin (for example, `https://api.example.com`). A value set in the shell takes precedence. Restart `pnpm dev` after changing the target.

```bash
cd web
pnpm install
pnpm dev      # http://localhost:5173 (proxies /api, including WebSocket and SSE)
```

## Commands

| Command | Purpose |
| --- | --- |
| `pnpm dev` | Start Vite development server with `/api` HTTP + WebSocket proxy |
| `pnpm build` | Run TypeScript type checking (`tsc -b`) and Vite production bundle |
| `pnpm lint` | Run ESLint across `src/` |
| `pnpm test` | Run Vitest unit, component, and 5-locale parity guard tests |
| `pnpm format:check` | Check formatting with Prettier |

## Directory Structure

```text
web/src/
├── components/     # Shared UI primitives, WatermarkShield, StepUpDialogHost, EmployeePicker, FolderPickerDialog, RealtimeBanner
├── features/
│   ├── acl/        # Slide-over ACL drawer (presets, 12 capabilities, inheritance guard, policy, Explain diagnostics)
│   ├── activity/   # Space revision timeline & desktop sync batch rollback drawer
│   ├── auth/       # Dynamic-branded login (password, TOTP/Email 2FA, Magic Link) & route guard
│   ├── editor/     # CodeMirror 6 Markdown/code editor, toolbar asset uploader, 409 ConflictMergeModal
│   ├── history/    # Version timeline drawer, DiffViewer (side-by-side & unified), VersionPreviewModal
│   ├── preview/    # MarkdownPreview, PdfCanvasViewer, ImageLightbox, StructuredTextPreview (CSV/code)
│   ├── search/     # Ctrl+K CommandPalette (cmdk)
│   ├── settings/   # Avatar upload, profile, 5-locale/theme sync, password policy, TOTP/Email 2FA, PATs, sync devices
│   ├── shares/     # ShareModal (file/folder links) & ShareLandingPage (peek, passcode, folder tree browsing)
│   ├── sidebar/    # SpaceSwitcher, TreePanel, FavoritesPanel, SearchPanel
│   ├── trash/      # Trash recovery (original or target folder) & permanent purge
│   └── workspace/  # WorkbenchHomeView, FolderView, DocumentView, FilePreviewView, UploadQueuePanel
├── lib/            # API clients, hash-wasm + p-limit resumable uploadManager, RealtimeClient (WS/SSE), filename/date helpers
├── locales/        # 5-locale catalogs (en, zh-Hans, zh-Hant, ja, ko) × 4 namespaces with parity test guard
└── stores/         # Zustand stores (session, siteConfig, spaces, tree, userDirectory, realtime, drawers, stepUp)
```

## Runtime Configuration

Portal behavior is configured dynamically in the Admin Console (`/system -> Runtime Config`) and served to `web/` through `GET /api/v1/site/config`:

- `site.branding`: Site name, tagline, logo/favicon URLs, announcement banner.
- `site.portal`: Admin Console URL, public share toggle (`allowPublicShares`), default share expiry, default page size, multipart upload threshold/part size/concurrency, search debounce, realtime enable/auto-refresh, and optional realtime gateway base URL.
- `security.login`: Password policy hints and `allowMagicLinkLogin`.
- `security.pats`: PAT feature toggle, allowed scopes, and maximum TTL.
- `storage.quotas`: Maximum single-file upload size.
- `preview.renderer`: Dynamic watermark opacity, rotation, font size, and Office conversion availability.
- `realtime.gateway`: Server-side realtime enablement.

## Third-Party Libraries

Core permissive open-source libraries (MIT / Apache-2.0 / BSD-3-Clause / ISC):

- `pdfjs-dist`: Canvas PDF and converted Office page rendering.
- `react-zoom-pan-pinch`: Image and SVG lightbox pan/zoom/rotate controls.
- `cmdk`: Accessible `Ctrl+K` command palette.
- `hash-wasm`: Streaming SHA-256 hashing for upload deduplication.
- `p-limit`: Bounded concurrent multipart upload queue.
- `papaparse`: RFC-4180 CSV/TSV table parsing.
- `diff`: Text diffing for 409 conflict merge and version comparison.
- `lowlight` & `@codemirror/*`: Pure-React syntax highlighting and online code/Markdown editing.

## Documentation

- [Web User Client Implemented Features](../backend/docs/plans/web-features-implemented.md)
- [Web User Client Roadmap](../backend/docs/plans/web-features-unimplemented.md)
- [HTTP Envelope, Auth & Streaming Security Spec](../backend/docs/specs/http-and-auth.md)

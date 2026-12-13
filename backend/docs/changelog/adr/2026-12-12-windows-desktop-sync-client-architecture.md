# ADR: Windows Desktop Bidirectional Sync Client Architecture and Dynamic Sync Governance

Status: implemented

## Problem

Kanri already exposed server-side desktop sync primitives (`POST /api/v1/sync/clients/register`, `GET .../sync/manifest`, `GET .../sync/changes`, `POST .../sync/plan`, `POST .../sync/commit`, and `POST .../sync/batches/{batchId}/rollback`), but lacked an actual Windows desktop client and five foundational server/web/console capabilities required for a zero-friction, zero-hardcoding enterprise deployment:

1. **No Browser-Based PKCE Device Login**: Desktop clients had no way to sign in through the user's existing browser session (with 2FA/SSO) to obtain a scoped `kr_pat_` credential without manual PAT copy-paste. `domains/identity/pats` exposed only HTTP handlers and lacked an internal contract (`pats.issuer@1`) for programmatic PAT issuance.
2. **Hardcoded Sync Limits and Missing Public Policy Projection**: `domains/sync/desktop` hardcoded multipart thresholds (16 MB), batch op limits (2000), and plan TTLs (1 hour), and `GET /api/v1/site/config` did not project `sync.clients` settings for desktop clients or the Admin Console.
3. **Incomplete Conflict Metadata**: `SyncConflict` omitted cloud file size, update timestamp, and editor identity/display name, preventing desktop clients from rendering a human-friendly visual conflict comparison card.
4. **No Real-Time Client Revocation Signal**: Revoking or remotely wiping a desktop device updated the database but did not push an immediate `sync.client_revoked` event or include `{ remoteWipe, wipePolicy }` in `401 desktop.client_revoked` responses.
5. **Deep-Link Gap for Version History**: Windows Explorer right-click actions opening cloud version history had no `?drawer=history` query parameter handler in `web/src/features/workspace/NodeWorkspaceView.tsx`.

## Decision

1. **Backend Base Contract and Dynamic Governance Upgrades (`backend/`)**:
   - `domains/identity/pats` adds `pats.issuer@1` (`IssueForAccount`) respecting live `pats` runtime configuration (`enabled`, `allowedScopes`, `maxTokensPerUser`, `maxExpiryDays`) while emitting standard PAT creation audit events.
   - `domains/library/spaces` extends `SyncConflict` with `RemoteSizeBytes`, `RemoteUpdatedAt`, and `RemoteUpdatedBy`; `domains/sync/desktop` enriches `conflictDTO` with `remoteUpdatedByName` via `profiles.cards@1`.
   - `domains/sync/desktop` expands `sync.clients` to 29 hot-reloaded fields governing sync enablement, browser PKCE TTL, default/auto sync modes, debounce/scan/poll intervals, ignore patterns, transfer chunking/concurrency/rate limits, batch/plan limits, remote wipe policy, update channel/feed, and OS integration switches.
   - `domains/sync/desktop` adds five RFC 8252 PKCE browser auth endpoints under `/api/v1/sync/auth/*` backed by TTL-indexed `sync_auth_sessions` (enforcing loopback-only `127.0.0.1`/`::1` `/callback`, S256 constant-time verification, PAT-cannot-approve guard, and minting PATs only upon verified code exchange without ever persisting raw tokens in the database).
   - `domains/sync/desktop` enriches `401 desktop.client_revoked` with `params: { remoteWipe, wipePolicy }` and broadcasts `sync.client_revoked` on `user:<accountId>` via `realtime.publisher@1`.
   - `domains/site/runtimeconfig` projects public `sync.clients` settings under `GET /api/v1/site/config` -> `data.sync` and updates OpenAPI/TypeScript generated schemas and `surface-lock.json`.

2. **Web and Console Collaborative Surfaces (`web/`, `console/`)**:
   - `web/` adds `<RequireAuth>`-guarded `/auth/desktop` (`DesktopAuthorizePage.tsx`) displaying device metadata, localized PAT scope labels, automatic loopback callback redirection, and manual one-time code fallback, plus `?drawer=history` auto-opening in `NodeWorkspaceView.tsx`.
   - `console/` adds a live Global Desktop Sync Policy summary card in `/sync-clients` fed by `usePublicSiteConfig()` with a direct link to `/system?namespace=sync.clients`.

3. **Pure-Go Windows Desktop Client and Daemon (`desktop-win/`)**:
   - Selects Wails v3 (`github.com/wailsapp/wails/v3 v3.1.0`) with an embedded React 19 + Tailwind CSS v4 + Zustand + 5-locale `i18next` floating tray UI, compiling natively on Windows with `CGO_ENABLED=0` and zero bundled browser binary (using built-in Edge WebView2).
   - Uses permissive-licensed open-source Go libraries for every subsystem: `modernc.org/sqlite` (WAL state DB), `danieljoos/wincred` (Windows Credential Manager), `fsnotify/fsnotify` (recursive `ReadDirectoryChangesW` watcher with echo suppression), `sabhiram/go-gitignore` + `bmatcuk/doublestar/v4` (`.kanriignore` and server pattern matching), `Microsoft/go-winio` (per-user SDDL Named Pipe IPC for `<20ms` Explorer context menu dispatch), `coder/websocket` + `tmaxmax/go-sse` (WebSocket -> SSE -> dynamic poll fallback), `golang.org/x/time/rate` + `golang.org/x/sync/errgroup` + `cenkalti/backoff/v5` (throttled resumable transfers with S3 `fallbackGrant` relay), `minio/selfupdate` + Ed25519 verification (signed updates), and `golang.org/x/sys/windows/{svc,registry}` (`kanri-syncd` Windows Service and HKCU Explorer integration).
   - Uses NTFS `GetFileInformationByHandle` (`VolumeSerial`, `FileIndexHigh`, `FileIndexLow`) paired with SHA-256 `blobHash` matching to preserve cloud `nodeId`, version history, and single-file ACLs across local renames and folder moves.
   - Binds dynamically to Windows `cldapi.dll` (`CfRegisterSyncRoot`, `CfSetInSyncState`) for native Explorer sync status badges with graceful non-NTFS degradation.
   - Ships NSIS (`installer.nsi`), WiX v4 Enterprise MSI (`KanriDesktop.wxs`), MSIX Sparse Package (`AppxManifest.xml`), `sign-and-pack.ps1`, and Windows CI/release workflows.

## Alternatives considered

- **Electron or Tauri (Rust)**: Rejected because Electron ships a >100 MB Chromium runtime and Tauri splits the sync engine across Rust/Go toolchains, whereas Wails v3 + Go shares the exact Kanri Go ecosystem, compiles with `CGO_ENABLED=0`, and produces a ~19 MB standalone binary using system WebView2.
- **Legacy COM `IShellIconOverlayIdentifier` C++ DLL for Explorer Badges**: Rejected because Windows limits the entire OS to 15 global overlay slots (often exhausted by OneDrive/Dropbox/TortoiseGit) and requires elevated `regsvr32` registration plus Explorer restarts. Dynamic `cldapi.dll` Cloud Files registration integrates natively with modern Windows 10/11 Explorer without slot contention.
- **Storing Minted PATs Inside `sync_auth_sessions`**: Rejected to prevent credential exposure at rest in the datastore; the session stores only the SHA-256 hash of a short-lived one-time code and mints the PAT directly at verified PKCE exchange time.

## Consequences

- **Benefits**: End-to-end Windows desktop folder sync works with one-click browser login, zero plaintext secrets on disk, zero hardcoded thresholds (all 29 sync policies hot-reload from Admin Console), NTFS-aware rename preservation, visual conflict resolution, ACL revocation safety, one-click batch rollback, instant remote wipe, and 5-locale parity across all four workspaces (`backend/`, `web/`, `console/`, `desktop-win/`).
- **Maintenance Costs**: Any new `sync.clients` field added to `backend/extensions/domains/sync/desktop/internal/config/config.go` must be mirrored in `domains/site/runtimeconfig` and `desktop-win/internal/config/config.go` if client-visible. Authenticode code signing and NSIS/WiX installer emission run on Windows CI runners when signing secrets and packaging tools are installed.
- **Enforcing Guards**: Backend `arch-static`, `surfacecheck check`, domain unit tests, and `doccheck`; Web `site-config:check`, `api:check`, `lint`, `test:i18n`, Vitest, and `build`; Console `api:check`, `lint`, `test:i18n`, Chromium Vitest, and `build`; Desktop-Win `CGO_ENABLED=0 go test ./...`, native `kanri-desktop.exe`/`kanri-syncd.exe` builds, and frontend `lint`, `test:i18n`, Vitest, and `build`.

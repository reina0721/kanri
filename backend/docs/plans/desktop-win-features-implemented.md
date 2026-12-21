# Kanri Windows Desktop Sync Client — Implemented Features

## P0 — Account Binding, Space Mounting, and Core Bidirectional Incremental Sync

- [x] **Zero-Friction Browser PKCE Login & Device Binding**
  - **Backend**: `domains/identity/pats` (`pats.issuer@1` programmatic scoped `kr_pat_` minting), `domains/sync/desktop` RFC 8252 PKCE endpoints (`POST /api/v1/sync/auth/sessions`, `GET /api/v1/sync/auth/sessions/{sessionId}`, `POST .../approve`, `POST .../deny`, `POST /api/v1/sync/auth/exchange`) with loopback-only `redirectUri` validation (`127.0.0.1` / `::1` `/callback`), S256 constant-time verification, one-time code hashing, and PAT-cannot-approve guard.
  - **Web**: `web/src/features/auth/DesktopAuthorizePage.tsx` (`/auth/desktop` wrapped in `<RequireAuth>`) displaying site branding, device metadata, localized scope cards, automatic loopback redirect, and manual one-time code fallback across all 5 locales.
  - **Desktop**: `desktop-win/internal/auth/pkce.go`, `desktop-win/internal/credstore/` (`danieljoos/wincred` Windows Credential Manager DPAPI storage; zero plaintext PAT on disk), and `desktop-win/internal/engine/` auto-registering via `POST /api/v1/sync/clients/register` and sending `X-Kanri-Client-ID` on every sync call.
  - **Dynamic Console Config**: `sync.clients` (`desktopSyncEnabled`, `allowBrowserAuth`, `authSessionTtlSeconds`, `desktopTokenExpiryDays`, `requireRegisteredClientId`).

- [x] **Selective Space Mounting & Subtree Sync**
  - **Desktop**: `desktop-win/internal/engine/engine.go` (`ListAvailableSpaces`, `ListSpaceFolders`, `MountSpace`, `UnmountSpace`) and `desktop-win/frontend/src/components/SpacesDashboard.tsx` allowing users to mount any accessible space (or selective folder subtree via `rootNodeId`/`prefix`) to a local Windows folder via native folder picker.
  - **Dynamic Console Config**: `sync.clients.allowSelectiveSubtreePull`.

- [x] **Local SQLite WAL State Database & Clean Baseline Pull**
  - **Desktop**: `desktop-win/internal/state/state.go` (`modernc.org/sqlite`, `CGO_ENABLED=0`) persisting `accounts`, `mounted_spaces`, `synced_nodes` (`node_id`, `rel_path`, `version_no`, `blob_hash`, `size_bytes`, `local_mtime_ns`, NTFS `volume_serial`/`file_index_hi`/`file_index_lo`), `upload_checkpoints`, `offline_queue`, and `sync_events`.
  - **Pull & ACL Boundary**: `desktop-win/internal/transfer/transfer.go` downloads missing blobs via `POST .../download-session` with HTTP `Range` resume into `.kanri-tmp-*` staging files, SHA-256 verification, and atomic rename. When `GET /sync/changes` returns `aclChanged: true` or `fullResyncRequired: true`, full manifest reconciliation automatically removes local files whose permissions were revoked or downgraded to `preview_only` and emits a user notification.
  - **Dynamic Console Config**: `sync.clients.maxConcurrentDownloads`, `sync.clients.maxDownloadRateKbps`.

- [x] **Windows Native Filesystem Watcher & Intelligent Change Scanner**
  - **Desktop**: `desktop-win/internal/watcher/watcher.go` (`fsnotify` / `ReadDirectoryChangesW` recursive directory monitor with self-write echo suppression), `desktop-win/internal/scanner/scanner.go` (fast `size + mtime` skip, streaming SHA-256, and NTFS `GetFileInformationByHandle` FileIndex + `blobHash` move/rename detection preserving cloud `nodeId`, version history, and single-file ACLs), `desktop-win/internal/ignore/ignore.go` (`sabhiram/go-gitignore` + `bmatcuk/doublestar/v4` merging `.kanriignore`, built-in Office/Windows temp rules, and server patterns), and `desktop-win/internal/winpath/winpath.go` (Unicode NFC normalization, Windows/Kanri pre-check validation, and automatic `\\?\` / `\\?\UNC\` long-path prefixing).
  - **Dynamic Console Config**: `sync.clients.ignoredFilenamePatterns`, `sync.clients.fullScanIntervalMinutes`.

- [x] **Three-Phase Clean Push (`plan` → Missing Blobs → `commit` + Cursor)**
  - **Desktop**: `desktop-win/internal/engine/engine.go` (`PlanSpacePush`, `CommitSpacePush`) and `desktop-win/internal/transfer/transfer.go` implementing pre-flight SHA-256 dedup & ACL/conflict checking (`POST /sync/plan`), bounded concurrent single-PUT or SQLite-checkpointed resumable multipart uploads with automatic S3-to-backend `fallbackGrant` relay (`POST /storage/uploads*`), atomic revision commit (`POST /sync/commit`), and cursor update (`PUT /sync/clients/{clientId}/cursor`).
  - **Dynamic Console Config**: `sync.clients.multipartThresholdMb`, `sync.clients.multipartChunkSizeMb`, `sync.clients.maxConcurrentUploads`, `sync.clients.maxUploadRateKbps`, `sync.clients.maxOpsPerBatch`, `sync.clients.planTtlMinutes`.

## P1 — Human-Friendly Sync UX, Visual Conflict Resolution, and One-Click Rollback

- [x] **Dual Sync Modes (Manual Confirm & Auto Silent)**
  - **Desktop**: Per-space toggle between Manual Confirm Mode (review `+ / ~ / → / - / ⚠` diff list with per-item checkboxes and optional summary) and Auto Silent Mode (debounced automatic pull/plan/push pausing cleanly on conflicts or permission denials).
  - **Dynamic Console Config**: `sync.clients.defaultSyncMode`, `sync.clients.allowAutoSync`, `sync.clients.autoSyncDebounceMs`.

- [x] **Visual Conflict Resolution Modal**
  - **Backend**: `domains/library/spaces` and `domains/sync/desktop` enrich `SyncConflict` DTOs with `remoteSizeBytes`, `remoteUpdatedAt`, `remoteUpdatedBy`, and `remoteUpdatedByName` (via `profiles.cards@1`).
  - **Desktop**: `desktop-win/frontend/src/components/PendingDiffView.tsx` presents cloud editor, version, size, and reason with 4 explicit backend-aligned actions (`keep_renamed`, `overwrite_remote`, `skip_conflicts`, `abort`), eliminating silent conflict-copy pollution.

- [x] **Friendly Permission-Denied Alerts & One-Click Local Revert**
  - **Desktop**: Surfaces `deniedOps` clearly in `PendingDiffView.tsx` with one-click `RevertLocalNodeToCloud` (`desktop-win/internal/engine/engine.go`) restoring the authoritative cloud version locally.

- [x] **Sync Batch History & One-Click Atomic Rollback**
  - **Desktop**: `desktop-win/frontend/src/components/HistoryView.tsx` lists `GET /api/v1/spaces/{spaceId}/sync/batches` and triggers `POST .../batches/{batchId}/rollback` followed by an automatic local pull so local directories match the restored revision.

- [x] **Realtime Push Wakeup (WebSocket → SSE → Dynamic Poll Fallback)**
  - **Desktop**: `desktop-win/internal/realtime/realtime.go` (`coder/websocket` primary + `tmaxmax/go-sse` fallback + dynamic polling fallback) subscribing to `user:<accountId>` and `space:<spaceId>` channels (`space.updated`, `space.acl_changed`, `sync.client_revoked`) with automatic channel chunking.
  - **Dynamic Console Config**: `sync.clients.pollFallbackSeconds`.

## P2 — Windows Desktop Integration, Offline Resilience, Security, and Distribution

- [x] **4-State System Tray, Native Toast & Wails v3 Event Bus**
  - **Desktop**: Wails v3 (`v3.1.0`, `CGO_ENABLED=0`) native app (`desktop-win/internal/app/wails_app.go`, `icons.go`) with `SingleInstance` (`--uri` deep-link forwarding), Wails v3 Event Bus (`/wails/runtime.js`) pushing live `status:updated` snapshots cleanly without Windows AssetServer SSE buffering, native Windows Toast notifications (`pkg/services/notifications` + explicit `Kanri.Desktop` AUMID), 4 distinct programmatic tray states (Green Synced, 4-frame animated Spinning Syncing, Blue Pending Changes, Amber Attention/Conflict/ACL), light/dark/system theme switcher, quick workspace/web open, pause/resume, and bandwidth limit controls clamped to Admin Console caps.

- [x] **Modern One-Click Installer, Windows Registry & Explorer OS Integration**
  - **PE Resources & Installers**: `desktop-win/internal/winresgen` (`github.com/tc-hib/winres`) stamps multi-resolution `kanri.ico`, `VERSIONINFO`, and `PerMonitorV2` DPI + `longPathAware` + `asInvoker` manifest into both executables; `desktop-win/cmd/kanri-pack` compiles `KanriDesktop-Setup-<ver>-<arch>.exe` (zero-UAC per-user NSIS 3.x wizard defaulting to `%LOCALAPPDATA%\Programs\Kanri Desktop` with custom install directory, WebView2 check, component picker, silent `/S /D= /SERVER= /AUTORESTART`, and clean uninstall), optional WiX v4 Enterprise MSI, portable ZIP, and signed `desktop-update-feed-<channel>.json`.
  - **OS Bindings**: `desktop-win/internal/winint/os_register*` single-source-of-truth lifecycle (`--post-install`, `--pre-uninstall`, `--repair-integration`, and Settings -> One-Click Repair) registers `kanri://` URI protocol, `App Paths\kanri-desktop.exe`, Explorer Navigation Pane sidebar entry, HKCU cascading context menu (`Open in Kanri Web`, `Copy Kanri Share Link`, `View Cloud Version History`, `Sync Folder Now`) over multi-profile `<20ms` Named Pipe IPC (`Microsoft/go-winio`, `/v1/shell-action`, `/v1/uri`, `/v1/quit`), GPO/installer pre-configured `ServerUrl`, `Apps & Features` metadata, and `cldapi.dll` Cloud Files status badges.
  - **Dynamic Console Config**: `sync.clients.allowExplorerIntegration`, `sync.clients.desktopDownloadUrl`, `sync.clients.desktopMinAppVersion` (enforced with HTTP `426 Upgrade Required` + `golang.org/x/mod/semver`).

- [x] **Offline Edit Queue & Weak-Network Auto-Recovery**
  - **Desktop**: `desktop-win/internal/state/state.go` (`offline_queue` + `upload_checkpoints`) and `desktop-win/internal/engine/engine.go` (`enqueueOfflinePush`, `flushOfflineQueue`) automatically queue failed pushes on transient network errors and resume multipart transfers with exponential backoff (`cenkalti/backoff/v5`).

- [x] **Instant Remote Revocation & Enterprise Remote Wipe**
  - **Backend**: `domains/sync/desktop` enriches `401 desktop.client_revoked` with `params: { remoteWipe, wipePolicy }` and broadcasts `sync.client_revoked` to `user:<accountId>` over realtime on `revokeMyClient`, `adminRevokeClient`, and `adminRemoteWipeClient`.
  - **Desktop**: `Engine.HandleClientRevoked` immediately stops watchers/workers, wipes Windows Credential Manager and SQLite sync metadata, and enforces `remoteWipePolicy` (`prompt` confirmation modal, `wipe_metadata_only`, or `wipe_local_files`).
  - **Console**: `console/src/features/sync-clients/index.tsx` displays the live global Desktop Sync Policy summary card from `GET /api/v1/site/config` with a direct link to `/system?namespace=sync.clients`.

- [x] **Installers, Windows Background Service, Signed Auto-Update & 5-Locale UI**
  - **Daemon & Packaging**: `desktop-win/cmd/kanri-syncd/` (`golang.org/x/sys/windows/svc` + read-only `SC_MANAGER_CONNECT` status query + Win32 `ShellExecuteExW("runas")` UAC elevation for non-admin desktop controls), `desktop-win/cmd/kanri-pack/` (pure-Go packaging/signing CLI), `desktop-win/packaging/nsis/installer.nsi` (silent `/S`), `desktop-win/packaging/wix/KanriDesktop.wxs` (WiX v4 GPO `/qn` MSI + service), `desktop-win/packaging/msix/AppxManifest.xml` (Win11 sparse package), and CI jobs in `.github/workflows/backend.yml` & `.github/workflows/release.yml`.
  - **Auto-Updater & i18n**: `desktop-win/internal/updater/updater.go` (Ed25519 signature verification + `minio/selfupdate`), 5-locale catalogs (`en`, `zh-Hans`, `zh-Hant`, `ja`, `ko`) with automatic Windows locale detection (`GetUserDefaultLocaleName`) and `i18next-cli` parity checks.
  - **Dynamic Console Config**: `sync.clients.desktopMinAppVersion`, `sync.clients.desktopUpdateChannel`, `sync.clients.desktopUpdateFeedUrl`, `sync.clients.allowWindowsServiceMode`.

## P3 — Files On-Demand Hydration, Multi-Account Profiles & Windows Hello Unlock

- [x] **On-Demand Cloud Files Hydration (Files On-Demand) & Pure-NTFS Full Local Mode**
  - **Desktop**: `full` mode keeps mounted folders as pure native NTFS directories (no Cloud Filter reparse point, with automatic startup self-healing of legacy `0x9000101a` reparse points and `FILE_ATTRIBUTE_OFFLINE` bits). `on_demand` mode dynamically binds `cldapi.dll` (`CfRegisterSyncRoot` with `CF_POPULATION_POLICY_ALWAYS_FULL = 3`, `CfConnectSyncRoot` with `CF_CALLBACK_TYPE_FETCH_DATA`, `CfExecute` `TRANSFER_DATA`, `CfCreatePlaceholders`, `CfHydratePlaceholder`, `CfDehydratePlaceholder`, and `CfDisconnectSyncRoot`), reconnects on app start, and hydrates before unregistering when switching back to `full`.
  - **Engine & UI**: `desktop-win/internal/engine/hydration_hello.go`, `Engine.SyncSpace` (`/api/desktop/spaces/sync` bidirectional pull + scan + auto-push), and `SpacesDashboard.tsx` provide auto-suggested `%USERPROFILE%\Kanri\<SpaceName>` mount paths, transactional mount rollback on pull errors, per-space `full` / `on_demand` mode selection, explicit **Keep Offline** / **Free Up Space** actions (shown only in `on_demand` mode), and strict server policy enforcement.
  - **Dynamic Console Config**: `sync.clients.allowOnDemandHydration`, `sync.clients.defaultHydrationMode`.

- [x] **Multi-Account Concurrent Profiles**
  - **Desktop**: `desktop-win/internal/profiles/manager.go` and `desktop-win/internal/credstore/credstore.go` (`NewPrefixed`) manage concurrent isolated sync engines, SQLite databases, and Credential Manager namespaces via `profiles.json` with automatic single-account migration and aggregated cross-profile tray status badges.
  - **UI**: `TrayHeader.tsx`, `OnboardingView.tsx`, and `SettingsView.tsx` provide instant profile creation, switching, and deletion guarded by server policy.
  - **Dynamic Console Config**: `sync.clients.allowMultiAccount`.

- [x] **Windows Hello Biometric Step-Up Unlock**
  - **Desktop**: `desktop-win/internal/winint/hello.go` & `hello_windows.go` invoke `credui.dll` (`CredUIPromptForWindowsCredentialsW`) for native Windows Hello (biometric/PIN) verification with time-bounded in-memory caching and explicit manual lock/unlock controls in `TrayHeader.tsx` and `SettingsView.tsx`.
  - **Dynamic Console Config**: `sync.clients.allowWindowsHelloUnlock`, `sync.clients.windowsHelloCacheMinutes`.
- [x] **GitHub Releases Zero-Config Auto-Update & Portable Zip Self-Update**:
  - Upgraded `internal/updater` with honest 5-state check reporting (`available` / `up_to_date` / `unconfigured` / `disabled` / `error`), relative Kanri server feed & proxy URL resolution (`/api/v1/sync/desktop/update-feed`), Kanri envelope decoding, HTTPS enforcement, fail-closed SHA-256 + optional Ed25519 signature verification, and Zip-Slip-safe portable `.zip` extraction + atomic replacement via `minio/selfupdate`.
  - Fixed `desktopStore` and `SettingsView` so update check errors and unconfigured/disabled states are surfaced honestly instead of silently reporting "Up to date".
  - **Dynamic Console Config**: `sync.clients.desktopUpdateSourceMode`, `desktopGithubRepo`, `desktopGithubMirrorPrefix`, `desktopGithubToken`, `desktopUpdateProxyDownload`, `desktopUpdateRequireSignature`, `desktopUpdateCheckIntervalMinutes`.

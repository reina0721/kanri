# Kanri Windows Desktop Sync Client

`desktop-win/` implements the Windows bidirectional folder synchronization client for Kanri. It ships two pure-Go (`CGO_ENABLED=0`) Windows executables:

- `kanri-desktop.exe`: Wails v3 (`v3.1.0`) system tray application with an embedded React 19 popover UI, Windows Credential Manager storage, recursive filesystem watcher, and fast-path Explorer context menu dispatcher.
- `kanri-syncd.exe`: Headless Windows Service Control Manager (`KanriSyncDaemon`) daemon exposing the same sync engine over a per-user Named Pipe.

## Architecture

```mermaid
flowchart LR
    UI["frontend/\nReact 19 + Tailwind v4 + i18next"] --> App["internal/app\nWails v3 Tray + Event Bus + Toast + /api/desktop/*"]
    Explorer["Windows Explorer & Shell\nHKCU Menu + Nav Pane + kanri:// + CFAPI"] --> IPC["internal/ipc\nNamed Pipe (SDDL ACL)"]
    App --> Profiles["internal/profiles\nMulti-Account Concurrent Coordinator"]
    Profiles --> Engine["internal/engine\nBidirectional Sync + On-Demand Hydration"]
    IPC --> Profiles
    Engine --> State["internal/state\nSQLite WAL (modernc.org/sqlite)"]
    Engine --> Creds["internal/credstore\nWindows Credential Manager"]
    Engine --> Watch["internal/watcher + internal/scanner\nfsnotify + NTFS FileIndex Move Detector"]
    Engine --> Transfer["internal/transfer\nResumable Multipart + Range + Rate Limiter"]
    Engine --> RT["internal/realtime\nWebSocket -> SSE -> Dynamic Poll"]
    Engine --> API["internal/api\nKanri REST API + RFC 8252 PKCE"]
```

## Directory Layout

- `cmd/kanri-desktop/`: Wails v3 desktop entry point, `<20ms` `--shell-action` / `--uri` / `--quit` IPC fast paths, and `--post-install` / `--pre-uninstall` / `--repair-integration` OS lifecycle commands.
- `cmd/kanri-syncd/`: Headless Windows Service daemon (`--install`, `--uninstall`, `--start`, `--stop`, `--status`, `--service`).
- `cmd/kanri-pack/`: Pure-Go build, PE icon/version/manifest stamping (`internal/winresgen`), optional Authenticode signing, NSIS Setup `.exe` / WiX MSI / portable ZIP packaging, checksum, and `desktop-update-feed-<channel>.json` generator.
- `internal/api/`: Typed Kanri HTTP client (`site/config`, `sync/*`, `storage/uploads*`, `download-session`, `shares`, `realtime/tickets`).
- `internal/auth/`: RFC 8252 loopback PKCE browser login (`127.0.0.1:<port>/callback`) and manual code fallback.
- `internal/config/`: Local `preferences.json` persistence merged with dynamic Admin Console `sync.clients` caps.
- `internal/credstore/`: Windows Credential Manager (`wincred`) token storage with per-profile namespace isolation (`NewPrefixed`) and zero plaintext credentials on disk.
- `internal/engine/`: Sync coordinator covering baseline pull, incremental changes, ACL epoch reconciliation, three-phase push, conflict handling, Files On-Demand hydration/dehydration, Windows Hello step-up caching, offline queue recovery, batch rollback, and remote wipe execution.
- `internal/ignore/`: `.kanriignore`, built-in Office/Windows temp rules, and server-pushed ignore glob matcher.
- `internal/ipc/`: Windows Named Pipe HTTP server/client secured by current-user SDDL ACL.
- `internal/profiles/`: Multi-account concurrent profile coordinator (`profiles.json`), legacy single-profile migration, isolated per-profile engines/DBs, and cross-profile tray state aggregation.
- `internal/realtime/`: WebSocket primary, SSE secondary, and dynamic poll fallback subscriber.
- `internal/scanner/`: Fast `size + mtime` scanner, streaming SHA-256, and NTFS FileIndex move/rename detector.
- `internal/state/`: Pure-Go SQLite WAL schema and persistence layer (including per-space `hydration_mode`).
- `internal/transfer/`: Bounded concurrent resumable downloader/uploader with S3 `fallbackGrant` relay and token-bucket rate limiting.
- `internal/updater/`: Signed Ed25519 update feed checker and atomic self-updater.
- `internal/watcher/`: Recursive `ReadDirectoryChangesW` watcher with self-write echo suppression.
- `internal/winint/`: Win32 integrations (`GetFileInformationByHandle`, `cldapi.dll` Cloud Files On-Demand `CfConnectSyncRoot`/`FETCH_DATA`/hydrate/dehydrate/badges, `credui.dll` Windows Hello biometric/PIN verification, `kanri://` URI protocol, `App Paths`, Explorer Navigation Pane sidebar, HKCU Explorer cascading menu, HKCU Run autostart, AUMID Start Menu/Desktop shortcuts, SCM service manager, locale detection).
- `internal/winresgen/`: Pure-Go Windows PE resource compiler (`github.com/tc-hib/winres`) generating multi-size `kanri.ico` and `.syso` (`RT_GROUP_ICON`, `VERSIONINFO`, `PerMonitorV2` DPI + `longPathAware` + `asInvoker` manifest).
- `internal/winpath/`: Unicode NFC normalization, cross-platform filename pre-check, and `\\?\` extended-length path conversion.
- `frontend/`: React 19 + TypeScript + Tailwind CSS v4 + Zustand + 5-locale (`en`, `zh-Hans`, `zh-Hant`, `ja`, `ko`) floating tray UI.
- `packaging/`: NSIS (`nsis/installer.nsi`), WiX v4 Enterprise MSI (`wix/KanriDesktop.wxs`), and MSIX Sparse Package (`msix/AppxManifest.xml`).

## Dynamic Server Governance

Client behavior is governed dynamically by the `sync.clients` runtime configuration namespace in the Kanri Admin Console and projected publicly via `GET /api/v1/site/config` (`data.sync`). Local user preferences never exceed server-enforced caps:

- Authentication and access: `desktopSyncEnabled`, `allowBrowserAuth`, `authSessionTtlSeconds`, `desktopTokenExpiryDays`, `requireRegisteredClientId`.
- Sync scheduling and modes: `defaultSyncMode`, `allowAutoSync`, `autoSyncDebounceMs`, `fullScanIntervalMinutes`, `pollFallbackSeconds`, `ignoredFilenamePatterns`, `allowSelectiveSubtreePull`.
- Transfer and batching: `multipartThresholdMb`, `multipartChunkSizeMb`, `maxConcurrentUploads`, `maxConcurrentDownloads`, `maxUploadRateKbps`, `maxDownloadRateKbps`, `maxOpsPerBatch`, `planTtlMinutes`.
- Security and OS integration: `remoteWipePolicy` (`prompt` | `wipe_metadata_only` | `wipe_local_files`), `desktopMinAppVersion`, `desktopUpdateChannel`, `desktopUpdateFeedUrl`, `desktopDownloadUrl`, `allowWindowsServiceMode`, `allowExplorerIntegration`, `allowOnDemandHydration`, `defaultHydrationMode` (`full` | `on_demand`), `allowMultiAccount`, `allowWindowsHelloUnlock`, `windowsHelloCacheMinutes`.

## Development and Verification

Build and test the React UI:

```sh
cd desktop-win/frontend
pnpm install
pnpm run lint
pnpm run test
pnpm run build
```

Run Go unit and end-to-end sync engine tests and build both Windows binaries (`CGO_ENABLED=0`):

```sh
cd desktop-win
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/kanri-desktop.exe ./cmd/kanri-desktop
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/kanri-syncd.exe ./cmd/kanri-syncd
```

## Packaging and Signing

Run the pure-Go packager inside `desktop-win/` to compile binaries with embedded PE icon/version/manifest resources, optionally Authenticode-sign via `signtool.exe` (`KANRI_WIN_CERT_PFX` / `KANRI_WIN_CERT_THUMBPRINT`), build the zero-UAC one-click NSIS installer (`KanriDesktop-Setup-<version>-<arch>.exe`) and optional WiX v4 MSI when `makensis` or `wix` are available, plus portable ZIP, `SHA256SUMS`, and `desktop-update-feed-<channel>.json`:

```sh
cd desktop-win
go run ./cmd/kanri-pack -version 0.1.0-rc.19 -channel preview -arch amd64 -out dist
```

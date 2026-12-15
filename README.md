# Kanri — Knowledge and Document Repository

Kanri is a knowledge and document workspace built for teams and organizations. Underneath a plain folder-and-file surface, it provides atomic space revisions, immutable file version histories, SHA-256 content-addressable deduplication, soft-delete trash recovery, fine-grained ACLs, desktop folder synchronization, and a heterogeneous multi-store storage topology.

## Docker deployment

[Kanri v0.1.0-rc.12](https://github.com/reina0721/kanri/releases/tag/v0.1.0-rc.12) is a Linux preview for AMD64 and ARM64. Each service has a single install and upgrade command. The commands fetch prebuilt GitHub Release assets and verify their checksums.

[Backend](deploy/README.md#后端) · [Console](deploy/README.md#console) · [Web](deploy/README.md#web) · [Options and defaults](deploy/README.md#参数) · [HTTPS across hosts](deploy/README.md#跨服务器与直接-https)

Run the same command to refresh the latest preview, select `--version stable` for a stable release, or use `--version v0.1.0-rc.12` to pin a version. Keep the backend data directory across upgrades. The Console setup wizard creates the first administrator.

The [release workflow](.github/workflows/release.yml) builds and tests `main`. Tags on its history select the [release channel](deploy/README.md#发布渠道). A tag such as `v1.2.3` publishes a stable release. A tag such as `v1.2.3-rc.1` publishes a prerelease.

## Architecture

```mermaid
flowchart LR
    Web["web/\nUser Workspace + PWA"] --> Server["cmd/server\nREST API & Streaming Gates"]
    Console["console/\nAdmin Console (/identity, /dlp, /ai, /storage)"] --> Server
    Desktop["desktop-win/\nWails v3 Windows Sync Client + kanri-syncd"] --> Server
    CLI["cli/\nkanri-cli Automation Client"] --> Server
    Server --> Reg["system/storage\nTopology Registry & Routers"]
    Reg --> ConfigDB["config role\nconfig.db (SQLite / PG / Mongo)"]
    Reg --> DataDB["data & jobs roles\ndata.db (SQLite / PG / Mongo)"]
    Reg --> AuditDB["audit role\naudit.db (SQLite / PG / Mongo)"]
    Reg --> Blobs["blob role\nLocal os.Root / S3 / R2 / MinIO"]
    Reg --> CacheBus["cache & pubsub roles\nMemory / Redis / NATS"]
```

## Capabilities

- **Heterogeneous Multi-Store Topology**: Control-plane configuration (`config.db`), business data (`data.db`), and append-only audit facts (`audit.db`) start physically isolated across three pure-Go SQLite databases via `<dataDir>/topology.json` (Schema v2). Any role or individual domain can be bound to SQLite, PostgreSQL, MongoDB, Memory/Redis cache, Local/S3 blobs, or Memory/Redis/NATS pub/sub, with live probing, dry-run impact previews, and zero-restart handle switching in `/storage`.
- **Atomic Space Versioning and CAS Blobs**: Every space maintains a monotonically increasing revision log and immutable per-file version snapshots backed by atomic datastore transactions and SHA-256 Content-Addressable Storage (CAS).
- **Desktop Folder Sync**: Desktop clients scan local deltas, deduplicate by SHA-256, run pre-flight ACL and conflict checks (`plan`), and commit batches atomically into a single space revision with one-click rollback.
- **Fine-Grained ACL Engine**: Permissions apply to Space, Folder, or Single File for users, hierarchical teams, or all authenticated members—supporting 12 atomic capabilities, 7 built-in customizable presets, explicit-deny-wins, inheritance breaking (`inheritParent: false`), implicit path traversal (`traverseOnly: true`), and an Explain diagnostic endpoint.
- **Isolated Preview and Download Gates**: Preview streams (`GET /api/v1/storage/preview/{token}`) use short-lived HMAC tokens (`Cache-Control: no-store`, `Content-Disposition: inline`) cryptographically separated from download streams (`GET /api/v1/storage/download/{token}`) and desktop sync pulls.
- **Enterprise Identity, Content DLP, and Optional AI**: Supports OIDC, SAML 2.0, LDAP/AD, SCIM 2.0 directory sync, WebAuthn Passkeys, controlled external guests, OAuth 2.0 service accounts, content-level DLP and ClamAV/ICAP upload quarantine gates, and optional ACL-isolated hybrid semantic search and RAG via pure-Go HNSW or Qdrant.

## Repository Layout

- `dev-scaffold/`: [Linux Docker Compose Watch live-reload development stack](dev-scaffold/README.md) running `backend` (Go + Air), `web`, and `console` (Vite HMR) in containers with optional Gotenberg and external store profiles.
- `deploy/`: [Standalone Docker installers, five-service Dockerfiles, Compose profiles, Helm chart, and reverse-proxy templates](deploy/README.md).
- `cli/`: [Official cross-platform `kanri-cli`](cli/README.md) supporting PAT and OAuth 2.0 service-account auth, CAS-deduplicated CI publishing, KB imports, and maintenance commands.
- `backend/`: Pure-Go (`CGO_ENABLED=0`) modular backend with four-quadrant extension leaves, 6 static catalog profiles, 5 executables, architecture guard tests, and multi-store E2E tests.
- `console/`: Web management console covering bootstrap & setup wizards, employee lifecycle (registration timestamps, soft/hard delete recycle bin, optional org/department provisioning, CSV drag-drop bulk import, memorialization & 5-step offboarding), user feedback triage workbench (`/feedback`), enterprise identity federation (`/identity`), drag-and-drop org/department tree, space governance, ACL tree & Explain graph, desktop sync fleet, unified admin + workspace RBAC templates (`/rbac`), compliance & sensitivity labels, content DLP/antivirus quarantine (`/dlp`), AI engine administration (`/ai`), audit exports, capacity & GC telemetry, Office preview policy & diagnostics, cluster/probe monitoring, data maintenance, system updates, and visual multi-store topology (`/storage`).
- `web/`: End-user knowledge workspace client featuring personal workbench, implicit-traversal directory tree, strictly read-only multi-format online viewers (Markdown, PDF canvas/secure raster, image lightbox, CSV/code, Office Suite Word/Excel/PowerPoint, email `.eml`/`.msg`, EPUB) with anti-download watermark shield, inline Markdown/code editor with CodeMirror 6 Yjs-safe drag-and-drop/paste upload placeholders, AI assist and 409 conflict merge, deduplicated resumable folder/file/clipboard uploads, external KB import wizard, version semantic diff & restore, comments with CAS attachments, in-app user feedback & reply drawer, checkout locks, activity stream, trash recovery, file/folder shares, employee-picker ACL drawer with Explain diagnostics, `Ctrl+K` command palette, optional AI knowledge assistant drawer, SSO/Passkey login and Step-Up 2FA, PWA install with policy-compliant offline read-only cache, mobile responsive TOC and a11y navigation, `/auth/desktop` PKCE approval, realtime WS/SSE updates, 5-locale i18n, and dynamic runtime configuration via `GET /api/v1/site/config`.
- `desktop-win/`: [Windows desktop sync client and background daemon](desktop-win/README.md) built with Wails v3 (`CGO_ENABLED=0`), React 19 floating tray UI, SQLite WAL state, Windows Credential Manager, RFC 8252 browser PKCE login, NTFS FileIndex move detection, Files On-Demand cloud hydration, multi-account concurrent profiles, Windows Hello biometric unlock, resumable transfers, visual conflict resolution, Explorer context menu and Cloud Files badges, pure-Go `kanri-pack` NSIS/MSI/MSIX packaging, and dynamic `sync.clients` policy governance.
- `backend/docs/`:
  - [Architecture Overview](backend/docs/architecture/overview.md)
  - [Multi-Store Topology and Datastore Spec](backend/docs/specs/storage-topology-and-datastore.md)
  - [HTTP Envelope, Auth & Streaming Security Spec](backend/docs/specs/http-and-auth.md)
  - [Backend Implemented Features](backend/docs/plans/backend-features-implemented.md)
  - [Backend Unimplemented Roadmap](backend/docs/plans/backend-features-unimplemented.md)
  - [Web User Client Implemented Features](backend/docs/plans/web-features-implemented.md)
  - [Web User Client Roadmap](backend/docs/plans/web-features-unimplemented.md)
  - [Windows Desktop Client Implemented Features](backend/docs/plans/desktop-win-features-implemented.md)
  - [Windows Desktop Client Roadmap](backend/docs/plans/desktop-win-features-unimplemented.md)
  - [Web Management Console Implemented Features](backend/docs/plans/console-features-implemented.md)
  - [Web Management Console Checklist](backend/docs/plans/console-features-unimplemented.md)
  - [Known Issues](backend/docs/plans/known-issues.md)

## Quick Start

Start the Linux container live-reload stack without installing Go, Node.js, or pnpm on the host (`web` on `http://localhost:5173`, `console` on `http://localhost:5174`, `backend` on `http://localhost:30000` with three isolated SQLite files under `/data`):

```sh
cd dev-scaffold
cp .env.example .env
docker compose up --watch
```

Complete initial setup at `http://localhost:5174/setup` using the Setup Token printed in `backend` startup logs.

To run backend verification directly in Linux, WSL, or `.devcontainer/`:

```sh
cd backend
make prepare
make test-l1
make surface-check
make doccheck
make run
```

Full verification uses a dedicated MongoDB 8.0 replica set, a local `mongod` executable for the authorization fixture, and a writable PostgreSQL test database. Set `KANRI_TEST_POSTGRES_DSN` to that database before running the suite.

```sh
cd backend
make dev-db-up
export KANRI_TEST_MONGODB_URI='mongodb://127.0.0.1:27017/?replicaSet=kanri-test'
export KANRI_TEST_MONGO_URI="$KANRI_TEST_MONGODB_URI"
make verify
make release-host
make dev-db-down
```

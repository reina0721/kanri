# Kanri Backend

Pure-Go (`CGO_ENABLED=0`, Go 1.27.5) backend built on a static-assembly extension kernel (`kernel/` + `contracts/` + `extensions/` + `tools/extcatalog`) and a heterogeneous multi-store storage registry supporting SQLite, PostgreSQL, MongoDB, Memory/Redis cache, Local/S3 object storage, and Memory/Redis/NATS pub/sub.

## Docker deployment

[Install or upgrade the backend](../deploy/README.md#后端) with one command. Keep the data mount across upgrades. The setup wizard uses the address passed to `--console-url`. [Parameters and defaults](../deploy/README.md#参数) · [Release Dockerfile](../deploy/backend/Dockerfile) · [Deployment script](../deploy/backend/deploy.sh)

## Executables (`cmd/`)

| Binary | Catalog Profile | Role |
| --- | --- | --- |
| `cmd/server` | `serverfull` | Primary HTTPS API server (452 OpenAPI 3.1 endpoints) |
| `cmd/realtime-gateway` | `realtimegateway` | Stateless SSE/WS edge gateway (`space.updated`, `space.acl_changed`) |
| `cmd/async-worker` | `asyncworker` | Background worker (two-phase CAS orphan blob GC and expired Trash permanent purge) |
| `cmd/data-maintenance` | `datamaintain` | Schema index inspection, retention cleanup, and offline repair CLI |
| `cmd/system-updater` | `systemupdater` | Isolated host release-generation supervisor |

## Storage Architecture

Default zero-config startup writes `<dataDir>/topology.json` (Schema v2) isolating control-plane configuration (`config.db`), business data (`data.db`), and audit facts (`audit.db`) across three pure-Go WAL-mode SQLite databases plus `local-blobs`, `mem-cache`, and `mem-pubsub`. Global roles (`config`, `data`, `audit`, `jobs`, `cache`, `blob`, `pubsub`) and per-domain overrides (`bindings[ownerId]`) are managed through `system/storage` and `/api/v1/admin/storage/*`. See [Multi-Store Topology and Datastore Specification](docs/specs/storage-topology-and-datastore.md) and [Extension Architecture](extensions/README.md).

## Domain Modules (`extensions/domains/`)

- **`identity/*`**: `accounts` (`POST /api/v1/auth/bootstrap`, employee provisioning, sessions, Argon2id, elevated Bearer tokens), `pats` (`kr_pat_` scoped tokens), `rbac` (console role & permission assignments), `profiles`, `verification` (2FA/TOTP/email), `invitations`.
- **`org/teams`**: Hierarchical departments and project groups with cycle detection, cascading `ancestorTeamIds`, cached membership lookup, and atomic `MembershipEpoch`.
- **`storage/blobs`**: SHA-256 Content-Addressable Storage, batch dedup check, single & multipart uploads with SHA-256 verification, isolated `/storage/preview/{token}` vs `/storage/download/{token}` HMAC gates, and two-phase orphan GC.
- **`access/acl`**: 12 atomic capabilities, 7 built-in customizable presets, Space/Folder/File rule engine, Explicit Deny Wins, Break Inheritance (`inheritParent: false`), Implicit Path Traverse (`traverseOnly: true`), Explain diagnostics, `SpaceACLEpoch` invalidation, and cross-space ACL audit/revoke.
- **`library/spaces`**: Spaces, stable-ID node trees, Windows-safe naming and case-insensitive sibling collision guards, inline text editor with optimistic concurrency (`baseVersionNo`), immutable version history and Myers diffs, non-destructive restore, soft-delete Trash, share links, bookmarks, and search.
- **`sync/desktop`**: Desktop sync client registry, remote device revoke, per-space cursors, ACL-filtered manifests (excluding preview-only files), incremental delta and `aclChanged` detection, dry-run `plan` with auto-minted CAS upload grants, atomic batch `commit` with 4 conflict policies, and one-click batch rollback.
- **`preview/renderer` & `integrations/docconverter`**: Read-only multi-engine Office Suite preview (built-in pure-Go, Gotenberg v8/v9, local headless LibreOffice CLI), structured paginated spreadsheet & slide metadata APIs, version-aware rendering, sensitivity-driven secure watermarked PNG rasterization, and admin diagnostics/smoke tests.
- **`site/*` & `realtime/gateway`**: Health/readiness probes, setup wizard (`site/setup`), multi-store topology admin API (`site/storageadmin`), dynamic runtime config, audit log queries, secret inspection, system update control plane, and realtime event push.

## Common Commands

Full verification uses a writable replica set (`KANRI_TEST_MONGODB_URI` and `KANRI_TEST_MONGO_URI`), PostgreSQL (`KANRI_TEST_POSTGRES_DSN`), and a local `mongod` on `PATH` or at `KANRI_TEST_MONGOD_EXE`. Use dedicated test databases.

```sh
make prepare          # Sync workspace and regenerate/check all 6 static catalogs
make test-l1          # Fast unit tests and static architecture guards
make arch-static      # Full 53-test architecture guard suite
make surface-check    # Verify HTTP routes, OpenAPI, config, storage slots, and persisted models
make doccheck         # Verify Markdown governance, budgets, and links
make vet              # go vet across all three Go modules
make dev-db-up        # Start optional local MongoDB 8.0 replica set container (kanri-dev-mongo)
make verify           # Full verification including compat and E2E suites
make release-host     # Build all 5 static release binaries into backend/dist/
make dev-db-down      # Stop and clean up local MongoDB 8.0 container
```

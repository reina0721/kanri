# Kanri Backend

Pure Go (`CGO_ENABLED=0`, Go 1.27.4) backend powered by an explicit static-assembly extension kernel (`kernel/` + `contracts/` + `extensions/` + `tools/extcatalog`), MongoDB 8.0 replica set, and pluggable ObjectStorage (`local` disk or S3 / Cloudflare R2 / MinIO).

## Executables (`cmd/`)

| Binary | Catalog Profile | Role |
| --- | --- | --- |
| `cmd/server` | `serverfull` | Primary HTTPS API server (138 OpenAPI 3.1 endpoints) |
| `cmd/realtime-gateway` | `realtimegateway` | Stateless SSE/WS edge gateway (`space.updated`, `space.acl_changed`) |
| `cmd/async-worker` | `asyncworker` | Heavy worker (two-phase CAS orphan blob GC & expired Trash permanent purge) |
| `cmd/data-maintenance` | `datamaintain` | Index inspection, retention cleanup, and offline repair CLI |
| `cmd/system-updater` | `systemupdater` | Isolated host release-generation supervisor |

## Domain Modules (`extensions/domains/`)

- **`identity/*`**: `accounts` (first-run `POST /api/v1/auth/bootstrap`, admin employee provisioning, sessions, Argon2id), `pats` (`kr_pat_` scoped Personal Access Tokens), `rbac` (console role & path permissions with `super_admin`), `profiles` (employee directory & UI preferences), `verification` (2FA/TOTP/email), `invitations`.
- **`org/teams`**: Hierarchical company departments & project groups with cycle detection, cascading `ancestorTeamIds`, cached membership lookup, and atomic `MembershipEpoch`.
- **`storage/blobs`**: SHA-256 Content-Addressable Storage, batch instant-dedup check, single & multipart upload sessions with SHA-256 integrity verification, physically isolated `/storage/preview/{token}` vs `/storage/download/{token}` HMAC gates, and two-phase orphan GC.
- **`access/acl`**: 12 atomic capabilities, 7 built-in customizable presets, Space/Folder/File rule engine, Explicit Deny Wins, Break Inheritance (`inheritParent: false`), Implicit Path Traverse (`traverseOnly: true`), Explain diagnostics, `SpaceACLEpoch` invalidation, and employee cross-space ACL audit/offboarding revoke.
- **`library/spaces`**: Spaces, stable-ID hierarchical node trees, Windows-safe naming & case-insensitive sibling collision guards, inline text editor with optimistic concurrency (`baseVersionNo`), immutable version history & Myers line diffs, non-destructive version restore, soft-delete Trash & 1-click restore, password/expiry-protected share links, bookmarks, search, and transactional sync engine.
- **`sync/desktop`**: Desktop sync client registry, remote device unlink/revoke, per-space sync cursors, ACL-filtered manifests (excluding preview-only files), incremental delta + `aclChanged` detection, pre-flight dry-run plan with auto-minted CAS upload grants, atomic single-revision batch commit with 4 conflict policies, and one-click batch rollback.
- **`site/*` & `realtime/gateway`**: Health/readiness probes, runtime config, audit log query, secret rotation, system update control plane, and realtime event push.

## Common Commands

```bash
make prepare          # Sync workspace & regenerate/check all 6 static catalogs
make test-l1          # Fast unit tests + static architecture guards
make arch-static      # Full 44-test architecture guard suite
make vet              # go vet across all modules
make dev-db-up        # Start local MongoDB 8.0 replica set container (kanri-dev-mongo)
make verify           # Full verification including MongoDB 8.0 compat & E2E tests
make release-host     # Build all 5 static release binaries into backend/dist/
make dev-db-down      # Stop and clean up local MongoDB 8.0 container
```

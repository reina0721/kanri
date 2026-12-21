# ADR: Data Mobility Reliability, Storage & Identity Security Hardening, and OpenAPI Contract Fidelity

Status: implemented

## Problem

Production user feedback and a full-stack audit across the backend, Web client, Admin Console, and container delivery layer exposed five systemic fault classes:

1. **Storage & Data Mobility Correctness**:
   - `pgdriver` truncated index names without collision-resistant hashes, did not strip `\u0000` inside JSON strings, and built typed JSONB expression indexes without `jsonb_typeof` guards.
   - `storageadmin` datastore migration ran full `Prepare` (including indexes) before bulk copy, lacked real keyset resume and live write capture/write-fence during online cutover, included `storage_mobility_jobs` in copies, omitted `avatars/` and `previews/`, and allowed `ctx.Err()` interruptions to appear completed.
   - `system/dependency` rejected re-opening the same named S3/Redis dependency during store reconfiguration (`duplicate dependency operation`), `observedTransport` masked `*http.Transport` cloning in `s3driver`, and `observedBlobStore` hid `PartUploader`/`Mover`.
   - `blobs` did not fall back to `blob_placements` during reads across multi-pool layouts, and single-shot relay uploads re-downloaded S3 objects to compute SHA-256.
2. **Identity, Federation, Passkeys, and Authorization Invariants**:
   - `ChangePassword` unconditionally required an email verification code even without MFA or mail delivery; `security.login` lacked policy knobs for password-change verification.
   - SAML assertions, OIDC nonces, LDAP StartTLS/SSRF checks, `federation_guests` ACL/MFA enforcement, `Passkey` RPID/Origin derivation, `SessionStepUpGranter` session binding, and `IsScopedToken()` enforcement on OAuth service accounts had gaps.
   - `spaces` delete/batch-delete/purge paths checked only root-node ACL/retention/lock constraints instead of full subtrees.
3. **Preview, Upload, and Static Asset Delivery**:
   - Nginx containers lacked `.mjs` MIME mapping and immutable/404 handling for `/static/`, causing SPA HTML fallback to break `pdfjs-dist` worker dynamic imports; Web uploads hashed hundreds of files synchronously without cancellation or transient retry.
   - `docconverter` relied strictly on extensions rather than magic-byte sniffing for `.doc`/`.xls`/`.et` files and passed raw filenames into Gotenberg multipart forms.
4. **Multi-Profile Parity, Outbox/Backup Durability, and Observability**:
   - `asyncworker`, `realtimegateway`, and `datamaintain` omitted critical workers, channel authorizers, and storage descriptors; `system/maintenance` lacked scheduled backup execution, encrypted backup archives, and an offline `cmd/data-maintenance restore` workflow.
   - `domainevents` outbox lacked profile-scoped listener filtering and lease heartbeats; `system/observability` rejected internal Docker/K8s HTTP OTLP endpoints and ignored dynamic sample-ratio updates.
5. **OpenAPI & Console Contract Drift**:
   - Numerous mutating endpoints lacked OpenAPI `requestBody` schemas, allowing frontend DTO drift (`/feedback` KPI summary, `/storage` mobility statuses/capabilities, `/system`, `/teams`, `/sync-clients`, `/users`, `/rbac`) and missing UI permission gates.

## Decision

1. **Upgrade Storage, Transport, Dependency, and Mobility Foundations**:
   - Add `ReusableFactory` (`OpenOrReuse`) and `OpenReusable` in `contracts/infra/dependency` and `system/dependency`, adopted by S3, Redis Cache, and Redis/NATS PubSub drivers.
   - Add `Unwrap()`/`CloneTransport` on `outboundhttp` `observedTransport` and preserve `PartUploader`/`Mover` on `observedBlobStore`; replicate `CompleteMultipart` in `blobHandle` under `syncWrite`.
   - Extend `storage.DomainDescriptor` with `EnsureTablesOnly`/`EnsureIndexesOnly`, add monotonic `TopologyDocument.Revision` with `storage:topology-changed` mirror sync across all mutations, and introduce `DatastoreCaptureCoordinator` (`BeginDatastoreCapture` + `AcquireWriteFence`) with zero steady-state overhead when inactive.
   - Harden `pgdriver` (`safePGIndexName`, `marshalPGJSON` `\u0000` stripping, `jsonb_typeof` guards) and upgrade `storageadmin` mobility jobs with `storage_mobility_jobs` exclusion, tables-before-copy / indexes-after-copy, JSON keyset resume, live capture + write-fence cutover, `avatars/` + `previews/` migration, `can*` capability flags, and honest `blob_bitrot_scrub` progress/failure semantics.
   - Add `blob_placements` read fallback and single-shot inline SHA-256 verification in `blobs`.
2. **Enforce Identity, Subtree Authorization, and Scoped-Token Invariants**:
   - Add `security.login.requireEmailVerificationOnPasswordChange` (default `false`) and `requireMfaOnPasswordChange` (default `true`), projected via `/api/v1/site/config`; enforce `ValidatePasswordPolicy` unconditionally and return distinct localized error codes (`accounts.totp_code_required`, `accounts.verification_code_required`, `accounts.password_unchanged`).
   - Harden SAML (fail-closed cert, `NotInAudience`, replay guard), OIDC (non-empty nonce), LDAP (StartTLS `ServerName`, timeout, SSRF check), `federation` secret envelope encryption, `federation_guests` (validated spaces, `"user"` role, `RequireMFA`), `passkeys` (host/publicBaseUrl RPID derivation, full lifecycle checks, session-bound `IssueSessionStepUpGrant`), and replace `AuthPAT` checks with `IsScopedToken()` across all 14 domains.
   - Enforce fail-closed subtree ACL/retention/lock validation on `DeleteNode`, `BatchDeleteNodes`, and `PurgeTrashNode`.
3. **Harden Preview, Upload, and Container Static Asset Delivery**:
   - Add `.mjs` MIME and `/static/` `try_files $uri =404` + `immutable` caching (`no-store` on `/index.html` and service worker scripts) in `deploygen` templates and `deploy/proxy/nginx.conf`; emit PDF.js worker via Vite `?worker&url`.
   - Add magic-byte sniffing, GB18030/HTML/XML `.doc`/`.xls`/`.et` handling, safe Gotenberg filenames, and structured 422/502/504 error mappings in `docconverter` and `preview/renderer`.
   - Upgrade Web uploads with pooled `hash-wasm`, `<=400` chunked `checkBlobs`, streaming 25-file micro-batches with batch/task `AbortController`, transient retries, virtualized `UploadQueuePanel`, and `<=200` chunked batch delete/purge.
4. **Restore Multi-Profile Parity, Encrypted Backups, Offline Restore, and Outbox/OTel Reliability**:
   - Move `compliance.report-contributors@1` and `realtime.drain@1` contributions from `store` units to `http` units on `acl`, `dlp`, and `locks` so `asyncworker` and `realtimegateway` compose cleanly without orphan contributions; align `asyncworker`, `realtimegateway`, and `datamaintain` profiles.
   - Wire `secrets.envelope@1` into `system.maintenance.service`, add scheduled backup worker (`backup.scheduled`), chunked AES-256-GCM backup encryption, `Streaming: true` routes, and offline `cmd/data-maintenance restore` handled inside `system.maintenance`.
   - Add `ProfileScope`/`ExpectedListeners` and lease heartbeats to `domainevents`, dynamic atomic `sampleRatio` and internal HTTP OTLP collector allowlisting in `system/observability`, and delegated namespace permissions in `runtimeconfig`.
5. **Enforce OpenAPI Fidelity and Synchronize Admin Console**:
   - Backfill typed `requestBody` and response schemas across all audited domain `openapi.yaml` specs and enforce non-empty `requestBody` schemas plus a monotonically shrinking baseline in `tests/arch/openapi_fidelity_test.go`.
   - Align Console DTOs, RBAC write gates, `ConfirmDialog` guards, honest loading/error states, URL `validateSearch` sync, 5-locale parity, lazy locale chunks, and bundle splitting; remove unused template code.

## Alternatives considered

- **External CDC (Debezium / logical replication slots) for online datastore migration**: Rejected because Kanri supports heterogeneous SQLite, PostgreSQL, and MongoDB combinations without requiring superuser replication privileges or sidecar daemons; an in-process `DatastoreCaptureCoordinator` hook on `dsHandle` has zero steady-state overhead when inactive and works uniformly across all three engines.
- **Adding a standalone `restore` binary outside `cmd/data-maintenance`**: Rejected to keep the 5-binary deployment matrix (`server`, `async-worker`, `realtime-gateway`, `data-maintenance`, `system-updater`) unchanged and preserve thin-entrypoint architecture boundaries.
- **Vendoring OTLP metric push (`otlpmetrichttp`) immediately**: Deferred to avoid breaking offline reproducible builds where the upstream Go module is absent from the local module cache; Prometheus `/metrics` continues to provide full metric scraping.

## Consequences

- Zero breaking contract changes (`surfacecheck`: 0 breaking, 21 additive/compatible changes recorded to `surface-lock.json`).
- All 6 backend catalog profiles (`serverfull`, `asyncworker`, `realtimegateway`, `datamaintain`, `minimal`, `systemupdater`) pass `extcatalog check` and all 5 CLI/server binaries compile cleanly.
- New mutating HTTP routes cannot land without concrete OpenAPI `requestBody` schemas, preventing frontend/backend DTO drift at CI time.
- OTLP metric push (`otlpmetrichttp`) remains documented as Prometheus `/metrics` + OTLP trace export until the upstream module is added to the offline cache.

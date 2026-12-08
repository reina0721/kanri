# Kanri HTTP Envelope, Authentication & Streaming Security Specification

## 1. JSON Envelopes & Localization

- **Success Envelope**:
  ```json
  { "data": { ... }, "meta": { "page": { "page": 1, "pageSize": 20, "total": 42, "hasMore": true } } }
  ```
- **Error Envelope**:
  ```json
  { "error": { "code": "spaces.conflict", "message": "Localized message", "params": { ... }, "requestId": "..." } }
  ```
- **5 Mandatory Locales**: Every domain leaf ships complete, parity-checked catalogs in `en`, `zh-Hans`, `zh-Hant`, `ja`, and `ko`, negotiated via `Accept-Language` with `Content-Language` and `Vary: Accept-Language` response headers.

## 2. Authentication Modes

1. **Browser Session Cookie (`kanri_session`)**: `HttpOnly`, `Secure`, `SameSite=Lax` opaque session cookie for Web Client & Web Console. Mutating requests enforce Origin/CSRF validation.
2. **Personal Access Token (`Authorization: Bearer kr_pat_...`)**: Scoped token designed for the Windows Desktop Client and automation.
   - Available scopes: `profile:read`, `spaces:read`, `files:preview`, `files:download`, `files:write`, `files:delete`, `history:restore`, `sync:pull`, `sync:push`, `acl:manage`.
   - Security boundary: PAT principals NEVER inherit platform super-admin ACL override privileges (`admin.spaces.override-acl`), ensuring compromised desktop tokens remain bounded strictly by explicit ACLs and PAT scopes.
3. **First-Run Bootstrap**: `GET /api/v1/auth/bootstrap/status` reports initialization state (`{ bootstrapped }`). When the `accounts` datastore has zero accounts, `POST /api/v1/auth/bootstrap` creates the initial `super_admin` account and signs it in. Subsequent calls permanently return `409 Conflict`.
4. **Elevated Administrative Bearer Session (`POST /api/v1/auth/elevated-bearer`)**: High-privilege operations (`system-update` mutations, `audit-logs`, `secrets`, `POST /api/v1/admin/mail/test`, `POST /api/v1/admin/maintenance/apply`, runtime infrastructure reconfiguration, and storage topology probe/store/binding mutations under `/api/v1/admin/storage/*` requiring `admin.storage.write`) enforce `RequireBearerOnly`, rejecting ambient cookies and PAT tokens and resolving tokens directly against primary session storage (`ResolveSessionDirect`) with uncached RBAC permission checks. Read-only inspections (`GET /api/v1/admin/storage/topology`, `GET /api/v1/admin/storage/drivers`, `GET /api/v1/admin/storage/gc-stats`, `/api/v1/admin/cluster/*`, `/api/v1/admin/jobs*`, and maintenance `targets`/`reports`/`inspect`/`plan`/`verify`/`retention`) use standard RBAC session or Bearer auth. An authenticated interactive session mints a short-lived (15-minute) opaque session Bearer token by re-verifying the current password; the token is returned once with `Cache-Control: no-store` and never written to cookies. Current caller effective RBAC permissions are exposed via `GET /api/v1/me/permissions`.

Storage topology, driver contracts, and live store-switching API semantics are specified in [Multi-Store Topology and Datastore Specification](storage-topology-and-datastore.md).

## 3. Physically Isolated Preview vs. Download Gates

- **`POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/preview-session`**: Requires `preview` capability (`files:preview` scope). Mints a short-lived HMAC-SHA256 token bound exclusively to `action=preview`, `sha256`, `accountId`, and interpolated viewer watermark text (`{userName}`, `{uid}`, `{email}`, `{date}`, `{timestamp}`, `{spaceName}`, `{fileName}`).
  - Served ONLY by `GET /api/v1/storage/preview/{token}` with `Content-Disposition: inline`, `Cache-Control: private, no-store, max-age=0`, `X-Content-Type-Options: nosniff`.
  - When `docpreview.converter@1` is enabled, binary Office documents convert to inline PDF and watermarked PDFs receive server-side dynamic watermarks (`X-Kanri-Watermarked: true`); Markdown and plain-text files stream natively for inline web viewers.
  - Attempting to replay a `preview` token against `/api/v1/storage/download/{token}` is cryptographically rejected with `403 Forbidden`.
- **`POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/download-session`**: Requires `download` capability (`files:download` scope), passes DLP download IP evaluation (`dlp.evaluator@1.CheckDownloadIP`), and enforces Step-up 2FA when required by global `security.dlp` or directory `acl_node_policies`. Mints a token bound exclusively to `action=download` and any node-level `allowedCidrs`.
  - Served ONLY by `GET /api/v1/storage/download/{token}` with stream-time IP re-verification, `Content-Disposition: attachment`, strong `ETag`, and HTTP `Range` support.

## 4. DLP Step-Up 2FA, Public Configuration, Shares, Realtime & Outbound SSRF Controls

- **Step-Up 2FA (`domains/access/dlp`)**: Sensitive downloads and ACL mutations verify a short-lived step-up grant (`GET /api/v1/security/dlp/status`), obtained by verifying either a replay-protected TOTP code (`LastUsedStep`) or a one-time email challenge via `POST /api/v1/security/step-up/email-code` and `POST /api/v1/security/step-up/verify`.
- **Allowlisted Public Runtime Configuration (`GET /api/v1/site/config`)**: Exposes non-sensitive, read-only runtime projections (`branding`, `portal`, `auth`, `storage`, `pats`, `preview`, `realtime`, `features`) so `web/` and `console/` adapt dynamically without hardcoding policy thresholds. Credentials, SMTP secrets, signing keys, and internal CIDRs are never projected.
- **Controlled File & Folder Shares (`domains/library/spaces`)**: `GET /api/v1/shares/{token}` performs a side-effect-free peek returning share metadata (`requiresAuth`, `hasPassword`, `expired`, `kind`, `mode`) without incrementing view counters. `POST /api/v1/shares/{token}/access`, `POST /api/v1/shares/{token}/tree`, and `POST /api/v1/shares/{token}/nodes/{nodeId}/access` enforce link scope (`internal` vs `public`, gated by `site.portal.allowPublicShares`), passcode verification, expiry, view limits, preview-only vs download isolation, and server-interpolated watermark text.
- **Resumable Multipart Uploads (`domains/storage/blobs`)**: `GET /api/v1/storage/uploads/{uploadId}` and `POST /api/v1/storage/uploads/{uploadId}/parts/{partNumber}/ack` allow clients to persist and resume part-level progress across transient network failures before final SHA-256 verification and commit.
- **Fail-Closed Realtime Subscriptions (`domains/realtime/gateway`)**: WebSocket (`GET /api/v1/realtime/ws`) and SSE (`GET /api/v1/realtime/sse`, `Streaming: true` with per-connection write deadline cleared) are mounted on the primary HTTP transport with graceful shutdown drain (`Quiesce`). Tickets (`POST /api/v1/realtime/tickets`) and Yjs collaborative sessions (`POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/session`) are single-use and short-lived. Any non-user channel prefix without a registered `realtime.channel-authorizers@1` handler is denied by default.
- **Outbound HTTP Policy**: Webhooks, external preview converters, external search backends, and mobile push gateways route exclusively through `outboundhttp.safe-client@1`, blocking private/loopback/link-local addresses unless explicitly matched by console-configured `allowedInternalCidrs`.


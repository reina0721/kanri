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
3. **First-Run Bootstrap**: When the database has zero accounts, `POST /api/v1/auth/bootstrap` creates the initial `super_admin` account and signs it in. Subsequent calls permanently return `409 Conflict`.
4. **Elevated Administrative Bearer Session (`POST /api/v1/auth/elevated-bearer`)**: High-privilege operations (`system-update` mutations, `audit-logs`, `secrets`, runtime infrastructure reconfiguration) enforce `RequireBearerOnly`, rejecting ambient cookies and PAT tokens and resolving tokens directly against primary session storage (`ResolveSessionDirect`) with uncached RBAC permission checks. An authenticated interactive session mints a short-lived (15-minute) opaque session Bearer token by re-verifying the current password; the token is returned once with `Cache-Control: no-store` and never written to cookies.

## 3. Physically Isolated Preview vs. Download Gates

- **`POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/preview-session`**: Requires `preview` capability (`files:preview` scope). Mints a short-lived HMAC-SHA256 token bound exclusively to `action=preview`, `sha256`, `accountId`, and optional watermark text.
  - Served ONLY by `GET /api/v1/storage/preview/{token}` with `Content-Disposition: inline`, `Cache-Control: private, no-store, max-age=0`, `X-Content-Type-Options: nosniff`.
  - Attempting to replay a `preview` token against `/api/v1/storage/download/{token}` is cryptographically rejected with `403 Forbidden`.
- **`POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/download-session`**: Requires `download` capability (`files:download` scope). Mints a token bound exclusively to `action=download`.
  - Served ONLY by `GET /api/v1/storage/download/{token}` with `Content-Disposition: attachment`, strong `ETag`, and HTTP `Range` support for resumable desktop/web downloads.

# ADR: User Governance Evolution — Bulk Lifecycle, Pre-Delete Impact, Asset Handover, Forced Password Rotation, and Security Hardening

Status: implemented

## Problem

Auditing Kanri's user governance pipeline across `backend/`, `console/`, and `web/` exposed security gaps, an O(N) directory scaling cliff, and missing operational lifecycle primitives:

1. **Privilege Escalation, Restriction Bypass & State Hygiene**:
   - Single-user role assignment (`PUT /api/v1/admin/rbac/users/{uid}/roles`) bypassed non-`super_admin` escalation checks, self-demotion guards, and last-`super_admin` protection that existed only on the bulk endpoint.
   - Single-user `SetRestriction` did not block self-banning, banning `super_admin` accounts by non-super-admins, or mutating frozen (`soft_deleted`/`memorialized`/`anonymized`) accounts.
   - Password reset, email change, factor reset, and elevated-bearer issuance did not consistently block `soft_deleted` targets, and `AdminCreateUser` lacked compensating cleanup for seeded profiles on post-transaction team assignment failure.
   - `profiles` default `/api/v1/admin/users` listing issued `MatchAccountIDs("non_deleted")` into an unbounded `IN(...)` clause (O(N) degradation at 100k+ accounts), and `uid:<uid>` cache eviction missed mutations on several lifecycle transitions.
2. **Incomplete Bulk Lifecycle & Recycle Bin Operations**:
   - Administrators lacked bulk restore, Sudo-protected bulk hard delete (`bulk-purge`), recycle-bin retention summaries, one-click expired-account purging, and cross-domain pre-delete impact inspection (`ownedSpaces`, `ownedNodes`, `activeShares`, `teams`, `pats`, `syncClients`, `locks`, Legal Hold, last `super_admin`).
3. **Missing Enterprise Handover & Identity Operations**:
   - No atomic space/document asset handover existed before employee offboarding or purge (`transfer-owner`, `transfer-assets`), no admin email change endpoint, no bulk team membership endpoint, no forced first-login/post-reset password rotation (`mustChangePassword` + `passwordMaxAgeDays`), and no soft-delete share revocation toggle.
4. **Console & Web Cross-End Gaps**:
   - Console `/users` lacked URL-persisted filters/sorting, team/role/date-range filters, Recycle Bin summary banner and countdown columns, context-aware bulk bars, actionable partial-failure result dialogs, RBAC button gating, and live detail-drawer re-fetching.
   - Web `SettingsPage` mislabeled `Team.kind === 'organization'` as `'group'`, `LoginForm` did not handle `403 accounts.password_change_required`, account-status error codes lacked explicit localized mappings, and mid-session 401/`auth.account_deleted` responses did not proactively clear stale client state.

## Decision

1. **Phase 0 Security & Scaling Hardening (`rbac`, `accounts`, `profiles`)**:
   - Added `SetUserRolesGuarded` (`ActorAccountID`, `ActorIsSuperAdmin`) in `domains/identity/rbac` and enforced identical escalation (`403 rbac.role_escalation_forbidden`), self-demotion (`409 rbac.cannot_demote_self`), and last-`super_admin` (`409 rbac.last_super_admin`) invariants across both single and bulk role mutations.
   - Hardened `SetRestriction`, password reset, email change, factor reset, elevated-bearer issuance, `confirmUsername` fallback, `uid:<uid>` cache invalidation, and `CleanupSeededProfile` compensation in `accounts` and `profiles`.
   - Replaced O(N) `MatchAccountIDs("non_deleted")` in `profiles` with O(deleted) `ExcludedDeletedAccountIDs` (`Nin("UUID", ...)`) backed by `idx_user_auths_lifecycle_deleted_at`, and added multikey `idx_user_auths_roles` and `idx_spaces_owner`.

2. **Contracts & Hot-Reloaded Policy Expansion (`contracts/infra/content`, `security.login`)**:
   - Extended `contracts/infra/content.CleanupHook` with optional `InspectImpact(ctx, accountID) (AccountImpact, error)` implemented across `spaces`, `teams`, `pats`, `sync/desktop`, and `locks`.
   - Added 5 hot-reloaded `security.login` runtime config keys: `adminBatchPurgeMaxUsers` (default `50`), `softDeleteRevokeUserShares` (default `true`), `requirePasswordChangeOnAdminCreate` (default `true`), `requirePasswordChangeOnAdminReset` (default `true`), and `passwordMaxAgeDays` (default `0`).

3. **Bulk Lifecycle, Recycle Bin, Impact, Handover, Email & Forced Password Change APIs**:
   - Added 8 endpoints in `accounts`, `teams`, and `spaces`:
     - `POST /api/v1/admin/users/bulk-restore` (`admin.users.delete`)
     - `POST /api/v1/admin/users/bulk-purge` (`admin.users.purge` + `RequireBearerOnly`, requires `PURGE <N>`)
     - `GET /api/v1/admin/users/recycle-bin/summary` (`admin.users.read`)
     - `POST /api/v1/admin/users/recycle-bin/purge-expired` (`admin.users.purge` + `RequireBearerOnly`, requires `PURGE EXPIRED`)
     - `GET /api/v1/admin/users/{uid}/delete-impact` and `POST /api/v1/admin/users/delete-impact` (`admin.users.read`)
     - `PATCH /api/v1/admin/users/{uid}/email` (`admin.users.write` + `RequireBearerOnly`)
     - `POST /api/v1/auth/password-change-required` (consumes single-use `pwd_` token returned with `403 accounts.password_change_required`)
     - `POST /api/v1/admin/teams/users/bulk` (`admin.teams.write`)
     - `POST /api/v1/admin/spaces/{spaceId}/transfer-owner` and `POST /api/v1/admin/users/{accountId}/transfer-assets` (`admin.spaces.write`, invoking `acl.lifecycle@1.TransferSpaceOwner`)
   - Extended `GET /api/v1/admin/users` and `GET /api/v1/admin/users/export` (unified 16-column formula-safe CSV) with `teamId`, `includeSubteams`, `role`, `department`, and `sortBy` (`uid`, `createdAt`, `username`, `deletedAt`, `scheduledPurgeAt`), and wired `spaces` `OnSoftDelete` share revocation.
   - Regenerated `catalog/serverfull`, `surface-lock.json` (550 routes, 147 models, 33 descriptors, 43 config units), and both TypeScript OpenAPI clients.

4. **Console & Web Cross-End Synchronization (`console/`, `web/`)**:
   - Overhauled Console `/users` with TanStack Router `validateSearch` URL state, Team/Subteam/Role/DateRange filters, `RecycleBinBanner` + Expired Purge Sudo dialog, Recycle Bin countdown columns, context-aware Sticky Bulk Bar (Bulk Restore, Sudo Bulk Purge with `DeleteImpactCard` + `PURGE <N>`, Bulk Assign Teams, Bulk Mute/Unmute with duration), actionable `BulkOpResultDialog` with "Select Failed Rows to Retry", live `UserDetailSheet` (`Change Email`, CSPRNG generator + `mustChangePassword`, single-session revoke, `TransferAssetsDialog`, inline `DeleteImpactCard`), `p-limit(5)` CSV import with masked password on failed-row export, enhanced `OffboardDialog` (impact preview, optional handover, optional soft-delete, retry failed steps), full RBAC button gating, Radix `Select`/`Checkbox`/`DropdownMenu`, and inline forced-password-change on Console sign-in.
   - Updated Web `Team.kind` and `SettingsPage` (`organization` badge), added inline forced-password-change UI in `LoginForm`, mapped 6 account-governance error codes across all 5 locales, and added a mid-session 401/`auth.account_deleted` cleanup guard in `client.ts` + `session.ts`.

## Alternatives considered

- **Running Bulk Purge as an Asynchronous Background Job Only**: Rejected for batches up to `adminBatchPurgeMaxUsers` (default 50) because administrators need immediate per-UID success/failure feedback (e.g., which accounts were blocked by Legal Hold or last-`super_admin` guards) to take corrective action synchronously via `BulkOpResultDialog`. Oversized batches are bounded by `adminBatchPurgeMaxUsers` and expired cleanups remain supported both interactively and via `accounts.deactivation-sweep`.
- **Transferring Space Ownership Only in `spaces` Without Updating `acl`**: Rejected because `acl` maintains explicit owner rules; adding `TransferSpaceOwner` to `acl.lifecycle@1` keeps space metadata and ACL capabilities consistent within the same handover flow.

## Consequences

- **Benefits**: Closes single-user privilege-escalation and soft-deleted-account gaps, eliminates the O(N) `/admin/users` scaling cliff, provides complete Recycle Bin + pre-delete impact + asset handover + forced password rotation workflows across all three ends, and ensures every limit/toggle is dynamically configurable under `security.login`.
- **Enforcing Guards**: Verified via backend `arch-static`, `surface-check`, `doccheck`, `vet`, domain unit tests (`rbac`, `accounts`, `profiles`, `teams`, `acl`, `spaces`, `pats`, `sync/desktop`, `locks`), and full-stack embedded SQLite E2E (`TestAdminUserProvisioningEmbedded`); Console `api:check`, `test:i18n` (2,353 keys × 5 locales), `lint`, Playwright browser tests (88 tests), and `build`; and Web `api:check`, `site-config:check`, `test:i18n` (1,401 keys × 5 locales), `lint`, Vitest (173 tests), and PWA `build`.

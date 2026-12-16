# ADR: Organization Hierarchy Governance, Unified Team-Bound RBAC, Scoped Delegation, and Reporting Lines

Status: implemented

## Problem

Auditing Kanri's organization tree (`domains/org/teams`), platform/workspace authorization (`domains/identity/rbac`), identity directory sync (`domains/identity/federation`), fine-grained ACL (`domains/access/acl`), admin user views (`domains/identity/profiles`), approvals (`domains/library/approvals`), and Admin Console exposed both structural capability gaps and real production defects:

1. **Production Bugs Found in Real Code**:
   - `domains/identity/federation` invoked destructive `SyncExternalMembers(ctx, tid, []string{acc.AccountID}, ...)` on every SSO/LDAP login, wiping all peer members from synced departments/groups, and passed invalid `kind: "team"` instead of `"group"`.
   - `domains/org/teams` member mutation handlers lacked rank dominance (`owner > manager > member`) and top-down hierarchy checks: a team `manager` could promote themselves to `owner` or remove an `owner`, while a parent department `owner` could not manage child teams.
   - `domains/identity/rbac` `UpdateRole` wrote `"category"`, `"color"`, and `"description"` instead of the actual `ds` field names (`"roleType"`, `"roleColor"`, `"roleDescription"`), silently losing metadata updates, and role renames did not update `user_auths.roles` mirrors.
   - Deleting a team left orphaned `acl_rules` (`principalKind="team"`) and `rbac_team_role_bindings` without blast-radius inspection or cascading cleanup.
   - Console `/teams` mislabeled `kind === "organization"` as `"group"` in the detail header, rendered existing members as raw account UUIDs, used unstyled HTML `<select>`/`<input type="checkbox">`, and only searched `accountId`/`role`.
2. **Architectural & Governance Gaps**:
   - Teams/departments were disconnected from RBAC: administrators had to assign roles user-by-user with no Team-to-Role bindings, no Role-to-Role inheritance DAG, no scoped delegation (`team` / `managed_teams` / `subordinates`), no Organization Safety Ceilings (Org SCP explicit deny), no Separation of Duties (SoD) policy, no temporary expiring grants, and no unified RBAC Explain provenance diagnostics.
   - Organization nodes lacked an explicit department `leadAccountId` and separate HR reporting lines (`org_reporting_lines`), preventing org-aware approval routing (`direct_manager`, `department_owner`) and superior escalation.

## Decision

1. **Zero-Cycle Four-Quadrant Foundation & Runtime Configuration**:
   - Added passive cleanup slot `teams.cleanup@1` in `contracts/infra/content/team_cleanup.go` (`TeamImpact`, `TeamCleanupHook`, `TeamCleanupSink`) contributed by `domains.rbac.team-cleanup` and `domains.acl.team-cleanup` and consumed by `domains.teams.http` (`afterContributors: true`).
   - Added two console-editable dynamic runtime configuration namespaces with zero hardcoded policy limits:
     - `org.teams` (`maxHierarchyDepth`, `maxReportingDepth`, `maxBatchMembers`, `allowTeamManagerSelfService`, `inheritManagementToSubteams`, `ancestorManagerCanManageSubteams`, `protectLastTeamOwner`, `defaultMemberRole`).
     - `security.rbac` (`cacheTtlSeconds`, `maxBulkRoleUsers`, `maxRoleInheritanceDepth`, `maxTeamBindingsPerTeam`, `allowSuperAdminTeamBinding`, `blockTeamManagerOnRoleBoundTeams`, `enforceDelegationSuperset`, `requireElevatedBearerForRbacMutations`, `revokeSessionsOnRoleDemotion`, `expiredGrantCleanupIntervalHours`, `sodEnforcementMode`, `mutuallyExclusiveRolePairs`).
   - Adopted `github.com/gobwas/glob` (MIT, pure Go, zero transitive dependencies) for hierarchical wildcard permission and Org SCP pattern matching while retaining Kanri's vendor-neutral `datastore.Store` neutrality across SQLite, PostgreSQL, and MongoDB.

2. **Organization Hierarchy Dominance & Reporting Lines (`domains/org/teams`)**:
   - Implemented strict intra-team rank dominance (`owner > manager > member`), top-down ancestor authority inheritance, last-owner protection, `leadAccountId`, and `deniedRbacPermissions` (Org SCP) on `org_teams`.
   - Added `org_reporting_lines` collection (`managerAccountId`, precomputed `ancestorManagerIds`, `primaryTeamId`) with O(1) cycle/depth validation, descendant cascade updates, and admin endpoints `GET/PUT /api/v1/admin/users/{accountId}/reporting-line`, `GET /api/v1/admin/users/{accountId}/subordinates`, and `POST /api/v1/admin/users/{accountId}/transfer-reports`.
   - Added `GET /api/v1/admin/teams/{teamId}/delete-impact`, hydrated member listings with `includeSubteams` and name/email search, wired `rbac.team-guard@1` to prevent privilege escalation on role-bound teams, and published `teams:membership-invalidated` cross-replica cache eviction events.

3. **Unified RBAC Engine, Team-Role Bindings & Explain (`domains/identity/rbac`)**:
   - Fixed `UpdateRole` `ds`-tag persistence and atomic rename propagation across `rbac_role_assignments`, `rbac_team_role_bindings`, and `user_auths.roles`.
   - Added Role-to-Role DAG inheritance (`parentRoleIds`) with cycle/depth validation and `ErrRoleInherited` delete protection, plus `rbac_team_role_bindings` (`includeSubteams`, `memberRoles`, 4-mode `scopeKind`: `global`/`team`/`managed_teams`/`subordinates`, `expiresAt`, `note`) and `ScopeResolver` on `rbac.path@1`.
   - Enforced Org SCP explicit-deny-wins evaluation, SoD conflict evaluation (`off`/`warn`/`block`), delegation superset guards, `rbac.team-guard@1`, cross-replica invalidation on `teams:membership-invalidated`, `rbac.expired-grants-cleanup` scheduled worker, and 8 new endpoints (`GET /api/v1/admin/rbac/templates`, `GET /api/v1/admin/rbac/roles/{roleId}/assignments`, `/api/v1/admin/rbac/team-bindings*`, `GET /api/v1/admin/teams/{teamId}/roles`, `GET /api/v1/admin/users/{uid}/rbac-effective`).

4. **Cross-Domain Synchronization & Console Overhaul**:
   - `domains/identity/federation`: Switched SSO/LDAP login team sync to additive `EnsureExternalMember` with valid `kind: "group"`, and added SCIM 2.0 `urn:ietf:params:scim:schemas:extension:enterprise:2.0:User` manager synchronization (`SyncReportingManager`).
   - `domains/access/acl`: Added `domains.acl.team-cleanup` (`teams.cleanup@1`) with transactional space epoch bumps and `GET /api/v1/admin/teams/{teamId}/acl-summary`.
   - `domains/identity/profiles`: Wired optional `rbac.user-roles@1` (`BatchEffectiveRoles`) and `rbac.path@1` (`ScopeResolver`) to hydrate `inheritedRoles`, `effectiveRoles`, `managerAccountId`, and `primaryTeamId` without N+1 queries and enforce scoped admin boundaries.
   - `domains/library/approvals`: Added org-aware `approverMode` (`explicit` / `direct_manager` / `department_owner`) and `escalateToSuperior` stage routing using `teams.membership@1` with self-approval fallback up the org hierarchy.
   - Console (`console/`): Upgraded `/teams` (searchable collapsible tree, `organization` badge fix, hydrated member rows + `includeSubteams`, 4 tabs including RBAC bindings + Org SCP editor + Reporting/Lead + ACL summary, Delete Impact dialog), `/rbac` (4 tabs: Roles with backend templates/inheritance/counts/reverse-lookup sheet, Team Bindings matrix, Permissions, and RBAC Explain diagnostics, plus conditional `ElevatedBearerBar`), `/users` (reporting line editor, subordinates, transfer direct reports, direct vs inherited roles + Explain link, `directReports`/`leadTeams` in `DeleteImpactCard`), `/system` (`org.teams` mapped cleanly under Identity), and 5-locale i18n parity (`2,464` keys × 5 locales).

## Alternatives considered

- **Adopting Casbin (`casbin_rule`) Flat Policy Table**: Rejected because replacing Kanri's strongly-typed multi-store `datastore.Store` collections with an untyped `p/g/v0..v5` table would break multi-store hot-switching neutrality, typed maintenance index inspections, pagination counts, and structured Explain provenance. Instead, Kanri uses MIT-licensed `github.com/gobwas/glob` for glob pattern matching inside a pure, stateless Go evaluator (`internal/engine`).
- **Allowing Bidirectional SPI Calls Between `org/teams` and `identity/rbac`**: Rejected to preserve the four-quadrant acyclic SPI graph. `domains.teams.store` stays at the base with zero cross-leaf dependencies, `domains.rbac.*` reads `teams.membership@1`, and `domains.teams.http` consumes `rbac.team-guard@1`, `rbac.path@1`, and passive `teams.cleanup@1`.

## Consequences

- **Benefits**: Eliminates SSO peer-wipe, team rank escalation, RBAC metadata loss, and orphan team rule defects; delivers enterprise-grade hierarchical org governance, unified team-bound/scoped RBAC, Org SCP safety ceilings, SoD, reporting lines, org-aware approvals, and end-to-end Explain diagnostics with zero hardcoded policy thresholds.
- **Enforcing Guards**: Verified via `extcatalog` across all 6 profiles, `surface-check` (`564` routes, `150` persistence models, `33` storage descriptors, `43` config units), `arch-static`, `vet`, `doccheck`, domain unit tests (`teams`, `rbac`, `acl`, `federation`, `profiles`, `approvals`, `catalog`), Console `api:check`/`test:i18n`/`lint`/`test` (90 Playwright browser tests)/`build`, and Web `api:check`.

# ADR: Three-Plane Authorization Unification (Teams × RBAC × Fine-Grained ACL)

Status: implemented

## Problem

Following the organization hierarchy and unified RBAC foundation (`org/teams` + `identity/rbac`), end-to-end auditing of `domains/access/acl`, `domains/library/spaces`, `domains/identity/rbac`, Admin Console (`console/`), and the Web client (`web/`) surfaced both concrete production defects and structural disconnects across Kanri's three authorization planes (L1 Organization/Teams, L2 System/API RBAC, L3 Space/Node Resource ACL):

1. **Production Bugs & Security Vulnerabilities**:
   - **Broken "All Authenticated Users" ACL Grant**: Both Console (`/acl`) and Web (`AclDrawer`) submitted `principalKind: "authenticated"`, while backend `access/acl` only accepted `"all_users"` (HTTP `422 acl.invalid_input`), and `console/src/lib/acl-i18n.ts` did not recognize `"all_users"`.
   - **False Explain Results for Other Super-Admins**: `acl` `explainTarget` hardcoded `SuperAdmin: subjectID == p.AccountID && h.isPlatformAdmin(...)`, causing diagnostics run by Admin A for Admin B to evaluate Admin B with `SuperAdmin = false`.
   - **ACL Privilege Escalation, Self-Lockout & Subordinate Override**: Non-super-admin holders of `manage_acl` could grant capabilities they did not hold themselves (no delegation superset check), remove or downgrade the last space-level `manage_acl` rule (space lockout), or revoke/deny the space owner, reporting-line superiors, and owning department leaders.
   - **Raw UUID Exposure & Stale Expired Rules**: `/acl` rule listings rendered unhydrated principal UUIDs until items were picked in comboboxes; expired ACL rules accumulated in `acl_rules` without background sweeping; `domains/access/acl` had no runtime configuration namespace.
2. **Three-Plane Architectural & Mental-Model Disconnects**:
   - **Org SCP Ceilings Bypassed Resource ACL**: `org_teams.deniedRbacPermissions` constrained RBAC API permissions but never clipped Space/Node ACL capabilities (`acl:download`, `acl:share`, `acl:*`), allowing restricted departments (e.g., interns/vendors) to download or share documents via broad space grants.
   - **Missing Bridges Between Teams, RBAC, and ACL**: ACL rules lacked `principalKind: "role"` (granting document access by RBAC role with rename/delete lifecycle synchronization), lacked `teamRoleScope` (`any` / `manager_and_above` / `owner_only`) and `includeSubteams` granularity on team rules, and did not honor `Space.OwnerTeamID` department-owner governance.
   - **Fragmented Console Navigation & Misleading Copy**: Teams and ACL sat in one sidebar group while RBAC was buried in another with copy claiming complete decoupling from space ACL, leaving administrators unclear on how the three planes relate.

## Decision

1. **Zero-Cycle Cross-Plane Contracts & Dynamic Policy (`access.acl`)**:
   - Added passive lifecycle slot `rbac.role-hooks@1` in `contracts/infra/content/role_lifecycle.go` (`RoleImpact`, `RoleLifecycleHook`, `RoleLifecycleSink`) hosted by `domains.rbac.repository` (`afterContributors: true`) and contributed by `domains.acl.role-lifecycle` so role renames atomically rewrite `principalKind="role"` ACL rules, role deletions purge orphaned rules, and `GET /api/v1/admin/rbac/roles/{roleId}/impact` reports pre-delete blast radius.
   - Extended `spaces.node-lookup@1` with `LookupSpaceMeta` (`OwnerAccountID`, `OwnerTeamID`, `Name`) and `BatchSpaceNames` (zero cycle: `node-lookup` depends only on `datastore.router`).
   - Extended `rbac.user-roles@1` with `EffectiveRolesCached` and `RoleAssignmentEpoch` (folded into `SpaceACLEpoch` so desktop sync clients invalidate immediately on RBAC changes) and `rbac.path@1` with `AllowedAccountPermission` for accurate cross-subject Explain.
   - Added `access.acl` dynamic runtime configuration namespace (`domains.acl.schema`, 10 hot-reloadable controls: `enableRolePrincipals`, `enableOrgCeilingsOnACL`, `enforceDelegationSuperset`, `protectLastSpaceManager`, `enforceHierarchyGuard`, `ownerTeamManagerImplicitManage`, `teamRuleDefaultIncludeSubteams`, `maxTemporaryRuleDays`, `expiredRuleCleanupEnabled`, `expiredRuleCleanupIntervalMinutes`).
   - Added scheduled background sweeper `domains.acl.worker` (`acl.expired-rules-cleanup`) in both `serverfull` and `asyncworker`.

2. **Unified Three-Plane ACL Engine & Governance Guards (`domains/access/acl`)**:
   - Normalized legacy `"authenticated"` to `"all_users"`, added `PrincipalRole` (`"role"`), and added `includeSubteams` (defaulting legacy docs to `true`) + `teamRoleScope` (`any` / `manager_and_above` / `owner_only`) on team rules (ensuring sub-team rank never elevates on ancestor teams).
   - Enforced Org SCP Ceilings in `EvaluateNode` using `github.com/gobwas/glob` over `acl:<capability>` / `acl:*` / `*` patterns for all non-super-admin subjects, recording every stripped capability in `ExplainResult.BlockedByOrgCeilings`.
   - Granted owning department owners (and ancestor department owners) implicit governance visibility (`browse`, `preview`, `history_view`, `manage_acl`) on department-owned spaces when `ownerTeamManagerImplicitManage` is enabled.
   - Enforced delegation superset, last-space-manager anti-lockout, reporting-line/owner-team hierarchy protection, and temporary rule max-day limits on all rule mutations; batch-hydrated `principalName`/`principalSubtitle`/`principalAvatar`/`spaceName` on all rule & Explain endpoints; added `GET /api/v1/admin/rbac/roles/{roleName}/acl-summary`.

3. **Cohesive Console & Web Three-Plane UX**:
   - Reorganized Console navigation so Employees → Teams (L1) → RBAC (L2) → Spaces → ACL (L3) flow contiguously, added collapsible `<AccessModelBanner />` across `/teams`, `/rbac`, and `/acl`, and rewrote misleading subtitles across all 5 locales.
   - Upgraded Console `/acl` (fixed `all_users`, added `role` principal, team `teamRoleScope` + `includeSubteams`, expiry picker, hydrated names, URL search deep-linking, Org SCP ceiling & override badges in `ExplainGraph`), `/teams` (Org SCP quick-preset chips including `acl:download`/`acl:share`/`acl:delete`), `/rbac` (Space ACL tab in `RoleAssignmentsSheet` + pre-delete role impact summary), `/users` (inline L3 Resource ACL Quick Simulator), and `/system` (`access.acl` grouped under `security`).
   - Synchronized Web `AclDrawer` (`all_users` fix, `teamRoleScope`/`includeSubteams`, hydrated names, and Org SCP ceiling explanation) and 5-locale translations.

## Alternatives considered

- **Adopting an external ReBAC server (OpenFGA / SpiceDB)**: Rejected because running an external authorization daemon breaks Kanri's zero-config single-binary SQLite/Postgres/Mongo multi-store architecture and complicates transactional `SpaceACLEpoch` invalidation and implicit `TraverseOnly` path computation.
- **Merging RBAC and ACL into a single flat table**: Rejected because system control-plane APIs (RBAC) and hierarchical file-tree capabilities with inheritance barriers and CIDR/Step-Up policies (ACL) have fundamentally different evaluation and caching models; keeping the three planes distinct while connecting them through explicit zero-cycle SPI bridges preserves clarity and performance.

## Consequences

- Administrators have one clear, verifiable mental model across L1 Organization → L2 System RBAC → L3 Resource ACL, backed by runtime-configurable guardrails and zero raw UUIDs.
- All 6 catalog profiles, OpenAPI 3.1 contract (`566` HTTP routes), `surface-lock.json`, Console/Web generated TypeScript types, and 5-locale catalogs stay strictly synchronized.

# ADR: Space Stewardship vs. Visibility Decoupling, Cross-Department Co-Governance, and Orphan Space Prevention

Status: implemented

## Problem

Real-world organizational governance and live production inspection uncovered five coupled architectural failures in how Kanri modeled space ownership, department stewardship, public visibility, and employee offboarding:

1. **Conflation of Ownership (Who Governs) and Visibility (Who Reads)**:
   - Opening a department knowledge space to all employees (`all_users`) did not decouple governance stewardship from visibility; creating spaces as a platform super-admin who is not a member of any department forced spaces to be created as independent (`ownerTeamId = ""`) because `GET /api/v1/spaces/create-policy` returned an empty `managedTeams` list for platform admins, hiding the department selector in Web `SpaceSwitcher`.
   - Spaces only supported a single `ownerTeamId`, making cross-department co-governed spaces (e.g., jointly managed by Supervision Dept and Planning Dept) impossible without falling back to an unowned independent space.
2. **Offboarding-Induced Orphan Spaces and Stale Governance State**:
   - When an independent space creator or a department's sole manager offboarded:
     - `org/teams.RemoveMember` and `RemoveAllMembershipsForAccount` did not clear `org_teams.leadAccountId` or promote direct reports, leaving stale leads and broken reporting lines; SCIM offboarding did not strip team memberships at all.
     - `access/acl.ownerTeamManagerImplicitManage` only injected 4 read/ACL capabilities (`browse`, `preview`, `history_view`, `manage_acl`), so an ancestor department owner stepping in after offboarding was blocked by delegation-superset guards from re-delegating `edit` or `download` to a replacement manager.
     - `library/spaces` had no governance health classification (`healthy` / `warning` / `orphan`), no bulk offboarding scope guard (`independent_only` vs `all` to avoid transferring department spaces to a random individual), no active-account guard on `TransferSpaceOwnership`, and no `teams.cleanup@1` hook to escalate or block when deleting an owning team.
3. **ListSpaces vs. ListTree/Search/Tags/Activity 404 Divergence**:
   - `library/spaces` merged `ownerTeamId ∈ ManagedTeamIDs` inside `ListSpaces`, while 7 downstream endpoints (`ListTree`, `SearchNodes`, `ListTags`, `ListMyActivity`, `SuggestLinks`, `GetUsage`, `ListImports`) still called `acl.AccessibleSpaceIDs` directly and ignored implicit steward access — and `ManagedTeamIDs` included `manager` roles while `access/acl` implicit stewardship matched `owner` only, causing users to see spaces in the sidebar and immediately receive HTTP `404` on click.
4. **Silent ACL Desynchronization on Space Create/Edit**:
   - Setting `ownerTeamMemberPreset: "none"` skipped seeding the `owner_only -> manager` rule alongside member rules.
   - Changing a space's `ownerTeamId` or `coOwnerTeamIds` on `PATCH` updated space metadata without updating department ACL rules.
   - `POST /api/v1/spaces` and `POST /api/v1/admin/spaces` could not atomically seed `coOwnerTeamIds`, `publicAccessPreset` (`all_users`), and extra collaborator `sharedTeamGrants` in one creation flow.
5. **Admin Console & Web Consistency Gaps**:
   - Console `/teams` ACL tab rendered raw `spaceId` UUIDs and raw English capabilities instead of backend-hydrated `spaceName` and localized capability labels; `/spaces` rendered raw deleted creator UUIDs, lacked governance health filters/banners and single-space ownership transfer, and clipped row actions; `/system` runtime config rendered raw keys without localized labels/descriptions and clipped tabs; `/rbac` missed localized labels for `admin.ai.*` and `admin.identity.*`; Web lacked `coOwnerTeamIds` and `publicAccessPreset` in creation, stewardship editing in `SpaceSettingsPage`, `role` principal in `AclDrawer`, and clipped right-edge sidebar icons/tabs.

## Decision

1. **Orthogonal Two-Axis Space Model (Single Source of Truth in `acl_rules`)**:
   - Keep `acl_rules` as the sole permission enforcement truth (no parallel visibility table).
   - **Axis 1 — Stewardship & Ownership**: Extend `Space` (`spaces` collection) with `coOwnerTeamIds []string` alongside `ownerTeamId string` plus `idx_spaces_owner_team` and `idx_spaces_co_owner_teams`. Effective steward teams for any space are `[ownerTeamId] ∪ coOwnerTeamIds`.
   - **Axis 2 — Access & Public Visibility**: Project company-wide open access (`publicAccessPreset`: `none` | `viewer` | `reader`) and collaborator department grants (`sharedTeamGrants`) directly to root `acl_rules` (`principalKind = "all_users"` and `"team"`), computed as read-only `publicAccessLevel` on Space DTOs.
2. **Dynamic Policy Controls (Zero Hardcoded Thresholds)**:
   - `org.teams`: `clearLeadAndPromoteReportsOnRemoveAll` (default `true`).
   - `access.acl`: `ownerTeamImplicitRoleScope` (`owner_only` [default] | `manager_and_above`), `ownerTeamImplicitCapabilitiesMode` (`full_manager` [default] | `governance_only`), `autoSyncDepartmentRulesOnOwnerTeamChange` (`add_new` [default] | `replace_old` | `none`).
   - `library.spaces`: `allowCrossDepartmentSpaces` (default `true`), `onOwnerTeamDeleted` (`detach_to_parent` [default] | `detach` | `block`), `defaultPublicAccessPreset` (`none` [default] | `viewer` | `reader`).
3. **Lifecycle Continuity & Zero-N+1 Governance Health**:
   - Extend `TeamCleanupHook` (`contracts/infra/content/team_cleanup.go`) with optional `PurgeTeamWithParent(ctx, teamID, parentTeamID, now)`; register `domains.spaces.team-cleanup` onto `teams.cleanup@1` in `serverfull` to report `ownedSpacesCount`/`coOwnedSpacesCount`, block deletion when `onOwnerTeamDeleted == "block"`, escalate primary ownership to `parentTeamID` on `detach_to_parent`, or detach on `detach`, and strip deleted teams from `coOwnerTeamIds`.
   - Harden `org/teams`: clear `leadAccountId` on `RemoveMember`, clear leads and promote direct reports on `RemoveAllMembershipsForAccount`, align SCIM offboarding to call `RemoveAllMembershipsForAccount`, ignore stale non-member `leadAccountId` in `ResolveTeamOwners`, and distinguish `ResolveAccountOwnedTeamIDs` (`owner` + descendants) from `ManagedTeamIDs`.
   - Unify all 10 `accessibleSpaceIDs` sites in `library/spaces` through a single helper respecting `access.acl`'s `ownerTeamImplicitRoleScope`, eliminating `ListSpaces` vs. `ListTree` 404 divergence.
   - Add zero-N+1 `BatchSpaceGovernanceSummary` in `access/acl` and `enrichSpacesGovernance` + `GET /api/v1/admin/spaces/governance-summary` + server-side `ownership`/`health`/`status` filters on `GET /api/v1/admin/spaces` to surface `healthy` / `warning` / `orphan` spaces and exact issue codes (`no_active_manager`, `owner_account_*`, `dangling_owner_team`, `owner_team_no_owner`, `department_space_no_team_acl`).
   - Add active-account validation and atomic ACL sync on `TransferSpaceOwnership`, `scope` (`independent_only` | `all`) on `POST /api/v1/admin/users/{accountId}/transfer-assets`, and `unmanagedSpaceIds` post-revocation warning on `DELETE /api/v1/admin/users/{accountId}/acl`.
4. **Full-Stack Console & Web Alignment**:
   - Return all org teams in `GET /api/v1/spaces/create-policy` when `isAdminWriter` is true so super-admins can create single-department or cross-department co-governed spaces from both Console and Web.
   - Upgrade Console `/spaces`, `SpaceAccessDrawer`, `/teams`, `/users` offboarding wizard, `/system` runtime config localization & tab wrapping, and `/rbac` missing permission labels (`admin.ai.*`, `admin.identity.*`); upgrade Web `SpaceSwitcher`, `SpaceSettingsPage`, `AclDrawer`, `Sidebar`, and `TreePanel` with full 5-locale parity.

## Alternatives considered

- **Separate `visibility` enum column on `spaces` enforced in parallel with `acl_rules`**: Rejected because maintaining two authorization sources causes Explain drift, Org SCP bypass risk, and stale sync client caches; projecting `publicAccessPreset` onto `all_users` in `acl_rules` preserves a single source of truth.
- **Hardcoding `onOwnerTeamDeleted = "block"` or `full_manager` takeover**: Rejected because regulated enterprises and agile teams have different risk appetites; exposing all governance behaviors in `runtimecfg` lets operators tune policies live without redeployment.

## Consequences

- Opening a department or cross-department space to all employees never severs its stewardship: when a department manager leaves, department owners, co-governing department owners, and ancestor department owners retain continuity with full re-delegation capability (`full_manager`), and any remaining orphan/at-risk spaces surface immediately in Console `/spaces` and post-offboard alerts.
- Platform super-admins can bind one or multiple departments during space creation in both Console and Web without joining those departments.
- All cross-leaf extensions remain zero-cycle via narrow optional interfaces and the `teams.cleanup@1` passive slot; `arch-static`, `surface-check`, OpenAPI generated clients, and all 5 locales remain strictly synchronized.

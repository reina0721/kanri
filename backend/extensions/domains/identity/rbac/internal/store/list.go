package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/engine"
)

func safeSearchFilter(q api.SearchQuery, idField, codeField, categoryField, descField string) datastore.Filter {
	var clauses []datastore.Filter
	if q.Query != "" {
		matches := []datastore.Filter{datastore.ContainsFold(codeField, q.Query), datastore.ContainsFold(descField, q.Query)}
		if len(q.MatchingIDs) > 0 {
			matches = append(matches, datastore.In(idField, q.MatchingIDs...))
		}
		clauses = append(clauses, datastore.Or(matches...))
	}
	if q.Category != "" {
		clauses = append(clauses, datastore.Eq(categoryField, q.Category))
	}
	return datastore.And(clauses...)
}

func (r *RBAC) ListPermissions(ctx context.Context, q api.SearchQuery) ([]api.PermissionRecord, int64, error) {
	st, err := r.store()
	if err != nil {
		return nil, 0, err
	}
	col := st.Collection(rbacPaths)
	filter := safeSearchFilter(q, "apiPathUuid", "apiPath", "apiPathType", "apiPathDescription")
	start := time.Now()
	total, err := col.Count(ctx, filter)
	if r.Observer != nil {
		telemetry.RecordWork(ctx, r.Observer, "page", telemetry.PageWindow(int64(q.Page), int64(q.PageSize), 100), time.Since(start))
	}
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []api.PermissionRecord{}, 0, nil
	}
	docs, err := datastore.FindAll[permissionDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("createDateTime"), datastore.Desc("apiPathUuid")),
		datastore.WithSkip(int64(q.Page-1)*int64(q.PageSize)),
		datastore.WithLimit(int64(q.PageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	codes := make([]string, 0, len(docs))
	for _, d := range docs {
		if d.Code != "" {
			codes = append(codes, d.Code)
		}
	}
	assignedSet := make(map[string]bool, len(codes))
	if len(codes) > 0 {
		roles, err := datastore.FindAll[roleDoc](
			ctx,
			st.Collection(rbacRoles),
			datastore.ArrayContainsAny("apiPathPermissions", codes...),
		)
		if err != nil {
			return nil, 0, err
		}
		for _, role := range roles {
			for _, perm := range role.Permissions {
				assignedSet[perm] = true
			}
		}
	}
	out := make([]api.PermissionRecord, 0, len(docs))
	for _, d := range docs {
		d.Assigned = assignedSet[d.Code]
		out = append(out, toPermissionRecord(d))
	}
	return out, total, nil
}

func (r *RBAC) ListRoles(ctx context.Context, q api.SearchQuery) ([]api.RoleRecord, int64, error) {
	st, err := r.store()
	if err != nil {
		return nil, 0, err
	}
	col := st.Collection(rbacRoles)
	filter := safeSearchFilter(q, "roleUuid", "roleName", "roleType", "roleDescription")
	start := time.Now()
	total, err := col.Count(ctx, filter)
	if r.Observer != nil {
		telemetry.RecordWork(ctx, r.Observer, "page", telemetry.PageWindow(int64(q.Page), int64(q.PageSize), 100), time.Since(start))
	}
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []api.RoleRecord{}, 0, nil
	}
	docs, err := datastore.FindAll[roleDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("createDateTime"), datastore.Desc("roleUuid")),
		datastore.WithSkip(int64(q.Page-1)*int64(q.PageSize)),
		datastore.WithLimit(int64(q.PageSize)),
	)
	if err != nil {
		return nil, 0, err
	}

	// Expand inherited permissions across all roles (roles table is small) and hydrate user/team assignment counts in 2 bounded queries.
	allRoles, _ := datastore.FindAll[roleDoc](ctx, col, datastore.All())
	roleDefs := make([]engine.RoleDef, 0, len(allRoles))
	for _, rd := range allRoles {
		roleDefs = append(roleDefs, engine.RoleDef{
			RoleID:        rd.RoleID,
			Name:          rd.Name,
			Permissions:   rd.Permissions,
			ParentRoleIDs: rd.ParentRoleIDs,
		})
	}
	expandedPerms := engine.ExpandRolePermissions(roleDefs, r.policy(ctx).MaxRoleInheritanceDepth)

	roleIDs := make([]string, 0, len(docs))
	roleNames := make([]string, 0, len(docs))
	roleIDByName := make(map[string]string, len(docs))
	for _, d := range docs {
		roleIDs = append(roleIDs, d.RoleID)
		if d.Name != "" {
			roleNames = append(roleNames, d.Name)
			roleIDByName[d.Name] = d.RoleID
		}
	}
	activeUsersByRole := make(map[string]map[string]struct{}, len(roleIDs))
	expiredUsersByRole := make(map[string]map[string]struct{}, len(roleIDs))
	teamCounts := make(map[string]int64, len(roleIDs))
	now := r.nowMillis()
	if len(roleIDs) > 0 {
		if aDocs, aErr := datastore.FindAll[roleAssignmentDoc](
			ctx,
			st.Collection(rbacAssignments),
			datastore.In("roleUuid", roleIDs...),
			datastore.WithProjection("roleUuid", "accountId", "expiresAt"),
		); aErr == nil {
			for _, a := range aDocs {
				if a.AccountID == "" {
					continue
				}
				if a.ExpiresAt != nil && *a.ExpiresAt > 0 && *a.ExpiresAt <= now {
					if expiredUsersByRole[a.RoleUUID] == nil {
						expiredUsersByRole[a.RoleUUID] = make(map[string]struct{})
					}
					expiredUsersByRole[a.RoleUUID][a.AccountID] = struct{}{}
					continue
				}
				if activeUsersByRole[a.RoleUUID] == nil {
					activeUsersByRole[a.RoleUUID] = make(map[string]struct{})
				}
				activeUsersByRole[a.RoleUUID][a.AccountID] = struct{}{}
			}
		}
		if holderReader, ok := r.Accounts.(accountRoleHoldersReader); ok && len(roleNames) > 0 {
			if byRoleName, hErr := holderReader.BatchActiveAccountIDsByRoles(ctx, roleNames); hErr == nil {
				for rn, accIDs := range byRoleName {
					rid := roleIDByName[rn]
					if rid == "" {
						continue
					}
					for _, accID := range accIDs {
						if accID == "" {
							continue
						}
						if _, exp := expiredUsersByRole[rid][accID]; exp {
							continue
						}
						if activeUsersByRole[rid] == nil {
							activeUsersByRole[rid] = make(map[string]struct{})
						}
						activeUsersByRole[rid][accID] = struct{}{}
					}
				}
			}
		}
		if bDocs, bErr := datastore.FindAll[teamRoleBindingDoc](
			ctx,
			st.Collection(rbacTeamBindings),
			datastore.In("roleUuid", roleIDs...),
			datastore.WithProjection("roleUuid", "expiresAt"),
		); bErr == nil {
			for _, b := range bDocs {
				if b.ExpiresAt != nil && *b.ExpiresAt > 0 && *b.ExpiresAt <= now {
					continue
				}
				teamCounts[b.RoleUUID]++
			}
		}
	}

	out := make([]api.RoleRecord, 0, len(docs))
	for _, d := range docs {
		rec := toRoleRecord(d)
		rec.AssignedUserCount = int64(len(activeUsersByRole[d.RoleID]))
		rec.AssignedTeamCount = teamCounts[d.RoleID]
		if eff, ok := expandedPerms[d.RoleID]; ok {
			rec.EffectivePermissions = eff
		} else {
			rec.EffectivePermissions = rec.Permissions
		}
		out = append(out, rec)
	}
	return out, total, nil
}

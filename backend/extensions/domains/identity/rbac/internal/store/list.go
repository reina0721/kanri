package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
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
	out := make([]api.RoleRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, toRoleRecord(d))
	}
	return out, total, nil
}

package store

import (
	"context"
	"regexp"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func safeSearchFilter(q api.SearchQuery, codeField, categoryField, descField string) bson.M {
	filter := bson.M{}
	if q.Query != "" {
		escaped := regexp.QuoteMeta(q.Query)
		filter["$or"] = bson.A{
			bson.M{codeField: bson.Regex{Pattern: escaped, Options: "i"}},
			bson.M{descField: bson.Regex{Pattern: escaped, Options: "i"}},
		}
	}
	if q.Category != "" {
		filter[categoryField] = q.Category
	}
	return filter
}

func (r *RBAC) ListPermissions(ctx context.Context, q api.SearchQuery) ([]api.PermissionRecord, int64, error) {
	col := dbconn.Database(r.DB).Collection(rbacPaths)
	filter := safeSearchFilter(q, "apiPath", "apiPathType", "apiPathDescription")
	start := time.Now()
	total, err := col.CountDocuments(ctx, filter)
	if r.Observer != nil {
		telemetry.RecordWork(ctx, r.Observer, "page", telemetry.PageWindow(int64(q.Page), int64(q.PageSize), 100), time.Since(start))
	}
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []api.PermissionRecord{}, 0, nil
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$sort", Value: bson.D{{Key: "createDateTime", Value: -1}, {Key: "apiPathUuid", Value: -1}}}},
		{{Key: "$skip", Value: int64(q.Page-1) * int64(q.PageSize)}},
		{{Key: "$limit", Value: int64(q.PageSize)}},
		{{Key: "$lookup", Value: bson.M{"from": rbacRoles, "localField": "apiPath", "foreignField": "apiPathPermissions", "as": "assigned"}}},
		{{Key: "$set", Value: bson.M{"isAssignedOnce": bson.M{"$gt": bson.A{bson.M{"$size": "$assigned"}, 0}}}}},
		{{Key: "$unset", Value: "assigned"}},
	}
	cur, err := col.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, 0, err
	}
	var docs []permissionDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, 0, err
	}
	out := make([]api.PermissionRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, toPermissionRecord(d))
	}
	return out, total, nil
}

func (r *RBAC) ListRoles(ctx context.Context, q api.SearchQuery) ([]api.RoleRecord, int64, error) {
	col := dbconn.Database(r.DB).Collection(rbacRoles)
	filter := safeSearchFilter(q, "roleName", "roleType", "roleDescription")
	start := time.Now()
	total, err := col.CountDocuments(ctx, filter)
	if r.Observer != nil {
		telemetry.RecordWork(ctx, r.Observer, "page", telemetry.PageWindow(int64(q.Page), int64(q.PageSize), 100), time.Since(start))
	}
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []api.RoleRecord{}, 0, nil
	}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$sort", Value: bson.D{{Key: "createDateTime", Value: -1}, {Key: "roleUuid", Value: -1}}}},
		{{Key: "$skip", Value: int64(q.Page-1) * int64(q.PageSize)}},
		{{Key: "$limit", Value: int64(q.PageSize)}},
	}
	cur, err := col.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, 0, err
	}
	var docs []roleDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, 0, err
	}
	out := make([]api.RoleRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, toRoleRecord(d))
	}
	return out, total, nil
}

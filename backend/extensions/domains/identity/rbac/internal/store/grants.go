package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

func lockRBACReferences(ctx context.Context, c *mongo.Collection, key string, values []string) error {
	if len(values) == 0 {
		return nil
	}
	names := bson.M{"$in": values}
	marker := "_rbacRef_" + bson.NewObjectID().Hex()
	filter := bson.M{key: names, marker: bson.M{"$exists": false}}
	matched, err := c.UpdateMany(ctx, filter, bson.M{"$set": bson.M{marker: true}})
	if err != nil {
		return err
	}
	if matched.MatchedCount != int64(len(values)) {
		return api.ErrRBACReference
	}
	_, err = c.UpdateMany(ctx, bson.M{key: names, marker: true}, bson.M{"$unset": bson.M{marker: ""}})
	return err
}

func (r *RBAC) SetUserRoles(ctx context.Context, uid int64, roles []string, now int64) error {
	if r.Accounts == nil {
		return errors.New("account directory unavailable")
	}
	summary, found, err := r.Accounts.ByUID(ctx, uid)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrAbsent
	}
	err = r.Tx.Within(ctx, func(tx context.Context) error {
		if err := lockRBACReferences(tx, dbconn.Database(r.DB).Collection(rbacRoles), "roleName", roles); err != nil {
			return err
		}
		err := r.Grants.SetRoles(tx, summary.AccountID, roles, now)
		return accountError(err)
	})
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAccount(summary.AccountID)
	}
	return err
}

func (r *RBAC) GetUserRoles(ctx context.Context, uid int64) (api.UserRolesRecord, error) {
	if r.Accounts == nil {
		return api.UserRolesRecord{}, errors.New("account directory unavailable")
	}
	summary, found, err := r.Accounts.ByUID(ctx, uid)
	if err != nil {
		return api.UserRolesRecord{}, err
	}
	if !found {
		return api.UserRolesRecord{}, api.ErrAbsent
	}
	out := api.UserRolesRecord{
		AccountID: summary.AccountID,
		UID:       summary.UID,
		Email:     summary.Email,
		RoleNames: summary.Roles,
		Roles:     []api.RoleRecord{},
	}
	if out.RoleNames == nil {
		out.RoleNames = []string{}
	}
	if len(summary.Roles) == 0 {
		return out, nil
	}
	col := dbconn.Database(r.DB).Collection(rbacRoles, options.Collection().SetReadPreference(readpref.Primary()))
	cur, err := col.Find(ctx, bson.M{"roleName": bson.M{"$in": summary.Roles}})
	if err != nil {
		return api.UserRolesRecord{}, err
	}
	var docs []roleDoc
	if err := cur.All(ctx, &docs); err != nil {
		return api.UserRolesRecord{}, err
	}
	for _, d := range docs {
		out.Roles = append(out.Roles, toRoleRecord(d))
	}
	return out, nil
}

package store

import (
	"context"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func EnsureRBACIndexes(ctx context.Context, db *mongo.Database, indexes Indexes) error {
	for _, group := range []struct {
		collection string
		fields     []string
	}{
		{rbacPaths, []string{"apiPath", "apiPathUuid"}},
		{rbacRoles, []string{"roleName", "roleUuid"}},
	} {
		if err := indexes.EnsureUniqueFields(ctx, db.Collection(group.collection), group.fields...); err != nil {
			return err
		}
	}
	return nil
}

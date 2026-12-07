package store

import (
	"context"
	"errors"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type grant struct {
	Resource bson.M   `bson:"resource"`
	Actions  []string `bson:"actions"`
}
type role struct {
	Name string `bson:"role"`
	DB   string `bson:"db"`
}

func exactRead(grants []grant, database string) bool {
	if len(grants) != 1 {
		return false
	}
	g := grants[0]
	db, dbOK := g.Resource["db"].(string)
	collection, collOK := g.Resource["collection"].(string)
	return len(g.Resource) == 2 && dbOK && collOK && db == database && collection == factsCollection && len(g.Actions) == 1 && g.Actions[0] == "find"
}

// The application's writer verifies deployment-owned grants. It never creates roles,
// reads credential digests, or grants itself privileges.
func checkReader(ctx context.Context, db *mongo.Database, reader, roleName string) error {
	invalid := errors.New("audit reader privileges could not be verified")
	// Role metadata can exist even when authorization is disabled. This read
	// cannot create a collection and returns no data to the application.
	err := db.Collection("audit-access-check").FindOne(ctx, bson.M{"_id": "audit-access-check"}, options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
	var denied mongo.CommandError
	if !errors.As(err, &denied) || denied.Code != 13 {
		return invalid
	}
	if !limitedWriter(ctx, db) {
		return invalid
	}
	var definition struct {
		Roles []struct {
			Name      string  `bson:"role"`
			DB        string  `bson:"db"`
			Builtin   bool    `bson:"isBuiltin"`
			Inherited []grant `bson:"inheritedPrivileges"`
		} `bson:"roles"`
	}
	if err := db.RunCommand(ctx, bson.D{{Key: "rolesInfo", Value: roleName}, {Key: "showPrivileges", Value: true}}).Decode(&definition); err != nil || len(definition.Roles) != 1 {
		return invalid
	}
	profile := definition.Roles[0]
	if profile.Builtin || profile.Name != roleName || profile.DB != db.Name() || !exactRead(profile.Inherited, db.Name()) {
		return invalid
	}
	var binding struct {
		Users []struct {
			Name      string  `bson:"user"`
			DB        string  `bson:"db"`
			Roles     []role  `bson:"roles"`
			Inherited []grant `bson:"inheritedPrivileges"`
		} `bson:"users"`
	}
	if err := db.RunCommand(ctx, bson.D{{Key: "usersInfo", Value: reader}, {Key: "showPrivileges", Value: true}, {Key: "showCredentials", Value: false}}).Decode(&binding); err != nil || len(binding.Users) != 1 {
		return invalid
	}
	user := binding.Users[0]
	if user.Name != reader || user.DB != db.Name() || len(user.Roles) != 1 || user.Roles[0] != (role{Name: roleName, DB: db.Name()}) || len(user.Inherited) != 1 {
		return invalid
	}
	if !exactRead(user.Inherited, db.Name()) {
		return invalid
	}
	return nil
}

// An application account may have its existing privileges in the business DB.
// Its effective grants must not permit replacing or erasing confirmed facts.
func limitedWriter(ctx context.Context, db *mongo.Database) bool {
	var status struct {
		Auth struct {
			Users  []bson.M `bson:"authenticatedUsers"`
			Grants []grant  `bson:"authenticatedUserPrivileges"`
		} `bson:"authInfo"`
	}
	if db.RunCommand(ctx, bson.D{{Key: "connectionStatus", Value: 1}, {Key: "showPrivileges", Value: true}}).Decode(&status) != nil || len(status.Auth.Users) != 1 {
		return false
	}
	for _, g := range status.Auth.Grants {
		if all, _ := g.Resource["anyResource"].(bool); all {
			return false
		}
		database, ok := g.Resource["db"].(string)
		if !ok || database != "" && database != db.Name() {
			continue
		}
		collection, ok := g.Resource["collection"].(string)
		if !ok {
			return false
		}
		if database == "" && (collection == "" || collection == factsCollection) {
			return false
		}
		for _, action := range g.Actions {
			switch {
			case collection == "":
				if action != "viewRole" && action != "viewUser" {
					return false
				}
			case collection == factsCollection:
				if action != "find" && action != "insert" && action != "createIndex" {
					return false
				}
			}
		}
	}
	return true
}

package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const rbacPermCacheTTL = 15 * time.Second

type Roles struct {
	DB       Database
	Accounts AccountDirectory
	Cache    hotcache.Namespace
}

func NewRoles(db Database, accounts AccountDirectory, factory hotcache.Factory) (*Roles, error) {
	r := &Roles{DB: db, Accounts: accounts}
	if factory != nil {
		ns, err := factory.Namespace(hotcache.Spec{
			Name:       "rbac-permissions",
			MaxEntries: 4096,
			DefaultTTL: rbacPermCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		r.Cache = ns
	}
	return r, nil
}

func (p *Roles) InvalidateAccount(accountID string) {
	if p != nil && p.Cache != nil && accountID != "" {
		p.Cache.Delete(accountID)
	}
}

func (p *Roles) InvalidateAll() {
	if p != nil && p.Cache != nil {
		p.Cache.Purge()
	}
}

func (p *Roles) LookupPermission(ctx context.Context, principal access.Principal, permission string) (bool, error) {
	if p == nil || p.Accounts == nil || p.DB == nil || principal.AccountID == "" || permission == "" {
		return false, nil
	}
	if p.Cache == nil {
		return p.LookupPermissionDirect(ctx, principal, permission)
	}
	perms, err := hotcache.GetOrLoad(ctx, p.Cache, principal.AccountID, func(loadCtx context.Context) (map[string]struct{}, error) {
		return p.loadAccountPermissions(loadCtx, principal.AccountID)
	})
	if err != nil {
		return false, err
	}
	if _, wild := perms["*"]; wild {
		return true, nil
	}
	_, ok := perms[permission]
	return ok, nil
}

// LookupPermissionDirect bypasses L1 cache and queries Primary directly (used by RequireBearerOnly).
func (p *Roles) LookupPermissionDirect(ctx context.Context, principal access.Principal, permission string) (bool, error) {
	if p == nil || p.Accounts == nil || p.DB == nil || principal.AccountID == "" || permission == "" {
		return false, nil
	}
	summary, found, err := p.Accounts.ByAccountID(ctx, principal.AccountID)
	if err != nil || !found || len(summary.Roles) == 0 {
		return false, err
	}
	return p.rolesHavePermission(ctx, summary.Roles, permission)
}

func (p *Roles) loadAccountPermissions(ctx context.Context, accountID string) (map[string]struct{}, error) {
	summary, found, err := p.Accounts.ByAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{})
	if !found || len(summary.Roles) == 0 {
		return set, nil
	}
	col := dbconn.Database(p.DB).Collection(rbacRoles, options.Collection().SetReadPreference(readpref.Primary()))
	cur, err := col.Find(ctx,
		bson.M{"roleName": bson.M{"$in": summary.Roles}},
		options.Find().SetProjection(bson.M{"_id": 0, "apiPathPermissions": 1}),
	)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row struct {
			Permissions []string `bson:"apiPathPermissions"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		for _, code := range row.Permissions {
			set[code] = struct{}{}
		}
	}
	return set, cur.Err()
}

func (p *Roles) rolesHavePermission(ctx context.Context, roleNames []string, permission string) (bool, error) {
	col := dbconn.Database(p.DB).Collection(rbacRoles, options.Collection().SetReadPreference(readpref.Primary()))
	n, err := col.CountDocuments(ctx, bson.M{
		"roleName":           bson.M{"$in": roleNames},
		"apiPathPermissions": bson.M{"$in": []string{permission, "*"}},
	}, options.Count().SetLimit(1))
	return err == nil && n > 0, err
}

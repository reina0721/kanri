package diagnostics

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type Plan = struct {
	ID, Collection string
	Keys           bson.D
	Fields         []string
	Unique, Legacy bool
}

func (r Reader) InspectMongo(ctx context.Context, plans []Plan) ([]maintenance.Finding, error) {
	db, err := r.primary()
	if err != nil {
		return nil, err
	}
	items := make([]Index, len(plans))
	for i, p := range plans {
		keys := make([]Key, len(p.Keys))
		for j, k := range p.Keys {
			direction, ok := k.Value.(int)
			if !ok {
				return nil, errDefinition
			}
			keys[j] = Key{Name: k.Key, Sort: direction}
		}
		items[i] = Index{ID: p.ID, Collection: p.Collection, Keys: keys, Fields: p.Fields, Unique: p.Unique, Legacy: p.Legacy}
	}
	return Inspect(ctx, db, items)
}

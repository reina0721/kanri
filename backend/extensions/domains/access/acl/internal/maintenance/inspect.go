package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func Inspection(conn dbconn.Connection) maintenance.Inspection {
	return maintenance.Inspection{
		ID:      "acl",
		Version: 1,
		Inspect: func(ctx context.Context) ([]maintenance.Finding, error) {
			db := dbconn.Database(conn)
			var findings []maintenance.Finding
			for _, col := range []string{"acl_rules", "acl_node_policies", "acl_presets", "acl_epochs"} {
				cur, err := db.Collection(col).Indexes().List(ctx)
				if err != nil {
					return nil, err
				}
				count := 0
				for cur.Next(ctx) {
					var doc bson.M
					if err := cur.Decode(&doc); err == nil {
						count++
					}
				}
				_ = cur.Close(ctx) // best-effort release after read completes or aborts
				if count < 2 {
					findings = append(findings, maintenance.Finding{
						ID:        "acl_indexes",
						Class:     "missing_index",
						Dimension: col,
						Count:     1,
					})
				}
			}
			return findings, nil
		},
	}
}

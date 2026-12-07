package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func Inspection(conn dbconn.Connection) maintenance.Inspection {
	return maintenance.Inspection{
		ID:      "spaces",
		Version: 1,
		Inspect: func(ctx context.Context) ([]maintenance.Finding, error) {
			db := dbconn.Database(conn)
			var findings []maintenance.Finding
			for _, col := range []string{"kb_spaces", "kb_nodes", "kb_node_versions", "kb_space_revisions", "kb_shares", "kb_bookmarks"} {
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
						ID:        "spaces_indexes",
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

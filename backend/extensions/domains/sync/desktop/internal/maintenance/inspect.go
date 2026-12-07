// Package maintenance inspects indexes owned by domains/sync/desktop.
package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

func Inspection(conn dbconn.Connection) maintenance.Inspection {
	return maintenance.Inspection{
		ID:      "sync",
		Version: 1,
		Inspect: func(ctx context.Context) ([]maintenance.Finding, error) {
			db := dbconn.Database(conn)
			expected := map[string][]string{
				store.ClientsCollection: {"ux_sync_clients_clientId", "ix_sync_clients_accountId_lastSeenAt"},
				store.PlansCollection:   {"ux_sync_plans_planId", "ttl_sync_plans_expireDate"},
				store.BatchesCollection: {"ux_sync_batches_batchId", "ix_sync_batches_spaceId_createdAt"},
			}
			var findings []maintenance.Finding
			for colName, names := range expected {
				cur, err := db.Collection(colName).Indexes().List(ctx)
				if err != nil {
					return nil, err
				}
				present := make(map[string]struct{})
				for cur.Next(ctx) {
					var idx struct {
						Name string `bson:"name"`
					}
					if err := cur.Decode(&idx); err != nil {
						_ = cur.Close(ctx) // best-effort release after read completes or aborts
						return nil, err
					}
					present[idx.Name] = struct{}{}
				}
				_ = cur.Close(ctx) // best-effort release after read completes or aborts
				for _, want := range names {
					if _, ok := present[want]; !ok {
						findings = append(findings, maintenance.Finding{
							ID:             "sync.missing_index." + want,
							Class:          "missing_index",
							Dimension:      colName,
							Representation: want,
							Count:          1,
						})
					}
				}
			}
			return findings, nil
		},
	}
}

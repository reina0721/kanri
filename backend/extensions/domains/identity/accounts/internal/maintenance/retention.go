package maintenance

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
)

func Retention(handle datastore.Handle) port.Retention {
	return port.Retention{
		ID:      "accounts",
		Version: 1,
		Count: func(ctx context.Context, _ time.Time) ([]port.Tally, error) {
			if handle == nil {
				return nil, datastore.ErrUnavailable
			}
			st, err := handle.Store()
			if err != nil {
				return nil, err
			}
			const group = "retention-accounts-auth"
			specs := []struct {
				class  string
				filter datastore.Filter
			}{
				{"records", datastore.All()},
				{"tokenPresent", datastore.And(datastore.Ne("token", nil), datastore.Ne("token", ""))},
				{"passwordDigestPresent", datastore.And(datastore.Ne("passwordHashHash", nil), datastore.Ne("passwordHashHash", ""))},
				{"bootstrapHintPresent", datastore.And(datastore.Ne("userDataBootstrapHint", nil), datastore.Ne("userDataBootstrapHint", ""))},
				{"passwordHintPresent", datastore.And(datastore.Ne("passwordHint", nil), datastore.Ne("passwordHint", ""))},
				{"factorConfigured", datastore.And(
					datastore.Ne("authenticatorType", nil),
					datastore.Ne("authenticatorType", ""),
					datastore.Ne("authenticatorType", "none"),
				)},
			}
			out := make([]port.Tally, len(specs))
			ops := make([]datastore.ReadOp, len(specs))
			for i, s := range specs {
				out[i] = port.Tally{Group: group, Class: s.class}
				ops[i] = datastore.CountOp(store.ColUserAuths, s.filter, &out[i].Count)
			}
			if err := datastore.ExecuteReadBatch(ctx, st, ops); err != nil {
				return nil, err
			}
			return out, nil
		},
	}
}

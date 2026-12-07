package challenge

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

func restoreGeneration(col datastore.Collection, match datastore.Filter, before map[string]any) func(context.Context) (bool, error) {
	return func(repair context.Context) (bool, error) {
		if before == nil {
			deleted, err := col.DeleteOne(repair, match)
			return err == nil && deleted == 1, err
		}
		matched, err := col.Replace(repair, match, before)
		return err == nil && matched == 1, err
	}
}

// A live reliable sender may retry an unconfirmed write. Once its CAS has a
// known result, it must never run again, even if a newer sender later restores
// this same old generation. Discard the in-memory before-image at that point.
func settleOnce(restore func(context.Context) (bool, error)) func(context.Context) (bool, error) {
	permit := make(chan struct{}, 1)
	var matched bool
	return func(ctx context.Context) (bool, error) {
		select {
		case permit <- struct{}{}:
		case <-ctx.Done():
			return false, ctx.Err()
		}
		defer func() { <-permit }()
		if restore == nil {
			return matched, nil
		}
		m, err := restore(ctx)
		if err == nil {
			matched, restore = m, nil
		}
		return m, err
	}
}

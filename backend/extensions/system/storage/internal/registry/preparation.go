package registry

import (
	"context"
	"fmt"

	"golang.org/x/sync/errgroup"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

type boundDescriptor struct {
	descriptor storage.DomainDescriptor
	storeID    string
	store      datastore.Store
}

// Prepare declared schemas together, then run domain-owned seeds and legacy
// callbacks in descriptor order. Publish handles only after preparation succeeds.
func prepareBindings(ctx context.Context, bindings []boundDescriptor) error {
	type schemaGroup struct {
		id      string
		batcher datastore.SchemaBatcher
		specs   []datastore.SchemaSpec
	}
	var groups []*schemaGroup
	byStore := make(map[string]*schemaGroup)
	for _, binding := range bindings {
		batcher, ok := binding.store.(datastore.SchemaBatcher)
		plan := binding.descriptor.SchemaPlan
		if !ok || plan == nil {
			continue
		}
		group := byStore[binding.storeID]
		if group == nil {
			group = &schemaGroup{id: binding.storeID, batcher: batcher}
			groups = append(groups, group)
			byStore[binding.storeID] = group
		}
		group.specs = append(group.specs, plan.Schemas...)
	}
	work, prepareCtx := errgroup.WithContext(ctx)
	for _, group := range groups {
		work.Go(func() error {
			if err := group.batcher.EnsureSchemas(prepareCtx, group.specs); err != nil {
				return fmt.Errorf("prepare schemas on store %q: %w", group.id, err)
			}
			return nil
		})
	}
	if err := work.Wait(); err != nil {
		return err
	}
	for _, binding := range bindings {
		desc := binding.descriptor
		prepare := desc.Prepare
		if desc.SchemaPlan != nil && byStore[binding.storeID] != nil {
			prepare = desc.SchemaPlan.Seed
		}
		if prepare != nil {
			if err := prepare(ctx, binding.store); err != nil {
				return fmt.Errorf("prepare owner %q on store %q: %w", desc.OwnerID, binding.storeID, err)
			}
		}
	}
	return nil
}

// Package setup validates and orders passive database preparations before initialization.
package setup

import (
	"cmp"
	"context"
	"fmt"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Entry = dbconn.Preparation

// Collection is populated synchronously by the generated binding, then frozen during Init.
type Collection struct {
	mu      sync.Mutex
	entries []Entry
	sealed  bool
}

func (c *Collection) AddSetup(item Entry) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return fmt.Errorf("mongo setup collection is sealed")
	}
	if strings.TrimSpace(item.ID) == "" || item.Ensure == nil {
		return fmt.Errorf("mongo setup %q requires an ID and an Ensure function", item.ID)
	}
	for _, old := range c.entries {
		if old.ID == item.ID {
			return fmt.Errorf("duplicate mongo setup ID %q", item.ID)
		}
		if old.Order == item.Order && old.Suborder == item.Suborder {
			return fmt.Errorf("mongo setups %q and %q share order %d", min(old.ID, item.ID), max(old.ID, item.ID), item.Order)
		}
	}
	c.entries = append(c.entries, item)
	return nil
}

func (c *Collection) Freeze() []Entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sealed = true
	ordered := slices.Clone(c.entries)
	slices.SortFunc(ordered, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.Suborder, b.Suborder))
	})
	return ordered
}

func Run(ctx context.Context, db *mongo.Database, entries []Entry) error {
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("mongo setup %q: %w", entry.ID, err)
		}
		if err := ensure(ctx, db, entry); err != nil {
			return fmt.Errorf("mongo setup %q: %w", entry.ID, err)
		}
	}
	return ctx.Err()
}

// Each owner sees the candidate only during its own preparation. Revocation also
// runs on panic, before the enclosing resource scope disconnects the client.
func ensure(ctx context.Context, db *mongo.Database, entry Entry) error {
	var candidate atomic.Pointer[mongo.Database]
	candidate.Store(db)
	defer candidate.Store(nil)
	return entry.Ensure(ctx, dbconn.New(candidate.Load))
}

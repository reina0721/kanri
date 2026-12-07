// Package maintenance seals the independent command's selected domain contributions.
package maintenance

import (
	"errors"
	"maps"
	"slices"
	"sync"

	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
)

// Catalog is private to one assembler invocation. A contributor that retains
// the sink cannot modify the plan after the receiver has been registered.
type catalog[T any] struct {
	mu     sync.Mutex
	items  map[string]T
	sealed bool
}

func (c *catalog[T]) add(id string, v T) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed || id == "" {
		return errors.New("invalid or closed maintenance contribution")
	}
	if c.items == nil {
		c.items = make(map[string]T)
	}
	if _, ok := c.items[id]; ok {
		return errors.New("duplicate maintenance contribution")
	}
	c.items[id] = v
	return nil
}

func (c *catalog[T]) seal() []T {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sealed = true
	items := make([]T, 0, len(c.items))
	for _, id := range slices.Sorted(maps.Keys(c.items)) {
		items = append(items, c.items[id])
	}
	c.items = nil
	return items
}

type Inspections struct{ catalog[port.Inspection] }

func (*Inspections) Identity(i port.Inspection) string { return i.ID }
func (s *Inspections) AddInspection(i port.Inspection) error {
	if !i.Valid() {
		return errors.New("invalid maintenance index declaration")
	}
	return s.add(i.ID, i)
}

type Repairs struct{ catalog[port.Repair] }

func (*Repairs) Identity(r port.Repair) string { return r.ID }
func (s *Repairs) AddRepair(r port.Repair) error {
	if !r.Valid() {
		return errors.New("invalid maintenance repair declaration")
	}
	return s.add(r.ID, r)
}

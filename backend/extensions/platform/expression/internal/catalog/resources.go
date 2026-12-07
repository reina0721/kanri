// Package catalog seals owner contributions and publishes one immutable directory.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	port "github.com/reina0721/kanri/backend/contracts/expression"
)

type contribution struct {
	owner    string
	resource port.Resource
}

type Resources struct {
	mu     sync.Mutex
	items  map[string]contribution
	sealed bool
}

func (*Resources) ResourceID(r port.Resource) string { return r.ID }
func (r *Resources) AddResource(resource port.Resource) error {
	return r.AddOwnedResource(resource.ID, resource)
}

func (r *Resources) AddOwnedResource(owner string, resource port.Resource) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sealed {
		return errors.New("expression resource registration is closed")
	}
	if !safeID(owner) || !safeID(resource.ID) || resource.Load == nil {
		return errors.New("invalid expression resource declaration")
	}
	if previous, found := r.items[resource.ID]; found {
		return fmt.Errorf("expression resource %s contributed by both %s and %s", resource.ID, previous.owner, owner)
	}
	if r.items == nil {
		r.items = make(map[string]contribution)
	}
	r.items[resource.ID] = contribution{owner, resource}
	return nil
}

// Only manifest-style identifiers can appear in assembly diagnostics.
func safeID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, ch := range id {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
		case ch == '.', ch == '-', ch == '_':
		default:
			return false
		}
	}
	return true
}

func (r *Resources) seal() ([]contribution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sealed {
		return nil, errors.New("expression resources already bound")
	}
	r.sealed = true
	entries := make([]contribution, 0, len(r.items))
	for _, id := range slices.Sorted(maps.Keys(r.items)) {
		entries = append(entries, r.items[id])
	}
	r.items = nil
	return entries, nil
}

type views map[string]port.View
type directory struct{ ready atomic.Pointer[views] }

func (d *directory) Scope(id string) (port.View, error) {
	scopes := d.ready.Load()
	if scopes == nil {
		return nil, errors.New("expression renderer not initialized")
	}
	v, found := (*scopes)[id]
	if !found {
		return nil, errors.New("unknown expression scope")
	}
	return v, nil
}

func (r *Resources) Bind() (port.Renderer, func(context.Context) error, error) {
	entries, err := r.seal()
	if err != nil {
		return nil, nil, err
	}
	d := new(directory)
	var once sync.Once
	var initErr error
	init := func(ctx context.Context) error {
		once.Do(func() {
			initErr = d.initialize(ctx, entries)
			entries = nil
		})
		return initErr
	}
	return d, init, nil
}

func (d *directory) initialize(ctx context.Context, entries []contribution) error {
	scopes := make(views, len(entries))
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		v, err := port.Compile(e.resource)
		if err != nil {
			return fmt.Errorf("expression resource %s from %s: %w", e.resource.ID, e.owner, err)
		}
		scopes[e.resource.ID] = v
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	d.ready.Store(&scopes)
	return nil
}

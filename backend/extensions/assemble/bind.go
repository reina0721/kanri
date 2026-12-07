package assemble

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/bind"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// Scope exposes only the currently registering unit's declared operations.
// A retained pointer or a copied sink stops working when registration ends.
type Scope struct{ state *bindingState }

type bindingState struct {
	mu        sync.Mutex
	owner     string
	closed    bool
	failure   error
	unit      *host.Unit
	decl      spi.Declaration
	providers map[string]string
	config    map[string]string
	items     map[string]map[string]bool
	reader    bind.Reader
	writer    bind.Writer
}

func (s *Scope) with(fn func(*bindingState) error) error {
	if s == nil || s.state == nil {
		return errors.New("invalid binding scope")
	}
	b := s.state
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return fmt.Errorf("unit %s binding scope sealed", b.owner)
	}
	if b.failure != nil {
		return b.failure
	}
	if err := fn(b); err != nil {
		b.failure = fmt.Errorf("unit %s: %w", b.owner, err)
		return b.failure
	}
	return nil
}

func (s *Scope) Add(unit host.Unit) error {
	return s.with(func(b *bindingState) error {
		if unit.ID != b.owner {
			return fmt.Errorf("cannot register lifecycle for owner %q", unit.ID)
		}
		if b.unit != nil {
			return errors.New("duplicate lifecycle unit")
		}
		b.unit = &unit
		return nil
	})
}

func (s *Scope) Config(k string) (value string, exists bool) {
	_ = s.with(func(b *bindingState) error {
		if !slices.Contains(b.decl.Config, k) {
			return fmt.Errorf("undeclared configuration key %q", k)
		}
		value, exists = b.config[k]
		return nil
	})
	return
}

// Lookup implements the read-only configuration section protocol.
func (s *Scope) Lookup(k string) (string, bool) { return s.Config(k) }

// Physical keys include the selected provider, so two explicitly selected
// implementations never write to each other's slots.
func physical(owner, name string) string { return owner + "::" + name }

func Provide[T any](s *Scope, name string, major uint16, value T) error {
	return s.with(func(b *bindingState) error {
		return bind.Provide(b.writer, bind.NewKey[T](physical(b.owner, name), major), value)
	})
}

func Require[T any](s *Scope, name string, major uint16) (value T, err error) {
	err = s.with(func(b *bindingState) error {
		provider := b.providers[key(name, major)]
		if provider == "" {
			if slices.ContainsFunc(b.decl.Requires, func(n spi.Need) bool { return n.Optional && n.Name == name && n.Range.Major == major }) {
				return nil
			}
			return fmt.Errorf("no selected binding for %s", key(name, major))
		}
		var readErr error
		value, readErr = bind.Require(b.reader, bind.NewKey[T](physical(provider, name), major))
		return readErr
	})
	return
}

func Optional[T any](s *Scope, name string, major uint16) (value T, present bool, err error) {
	err = s.with(func(b *bindingState) error {
		if !slices.ContainsFunc(b.decl.Requires, func(n spi.Need) bool { return n.Optional && n.Name == name && n.Range.Major == major }) {
			return fmt.Errorf("undeclared optional binding %s", key(name, major))
		}
		provider := b.providers[key(name, major)]
		if provider == "" {
			return nil
		}
		var readErr error
		value, readErr = bind.Require(b.reader, bind.NewKey[T](physical(provider, name), major))
		present = readErr == nil
		return readErr
	})
	return
}

// Contribute submits a typed descriptor directly to its typed receiver. The
// receiver validates the protocol-specific value and shared key collisions.
func Contribute[T any](s *Scope, slot string, major uint16, id string, value T, receiver func(T) error) error {
	k := key(slot, major)
	err := s.with(func(b *bindingState) error {
		var declaration *spi.Contribution
		for i := range b.decl.Contributes {
			d := &b.decl.Contributes[i]
			if d.Slot == slot && d.Major == major {
				declaration = d
				break
			}
		}
		if declaration == nil || id == "" || receiver == nil {
			return fmt.Errorf("invalid or undeclared contribution %s item %q", k, id)
		}
		if len(declaration.IDs) > 0 && !slices.Contains(declaration.IDs, id) {
			return fmt.Errorf("undeclared contribution %s item %q", k, id)
		}
		items := b.items[k]
		if items == nil {
			items = map[string]bool{}
			b.items[k] = items
		}
		if items[id] {
			return fmt.Errorf("duplicate contribution %s item %s", k, id)
		}
		items[id] = true
		return nil
	})
	if err != nil {
		return err
	}
	// Receiver code may itself use the current unit's configuration facet.
	if err := receiver(value); err != nil {
		return s.with(func(*bindingState) error { return fmt.Errorf("contribution %s item %s: %w", k, id, err) })
	}
	return nil
}

func (s *Scope) finish() (host.Unit, error) {
	b := s.state
	b.mu.Lock()
	defer b.mu.Unlock()
	defer func() {
		b.closed = true
		b.decl = spi.Declaration{}
		b.providers = nil
		b.config = nil
		b.items = nil
		b.unit = nil
		b.reader = bind.Reader{}
		b.writer = bind.Writer{}
	}()
	if b.failure != nil {
		return host.Unit{}, b.failure
	}
	for _, d := range b.decl.Contributes {
		k := key(d.Slot, d.Major)
		items := b.items[k]
		if len(items) == 0 {
			return host.Unit{}, fmt.Errorf("unit %s did not contribute to %s", b.owner, k)
		}
		for _, id := range d.IDs {
			if !items[id] {
				return host.Unit{}, fmt.Errorf("unit %s missing contribution %s item %s", b.owner, k, id)
			}
		}
	}
	if b.unit == nil {
		return host.Unit{ID: b.owner}, nil
	}
	return *b.unit, nil
}

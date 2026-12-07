package bind

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
)

type identity struct {
	name  string
	major uint16
}
type view struct {
	registry      *Scope
	owner         string
	closed        bool
	reads, writes map[Slot]bool
}
type Scope struct {
	mu        sync.Mutex
	sealed    bool
	values    map[Slot]any
	types     map[identity]reflect.Type
	providers map[Slot]string
	owners    map[string]*view
}

func NewScope() *Scope {
	return &Scope{values: map[Slot]any{}, types: map[identity]reflect.Type{}, providers: map[Slot]string{}, owners: map[string]*view{}}
}

// For issues a unit's view. Validation is atomic, including across multiple declared slots.
func (s *Scope) For(owner string, provides, requires []Slot) (Writer, Reader, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sealed || s.owners == nil {
		return Writer{}, Reader{}, fmt.Errorf("bind: %q requested closed scope", owner)
	}
	if strings.TrimSpace(owner) == "" || s.owners[owner] != nil {
		return Writer{}, Reader{}, fmt.Errorf("bind: invalid or duplicate owner %q", owner)
	}
	v := &view{registry: s, owner: owner, reads: map[Slot]bool{}, writes: map[Slot]bool{}}
	local := map[identity]reflect.Type{}
	for i, set := range [][]Slot{provides, requires} {
		decl := v.writes
		if i == 1 {
			decl = v.reads
		}
		for _, k := range set {
			if !k.valid() {
				return Writer{}, Reader{}, fmt.Errorf("bind: %s invalid slot %s", owner, k)
			}
			if _, exists := decl[k]; exists {
				return Writer{}, Reader{}, fmt.Errorf("bind: %s duplicate declaration of %s", owner, k)
			}
			id := identity{k.Name, k.Major}
			if (s.types[id] != nil && s.types[id] != k.Type) || (local[id] != nil && local[id] != k.Type) {
				return Writer{}, Reader{}, fmt.Errorf("bind: %s signature mismatch for %s", owner, k)
			}
			if i == 0 && s.providers[k] != "" {
				return Writer{}, Reader{}, fmt.Errorf("bind: %s and %s both provide %s", s.providers[k], owner, k)
			}
			local[id] = k.Type
			decl[k] = false
		}
	}
	for k := range v.writes {
		s.providers[k] = owner
	}
	for k, t := range local {
		s.types[k] = t
	}
	s.owners[owner] = v
	return Writer{v}, Reader{v}, nil
}

func (v *view) access(k Slot, write bool, value any) (any, error) {
	s := v.registry
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sealed || v.closed {
		return nil, fmt.Errorf("bind: %s view sealed for %s", v.owner, k)
	}
	if !k.valid() {
		return nil, fmt.Errorf("bind: %s invalid slot %s", v.owner, k)
	}
	if write {
		provided, declared := v.writes[k]
		if !declared {
			return nil, fmt.Errorf("bind: %s undeclared provision %s", v.owner, k)
		}
		if provided {
			return nil, fmt.Errorf("bind: %s duplicate provision %s", v.owner, k)
		}
		s.values[k] = value
		v.writes[k] = true
		return nil, nil
	}
	if _, declared := v.reads[k]; !declared {
		return nil, fmt.Errorf("bind: %s undeclared requirement %s", v.owner, k)
	}
	x, ok := s.values[k]
	if !ok {
		return nil, fmt.Errorf("bind: %s requires missing %s", v.owner, k)
	}
	v.reads[k] = true
	return x, nil
}

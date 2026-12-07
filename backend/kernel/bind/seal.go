package bind

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

func (v *view) verify() error {
	var missing []string
	for k, done := range v.writes {
		if !done {
			missing = append(missing, "unprovided "+k.String())
		}
	}
	for k, done := range v.reads {
		if !done {
			missing = append(missing, "unused requirement "+k.String())
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	return fmt.Errorf("bind: %s: %s", v.owner, strings.Join(missing, ", "))
}

// Finish invalidates copies of this owner’s views but keeps bound values for subsequent consumers.
func (s *Scope) Finish(owner string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.owners[owner]
	if s.sealed || v == nil || v.closed {
		return fmt.Errorf("bind: no open view for %q", owner)
	}
	v.closed = true
	return v.verify()
}

// Seal closes all views even when the declared bindings are incomplete and drops the stored objects.
func (s *Scope) Seal() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sealed {
		return fmt.Errorf("bind: already sealed")
	}
	s.sealed = true
	var errs []error
	for _, owner := range slices.Sorted(maps.Keys(s.owners)) {
		v := s.owners[owner]
		if err := v.verify(); err != nil {
			errs = append(errs, err)
		}
		v.closed = true
		v.writes = nil
		v.reads = nil
	}
	s.values = nil
	s.providers = nil
	s.types = nil
	s.owners = nil
	return errors.Join(errs...)
}

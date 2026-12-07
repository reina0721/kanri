// Package config declares the configuration facet visible during assembly.
package config

import "context"

type Section interface {
	Lookup(key string) (string, bool)
}

// Values implements Section over an in-memory map of configuration keys.
type Values map[string]string

func (v Values) Lookup(key string) (string, bool) {
	value, ok := v[key]
	return value, ok
}

type Revision interface {
	Section
	Number() uint64
}
type Watcher interface {
	Watch(context.Context, func(Revision) error) error
}

// FieldError lets a loader identify an invalid key without exposing its value.
type FieldError struct{ Field string }

func (e *FieldError) Error() string { return "invalid configuration field " + e.Field }

// InvalidField preserves the issuing section's owner for validation deferred
// until a configured operation is selected. The host checks the declared keys.
func InvalidField(s Section, field string) error {
	if scoped, ok := s.(interface{ InvalidField(string) error }); ok {
		return scoped.InvalidField(field)
	}
	return &FieldError{Field: field}
}

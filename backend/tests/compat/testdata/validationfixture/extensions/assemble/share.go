// Package assemble shares the product's assembler with the test-only extension tree.
package assemble

import native "github.com/reina0721/kanri/backend/extensions/assemble"

type Catalog = native.Catalog
type Scope = native.Scope
type Register = native.Register

func Provide[T any](s *Scope, n string, m uint16, v T) error { return native.Provide(s, n, m, v) }
func Require[T any](s *Scope, n string, m uint16) (T, error) { return native.Require[T](s, n, m) }
func Contribute[T any](s *Scope, n string, m uint16, id string, v T, receiver func(T) error) error {
	return native.Contribute(s, n, m, id, v, receiver)
}

// Package secrets defines reads of logical resources in the selected deployment.
package secrets

import "context"

type Resource string

type State uint8

const (
	Unbound State = iota // No physical resource was configured for the requested purpose.
	Absent               // The provider returned no text for the bound resource.
	Present
)

type Text struct {
	State State
	Value string `json:"-"`
}
type Reader interface {
	Configured() bool
	ReadResource(context.Context, Resource) (Text, error)
}

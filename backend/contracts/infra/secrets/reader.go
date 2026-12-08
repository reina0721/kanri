// Package secrets defines reads of logical resources in the selected deployment.
package secrets

import (
	"context"
	"time"
)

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

// ResourceStatus describes rotation and version metadata for one logical secret binding
// without exposing plaintext secret values.
type ResourceStatus struct {
	Resource        string
	Bound           bool
	RotationEnabled bool
	LastRotatedAt   *time.Time
	NextRotationAt  *time.Time
	LastChangedAt   *time.Time
	CreatedAt       *time.Time
	VersionCount    int
	CurrentVersion  string
	Status          string
	Error           string
}

// Inspector is an optional companion facet implemented by secret providers that support
// listing configured logical bindings and describing provider rotation metadata.
type Inspector interface {
	Provider() string
	ListResources() []string
	DescribeResource(context.Context, Resource) (ResourceStatus, error)
}

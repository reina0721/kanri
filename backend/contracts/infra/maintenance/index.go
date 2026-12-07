// Package maintenance defines versioned actions supplied to a maintenance release.
package maintenance

import (
	"context"
)

// An inspection returns bounded, named observations owned by one component.
type Inspection struct {
	ID      string
	Version int
	Inspect func(context.Context) ([]Finding, error)
}

func (i Inspection) Valid() bool {
	return ownerID.MatchString(i.ID) && i.Version > 0 && i.Inspect != nil
}

type InspectionSink interface{ AddInspection(Inspection) error }
type Finding struct {
	ID, Class, Dimension, Representation string
	Count                                int64
}

func (f Finding) Valid() bool {
	return f.Count >= 0 && factLabel.MatchString(f.ID) && factLabel.MatchString(f.Class) && (f.Dimension == "" || factLabel.MatchString(f.Dimension)) && (f.Representation == "" || factLabel.MatchString(f.Representation))
}

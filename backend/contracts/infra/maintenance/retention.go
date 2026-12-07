package maintenance

import (
	"context"
	"regexp"
	"time"
)

var ownerID = regexp.MustCompile("^[a-z][a-z0-9-]{0,49}$")

// Validate applies the selected owner's configuration before starting its job.
type Retention struct {
	ID      string
	Version int
	// Explicit reports only run when selected by their ID.
	Explicit bool
	Validate func() error
	Count    func(context.Context, time.Time) ([]Tally, error)
}

func (r Retention) Valid() bool { return ownerID.MatchString(r.ID) && r.Version > 0 && r.Count != nil }

type RetentionSink interface{ AddReport(Retention) error }

// Group and Class are fixed labels declared by the selected report.
type Tally struct {
	Group, Class string
	Count        int64
}

var factLabel = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)

func (t Tally) Valid() bool {
	return t.Count >= 0 && factLabel.MatchString(t.Group) && factLabel.MatchString(t.Class)
}

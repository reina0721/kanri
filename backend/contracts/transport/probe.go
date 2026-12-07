package transport

import (
	"context"
)

type Probe struct {
	ID    string
	Check func(context.Context) error
}

type Probes interface{ AddProbe(Probe) error }

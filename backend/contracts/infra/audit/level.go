package audit

import (
	"context"
	"time"
)

// LevelCommand changes the log level only after durable audit admission. The
// private transport authenticates the operator before calling Change.
type LevelCommand interface {
	Available() bool
	Change(context.Context, Reference, string, time.Duration) error
}

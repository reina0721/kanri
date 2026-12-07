package patterncheck

import (
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/platform/patterncheck/internal/pattern"
)

type Classifier interface {
	Classify(string) (valid, safe bool)
}

func Register() (Classifier, error) { return Bind(nil) }

func Bind(observer telemetry.Observer) (result Classifier, err error) {
	return pattern.Classifier{Observer: observer}, nil
}

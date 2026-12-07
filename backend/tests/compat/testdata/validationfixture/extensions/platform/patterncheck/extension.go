package patterncheck

import (
	native "github.com/reina0721/kanri/backend/extensions/platform/patterncheck"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/validationfixture/extensions/system/testports"
)

func Register() (testports.Classifier, error) { return native.Register() }

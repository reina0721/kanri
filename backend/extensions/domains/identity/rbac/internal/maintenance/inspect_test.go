package maintenance

import (
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

func TestInspectionOwnsItsIndexPlan(t *testing.T) {
	probe := new(mongotest.IndexProbe)
	probe.Check(t, inspection(probe), "rbac", "rbac.api-path", "rbac-api-lists", true, false, "apiPath")
}

package memstore

import (
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/conformance"
)

func TestMemStoreConformanceSuite(t *testing.T) {
	conformance.RunSuite(t, New("mem-test"))
}

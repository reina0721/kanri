// Package datastoredoc provides the MongoDB document datastore driver
// registered into the multi-store registry via SPI slot "storage.drivers@1".
package datastoredoc

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/integrations/datastoredoc/internal/mongodriver"
)

type DriverInputs struct {
	Drivers storage.DriverSink
}

// RegisterDriver contributes the MongoDB driver factory to "storage.drivers@1".
func RegisterDriver(in DriverInputs) error {
	if in.Drivers == nil {
		return errors.New("integrations.datastoredoc.driver requires storage drivers receiver")
	}
	return in.Drivers.AddDriver(mongodriver.NewFactory())
}

// Package datastoreembedded provides the pure-Go embedded SQLite datastore driver
// registered into the multi-store registry via SPI slot "storage.drivers@1".
package datastoreembedded

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/integrations/datastoreembedded/internal/sqlitedriver"
)

type DriverInputs struct {
	Drivers storage.DriverSink
}

// RegisterDriver contributes the SQLite driver factory to "storage.drivers@1".
func RegisterDriver(in DriverInputs) error {
	if in.Drivers == nil {
		return errors.New("integrations.datastoreembedded.driver requires storage drivers receiver")
	}
	return in.Drivers.AddDriver(sqlitedriver.NewFactory())
}

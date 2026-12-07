// Package datastoresql provides the PostgreSQL structured datastore driver
// registered into the multi-store registry via SPI slot "storage.drivers@1".
package datastoresql

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/integrations/datastoresql/internal/pgdriver"
)

type DriverInputs struct {
	Drivers storage.DriverSink
}

// RegisterDriver contributes the PostgreSQL driver factory to "storage.drivers@1".
func RegisterDriver(in DriverInputs) error {
	if in.Drivers == nil {
		return errors.New("integrations.datastoresql.driver requires storage drivers receiver")
	}
	return in.Drivers.AddDriver(pgdriver.NewFactory())
}

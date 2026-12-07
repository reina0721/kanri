package internal

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/domains/site/probes/internal/readiness"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// AttachReadiness installs one supervised worker for this instance.
func AttachReadiness(units spi.UnitSink, check func(context.Context) error, requireHost bool, observer telemetry.Observer) (*readiness.Readiness, error) {
	state := readiness.New(check, requireHost, observer)
	if err := units.Add(host.Unit{ID: "domains.probes.http", Init: func(_ context.Context, scope host.ResourceScope, _ host.TaskScope) error {
		ready := host.Readiness(scope)
		if ready == nil {
			return errors.New("host readiness unavailable during initialization")
		}
		state.Attach(ready)
		return nil
	}, Start: func(_ context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
		return tasks.Go("readiness checks", false, state.Run)
	}}); err != nil {
		return nil, err
	}
	return state, nil
}

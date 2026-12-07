// Package releasehost manages local immutable release generations and health-gated process switching.
package releasehost

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/releasehost/internal/hostmgr"
)

type AgentSettings = hostmgr.AgentSettings
type SupervisorSettings = hostmgr.SupervisorSettings

func LoadAgent(ctx context.Context, s configport.Section) (AgentSettings, error) {
	return hostmgr.LoadAgent(ctx, s)
}

func LoadSupervisor(ctx context.Context, s configport.Section) (SupervisorSettings, error) {
	return hostmgr.LoadSupervisor(ctx, s)
}

type AgentInputs struct {
	Settings AgentSettings
	Clock    clock.Source
}

func BindAgent(in AgentInputs) (agent release.HostAgent, err error) {
	return hostmgr.NewAgent(in.Settings, in.Clock), nil
}

type SupervisorInputs struct {
	Units    spi.UnitSink
	Settings SupervisorSettings
	Clock    clock.Source
}

func BindSupervisor(in SupervisorInputs) error {
	unit, err := hostmgr.NewSupervisorUnit(in.Settings, in.Clock)
	if err != nil {
		return err
	}
	return in.Units.Add(unit)
}

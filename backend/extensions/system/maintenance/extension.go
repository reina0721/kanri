// Package maintenance binds the one-shot data maintenance release.
package maintenance

import (
	"context"
	"errors"
	"os"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	maintport "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	storageport "github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/maintenance/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/system/maintenance/internal/repairrunner"
)

type MaintenanceSettings = maintenance.Settings
type Inspections = maintenance.Inspections
type Repairs = maintenance.Repairs
type Reports = maintenance.Reports

func NewInspections() *Inspections { return new(Inspections) }
func NewRepairs() *Repairs         { return new(Repairs) }
func NewReports() *Reports         { return new(Reports) }

type RepairRunner = maintenance.RepairRunner

func Load(ctx context.Context, section config.Section) (MaintenanceSettings, error) {
	return maintenance.Load(ctx, section)
}

type SetupInputs struct {
	Descriptors storageport.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("system.maintenance.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(repairrunner.Descriptor())
}

type RunnerInputs struct {
	Router datastore.Router
	Clock  clock.Source
}

func BindRepairRunner(in RunnerInputs) (runner RepairRunner, err error) {
	if in.Router == nil {
		return nil, errors.New("system.maintenance.repair-runner requires datastore router")
	}
	return repairrunner.Runner{
		Handle: in.Router.For(repairrunner.OwnerID),
		Clock:  in.Clock,
	}, nil
}

type Inputs struct {
	Units       spi.UnitSink
	Settings    MaintenanceSettings
	Inspections *Inspections
	Repairs     *Repairs
	Reports     *Reports
	Runner      RepairRunner
}

func BindMaintenance(in Inputs) error {
	unit, err := maintenance.Job(in.Settings, in.Runner, in.Inspections, in.Repairs, in.Reports, os.Stdout)
	if err != nil {
		return err
	}
	return in.Units.Add(unit)
}

type ServiceInputs struct {
	Inspections *Inspections
	Repairs     *Repairs
	Reports     *Reports
	Runner      RepairRunner
}

func BindService(in ServiceInputs) (service maintport.Service, err error) {
	return maintenance.NewService(in.Runner, in.Inspections, in.Repairs, in.Reports)
}
